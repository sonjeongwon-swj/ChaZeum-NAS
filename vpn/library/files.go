package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

type Record struct {
	Size        int64  `json:"size"`
	Modified    int64  `json:"modified"`
	SHA         string `json:"sha256"`
	ChangeStamp string `json:"changeStamp,omitempty"`
}
type Inventory map[string]Record

func localName(name string) bool {
	return fs.ValidPath(name) && name != "." && !strings.ContainsAny(name, "\\:") && filepath.IsLocal(filepath.FromSlash(name))
}
func isHash(value string) bool {
	b, err := hex.DecodeString(value)
	return err == nil && len(b) == sha256.Size && value == strings.ToLower(value)
}
func openDir(directory string) (*os.Root, error) {
	real, err := Directory(directory)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(real)
}
func scan(ctx context.Context, root *os.Root, old Inventory, include func(string) bool) (Inventory, error) {
	result := Inventory{}
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return err
		}
		if name == "." {
			return nil
		}
		if !localName(name) || d.Type()&os.ModeSymlink != 0 || internalName(d.Name()) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() || !d.Type().IsRegular() || include != nil && !include(name) {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		f, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		defer f.Close()
		opened, err := f.Stat()
		if err != nil {
			return err
		}
		if !opened.Mode().IsRegular() || !os.SameFile(info, opened) {
			return fmt.Errorf("%s 파일이 수정 중입니다.", name)
		}
		stamp := fileChangeStamp(f, opened)
		if before, ok := old[name]; ok && stamp != "" && before.ChangeStamp == stamp &&
			before.Size == opened.Size() && before.Modified == opened.ModTime().UnixNano() && isHash(before.SHA) {
			result[name] = before
			return nil
		}
		digest := sha256.New()
		n, err := io.Copy(digest, readContext{ctx, f})
		if err != nil {
			return err
		}
		after, err := f.Stat()
		if err != nil {
			return err
		}
		if n != opened.Size() || after.Size() != n || !opened.ModTime().Equal(after.ModTime()) || stamp != fileChangeStamp(f, after) {
			return fmt.Errorf("%s 파일이 수정 중입니다.", name)
		}
		result[name] = Record{Size: n, Modified: after.ModTime().UnixNano(), SHA: hex.EncodeToString(digest.Sum(nil)), ChangeStamp: stamp}
		return nil
	})
	return result, err
}
func internalName(name string) bool {
	return strings.HasPrefix(strings.ToLower(name), ".chazeum-") || strings.EqualFold(name, "$RECYCLE.BIN") || strings.EqualFold(name, "System Volume Information")
}
func atomicWrite(root *os.Root, name string, fn func(*os.File) error) error {
	if !localName(name) {
		return errors.New("허용되지 않은 상대 경로입니다.")
	}
	if err := root.MkdirAll(filepath.FromSlash(path.Dir(name)), 0700); err != nil {
		return err
	}
	id, err := Unique()
	if err != nil {
		return err
	}
	tmp := filepath.FromSlash(path.Join(path.Dir(name), ".chazeum-tmp-"+id))
	f, err := root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	defer root.Remove(tmp)
	result := fn(f)
	if result == nil {
		result = f.Sync()
	}
	closeErr := f.Close()
	if result != nil {
		return result
	}
	if closeErr != nil {
		return closeErr
	}
	return root.Rename(tmp, filepath.FromSlash(name))
}

type readContext struct {
	ctx    context.Context
	source io.Reader
}

func (r readContext) Read(p []byte) (int, error) {
	if e := r.ctx.Err(); e != nil {
		return 0, e
	}
	return r.source.Read(p)
}
func copyRecord(ctx context.Context, src *os.Root, from string, dst *os.Root, to string, want Record) error {
	if !localName(from) || !isHash(want.SHA) {
		return errors.New("파일 목록을 검증할 수 없습니다.")
	}
	f, err := src.Open(filepath.FromSlash(from))
	if err != nil {
		return err
	}
	defer f.Close()
	err = atomicWrite(dst, to, func(out *os.File) error {
		return copyChecked(ctx, out, f, want)
	})
	if err != nil {
		return err
	}
	ts := time.Unix(0, want.Modified)
	return dst.Chtimes(filepath.FromSlash(to), ts, ts)
}

func copyChecked(ctx context.Context, out io.Writer, in io.Reader, want Record) error {
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(out, h), readContext{ctx, in})
	if err != nil {
		return err
	}
	if n != want.Size || hex.EncodeToString(h.Sum(nil)) != want.SHA {
		return errors.New("파일 크기 또는 SHA-256이 백업 기록과 다릅니다.")
	}
	return nil
}
func writeJSON(root *os.Root, name string, value any) error {
	return atomicWrite(root, name, func(f *os.File) error { return json.NewEncoder(f).Encode(value) })
}
func readJSON(root *os.Root, name string, value any) error {
	if !localName(name) {
		return errors.New("잘못된 파일 이름입니다.")
	}
	f, err := root.Open(filepath.FromSlash(name))
	if err != nil {
		return err
	}
	defer f.Close()
	return json.NewDecoder(f).Decode(value)
}
func keys(data Inventory) []string {
	out := make([]string, 0, len(data))
	for k := range data {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
func same(a, b Record) bool { return a.SHA == b.SHA }

// A completed manifest is the commit point. An interrupted backup leaves the previous snapshots readable.
func Backup(source, repository string) (string, error) {
	return BackupContext(context.Background(), source, repository)
}
func BackupContext(ctx context.Context, source, repository string) (string, error) {
	if Overlaps(source, repository) {
		return "", errors.New("백업 원본과 보관 위치가 겹칩니다.")
	}
	src, err := openDir(source)
	if err != nil {
		return "", err
	}
	defer src.Close()
	dst, err := openDir(repository)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	ids, err := SnapshotIDs(repository)
	if err != nil {
		return "", err
	}
	var old Inventory
	if len(ids) > 0 {
		if err = readJSON(dst, "snapshots/"+ids[len(ids)-1]+".json", &old); err != nil {
			return "", err
		}
	}
	current, err := scan(ctx, src, old, nil)
	if err != nil {
		return "", err
	}
	for _, k := range keys(current) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		v := current[k]
		blob := "objects/" + v.SHA[:2] + "/" + v.SHA
		info, err := dst.Stat(filepath.FromSlash(blob))
		if err == nil && info.Mode().IsRegular() && info.Size() == v.Size {
			continue
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if err = copyRecord(ctx, src, k, dst, blob, v); err != nil {
			return "", err
		}
	}
	if len(ids) > 0 && maps.Equal(old, current) {
		return ids[len(ids)-1], nil
	}
	suffix, err := Unique()
	if err != nil {
		return "", err
	}
	id := time.Now().UTC().Format("20060102T150405.000000000Z") + "-" + suffix
	return id, writeJSON(dst, "snapshots/"+id+".json", current)
}
func SnapshotIDs(repository string) ([]string, error) {
	root, err := openDir(repository)
	if err != nil {
		return nil, err
	}
	defer root.Close()
	found, err := fs.ReadDir(root.FS(), "snapshots")
	if errors.Is(err, fs.ErrNotExist) {
		return []string{}, nil
	}
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, e := range found {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".json") {
			names = append(names, strings.TrimSuffix(e.Name(), ".json"))
		}
	}
	sort.Strings(names)
	return names, nil
}

type FileVersion struct {
	ID     string
	Name   string
	Record Record
}

func FileVersions(repository, query string) ([]FileVersion, error) {
	query = strings.ReplaceAll(strings.TrimSpace(query), "\\", "/")
	if !localName(query) {
		return nil, errors.New("백업 당시의 파일 이름이나 상대 경로를 입력하세요.")
	}
	ids, err := SnapshotIDs(repository)
	if err != nil {
		return nil, err
	}
	src, err := openDir(repository)
	if err != nil {
		return nil, err
	}
	defer src.Close()
	var result []FileVersion
	for i := len(ids) - 1; i >= 0; i-- {
		var manifest Inventory
		if err := readJSON(src, "snapshots/"+ids[i]+".json", &manifest); err != nil {
			return nil, err
		}
		for _, name := range keys(manifest) {
			if !(strings.EqualFold(name, query) || !strings.Contains(query, "/") && strings.EqualFold(path.Base(name), query)) {
				continue
			}
			r := manifest[name]
			if !localName(name) || !isHash(r.SHA) || r.Size < 0 {
				return nil, errors.New("손상된 백업 기록입니다.")
			}
			result = append(result, FileVersion{ids[i], name, r})
		}
	}
	return result, nil
}

func Restore(repository, id, target string) (string, error) {
	return restore(repository, id, target, "")
}
func RestoreFile(repository, id, target, name string) (string, error) {
	if !localName(name) {
		return "", errors.New("복원할 파일의 상대 경로를 확인하세요.")
	}
	return restore(repository, id, target, name)
}
func restore(repository, id, target, only string) (string, error) {
	if !localName(id) || strings.Contains(id, "/") || Overlaps(repository, target) {
		return "", errors.New("복원 위치 또는 백업 이름을 확인하세요.")
	}
	src, err := openDir(repository)
	if err != nil {
		return "", err
	}
	defer src.Close()
	var manifest Inventory
	if err = readJSON(src, "snapshots/"+id+".json", &manifest); err != nil {
		return "", err
	}
	if only != "" {
		record, ok := manifest[only]
		if !ok {
			return "", errors.New("선택한 시점에 이 파일이 없습니다.")
		}
		manifest = Inventory{only: record}
	}
	dst, err := openDir(target)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	session, err := Unique()
	if err != nil {
		return "", err
	}
	tmp := ".chazeum-restore-" + session
	if err = dst.Mkdir(tmp, 0700); err != nil {
		return "", err
	}
	defer dst.RemoveAll(tmp)
	restored, err := dst.OpenRoot(tmp)
	if err != nil {
		return "", err
	}
	for _, name := range keys(manifest) {
		entry := manifest[name]
		if !isHash(entry.SHA) || !localName(name) {
			restored.Close()
			return "", errors.New("손상된 백업 목록입니다.")
		}
		if err = copyRecord(context.Background(), src, "objects/"+entry.SHA[:2]+"/"+entry.SHA, restored, name, entry); err != nil {
			restored.Close()
			return "", err
		}
	}
	if err = restored.Close(); err != nil {
		return "", err
	}
	final := "ChaZeum-restore-" + id + "-" + session[:6]
	if err = dst.Rename(tmp, final); err != nil {
		return "", err
	}
	return filepath.Join(target, final, filepath.FromSlash(only)), nil
}
