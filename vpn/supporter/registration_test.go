package supporter

import (
	"crypto/ed25519"
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// The fixture key is independent of the publisher. The real operator's Python
// implementation produces this exact serial from its test seed and this address.
const testPublic = "A6EHv_POEL4dcN0Y50vAmWfk1jCbpQ1fHdyGZBJVMbg"
const testSerial = "CZ1-lln1AjMsFEhSJzZ_I__1BNVAYmkpwdcOG9BZDDDDVAHZzbkyUQL16tBLK5wrAq8464BbE6MsMlgGwpwniWI8Cg"

func fixture(t *testing.T) Store {
	t.Helper()
	key, err := base64.RawURLEncoding.DecodeString(testPublic)
	if err != nil {
		t.Fatal(err)
	}
	return Store{filepath.Join(t.TempDir(), "registration.db"), ed25519.PublicKey(key)}
}

func TestTrialAndSupporter(t *testing.T) {
	st := fixture(t)
	start := time.Date(2026, 4, 1, 8, 30, 0, 0, time.UTC)
	for _, tc := range []struct {
		elapsed time.Duration
		mode    string
		days    int
	}{
		{0, "trial", 30}, {24 * time.Hour, "trial", 29}, {30*24*time.Hour - time.Second, "trial", 1},
		{30 * 24 * time.Hour, "free", 0}, {410 * 24 * time.Hour, "free", 0},
	} {
		got, err := st.Status(start.Add(tc.elapsed))
		if err != nil || got.Mode != tc.mode || got.Days != tc.days {
			t.Fatalf("%v: %+v %v", tc.elapsed, got, err)
		}
	}
	if _, err := st.Register(start, "another@example.org", testSerial); err == nil {
		t.Fatal("wrong recipient accepted")
	}
	got, err := st.Register(start, "Donor+nas@EXAMPLE.ORG", testSerial)
	if err != nil || got.Mode != "supporter" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := st.Register(start, "Donor+nas@example.org", testSerial[:70]+"x"); err == nil {
		t.Fatal("tamper accepted")
	}
	reopened := Store{st.Path, st.Key}
	got, err = reopened.Status(start.AddDate(4, 0, 0))
	if err != nil || got.Mode != "supporter" {
		t.Fatalf("lost acknowledgement: %+v %v", got, err)
	}
	data, err := os.ReadFile(st.Path)
	if err != nil || strings.Contains(string(data), "Donor+nas") {
		t.Fatal("raw recipient persisted or database unreadable")
	}
	local, err := Local()
	if err != nil || string(local.Key) == string(st.Key) || local.valid(strings.Repeat("0", 64), testSerial) {
		t.Fatal("invalid production verifier", err)
	}
}

func TestRegistrationRacesAndInput(t *testing.T) {
	st := fixture(t)
	now := time.Unix(2070000000, 0)
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if i%2 == 0 {
				_, err := st.Register(now, "Donor+nas@example.org", testSerial)
				if err != nil {
					t.Error(err)
				}
			} else if _, err := st.Status(now); err != nil {
				t.Error(err)
			}
		}(i)
	}
	wg.Wait()
	if got, err := st.Status(now); err != nil || got.Mode != "supporter" {
		t.Fatal(got, err)
	}
	for _, bad := range []string{"", "name", ".a@example.org", "a@-example.org", "a@e..org", "a@example.org\r\nBcc: a@example.org", "a@K.org"} {
		if _, err := emailDigest(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}
