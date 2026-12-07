package ui

import (
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

const margin = 10 // empty columns left and right of the editor in these tests

// marginLayout keeps the tab bar full width and gives the editor area a
// 10-column empty margin on each side.
func marginLayout(w, h int) layout {
	return layout{
		tabs: rect{0, 0, w, headerRows},
		text: rect{margin, headerRows, w - 2*margin, h - headerRows},
	}
}

// marginEnv is an App on a 60x12 screen laid out by marginLayout.
func marginEnv(t *testing.T) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(60, 12)
	e.a.layoutHook = marginLayout
	e.send() // redraw with the layout
	return e
}

func (e *appEnv) setWrap(on bool) {
	ed := e.a.active()
	ed.wrapToggled, ed.Wrap = true, on
	e.send()
}

// mustStayInRect fails if any cell below the tab bar outside r has text.
func (e *appEnv) mustStayInRect(r rect) {
	e.t.Helper()
	for y, row := range e.rows() {
		if y < headerRows {
			continue
		}
		for x, c := range []rune(row) {
			if (x < r.x || x >= r.x+r.w) && c != ' ' {
				e.t.Errorf("row %d has %q outside the editor rect at column %d: %q", y, c, x, row)
			}
		}
	}
}

func TestEditorInOffsetRectUnwrapped(t *testing.T) {
	e := marginEnv(t)
	e.setWrap(false)
	e.typ("hello world")
	rows := e.rows()
	if !strings.HasPrefix(rows[headerRows], strings.Repeat(" ", margin)+"hello world") {
		t.Errorf("text row = %q", rows[headerRows])
	}
	last := len(rows) - 1
	if !strings.HasPrefix(rows[last], strings.Repeat(" ", margin)+" ") || !strings.Contains(rows[last], "1:12") {
		t.Errorf("status row = %q", rows[last])
	}
	if x, y, shown := e.sc.Cursor(); !shown || x != margin+len("hello world") || y != headerRows {
		t.Errorf("cursor (%d,%d) shown=%v", x, y, shown)
	}
	e.mustStayInRect(e.a.lay.text)
	// The status line spans exactly the rect (dim style), not the margins.
	if e.sc.StyleAt(margin-1, last) == api.StyleDim || e.sc.StyleAt(margin, last) != api.StyleDim || e.sc.StyleAt(60-margin-1, last) != api.StyleDim {
		t.Error("status line is not exactly the rect's width")
	}
}

func TestEditorInOffsetRectWrapped(t *testing.T) {
	e := marginEnv(t)
	e.setWrap(true)
	w := 60 - 2*margin
	e.typ(strings.Repeat("a", w) + "bcd")
	rows := e.rows()
	if got := strings.TrimSpace(rows[headerRows]); got != strings.Repeat("a", w) {
		t.Errorf("row 1 = %q", rows[headerRows])
	}
	if !strings.HasPrefix(rows[headerRows+1], strings.Repeat(" ", margin)+"bcd") {
		t.Errorf("row 2 = %q", rows[headerRows+1])
	}
	if x, y, shown := e.sc.Cursor(); !shown || x != margin+3 || y != headerRows+1 {
		t.Errorf("cursor (%d,%d) shown=%v", x, y, shown)
	}
	e.mustStayInRect(e.a.lay.text)
}

func TestMouseInOffsetRect(t *testing.T) {
	for _, wrap := range []bool{false, true} {
		e := marginEnv(t)
		e.setWrap(wrap)
		e.typ("hello world\nsecond line")
		// Click on the 'w' of "world": column margin+6.
		e.click(margin+6, headerRows)
		if c := e.cursor(); c.Pos.Line != 0 || c.Pos.Col != 6 {
			t.Errorf("wrap=%v click: cursor %+v", wrap, c.Pos)
		}
		// Clicks in the margins are not text clicks.
		e.click(margin-1, headerRows+1)
		e.click(60-margin, headerRows+1)
		if c := e.cursor(); c.Pos.Line != 0 || c.Pos.Col != 6 {
			t.Errorf("wrap=%v margin click moved the cursor: %+v", wrap, c.Pos)
		}
		// Drag from column 2 of line 0 to column 4 of line 1.
		e.mouseEv(api.MousePress, api.MouseLeft, margin+2, headerRows, 0)
		e.mouseEv(api.MouseDrag, api.MouseLeft, margin+4, headerRows+1, 0)
		e.mouseEv(api.MouseRelease, api.MouseLeft, margin+4, headerRows+1, 0)
		c := e.cursor()
		if !c.HasSel || c.Anchor.Line != 0 || c.Anchor.Col != 2 || c.Pos.Line != 1 || c.Pos.Col != 4 {
			t.Errorf("wrap=%v drag: %+v", wrap, c)
		}
		// Dragging left of the rect selects to the line start.
		e.mouseEv(api.MousePress, api.MouseLeft, margin+3, headerRows+1, 0)
		e.mouseEv(api.MouseDrag, api.MouseLeft, 0, headerRows+1, 0)
		if c := e.cursor(); c.Pos.Col != 0 || c.Pos.Line != 1 {
			t.Errorf("wrap=%v drag into left margin: %+v", wrap, c.Pos)
		}
		e.mouseEv(api.MouseRelease, api.MouseLeft, 0, headerRows+1, 0)
		// The wheel only scrolls over the rect.
		ed := e.a.active()
		e.wheel(api.MouseWheelDown, 3, headerRows)
		if ed.scrollY != 0 {
			t.Errorf("wrap=%v wheel in the margin scrolled", wrap)
		}
		e.wheel(api.MouseWheelDown, margin+3, headerRows)
		if ed.scrollY != 1 {
			t.Errorf("wrap=%v wheel in the rect: scrollY=%d", wrap, ed.scrollY)
		}
	}
}

func TestFindBarStaysInRect(t *testing.T) {
	e := marginEnv(t)
	e.typ("needle here")
	e.command("search.find")
	e.send()
	rows := e.rows()
	i := -1
	for y, r := range rows {
		if strings.Contains(r, "Find:") {
			i = y
		}
	}
	if i != len(rows)-2 {
		t.Fatalf("find bar row = %d, want %d:\n%s", i, len(rows)-2, strings.Join(rows, "\n"))
	}
	if !strings.HasPrefix(rows[i], strings.Repeat(" ", margin)+" Find:") {
		t.Errorf("find bar = %q", rows[i])
	}
	e.mustStayInRect(e.a.lay.text)
	if x, y, shown := e.sc.Cursor(); !shown || y != i || x < margin || x >= 60-margin {
		t.Errorf("cursor (%d,%d) shown=%v", x, y, shown)
	}
}

func TestSearchOverlayStaysInRect(t *testing.T) {
	e := fsEnv(t)
	e.sc.SetSize(80, 14)
	e.a.layoutHook = marginLayout
	e.search("needle")
	e.mustHave("needle")
	e.mustStayInRect(e.a.lay.text)
	// A click on the "W" toggle, found in screen coordinates, flips it.
	fs := e.a.fsrch
	y := headerRows
	x := strings.Index(e.rows()[y], " W ") + 1
	if x < margin {
		t.Fatalf("toggle at %d, row %q", x, e.rows()[y])
	}
	e.click(x, y)
	if !fs.opts.WholeWord {
		t.Errorf("click on W did not toggle: %+v", fs.opts)
	}
}
