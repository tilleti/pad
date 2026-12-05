package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
)

// Real-file autosave (P3-2). Autosave is the default, so these tests use
// newEnv; the Phase 1/2 behaviour is what newManualEnv gives.

func recoveryCount(ws *Workspace) int { return len(listRecovery(ws.StateDir())) }

func TestFileAutosaveAfterDebounce(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	if !ws.AutosaveFiles() {
		t.Fatal("autosave for files must be on by default")
	}
	d.Buf.Type("new ")
	ws.Observe()
	if !d.Unsaved() {
		t.Fatal("the dot must show between the edit and the autosave")
	}
	e.step(ws, AutosaveDelay-50*time.Millisecond)
	if readFile(t, path) != "base" || !d.Unsaved() {
		t.Fatal("saved before the 750 ms debounce")
	}
	e.step(ws, 100*time.Millisecond)
	if got := readFile(t, path); got != "new base" {
		t.Fatalf("file after autosave: %q", got)
	}
	if d.Unsaved() {
		t.Error("the dot must go once the autosave landed")
	}
	if n := recoveryCount(ws); n != 0 {
		t.Errorf("recovery copies after autosave: %d", n)
	}
	if ws.Status != "" {
		t.Errorf("autosave is silent, status %q", ws.Status)
	}
}

func TestFileAutosaveAtLeastEveryFiveSeconds(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	// Keep typing every 500 ms: the 750 ms debounce never fires, the 5 s cap does.
	for i := 0; i < 9; i++ { // 4.5 s
		d.Buf.Type("x")
		e.step(ws, 500*time.Millisecond)
	}
	if readFile(t, path) != "base" {
		t.Fatal("saved before the 5 s cap while typing")
	}
	d.Buf.Type("x")
	e.step(ws, 500*time.Millisecond) // 5 s since the first edit
	if got := readFile(t, path); !strings.HasPrefix(got, "xxxx") {
		t.Fatalf("5 s cap did not save: %q", got)
	}
}

func TestFileAutosaveTriggers(t *testing.T) {
	t.Run("tab switch", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		ws.ActiveDoc().Buf.Type("a ")
		ws.Observe()
		ws.NewScratch() // switching away saves the tab we leave
		ws.Settle()
		if got := readFile(t, path); got != "a base" {
			t.Fatalf("after tab switch: %q", got)
		}
	})
	t.Run("focus loss", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		ws.ActiveDoc().Buf.Type("a ")
		ws.Observe()
		ws.FocusLost()
		ws.Settle()
		if got := readFile(t, path); got != "a base" {
			t.Fatalf("after focus loss: %q", got)
		}
	})
	t.Run("tab close", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		d := ws.ActiveDoc()
		d.Buf.Type("a ")
		ws.Observe()
		ws.CloseTab(d)
		if got := readFile(t, path); got != "a base" {
			t.Fatalf("after close: %q", got)
		}
		if recoveryCount(ws) != 0 {
			t.Error("recovery copy left behind by close")
		}
	})
	t.Run("quit", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		ws.ActiveDoc().Buf.Type("a ")
		ws.Observe()
		if err := ws.Shutdown(); err != nil {
			t.Fatal(err)
		}
		if got := readFile(t, path); got != "a base" {
			t.Fatalf("after quit: %q", got)
		}
		if n := recoveryCount(ws); n != 0 {
			t.Errorf("recovery copies after quit: %d", n)
		}
	})
}

func TestAutosaveToggleIsPerPoolAndPersisted(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	if err := ws.SetAutosaveFiles(false); err != nil {
		t.Fatal(err)
	}
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if again := e.start(); again.AutosaveFiles() {
		t.Fatal("the setting was not remembered across a restart")
	} else if err := again.SetAutosaveFiles(true); err != nil {
		t.Fatal(err)
	} else if err := again.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if third := e.start(); !third.AutosaveFiles() {
		t.Fatal("turning it back on was not remembered")
	}
	// Another pool has its own setting (invariant 5: local state, per pool).
	if err := e.start().SetAutosaveFiles(false); err != nil {
		t.Fatal(err)
	}
	other := newEnv(t)
	if !other.start().AutosaveFiles() {
		t.Fatal("a setting leaked into another pool")
	}
}

func TestAutosaveOffRestoresCtrlSAndRecoveryCopies(t *testing.T) {
	e := newManualEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Type("new ")
	e.step(ws, 10*time.Second)
	if readFile(t, path) != "base" || !d.Unsaved() {
		t.Fatal("a file was written without Ctrl+S while autosave is off")
	}
	if n := recoveryCount(ws); n != 1 {
		t.Fatalf("recovery copies = %d, want 1", n)
	}
	// Turning autosave on takes the dirty file straight to disk and retires
	// its recovery copy.
	if err := ws.SetAutosaveFiles(true); err != nil {
		t.Fatal(err)
	}
	e.step(ws, 0)
	if got := readFile(t, path); got != "new base" || d.Unsaved() {
		t.Fatalf("after turning autosave on: %q unsaved %v", got, d.Unsaved())
	}
	if n := recoveryCount(ws); n != 0 {
		t.Errorf("recovery copies = %d, want 0", n)
	}
	// And off again: edits wait for Ctrl+S.
	if err := ws.SetAutosaveFiles(false); err != nil {
		t.Fatal(err)
	}
	d.Buf.Type("more ")
	e.step(ws, 10*time.Second)
	if got := readFile(t, path); got != "new base" {
		t.Fatalf("autosaved while off: %q", got)
	}
	ws.Save(d)
	ws.Settle()
	if got := readFile(t, path); got != "new more base" || d.Unsaved() {
		t.Fatalf("Ctrl+S: %q unsaved %v", got, d.Unsaved())
	}
}

func TestFilesNotAutosaved(t *testing.T) {
	t.Run("over 10 MiB", func(t *testing.T) {
		e := newEnv(t)
		big := strings.Repeat("0123456789abcdef\n", (AutosaveFileMax/17)+10)
		path := e.writeFile("big.txt", big)
		ws := e.start(path)
		d := ws.ActiveDoc()
		d.Buf.Type("x")
		e.step(ws, 10*time.Second)
		if readFile(t, path) != big || !d.Unsaved() {
			t.Fatal("a file over 10 MiB was autosaved")
		}
		if n := recoveryCount(ws); n != 1 {
			t.Errorf("recovery copies = %d, want 1", n)
		}
		ws.Save(d)
		ws.Settle()
		if d.Unsaved() {
			t.Error("Ctrl+S must still save it")
		}
	})
	t.Run("read-only", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("bad.txt", "bad \xff\xfe")
		ws := e.start(path)
		d := ws.ActiveDoc()
		if !d.ReadOnly() || ws.autosaves(d) || ws.pending(d) {
			t.Fatal("a read-only buffer must not autosave")
		}
		e.step(ws, 10*time.Second)
		if readFile(t, path) != "bad \xff\xfe" {
			t.Fatal("read-only file written")
		}
	})
	t.Run("changed on disk", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		d := ws.ActiveDoc()
		d.Buf.Type("mine ")
		ws.Observe()
		extWrite(t, path, "theirs, longer text")
		check(ws)
		if !d.ChangedOnDisk() {
			t.Fatal("not flagged")
		}
		e.step(ws, 10*time.Second)
		if readFile(t, path) != "theirs, longer text" || len(globConflicts(e)) != 0 {
			t.Fatal("autosave wrote while [changed on disk]")
		}
		if !d.Unsaved() || recoveryCount(ws) != 1 {
			t.Errorf("unsaved %v recovery %d: want the recovery copy as the net", d.Unsaved(), recoveryCount(ws))
		}
		// The user decides: Keep Mine writes the conflict copy.
		ws.KeepMine(d)
		ws.Settle()
		if len(globConflicts(e)) != 1 || readFile(t, path) != "theirs, longer text" {
			t.Fatal("Keep Mine did not make a conflict copy")
		}
	})
	t.Run("deleted on disk", func(t *testing.T) {
		e := newEnv(t)
		path := e.writeFile("f.txt", "base")
		ws := e.start(path)
		d := ws.ActiveDoc()
		d.Buf.Type("mine ")
		ws.Observe()
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		check(ws)
		if !d.Missing() {
			t.Fatal("not marked missing")
		}
		e.step(ws, 10*time.Second)
		if _, err := os.Stat(path); err == nil {
			t.Fatal("autosave re-created a deleted file")
		}
		if recoveryCount(ws) != 1 {
			t.Error("the recovery copy must hold the text")
		}
	})
}

func globConflicts(e *env) []string {
	m, _ := filepath.Glob(filepath.Join(e.work, "*.conflict-*"))
	return m
}

func TestFileAutosaveConflictKeepsOriginal(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Type("mine ")
	ws.Observe()
	// The file changes right before the autosave runs; no check has seen it.
	extWrite(t, path, "theirs, and longer")
	e.step(ws, time.Second)
	c := globConflicts(e)
	if len(c) != 1 {
		t.Fatalf("conflict copies %v, status %q", c, ws.Status)
	}
	if readFile(t, path) != "theirs, and longer" {
		t.Error("the original was touched")
	}
	if readFile(t, c[0]) != "mine base" {
		t.Errorf("conflict copy holds %q", readFile(t, c[0]))
	}
	if !strings.Contains(ws.Status, "Changed elsewhere") || d.Path != c[0] || d.Unsaved() {
		t.Errorf("status %q path %q unsaved %v", ws.Status, d.Path, d.Unsaved())
	}
	if recoveryCount(ws) != 0 {
		t.Error("a recovery copy is left for the original")
	}
}

func TestFileAutosaveTakesNoSavedSnapshot(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	count := func(r history.Reason) int {
		ws.Drain()
		n := 0
		for _, s := range ws.History().List(history.FileKey(path)) {
			if s.Reason == r {
				n++
			}
		}
		return n
	}
	for i := 0; i < 4; i++ {
		d.Buf.Type("x")
		e.step(ws, time.Second)
	}
	if got := readFile(t, path); got != "xxxxbase" {
		t.Fatalf("file %q", got)
	}
	if n := count(history.Saved); n != 0 {
		t.Fatalf("autosave took %d saved snapshots", n)
	}
	// Ctrl+S still takes one.
	d.Buf.Type("y")
	ws.Save(d)
	ws.Settle()
	if n := count(history.Saved); n != 1 {
		t.Fatalf("Ctrl+S took %d saved snapshots, want 1", n)
	}
}

func TestFileAutosaveRetriesAfterFailure(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Type("x")
	// Make the folder unwritable by replacing it with a file's name clash:
	// simplest portable failure is removing the folder.
	if err := os.RemoveAll(e.work); err != nil {
		t.Fatal(err)
	}
	e.step(ws, time.Second)
	if !d.Unsaved() {
		t.Fatal("a failed autosave must leave the tab dirty")
	}
	if dl, ok := ws.NextDeadline(); !ok || !dl.After(e.clock.Now()) {
		t.Errorf("a failed autosave must back off, deadline %v ok %v", dl, ok)
	}
}

// Two instances on one pool with the same real file open (P3-13).
func TestTwoInstancesSameFile(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("shared.txt", "base")
	a := e.start(path)
	b := e.start(path)
	da, db := a.ActiveDoc(), b.ActiveDoc()

	// Edited in A only: A autosaves, B (clean) reloads silently.
	da.Buf.Insert(buffer.Pos{}, "A: ")
	e.step(a, time.Second)
	if got := readFile(t, path); got != "A: base" {
		t.Fatalf("A's autosave: %q", got)
	}
	check(b)
	if got := string(db.Buf.Bytes()); got != "A: base" || db.Unsaved() {
		t.Fatalf("B should have reloaded cleanly, has %q unsaved %v", got, db.Unsaved())
	}
	e.step(b, 10*time.Second)
	if len(globConflicts(e)) != 0 {
		t.Fatal("the reload produced a conflict copy")
	}

	// Edited in both: A's text reaches the file; B's autosave finds the file
	// changed and writes a conflict copy.
	da.Buf.Insert(buffer.Pos{}, "again A: ")
	db.Buf.Insert(buffer.Pos{}, "B: ")
	b.Observe()
	e.step(a, time.Second) // A autosaves; B's timer has not been run yet
	e.step(b, time.Second) // B's autosave runs without a check in between
	c := globConflicts(e)
	if len(c) != 1 {
		t.Fatalf("conflict copies %v, B status %q", c, b.Status)
	}
	if got := readFile(t, path); got != "again A: A: base" {
		t.Errorf("A's version was disturbed: %q", got)
	}
	if got := readFile(t, c[0]); got != "B: A: base" {
		t.Errorf("B's text is in the conflict copy as %q", got)
	}

	// Same again, but B notices first: it is flagged, keeps a recovery copy,
	// and Keep Mine writes the conflict copy. Nothing is lost either way.
	// B's old tab now follows the conflict copy, so open the shared file again.
	b2, err := b.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	b2.Buf.Insert(buffer.Pos{}, "B2: ")
	b.Observe()
	extWrite(t, path, "A wrote again, longer than before")
	check(b)
	if !b2.ChangedOnDisk() {
		t.Fatal("B2 not flagged")
	}
	e.step(b, 10*time.Second)
	if recoveryCount(b) != 1 {
		t.Fatalf("recovery copies %d", recoveryCount(b))
	}
	b.KeepMine(b2)
	b.Settle()
	if len(globConflicts(e)) != 2 {
		t.Fatalf("conflict copies %v", globConflicts(e))
	}
}
