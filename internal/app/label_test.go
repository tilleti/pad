package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/store"
)

// A scratch that lives in a label folder and is pinned must open, autosave,
// survive a restart and be re-saved in place (D-60, D-61).
func TestLabelledPinnedScratchLifecycle(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("alpha")
	e.step(ws, time.Second)
	id := d.ID
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}

	// Label and pin it behind the app's back (the UI commands come later).
	p, err := pool.Open(e.dirs.Pool)
	if err != nil {
		t.Fatal(err)
	}
	sc, err := p.Get(id)
	if err != nil {
		t.Fatal(err)
	}
	_, st, err := store.Read(sc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = p.SetLabel(id, "proj", st); err != nil {
		t.Fatal(err)
	}
	sc, err = p.SetPinned(id, true, st)
	if err != nil {
		t.Fatal(err)
	}
	want := filepath.Join(e.dirs.Pool, "proj", id+".pin.txt")
	if sc.Path != want {
		t.Fatalf("path %q, want %q", sc.Path, want)
	}

	ws2 := e.start()
	docs := ws2.Docs()
	if len(docs) != 1 || docs[0].ID != id || text(docs[0]) != "alpha" || docs[0].Label != "proj" || !docs[0].Pinned {
		t.Fatalf("restored %d tabs (status %q)", len(docs), ws2.Status)
	}
	d2 := docs[0]
	d2.Buf.Type("!")
	e.step(ws2, time.Second)
	if got := readFile(t, want); got != "alpha!" {
		t.Errorf("autosave wrote %q", got)
	}
	if n := len(e.scratches()); n != 1 {
		t.Errorf("%d scratch files, want 1", n)
	}

	// Deleted behind our back, then re-saved: same folder, same pin marker.
	if err := os.Remove(want); err != nil {
		t.Fatal(err)
	}
	d2.Buf.Type("?")
	e.step(ws2, time.Second)
	if !d2.Missing() {
		t.Fatal("expected Missing")
	}
	ws2.Save(d2)
	ws2.Settle()
	if got := readFile(t, want); got != "alpha!?" {
		t.Errorf("re-saved %q", got)
	}

	// Delete moves it to the flat trash, keeping the pin marker.
	ws2.DeleteScratch(d2)
	ws2.Settle()
	if _, err := os.Stat(filepath.Join(e.dirs.Pool, "trash", id+".pin.txt")); err != nil {
		t.Errorf("not in trash: %v", err)
	}
}
