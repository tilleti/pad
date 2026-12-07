package lsp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMirrorPathsAndWrite(t *testing.T) {
	m := Mirrors{Root: filepath.Join(t.TempDir(), "lsp", "scratch")}
	id := "20261207-abc123"
	if got, want := m.Path(id, ".go"), filepath.Join(m.Root, id, id+".go"); got != want {
		t.Errorf("Path = %q, want %q", got, want)
	}
	p, err := m.Write(id, ".go", []byte("package main\n"))
	if err != nil || p != m.Path(id, ".go") {
		t.Fatalf("Write = %q, %v", p, err)
	}
	if b, _ := os.ReadFile(p); string(b) != "package main\n" {
		t.Errorf("content %q", b)
	}
	// Rewriting replaces it; a language change leaves only the new file.
	if _, err := m.Write(id, ".py", []byte("x = 1\n")); err != nil {
		t.Fatal(err)
	}
	ents, _ := os.ReadDir(m.Dir(id))
	if len(ents) != 1 || ents[0].Name() != id+".py" {
		t.Errorf("mirror folder holds %v", ents)
	}
	// No temp files remain.
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp") {
			t.Errorf("leftover temp file %s", e.Name())
		}
	}
	// A server's own files in the folder (a cache) are not touched by Write.
	os.MkdirAll(filepath.Join(m.Dir(id), ".cache"), 0o755)
	if _, err := m.Write(id, ".py", []byte("x = 2\n")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(m.Dir(id), ".cache")); err != nil {
		t.Error("Write removed a folder it does not own")
	}
}

func TestMirrorOwner(t *testing.T) {
	m := Mirrors{Root: filepath.Join(t.TempDir(), "scratch")}
	id := "abc"
	if got, ok := m.Owner(m.Path(id, ".go")); !ok || got != id {
		t.Errorf("Owner = %q, %v", got, ok)
	}
	if got, ok := m.Owner(filepath.Join(m.Dir(id), "sub", "x.go")); !ok || got != id {
		t.Errorf("nested Owner = %q, %v", got, ok)
	}
	for _, p := range []string{m.Root, filepath.Join(m.Root, "..", "other", "x.go"), "/etc/passwd", filepath.Join(filepath.Dir(m.Root), "scratch2", "a.go")} {
		if got, ok := m.Owner(p); ok {
			t.Errorf("Owner(%q) = %q, want none", p, got)
		}
	}
}

func TestMirrorRemoveAndSweep(t *testing.T) {
	m := Mirrors{Root: filepath.Join(t.TempDir(), "scratch")}
	for _, id := range []string{"a1", "b2", "c3"} {
		if _, err := m.Write(id, ".go", []byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Remove("a1"); err != nil {
		t.Fatal(err)
	}
	if err := m.Remove("a1"); err != nil {
		t.Errorf("removing a missing mirror: %v", err)
	}
	if _, err := os.Stat(m.Dir("a1")); err == nil {
		t.Error("a1 still exists")
	}
	for _, bad := range []string{"", "..", "x/y"} {
		if m.Remove(bad) == nil {
			t.Errorf("Remove(%q) should refuse", bad)
		}
	}
	n, err := m.Sweep(func(id string) bool { return id == "b2" })
	if err != nil || n != 1 {
		t.Errorf("Sweep = %d, %v", n, err)
	}
	if _, err := os.Stat(m.Dir("b2")); err != nil {
		t.Error("b2 should be kept")
	}
	if _, err := os.Stat(m.Dir("c3")); err == nil {
		t.Error("c3 should be swept")
	}
	// A missing root is fine.
	if n, err := (Mirrors{Root: filepath.Join(t.TempDir(), "none")}).Sweep(func(string) bool { return false }); n != 0 || err != nil {
		t.Errorf("Sweep of nothing = %d, %v", n, err)
	}
}
