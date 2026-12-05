package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
)

// External writes in these tests always change the size as well: Check treats
// "same mtime and same size" as unchanged without reading, and a fast test can
// land inside one mtime tick.

func extWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// check runs one external-change check and applies its outcome.
func check(ws *Workspace) {
	ws.CheckExternal()
	ws.Drain()
}

// pumpUntil applies results from the event goroutine (as the UI loop does)
// until cond holds, or fails after limit.
func pumpUntil(t *testing.T, ws *Workspace, limit time.Duration, cond func() bool) time.Duration {
	t.Helper()
	start := time.Now()
	deadline := start.Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("condition not met within %v", limit)
		}
		select {
		case apply := <-ws.Results():
			apply()
		case <-time.After(20 * time.Millisecond):
		}
	}
	return time.Since(start)
}

func TestCleanFileReloadsKeepingCursorLine(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "one\ntwo\nthree\nfour\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.SetCursor(d.Buf.CursorAt(buffer.Pos{Line: 2, Col: 2}))

	write(t, path, "ONE\ntwo\nthree!\nfour\nfive\n")
	check(ws)

	if got := string(d.Buf.Bytes()); got != "ONE\ntwo\nthree!\nfour\nfive\n" {
		t.Fatalf("text = %q", got)
	}
	if d.Buf.Dirty() || d.ChangedOnDisk() {
		t.Error("reloaded buffer must be clean")
	}
	if c := d.Buf.Cursor().Pos; c.Line != 2 || c.Col != 2 {
		t.Errorf("cursor = %+v, want line 2 col 2", c)
	}
	// One undo step brings the old text back, and then the buffer is dirty.
	if !d.Buf.Undo() {
		t.Fatal("nothing to undo")
	}
	if got := string(d.Buf.Bytes()); got != "one\ntwo\nthree\nfour\n" {
		t.Errorf("after undo = %q", got)
	}
	if d.Buf.CanUndo() {
		t.Error("reload took more than one undo step")
	}
	if !d.Buf.Dirty() {
		t.Error("undoing a reload leaves the buffer differing from disk")
	}
}

func TestReloadClampsCursorWhenFileShrinks(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "1\n2\n3\n4\n5\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.SetCursor(d.Buf.CursorAt(buffer.Pos{Line: 4, Col: 0}))
	write(t, path, "x\ny")
	check(ws)
	if c := d.Buf.Cursor().Pos; c.Line != 1 {
		t.Errorf("cursor line = %d, want 1 (clamped)", c.Line)
	}
}

func TestTouchWithSameBytesIsNotAChange(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "same\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.SetCursor(d.Buf.CursorAt(buffer.Pos{Line: 0, Col: 2}))
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
	check(ws)
	if d.Buf.CanUndo() || d.Buf.Dirty() || d.ChangedOnDisk() {
		t.Error("a touch must not reload or flag anything")
	}
	if !d.stamp.ModTime.Equal(later.Truncate(0)) && d.stamp.ModTime.Sub(later).Abs() > time.Second {
		t.Errorf("new mtime not recorded: %v", d.stamp.ModTime)
	}
}

func TestDirtyFileIsFlaggedNotOverwritten(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "mine ")

	write(t, path, "theirs, longer\n")
	check(ws)

	if !d.ChangedOnDisk() {
		t.Fatal("dirty buffer with a changed file must be flagged")
	}
	if got := string(d.Buf.Bytes()); got != "mine base\n" {
		t.Errorf("our text was touched: %q", got)
	}
	if readFile(t, path) != "theirs, longer\n" {
		t.Error("the file on disk was written over")
	}

	// The next save writes a conflict copy and leaves their file alone.
	ws.Save(d)
	ws.Settle()
	if readFile(t, path) != "theirs, longer\n" {
		t.Error("save wrote over the changed file")
	}
	if d.Path == path || readFile(t, d.Path) != "mine base\n" {
		t.Errorf("our text should be in a conflict copy, tab at %s", d.Path)
	}
	if d.ChangedOnDisk() {
		t.Error("flag should clear once our text is safe in the conflict copy")
	}
}

func TestReloadFromDiskCommandIsOneUndoStep(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "mine ")
	write(t, path, "theirs, longer\n")
	check(ws)

	ws.ReloadFromDisk(d)
	if got := string(d.Buf.Bytes()); got != "theirs, longer\n" {
		t.Fatalf("text = %q", got)
	}
	if d.Buf.Dirty() || d.ChangedOnDisk() {
		t.Error("buffer should be clean and unflagged")
	}
	d.Buf.Undo()
	if got := string(d.Buf.Bytes()); got != "mine base\n" {
		t.Errorf("Ctrl+Z should bring our text back, got %q", got)
	}
	// Nothing is written by a reload.
	if readFile(t, path) != "theirs, longer\n" {
		t.Error("file changed")
	}
}

// TestReloadKeepsOldTextInHistory: both the silent reload of a clean buffer
// and Reload from Disk on a dirty one store the replaced text first (P3-4).
func TestReloadKeepsOldTextInHistory(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()

	write(t, path, "theirs 1, longer\n")
	check(ws) // clean: reloads silently
	if got := string(d.Buf.Bytes()); got != "theirs 1, longer\n" {
		t.Fatalf("text = %q", got)
	}
	// "base" is stored once: as the opened version and the before-reload
	// version are the same text, whichever background write lands second is
	// skipped as a duplicate (the order between the two writers is not fixed).
	if got := snaps(t, ws, d); len(got) != 1 || (got[0] != "opened:base\n" && got[0] != "before-reload:base\n") {
		t.Fatalf("history = %q, want base stored once", got)
	}

	e.clock.Advance(time.Millisecond) // snapshot names sort by the (fake) time
	write(t, path, "theirs 1b, longer still\n")
	check(ws) // clean again: this reload replaces text history has not seen
	if got := snaps(t, ws, d); got[0] != "before-reload:theirs 1, longer\n" {
		t.Fatalf("history = %q, want before-reload of the first reload's text", got)
	}

	e.clock.Advance(time.Millisecond)
	d.Buf.Insert(buffer.Pos{}, "mine ")
	write(t, path, "theirs 2, even longer\n")
	check(ws)
	ws.ReloadFromDisk(d)
	if got := snaps(t, ws, d); got[0] != "before-reload:mine theirs 1b, longer still\n" {
		t.Fatalf("history = %q, want our unsaved text first", got)
	}
}

func TestKeepMineWritesConflictCopy(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "mine ")
	write(t, path, "theirs, longer\n")
	check(ws)

	ws.KeepMine(d)
	ws.Settle()
	if readFile(t, path) != "theirs, longer\n" {
		t.Error("original must stay as the other side left it")
	}
	if d.Path == path || !strings.Contains(filepath.Base(d.Path), "conflict") {
		t.Errorf("tab should now be a conflict copy, got %s", d.Path)
	}
	if readFile(t, d.Path) != "mine base\n" {
		t.Errorf("conflict copy = %q", readFile(t, d.Path))
	}
}

func TestDeletedFileIsMarkedMissing(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	check(ws)
	if !d.Missing() {
		t.Fatal("deleted file should be marked missing")
	}
	if string(d.Buf.Bytes()) != "base\n" {
		t.Error("text must stay in the buffer")
	}
	ws.ReloadFromDisk(d)
	if !strings.Contains(ws.Status, "Deleted") || string(d.Buf.Bytes()) != "base\n" {
		t.Errorf("reload of a deleted file: status %q", ws.Status)
	}
}

func TestCleanScratchReloadsAndIsNotWrittenBack(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "scratch text")
	e.step(ws, time.Second)
	if d.ID == "" {
		t.Fatal("scratch was not saved")
	}
	sc := e.scratches()[0]
	write(t, sc.Path, "changed elsewhere, longer")
	before, _ := os.Stat(sc.Path)

	check(ws)
	if got := string(d.Buf.Bytes()); got != "changed elsewhere, longer" {
		t.Fatalf("text = %q", got)
	}
	e.step(ws, 5*time.Second) // autosave must find nothing to write
	after, _ := os.Stat(sc.Path)
	if !after.ModTime().Equal(before.ModTime()) {
		t.Error("a reloaded scratch was written back")
	}
	if len(e.conflicts()) != 0 {
		t.Error("unexpected conflict copy")
	}
}

func TestDirtyScratchIsFlaggedAndKeepsBothVersions(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "scratch text")
	e.step(ws, time.Second)
	sc := e.scratches()[0]

	d.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "mine ") // unsaved: autosave not due yet
	ws.Observe()
	write(t, sc.Path, "theirs, much longer text")
	check(ws)
	if !d.ChangedOnDisk() {
		t.Fatal("dirty scratch should be flagged")
	}
	if readFile(t, sc.Path) != "theirs, much longer text" {
		t.Error("their file was overwritten")
	}
	e.step(ws, 5*time.Second) // autosave: conflict path
	if readFile(t, sc.Path) != "theirs, much longer text" {
		t.Error("autosave wrote over the changed file")
	}
	found := false
	for _, s := range e.scratches() {
		if readFile(t, s.Path) == "mine scratch text" {
			found = true
		}
	}
	if !found {
		t.Error("our text was lost")
	}
	if d.ChangedOnDisk() {
		t.Error("flag should clear after the conflict was handled")
	}
}

func TestOwnSaveIsNotReportedAsExternal(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "x")
	ws.Save(d)
	ws.CheckExternal() // races the running save: must not flag or reload
	ws.Drain()
	check(ws)
	if d.ChangedOnDisk() || d.Buf.Dirty() || string(d.Buf.Bytes()) != "xbase\n" {
		t.Errorf("own save misread: changed=%v dirty=%v text=%q", d.ChangedOnDisk(), d.Buf.Dirty(), d.Buf.Bytes())
	}
}

func TestFsnotifyReloadsCleanBuffer(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("a.txt", "base\n")
	ws := e.start(path)
	if err := ws.StartWatching(); err != nil {
		t.Skipf("fsnotify unavailable: %v", err)
	}
	t.Cleanup(ws.stopWatching)
	d := ws.ActiveDoc()
	if got := ws.WatchedDirs(); len(got) != 1 {
		t.Fatalf("watched = %v", got)
	}

	// An atomic replace, as editors do it: the inode changes.
	tmp := filepath.Join(e.work, ".a.txt.new")
	write(t, tmp, "replaced by someone else\n")
	if err := os.Rename(tmp, path); err != nil {
		t.Fatal(err)
	}
	took := pumpUntil(t, ws, 10*time.Second, func() bool { return string(d.Buf.Bytes()) == "replaced by someone else\n" })
	t.Logf("reloaded %v after the change (target 500 ms on local disk)", took)
	if d.Buf.Dirty() {
		t.Error("reloaded buffer must be clean")
	}
}

func TestWatchFollowsTabsAndStopsOnShutdown(t *testing.T) {
	e := newEnv(t)
	p1 := e.writeFile("a.txt", "a\n")
	ws := e.start(p1)
	if err := ws.StartWatching(); err != nil {
		t.Skipf("fsnotify unavailable: %v", err)
	}
	other := filepath.Join(filepath.Dir(e.work), "other")
	if err := os.MkdirAll(other, 0o755); err != nil {
		t.Fatal(err)
	}
	p2 := filepath.Join(other, "b.txt")
	write(t, p2, "b\n")
	if _, err := ws.OpenFile(p2); err != nil {
		t.Fatal(err)
	}
	ws.Tick()
	// The blank scratch has no file yet, so only the two real folders count.
	if n := len(ws.WatchedDirs()); n != 2 {
		t.Fatalf("watched = %v", ws.WatchedDirs())
	}
	ws.CloseTab(ws.ActiveDoc())
	ws.Tick()
	if n := len(ws.WatchedDirs()); n != 1 {
		t.Errorf("after closing a tab watched = %v", ws.WatchedDirs())
	}
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if ws.watch.w != nil {
		t.Error("watcher not released")
	}
}

// --- P3-13: two instances on one pool ---

func TestTwoInstancesSameScratch(t *testing.T) {
	e := newEnv(t)
	a := e.start()
	b := e.start() // second instance: shares the pool, not the session

	da := a.ActiveDoc()
	da.Buf.Insert(buffer.Pos{}, "shared note")
	e.step(a, time.Second)
	id := da.ID
	if id == "" {
		t.Fatal("A did not save")
	}
	db, err := b.OpenScratch(id)
	if err != nil {
		t.Fatal(err)
	}

	// Edit and save in A: B is clean, so it reloads.
	da.Buf.Insert(buffer.Pos{Line: 0, Col: len("shared note")}, " + A's addition")
	e.step(a, time.Second)
	check(b)
	if got := string(db.Buf.Bytes()); got != "shared note + A's addition" {
		t.Fatalf("B should have reloaded, has %q", got)
	}
	if db.Buf.Dirty() || db.ChangedOnDisk() {
		t.Error("B should be clean after the silent reload")
	}
	e.step(b, 5*time.Second) // B must not write the reloaded text back
	if len(e.conflicts()) != 0 {
		t.Fatal("reload produced a conflict copy")
	}

	// Both dirty: A saves first, then B tries to.
	da.Buf.Insert(buffer.Pos{}, "A: ")
	db.Buf.Insert(buffer.Pos{}, "B: ")
	b.Observe()
	e.step(a, time.Second) // A's text reaches the disk
	check(b)
	if !db.ChangedOnDisk() {
		t.Fatal("B has unsaved edits and A changed the file: must be flagged")
	}
	e.step(b, 5*time.Second) // B's autosave: conflict handling

	want := map[string]bool{"A: shared note + A's addition": false, "B: shared note + A's addition": false}
	for _, s := range e.scratches() {
		if _, ok := want[readFile(t, s.Path)]; ok {
			want[readFile(t, s.Path)] = true
		}
	}
	for text, ok := range want {
		if !ok {
			t.Errorf("version %q was lost; pool has %d scratches", text, len(e.scratches()))
		}
	}
	if string(da.Buf.Bytes()) != "A: shared note + A's addition" || string(db.Buf.Bytes()) != "B: shared note + A's addition" {
		t.Error("an in-memory buffer changed unexpectedly")
	}
}
