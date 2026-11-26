package store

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

func mustRead(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestWriteNewAndOverwrite(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	st1, err := Write(p, []byte("one"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	st2, err := Write(p, []byte("two two"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, p); got != "two two" {
		t.Fatalf("got %q", got)
	}
	if st1 == st2 || st2.Size != 7 {
		t.Fatalf("stamps: %+v %+v", st1, st2)
	}
	if _, rs, _ := Read(p); rs.Hash != st2.Hash || rs.Size != st2.Size {
		t.Fatalf("Write stamp %+v does not match Read stamp %+v", st2, rs)
	}
	if n := tempsIn(t, dir); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}

func TestWriteEmptyAndLarge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "b")
	for _, d := range [][]byte{{}, bytes.Repeat([]byte("x"), 3<<20)} {
		if _, err := Write(p, d, 0o600); err != nil {
			t.Fatal(err)
		}
		got, _, err := Read(p)
		if err != nil || !bytes.Equal(got, d) {
			t.Fatalf("len %d != %d (%v)", len(got), len(d), err)
		}
	}
}

func TestWriteKeepsMode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix permission bits")
	}
	p := filepath.Join(t.TempDir(), "p")
	if _, err := Write(p, []byte("x"), 0o640); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o640 {
		t.Fatalf("new file mode %v", fi.Mode().Perm())
	}
	if err := os.Chmod(p, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(p, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
	if fi, _ := os.Stat(p); fi.Mode().Perm() != 0o600 {
		t.Fatalf("overwrite mode %v, want 0600", fi.Mode().Perm())
	}
}

func TestWriteCleansTempOnFailure(t *testing.T) {
	old := RenameBudget
	RenameBudget = 50 * time.Millisecond
	defer func() { RenameBudget = old }()

	dir := t.TempDir()
	// Target is a non-empty directory: the rename must fail.
	target := filepath.Join(dir, "d")
	if err := os.MkdirAll(filepath.Join(target, "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(target, []byte("data"), 0o644); err == nil {
		t.Fatal("expected error")
	}
	if n := tempsIn(t, dir); len(n) != 0 {
		t.Fatalf("leftover temps after failure: %v", n)
	}
	// Missing parent directory: fails before creating anything.
	if _, err := Write(filepath.Join(dir, "nope", "f"), []byte("x"), 0o644); err == nil {
		t.Fatal("expected error for missing dir")
	}
}

func TestWriteReadOnlyDir(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs unix permissions and a non-root user")
	}
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o700)
	if _, err := Write(filepath.Join(dir, "f"), []byte("x"), 0o644); err == nil {
		t.Fatal("expected error")
	}
	if n := tempsIn(t, dir); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}

func TestCheck(t *testing.T) {
	p := filepath.Join(t.TempDir(), "c")
	st, err := Write(p, []byte("hello"), 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if s, _, err := Check(p, st); err != nil || s != Unchanged {
		t.Fatalf("fresh write: %v %v", s, err)
	}

	// Touch only: Unchanged, with the new mtime in the returned stamp.
	later := time.Now().Add(time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, later, later); err != nil {
		t.Fatal(err)
	}
	s, ns, err := Check(p, st)
	if err != nil || s != Unchanged {
		t.Fatalf("touch: %v %v", s, err)
	}
	if !ns.ModTime.Equal(later) || ns.Hash != st.Hash {
		t.Fatalf("touch stamp not updated: %+v", ns)
	}
	if s, _, _ := Check(p, ns); s != Unchanged {
		t.Fatal("updated stamp should be Unchanged")
	}

	// Same size, different bytes.
	if err := os.WriteFile(p, []byte("HELLO"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, cur, _ := Check(p, st); s != Changed || cur.Hash == st.Hash {
		t.Fatalf("same-size edit: %v", s)
	}
	// Different size.
	if err := os.WriteFile(p, []byte("hello world"), 0o644); err != nil {
		t.Fatal(err)
	}
	if s, _, _ := Check(p, st); s != Changed {
		t.Fatalf("size change: %v", s)
	}

	// Missing.
	os.Remove(p)
	if s, _, err := Check(p, st); err != nil || s != Missing {
		t.Fatalf("deleted: %v %v", s, err)
	}
}

func TestSafeWriteNormal(t *testing.T) {
	p := filepath.Join(t.TempDir(), "n.txt")
	// New file, zero stamp, absent target: plain write.
	r, err := SafeWrite(p, []byte("v1"), 0o644, Stamp{})
	if err != nil || r.Conflict || r.Missing || r.Stamp.IsZero() {
		t.Fatalf("%+v %v", r, err)
	}
	r2, err := SafeWrite(p, []byte("v2"), 0o644, r.Stamp)
	if err != nil || r2.Conflict || r2.Missing {
		t.Fatalf("%+v %v", r2, err)
	}
	if mustRead(t, p) != "v2" {
		t.Fatal("not written")
	}
	// A touch behind our back is not a conflict.
	later := time.Now().Add(time.Hour)
	os.Chtimes(p, later, later)
	r3, err := SafeWrite(p, []byte("v3"), 0o644, r2.Stamp)
	if err != nil || r3.Conflict || mustRead(t, p) != "v3" {
		t.Fatalf("touch treated as conflict: %+v %v", r3, err)
	}
}

func TestSafeWriteExternalChange(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "doc.md")
	r, _ := SafeWrite(p, []byte("mine"), 0o644, Stamp{})
	if err := os.WriteFile(p, []byte("theirs!"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := SafeWrite(p, []byte("my edit"), 0o644, r.Stamp)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Conflict || res.ConflictPath == "" || res.Missing {
		t.Fatalf("%+v", res)
	}
	if mustRead(t, p) != "theirs!" {
		t.Fatal("original was modified")
	}
	if mustRead(t, res.ConflictPath) != "my edit" {
		t.Fatal("conflict copy has wrong content")
	}
	base := filepath.Base(res.ConflictPath)
	if !strings.HasPrefix(base, "doc.conflict-") || !strings.HasSuffix(base, ".md") {
		t.Fatalf("name %q", base)
	}
	if _, rs, _ := Read(res.ConflictPath); rs.Hash != res.Stamp.Hash {
		t.Fatal("result stamp is not the conflict copy's")
	}
}

func TestSafeWriteMissing(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "gone.txt")
	r, _ := SafeWrite(p, []byte("x"), 0o644, Stamp{})
	os.Remove(p)
	res, err := SafeWrite(p, []byte("y"), 0o644, r.Stamp)
	if err != nil || !res.Missing || res.Conflict {
		t.Fatalf("%+v %v", res, err)
	}
	ents, _ := os.ReadDir(dir)
	if len(ents) != 0 {
		t.Fatalf("something was written: %v", ents)
	}
	// The caller's re-save is a plain Write.
	if _, err := Write(p, []byte("y"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSafeWriteZeroStampOntoExisting(t *testing.T) {
	p := filepath.Join(t.TempDir(), "exists.txt")
	os.WriteFile(p, []byte("precious"), 0o644)
	res, err := SafeWrite(p, []byte("new"), 0o644, Stamp{})
	if err != nil || !res.Conflict {
		t.Fatalf("%+v %v", res, err)
	}
	if mustRead(t, p) != "precious" {
		t.Fatal("existing file clobbered")
	}
}

func TestConflictNameCollision(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "f.txt")
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	want := []string{"f.conflict-20260102-030405.txt", "f.conflict-20260102-030405-2.txt", "f.conflict-20260102-030405-3.txt"}
	for _, w := range want {
		cp, err := conflictPath(p, now)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Base(cp) != w {
			t.Fatalf("got %q want %q", filepath.Base(cp), w)
		}
		os.WriteFile(cp, nil, 0o644)
	}
	if cp, _ := conflictPath(filepath.Join(dir, "noext"), now); filepath.Base(cp) != "noext.conflict-20260102-030405" {
		t.Fatalf("no ext: %q", cp)
	}
	if cp, _ := conflictPath(filepath.Join(dir, ".bashrc"), now); filepath.Base(cp) != ".bashrc.conflict-20260102-030405" {
		t.Fatalf("dotfile: %q", cp)
	}
	if cp, _ := conflictPath(filepath.Join(dir, "a.tar.gz"), now); filepath.Base(cp) != "a.tar.conflict-20260102-030405.gz" {
		t.Fatalf("multi ext: %q", cp)
	}
}

func TestSweepTemps(t *testing.T) {
	dir := t.TempDir()
	old := time.Now().Add(-48 * time.Hour)
	mk := func(name string, mt time.Time) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(p, mt, mt)
	}
	mk(".a.txt.tmp-111", old)
	mk(".b.tmp-222", old)
	mk(".c.txt.tmp-333", time.Now()) // fresh: kept
	mk("a.txt", old)                 // not a temp: kept
	mk("tmp-1", old)                 // not a temp: kept
	if err := os.MkdirAll(filepath.Join(dir, ".sub", ".d.tmp-1"), 0o755); err != nil {
		t.Fatal(err)
	}
	mk(filepath.Join(".sub", ".e.tmp-1"), old) // non-recursive: kept

	n, err := SweepTemps(dir, 24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	for _, keep := range []string{".c.txt.tmp-333", "a.txt", "tmp-1", filepath.Join(".sub", ".e.tmp-1")} {
		if _, err := os.Stat(filepath.Join(dir, keep)); err != nil {
			t.Fatalf("%s should remain: %v", keep, err)
		}
	}
}
