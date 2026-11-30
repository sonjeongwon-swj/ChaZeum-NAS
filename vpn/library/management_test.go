package library

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestFileVersionsAndAnalysis(t *testing.T) {
	source, repo, dest := t.TempDir(), t.TempDir(), t.TempDir()
	write := func(name, value string) {
		t.Helper()
		p := filepath.Join(source, name)
		if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(value), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write("자료/원본.txt", "first")
	write("다른/원본.txt", "first")
	write("same-size.txt", "other")
	write(".chazeum-internal", "hidden")
	usage, err := AnalyzeFolder(context.Background(), source)
	if err != nil || usage.Files != 3 || usage.Bytes != 15 || usage.DuplicateGroups != 1 || usage.Duplicates[0].Count != 2 {
		t.Fatalf("%+v: %v", usage, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err = AnalyzeFolder(ctx, source); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	before, err := Backup(source, repo)
	if err != nil {
		t.Fatal(err)
	}
	write("자료/원본.txt", "new content")
	if _, err = Backup(source, repo); err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(source, "자료", "원본.txt")); err != nil {
		t.Fatal(err)
	}
	rows, err := FileVersions(repo, "자료\\원본.txt")
	if err != nil || len(rows) != 2 || rows[1].ID != before {
		t.Fatal(rows, err)
	}
	all, err := FileVersions(repo, "원본.txt")
	if err != nil || len(all) != 4 {
		t.Fatal(all, err)
	}
	for _, bad := range []string{"../escape", "C:/escape", ""} {
		if _, err := FileVersions(repo, bad); err == nil {
			t.Fatal("Invalid query:", bad)
		}
		if _, err := RestoreFile(repo, before, dest, bad); err == nil {
			t.Fatal("Invalid restore:", bad)
		}
	}
	old, err := RestoreFile(repo, before, dest, "자료/원본.txt")
	if err != nil {
		t.Fatal(err)
	}
	buf, err := os.ReadFile(old)
	if err != nil || string(buf) != "first" {
		t.Fatal(string(buf), err)
	}
	saved := rows[1].Record.SHA
	if err = os.WriteFile(filepath.Join(repo, "objects", saved[:2], saved), []byte("wrong"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = RestoreFile(repo, before, dest, "자료/원본.txt"); err == nil {
		t.Fatal("damaged backup restored")
	}
	items, err := os.ReadDir(dest)
	if err != nil || len(items) != 1 {
		t.Fatal(items, err)
	}
}
