package app

import (
	"os"
	"path/filepath"
	"testing"
)

func (e *env) trash() []string {
	e.t.Helper()
	ents, err := os.ReadDir(filepath.Join(e.dirs.Pool, "trash"))
	if err != nil && !os.IsNotExist(err) {
		e.t.Fatal(err)
	}
	var out []string
	for _, en := range ents {
		out = append(out, readFile(e.t, filepath.Join(e.dirs.Pool, "trash", en.Name())))
	}
	return out
}

func TestDeleteScratchMovesLatestTextToTrash(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("keep me")
	e.step(ws, AutosaveDelay)
	ws.NewScratch()
	ws.Activate(0)
	d.Buf.Type(" too") // not autosaved yet: delete must write it first

	ws.DeleteScratch(d)
	if ws.Status != "Moved to trash: keep me too" {
		t.Fatalf("status %q", ws.Status)
	}
	if len(ws.Docs()) != 1 || ws.ActiveDoc() == d {
		t.Fatalf("tab not closed: %d docs", len(ws.Docs()))
	}
	if n := len(e.scratches()); n != 0 {
		t.Errorf("%d scratches left in the pool", n)
	}
	if tr := e.trash(); len(tr) != 1 || tr[0] != "keep me too" {
		t.Errorf("trash = %q", tr)
	}
}

func TestDeleteNeverWrittenScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.DeleteScratch(ws.ActiveDoc()) // empty: nothing on disk, a fresh tab replaces it
	if len(ws.Docs()) != 1 || len(e.trash()) != 0 || len(e.scratches()) != 0 {
		t.Fatalf("docs %d trash %d pool %d", len(ws.Docs()), len(e.trash()), len(e.scratches()))
	}

	d := ws.ActiveDoc()
	d.Buf.Type("typed, never saved")
	ws.DeleteScratch(d) // has text: written, then trashed
	if tr := e.trash(); len(tr) != 1 || tr[0] != "typed, never saved" {
		t.Errorf("trash = %q", tr)
	}
}

func TestDeleteScratchWhoseFileVanished(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("only in memory now")
	e.step(ws, AutosaveDelay)
	if err := os.Remove(e.scratches()[0].Path); err != nil {
		t.Fatal(err)
	}
	ws.DeleteScratch(d)
	if tr := e.trash(); len(tr) != 1 || tr[0] != "only in memory now" {
		t.Errorf("trash = %q (status %q)", tr, ws.Status)
	}
}

func TestDeleteRefusesRealFiles(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("notes.txt", "mine")
	ws := e.start(path)
	d := ws.ActiveDoc()
	ws.DeleteScratch(d)
	if ws.indexOf(d) < 0 || readFile(t, path) != "mine" {
		t.Fatal("real file tab closed or file changed")
	}
}
