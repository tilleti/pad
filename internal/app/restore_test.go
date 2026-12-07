package app

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
)

func TestDiffCounts(t *testing.T) {
	cases := []struct {
		cur, ver     string
		added, remov int
	}{
		{"a\nb\nc", "a\nb\nc", 0, 0},
		{"a\nb\nc", "a\nX\nc", 1, 1},
		{"a\nb\nc", "a\nc", 0, 1},
		{"a\nc", "a\nb\nc", 1, 0},
		{"", "a\nb", 2, 1}, // "" is one empty line
		{"a\nb\nc\nd\ne", "b\nc\nd\ne\nf", 1, 1},
		{"x\r\ny", "x\ny", 0, 0}, // CRLF is not a difference
		{"one\ntwo\nthree\nfour", "four\nthree\ntwo\none", 3, 3},
	}
	for _, c := range cases {
		a, r, approx := DiffCounts([]byte(c.cur), []byte(c.ver))
		if a != c.added || r != c.remov || approx {
			t.Errorf("DiffCounts(%q, %q) = +%d -%d approx=%v, want +%d -%d", c.cur, c.ver, a, r, approx, c.added, c.remov)
		}
	}
}

func TestDiffCountsHugeDifferenceIsEstimated(t *testing.T) {
	var x, y strings.Builder
	for i := 0; i < 4000; i++ {
		fmt.Fprintf(&x, "left %d\n", i)
		fmt.Fprintf(&y, "right %d\n", i)
	}
	a, r, approx := DiffCounts([]byte(x.String()), []byte(y.String()))
	if !approx || a != 4000 || r != 4000 {
		t.Errorf("got +%d -%d approx=%v", a, r, approx)
	}
}

func TestFirstDiff(t *testing.T) {
	h, ok := FirstDiff([]byte("a\nb\nc\nd\ne"), []byte("a\nb\nX\nY\nd\ne"), 2)
	if !ok || h.Line != 2 || strings.Join(h.Before, "|") != "a|b" ||
		strings.Join(h.Removed, "|") != "c" || strings.Join(h.Added, "|") != "X|Y" {
		t.Errorf("hunk %+v ok=%v", h, ok)
	}
	if _, ok := FirstDiff([]byte("same\ntext"), []byte("same\r\ntext"), 2); ok {
		t.Error("identical lines reported as different")
	}
}

// restoreEnv opens a.txt ("v1"), then edits and saves it twice, so the
// history holds opened, saved and saved snapshots.
func restoreEnv(t *testing.T) (*env, *Workspace, *Doc) {
	t.Helper()
	e := newEnv(t)
	ws := e.start()
	d, err := ws.OpenFile(e.writeFile("a.txt", "v1\nline\n"))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(time.Minute)
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 2}, " edited")
	ws.Save(d)
	ws.Settle()
	e.clock.Advance(time.Minute)
	d.Buf.Insert(buffer.Pos{Line: 1, Col: 4}, " more")
	ws.Save(d)
	ws.Settle()
	e.clock.Advance(time.Minute)
	return e, ws, d
}

func TestRestoreVersionIsOneUndoStepAndKeepsBeforeRestore(t *testing.T) {
	e, ws, d := restoreEnv(t)
	d.Buf.Type("unsaved") // text that exists only in the buffer
	before := text(d)
	key, vs, err := ws.Versions(d)
	if err != nil {
		t.Fatal(err)
	}
	last := vs[len(vs)-1] // the oldest: "opened"
	if last.Reason != "opened" {
		t.Fatalf("oldest snapshot is %q", last.Reason)
	}
	e.clock.Advance(time.Second)
	if err := ws.RestoreVersion(d, key, last); err != nil {
		t.Fatal(err)
	}
	if got := text(d); got != "v1\nline\n" {
		t.Fatalf("restored text %q", got)
	}
	got := snaps(t, ws, d)
	if got[0] != "before-restore:"+before {
		t.Errorf("newest snapshot %q, want before-restore of %q", got[0], before)
	}
	// One undo step: a single Undo gives back the text, and no more undo is left.
	if !d.Buf.Undo() || text(d) != before {
		t.Fatalf("undo gave %q, want %q", text(d), before)
	}
	d.Buf.Undo() // the typing of "unsaved" is its own step; the restore is not mixed into it
	if strings.Contains(text(d), "unsaved") {
		t.Errorf("second undo should undo the typing, got %q", text(d))
	}
	// Restoring the current text is a no-op.
	d.Buf.Redo()
	if err := ws.RestoreVersion(d, key, vs[0]); err != nil && !errors.Is(err, ErrSameAsText) {
		t.Fatal(err)
	}
}

func TestRestoredTextIsSavedByTheNormalRules(t *testing.T) {
	_, ws, d := restoreEnv(t)
	key, vs, _ := ws.Versions(d)
	if err := ws.RestoreVersion(d, key, vs[len(vs)-1]); err != nil {
		t.Fatal(err)
	}
	if !d.Buf.Dirty() {
		t.Error("a restore leaves the buffer unsaved until the save rules run")
	}
	ws.Save(d)
	ws.Settle()
	if b, _ := os.ReadFile(d.Path); string(b) != "v1\nline\n" {
		t.Errorf("file %q", b)
	}
}

func TestRevertToOpened(t *testing.T) {
	e, ws, d := restoreEnv(t)
	_ = e
	sn, err := ws.RevertToOpened(d)
	if err != nil || sn.Reason != "opened" {
		t.Fatalf("revert: %+v %v", sn, err)
	}
	if got := text(d); got != "v1\nline\n" {
		t.Errorf("text %q", got)
	}
	// Again: the text is the opened text already.
	if _, err := ws.RevertToOpened(d); !errors.Is(err, ErrSameAsText) {
		t.Errorf("second revert: %v", err)
	}
}

func TestRestoreNotPossible(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	s := ws.NewScratch()
	s.Buf.Type("never written")
	if _, _, err := ws.Versions(s); !errors.Is(err, ErrNoHistory) {
		t.Errorf("unwritten scratch: %v", err)
	}
	if _, err := ws.RevertToOpened(s); !errors.Is(err, ErrNoHistory) {
		t.Errorf("revert on unwritten scratch: %v", err)
	}
	ro, err := ws.OpenFile(e.writeFile("bin.dat", "bad \xff utf8"))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Versions(ro); !errors.Is(err, ErrReadOnly) {
		t.Errorf("read-only: %v", err)
	}
	// A file with no "opened" snapshot (empty when opened is not stored).
	d, _ := ws.OpenFile(e.writeFile("empty.txt", ""))
	d.Buf.Type("x")
	if _, err := ws.RevertToOpened(d); !errors.Is(err, ErrNoOpened) {
		t.Errorf("no opened snapshot: %v", err)
	}
}

func TestCountVersionDiffsDeliversThroughResults(t *testing.T) {
	_, ws, d := restoreEnv(t)
	key, vs, _ := ws.Versions(d)
	var got []VersionDiff
	ws.CountVersionDiffs(key, vs, d.Buf.Bytes(), func(v []VersionDiff) { got = append(got, v...) })
	ws.Drain()
	if len(got) != len(vs) {
		t.Fatalf("%d counts for %d snapshots", len(got), len(vs))
	}
}
