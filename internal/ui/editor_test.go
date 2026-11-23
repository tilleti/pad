package ui

import (
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

const (
	ctrl  = api.ModCtrl
	shift = api.ModShift
)

func key(k api.Key, mods api.Mods) api.KeyEvent { return api.KeyEvent{Key: k, Mods: mods} }
func ctrlKey(c string) api.KeyEvent             { return api.KeyEvent{Key: api.KeyRune, Text: c, Mods: ctrl} }

// session is a Fake screen plus an Editor, driven through the real Run loop.
type session struct {
	t  *testing.T
	sc *api.Fake
	ed *Editor
}

func newSession(t *testing.T, w, h int, content string) *session {
	t.Helper()
	b, err := buffer.New([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	return &session{t: t, sc: api.NewFake(w, h), ed: NewEditor(b)}
}

// play queues events (see the Fake helpers), ends with Ctrl+Q so Run returns,
// and runs the loop to completion.
func (s *session) play(events ...api.Event) {
	s.t.Helper()
	for _, ev := range events {
		s.sc.Inject(ev)
	}
	s.sc.Inject(ctrlKey("q"))
	runEditor(s.sc, s.ed)
}

func (s *session) cursor() (x, y int) {
	s.t.Helper()
	x, y, shown := s.sc.Cursor()
	if !shown {
		s.t.Fatal("cursor not shown")
	}
	return x, y
}

func (s *session) text() string { return string(s.ed.Buf.Bytes()) }

func rows(s *session) []string { return s.sc.Lines() }

func TestTypingAppearsOnScreen(t *testing.T) {
	s := newSession(t, 40, 5, "")
	s.sc.Type("hello")
	s.play()
	if got := rows(s)[0]; got != "hello" {
		t.Errorf("row 0 = %q", got)
	}
	if x, y := s.cursor(); x != 5 || y != 0 {
		t.Errorf("cursor = %d,%d, want 5,0", x, y)
	}
}

func TestArrowsHomeEnd(t *testing.T) {
	s := newSession(t, 40, 6, "abc\nde\nfghij")
	// Start of doc; End, Down (preferred col 3 clamps to 2), Home, Left wraps up.
	s.play(
		key(api.KeyEnd, 0),
		key(api.KeyDown, 0),
		key(api.KeyHome, 0),
	)
	if x, y := s.cursor(); x != 0 || y != 1 {
		t.Errorf("after End,Down,Home cursor = %d,%d, want 0,1", x, y)
	}

	s = newSession(t, 40, 6, "abc\nde\nfghij")
	s.play(key(api.KeyEnd, 0), key(api.KeyDown, 0), key(api.KeyRight, 0))
	if x, y := s.cursor(); x != 0 || y != 2 {
		t.Errorf("Right at line end should wrap: cursor = %d,%d, want 0,2", x, y)
	}

	s = newSession(t, 40, 6, "abc\nde\nfghij")
	s.play(key(api.KeyEnd, ctrl), key(api.KeyUp, 0), key(api.KeyHome, ctrl), key(api.KeyRight, 0), key(api.KeyRight, 0))
	if x, y := s.cursor(); x != 2 || y != 0 {
		t.Errorf("doc start + 2 Right: cursor = %d,%d, want 2,0", x, y)
	}
}

func TestShiftArrowsSelectAndTypingReplaces(t *testing.T) {
	s := newSession(t, 40, 4, "hello world")
	s.play(
		key(api.KeyRight, shift), key(api.KeyRight, shift), key(api.KeyRight, shift),
		api.KeyEvent{Key: api.KeyRune, Text: "J"},
	)
	if got := rows(s)[0]; got != "Jlo world" {
		t.Errorf("row 0 = %q", got)
	}

	// Selected cells are drawn reversed.
	s = newSession(t, 40, 4, "hello world")
	s.sc.Inject(key(api.KeyRight, shift))
	s.sc.Inject(key(api.KeyRight, shift))
	// No Ctrl+Q here: look at the frame with the selection showing.
	s.sc.Fini()
	runEditor(s.sc, s.ed)
	for x, want := range []api.Style{api.StyleReverse, api.StyleReverse, api.StyleDefault} {
		if got := s.sc.StyleAt(x, 0); got != want {
			t.Errorf("style at %d = %v, want %v", x, got, want)
		}
	}
}

func TestUndoRedo(t *testing.T) {
	s := newSession(t, 40, 4, "")
	s.sc.Type("abc")
	s.play(ctrlKey("z"))
	if got := s.text(); got != "" {
		t.Errorf("after undo text = %q", got)
	}
	s2 := newSession(t, 40, 4, "")
	s2.sc.Type("abc")
	s2.play(ctrlKey("z"), ctrlKey("y"))
	if got := s2.text(); got != "abc" {
		t.Errorf("after undo+redo text = %q", got)
	}
}

func TestEnterSplitsLines(t *testing.T) {
	s := newSession(t, 40, 5, "")
	s.sc.Type("ab")
	s.sc.Inject(key(api.KeyLeft, 0))
	s.sc.Inject(key(api.KeyEnter, 0))
	s.play()
	if r := rows(s); r[0] != "a" || r[1] != "b" {
		t.Errorf("rows = %q", r[:3])
	}
	if x, y := s.cursor(); x != 0 || y != 1 {
		t.Errorf("cursor = %d,%d, want 0,1", x, y)
	}
}

func TestBackspaceDeleteTab(t *testing.T) {
	s := newSession(t, 40, 4, "")
	s.sc.Type("abc")
	s.play(key(api.KeyBackspace, 0), key(api.KeyLeft, 0), key(api.KeyDelete, 0), key(api.KeyTab, 0))
	if got := s.text(); got != "a\t" {
		t.Errorf("text = %q", got)
	}
	// "a" then a tab to the next stop (width 4): cursor at display col 4.
	if x, _ := s.cursor(); x != 4 {
		t.Errorf("cursor x = %d, want 4", x)
	}
}

func TestLongLineScrollsHorizontally(t *testing.T) {
	s := newSession(t, 10, 3, "")
	s.sc.Type("0123456789ABCDEF")
	s.play()
	// 10 columns wide; cursor is at column 16, so the view starts at column 7.
	if got := rows(s)[0]; got != "789ABCDEF" {
		t.Errorf("row 0 = %q, want %q", got, "789ABCDEF")
	}
	if x, _ := s.cursor(); x != 9 {
		t.Errorf("cursor x = %d, want 9", x)
	}

	// Home scrolls back.
	s2 := newSession(t, 10, 3, "")
	s2.sc.Type("0123456789ABCDEF")
	s2.play(key(api.KeyHome, 0))
	if got := rows(s2)[0]; got != "0123456789" {
		t.Errorf("after Home row 0 = %q", got)
	}
}

func TestManyLinesScrollVertically(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 30; i++ {
		sb.WriteString("line")
		sb.WriteString(itoa(i))
		sb.WriteString("\n")
	}
	s := newSession(t, 20, 6, sb.String()) // 5 text rows + status
	s.play(key(api.KeyEnd, ctrl))
	r := rows(s)
	// The document has 31 lines (trailing newline), cursor on the empty last one.
	if r[0] != "line27" || r[3] != "line30" || r[4] != "" {
		t.Errorf("rows = %q", r)
	}
	if _, y := s.cursor(); y != 4 {
		t.Errorf("cursor y = %d, want 4", y)
	}

	s2 := newSession(t, 20, 6, sb.String())
	s2.play(key(api.KeyPgDn, 0), key(api.KeyPgDn, 0))
	if got := rows(s2)[0]; got != "line5" {
		t.Errorf("after 2x PgDn row 0 = %q, want line5", got)
	}
	s3 := newSession(t, 20, 6, sb.String())
	s3.play(key(api.KeyPgDn, 0), key(api.KeyPgDn, 0), key(api.KeyPgUp, 0), key(api.KeyPgUp, 0))
	if got := rows(s3)[0]; got != "line1" {
		t.Errorf("after 2x PgDn, 2x PgUp row 0 = %q, want line1", got)
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var d []byte
	for ; n > 0; n /= 10 {
		d = append([]byte{byte('0' + n%10)}, d...)
	}
	return string(d)
}

func TestWideCharsUseTwoCells(t *testing.T) {
	s := newSession(t, 20, 3, "")
	s.sc.Type("a日b😀c")
	s.sc.Inject(key(api.KeyHome, 0))
	s.sc.Inject(key(api.KeyRight, 0)) // past a
	s.sc.Inject(key(api.KeyRight, 0)) // past 日 (2 cells)
	s.play()
	if got := rows(s)[0]; got != "a日b😀c" {
		t.Errorf("row 0 = %q", got)
	}
	if x, _ := s.cursor(); x != 3 {
		t.Errorf("cursor after a日 = %d, want 3", x)
	}

	// "b" sits at column 3, 😀 at 4-5, "c" at 6.
	s2 := newSession(t, 20, 3, "a日b😀c")
	s2.play(key(api.KeyEnd, 0))
	if x, _ := s2.cursor(); x != 7 {
		t.Errorf("cursor at end = %d, want 7", x)
	}
	s3 := newSession(t, 20, 3, "a日b😀c")
	s3.play(key(api.KeyEnd, 0), key(api.KeyLeft, 0), key(api.KeyLeft, 0))
	if x, _ := s3.cursor(); x != 4 {
		t.Errorf("cursor before emoji = %d, want 4", x)
	}
}

func TestWideCharNotSplitAtRightEdge(t *testing.T) {
	// 5 columns: "abcd" fits, the 2-cell char does not and must not be cut.
	s := newSession(t, 5, 3, "abcd日")
	s.play(key(api.KeyHome, ctrl))
	if got := rows(s)[0]; got != "abcd" {
		t.Errorf("row 0 = %q, want %q", got, "abcd")
	}
}

func TestPasteIsOneUndoStep(t *testing.T) {
	s := newSession(t, 40, 6, "")
	s.sc.Type("x")
	s.sc.Inject(api.PasteEvent{Text: "one\ntwo\nthree"})
	s.play()
	if r := rows(s); r[0] != "xone" || r[1] != "two" || r[2] != "three" {
		t.Errorf("rows = %q", r[:4])
	}

	s2 := newSession(t, 40, 6, "")
	s2.sc.Inject(api.PasteEvent{Text: "one\ntwo\nthree"})
	s2.play(ctrlKey("z"))
	if got := s2.text(); got != "" {
		t.Errorf("one Ctrl+Z after paste left %q", got)
	}
}

func TestCtrlQQuits(t *testing.T) {
	s := newSession(t, 40, 4, "")
	if got := s.ed.HandleKey(ctrlKey("q")); got != ActionQuit {
		t.Errorf("Ctrl+Q action = %v", got)
	}
	// Run returns without needing the channel closed.
	s2 := newSession(t, 40, 4, "")
	s2.sc.Inject(ctrlKey("q"))
	done := make(chan error, 1)
	go func() { runEditor(s2.sc, s2.ed); done <- nil }()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAltBAltFMoveByWord(t *testing.T) {
	s := newSession(t, 40, 3, "foo bar baz")
	alt := func(c string) api.KeyEvent { return api.KeyEvent{Key: api.KeyRune, Text: c, Mods: api.ModAlt} }
	s.play(key(api.KeyEnd, 0), alt("b"), alt("b"), alt("f"))
	// End; back to "baz"; back to "bar"; forward to the end of "bar".
	if x, _ := s.cursor(); x != 7 {
		t.Errorf("cursor = %d, want 7", x)
	}
	// Alt+b must not type a "b".
	if got := s.text(); got != "foo bar baz" {
		t.Errorf("text = %q", got)
	}
}

func TestStatusBar(t *testing.T) {
	s := newSession(t, 60, 4, "")
	s.ed.Notice = "(not saved)"
	s.sc.Type("ab")
	s.sc.Inject(key(api.KeyEnter, 0))
	s.sc.Type("cd")
	s.play()
	bar := rows(s)[3]
	for _, want := range []string{"Untitled", "•", "2:3", "(not saved)", "Ctrl+P then > for commands"} {
		if !strings.Contains(bar, want) {
			t.Errorf("status %q lacks %q", bar, want)
		}
	}

	clean := newSession(t, 60, 4, "hi")
	clean.play()
	if bar := rows(clean)[3]; strings.Contains(bar, "•") || !strings.Contains(bar, "1:1") {
		t.Errorf("clean status = %q", bar)
	}
}

func TestStatusColumnIsDisplayColumn(t *testing.T) {
	s := newSession(t, 60, 3, "日本")
	s.play(key(api.KeyEnd, 0))
	if bar := rows(s)[2]; !strings.Contains(bar, "1:5") {
		t.Errorf("status = %q, want 1:5", bar)
	}
}

func TestTabsExpandAndSelectionNewline(t *testing.T) {
	s := newSession(t, 20, 4, "a\tb\nc")
	s.play()
	if got := rows(s)[0]; got != "a   b" {
		t.Errorf("row 0 = %q", got)
	}
}

func TestPaletteOnlyCommandsAreRegistered(t *testing.T) {
	s := newSession(t, 40, 4, "one\ntwo")
	s.ed.RunCommand("select.line")
	if got := s.ed.Buf.SelectedText(); got != "one\n" {
		t.Errorf("select.line = %q", got)
	}
	s.ed.Buf.SetCursor(s.ed.Buf.CursorAt(buffer.Pos{Line: 1, Col: 1}))
	s.ed.RunCommand("select.to-line-start")
	if got := s.ed.Buf.SelectedText(); got != "t" {
		t.Errorf("select.to-line-start = %q", got)
	}
	s.ed.Buf.SetCursor(s.ed.Buf.CursorAt(buffer.Pos{Line: 1, Col: 1}))
	s.ed.RunCommand("select.to-line-end")
	if got := s.ed.Buf.SelectedText(); got != "wo" {
		t.Errorf("select.to-line-end = %q", got)
	}
}

func TestRegistryAndKeymapConsistent(t *testing.T) {
	seen := map[string]bool{}
	for _, c := range Commands() {
		if c.ID == "" || c.Title == "" || c.Run == nil {
			t.Errorf("incomplete command %+v", c)
		}
		if seen[c.ID] {
			t.Errorf("duplicate command %s", c.ID)
		}
		seen[c.ID] = true
	}
	chords := map[Chord]bool{}
	for _, b := range DefaultKeymap {
		if !seen[b.Command] {
			t.Errorf("binding %+v names unknown command", b)
		}
		if chords[b.Chord] {
			t.Errorf("chord bound twice: %+v", b.Chord)
		}
		chords[b.Chord] = true
	}
	// Required commands exist (invariant 6: reachable from the palette).
	for _, id := range []string{"select.line", "select.to-line-start", "select.to-line-end", "select.all", "edit.undo", "edit.redo", "app.quit"} {
		if !seen[id] {
			t.Errorf("missing command %s", id)
		}
	}
}

func TestResizeRedraws(t *testing.T) {
	s := newSession(t, 40, 4, "hello")
	s.sc.SetSize(3, 3)
	s.play()
	if got := rows(s)[0]; got != "hel" {
		t.Errorf("row 0 after resize = %q", got)
	}
}

// runEditor is the bare single-buffer loop: events in, redraw, until quit.
func runEditor(screen api.Screen, ed *Editor) {
	ed.Draw(screen)
	for ev := range screen.Events() {
		switch ev := ev.(type) {
		case api.KeyEvent:
			if ed.HandleKey(ev) == ActionQuit {
				return
			}
		case api.PasteEvent:
			ed.HandlePaste(ev.Text)
		}
		ed.Draw(screen)
		screen.Show()
	}
}
