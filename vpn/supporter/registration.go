// Package supporter records an optional supporter acknowledgement for this Windows user.
package supporter

import (
	"crypto/ed25519"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

//go:embed publisher.pub
var publishedKey string

const trialDays = 30
const messagePrefix = "ChaZeumNAS/supporter/v1\n"

var mailbox = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+(?:\\.[A-Za-z0-9!#$%&'*+/=?^_`{|}~-]+)*$")
var domainLabel = regexp.MustCompile("^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$")
var invalidRegistration = errors.New("시리얼과 발급 이메일이 일치하는지 확인하세요.")

func emailDigest(email string) (string, error) {
	email = strings.Trim(email, " ")
	for i := 0; i < len(email); i++ {
		if email[i] > 127 {
			return "", errors.New("영문 이메일 주소를 입력하세요.")
		}
	}
	local, domain, found := strings.Cut(email, "@")
	domain = strings.ToLower(domain)
	labels := strings.Split(domain, ".")
	if !found || len(email) > 254 || len(local) > 64 || !mailbox.MatchString(local) || len(labels) < 2 {
		return "", errors.New("발급받은 이메일 주소를 입력하세요.")
	}
	for _, label := range labels {
		if !domainLabel.MatchString(label) {
			return "", errors.New("이메일의 도메인을 확인하세요.")
		}
	}
	hash := sha256.Sum256([]byte(local + "@" + domain))
	return hex.EncodeToString(hash[:]), nil
}

type Store struct {
	Path string
	Key  ed25519.PublicKey
}

func Local() (Store, error) {
	dir, err := os.UserCacheDir()
	if err != nil {
		return Store{}, err
	}
	key, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(publishedKey))
	if err != nil || len(key) != ed25519.PublicKeySize {
		return Store{}, errors.New("후원 등록 확인 키를 읽지 못했습니다.")
	}
	return Store{filepath.Join(dir, "ChaZeumNAS", "supporter", "registration.db"), key}, nil
}

type Status struct {
	Mode string
	Days int
}

func (s Status) Label() string {
	switch s.Mode {
	case "trial":
		return fmt.Sprintf("체험 %d일 남음", s.Days)
	case "supporter":
		return "후원자 등록 완료"
	default:
		return "무료 이용"
	}
}

func (s Store) valid(digest, serial string) bool {
	encoded, ok := strings.CutPrefix(serial, "CZ1-")
	if !ok || len(digest) != 64 || len(encoded) != 86 || len(s.Key) != ed25519.PublicKeySize {
		return false
	}
	sig, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	return err == nil && ed25519.Verify(s.Key, []byte(messagePrefix+digest), sig)
}

func (s Store) Status(now time.Time) (Status, error) {
	return s.record(now, "", "")
}

func (s Store) Register(now time.Time, email, serial string) (Status, error) {
	digest, err := emailDigest(email)
	if err != nil {
		return Status{}, err
	}
	serial = strings.TrimSpace(serial)
	if !s.valid(digest, serial) {
		return Status{}, invalidRegistration
	}
	return s.record(now, digest, serial)
}

func (s Store) record(now time.Time, digest, serial string) (Status, error) {
	if err := os.MkdirAll(filepath.Dir(s.Path), 0700); err != nil {
		return Status{}, err
	}
	db, err := bolt.Open(s.Path, 0600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return Status{}, err
	}
	defer db.Close()
	status := Status{Mode: "free"}
	err = db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte("registration-v1"))
		if err != nil {
			return err
		}
		start := b.Get([]byte("started"))
		if start == nil {
			start = []byte(strconv.FormatInt(now.Unix(), 10))
			if err = b.Put([]byte("started"), start); err != nil {
				return err
			}
		}
		if serial != "" {
			if err = b.Put([]byte("email-sha256"), []byte(digest)); err != nil {
				return err
			}
			if err = b.Put([]byte("serial"), []byte(serial)); err != nil {
				return err
			}
		}
		if s.valid(string(b.Get([]byte("email-sha256"))), string(b.Get([]byte("serial")))) {
			status.Mode = "supporter"
		} else if first, e := strconv.ParseInt(string(start), 10, 64); e == nil {
			end := time.Unix(first, 0).Add(trialDays * 24 * time.Hour)
			if now.Before(end) {
				remaining := end.Sub(now)
				status = Status{"trial", min(trialDays, int((remaining-1)/(24*time.Hour))+1)}
			}
		}
		return nil
	})
	return status, err
}
