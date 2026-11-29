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
)

// UploadBackup maintains one private client namespace in the selected receiving share.
// A server-side snapshot of the receiving share can restore any previously saved version.
func UploadBackup(source, receiving, stateDir string) (string, error) {
	return UploadBackupContext(context.Background(), source, receiving, stateDir)
}
func UploadBackupContext(ctx context.Context, source, receiving, stateDir string) (string, error) {
	if Overlaps(source, receiving) || Overlaps(source, stateDir) || Overlaps(receiving, stateDir) {
		return "", errors.New("원본·공유·설정 폴더는 서로 다른 위치여야 합니다.")
	}
	state, err := openDir(stateDir)
	if err != nil {
		return "", err
	}
	defer state.Close()
	src, err := openDir(source)
	if err != nil {
		return "", err
	}
	defer src.Close()
	parent, err := openDir(receiving)
	if err != nil {
		return "", err
	}
	defer parent.Close()
	sum := sha256.Sum256([]byte(PathKey(source) + "\x00" + PathKey(receiving)))
	key := "upload-" + hex.EncodeToString(sum[:]) + ".json"
	var record struct {
		Device string
		Files  Inventory
	}
	if err = readJSON(state, key, &record); errors.Is(err, fs.ErrNotExist) {
		record.Device, err = Unique()
		if err != nil {
			return "", err
		}
		// Commit the ID before creating anything on the remote so a network retry reuses it.
		if err = writeJSON(state, key, record); err != nil {
			return "", err
		}
	} else if err != nil {
		return "", err
	}
	id, err := hex.DecodeString(record.Device)
	if err != nil || len(id) != 12 {
		return "", errors.New("백업 기기 번호를 확인할 수 없습니다.")
	}
	folder := "ChaZeum-" + record.Device
	if err = parent.Mkdir(folder, 0700); err != nil && !errors.Is(err, fs.ErrExist) {
		return "", err
	}
	dst, err := parent.OpenRoot(folder)
	if err != nil {
		return "", err
	}
	defer dst.Close()
	now, err := scan(ctx, src, record.Files, nil)
	if err != nil {
		return "", err
	}
	remote, err := scan(ctx, dst, nil, nil)
	if err != nil {
		return "", err
	}
	for _, name := range keys(now) {
		v := now[name]
		if existing, ok := remote[name]; ok {
			if same(existing, v) {
				continue
			}
			if old, owned := record.Files[name]; !owned || !same(old, existing) {
				return "", errors.New("다른 기기가 변경한 백업 파일이 있습니다: " + name)
			}
		}
		if err = copyRecord(ctx, src, name, dst, name, v); err != nil {
			return "", err
		}
	}
	for _, name := range keys(record.Files) {
		if _, exists := now[name]; exists {
			continue
		}
		before := record.Files[name]
		if v, exists := remote[name]; exists && same(v, before) {
			// Preserve a deleted file until the first scheduled server snapshot observes it.
			saved := path.Join(".chazeum-removed", v.SHA, name)
			if err = copyRecord(ctx, dst, name, dst, saved, v); err != nil {
				return "", err
			}
			if err = dst.Remove(filepath.FromSlash(name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return "", err
			}
		}
	}
	record.Files = now
	return folder, writeJSON(state, key, record)
}
