package app

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestSetLanguageRenamesSavedScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("hello")
	e.step(ws, AutosaveDelay)
	old := e.scratches()[0].Path
	title := d.Title()

	ws.SetLanguage(d, ".md")
	if ws.Status != "Language set: .md" {
		t.Fatalf("status %q", ws.Status)
	}
	sc := e.scratches()
	if len(sc) != 1 || sc[0].Ext != ".md" || sc[0].ID != d.ID {
		t.Fatalf("scratches %v", sc)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("old file still there: %v", err)
	}
	if readFile(t, sc[0].Path) != "hello" || d.Title() != title || d.Ext != ".md" {
		t.Error("content, title or Ext wrong")
	}
	d.Buf.Type(" world")
	e.step(ws, AutosaveDelay)
	if got := readFile(t, sc[0].Path); got != "hello world" {
		t.Errorf("autosave after rename wrote %q", got)
	}
	if n := len(e.scratches()); n != 1 {
		t.Errorf("%d scratch files", n)
	}
}

func TestSetLanguageOnUnsavedScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	ws.SetLanguage(d, "py")
	if d.Ext != ".py" || d.ID != "" {
		t.Fatalf("ext %q id %q", d.Ext, d.ID)
	}
	d.Buf.Type("x = 1")
	e.step(ws, AutosaveDelay)
	sc := e.scratches()
	if len(sc) != 1 || sc[0].Ext != ".py" {
		t.Fatalf("scratches %v", sc)
	}
}

func TestSetLanguageSavesPendingEdits(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("one")
	e.step(ws, AutosaveDelay)
	d.Buf.Type(" two") // not yet autosaved
	ws.SetLanguage(d, "go")
	sc := e.scratches()
	if len(sc) != 1 || sc[0].Ext != ".go" {
		t.Fatalf("scratches %v (status %q)", sc, ws.Status)
	}
	if got := readFile(t, sc[0].Path); got != "one two" {
		t.Errorf("renamed file holds %q", got)
	}
}

func TestSetLanguageWithWriteInFlight(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("abc")
	ws.Tick()
	e.clock.Advance(AutosaveDelay)
	ws.Tick() // starts the first write, not yet applied
	ws.SetLanguage(d, "txt2")
	sc := e.scratches()
	if len(sc) != 1 || sc[0].Ext != ".txt2" || readFile(t, sc[0].Path) != "abc" {
		t.Fatalf("scratches %v status %q", sc, ws.Status)
	}
}

func TestSetLanguageInvalid(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("x")
	e.step(ws, AutosaveDelay)
	for _, bad := range []string{"a/b", "m d", strings.Repeat("a", 20), "."} {
		ws.SetLanguage(d, bad)
		if !strings.HasPrefix(ws.Status, "Not a valid extension: ") {
			t.Errorf("%q: status %q", bad, ws.Status)
		}
	}
	if sc := e.scratches(); sc[0].Ext != ".txt" {
		t.Errorf("renamed to %q", sc[0].Ext)
	}
}

func TestSetLanguageOnFileTab(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("n.txt", "x")
	ws := e.start(path)
	ws.SetLanguage(ws.ActiveDoc(), "md")
	if ws.Status != "Set Language works on scratches; use Save As to rename a file" {
		t.Errorf("status %q", ws.Status)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error(err)
	}
}

func TestSetLanguageChangedElsewhere(t *testing.T) {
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
	ws.SetLanguage(d, "md")
	if ws.Status != "Changed elsewhere; not renamed" {
		t.Errorf("status %q", ws.Status)
	}
	if sc := e.scratches(); len(sc) != 1 || sc[0].Ext != ".txt" || d.Ext != ".txt" {
		t.Errorf("renamed anyway: %v", sc)
	}
}

func TestSetLanguageSessionRoundTrip(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("keep me")
	e.step(ws, AutosaveDelay)
	ws.SetLanguage(d, ".md")
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	docs := ws2.Docs()
	if len(docs) != 1 || text(docs[0]) != "keep me" || docs[0].Ext != ".md" {
		t.Fatalf("restored %d tabs, status %q", len(docs), ws2.Status)
	}
}
