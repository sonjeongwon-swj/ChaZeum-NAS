package library

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"
)

// ShadowPolicy is keyed by the Windows volume GUID. Drive letters can be reassigned.
type ShadowPolicy struct {
	Volume   string    `json:"volume"`
	Hours    int       `json:"hours"`
	Next     time.Time `json:"next"`
	Last     time.Time `json:"last"`
	Snapshot string    `json:"snapshot,omitempty"`
	Problem  string    `json:"problem,omitempty"`
}

func (s Store) ShadowPolicies() (map[string]ShadowPolicy, error) {
	policies := make(map[string]ShadowPolicy)
	err := s.transaction(false, func(tx *bolt.Tx) error {
		b := tx.Bucket([]byte("vss-schedules"))
		if b == nil {
			return nil
		}
		return b.ForEach(func(k, v []byte) error {
			var policy ShadowPolicy
			if err := json.Unmarshal(v, &policy); err != nil {
				return err
			}
			policies[string(k)] = policy
			return nil
		})
	})
	return policies, err
}

// Callers hold the server's interprocess VSS lock across schedule changes and creation.
func (s Store) SaveShadowPolicy(policy ShadowPolicy) error {
	if policy.Volume == "" || (policy.Hours != 0 && policy.Hours != 1 && policy.Hours != 6 && policy.Hours != 24) {
		return errors.New("스냅샷 간격은 끄기, 1시간, 6시간, 24시간 중에서 선택하세요.")
	}
	raw, err := json.Marshal(policy)
	if err != nil {
		return err
	}
	return s.transaction(true, func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte("vss-schedules"))
		if err != nil {
			return err
		}
		return b.Put([]byte(strings.ToLower(policy.Volume)), raw)
	})
}
