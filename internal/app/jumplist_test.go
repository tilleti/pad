package app

import (
	"os"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
)

func pos(l, c int) buffer.Pos { return buffer.Pos{Line: l, Col: c} }

func TestJumpListBackForward(t *testing.T) {
	e := newEnv(t)
	a := e.writeFile("a.txt", "one\ntwo\nthree\n")
	b := e.writeFile("b.txt", "alpha\nbeta\n")
	ws := e.start(a, b)
	da, db := ws.Docs()[0], ws.Docs()[1]

	if _, _, ok := ws.JumpBack(da, pos(0, 0)); ok {
		t.Fatal("empty list went back")
	}
	// Jump from a:1:2 (to b), then from b:0:3 (to a again).
	ws.JumpPush(da, pos(1, 2))
	ws.JumpPush(db, pos(0, 3))
	if back, fwd := ws.JumpCounts(); back != 2 || fwd != 0 {
		t.Fatalf("counts %d/%d", back, fwd)
	}
	// Now at a:2:0. Back goes to b:0:3, then to a:1:2.
	d, p, ok := ws.JumpBack(da, pos(2, 0))
	if !ok || d != db || p != pos(0, 3) || ws.ActiveDoc() != db {
		t.Fatalf("back 1: %v %v %v", d == db, p, ok)
	}
	d, p, ok = ws.JumpBack(db, pos(0, 3))
	if !ok || d != da || p != pos(1, 2) || ws.ActiveDoc() != da {
		t.Fatalf("back 2: %v %v %v", d == da, p, ok)
	}
	if _, _, ok := ws.JumpBack(da, pos(1, 2)); ok {
		t.Error("went back past the start")
	}
	// Forward retraces: b:0:3 then a:2:0.
	d, p, ok = ws.JumpForward(da, pos(1, 2))
	if !ok || d != db || p != pos(0, 3) {
		t.Fatalf("forward 1: %v %v", p, ok)
	}
	d, p, ok = ws.JumpForward(db, pos(0, 3))
	if !ok || d != da || p != pos(2, 0) {
		t.Fatalf("forward 2: %v %v", p, ok)
	}
	if _, _, ok := ws.JumpForward(da, pos(2, 0)); ok {
		t.Error("went forward past the end")
	}
	// A new jump clears the forward list.
	ws.JumpBack(da, pos(2, 0))
	if _, fwd := ws.JumpCounts(); fwd != 1 {
		t.Fatalf("forward = %d", fwd)
	}
	ws.JumpPush(da, pos(0, 0))
	if _, fwd := ws.JumpCounts(); fwd != 0 {
		t.Errorf("forward not cleared: %d", fwd)
	}
}

func TestJumpListCap(t *testing.T) {
	e := newEnv(t)
	a := e.writeFile("a.txt", "x\n")
	ws := e.start(a)
	d := ws.ActiveDoc()
	for i := 0; i < JumpListMax+20; i++ {
		ws.JumpPush(d, pos(i, 0))
	}
	if back, _ := ws.JumpCounts(); back != JumpListMax {
		t.Fatalf("back = %d, want %d", back, JumpListMax)
	}
	n := 0
	for {
		if _, _, ok := ws.JumpBack(d, pos(0, 0)); !ok {
			break
		}
		n++
	}
	if n != JumpListMax {
		t.Errorf("went back %d times", n)
	}
	if _, fwd := ws.JumpCounts(); fwd != JumpListMax {
		t.Errorf("forward = %d, want capped at %d", fwd, JumpListMax)
	}
}

func TestJumpListClosedDocs(t *testing.T) {
	e := newEnv(t)
	a := e.writeFile("a.txt", "one\ntwo\n")
	b := e.writeFile("b.txt", "alpha\n")
	c := e.writeFile("c.txt", "gamma\n")
	ws := e.start(a, b, c)
	da, db, dc := ws.Docs()[0], ws.Docs()[1], ws.Docs()[2]
	ws.JumpPush(da, pos(1, 1))
	ws.JumpPush(db, pos(0, 2))
	// b is closed (reopened on Back); a is closed and its file deleted (skipped).
	ws.CloseTab(db)
	ws.CloseTab(da)
	if err := os.Remove(a); err != nil {
		t.Fatal(err)
	}
	d, p, ok := ws.JumpBack(dc, pos(0, 0))
	if !ok || d.Path != b || p != pos(0, 2) || ws.ActiveDoc() != d {
		t.Fatalf("back: %+v %v %v", d, p, ok)
	}
	if _, _, ok := ws.JumpBack(d, pos(0, 2)); ok {
		t.Error("a deleted file's entry should have been skipped")
	}
}

func TestJumpListScratchReopenAndClamp(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	sc := ws.NewScratch()
	sc.Buf.Type("héllo\nsecond line\nthird\n")
	ws.Tick()
	e.step(ws, time.Second)
	if sc.ID == "" {
		t.Fatal("scratch not written")
	}
	other := ws.NewScratch()
	other.Buf.Type("other")
	ws.JumpPush(sc, pos(1, 8))
	ws.CloseTab(sc)
	d, p, ok := ws.JumpBack(other, pos(0, 5))
	if !ok || d.ID != sc.ID || d == sc || p != pos(1, 8) {
		t.Fatalf("scratch reopen: ok=%v pos=%v same=%v", ok, p, d == sc)
	}
	// The text changed: the position is clamped to what is there now.
	d.Buf.SetCursor(d.Buf.SelectAll(d.Buf.Cursor()))
	d.Buf.Type("é\nx")
	ws.JumpPush(d, pos(1, 8))
	ws.JumpPush(d, pos(0, 1)) // inside the two bytes of é
	_, p, _ = ws.JumpBack(d, pos(0, 0))
	if p != pos(0, 0) {
		t.Errorf("column inside a character: %v, want 0:0", p)
	}
	_, p, _ = ws.JumpBack(d, pos(0, 0))
	if p != pos(1, 1) {
		t.Errorf("clamped: %v, want 1:1", p)
	}
	// A scratch that was never written cannot be reopened.
	empty := ws.NewScratch()
	ws.JumpPush(empty, pos(0, 0))
	ws.CloseTab(empty)
	if _, _, ok := ws.JumpBack(d, pos(0, 0)); ok {
		t.Error("an unwritten, closed scratch should be skipped")
	}
}
