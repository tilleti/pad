package ui

import (
	"context"
	"errors"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/syntax"
	"github.com/tilleti/pad/internal/term/api"
)

// Code: Show Hover (P4-13).
//
// The request goes to the tab's language server off the UI goroutine; the
// answer opens a box next to the cursor: below it, or above when it does not
// fit below. The box is at most 60 % of the text area's height and 80
// columns wide (less on a narrow screen, and as narrow as its longest line).
// Up/Down/PgUp/PgDn scroll it (also the wheel over it); Esc only closes it;
// any other key closes it and is then handled as usual; a mouse press closes
// it and is handled as usual. It also closes when the tab changes, the text
// is edited, or a new request is made.

const (
	hoverMaxWidth = 80 // box width including border and padding
	hoverChrome   = 4  // border and one cell of padding on each side
)

// hoverView is the open hover box.
type hoverView struct {
	doc   *app.Doc
	ver   uint64 // buffer version the hover is about
	md    string
	lex   *syntax.Lexer // for code blocks with no known language
	width int           // content width the lines were laid out for
	lines []hoverLine
	top   int  // first visible line
	rows  int  // visible content rows at the last draw
	box   rect // screen cells at the last draw (zero when not drawn)
}

// showHover is Code: Show Hover.
func (a *App) showHover() {
	e := a.active()
	d := a.WS.ActiveDoc()
	pos := e.Buf.Cursor().Pos
	a.hov = nil
	a.hovReq++
	id := a.hovReq
	a.WS.RequestHover(d, pos, func(h *app.LSPHover, err error) {
		if id != a.hovReq || a.WS.ActiveDoc() != d || a.modalOpen() {
			return // replaced by a newer request, or the user moved on
		}
		switch {
		case err != nil:
			a.codeError(err)
		case h == nil:
			a.WS.Status = "No hover information"
		default:
			a.hov = &hoverView{doc: d, ver: d.Buf.Version(), md: h.Text, lex: syntax.LexerFor(docExt(d))}
		}
	})
}

// codeError reports a failed language server request in the status line.
func (a *App) codeError(err error) {
	switch {
	case errors.Is(err, app.ErrNoServer):
		a.WS.Status = "No language server for this file (LSP: Show Servers)"
	case errors.Is(err, context.DeadlineExceeded):
		a.WS.Status = "The language server did not answer"
	case errors.Is(err, app.ErrStale), errors.Is(err, app.ErrDocClosed):
		// The text moved on or the tab is gone: the answer is not wanted.
	default:
		a.WS.Status = "Language server error: " + err.Error()
	}
}

// modalOpen reports whether an overlay that takes the keys is open (an
// answer arriving then is dropped rather than shown on top of it).
func (a *App) modalOpen() bool {
	return a.menu != nil || a.pal != nil || a.pick != nil || a.prompt != nil ||
		a.sv != nil || a.rv != nil || a.fsrch != nil || a.dp != nil || a.spk != nil
}

// hoverKey handles a key while the box is open and reports whether it was
// used up. A key it does not want closes the box and returns false, so the
// editor handles it.
func (a *App) hoverKey(ev api.KeyEvent) bool {
	h := a.hov
	if ev.Mods == 0 {
		switch ev.Key {
		case api.KeyEsc:
			a.hov = nil
			return true
		case api.KeyUp:
			h.scroll(-1)
			return true
		case api.KeyDown:
			h.scroll(1)
			return true
		case api.KeyPgUp:
			h.scroll(-max(h.rows-1, 1))
			return true
		case api.KeyPgDn:
			h.scroll(max(h.rows-1, 1))
			return true
		}
	}
	a.hov = nil
	return false
}

// hoverMouse handles a mouse event while the box is open and reports
// whether it was used up: the wheel over the box scrolls it; a press closes
// it (and is handled as usual).
func (a *App) hoverMouse(ev api.MouseEvent) bool {
	h := a.hov
	switch ev.Button {
	case api.MouseWheelUp, api.MouseWheelDown:
		if h.box.contains(ev.X, ev.Y) {
			n := wheelStep
			if ev.Button == api.MouseWheelUp {
				n = -n
			}
			h.scroll(n)
			return true
		}
	case api.MouseLeft, api.MouseRight, api.MouseMiddle:
		if ev.Kind == api.MousePress {
			a.hov = nil
		}
	}
	return false
}

func (h *hoverView) scroll(n int) {
	h.top = max(0, min(h.top+n, len(h.lines)-max(h.rows, 1)))
}

// cursorCell is the cursor's cell in the editor's text area (columns and
// rows from its corner); ok is false when the cursor is not in view.
func (e *Editor) cursorCell() (x, y int, ok bool) {
	if e.viewH <= 0 {
		return 0, 0, false
	}
	if e.Wrap {
		x, y = e.wrappedCursor()
	} else {
		cur := e.Buf.Cursor().Pos
		x, y = e.Buf.DisplayCol(cur)-e.scrollX, cur.Line-e.scrollY
	}
	return x, y, y >= 0 && y < e.viewH && x >= 0
}

// hoverDraw draws the box over the text. It runs after the panes were drawn,
// so the focused editor's scroll position is current.
func (a *App) hoverDraw(s api.Screen) {
	h := a.hov
	if h == nil {
		return
	}
	h.box = rect{}
	e := a.active()
	if a.WS.ActiveDoc() != h.doc || e.Buf.Version() != h.ver {
		a.hov = nil
		return
	}
	fr := a.focusRect()
	cx, cy, ok := e.cursorCell()
	maxH := e.viewH * 60 / 100
	maxW := min(hoverMaxWidth, fr.w) - hoverChrome
	if !ok || maxH < 3 || maxW < 8 {
		return
	}
	if h.width != maxW {
		h.width, h.lines = maxW, hoverLines(h.md, h.lex, maxW)
	}
	if len(h.lines) == 0 {
		a.hov = nil
		a.WS.Status = "No hover information"
		return
	}
	wide := 0
	for _, l := range h.lines {
		wide = max(wide, displaywidth.String(l.Text))
	}
	wide = max(wide, 1)
	boxW := wide + hoverChrome

	// Below the cursor if it fits, else above, else the bigger side.
	want := min(len(h.lines)+2, maxH)
	below, above := e.viewH-(cy+1), cy
	var boxH int
	var y0 int
	switch {
	case below >= want:
		boxH, y0 = want, cy+1
	case above >= want:
		boxH, y0 = want, cy-want
	case below >= above:
		boxH, y0 = below, cy+1
	default:
		boxH, y0 = above, cy-above
	}
	if boxH < 3 {
		return
	}
	x0 := max(0, min(cx, fr.w-boxW))
	h.rows = boxH - 2
	h.scroll(0)
	h.box = rect{fr.x + x0, fr.y + y0, boxW, boxH}

	ts := view(s, fr)
	for y := 0; y < boxH; y++ {
		for x := 0; x < boxW; x++ {
			ts.SetCell(x0+x, y0+y, " ", api.StyleDefault)
		}
	}
	for x := 1; x < boxW-1; x++ {
		ts.SetCell(x0+x, y0, "─", api.StyleDim)
		ts.SetCell(x0+x, y0+boxH-1, "─", api.StyleDim)
	}
	for y := 1; y < boxH-1; y++ {
		ts.SetCell(x0, y0+y, "│", api.StyleDim)
		ts.SetCell(x0+boxW-1, y0+y, "│", api.StyleDim)
	}
	ts.SetCell(x0, y0, "┌", api.StyleDim)
	ts.SetCell(x0+boxW-1, y0, "┐", api.StyleDim)
	ts.SetCell(x0, y0+boxH-1, "└", api.StyleDim)
	ts.SetCell(x0+boxW-1, y0+boxH-1, "┘", api.StyleDim)
	if h.top > 0 {
		ts.SetCell(x0+boxW-1, y0+1, "▲", api.StyleDim)
	}
	if h.top+h.rows < len(h.lines) {
		ts.SetCell(x0+boxW-1, y0+boxH-2, "▼", api.StyleDim)
	}
	for i := 0; i < h.rows; i++ {
		l := h.lines[h.top+i]
		y := y0 + 1 + i
		if l.Rule {
			for x := 0; x < wide; x++ {
				ts.SetCell(x0+2+x, y, "─", api.StyleDim)
			}
			continue
		}
		drawHoverText(ts, x0+2, y, l)
	}
}

// drawHoverText writes a line's text with its colour spans.
func drawHoverText(s api.Screen, x, y int, l hoverLine) {
	it := graphemes.FromString(l.Text)
	sp := lineSyn{l.Spans}
	for it.Next() {
		cl := it.Value()
		if cw := displaywidth.String(cl); cw > 0 {
			s.SetCell(x, y, cl, sp.at(it.Start()))
			x += cw
		}
	}
}

func codeCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"code.hover", "Code: Show Hover", on((*App).showHover)},
		{"code.definition", "Code: Go to Definition", on((*App).goDefinition)},
		{"code.back", "Code: Go Back", on((*App).goBack)},
		{"code.forward", "Code: Go Forward", on((*App).goForward)},
	}
}
