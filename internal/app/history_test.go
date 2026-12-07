package app

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/search"
)

// snaps returns d's history, newest first, as "reason:text" strings.
func snaps(t *testing.T, ws *Workspace, d *Doc) []string {
	t.Helper()
	ws.Drain() // snapshots are written in the background
	key, _, ok := HistoryKey(d)
	if !ok {
		return nil
	}
	var out []string
	for _, sn := range ws.History().List(key) {
		b, err := ws.History().Read(key, sn.Name)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, string(sn.Reason)+":"+string(b))
	}
	return out
}

func wantSnaps(t *testing.T, got []string, want ...string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("history = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("history = %q, want %q", got, want)
		}
	}
}

func TestHistoryOpenedFile(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	path := e.writeFile("a.txt", "disk version\n")
	d, err := ws.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	wantSnaps(t, snaps(t, ws, d), "opened:disk version\n")

	// Switching back to an open tab is not a first open.
	ws.NewScratch()
	if _, err := ws.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	wantSnaps(t, snaps(t, ws, d), "opened:disk version\n")

	// The snapshot lives in the state folder, keyed by sha256(path)[:16].
	if key, _, _ := HistoryKey(d); key != history.FileKey(path) {
		t.Errorf("key %q", key)
	}
	if m := ws.History().ReadMeta(history.FileKey(path)); m.Path != path || m.Title != "a.txt" {
		t.Errorf("meta %+v", m)
	}
}

func TestHistoryOpenedScratchOnRestart(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("kept")
	e.step(ws, time.Second)
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}

	ws2 := e.start() // session restore reopens the scratch
	d2 := ws2.ActiveDoc()
	if d2.ID == "" || text(d2) != "kept" {
		t.Fatalf("restored %q id %q", text(d2), d2.ID)
	}
	// One entry: the opened snapshot equals what the first run's idle/save
	// path stored, or is the first one; either way the text is there once.
	got := snaps(t, ws2, d2)
	if len(got) == 0 || got[0] != "opened:kept" && got[0] != "idle:kept" {
		t.Errorf("history %q", got)
	}
}

func TestHistoryEmptyNotStored(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d, _ := ws.OpenFile(e.writeFile("empty.txt", ""))
	wantSnaps(t, snaps(t, ws, d))
}

func TestHistoryIdleAfter30sThenAtMostEvery2Min(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d, _ := ws.OpenFile(e.writeFile("a.txt", "v0\n"))
	e.step(ws, 0)

	d.Buf.Type("a")
	ws.Observe()
	if dl, ok := ws.historyDeadline(d); !ok || !dl.Equal(e.clock.Now().Add(HistoryIdleDelay)) {
		t.Fatalf("deadline %v %v", dl, ok)
	}
	e.step(ws, HistoryIdleDelay-time.Second)
	wantSnaps(t, snaps(t, ws, d), "opened:v0\n")
	e.step(ws, time.Second) // 30 s of quiet
	wantSnaps(t, snaps(t, ws, d), "idle:av0\n", "opened:v0\n")

	// Keep editing with 30 s pauses: the next idle snapshot waits for 2 min
	// after the previous one.
	d.Buf.Type("b")
	e.step(ws, HistoryIdleDelay+time.Second)
	wantSnaps(t, snaps(t, ws, d), "idle:av0\n", "opened:v0\n")
	d.Buf.Type("c")
	e.step(ws, HistoryIdleEvery-HistoryIdleDelay-2*time.Second) // 1 s short
	wantSnaps(t, snaps(t, ws, d), "idle:av0\n", "opened:v0\n")
	e.step(ws, time.Second)
	wantSnaps(t, snaps(t, ws, d), "idle:abcv0\n", "idle:av0\n", "opened:v0\n")

	// No more edits, no more snapshots.
	e.step(ws, time.Hour)
	if n := len(snaps(t, ws, d)); n != 3 {
		t.Errorf("%d snapshots after quiet hour", n)
	}
}

func TestHistoryIdleScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("scratch text")
	e.step(ws, time.Second) // autosave gives it an ID
	e.step(ws, HistoryIdleDelay)
	wantSnaps(t, snaps(t, ws, d), "idle:scratch text")
}

func TestHistoryNextDeadlineIncludesIdleAndPrune(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.Drain()
	dl, ok := ws.NextDeadline()
	if !ok || !dl.Equal(e.clock.Now().Add(HistoryPruneEvery)) {
		t.Fatalf("idle workspace: deadline %v %v", dl, ok)
	}
	d, _ := ws.OpenFile(e.writeFile("a.txt", "x"))
	d.Buf.Type("y")
	ws.Observe()
	if dl, ok := ws.NextDeadline(); !ok || dl.After(e.clock.Now().Add(HistoryIdleDelay)) {
		t.Errorf("deadline %v %v", dl, ok)
	}
}

func TestHistoryManualSave(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d, _ := ws.OpenFile(e.writeFile("a.txt", "one\n"))
	d.Buf.Type("two ")
	e.clock.Advance(time.Millisecond)
	ws.Save(d)
	ws.Settle()
	wantSnaps(t, snaps(t, ws, d), "saved:two one\n", "opened:one\n")

	// A scratch's very first save has no ID yet when Ctrl+S is pressed.
	s := ws.NewScratch()
	s.Buf.Type("fresh")
	ws.Save(s)
	ws.Settle()
	wantSnaps(t, snaps(t, ws, s), "saved:fresh")
}

func TestHistoryPromote(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("draft")
	e.step(ws, time.Second)
	e.step(ws, HistoryIdleDelay)
	id := d.ID
	if id == "" {
		t.Fatal("no id")
	}
	wantSnaps(t, snaps(t, ws, d), "idle:draft")
	d.Buf.Type(" more")
	e.clock.Advance(time.Millisecond)
	dest := filepath.Join(e.work, "promoted.txt")
	e.writeFile("seed", "") // makes the work folder
	if err := ws.SaveAs(d, dest); err != nil {
		t.Fatal(err)
	}
	ws.Drain()

	if got := ws.History().List(id); got != nil {
		t.Errorf("scratch history not moved: %v", got)
	}
	if d.Kind != File {
		t.Fatal("not promoted")
	}
	wantSnaps(t, snaps(t, ws, d), "promoted:draft more", "idle:draft")
	if m := ws.History().ReadMeta(history.FileKey(dest)); m.Path != dest {
		t.Errorf("meta %+v", m)
	}
}

func TestHistoryBeforeReplace(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	path := e.writeFile("a.txt", "foo 1\nfoo 2\n")
	d, _ := ws.OpenFile(path)
	d.Buf.Insert(buffer.Pos{Line: 2, Col: 0}, "foo 3")
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	e.clock.Advance(time.Millisecond)
	if r := result(t, rfApply(t, ws, plan), "a.txt"); r.Status != ReplaceChanged {
		t.Fatalf("replace: %+v", r)
	}
	if got := text(d); got != "bar 1\nbar 2\nbar 3" {
		t.Fatalf("tab %q", got)
	}
	// The text the replace overwrote (unsaved edit included) is in history.
	wantSnaps(t, snaps(t, ws, d), "before-replace:foo 1\nfoo 2\nfoo 3", "opened:foo 1\nfoo 2\n")
}

func TestHistoryExplicitSnapshot(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d, _ := ws.OpenFile(e.writeFile("a.txt", "disk\n"))
	d.Buf.Type("typed ")
	e.clock.Advance(time.Millisecond)
	ws.Snapshot(d, history.BeforeReload)
	d.Buf.Type("more ") // changes after the call do not leak into it
	e.clock.Advance(time.Millisecond)
	ws.Snapshot(d, history.BeforeRestore)
	wantSnaps(t, snaps(t, ws, d), "before-restore:typed more disk\n", "before-reload:typed disk\n", "opened:disk\n")

	// Identical text is not stored twice.
	ws.Snapshot(d, history.BeforeReload)
	if n := len(snaps(t, ws, d)); n != 3 {
		t.Errorf("%d snapshots", n)
	}
	// A scratch that was never written has no history to add to.
	s := ws.NewScratch()
	s.Buf.Type("x")
	ws.Snapshot(s, history.BeforeReload)
	ws.Drain()
	if _, _, ok := HistoryKey(s); ok {
		t.Error("unwritten scratch has a key")
	}
}

func TestHistoryPruneAtStartupAndHourly(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.Drain()
	// Plant old history straight into the store: 14 snapshots, 40 days old.
	h := ws.History()
	old := e.clock.Now().Add(-40 * 24 * time.Hour)
	for i := 0; i < 14; i++ {
		if _, _, err := h.AddAt(old.Add(time.Duration(i)*time.Minute), "k", history.Meta{ID: "k"}, []byte{byte('a' + i)}, history.Idle); err != nil {
			t.Fatal(err)
		}
	}
	if len(h.List("k")) != 14 {
		t.Fatal("setup")
	}
	e.step(ws, HistoryPruneEvery-time.Second)
	if n := len(h.List("k")); n != 14 {
		t.Errorf("pruned early: %d", n)
	}
	e.step(ws, time.Second)
	if n := len(h.List("k")); n != 10 {
		t.Errorf("after the hour: %d snapshots, want 10", n)
	}

	// Startup prune: plant, then start a second workspace on the same state.
	for i := 14; i < 20; i++ {
		h.AddAt(old.Add(time.Duration(i)*time.Minute), "k", history.Meta{ID: "k"}, []byte{byte('a' + i)}, history.Idle)
	}
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	ws2.Drain()
	if n := len(ws2.History().List("k")); n != 10 {
		t.Errorf("after startup prune: %d, want 10", n)
	}
}
