package buffer

import (
	"math/rand"
	"testing"
	"time"
)

// typeKeys types s one character at a time at the cursor, advancing the clock
// by gap between characters.
func typeKeys(b *Buffer, c *fakeClock, s string, gap time.Duration) {
	for _, r := range s {
		b.Type(string(r))
		c.advance(gap)
	}
}

// undoAll undoes until nothing is left and returns the number of steps.
func undoAll(b *Buffer) int {
	n := 0
	for b.Undo() {
		n++
	}
	return n
}

func TestUndoGrouping(t *testing.T) {
	tests := []struct {
		name   string
		keys   string
		gap    time.Duration
		groups int
	}{
		{"hello world is two groups", "hello world", 10 * time.Millisecond, 2},
		{"one word", "hello", 10 * time.Millisecond, 1},
		{"pause splits every char", "abc", 2 * time.Second, 3},
		{"exactly 1s still joins", "abc", time.Second, 1},
		{"newline ends a group", "ab\ncd", 10 * time.Millisecond, 2},
		{"two newlines", "a\n\nb", 10 * time.Millisecond, 3},
		{"runs of spaces stay together", "a   b", 10 * time.Millisecond, 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clk := newClock()
			b := withClock(mustNew(t, ""), clk)
			typeKeys(b, clk, tt.keys, tt.gap)
			if got := undoAll(b); got != tt.groups {
				t.Errorf("groups = %d, want %d", got, tt.groups)
			}
			if string(b.Bytes()) != "" {
				t.Errorf("not fully undone: %q", b.Bytes())
			}
		})
	}
}

func TestUndoHelloWorldSteps(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, ""), clk)
	typeKeys(b, clk, "hello world", 10*time.Millisecond)
	b.Undo()
	if got := string(b.Bytes()); got != "hello " {
		t.Errorf("after 1 undo: %q", got)
	}
	b.Undo()
	if got := string(b.Bytes()); got != "" {
		t.Errorf("after 2 undos: %q", got)
	}
}

func TestUndoGroupingBreaks(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, "xy"), clk)

	// Moving the caret ends a group even without a pause.
	b.SetCursor(b.CursorAt(Pos{0, 1}))
	typeKeys(b, clk, "a", 0)
	b.SetCursor(b.CursorAt(Pos{0, 0}))
	b.SetCursor(b.CursorAt(Pos{0, 2}))
	typeKeys(b, clk, "b", 0)
	if n := undoAll(b); n != 2 {
		t.Errorf("caret move: %d groups, want 2", n)
	}

	// Typing then deleting are different kinds.
	b = withClock(mustNew(t, ""), clk)
	typeKeys(b, clk, "abc", 0)
	b.Backspace()
	b.Backspace()
	if n := undoAll(b); n != 2 {
		t.Errorf("type+backspace: %d groups, want 2", n)
	}

	// Pasting (multi-char insert) is its own step and never merges.
	b = withClock(mustNew(t, ""), clk)
	typeKeys(b, clk, "a", 0)
	b.Type("paste")
	typeKeys(b, clk, "z", 0)
	if n := undoAll(b); n != 3 {
		t.Errorf("paste: %d groups, want 3", n)
	}
}

func TestUndoDeleteGrouping(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, "abcdef"), clk)
	b.SetCursor(b.CursorAt(Pos{0, 6}))
	for i := 0; i < 3; i++ { // backspace run
		b.Backspace()
		clk.advance(10 * time.Millisecond)
	}
	if string(b.Bytes()) != "abc" {
		t.Fatalf("text %q", b.Bytes())
	}
	if !b.Undo() || string(b.Bytes()) != "abcdef" {
		t.Errorf("one undo should restore a backspace run: %q", b.Bytes())
	}
	if b.Cursor().Pos != (Pos{0, 6}) {
		t.Errorf("cursor = %v", b.Cursor().Pos)
	}
	if b.CanUndo() {
		t.Error("expected a single group")
	}

	// Forward-delete run.
	b = withClock(mustNew(t, "abcdef"), clk)
	for i := 0; i < 3; i++ {
		b.DeleteForward()
		clk.advance(10 * time.Millisecond)
	}
	b.Undo()
	if string(b.Bytes()) != "abcdef" || b.CanUndo() {
		t.Errorf("forward delete group: %q", b.Bytes())
	}

	// A gap splits the run.
	b = withClock(mustNew(t, "abcdef"), clk)
	b.SetCursor(b.CursorAt(Pos{0, 6}))
	b.Backspace()
	clk.advance(2 * time.Second)
	b.Backspace()
	b.Undo()
	if string(b.Bytes()) != "abcde" {
		t.Errorf("gap should split: %q", b.Bytes())
	}
}

func TestUndoRedoCursor(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, "hello"), clk)
	b.SetCursor(b.CursorAt(Pos{0, 5}))
	b.Type(" there")
	before := b.Cursor().Pos
	if before != (Pos{0, 11}) {
		t.Fatalf("cursor %v", before)
	}
	b.Undo()
	if b.Cursor().Pos != (Pos{0, 5}) || string(b.Bytes()) != "hello" {
		t.Errorf("after undo: %v %q", b.Cursor().Pos, b.Bytes())
	}
	if !b.Redo() {
		t.Fatal("Redo failed")
	}
	if b.Cursor().Pos != before || string(b.Bytes()) != "hello there" {
		t.Errorf("after redo: %v %q", b.Cursor().Pos, b.Bytes())
	}
	if b.Redo() {
		t.Error("nothing left to redo")
	}
}

func TestRedoClearedByEdit(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, ""), clk)
	typeKeys(b, clk, "ab", 0)
	b.Undo()
	if !b.CanRedo() {
		t.Fatal("expected redo")
	}
	typeKeys(b, clk, "c", 0)
	if b.CanRedo() || b.Redo() {
		t.Error("edit should clear redo")
	}
	if string(b.Bytes()) != "c" {
		t.Errorf("text %q", b.Bytes())
	}
}

func TestUndoNoMergeIntoOlderStepAfterUndo(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, ""), clk)
	typeKeys(b, clk, "ab", 0)
	b.SetCursor(b.CursorAt(Pos{0, 0}))
	b.Type("x")
	b.Undo()
	// Cursor restored to (0,0); now typing "x" again must not glue onto "ab".
	b.SetCursor(b.CursorAt(Pos{0, 2}))
	typeKeys(b, clk, "c", 0)
	b.Undo()
	if string(b.Bytes()) != "ab" {
		t.Errorf("text %q", b.Bytes())
	}
}

func TestDirty(t *testing.T) {
	clk := newClock()
	b := withClock(mustNew(t, ""), clk)
	if b.Dirty() {
		t.Fatal("fresh buffer dirty")
	}
	typeKeys(b, clk, "abc", 0)
	if !b.Dirty() {
		t.Fatal("expected dirty")
	}
	b.MarkSaved()
	if b.Dirty() {
		t.Fatal("dirty after MarkSaved")
	}
	// Typing right after saving (same group window) must make it dirty and
	// must not merge into the saved step.
	typeKeys(b, clk, "d", 0)
	if !b.Dirty() {
		t.Fatal("expected dirty after edit post-save")
	}
	b.Undo()
	if b.Dirty() || string(b.Bytes()) != "abc" {
		t.Errorf("undo back to saved should be clean: dirty=%v %q", b.Dirty(), b.Bytes())
	}
	b.Undo()
	if !b.Dirty() {
		t.Error("undo past saved state should be dirty")
	}
	b.Redo()
	if b.Dirty() {
		t.Error("redo to saved state should be clean")
	}
	// Saved state lost when redo branch is discarded.
	b.Undo()
	typeKeys(b, clk, "z", 0)
	b.Undo() // back to empty, which is not the saved state ("abc")
	if !b.Dirty() {
		t.Error("expected dirty: saved state no longer reachable")
	}
	// Saving the empty/initial state.
	b.MarkSaved()
	typeKeys(b, clk, "q", 0)
	b.Undo()
	if b.Dirty() {
		t.Error("clean at initial state after MarkSaved")
	}
}

func TestUndoAfterSelectionReplaceAndJoin(t *testing.T) {
	b := mustNew(t, "ab\ncd")
	b.SetCursor(b.CursorAt(Pos{1, 0}))
	b.Backspace() // join
	if string(b.Bytes()) != "abcd" {
		t.Fatal("join failed")
	}
	b.Undo()
	if string(b.Bytes()) != "ab\ncd" || b.Cursor().Pos != (Pos{1, 0}) {
		t.Errorf("undo join: %q %v", b.Bytes(), b.Cursor().Pos)
	}
	b.Redo()
	if string(b.Bytes()) != "abcd" {
		t.Errorf("redo join: %q", b.Bytes())
	}
}

func TestMultilinePasteUndo(t *testing.T) {
	b := mustNew(t, "ab")
	b.Insert(Pos{0, 1}, "1\n2\n3")
	b.Undo()
	if string(b.Bytes()) != "ab" {
		t.Errorf("undo paste: %q", b.Bytes())
	}
	b.Redo()
	if string(b.Bytes()) != "a1\n2\n3b" {
		t.Errorf("redo paste: %q", b.Bytes())
	}
}

// --- fuzzing ---

// runEditScript applies a deterministic pseudo-random sequence of edits, then
// checks that undoing everything restores the original text, and that redoing
// everything restores the edited text.
func runEditScript(t testing.TB, seed int64, initial string, nOps int) {
	rng := rand.New(rand.NewSource(seed))
	b, _ := New([]byte(initial))
	if b.ReadOnly() {
		return
	}
	clk := newClock()
	b.SetClock(clk.now)
	want := string(b.Bytes())
	pieces := []string{"a", "b", " ", "\n", "xyz", "é", "é", "日", family, flag, "\t", "l1\nl2", "\r\n", ""}
	randPos := func() Pos {
		l := rng.Intn(b.LineCount() + 1)
		return Pos{l, rng.Intn(len(b.Line(l)) + 2)}
	}
	for i := 0; i < nOps; i++ {
		clk.advance(time.Duration(rng.Intn(1500)) * time.Millisecond)
		switch rng.Intn(6) {
		case 0, 1:
			b.Insert(randPos(), pieces[rng.Intn(len(pieces))])
		case 2:
			b.Delete(randPos(), randPos())
		case 3:
			b.Type(pieces[rng.Intn(len(pieces))])
		case 4:
			b.Backspace()
		case 5:
			b.SetCursor(b.CursorAt(randPos()))
			if rng.Intn(3) == 0 {
				b.SetCursor(b.Right(b.Cursor(), true))
			}
		}
		if rng.Intn(10) == 0 {
			b.MarkSaved()
		}
	}
	after := string(b.Bytes())
	steps := undoAll(b)
	if got := string(b.Bytes()); got != want {
		t.Fatalf("seed %d: undo all = %q, want %q", seed, got, want)
	}
	for i := 0; i < steps; i++ {
		if !b.Redo() {
			t.Fatalf("seed %d: redo %d failed", seed, i)
		}
	}
	if got := string(b.Bytes()); got != after {
		t.Fatalf("seed %d: redo all = %q, want %q", seed, got, after)
	}
}

func TestEditUndoSeeds(t *testing.T) {
	for seed := int64(0); seed < 200; seed++ {
		runEditScript(t, seed, "hello\nworld\n", 40)
	}
}

func FuzzEditUndo(f *testing.F) {
	f.Add(int64(1), "", uint8(20))
	f.Add(int64(2), "hello\nworld", uint8(40))
	f.Add(int64(3), "a\r\nb\r\n", uint8(30))
	f.Add(int64(4), "日本語\n"+family+flag+"é", uint8(60))
	f.Fuzz(func(t *testing.T, seed int64, initial string, n uint8) {
		runEditScript(t, seed, initial, int(n))
	})
}
