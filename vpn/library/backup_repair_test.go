package library

import (
	"os"
	"path/filepath"
	"testing"
)

func TestBackupSameTimeAndStorageRepair(t *testing.T) {
	source, repo, target := t.TempDir(), t.TempDir(), t.TempDir()
	file := filepath.Join(source, "자료.txt")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	backup := func() string {
		t.Helper()
		id, err := Backup(source, repo)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	restore := func(id, want string) {
		t.Helper()
		p, err := RestoreFile(repo, id, target, "자료.txt")
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(p)
		if err != nil || string(b) != want {
			t.Fatalf("restored %q, want %q: %v", b, want, err)
		}
	}
	write(file, "first")
	first := backup()
	st, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	write(file, "other")
	if err = os.Chtimes(file, st.ModTime(), st.ModTime()); err != nil {
		t.Fatal(err)
	}
	second := backup()
	if first == second {
		t.Fatal("missed an edit with preserved size and time")
	}
	restore(first, "first")
	restore(second, "other")
	versions, err := FileVersions(repo, "자료.txt")
	if err != nil || len(versions) != 2 {
		t.Fatal(versions, err)
	}
	sum := versions[0].Record.SHA
	blob := filepath.Join(repo, "objects", sum[:2], sum)
	if err = os.Remove(blob); err != nil {
		t.Fatal(err)
	}
	if id := backup(); id != second {
		t.Fatal("repair created another snapshot", id)
	}
	restore(second, "other")
	write(blob, "!")
	if id := backup(); id != second {
		t.Fatal("repair created another snapshot", id)
	}
	restore(second, "other")
}
