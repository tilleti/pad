package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSetLabelSavesDirtyBufferFirst(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("one")
	e.step(ws, AutosaveDelay)
	d.Buf.Type(" two") // not yet autosaved
	ws.SetLabel(d, "proj")
	want := filepath.Join(e.dirs.Pool, "proj", d.ID+".txt")
	if got := readFile(t, want); got != "one two" {
		t.Fatalf("labelled file holds %q (status %q)", got, ws.Status)
	}
	if d.Label != "proj" || ws.Status != "Label: proj" {
		t.Errorf("label %q status %q", d.Label, ws.Status)
	}
	// Autosave keeps writing to the new place.
	d.Buf.Type("!")
	e.step(ws, AutosaveDelay)
	if got := readFile(t, want); got != "one two!" {
		t.Errorf("autosave wrote %q", got)
	}
	if n := len(e.scratches()); n != 1 {
		t.Errorf("%d scratch files, want 1", n)
	}
	// Empty input removes the label.
	ws.SetLabel(d, "")
	if d.Label != "" || ws.Status != "Label removed" {
		t.Errorf("label %q status %q", d.Label, ws.Status)
	}
	if got := readFile(t, filepath.Join(e.dirs.Pool, d.ID+".txt")); got != "one two!" {
		t.Errorf("root file holds %q", got)
	}
}

func TestSetLabelInvalid(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("x")
	e.step(ws, AutosaveDelay)
	for _, bad := range []string{"A", "a b", "a/b", "trash", "../x", "abcdefghijklmnopqrstuvwxyz0123456789"} {
		ws.SetLabel(d, bad)
		if ws.Status != LabelHelp || d.Label != "" {
			t.Errorf("%q: status %q label %q", bad, ws.Status, d.Label)
		}
	}
}

func TestSetLabelNeverWrittenScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	ws.SetLabel(d, "later")
	if d.Label != "later" || len(e.scratches()) != 0 {
		t.Fatalf("label %q, %d files", d.Label, len(e.scratches()))
	}
	d.Buf.Type("hello")
	e.step(ws, AutosaveDelay)
	sc := e.scratches()
	if len(sc) != 1 || sc[0].Label != "later" {
		t.Fatalf("scratches %+v", sc)
	}
}

func TestSetLabelChangedElsewhere(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("mine")
	e.step(ws, AutosaveDelay)
	p := e.scratches()[0].Path
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(p, []byte("theirs, longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws.SetLabel(d, "proj")
	if ws.Status != "Changed elsewhere; not moved" || d.Label != "" {
		t.Errorf("status %q label %q", ws.Status, d.Label)
	}
	if got := readFile(t, p); got != "theirs, longer" {
		t.Errorf("file holds %q", got)
	}
}

func TestSetLabelDestExists(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("mine")
	e.step(ws, AutosaveDelay)
	dst := filepath.Join(e.dirs.Pool, "proj", d.ID+".txt")
	if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dst, []byte("squatter"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws.SetLabel(d, "proj")
	if d.Label != "" || readFile(t, dst) != "squatter" {
		t.Errorf("status %q label %q", ws.Status, d.Label)
	}
}

func TestSetLabelAndPinOnFileTab(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("n.txt", "x")
	ws := e.start(path)
	ws.SetLabel(ws.ActiveDoc(), "proj")
	if ws.Status != "Labels are for scratches" {
		t.Errorf("status %q", ws.Status)
	}
	ws.TogglePin(ws.ActiveDoc())
	if ws.Status != "Pins are for scratches" {
		t.Errorf("status %q", ws.Status)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

func TestTogglePin(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	ws.TogglePin(d) // empty and never written
	if d.Pinned || ws.Status != "Nothing to pin yet: type something first" {
		t.Errorf("pinned %v status %q", d.Pinned, ws.Status)
	}
	d.Buf.Type("note") // never written: pin saves it first
	ws.TogglePin(d)
	if !d.Pinned || ws.Status != "Pinned" {
		t.Fatalf("pinned %v status %q", d.Pinned, ws.Status)
	}
	if got := readFile(t, filepath.Join(e.dirs.Pool, d.ID+".pin.txt")); got != "note" {
		t.Errorf("pinned file holds %q", got)
	}
	d.Buf.Type("!") // autosave follows the rename
	e.step(ws, AutosaveDelay)
	if got := readFile(t, filepath.Join(e.dirs.Pool, d.ID+".pin.txt")); got != "note!" {
		t.Errorf("autosave wrote %q", got)
	}
	d.Buf.Type("?") // dirty when unpinned: saved first
	ws.TogglePin(d)
	if d.Pinned || ws.Status != "Unpinned" {
		t.Fatalf("pinned %v status %q", d.Pinned, ws.Status)
	}
	if got := readFile(t, filepath.Join(e.dirs.Pool, d.ID+".txt")); got != "note!?" {
		t.Errorf("unpinned file holds %q", got)
	}
	if n := len(e.scratches()); n != 1 {
		t.Errorf("%d scratch files, want 1", n)
	}
}

func TestPinChangedElsewhere(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("mine")
	e.step(ws, AutosaveDelay)
	p := e.scratches()[0].Path
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(p, []byte("theirs, longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws.TogglePin(d)
	if ws.Status != "Changed elsewhere; not moved" || d.Pinned {
		t.Errorf("status %q pinned %v", ws.Status, d.Pinned)
	}
}

func TestMoveRefusedForConflictTab(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("mine")
	e.step(ws, AutosaveDelay)
	d.halted = true // as after a conflict whose text stayed in the copy
	ws.SetLabel(d, "proj")
	if ws.Status != "Cannot change: this tab's text is in a conflict copy" || d.Label != "" {
		t.Errorf("status %q label %q", ws.Status, d.Label)
	}
	ws.TogglePin(d)
	if d.Pinned || ws.Status != "Cannot change: this tab's text is in a conflict copy" {
		t.Errorf("status %q pinned %v", ws.Status, d.Pinned)
	}
}

func TestLabelAndPinSurviveRestart(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("keep me")
	e.step(ws, AutosaveDelay)
	ws.SetLabel(d, "proj")
	ws.TogglePin(d)
	id := d.ID
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	docs := ws2.Docs()
	if len(docs) != 1 || docs[0].ID != id || text(docs[0]) != "keep me" || docs[0].Label != "proj" || !docs[0].Pinned {
		t.Fatalf("restored %d tabs, status %q", len(docs), ws2.Status)
	}
	// A crash right after a move restores too.
	docs[0].Buf.Type("!")
	e.step(ws2, AutosaveDelay)
	e.crash(ws2)
	ws3 := e.start()
	if d3 := ws3.ActiveDoc(); text(d3) != "keep me!" || d3.Label != "proj" {
		t.Errorf("after crash: %q label %q", text(d3), d3.Label)
	}
}
