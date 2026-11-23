package atomic

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func tempsIn(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		if strings.Contains(e.Name(), ".tmp-") {
			out = append(out, e.Name())
		}
	}
	return out
}

func TestWriteAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := WriteFile(p, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteFile(p, []byte("two two"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(p)
	if !bytes.Equal(got, []byte("two two")) {
		t.Fatalf("got %q", got)
	}
	if n := tempsIn(t, dir); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}

func TestEmptyAndLarge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b")
	for _, d := range [][]byte{{}, bytes.Repeat([]byte("x"), 3<<20)} {
		if err := WriteFile(p, d, 0o600); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(p)
		if !bytes.Equal(got, d) {
			t.Fatalf("len %d != %d", len(got), len(d))
		}
	}
}

func TestCleanupOnFailure(t *testing.T) {
	dir := t.TempDir()
	// Target is a non-empty directory: rename must fail.
	target := filepath.Join(dir, "d")
	if err := os.MkdirAll(filepath.Join(target, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	o := Options{Sync: true, RenameBudget: 50 * time.Millisecond}
	if _, err := WriteFileOpts(target, []byte("data"), 0o644, o); err == nil {
		t.Fatal("expected error")
	}
	if n := tempsIn(t, dir); len(n) != 0 {
		t.Fatalf("leftover temps after failure: %v", n)
	}
	// Missing parent dir: fails before creating anything.
	if err := WriteFile(filepath.Join(dir, "nope", "f"), []byte("x"), 0o644); err == nil {
		t.Fatal("expected error for missing dir")
	}
}

func TestPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	p := filepath.Join(t.TempDir(), "p")
	if err := WriteFile(p, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Fatalf("new file mode %v", fi.Mode().Perm())
	}
	// Existing target's mode wins over the perm argument.
	os.Chmod(p, 0o600)
	if err := WriteFile(p, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("overwrite mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestConflictDetection(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c")
	st, err := WriteFileOpts(p, []byte("hello"), 0o644, DefaultOptions)
	if err != nil {
		t.Fatal(err)
	}
	if ch, err := Changed(p, st.Record); err != nil || ch {
		t.Fatalf("fresh write: changed=%v err=%v", ch, err)
	}
	// Touch only: not a change.
	later := time.Now().Add(time.Hour)
	os.Chtimes(p, later, later)
	if ch, _ := Changed(p, st.Record); ch {
		t.Fatal("touch reported as change")
	}
	// Same size, different bytes, mtime restored to the recorded one except for
	// being different: must be caught by hash.
	os.WriteFile(p, []byte("HELLO"), 0o644)
	if ch, _ := Changed(p, st.Record); !ch {
		t.Fatal("same-size edit missed")
	}
	// Different size.
	os.WriteFile(p, []byte("hello world"), 0o644)
	if ch, _ := Changed(p, st.Record); !ch {
		t.Fatal("size change missed")
	}
	// Snapshot round trip, then delete.
	rec, data, err := Snapshot(p)
	if err != nil || string(data) != "hello world" {
		t.Fatal(err, data)
	}
	os.Remove(p)
	if ch, err := Changed(p, rec); err != nil || !ch {
		t.Fatalf("deleted: changed=%v err=%v", ch, err)
	}
}

func TestNoSync(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n")
	if _, err := WriteFileOpts(p, []byte("x"), 0o644, Options{}); err != nil {
		t.Fatal(err)
	}
}
