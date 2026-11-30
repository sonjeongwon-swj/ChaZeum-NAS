package library

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func TestAlarmTLSAndTransitionRetry(t *testing.T) {
	var mu sync.Mutex
	var states []string
	first := true
	rec := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.TLS == nil || r.Method != http.MethodPost || r.URL.Path != "/fixture" {
			t.Error("wrong transport")
		}
		var v map[string]string
		if json.NewDecoder(r.Body).Decode(&v) != nil || len(v) != 4 || v["event"] != "health" || v["source"] != "ChaZeum NAS" {
			t.Error("unexpected payload")
		}
		states = append(states, v["state"])
		if first {
			first = false
			w.WriteHeader(503)
			return
		}
		w.WriteHeader(204)
	}))
	defer rec.Close()
	st := Store{t.TempDir()}
	send := func(w bool) error {
		return st.SendAlarm(context.Background(), rec.URL+"/fixture", "health", w, rec.Client().Transport)
	}
	if !ValidAlertURL(rec.URL) || ValidAlertURL("http://localhost/x") || ValidAlertURL("https://name:pass@localhost/x") {
		t.Fatal("invalid URL validation")
	}
	if err := send(false); err != nil {
		t.Fatal(err)
	}
	if err := send(true); err == nil {
		t.Fatal("ignored service failure")
	}
	for _, warn := range []bool{true, true, false, false} {
		if err := send(warn); err != nil {
			t.Fatal(err)
		}
	}
	mu.Lock()
	defer mu.Unlock()
	if len(states) != 3 || states[0] != "warning" || states[1] != "warning" || states[2] != "recovered" {
		t.Fatal(states)
	}
}
