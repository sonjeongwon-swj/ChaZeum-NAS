package library

import (
	"encoding/json"
	"time"

	bolt "go.etcd.io/bbolt"
)

type Status struct {
	Time    time.Time `json:"time"`
	Message string    `json:"message"`
	OK      bool      `json:"ok"`
}

func (s Store) Report(name, message string, ok bool) error {
	return s.transaction(true, func(tx *bolt.Tx) error {
		b, e := tx.CreateBucketIfNotExists([]byte("activity"))
		if e != nil {
			return e
		}
		raw, e := json.Marshal(Status{time.Now().UTC(), message, ok})
		if e != nil {
			return e
		}
		return b.Put([]byte(name), raw)
	})
}
func (s Store) Last(name string) (status Status, err error) {
	err = s.transaction(false, func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("activity"))
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(name))
		if raw == nil {
			return nil
		}
		return json.Unmarshal(raw, &status)
	})
	return
}

func (s Store) MarkPreviousVPN(active bool) error {
	return s.transaction(true, func(tx *bolt.Tx) error {
		b, e := tx.CreateBucketIfNotExists([]byte("migration"))
		if e != nil {
			return e
		}
		if b.Get([]byte("vpn")) != nil {
			return nil
		}
		val := byte(0)
		if active {
			val = 1
		}
		return b.Put([]byte("vpn"), []byte{val})
	})
}
func (s Store) LegacyVPN() bool {
	active := false
	_ = s.transaction(false, func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("migration"))
		if b != nil {
			v := b.Get([]byte("vpn"))
			active = len(v) == 1 && v[0] == 1
		}
		return nil
	})
	return active
}
