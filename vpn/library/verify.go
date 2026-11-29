package library

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sort"

	bolt "go.etcd.io/bbolt"
)

// VerifySample restores one rotating file from the latest published snapshot.
// The expected digest is the original file's digest at backup time.
func (s Store) VerifySample(ctx context.Context, repository, work string) (string, error) {
	repo, err := Directory(repository)
	if err != nil {
		return "", err
	}
	work, err = Directory(work)
	if err != nil {
		return "", err
	}
	if Overlaps(repo, work) {
		return "", errors.New("백업 보관 위치와 점검 폴더를 분리하세요.")
	}
	ids, err := SnapshotIDs(repo)
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", errors.New("아직 점검할 백업 시점이 없습니다.")
	}
	snap := ids[len(ids)-1]
	root, err := openDir(repo)
	if err != nil {
		return "", err
	}
	defer root.Close()
	var contents Inventory
	if err = readJSON(root, "snapshots/"+snap+".json", &contents); err != nil {
		return "", err
	}
	names := keys(contents)
	if len(names) == 0 {
		return "", errors.New("최근 백업 시점에 점검할 파일이 없습니다.")
	}
	cursorKey := []byte(PathKey(repo))
	var previous string
	err = s.transaction(false, func(tx *bolt.Tx) error {
		if b := tx.Bucket([]byte("restore-check")); b != nil {
			previous = string(b.Get(cursorKey))
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	i := sort.Search(len(names), func(i int) bool { return names[i] > previous })
	name := names[i%len(names)]
	rec := contents[name]
	if !localName(name) || !isHash(rec.SHA) || rec.Size < 0 {
		return "", errors.New("점검할 백업 목록이 손상되었습니다.")
	}
	src, err := root.Open(filepath.Join("objects", rec.SHA[:2], rec.SHA))
	if err != nil {
		return "", err
	}
	defer src.Close()
	id, err := Unique()
	if err != nil {
		return "", err
	}
	out, err := sampleFile(work, ".chazeum-verify-"+id)
	if err != nil {
		return "", err
	}
	closed := false
	defer func() {
		if !closed {
			out.Close()
		}
	}()
	if err = copyChecked(ctx, out, src, rec); err != nil {
		return "", err
	}
	if err = out.Sync(); err != nil {
		return "", err
	}
	if _, err = out.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	if err = copyChecked(ctx, io.Discard, out, rec); err != nil {
		return "", err
	}
	err = out.Close()
	closed = true
	if err != nil {
		return "", err
	}
	err = s.transaction(true, func(tx *bolt.Tx) error {
		b, e := tx.CreateBucketIfNotExists([]byte("restore-check"))
		if e != nil {
			return e
		}
		return b.Put(cursorKey, []byte(name))
	})
	return fmt.Sprintf("복원·SHA-256 일치 · %s · %d바이트", name, rec.Size), err
}
