package library

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func put(t *testing.T, folder, name, text string, stamp time.Time) {
	t.Helper()
	p := filepath.Join(folder, filepath.FromSlash(name))
	must(t, os.MkdirAll(filepath.Dir(p), 0700))
	must(t, os.WriteFile(p, []byte(text), 0600))
	must(t, os.Chtimes(p, stamp, stamp))
}
func content(t *testing.T, p, want string) {
	t.Helper()
	b, e := os.ReadFile(p)
	must(t, e)
	if string(b) != want {
		t.Fatalf("%s: got %q", filepath.Base(p), b)
	}
}
func TestNASRound(t *testing.T) {
	home := t.TempDir()
	dir := func(name string) string { p := filepath.Join(home, name); must(t, os.Mkdir(p, 0700)); return p }
	now := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	st := Store{dir("database")}
	folder := map[string]string{}
	for _, k := range Kinds {
		folder[k] = dir(k)
	}
	staging := dir("receive")
	other := dir("paired")
	t.Run("independent persistent settings", func(t *testing.T) {
		cfg, e := st.Load()
		must(t, e)
		if len(cfg.Features) != len(Kinds) || cfg.Revision != 0 {
			t.Fatal(cfg)
		}
		for i, k := range Kinds {
			if cfg.Features[k].Folder != "" || cfg.Features[k].Enabled {
				t.Fatal("preset", k)
			}
			f := Feature{Folder: folder[k], Enabled: true}
			if k == "verify" {
				f.Peer = dir("restore-check-work")
			}
			if k == "backup" {
				f.Peer = staging
			}
			if k == "sync" {
				f.Peer = other
			}
			if k == "media" {
				f.Address = "192.168.2.100"
			}
			must(t, st.Change(k, f, uint64(i), nil))
		}
		cfg, e = st.Load()
		must(t, e)
		revision := uint64(len(Kinds))
		if cfg.Revision != revision {
			t.Fatal(cfg.Revision)
		}
		for _, k := range Kinds {
			f := cfg.Features[k]
			if !f.Enabled || !f.Configured || f.Folder != folder[k] {
				t.Fatal(k, f)
			}
		}
		if e = st.Change("backup", Feature{}, 1, nil); e == nil {
			t.Fatal("stale revision")
		}
		if e = st.Change("files", Feature{Enabled: true, Folder: st.Directory}, revision, nil); e == nil {
			t.Fatal("vault overlap")
		}
		if e = st.Change("files", Feature{Enabled: true, Folder: folder["backup"]}, revision, nil); e == nil {
			t.Fatal("version store exposed")
		}
		if e = st.Change("files", Feature{}, revision, func(a, b Feature) error { return fmt.Errorf("share unavailable") }); e == nil {
			t.Fatal("ignored failure")
		}
		cfg, e = st.Load()
		must(t, e)
		if cfg.Revision != revision || !cfg.Features["files"].Enabled {
			t.Fatal("uncommitted settings")
		}
		f := cfg.Features["files"]
		f.Enabled = false
		must(t, st.Change("files", f, revision, nil))
		cfg, e = st.Load()
		must(t, e)
		if cfg.Features["files"].Folder != folder["files"] || cfg.Features["files"].Enabled || !cfg.Features["photos"].Enabled {
			t.Fatal("cross-service change")
		}
	})
	t.Run("DLNA catalog and seek", func(t *testing.T) {
		put(t, folder["media"], "공연 & 음악.mp4", "0123456789", now)
		put(t, folder["media"], "notes.txt", "private", now)
		srv := httptest.NewUnstartedServer(nil)
		base := "http://" + srv.Listener.Addr().String()
		m, e := NewMedia(folder["media"], base, netip.MustParsePrefix("127.0.0.0/8"))
		must(t, e)
		defer m.Root.Close()
		srv.Config.Handler = m
		srv.Start()
		defer srv.Close()
		resp, e := http.Get(base + "/description.xml")
		must(t, e)
		b, e := io.ReadAll(resp.Body)
		resp.Body.Close()
		must(t, e)
		if resp.StatusCode != 200 || !bytes.Contains(b, []byte(deviceType)) {
			t.Fatal("missing device description")
		}
		req, e := http.NewRequest(http.MethodPost, base+"/control/directory", strings.NewReader(`<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/"><s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1"><ObjectID>0</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag><StartingIndex>0</StartingIndex><RequestedCount>10</RequestedCount></u:Browse></s:Body></s:Envelope>`))
		must(t, e)
		req.Header.Set("SOAPACTION", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
		resp, e = http.DefaultClient.Do(req)
		must(t, e)
		var soap struct {
			Result string `xml:"Body>BrowseResponse>Result"`
		}
		must(t, xml.NewDecoder(resp.Body).Decode(&soap))
		resp.Body.Close()
		var didl struct {
			Items []struct {
				Title string `xml:"title"`
				URL   string `xml:"res"`
			} `xml:"item"`
		}
		must(t, xml.Unmarshal([]byte(soap.Result), &didl))
		if len(didl.Items) != 1 || didl.Items[0].Title != "공연 & 음악.mp4" {
			t.Fatal(didl)
		}
		req, e = http.NewRequest("GET", didl.Items[0].URL, nil)
		must(t, e)
		req.Header.Set("Range", "bytes=2-5")
		resp, e = http.DefaultClient.Do(req)
		must(t, e)
		b, e = io.ReadAll(resp.Body)
		resp.Body.Close()
		must(t, e)
		if resp.StatusCode != 206 || string(b) != "2345" {
			t.Fatalf("range %d %q", resp.StatusCode, b)
		}
	})
	t.Run("photo import and repeat", func(t *testing.T) {
		p := folder["photos"]
		put(t, p, "Incoming/폰/가족.jpg", "JPEG bytes", now)
		put(t, p, "Incoming/폰/memo.txt", "ignore", now)
		n, e := ImportPhotos(p, st.Directory)
		must(t, e)
		if n != 1 {
			t.Fatal(n)
		}
		n, e = ImportPhotos(p, st.Directory)
		must(t, e)
		if n != 0 {
			t.Fatal("duplicate import", n)
		}
		files, e := filepath.Glob(filepath.Join(p, "Albums", now.Format("2006"), now.Format("01"), "*.jpg"))
		must(t, e)
		if len(files) != 1 {
			t.Fatal(files)
		}
		content(t, files[0], "JPEG bytes")
	})
	t.Run("PC upload and versioned restore", func(t *testing.T) {
		pc := dir("pc")
		local := dir("client-state")
		dst := dir("restored")
		put(t, pc, "A/원고.txt", "v1", now)
		device, e := UploadBackup(pc, staging, local)
		must(t, e)
		id1, e := Backup(staging, folder["backup"])
		must(t, e)
		put(t, pc, "A/원고.txt", "version two", now.Add(time.Minute))
		again, e := UploadBackup(pc, staging, local)
		must(t, e)
		if device != again {
			t.Fatal("client ID changed")
		}
		id2, e := Backup(staging, folder["backup"])
		must(t, e)
		if id2 == id1 {
			t.Fatal("missing version")
		}
		unchanged, e := Backup(staging, folder["backup"])
		must(t, e)
		if unchanged != id2 {
			t.Fatal("redundant snapshot")
		}
		must(t, os.Remove(filepath.Join(pc, "A", "원고.txt")))
		_, e = UploadBackup(pc, staging, local)
		must(t, e)
		id3, e := Backup(staging, folder["backup"])
		must(t, e)
		if id3 == id2 {
			t.Fatal("missing deletion")
		}
		for _, want := range []struct{ id, text string }{{id1, "v1"}, {id2, "version two"}} {
			p, e := Restore(folder["backup"], want.id, dst)
			must(t, e)
			content(t, filepath.Join(p, device, "A", "원고.txt"), want.text)
		}
		ids, e := SnapshotIDs(folder["backup"])
		must(t, e)
		if len(ids) != 3 {
			t.Fatal(ids)
		}
	})
	t.Run("two way sync and conflict recovery", func(t *testing.T) {
		left, right := folder["sync"], other
		put(t, left, "a.txt", "first", now)
		put(t, right, "b.txt", "right", now)
		must(t, Sync(left, right, st.Directory))
		content(t, filepath.Join(right, "a.txt"), "first")
		content(t, filepath.Join(left, "b.txt"), "right")
		put(t, left, "a.txt", "edit L", now.Add(time.Minute))
		put(t, right, "a.txt", "edit R", now.Add(2*time.Minute))
		must(t, Sync(left, right, st.Directory))
		content(t, filepath.Join(right, "a.txt"), "edit L")
		for _, p := range []string{left, right} {
			m, e := filepath.Glob(filepath.Join(p, "a.conflict-*.txt"))
			must(t, e)
			if len(m) != 1 {
				t.Fatal(m)
			}
			content(t, m[0], "edit R")
		}
		must(t, os.Remove(filepath.Join(left, "b.txt")))
		must(t, Sync(left, right, st.Directory))
		if _, e := os.Stat(filepath.Join(right, "b.txt")); !os.IsNotExist(e) {
			t.Fatal(e)
		}
		recovery, e := filepath.Glob(filepath.Join(st.Directory, "sync-recovery", "*", "*", "b.txt"))
		must(t, e)
		if len(recovery) != 1 {
			t.Fatal(recovery)
		}
		content(t, recovery[0], "right")
	})
}
