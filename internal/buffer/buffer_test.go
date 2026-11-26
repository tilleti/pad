package buffer

import (
	"errors"
	"testing"
	"time"
)

func mustNew(t testing.TB, s string) *Buffer {
	t.Helper()
	b, err := New([]byte(s))
	if err != nil {
		t.Fatalf("New(%q): %v", s, err)
	}
	return b
}

// fakeClock is a manually advanced time source.
type fakeClock struct{ t time.Time }

func newClock() *fakeClock { return &fakeClock{t: time.Unix(1000, 0)} }

func (c *fakeClock) now() time.Time             { return c.t }
func (c *fakeClock) advance(d time.Duration)    { c.t = c.t.Add(d) }
func withClock(b *Buffer, c *fakeClock) *Buffer { b.SetClock(c.now); return b }

func TestLoadSaveRoundTrip(t *testing.T) {
	tests := []struct {
		name, in, out string
		lines         int
		ending        string
	}{
		{"empty", "", "", 1, "\n"},
		{"single no newline", "abc", "abc", 1, "\n"},
		{"lf", "a\nb\nc\n", "a\nb\nc\n", 4, "\n"},
		{"lf no final newline", "a\nb", "a\nb", 2, "\n"},
		{"crlf", "a\r\nb\r\n", "a\r\nb\r\n", 3, "\r\n"},
		{"crlf no final newline", "a\r\nb", "a\r\nb", 2, "\r\n"},
		{"only newline", "\n", "\n", 2, "\n"},
		{"blank lines", "\n\n", "\n\n", 3, "\n"},
		// Mixed endings: the first break decides, everything is normalized.
		{"mixed starts lf", "a\nb\r\nc\n", "a\nb\nc\n", 4, "\n"},
		{"mixed starts crlf", "a\r\nb\nc", "a\r\nb\r\nc", 3, "\r\n"},
		{"lone cr kept", "a\rb\n", "a\rb\n", 2, "\n"},
		{"unicode", "héllo 👨‍👩‍👧\n日本\n", "héllo 👨‍👩‍👧\n日本\n", 3, "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := mustNew(t, tt.in)
			if b.LineCount() != tt.lines {
				t.Errorf("LineCount = %d, want %d", b.LineCount(), tt.lines)
			}
			if b.LineEnding() != tt.ending {
				t.Errorf("LineEnding = %q, want %q", b.LineEnding(), tt.ending)
			}
			if got := string(b.Bytes()); got != tt.out {
				t.Errorf("Bytes = %q, want %q", got, tt.out)
			}
			if b.Dirty() || b.ReadOnly() {
				t.Errorf("fresh buffer: Dirty=%v ReadOnly=%v", b.Dirty(), b.ReadOnly())
			}
		})
	}
}

func TestInvalidUTF8ReadOnly(t *testing.T) {
	in := "ok\n\xff\xfe bad\n"
	b, err := New([]byte(in))
	if !errors.Is(err, ErrInvalidUTF8) {
		t.Fatalf("err = %v, want ErrInvalidUTF8", err)
	}
	if b == nil || !b.ReadOnly() {
		t.Fatal("want non-nil read-only buffer")
	}
	if string(b.Bytes()) != in {
		t.Errorf("Bytes = %q, want original", b.Bytes())
	}
	b.Insert(Pos{0, 0}, "x")
	b.Delete(Pos{0, 0}, Pos{0, 1})
	b.Type("y")
	b.Backspace()
	if b.Undo() || string(b.Bytes()) != in || b.Version() != 0 {
		t.Errorf("read-only buffer changed: %q v=%d", b.Bytes(), b.Version())
	}
}

func TestInsertDelete(t *testing.T) {
	tests := []struct {
		name  string
		in    string
		op    func(b *Buffer)
		want  string
		wantC Pos
	}{
		{"insert mid line", "hello", func(b *Buffer) { b.Insert(Pos{0, 2}, "XY") }, "heXYllo", Pos{0, 4}},
		{"insert newline", "ab", func(b *Buffer) { b.Insert(Pos{0, 1}, "\n") }, "a\nb", Pos{1, 0}},
		{"insert multi-line", "ab\ncd", func(b *Buffer) { b.Insert(Pos{0, 1}, "1\n2\n3") }, "a1\n2\n3b\ncd", Pos{2, 1}},
		{"insert crlf normalized", "ab", func(b *Buffer) { b.Insert(Pos{0, 1}, "x\r\ny\rz") }, "ax\ny\nzb", Pos{2, 1}},
		{"insert at doc end", "a\nb", func(b *Buffer) { b.Insert(Pos{9, 9}, "!") }, "a\nb!", Pos{1, 2}},
		{"insert invalid utf8", "a", func(b *Buffer) { b.Insert(Pos{0, 1}, "\xff") }, "a�", Pos{0, 4}},
		{"delete within line", "hello", func(b *Buffer) { b.Delete(Pos{0, 1}, Pos{0, 3}) }, "hlo", Pos{0, 1}},
		{"delete across lines", "abc\ndef\nghi", func(b *Buffer) { b.Delete(Pos{0, 1}, Pos{2, 2}) }, "ai", Pos{0, 1}},
		{"delete reversed args", "abc", func(b *Buffer) { b.Delete(Pos{0, 3}, Pos{0, 1}) }, "a", Pos{0, 1}},
		{"delete line break", "a\nb", func(b *Buffer) { b.Delete(Pos{0, 1}, Pos{1, 0}) }, "ab", Pos{0, 1}},
		{"delete nothing", "abc", func(b *Buffer) { b.Delete(Pos{0, 1}, Pos{0, 1}) }, "abc", Pos{}},
		{"delete all", "a\nb", func(b *Buffer) { b.Delete(Pos{0, 0}, Pos{5, 5}) }, "", Pos{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := mustNew(t, tt.in)
			tt.op(b)
			if got := string(b.Bytes()); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
			if b.Cursor().Pos != tt.wantC {
				t.Errorf("cursor = %v, want %v", b.Cursor().Pos, tt.wantC)
			}
		})
	}
}

func TestInsertReturnAndText(t *testing.T) {
	b := mustNew(t, "ab\ncd")
	if end := b.Insert(Pos{0, 1}, "x\ny"); end != (Pos{1, 1}) {
		t.Errorf("end = %v", end)
	}
	if got := b.Text(Pos{0, 0}, b.DocEndPos()); got != "ax\nyb\ncd" {
		t.Errorf("Text = %q", got)
	}
	if got := b.Text(Pos{1, 1}, Pos{0, 1}); got != "x\ny" {
		t.Errorf("Text reversed = %q", got)
	}
	if b.Line(-1) != "" || b.Line(99) != "" {
		t.Error("out of range Line should be empty")
	}
}

func TestCRLFEditKeepsEnding(t *testing.T) {
	b := mustNew(t, "a\r\nb")
	b.Insert(Pos{1, 1}, "\nc")
	if got := string(b.Bytes()); got != "a\r\nb\r\nc" {
		t.Errorf("Bytes = %q", got)
	}
}

func TestBackspaceDelete(t *testing.T) {
	tests := []struct {
		name string
		in   string
		at   Pos
		fn   func(b *Buffer)
		want string
		cur  Pos
	}{
		{"backspace char", "abc", Pos{0, 2}, (*Buffer).Backspace, "ac", Pos{0, 1}},
		{"backspace joins lines", "ab\ncd", Pos{1, 0}, (*Buffer).Backspace, "abcd", Pos{0, 2}},
		{"backspace at doc start", "ab", Pos{0, 0}, (*Buffer).Backspace, "ab", Pos{0, 0}},
		{"backspace whole emoji", "a👨‍👩‍👧b", Pos{0, len("a👨‍👩‍👧")}, (*Buffer).Backspace, "ab", Pos{0, 1}},
		{"backspace combining", "éx", Pos{0, 3}, (*Buffer).Backspace, "x", Pos{0, 0}},
		{"delete char", "abc", Pos{0, 1}, (*Buffer).DeleteForward, "ac", Pos{0, 1}},
		{"delete joins lines", "ab\ncd", Pos{0, 2}, (*Buffer).DeleteForward, "abcd", Pos{0, 2}},
		{"delete at doc end", "ab", Pos{0, 2}, (*Buffer).DeleteForward, "ab", Pos{0, 2}},
		{"delete whole flag", "🇺🇸x", Pos{0, 0}, (*Buffer).DeleteForward, "x", Pos{0, 0}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := mustNew(t, tt.in)
			b.SetCursor(b.CursorAt(tt.at))
			tt.fn(b)
			if got := string(b.Bytes()); got != tt.want {
				t.Errorf("text = %q, want %q", got, tt.want)
			}
			if b.Cursor().Pos != tt.cur {
				t.Errorf("cursor = %v, want %v", b.Cursor().Pos, tt.cur)
			}
		})
	}
}

func TestSelectionReplace(t *testing.T) {
	b := mustNew(t, "hello world")
	c := b.CursorAt(Pos{0, 6})
	c = b.WordRight(c, true) // select "world"
	b.SetCursor(c)
	if b.SelectedText() != "world" {
		t.Fatalf("selected %q", b.SelectedText())
	}
	b.Type("there")
	if got := string(b.Bytes()); got != "hello there" {
		t.Errorf("after Type: %q", got)
	}
	if b.Cursor().HasSel || b.Cursor().Pos != (Pos{0, 11}) {
		t.Errorf("cursor = %+v", b.Cursor())
	}
	// The replace is a single undo step and restores the selection.
	if !b.Undo() || string(b.Bytes()) != "hello world" {
		t.Errorf("after Undo: %q", b.Bytes())
	}
	if b.SelectedText() != "world" {
		t.Errorf("selection after undo = %q", b.SelectedText())
	}
	if b.CanUndo() {
		t.Error("replace should have been one step")
	}
}

func TestSelectionDelete(t *testing.T) {
	for _, name := range []string{"backspace", "delete"} {
		b := mustNew(t, "abc\ndef")
		b.SetCursor(b.Right(b.CursorAt(Pos{0, 1}), false))
		c := b.Down(b.Cursor(), true) // select from (0,2) to (1,2)
		b.SetCursor(c)
		if name == "backspace" {
			b.Backspace()
		} else {
			b.DeleteForward()
		}
		if got := string(b.Bytes()); got != "abf" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestSelectAllAndLine(t *testing.T) {
	b := mustNew(t, "one\ntwo\nthree")
	b.SetCursor(b.SelectAll(b.Cursor()))
	if b.SelectedText() != "one\ntwo\nthree" {
		t.Errorf("SelectAll = %q", b.SelectedText())
	}
	b.SetCursor(b.SelectLine(b.CursorAt(Pos{1, 2})))
	if b.SelectedText() != "two\n" {
		t.Errorf("SelectLine = %q", b.SelectedText())
	}
	b.SetCursor(b.SelectLine(b.CursorAt(Pos{2, 1})))
	if b.SelectedText() != "three" {
		t.Errorf("SelectLine last = %q", b.SelectedText())
	}
	empty := mustNew(t, "")
	if c := empty.SelectAll(empty.Cursor()); c.HasSel {
		t.Error("SelectAll on empty buffer should not select")
	}
}

func TestDisplayColumns(t *testing.T) {
	tests := []struct {
		line string
		col  int
		want int
	}{
		{"abc", 2, 2},
		{"日本語", 3, 2},
		{"日本語", 9, 6},
		{"a\tb", 1, 1},
		{"a\tb", 2, 4}, // tab to next multiple of 4
		{"abcd\tx", 5, 8},
		{"\t\t", 2, 8},
		{"éx", 3, 1},
		{"👨‍👩‍👧x", len("👨‍👩‍👧"), 2},
		{"🇺🇸x", len("🇺🇸"), 2},
	}
	for _, tt := range tests {
		b := mustNew(t, tt.line)
		if got := b.DisplayCol(Pos{0, tt.col}); got != tt.want {
			t.Errorf("DisplayCol(%q,%d) = %d, want %d", tt.line, tt.col, got, tt.want)
		}
	}
	b := mustNew(t, "a\tb")
	b.SetTabWidth(8)
	if got := b.DisplayCol(Pos{0, 2}); got != 8 {
		t.Errorf("tab width 8: %d", got)
	}
}

func TestVersion(t *testing.T) {
	b := mustNew(t, "")
	b.Insert(Pos{}, "a")
	b.Insert(Pos{0, 1}, "b")
	b.Undo()
	b.Redo()
	if b.Version() != 4 {
		t.Errorf("Version = %d, want 4", b.Version())
	}
	b.SetCursor(b.DocEnd(b.Cursor(), false))
	if b.Version() != 4 {
		t.Error("cursor moves must not change Version")
	}
}

func TestMixedEndings(t *testing.T) {
	tests := []struct {
		name   string
		data   string
		mixed  bool
		ending string
	}{
		{"empty", "", false, "\n"},
		{"no line breaks", "abc", false, "\n"},
		{"LF", "a\nb\n", false, "\n"},
		{"CRLF", "a\r\nb\r\n", false, "\r\n"},
		{"lone CR only", "a\rb\r", false, "\n"},
		{"LF then CRLF", "a\nb\r\nc", true, "\n"},
		{"CRLF then LF", "a\r\nb\nc", true, "\r\n"},
		{"CRLF then lone CR", "a\r\nb\rc", true, "\r\n"},
		{"LF then lone CR", "a\nb\rc", true, "\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, err := New([]byte(tt.data))
			if err != nil {
				t.Fatal(err)
			}
			if b.MixedEndings() != tt.mixed {
				t.Errorf("MixedEndings = %v, want %v", b.MixedEndings(), tt.mixed)
			}
			if b.LineEnding() != tt.ending {
				t.Errorf("LineEnding = %q, want %q", b.LineEnding(), tt.ending)
			}
		})
	}
}
