package buffer

import "testing"

func TestReplaceRangesIsOneUndoStep(t *testing.T) {
	b, _ := New([]byte("one two one\nthree one"))
	b.SetCursor(b.CursorAt(Pos{Line: 1, Col: 2}))
	n := b.ReplaceRanges([]Replacement{
		{Pos{0, 0}, Pos{0, 3}, "1"},
		{Pos{0, 8}, Pos{0, 11}, "uno"},
		{Pos{1, 6}, Pos{1, 9}, "日"},
	})
	if n != 3 {
		t.Fatalf("applied %d, want 3", n)
	}
	if got, want := string(b.Bytes()), "1 two uno\nthree 日"; got != want {
		t.Fatalf("text %q, want %q", got, want)
	}
	if !b.Undo() {
		t.Fatal("nothing to undo")
	}
	if got, want := string(b.Bytes()), "one two one\nthree one"; got != want {
		t.Fatalf("after undo %q, want %q", got, want)
	}
	if b.Cursor().Pos != (Pos{Line: 1, Col: 2}) {
		t.Fatalf("cursor after undo %+v", b.Cursor().Pos)
	}
	if b.Undo() {
		t.Fatal("replace was more than one undo step")
	}
	if !b.Redo() || string(b.Bytes()) != "1 two uno\nthree 日" {
		t.Fatalf("redo gave %q", b.Bytes())
	}
}

func TestReplaceRangesSkipsBadRangesAndReadOnly(t *testing.T) {
	b, _ := New([]byte("abcdef"))
	n := b.ReplaceRanges([]Replacement{
		{Pos{0, 0}, Pos{0, 2}, "X"},
		{Pos{0, 1}, Pos{0, 3}, "Y"}, // overlaps the first
		{Pos{0, 4}, Pos{0, 4}, ""},  // empty, nothing to insert
		{Pos{0, 4}, Pos{0, 6}, ""},  // a pure delete
	})
	if n != 2 || string(b.Bytes()) != "Xcd" {
		t.Fatalf("n=%d text=%q", n, b.Bytes())
	}
	ro, _ := New([]byte("a\xffb"))
	if ro.ReplaceRanges([]Replacement{{Pos{0, 0}, Pos{0, 1}, "z"}}) != 0 {
		t.Fatal("read-only buffer was edited")
	}
}
