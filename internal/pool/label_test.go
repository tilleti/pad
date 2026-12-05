package pool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestValidLabel(t *testing.T) {
	good := []string{"a", "proj", "my-proj_2", "0", strings.Repeat("x", 32)}
	bad := []string{"", "Proj", "a b", "a/b", `a\b`, "a.b", ".hidden", "trash", "é", strings.Repeat("x", 33), "..", "a:b"}
	for _, s := range good {
		if !ValidLabel(s) {
			t.Errorf("ValidLabel(%q) = false", s)
		}
	}
	for _, s := range bad {
		if ValidLabel(s) {
			t.Errorf("ValidLabel(%q) = true", s)
		}
	}
	p := newTestPool(t)
	if _, _, err := p.CreateIn("Bad", ".txt", nil); !errors.Is(err, ErrBadLabel) {
		t.Errorf("CreateIn bad label: %v", err)
	}
	s, st := mustCreate(t, p, "", "x")
	if _, err := p.SetLabel(s.ID, "trash", st); !errors.Is(err, ErrBadLabel) {
		t.Errorf("SetLabel trash: %v", err)
	}
}

func TestParseNamePin(t *testing.T) {
	id := "00000000000000000000000001"
	cases := []struct {
		name             string
		ext              string
		pinned, conflict bool
		ok               bool
	}{
		{id + ".txt", ".txt", false, false, true},
		{id + ".pin.txt", ".txt", true, false, true},
		{id + ".pin", ".pin", false, false, true}, // extension ".pin", not pinned
		{id + ".pin.pin", ".pin", true, false, true},
		{id + ".conflict-20261122-120000.md", ".md", false, true, true},
		{id + ".pin.conflict-20261122-120000.md", ".md", true, true, true},
		{id + ".pin.", "", false, false, false},
		{id + ".pin.a.b", "", false, false, false},
	}
	for _, c := range cases {
		_, ext, pinned, conflict, ok := parseName(c.name)
		if ok != c.ok || ext != c.ext || pinned != c.pinned || conflict != c.conflict {
			t.Errorf("parseName(%q) = %q %v %v %v", c.name, ext, pinned, conflict, ok)
		}
	}
}

func TestListAndGetAcrossLabels(t *testing.T) {
	p := newTestPool(t)
	root, _ := mustCreate(t, p, ".txt", "root")
	lab, _, err := p.CreateIn("alpha", ".md", []byte("labelled"))
	if err != nil {
		t.Fatal(err)
	}
	pin, st := mustCreate(t, p, ".go", "pinned")
	if _, err := p.SetPinned(pin.ID, true, st); err != nil {
		t.Fatal(err)
	}
	// Things that must be ignored.
	for _, d := range []string{"trash", ".hidden", "Bad Name", "deep"} {
		if err := os.MkdirAll(filepath.Join(p.Root(), d), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.Root(), d, "00000000000000000000000009.txt"), []byte("no"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(p.Root(), "alpha", "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p.Root(), "alpha", "nested", "00000000000000000000000009.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}

	all, err := p.List()
	if err != nil {
		t.Fatal(err)
	}
	// "deep" is a valid label so its file counts; trash, dot and invalid do not.
	var got []string
	for _, s := range all {
		got = append(got, s.Label+"|"+s.ID[len(s.ID)-4:]+"|"+s.Ext)
		if s.Pinned != (s.ID == pin.ID) {
			t.Errorf("Pinned wrong for %+v", s)
		}
	}
	if len(all) != 4 || all[3].Label != "deep" {
		t.Fatalf("List = %v", got)
	}
	if all[0].ID != pin.ID || all[1].ID != lab.ID || all[2].ID != root.ID {
		t.Errorf("order: %v", got)
	}
	g, err := p.Get(lab.ID)
	if err != nil || g.Label != "alpha" || g.Path != lab.Path || g.Title != "labelled" {
		t.Errorf("Get labelled = %+v, %v", g, err)
	}
	g, err = p.Get(pin.ID)
	if err != nil || !g.Pinned || g.Ext != ".go" {
		t.Errorf("Get pinned = %+v, %v", g, err)
	}
	if _, err := p.Get("00000000000000000000000009"); err != nil {
		t.Errorf("Get in 'deep' label: %v", err) // valid folder
	}
	if _, err := p.Get("0000000000000000000000000a"); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get missing: %v", err)
	}
	labels, err := p.Labels()
	if err != nil || strings.Join(labels, ",") != "alpha,deep" {
		t.Errorf("Labels = %v, %v", labels, err)
	}
}

func TestGetDuplicateIDIsDeterministic(t *testing.T) {
	p := newTestPool(t)
	s, _ := mustCreate(t, p, ".txt", "root copy")
	for _, l := range []string{"b", "a"} {
		if err := os.MkdirAll(filepath.Join(p.Root(), l), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p.Root(), l, s.ID+".txt"), []byte(l), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	g, err := p.Get(s.ID)
	if err != nil || g.Label != "" {
		t.Fatalf("root should win: %+v, %v", g, err)
	}
	if err := os.Remove(s.Path); err != nil {
		t.Fatal(err)
	}
	g, err = p.Get(s.ID)
	if err != nil || g.Label != "a" {
		t.Fatalf("then first label by name: %+v, %v", g, err)
	}
	all, _ := p.List()
	if len(all) != 2 {
		t.Errorf("List shows both copies, got %d", len(all))
	}
}

func TestSetLabel(t *testing.T) {
	t.Run("move, move back, folder 0700", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, ".md", "# hi")
		got, err := p.SetLabel(s.ID, "proj", st)
		if err != nil {
			t.Fatal(err)
		}
		if got.Label != "proj" || got.Path != filepath.Join(p.Root(), "proj", s.ID+".md") || got.Title != "# hi" {
			t.Errorf("got %+v", got)
		}
		if _, err := os.Stat(s.Path); !errors.Is(err, os.ErrNotExist) {
			t.Error("old file remains")
		}
		if fi, err := os.Stat(filepath.Join(p.Root(), "proj")); err != nil || !fi.IsDir() {
			t.Fatal("label folder missing")
		} else if !isWindows() && fi.Mode().Perm() != 0o700 {
			t.Errorf("folder perm %v", fi.Mode().Perm())
		}
		// The old stamp still matches after a rename, so Save is clean.
		if res, err := p.Save(s.ID, []byte("# hi 2"), st); err != nil || res.Conflict || res.Missing {
			t.Errorf("Save after move = %+v, %v", res, err)
		}
		got, err = p.SetLabel(s.ID, "", st)
		if err == nil || !errors.Is(err, ErrChanged) {
			t.Fatalf("stale stamp after Save: %v", err)
		}
		_, st2, _ := p.Read(s.ID)
		got, err = p.SetLabel(s.ID, "", st2)
		if err != nil || got.Label != "" || got.Path != s.Path {
			t.Errorf("back to root: %+v, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(p.Root(), "proj")); err != nil {
			t.Error("emptied label folder should stay")
		}
	})
	t.Run("idempotent", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		if got, err := p.SetLabel(s.ID, "", st); err != nil || got.Path != s.Path {
			t.Errorf("root->root: %+v, %v", got, err)
		}
		if _, err := p.SetLabel(s.ID, "a", st); err != nil {
			t.Fatal(err)
		}
		if got, err := p.SetLabel(s.ID, "a", st); err != nil || got.Label != "a" {
			t.Errorf("a->a: %+v, %v", got, err)
		}
		if _, err := os.Stat(filepath.Join(p.Root(), "a", s.ID+".txt")); err != nil {
			t.Error(err)
		}
	})
	t.Run("changed on disk", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		time.Sleep(10 * time.Millisecond)
		if err := os.WriteFile(s.Path, []byte("edited elsewhere"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.SetLabel(s.ID, "a", st); !errors.Is(err, ErrChanged) {
			t.Fatalf("err = %v, want ErrChanged", err)
		}
		if _, err := os.Stat(s.Path); err != nil {
			t.Error("file moved despite ErrChanged")
		}
		if _, err := os.Stat(filepath.Join(p.Root(), "a")); err == nil {
			t.Error("folder created despite ErrChanged")
		}
	})
	t.Run("destination exists is never overwritten", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "ours")
		dir := filepath.Join(p.Root(), "a")
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		dst := filepath.Join(dir, s.ID+".txt")
		if err := os.WriteFile(dst, []byte("theirs"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := p.SetLabel(s.ID, "a", st); !errors.Is(err, ErrDestExists) {
			t.Fatalf("err = %v", err)
		}
		if b, _ := os.ReadFile(dst); string(b) != "theirs" {
			t.Errorf("dst overwritten: %q", b)
		}
		if b, _ := os.ReadFile(s.Path); string(b) != "ours" {
			t.Errorf("src damaged: %q", b)
		}
	})
	t.Run("missing", func(t *testing.T) {
		p := newTestPool(t)
		s, st := mustCreate(t, p, "", "x")
		_ = os.Remove(s.Path)
		if _, err := p.SetLabel(s.ID, "a", st); !errors.Is(err, ErrNotFound) {
			t.Errorf("err = %v", err)
		}
	})
}

func TestSetPinned(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, ".md", "note")
	got, err := p.SetPinned(s.ID, true, st)
	if err != nil || !got.Pinned || filepath.Base(got.Path) != s.ID+".pin.md" || got.Ext != ".md" {
		t.Fatalf("pin: %+v, %v", got, err)
	}
	if got, err := p.SetPinned(s.ID, true, st); err != nil || !got.Pinned {
		t.Errorf("pin again: %+v, %v", got, err)
	}
	// Combined with a label, in either order, and with SetExt.
	got, err = p.SetLabel(s.ID, "proj", st)
	if err != nil || got.Path != filepath.Join(p.Root(), "proj", s.ID+".pin.md") || !got.Pinned || got.Label != "proj" {
		t.Fatalf("label pinned: %+v, %v", got, err)
	}
	got, err = p.SetExt(s.ID, ".go", st)
	if err != nil || filepath.Base(got.Path) != s.ID+".pin.go" || got.Label != "proj" {
		t.Fatalf("ext pinned: %+v, %v", got, err)
	}
	// Writes keep working on the pinned, labelled file.
	if res, err := p.Save(s.ID, []byte("new"), st); err != nil || res.Conflict || res.Missing {
		t.Fatalf("Save = %+v, %v", res, err)
	}
	data, st2, err := p.Read(s.ID)
	if err != nil || string(data) != "new" {
		t.Fatalf("Read = %q, %v", data, err)
	}
	got, err = p.SetPinned(s.ID, false, st2)
	if err != nil || got.Pinned || got.Path != filepath.Join(p.Root(), "proj", s.ID+".go") {
		t.Fatalf("unpin: %+v, %v", got, err)
	}
	// Refusals.
	if _, err := p.SetPinned(s.ID, true, st); !errors.Is(err, ErrChanged) {
		t.Errorf("stale stamp: %v", err)
	}
	pinnedName := filepath.Join(p.Root(), "proj", s.ID+".pin.go")
	if err := os.WriteFile(pinnedName, []byte("theirs"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetPinned(s.ID, true, st2); !errors.Is(err, ErrDestExists) {
		t.Errorf("dest exists: %v", err)
	}
	if b, _ := os.ReadFile(pinnedName); string(b) != "theirs" {
		t.Errorf("dest overwritten: %q", b)
	}
	if _, err := p.SetPinned("nope", true, st); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
}

func TestConflictCopyOfPinnedLabelled(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, ".txt", "a")
	if _, err := p.SetLabel(s.ID, "proj", st); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetPinned(s.ID, true, st); err != nil {
		t.Fatal(err)
	}
	time.Sleep(10 * time.Millisecond)
	cur, _ := p.Get(s.ID)
	if err := os.WriteFile(cur.Path, []byte("elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := p.Save(s.ID, []byte("ours"), st)
	if err != nil || !res.Conflict {
		t.Fatalf("Save = %+v, %v", res, err)
	}
	if base := filepath.Base(res.ConflictPath); !strings.HasPrefix(base, s.ID+".pin.conflict-") || filepath.Dir(res.ConflictPath) != filepath.Dir(cur.Path) {
		t.Errorf("conflict copy %q", res.ConflictPath)
	}
	all, _ := p.List()
	var conflicts int
	for _, x := range all {
		if x.Conflict {
			conflicts++
			if x.Label != "proj" {
				t.Errorf("conflict label %q", x.Label)
			}
		}
	}
	if conflicts != 1 {
		t.Errorf("%d conflict copies listed", conflicts)
	}
	if g, err := p.Get(s.ID); err != nil || g.Conflict || g.Path != cur.Path {
		t.Errorf("Get returned %+v, %v", g, err)
	}
}

func TestDeleteLabelledPinned(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, ".md", "bye")
	if _, err := p.SetLabel(s.ID, "proj", st); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetPinned(s.ID, true, st); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	trash := filepath.Join(p.Root(), "trash", s.ID+".pin.md")
	if b, err := os.ReadFile(trash); err != nil || string(b) != "bye" {
		t.Fatalf("trash file: %q, %v", b, err)
	}
	if _, err := p.Get(s.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Get after delete: %v", err)
	}
	// Trash is not a label and not listed.
	if labels, _ := p.Labels(); strings.Join(labels, ",") != "proj" {
		t.Errorf("Labels = %v", labels)
	}
	if all, _ := p.List(); len(all) != 0 {
		t.Errorf("List = %v", all)
	}
	// A clash gets .dupN before the pin marker.
	s2 := filepath.Join(p.Root(), "proj", s.ID+".pin.md")
	if err := os.WriteFile(s2, []byte("again"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(s.ID); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(filepath.Join(p.Root(), "trash", s.ID+".dup2.pin.md")); err != nil || string(b) != "again" {
		t.Errorf("dup trash: %q, %v", b, err)
	}
	if b, _ := os.ReadFile(trash); string(b) != "bye" {
		t.Errorf("first trash file overwritten: %q", b)
	}
}

func TestRestoreIn(t *testing.T) {
	p := newTestPool(t)
	s, _, err := p.CreateIn("proj", ".md", []byte("x"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(s.Path); err != nil {
		t.Fatal(err)
	}
	res, err := p.RestoreIn(s.ID, "proj", true, ".md", []byte("back"))
	if err != nil || res.Conflict {
		t.Fatalf("RestoreIn = %+v, %v", res, err)
	}
	g, err := p.Get(s.ID)
	if err != nil || !g.Pinned || g.Label != "proj" {
		t.Errorf("Get = %+v, %v", g, err)
	}
	res, err = p.RestoreIn(s.ID, "proj", true, ".md", []byte("again"))
	if err != nil || !res.Conflict {
		t.Errorf("second RestoreIn = %+v, %v; want conflict copy", res, err)
	}
	if _, err := p.RestoreIn(s.ID, "BAD", false, ".md", nil); !errors.Is(err, ErrBadLabel) {
		t.Errorf("bad label: %v", err)
	}
}

func TestPromoteLabelledPinned(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, ".txt", "hello")
	if _, err := p.SetLabel(s.ID, "proj", st); err != nil {
		t.Fatal(err)
	}
	if _, err := p.SetPinned(s.ID, true, st); err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "out.txt")
	if _, err := p.Promote(s.ID, dest, []byte("hello")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Get(s.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("pool copy remains: %v", err)
	}
}
