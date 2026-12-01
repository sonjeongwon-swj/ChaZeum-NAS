// Package library implements the opt-in services for the ChaZeum NAS dashboard.
package library

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

var Kinds = []string{"files", "media", "photos", "backup", "sync", "vpn", "health", "verify", "search"}

type Feature struct {
	Enabled        bool     `json:"enabled"`
	Configured     bool     `json:"configured,omitempty"`
	Folder         string   `json:"folder"`
	Peer           string   `json:"peer,omitempty"`
	Account        string   `json:"account,omitempty"`
	Address        string   `json:"address,omitempty"`
	MediaInterface string   `json:"mediaInterface,omitempty"`
	MediaPrefix    string   `json:"mediaPrefix,omitempty"`
	MoreFolders    []string `json:"moreFolders,omitempty"`
	AlertURL       string   `json:"alertURL,omitempty"`
	BoundVolume    string   `json:"boundVolume,omitempty"`
	BoundShare     string   `json:"boundShare,omitempty"`
}

func (f Feature) Equal(g Feature) bool {
	return f.Enabled == g.Enabled && f.Configured == g.Configured && f.Folder == g.Folder &&
		f.BoundVolume == g.BoundVolume && f.BoundShare == g.BoundShare && f.AlertURL == g.AlertURL && f.Peer == g.Peer && f.Address == g.Address &&
		f.MediaInterface == g.MediaInterface && f.MediaPrefix == g.MediaPrefix && f.Account == g.Account && slices.Equal(f.MoreFolders, g.MoreFolders)
}

func (f Feature) Locations() []string {
	if f.Folder == "" {
		return nil
	}
	return append([]string{f.Folder}, f.MoreFolders...)
}

type Configuration struct {
	Revision uint64             `json:"revision"`
	Features map[string]Feature `json:"features"`
}

type Store struct{ Directory string }

func (s Store) transaction(write bool, body func(*bolt.Tx) error) error {
	db, err := bolt.Open(filepath.Join(s.Directory, "services.db"), 0600, &bolt.Options{Timeout: 3 * time.Second})
	if err != nil {
		return err
	}
	defer db.Close()
	if write {
		return db.Update(body)
	}
	return db.View(body)
}
func readConfig(tx *bolt.Tx) (Configuration, error) {
	cfg := Configuration{Features: map[string]Feature{}}
	bucket := tx.Bucket([]byte("settings"))
	if bucket != nil && bucket.Get([]byte("configuration")) != nil {
		if err := json.Unmarshal(bucket.Get([]byte("configuration")), &cfg); err != nil {
			return cfg, err
		}
	}
	if cfg.Features == nil {
		cfg.Features = map[string]Feature{}
	}
	for _, name := range Kinds {
		if _, ok := cfg.Features[name]; !ok {
			cfg.Features[name] = Feature{}
		}
	}
	return cfg, nil
}
func (s Store) Load() (cfg Configuration, err error) {
	err = s.transaction(false, func(tx *bolt.Tx) error { var e error; cfg, e = readConfig(tx); return e })
	return
}

func PathKey(path string) string {
	path = filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
func Contains(parent, child string) bool {
	rel, err := filepath.Rel(PathKey(parent), PathKey(child))
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
func Overlaps(a, b string) bool { return a != "" && b != "" && (Contains(a, b) || Contains(b, a)) }

func Directory(path string) (string, error) {
	if !filepath.IsAbs(path) {
		return "", errors.New("폴더의 전체 경로를 선택하세요.")
	}
	real, err := filepath.EvalSymlinks(filepath.Clean(path))
	if err != nil {
		return "", err
	}
	info, err := os.Stat(real)
	if err != nil {
		return "", err
	}
	if !info.IsDir() {
		return "", errors.New("선택한 위치가 폴더가 아닙니다.")
	}
	if runtime.GOOS == "windows" && PathKey(path) != PathKey(real) {
		return "", errors.New("연결 지점 대신 실제 폴더를 선택하세요.")
	}
	return filepath.Clean(real), nil
}

func ValidateFeature(name string, f Feature, cfg Configuration, vault string) (Feature, error) {
	valid := false
	for _, k := range Kinds {
		if k == name {
			valid = true
		}
	}
	if !valid {
		return f, errors.New("알 수 없는 서비스입니다.")
	}
	if name != "health" {
		f.AlertURL = ""
	}
	if name != "media" {
		f.MediaInterface = ""
		f.MediaPrefix = ""
	}
	if !ValidAlertURL(f.AlertURL) {
		return f, errors.New("원격 알림을 받을 HTTPS 주소를 입력하세요.")
	}
	if !f.Enabled {
		return f, nil
	}
	if name == "health" {
		if f.Folder == "" || len(f.MoreFolders) > 25 {
			return f, errors.New("감시할 드라이브 또는 폴더를 1~26개 선택하세요.")
		}
		locations := []string{}
		seen := map[string]bool{}
		for _, value := range f.Locations() {
			path, e := Directory(strings.TrimSpace(value))
			if e != nil {
				return f, e
			}
			if !seen[PathKey(path)] {
				locations = append(locations, path)
				seen[PathKey(path)] = true
			}
		}
		f.Folder, f.MoreFolders, f.Peer, f.Account, f.Address = locations[0], locations[1:], "", "", ""
		return f, nil // Capacity probes never enumerate files or publish the selected paths.
	}
	f.MoreFolders = nil
	var err error
	f.Folder, err = Directory(strings.TrimSpace(f.Folder))
	if err != nil {
		return f, err
	}
	if name == "backup" || name == "sync" || name == "verify" {
		if f.Peer != "" {
			f.Peer, err = Directory(strings.TrimSpace(f.Peer))
			if err != nil {
				return f, err
			}
		}
		if name == "backup" && f.Peer == "" {
			return f, errors.New("백업할 원본 폴더를 선택하세요.")
		}
		if name == "verify" && f.Peer == "" {
			return f, errors.New("샘플을 복원해 읽고 지울 점검 폴더를 선택하세요.")
		}
		if Overlaps(f.Peer, f.Folder) {
			return f, errors.New("원본과 대상은 서로 포함하지 않는 폴더여야 합니다.")
		}
	} else {
		f.Peer = ""
	}
	for _, path := range []string{f.Folder, f.Peer} {
		if path == "" {
			continue
		}
		if Overlaps(vault, path) {
			return f, errors.New("보호된 프로그램 설정 폴더는 데이터 위치로 사용할 수 없습니다.")
		}
		if runtime.GOOS == "windows" {
			for _, env := range []string{"SystemRoot", "ProgramFiles", "ProgramFiles(x86)", "ProgramData"} {
				p := os.Getenv(env)
				if p != "" && Overlaps(p, path) {
					return f, errors.New("Windows 또는 프로그램 설치 폴더는 사용할 수 없습니다.")
				}
			}
		}
		for id, other := range cfg.Features {
			if id == name || id == "health" || !other.Enabled {
				continue
			}
			if name == "verify" || id == "verify" {
				// The verification source may be the backup repository. Work files and
				// private backup objects must never be published by another feature.
				if ((name == "verify" && path == f.Folder && id == "backup" && PathKey(path) == PathKey(other.Folder)) ||
					(id == "verify" && name == "backup" && path == f.Folder && PathKey(path) == PathKey(other.Folder))) && !Overlaps(path, other.Peer) {
					continue
				}
				if Overlaps(path, other.Folder) || Overlaps(path, other.Peer) {
					return f, errors.New("복원 점검 폴더와 다른 서비스의 데이터 위치를 분리하세요.")
				}
				continue
			}
			if (name == "vpn" || id == "vpn" || name == "backup" && path == f.Folder || id == "backup" || name == "sync" && id == "photos" || name == "photos" && id == "sync") && Overlaps(path, other.Folder) {
				return f, fmt.Errorf("%s 서비스의 보관 폴더와 다른 위치를 고르세요.", id)
			}
			if (name == "vpn" || name == "backup" && path == f.Folder || name == "photos" && id == "sync") && Overlaps(path, other.Peer) {
				return f, fmt.Errorf("%s 서비스의 원본과 다른 위치를 고르세요.", id)
			}
		}
	}
	return f, nil
}

// Change serializes competing administrators and rejects a form opened against stale settings.
func (s Store) Change(name string, feature Feature, revision uint64, apply func(Feature, Feature) error) error {
	var previous Feature
	applied := false
	result := s.transaction(true, func(tx *bolt.Tx) error {
		cfg, err := readConfig(tx)
		if err != nil {
			return err
		}
		if cfg.Revision != revision {
			return errors.New("설정이 다른 창에서 바뀌었습니다. 새로 고친 뒤 다시 저장하세요.")
		}
		feature, err = ValidateFeature(name, feature, cfg, s.Directory)
		if err != nil {
			return err
		}
		old := cfg.Features[name]
		feature.Configured = true
		cfg.Features[name] = feature
		cfg.Revision++
		raw, err := json.Marshal(cfg)
		if err != nil {
			return err
		}
		bucket, err := tx.CreateBucketIfNotExists([]byte("settings"))
		if err != nil {
			return err
		}
		if err = bucket.Put([]byte("configuration"), raw); err != nil {
			return err
		}
		if apply != nil {
			if err = apply(old, feature); err != nil {
				return err
			}
			previous = old
			applied = true
		}
		return nil
	})
	if result != nil && applied {
		return errors.Join(result, apply(feature, previous))
	}
	return result
}

func Unique() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
