package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

func (e *appEnv) writeReal(name, content string) string {
	e.t.Helper()
	p := filepath.Join(e.root, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func (e *appEnv) bottom() string { return e.rows()[7] }

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// answers are the keys tried against every prompt: only y/Y say yes.
var noKeys = map[string]api.KeyEvent{
	"n": {Key: api.KeyRune, Text: "n"}, "Esc": {Key: api.KeyEsc}, "Enter": {Key: api.KeyEnter},
	"x": {Key: api.KeyRune, Text: "x"}, "Ctrl+Y": {Key: api.KeyRune, Text: "y", Mods: api.ModCtrl},
}

func TestSaveAsOverwritePrompt(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  api.KeyEvent
		yes  bool
	}{
		{"y", api.KeyEvent{Key: api.KeyRune, Text: "y"}, true},
		{"Y", api.KeyEvent{Key: api.KeyRune, Text: "Y"}, true},
		{"n", noKeys["n"], false}, {"Esc", noKeys["Esc"], false}, {"Enter", noKeys["Enter"], false},
		{"x", noKeys["x"], false}, {"Ctrl+Y", noKeys["Ctrl+Y"], false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newAppEnv(t)
			dest := e.writeReal("exists.txt", "old")
			e.typ("fresh text")
			e.a.RunCommand("file.save-as")
			e.a.prompt.text = []rune(dest)
			e.send(key(api.KeyEnter, 0))
			want := dest + " exists. Overwrite? (y/N)"
			if !strings.Contains(e.bottom(), want) {
				t.Fatalf("bottom row %q, want %q", e.bottom(), want)
			}
			if read(t, dest) != "old" {
				t.Fatal("overwritten before answering")
			}
			e.send(tc.key)
			if e.a.prompt != nil {
				t.Error("prompt still open")
			}
			d := e.ws.ActiveDoc()
			if tc.yes {
				if read(t, dest) != "fresh text" || d.Kind != app.File || d.Path != dest {
					t.Errorf("dest %q kind %v", read(t, dest), d.Kind)
				}
			} else if read(t, dest) != "old" || d.Kind != app.Scratch {
				t.Errorf("cancel wrote: dest %q kind %v", read(t, dest), d.Kind)
			}
		})
	}
}

func TestSaveAsOpenElsewhereRefusedWithoutAsking(t *testing.T) {
	root := t.TempDir()
	other := filepath.Join(root, "open.txt")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, other)
	e.send(ctrlKey("n"))
	e.typ("hi")
	e.a.RunCommand("file.save-as")
	e.a.prompt.text = []rune(other)
	e.send(key(api.KeyEnter, 0))
	if e.a.prompt != nil || !strings.Contains(e.bottom(), "open.txt is open in another tab; close it first") {
		t.Errorf("prompt %v bottom %q", e.a.prompt, e.bottom())
	}
}

func deleteScratchOnDisk(t *testing.T, e *appEnv) {
	t.Helper()
	e.typ("precious")
	e.clock.Advance(app.AutosaveDelay + time.Second)
	e.ws.Settle()
	files := e.scratchFiles()
	if len(files) != 1 {
		t.Fatalf("pool files %v", files)
	}
	if err := os.Remove(files[0]); err != nil {
		t.Fatal(err)
	}
	e.ws.FocusLost()
	e.typ("!")
	e.clock.Advance(app.AutosaveDelay + time.Second)
	e.ws.Settle()
	e.send(api.ResizeEvent{})
	if !e.ws.ActiveDoc().Missing() {
		t.Fatal("scratch not marked missing")
	}
}

func TestSaveDeletedScratchAsks(t *testing.T) {
	for name, tc := range map[string]struct {
		key api.KeyEvent
		yes bool
	}{
		"y": {api.KeyEvent{Key: api.KeyRune, Text: "y"}, true},
		"n": {noKeys["n"], false}, "Esc": {noKeys["Esc"], false}, "Enter": {noKeys["Enter"], false},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAppEnv(t)
			deleteScratchOnDisk(t, e)
			e.send(ctrlKey("s"))
			if !strings.Contains(e.bottom(), "Deleted on disk. Save it again? (y/N)") {
				t.Fatalf("bottom %q", e.bottom())
			}
			if len(e.scratchFiles()) != 0 {
				t.Fatal("written before answering")
			}
			e.send(tc.key)
			e.ws.Settle()
			if got := len(e.scratchFiles()); tc.yes && got != 1 || !tc.yes && got != 0 {
				t.Errorf("pool files = %d", got)
			}
			if d := e.ws.ActiveDoc(); d.Missing() == tc.yes {
				t.Errorf("missing = %v", d.Missing())
			}
		})
	}
}

func TestCloseDeletedScratchStillWritesWithoutAsking(t *testing.T) {
	e := newAppEnv(t)
	deleteScratchOnDisk(t, e)
	e.a.RunCommand("tab.close")
	if e.a.prompt != nil {
		t.Fatal("close asked a question")
	}
	files := e.scratchFiles()
	if len(files) != 1 || read(t, files[0]) != "precious!" {
		t.Errorf("text not written back on close: %v", files)
	}
}

func TestFileDeletePrompt(t *testing.T) {
	for name, tc := range map[string]struct {
		key api.KeyEvent
		yes bool
	}{
		"y": {api.KeyEvent{Key: api.KeyRune, Text: "y"}, true},
		"n": {noKeys["n"], false}, "Esc": {noKeys["Esc"], false}, "Enter": {noKeys["Enter"], false},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "doomed.txt")
			if err := os.WriteFile(path, []byte("body"), 0o644); err != nil {
				t.Fatal(err)
			}
			e := newAppEnv(t, path)
			e.typ("X")
			e.send(key(api.KeyF1, 0))
			e.typ("file: delete")
			e.send(key(api.KeyEnter, 0))
			if !strings.Contains(e.bottom(), "Delete "+path+"? (y/N)") {
				t.Fatalf("bottom %q", e.bottom())
			}
			if _, err := os.Stat(path); err != nil {
				t.Fatal("deleted before answering")
			}
			e.send(tc.key)
			_, err := os.Stat(path)
			if tc.yes {
				if err == nil || len(e.ws.Docs()) != 1 || e.ws.ActiveDoc().Kind != app.Scratch {
					t.Errorf("not deleted: err %v docs %d", err, len(e.ws.Docs()))
				}
				if !strings.Contains(e.bottom(), "Deleted doomed.txt (copy kept in PAD state)") {
					t.Errorf("bottom %q", e.bottom())
				}
				ents, _ := os.ReadDir(filepath.Join(e.ws.StateDir(), "deleted"))
				if len(ents) != 1 || read(t, filepath.Join(e.ws.StateDir(), "deleted", ents[0].Name())) != "Xbody" {
					t.Errorf("kept copy wrong: %v", ents)
				}
			} else if err != nil || e.ws.ActiveDoc().Path != path {
				t.Errorf("cancel changed something: %v", err)
			}
		})
	}
}

func TestFileDeleteOnScratchAndChangedFile(t *testing.T) {
	e := newAppEnv(t)
	e.typ("keep")
	e.a.RunCommand("file.delete")
	e.a.Draw(e.sc)
	if e.a.prompt != nil || !strings.Contains(e.bottom(), "Use Scratch: Delete for scratches") {
		t.Errorf("scratch: prompt %v bottom %q", e.a.prompt, e.bottom())
	}

	path := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(path, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	e = newAppEnv(t, path)
	if err := os.WriteFile(path, []byte("changed elsewhere"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.a.RunCommand("file.delete")
	e.a.Draw(e.sc)
	if e.a.prompt != nil || !strings.Contains(e.bottom(), "Changed on disk; not deleted") {
		t.Errorf("changed: prompt %v bottom %q", e.a.prompt, e.bottom())
	}
}
