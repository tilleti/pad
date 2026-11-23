package pool

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/store"
)

// counterReader yields 0,1,2,... so "random" bytes are deterministic.
type counterReader struct{ n byte }

func (c *counterReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = c.n
		c.n++
	}
	return len(p), nil
}

// newTestPool returns a pool in a temp dir whose clock advances 1 s per call.
func newTestPool(t *testing.T) *Pool {
	t.Helper()
	p, err := Open(filepath.Join(t.TempDir(), "pool"))
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	p.now = func() time.Time { clock = clock.Add(time.Second); return clock }
	p.rnd = &counterReader{}
	return p
}

func mustCreate(t *testing.T, p *Pool, ext, text string) (Scratch, store.Stamp) {
	t.Helper()
	s, st, err := p.Create(ext, []byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return s, st
}

func TestNewID(t *testing.T) {
	now := time.UnixMilli(1700000000123)
	id, err := NewID(now, bytes.NewReader(make([]byte, 10)))
	if err != nil {
		t.Fatal(err)
	}
	if len(id) != 26 || !IsID(id) {
		t.Fatalf("bad id %q", id)
	}
	if strings.Trim(id, alphabet) != "" || id != strings.ToLower(id) {
		t.Fatalf("id %q has characters outside the alphabet", id)
	}
	if !strings.HasSuffix(id, strings.Repeat("0", 16)) {
		t.Errorf("zero random bits should give 16 zeros, got %q", id)
	}
	if _, err := NewID(now, bytes.NewReader([]byte{1, 2})); err == nil {
		t.Error("short random source should fail")
	}
	// Known vector: ms=0, all-ones random -> time part 0, random part all 'z'.
	id, _ = NewID(time.UnixMilli(0), bytes.NewReader(bytes.Repeat([]byte{0xff}, 10)))
	if id != "0000000000"+strings.Repeat("z", 16) {
		t.Errorf("vector: %q", id)
	}
	// Max 48-bit time starts with '7'.
	id, _ = NewID(time.UnixMilli(1<<48-1), bytes.NewReader(make([]byte, 10)))
	if id[0] != '7' || !IsID(id) {
		t.Errorf("max time id %q", id)
	}
	if _, err := NewID(time.UnixMilli(-1), bytes.NewReader(make([]byte, 10))); err == nil {
		t.Error("negative time should fail")
	}
}

func TestNewIDSortsAcrossMillis(t *testing.T) {
	// Later time sorts later even when the random part is smaller.
	a, _ := NewID(time.UnixMilli(1000), bytes.NewReader(bytes.Repeat([]byte{0xff}, 10)))
	b, _ := NewID(time.UnixMilli(1001), bytes.NewReader(make([]byte, 10)))
	if !(a < b) {
		t.Errorf("%s should sort before %s", a, b)
	}
	var ids []string
	for ms := int64(0); ms < 5_000_000_000_000; ms += 999_999_937 {
		id, _ := NewID(time.UnixMilli(ms), bytes.NewReader(make([]byte, 10)))
		ids = append(ids, id)
	}
	if !sort.StringsAreSorted(ids) {
		t.Error("ids not sorted by time")
	}
}

func TestPoolNewIDMonotonic(t *testing.T) {
	p, err := Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	fixed := time.UnixMilli(1700000000000)
	p.now = func() time.Time { return fixed }
	p.rnd = bytes.NewReader(make([]byte, 10)) // a second read would fail with EOF
	prev := ""
	for i := 0; i < 50; i++ {
		id, err := p.newID()
		if err != nil {
			t.Fatalf("iteration %d: %v", i, err)
		}
		if !IsID(id) || id <= prev {
			t.Fatalf("iteration %d: %q not after %q", i, id, prev)
		}
		prev = id
	}
}

func TestPoolNewIDClockBackwardsAndOverflow(t *testing.T) {
	p, _ := Open(t.TempDir())
	ms := int64(1700000005000)
	p.now = func() time.Time { return time.UnixMilli(ms) }
	p.rnd = &counterReader{}
	a, _ := p.newID()
	ms -= 3000 // clock steps back
	b, _ := p.newID()
	if b <= a {
		t.Errorf("backwards clock broke order: %s then %s", a, b)
	}
	// Overflow of the random part moves to the next millisecond.
	p.lastRand = [10]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}
	c, err := p.newID()
	if err != nil || c <= b {
		t.Errorf("overflow: %s then %s (%v)", b, c, err)
	}
}

func TestIsID(t *testing.T) {
	good := "01jdx3k9q8f2m4n6p0r1s3t5v7"
	tests := []struct {
		in   string
		want bool
	}{
		{good, true},
		{strings.ToUpper(good), false},
		{good[:25], false},
		{good + "0", false},
		{"", false},
		{"i" + good[1:], false}, // i is not in the alphabet
		{"l" + good[1:], false},
		{"o" + good[1:], false},
		{"u" + good[1:], false},
		{"8" + good[1:], false}, // overflows 48 bits
		{good[:25] + "-", false},
	}
	for _, tt := range tests {
		if got := IsID(tt.in); got != tt.want {
			t.Errorf("IsID(%q) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestOpen(t *testing.T) {
	root := filepath.Join(t.TempDir(), "a", "pool")
	p, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(p.Root()) {
		t.Errorf("root not absolute: %s", p.Root())
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		t.Fatal("root not created")
	}
}

func TestOpenSweepsOldTempsOnly(t *testing.T) {
	root := t.TempDir()
	oldT := filepath.Join(root, ".x.txt.tmp-111")
	newT := filepath.Join(root, ".y.txt.tmp-222")
	for _, f := range []string{oldT, newT} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(oldT, old, old); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(root); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(oldT); !errors.Is(err, os.ErrNotExist) {
		t.Error("old temp file should be swept")
	}
	if _, err := os.Stat(newT); err != nil {
		t.Error("fresh temp file should stay")
	}
}

func TestCreate(t *testing.T) {
	tests := []struct {
		name, ext, wantExt string
		wantErr            error
	}{
		{"default", "", ".txt", nil},
		{"custom", ".md", ".md", nil},
		{"mixed", ".Py3", ".Py3", nil},
		{"no dot", "md", "", ErrBadExt},
		{"just dot", ".", "", ErrBadExt},
		{"separator", "./x", "", ErrBadExt},
		{"backslash", `.a\b`, "", ErrBadExt},
		{"double dot", ".a.b", "", ErrBadExt},
		{"too long", "." + strings.Repeat("a", 16), "", ErrBadExt},
		{"max length", "." + strings.Repeat("a", 15), "." + strings.Repeat("a", 15), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPool(t)
			s, st, err := p.Create(tt.ext, []byte("hello\n"))
			if !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if err != nil {
				if l, _ := p.List(); len(l) != 0 {
					t.Error("failed Create left a file")
				}
				return
			}
			if s.Ext != tt.wantExt || filepath.Base(s.Path) != s.ID+tt.wantExt {
				t.Errorf("scratch %+v", s)
			}
			if s.Title != "hello" || s.Size != 6 || st.Size != 6 {
				t.Errorf("scratch %+v stamp %+v", s, st)
			}
			if filepath.Dir(s.Path) != p.Root() {
				t.Errorf("path %s not in root", s.Path)
			}
			if fi, _ := os.Stat(s.Path); fi.Mode().Perm()&0o077 != 0 && !isWindows() {
				t.Errorf("perm %v", fi.Mode().Perm())
			}
		})
	}
}

func isWindows() bool { return filepath.Separator == '\\' }

func TestListFiltersAndOrder(t *testing.T) {
	p := newTestPool(t)
	a, _ := mustCreate(t, p, "", "first")
	b, _ := mustCreate(t, p, ".md", "second")
	c, _ := mustCreate(t, p, ".py", "third")

	write := func(name, text string) {
		if err := os.WriteFile(filepath.Join(p.Root(), name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("notes.txt", "not an id")
	write(".hidden.txt", "dotfile")
	write("."+a.ID+".txt.tmp-123", "temp")
	write(a.ID, "no extension")
	write(a.ID+".a.b", "double ext")
	if err := os.MkdirAll(filepath.Join(p.Root(), "trash"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join("trash", a.ID+".txt"), "in trash")
	if err := os.MkdirAll(filepath.Join(p.Root(), "01jdx3k9q8f2m4n6p0r1s3t5v7.txt"), 0o700); err != nil {
		t.Fatal(err)
	}
	conflictName := a.ID + ".conflict-20261122-120000.txt"
	write(conflictName, "conflicted")

	got, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, filepath.Base(s.Path))
	}
	want := []string{c.ID + ".py", b.ID + ".md", a.ID + ".txt", conflictName}
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("List = %v, want %v", names, want)
	}
	if got[0].Conflict || got[1].Conflict || got[2].Conflict || !got[3].Conflict {
		t.Errorf("conflict flags wrong: %+v", got)
	}
	if got[3].ID != a.ID || got[3].Ext != ".txt" || got[3].Title != "conflicted" {
		t.Errorf("conflict entry %+v", got[3])
	}
	// Get ignores conflict copies.
	g, err := p.Get(a.ID)
	if err != nil || g.Conflict || g.Title != "first" {
		t.Errorf("Get = %+v, %v", g, err)
	}
	if _, err := p.Get("nope"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get(bad) err = %v", err)
	}
}

func TestTitle(t *testing.T) {
	long := strings.Repeat("é", 100)
	tests := []struct {
		name, text, want string
	}{
		{"empty", "", "(empty)"},
		{"blank lines only", "\n  \n\t\r\n", "(empty)"},
		{"first line", "hello\nworld", "hello"},
		{"leading blanks", "\n\n  \n  padded title  \nrest", "padded title"},
		{"crlf", "\r\nwindows title\r\nmore", "windows title"},
		{"no newline", "single", "single"},
		{"truncate runes", long, strings.Repeat("é", 80)},
		{"exactly 80", strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{"81 runes", strings.Repeat("a", 81), strings.Repeat("a", 80)},
		{"cut at 4k mid-rune", strings.Repeat("a", 4095) + "é", strings.Repeat("a", 80)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := newTestPool(t)
			s, _ := mustCreate(t, p, "", tt.text)
			if s.Title != tt.want {
				t.Errorf("Create title %q, want %q", s.Title, tt.want)
			}
			l, err := p.List()
			if err != nil || len(l) != 1 || l[0].Title != tt.want {
				t.Errorf("List = %+v, %v; want title %q", l, err, tt.want)
			}
		})
	}
	// Only the first 4 KiB is read: a title after 4 KiB of blank lines is not seen.
	p := newTestPool(t)
	s, _ := mustCreate(t, p, "", strings.Repeat("\n", 5000)+"late")
	if g, _ := p.Get(s.ID); g.Title != "(empty)" {
		t.Errorf("late title = %q", g.Title)
	}
}

func TestReadSave(t *testing.T) {
	t.Run("normal", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "v1")
		data, st, err := p.Read(s.ID)
		if err != nil || string(data) != "v1" {
			t.Fatalf("Read = %q, %v", data, err)
		}
		res, err := p.Save(s.ID, []byte("v2 longer"), st)
		if err != nil || res.Conflict || res.Missing {
			t.Fatalf("Save = %+v, %v", res, err)
		}
		got, _ := os.ReadFile(s.Path)
		if string(got) != "v2 longer" {
			t.Errorf("file = %q", got)
		}
		// The new stamp works for the next save.
		if res, err := p.Save(s.ID, []byte("v3"), res.Stamp); err != nil || res.Conflict {
			t.Errorf("second save = %+v, %v", res, err)
		}
	})
	t.Run("external change", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "v1")
		_, st, _ := p.Read(s.ID)
		if err := os.WriteFile(s.Path, []byte("edited elsewhere"), 0o600); err != nil {
			t.Fatal(err)
		}
		res, err := p.Save(s.ID, []byte("mine"), st)
		if err != nil || !res.Conflict || res.ConflictPath == "" {
			t.Fatalf("Save = %+v, %v", res, err)
		}
		if got, _ := os.ReadFile(s.Path); string(got) != "edited elsewhere" {
			t.Errorf("original overwritten: %q", got)
		}
		if got, _ := os.ReadFile(res.ConflictPath); string(got) != "mine" {
			t.Errorf("conflict copy = %q", got)
		}
		l, _ := p.List()
		if len(l) != 2 || !l[1].Conflict {
			t.Errorf("List should show the conflict copy: %+v", l)
		}
	})
	t.Run("missing", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "v1")
		_, st, _ := p.Read(s.ID)
		if err := os.Remove(s.Path); err != nil {
			t.Fatal(err)
		}
		res, err := p.Save(s.ID, []byte("mine"), st)
		if err != nil || !res.Missing {
			t.Fatalf("Save = %+v, %v", res, err)
		}
		if l, _ := p.List(); len(l) != 0 {
			t.Errorf("Save recreated a deleted file: %+v", l)
		}
		if _, _, err := p.Read(s.ID); !errors.Is(err, ErrNotFound) {
			t.Errorf("Read err = %v", err)
		}
	})
}

func TestSetExt(t *testing.T) {
	t.Run("rename", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "# hi")
		got, err := p.SetExt(s.ID, ".md", st)
		if err != nil {
			t.Fatal(err)
		}
		if got.Ext != ".md" || filepath.Base(got.Path) != s.ID+".md" || got.Title != "# hi" {
			t.Errorf("got %+v", got)
		}
		if _, err := os.Stat(s.Path); !errors.Is(err, os.ErrNotExist) {
			t.Error("old file remains")
		}
		// The old stamp still matches the renamed file (same bytes and mtime).
		if res, err := p.Save(s.ID, []byte("# hi 2"), st); err != nil || res.Conflict || res.Missing {
			t.Errorf("Save after rename = %+v, %v", res, err)
		}
	})
	t.Run("same ext is a no-op", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, ".md", "x")
		got, err := p.SetExt(s.ID, ".md", st)
		if err != nil || got.Path != s.Path {
			t.Errorf("got %+v, %v", got, err)
		}
	})
	t.Run("bad ext", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		for _, e := range []string{"", "md", ".", "../x", ".a/b"} {
			if _, err := p.SetExt(s.ID, e, st); !errors.Is(err, ErrBadExt) {
				t.Errorf("SetExt(%q) err = %v", e, err)
			}
		}
	})
	t.Run("not found", func(t *testing.T) {
		p := newTestPool(t)
		if _, err := p.SetExt("01jdx3k9q8f2m4n6p0r1s3t5v7", ".md", store.Stamp{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
	t.Run("changed on disk", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		if err := os.WriteFile(s.Path, []byte("changed behind our back"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.SetExt(s.ID, ".md", st); !errors.Is(err, ErrChanged) {
			t.Errorf("err = %v", err)
		}
		if _, err := os.Stat(s.Path); err != nil {
			t.Error("file was renamed despite the change")
		}
	})
	t.Run("target exists", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		// ".zz" sorts after ".txt", so Get still finds the original first.
		other := filepath.Join(p.Root(), s.ID+".zz")
		if err := os.WriteFile(other, []byte("squatter"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.SetExt(s.ID, ".zz", st); !errors.Is(err, ErrDestExists) {
			t.Errorf("err = %v", err)
		}
		if got, _ := os.ReadFile(other); string(got) != "squatter" {
			t.Error("existing target was overwritten")
		}
	})
}

func TestDelete(t *testing.T) {
	p := newTestPool(t)
	s, _ := mustCreate(t, p, ".md", "bye")
	if err := p.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ := p.List(); len(l) != 0 {
		t.Errorf("still listed: %+v", l)
	}
	got, err := os.ReadFile(filepath.Join(p.Root(), "trash", s.ID+".md"))
	if err != nil || string(got) != "bye" {
		t.Fatalf("trash copy = %q, %v", got, err)
	}
	if fi, _ := os.Stat(filepath.Join(p.Root(), "trash")); !isWindows() && fi.Mode().Perm() != 0o700 {
		t.Errorf("trash perm %v", fi.Mode().Perm())
	}
	if err := p.Delete(s.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("second delete err = %v", err)
	}
	// A name clash in the trash never overwrites.
	if err := os.WriteFile(filepath.Join(p.Root(), s.ID+".md"), []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(p.Root(), "trash", s.ID+".md")); string(got) != "bye" {
		t.Error("trash file overwritten")
	}
	if got, _ := os.ReadFile(filepath.Join(p.Root(), "trash", s.ID+".dup2.md")); string(got) != "again" {
		t.Errorf("dup = %q", got)
	}
}

func TestPromote(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "draft")
		dest := filepath.Join(t.TempDir(), "final.txt")
		st, err := p.Promote(s.ID, dest, []byte("final text"))
		if err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(dest); string(got) != "final text" {
			t.Errorf("dest = %q", got)
		}
		if _, err := os.Stat(s.Path); !errors.Is(err, os.ErrNotExist) {
			t.Error("pool copy not removed")
		}
		// The stamp comes from the verification read and matches disk.
		if status, _, _ := store.Check(dest, st); status != store.Unchanged {
			t.Errorf("stamp status = %v", status)
		}
		if l, _ := p.List(); len(l) != 0 {
			t.Errorf("pool still lists %+v", l)
		}
	})
	t.Run("dest exists", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "draft")
		dir := t.TempDir()
		dest := filepath.Join(dir, "final.txt")
		if err := os.WriteFile(dest, []byte("precious"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Promote(s.ID, dest, []byte("new")); !errors.Is(err, ErrDestExists) {
			t.Fatalf("err = %v", err)
		}
		if got, _ := os.ReadFile(dest); string(got) != "precious" {
			t.Error("dest overwritten")
		}
		if got, _ := os.ReadFile(s.Path); string(got) != "draft" {
			t.Error("pool copy lost")
		}
		if ents, _ := os.ReadDir(dir); len(ents) != 1 {
			t.Errorf("stray files in dest dir: %v", ents)
		}
	})
	t.Run("write fails keeps pool copy", func(t *testing.T) {
		p := newTestPool(t)
		s, _ := mustCreate(t, p, "", "draft")
		dest := filepath.Join(t.TempDir(), "no-such-dir", "final.txt")
		if _, err := p.Promote(s.ID, dest, []byte("x")); err == nil {
			t.Fatal("expected error")
		}
		if _, err := os.Stat(s.Path); err != nil {
			t.Error("pool copy removed despite failed write")
		}
	})
	t.Run("pool copy already gone", func(t *testing.T) {
		p := newTestPool(t)
		dest := filepath.Join(t.TempDir(), "f.txt")
		if _, err := p.Promote("01jdx3k9q8f2m4n6p0r1s3t5v7", dest, []byte("x")); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(dest); string(got) != "x" {
			t.Errorf("dest = %q", got)
		}
	})
}
