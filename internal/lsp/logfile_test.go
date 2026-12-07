package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func TestLogRotatesAtCap(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "go.log")
	l := NewLog(path, 100)
	defer l.Close()
	line := strings.Repeat("x", 39) + "\n" // 40 bytes
	for i := 0; i < 5; i++ {
		if n, err := l.Write([]byte(line)); n != len(line) || err != nil {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	cur, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	old, err := os.ReadFile(path + ".1")
	if err != nil {
		t.Fatalf("no rotation: %v", err)
	}
	// 5 lines of 40 bytes with a 100 byte cap: 2 + 2 rotated, 1 current.
	if len(cur) != 40 || len(old) != 80 {
		t.Errorf("current %d bytes, rotated %d bytes", len(cur), len(old))
	}
	// Keep going: never more than two files, never more than the cap each.
	for i := 0; i < 50; i++ {
		l.Write([]byte(line))
	}
	ents, _ := os.ReadDir(filepath.Dir(path))
	if len(ents) != 2 {
		t.Errorf("%d files in the log folder", len(ents))
	}
	for _, p := range []string{path, path + ".1"} {
		if fi, _ := os.Stat(p); fi.Size() > 100 {
			t.Errorf("%s is %d bytes", p, fi.Size())
		}
	}
}

func TestLogContinuesExistingFileAndIsConcurrent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "x.log")
	os.WriteFile(path, []byte("old\n"), 0o600)
	l := NewLog(path, 0)
	if l.Path() != path {
		t.Error("Path")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 20; j++ {
				l.Printf("line %d", j)
			}
		}()
	}
	wg.Wait()
	l.Close()
	b, _ := os.ReadFile(path)
	if !strings.HasPrefix(string(b), "old\n") || strings.Count(string(b), "pad: line") != 160 {
		t.Errorf("log content: %d bytes", len(b))
	}
}

func TestLogNeverFails(t *testing.T) {
	// A folder where a file cannot be created: writes are dropped silently.
	dir := t.TempDir()
	blocker := filepath.Join(dir, "file")
	os.WriteFile(blocker, nil, 0o600)
	l := NewLog(filepath.Join(blocker, "x.log"), 0)
	if n, err := l.Write([]byte("hi")); n != 2 || err != nil {
		t.Errorf("Write = %d, %v", n, err)
	}
}
