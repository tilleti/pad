package ui

import (
	"reflect"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

func TestWrapLine(t *testing.T) {
	cases := []struct {
		line string
		w    int
		want []int
	}{
		{"", 5, []int{0}},
		{"short", 10, []int{0}},
		{"hello world", 8, []int{0, 6}},              // "hello " | "world"
		{"hello world", 5, []int{0, 6}},              // the space hangs
		{"hello   world", 7, []int{0, 8}},            // several hanging spaces
		{"abcdefghij", 4, []int{0, 4, 8}},            // no space: split by cluster
		{"one two three", 9, []int{0, 8}},            // "one two " | "three"
		{"日本語日本語", 5, []int{0, 6, 12}},               // wide clusters never straddle a row
		{"a\tb", 4, []int{0, 2}},                     // tab fills the rest of the row
		{"word ", 4, []int{0}},                       // trailing space hangs, no empty row
		{"ab cdefghij", 4, []int{0, 3, 7}},           // break at the space, then split
		{"x" + strings.Repeat(" ", 10), 3, []int{0}}, // all spaces hang
	}
	for _, c := range cases {
		if got := wrapLine(c.line, c.w, 4); !reflect.DeepEqual(got, c.want) {
			t.Errorf("wrapLine(%q, %d) = %v, want %v", c.line, c.w, got, c.want)
		}
	}
}

func TestWrapByDefault(t *testing.T) {
	for ext, want := range map[string]bool{".txt": true, ".MD": true, ".markdown": true, "": true, ".go": false, ".py": false} {
		if WrapByDefault(ext) != want {
			t.Errorf("WrapByDefault(%q) != %v", ext, want)
		}
	}
}

func wrapSession(t *testing.T, w, h int, content string) *session {
	s := newSession(t, w, h, content)
	s.ed.Wrap = true
	s.ed.Draw(s.sc)
	return s
}

// keys feeds keys straight to the editor, drawing after each, as the run
// loop does (play can run only once per session: it ends with Ctrl+Q).
func (s *session) keys(evs ...api.KeyEvent) {
	for _, ev := range evs {
		s.ed.HandleKey(ev)
		s.ed.Draw(s.sc)
	}
}

func TestWrapDrawsRowsAndCursor(t *testing.T) {
	s := wrapSession(t, 10, 5, "the quick brown fox\nend")
	s.keys(key(api.KeyEnd, 0))
	r := rows(s)
	if r[0] != "the quick" || r[1] != "brown fox" || r[2] != "end" {
		t.Fatalf("rows %q", r[:3])
	}
	if x, y := s.cursor(); x != 9 || y != 1 {
		t.Errorf("cursor at end of wrapped line = (%d,%d), want (9,1)", x, y)
	}
}

func TestWrapUpDownMoveByRow(t *testing.T) {
	s := wrapSession(t, 10, 6, "the quick brown fox jumps\nend")
	// Rows: "the quick " | "brown fox " | "jumps" | "end"
	s.keys(key(api.KeyRight, 0), key(api.KeyRight, 0), key(api.KeyDown, 0))
	if p := s.ed.Buf.Cursor().Pos; p.Line != 0 || p.Col != 12 {
		t.Fatalf("Down from col 2 went to %+v, want line 0 col 12", p)
	}
	s.keys(key(api.KeyDown, 0), key(api.KeyDown, 0))
	if p := s.ed.Buf.Cursor().Pos; p.Line != 1 || p.Col != 2 {
		t.Fatalf("two more Downs went to %+v, want line 1 col 2", p)
	}
	s.keys(key(api.KeyUp, 0))
	if p := s.ed.Buf.Cursor().Pos; p.Line != 0 || p.Col != 22 {
		t.Fatalf("Up went to %+v, want line 0 col 22", p)
	}
	s.keys(key(api.KeyDown, 0)) // back to the last line; then Down at the end
	s.keys(key(api.KeyDown, 0))
	if p := s.ed.Buf.Cursor().Pos; p.Line != 1 || p.Col != 3 {
		t.Fatalf("Down on the last row went to %+v, want document end", p)
	}
}

func TestWrapKeepsGoalColumnThroughShortRows(t *testing.T) {
	s := wrapSession(t, 10, 6, "abcdefgh\nab\nabcdefgh")
	s.keys(key(api.KeyEnd, 0), key(api.KeyDown, 0), key(api.KeyDown, 0))
	if p := s.ed.Buf.Cursor().Pos; p.Line != 2 || p.Col != 8 {
		t.Errorf("goal column lost: %+v", p)
	}
}

func TestWrapScrollsALongLine(t *testing.T) {
	// One line of 20 rows on a 4-row text area: the cursor row must show.
	long := strings.TrimSpace(strings.Repeat("word ", 20))
	s := wrapSession(t, 5, 5, long)
	s.keys(key(api.KeyEnd, 0))
	if _, y := s.cursor(); y != 3 {
		t.Errorf("cursor row %d, want the last text row (3)", y)
	}
	if r := rows(s); r[3] != "word" {
		t.Errorf("bottom row %q", r[3])
	}
	s.keys(key(api.KeyHome, 0))
	if x, y := s.cursor(); x != 0 || y != 0 || rows(s)[0] != "word" {
		t.Errorf("after Home: cursor (%d,%d)", x, y)
	}
}

func TestToggleWordWrap(t *testing.T) {
	s := newSession(t, 10, 4, "the quick brown fox")
	s.ed.Draw(s.sc)
	if rows(s)[1] != "" {
		t.Fatalf("unwrapped editor wrapped: %q", rows(s)[:2])
	}
	s.ed.RunCommand("view.wrap")
	s.ed.Draw(s.sc)
	if !s.ed.Wrap || rows(s)[1] != "brown fox" {
		t.Errorf("after toggle: %q", rows(s)[:2])
	}
}

func TestAppWrapsProseByDefault(t *testing.T) {
	e := newAppEnv(t)
	e.sc.SetSize(10, 8)
	e.typ("the quick brown fox")
	if r := e.rows(); r[headerRows] != "the quick" || r[headerRows+1] != "brown fox" {
		t.Fatalf(".txt scratch not wrapped: %q", r[headerRows:headerRows+2])
	}
	e.ws.SetLanguage(e.ws.ActiveDoc(), "go")
	e.send()
	if r := e.rows(); r[headerRows+1] != "" {
		t.Errorf(".go scratch wrapped: %q", r[headerRows:headerRows+2])
	}
	e.ws.SetLanguage(e.ws.ActiveDoc(), "txt")
	e.send()
	e.a.RunCommand("view.wrap") // off by hand; the choice sticks
	e.ws.SetLanguage(e.ws.ActiveDoc(), "md")
	e.send()
	if e.a.active().Wrap {
		t.Error("toggle did not stick after Set Language")
	}
}
