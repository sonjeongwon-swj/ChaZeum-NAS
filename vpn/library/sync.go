package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

func Sync(leftDir, rightDir, stateDir string) error {
	return SyncContext(context.Background(), leftDir, rightDir, stateDir)
}
func SyncContext(ctx context.Context, leftDir, rightDir, stateDir string) error {
	if Overlaps(leftDir, rightDir) || Overlaps(leftDir, stateDir) || Overlaps(rightDir, stateDir) {
		return errors.New("동기화 양쪽과 내부 기록 위치가 겹칩니다.")
	}
	left, err := openDir(leftDir)
	if err != nil {
		return err
	}
	defer left.Close()
	right, err := openDir(rightDir)
	if err != nil {
		return err
	}
	defer right.Close()
	state, err := openDir(stateDir)
	if err != nil {
		return err
	}
	defer state.Close()
	pair := sha256.Sum256([]byte(PathKey(leftDir) + "\x00" + PathKey(rightDir)))
	stateFile := "sync-" + hex.EncodeToString(pair[:]) + ".json"
	base := Inventory{}
	err = readJSON(state, stateFile, &base)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	a, err := scan(ctx, left, base, nil)
	if err != nil {
		return err
	}
	b, err := scan(ctx, right, base, nil)
	if err != nil {
		return err
	}
	names := map[string]bool{}
	for _, m := range []Inventory{base, a, b} {
		for n := range m {
			names[n] = true
		}
	}
	ordered := make([]string, 0, len(names))
	for n := range names {
		ordered = append(ordered, n)
	}
	sort.Strings(ordered)
	next := Inventory{}
	keepBeforeRemove := func(root *os.Root, name string, v Record) error {
		dest := "sync-recovery/" + hex.EncodeToString(pair[:8]) + "/" + v.SHA + "/" + name
		if err := copyRecord(ctx, root, name, state, dest, v); err != nil {
			return err
		}
		info, err := root.Stat(filepath.FromSlash(name))
		if err != nil {
			return err
		}
		if info.Size() != v.Size || info.ModTime().UnixNano() != v.Modified {
			return errors.New("동기화 중 원본이 변경됐습니다.")
		}
		return root.Remove(filepath.FromSlash(name))
	}
	for _, n := range ordered {
		x, xok := a[n]
		y, yok := b[n]
		z, zok := base[n]
		switch {
		case !xok && !yok:
			continue
		case xok && yok && same(x, y):
			next[n] = x
		case !xok:
			if zok && same(y, z) {
				if err = keepBeforeRemove(right, n, y); err != nil {
					return err
				}
				continue
			}
			if err = copyRecord(ctx, right, n, left, n, y); err != nil {
				return err
			}
			next[n] = y
		case !yok:
			if zok && same(x, z) {
				if err = keepBeforeRemove(left, n, x); err != nil {
					return err
				}
				continue
			}
			if err = copyRecord(ctx, left, n, right, n, x); err != nil {
				return err
			}
			next[n] = x
		case zok && same(x, z):
			if err = copyRecord(ctx, right, n, left, n, y); err != nil {
				return err
			}
			next[n] = y
		case zok && same(y, z):
			if err = copyRecord(ctx, left, n, right, n, x); err != nil {
				return err
			}
			next[n] = x
		default:
			ext := path.Ext(n)
			conflict := strings.TrimSuffix(n, ext) + ".conflict-" + y.SHA[:16] + ext
			for _, inv := range []Inventory{a, b} {
				if v, ok := inv[conflict]; ok && !same(v, y) {
					return errors.New("동기화 충돌 사본 이름이 이미 사용 중입니다.")
				}
			}
			if err = copyRecord(ctx, right, n, left, conflict, y); err != nil {
				return err
			}
			if err = copyRecord(ctx, right, n, right, conflict, y); err != nil {
				return err
			}
			if err = copyRecord(ctx, left, n, right, n, x); err != nil {
				return err
			}
			next[n] = x
			next[conflict] = y
		}
	}
	return writeJSON(state, stateFile, next)
}

func PhotoType(name string) bool {
	switch strings.ToLower(path.Ext(name)) {
	case ".jpg", ".jpeg", ".png", ".webp", ".heic", ".heif", ".avif", ".gif", ".mov", ".mp4":
		return true
	}
	return false
}

type PhotoEntry struct {
	Record
	AlbumFile string `json:"albumFile"`
}

func ImportPhotos(folder, stateDir string) (int, error) {
	return ImportPhotosContext(context.Background(), folder, stateDir)
}
func ImportPhotosContext(ctx context.Context, folder, stateDir string) (int, error) {
	albumRoot, err := openDir(folder)
	if err != nil {
		return 0, err
	}
	defer albumRoot.Close()
	for _, d := range []string{"Incoming", "Albums"} {
		if err = albumRoot.MkdirAll(d, 0700); err != nil {
			return 0, err
		}
	}
	inbox, err := albumRoot.OpenRoot("Incoming")
	if err != nil {
		return 0, err
	}
	defer inbox.Close()
	state, err := openDir(stateDir)
	if err != nil {
		return 0, err
	}
	defer state.Close()
	key := sha256.Sum256([]byte(PathKey(folder)))
	index := "photos-" + hex.EncodeToString(key[:12]) + ".json"
	prior := map[string]PhotoEntry{}
	err = readJSON(state, index, &prior)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, err
	}
	last := Inventory{}
	for n, e := range prior {
		last[n] = e.Record
	}
	now, err := scan(ctx, inbox, last, PhotoType)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-10 * time.Second).UnixNano()
	count := 0
	for _, n := range keys(now) {
		v := now[n]
		if v.Modified > cutoff {
			continue
		}
		ext := strings.ToLower(path.Ext(n))
		album := "Albums/" + time.Unix(0, v.Modified).UTC().Format("2006/01") + "/" + v.SHA + ext
		if old, ok := prior[n]; ok && old.Record == v {
			if st, e := albumRoot.Stat(filepath.FromSlash(old.AlbumFile)); e == nil && st.Mode().IsRegular() && st.Size() == v.Size {
				continue
			}
		}
		if err = copyRecord(ctx, inbox, n, albumRoot, album, v); err != nil {
			return count, err
		}
		prior[n] = PhotoEntry{v, album}
		count++
	}
	if count == 0 {
		return 0, nil
	}
	return count, writeJSON(state, index, prior)
}
