package buffer

import "testing"

const (
	family = "👨‍👩‍👧" // man ZWJ woman ZWJ girl: one cluster, 18 bytes
	flag   = "🇺🇸"    // two regional indicators: one cluster
	eAcute = "é"    // e + combining acute: one cluster, 3 bytes
)

func TestGraphemeLeftRight(t *testing.T) {
	tests := []struct {
		name  string
		line  string
		steps []int // cumulative expected columns walking right from 0
	}{
		{"ascii", "abc", []int{1, 2, 3}},
		{"zwj family", "a" + family + "b", []int{1, 1 + len(family), 2 + len(family)}},
		{"flag", flag + "x", []int{len(flag), len(flag) + 1}},
		{"combining", eAcute + "x", []int{3, 4}},
		{"cjk", "日本", []int{3, 6}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := mustNew(t, tt.line)
			c := b.CursorAt(Pos{})
			for _, want := range tt.steps {
				c = b.Right(c, false)
				if c.Pos.Col != want {
					t.Fatalf("Right: col %d, want %d", c.Pos.Col, want)
				}
			}
			// Walk back.
			for i := len(tt.steps) - 2; i >= -1; i-- {
				want := 0
				if i >= 0 {
					want = tt.steps[i]
				}
				c = b.Left(c, false)
				if c.Pos.Col != want {
					t.Fatalf("Left: col %d, want %d", c.Pos.Col, want)
				}
			}
		})
	}
}

func TestLeftRightWrapAndCollapse(t *testing.T) {
	b := mustNew(t, "ab\ncd")
	c := b.CursorAt(Pos{0, 2})
	if c = b.Right(c, false); c.Pos != (Pos{1, 0}) {
		t.Errorf("Right wrap: %v", c.Pos)
	}
	if c = b.Left(c, false); c.Pos != (Pos{0, 2}) {
		t.Errorf("Left wrap: %v", c.Pos)
	}
	if c = b.Left(b.CursorAt(Pos{}), false); c.Pos != (Pos{}) {
		t.Errorf("Left at start: %v", c.Pos)
	}
	if c = b.Right(b.CursorAt(Pos{1, 2}), false); c.Pos != (Pos{1, 2}) {
		t.Errorf("Right at end: %v", c.Pos)
	}
	// With a selection, Left/Right collapse to its edges.
	sel := b.Right(b.Right(b.CursorAt(Pos{0, 0}), true), true) // (0,0)-(0,2)
	if got := b.Left(sel, false); got.Pos != (Pos{0, 0}) || got.HasSel {
		t.Errorf("Left collapse: %+v", got)
	}
	if got := b.Right(sel, false); got.Pos != (Pos{0, 2}) || got.HasSel {
		t.Errorf("Right collapse: %+v", got)
	}
	// Extending back to the anchor leaves no selection.
	if got := b.Left(b.Right(b.CursorAt(Pos{}), true), true); got.HasSel {
		t.Errorf("extend back to anchor: %+v", got)
	}
}

func TestSnapMidCluster(t *testing.T) {
	b := mustNew(t, "x"+eAcute+"y")
	// A column inside the cluster snaps down in CursorAt.
	if c := b.CursorAt(Pos{0, 2}); c.Pos.Col != 1 {
		t.Errorf("CursorAt mid-cluster = %d", c.Pos.Col)
	}
	// Insert "e" before an existing accent: the cursor must not sit inside
	// the merged cluster.
	b2 := mustNew(t, "́")
	b2.Insert(Pos{}, "e")
	if b2.Cursor().Pos.Col != 3 {
		t.Errorf("cursor after merging insert = %d, want 3", b2.Cursor().Pos.Col)
	}
}

func TestUpDownPreferredColumn(t *testing.T) {
	// Line 0 has 6 display columns, line 1 is short, line 2 is wide chars.
	b := mustNew(t, "abcdef\nx\n日本語\n\tz")
	c := b.CursorAt(Pos{0, 5}) // display col 5
	c = b.Down(c, false)
	if c.Pos != (Pos{1, 1}) || c.PreferredCol != 5 {
		t.Fatalf("short line: %+v", c)
	}
	c = b.Down(c, false) // col 5 falls inside 本 (cols 2-3)? 日=0-1 本=2-3 語=4-5 -> 語 starts at 6 bytes
	if c.Pos != (Pos{2, 6}) {
		t.Fatalf("wide line: %+v", c)
	}
	c = b.Up(b.Up(c, false), false)
	if c.Pos != (Pos{0, 5}) {
		t.Fatalf("back up: %+v", c)
	}
	// Preferred col in the middle of a wide char snaps to the char start.
	c = b.CursorAt(Pos{0, 3}) // display 3
	c = b.Down(b.Down(c, false), false)
	if c.Pos != (Pos{2, 3}) { // 本 covers display cols 2-3, starts at byte 3
		t.Fatalf("snap to wide start: %+v", c)
	}
	// Tab line: tab covers display 0-3, z is at 4.
	c = b.Down(c, false)
	c = b.CursorAt(Pos{2, 0})
	c = b.Down(c, false)
	if c.Pos != (Pos{3, 0}) {
		t.Fatalf("tab: %+v", c)
	}
	c = b.CursorAt(Pos{0, 4})
	c = b.Down(b.Down(b.Down(c, false), false), false)
	if c.Pos != (Pos{3, 1}) {
		t.Fatalf("tab to z: %+v", c)
	}
	// Past the end of a longer preferred column: clamp to line end.
	c = b.CursorAt(Pos{0, 6})
	c = b.Down(c, false)
	if c.Pos != (Pos{1, 1}) {
		t.Fatalf("clamp: %+v", c)
	}
}

func TestUpDownEdges(t *testing.T) {
	b := mustNew(t, "abc\ndef")
	if c := b.Up(b.CursorAt(Pos{0, 2}), false); c.Pos != (Pos{0, 0}) {
		t.Errorf("Up on first line: %v", c.Pos)
	}
	if c := b.Down(b.CursorAt(Pos{1, 1}), false); c.Pos != (Pos{1, 3}) {
		t.Errorf("Down on last line: %v", c.Pos)
	}
	// Extend selects while moving.
	c := b.Down(b.CursorAt(Pos{0, 1}), true)
	if from, to, ok := c.Selection(); !ok || from != (Pos{0, 1}) || to != (Pos{1, 1}) {
		t.Errorf("selection %v %v %v", from, to, ok)
	}
}

func TestPageUpDown(t *testing.T) {
	b := mustNew(t, "a\nb\nc\nd\ne")
	c := b.PageDown(b.CursorAt(Pos{}), 3, false)
	if c.Pos.Line != 3 {
		t.Errorf("PageDown: %v", c.Pos)
	}
	c = b.PageDown(c, 10, false)
	if c.Pos.Line != 4 {
		t.Errorf("PageDown clamp: %v", c.Pos)
	}
	c = b.PageUp(c, 2, false)
	if c.Pos.Line != 2 {
		t.Errorf("PageUp: %v", c.Pos)
	}
	c = b.PageUp(c, 10, false)
	if c.Pos.Line != 0 {
		t.Errorf("PageUp clamp: %v", c.Pos)
	}
}

func TestWordMovement(t *testing.T) {
	b := mustNew(t, "foo_bar  baz.qux\n  next")
	var got []Pos
	c := b.CursorAt(Pos{})
	for i := 0; i < 7; i++ {
		c = b.WordRight(c, false)
		got = append(got, c.Pos)
	}
	want := []Pos{{0, 7}, {0, 12}, {0, 13}, {0, 16}, {1, 0}, {1, 6}, {1, 6}}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("WordRight #%d = %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
	got = nil
	for i := 0; i < 7; i++ {
		c = b.WordLeft(c, false)
		got = append(got, c.Pos)
	}
	want = []Pos{{1, 2}, {1, 0}, {0, 16}, {0, 13}, {0, 12}, {0, 9}, {0, 0}}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("WordLeft #%d = %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestWordMovementGraphemes(t *testing.T) {
	// A combining accent must not split a word, and emoji count as "other".
	b := mustNew(t, "caf"+eAcute+" "+family)
	c := b.WordRight(b.CursorAt(Pos{}), false)
	if c.Pos.Col != len("caf"+eAcute) {
		t.Errorf("WordRight = %d", c.Pos.Col)
	}
	c = b.WordRight(c, false)
	if c.Pos.Col != len("caf"+eAcute+" "+family) {
		t.Errorf("WordRight emoji = %d", c.Pos.Col)
	}
	c = b.WordLeft(c, false)
	if c.Pos.Col != len("caf"+eAcute+" ") {
		t.Errorf("WordLeft emoji = %d", c.Pos.Col)
	}
	c = b.WordLeft(c, false)
	if c.Pos.Col != 0 {
		t.Errorf("WordLeft word = %d", c.Pos.Col)
	}
}

func TestHomeEnd(t *testing.T) {
	b := mustNew(t, "  \tfoo bar\nx")
	c := b.CursorAt(Pos{0, 8})
	c = b.Home(c, false)
	if c.Pos.Col != 3 {
		t.Errorf("Home 1: %d", c.Pos.Col)
	}
	c = b.Home(c, false)
	if c.Pos.Col != 0 {
		t.Errorf("Home 2: %d", c.Pos.Col)
	}
	c = b.Home(c, false)
	if c.Pos.Col != 3 {
		t.Errorf("Home 3: %d", c.Pos.Col)
	}
	if c = b.LineEnd(c, false); c.Pos.Col != len("  \tfoo bar") {
		t.Errorf("LineEnd: %d", c.Pos.Col)
	}
	if c = b.LineStart(c, false); c.Pos.Col != 0 {
		t.Errorf("LineStart: %d", c.Pos.Col)
	}
	if c = b.DocEnd(c, false); c.Pos != (Pos{1, 1}) {
		t.Errorf("DocEnd: %v", c.Pos)
	}
	if c = b.DocStart(c, true); c.Pos != (Pos{}) || !c.HasSel || c.Anchor != (Pos{1, 1}) {
		t.Errorf("DocStart extend: %+v", c)
	}
	// Line of only blanks: Home goes to 0 when at the end of the blanks.
	b2 := mustNew(t, "   ")
	if c := b2.Home(b2.CursorAt(Pos{0, 3}), false); c.Pos.Col != 0 {
		t.Errorf("blank Home: %d", c.Pos.Col)
	}
}

func TestSwapCursorKeepsUndoGroup(t *testing.T) {
	b, _ := New([]byte("abc\ndef"))
	b.Type("x")
	b.Type("y") // one undo group: typing in place
	old := b.SwapCursor(b.CursorAt(Pos{Line: 1, Col: 1}))
	if b.Cursor().Pos != (Pos{Line: 1, Col: 1}) {
		t.Fatalf("cursor = %+v", b.Cursor().Pos)
	}
	b.SwapCursor(old)
	b.Type("z") // continues the same group
	b.Undo()
	if got := b.Line(0); got != "abc" {
		t.Errorf("one undo should remove xyz, line = %q", got)
	}
	b.SwapCursor(Cursor{Pos: Pos{Line: 99, Col: 99}})
	if c := b.Cursor(); c.Pos.Line != 1 {
		t.Errorf("out-of-range cursor not clamped: %+v", c.Pos)
	}
}
