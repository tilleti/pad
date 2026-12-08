package ui

import (
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Mouse support (D-48, P2-10). The editor core stays terminal-free: the
// helpers here map screen cells to buffer positions and scroll the view, and
// the App routes api.MouseEvents to the tab bar, the palette or the editor.
//
// Choices:
//   - A left press in the text sets the cursor on the cluster under the
//     pointer (the right half of a wide character does not round up).
//   - Dragging above or below the text area moves the cursor one row past the
//     edge per drag event, so the usual scroll-to-cursor logic scrolls. A
//     terminal sends drag events only when the pointer moves, so holding the
//     pointer still stops scrolling; wiggling it continues.
//   - Clicks on the status or prompt line are ignored. While a prompt is open
//     every mouse event is ignored. While the palette is open only it gets
//     mouse events: a click on a result runs it, a click outside closes it,
//     the wheel moves the selection.
//   - No right-click menu. Wheel left/right are not reported.

const (
	wheelStep   = 3                      // lines (rows when wrapping) per wheel impulse
	doubleClick = 400 * time.Millisecond // max gap between two clicks of a double-click

	// menuCommand is what the tab bar's ≡ button runs (D-62).
	menuCommand = "menu.open"
	menuWidth   = 3 // cells reserved at the right of the tab bar: " ≡ "
)

// mouseState is an Editor's drag in progress.
type mouseState struct {
	dragging bool
	anchor   buffer.Pos // the fixed end of the selection being dragged
}

// tabHit is the cell range [x0, x1) of tab i on screen row y. A horizontal
// tab bar has one row of hits; a vertical list has one hit per row, all with
// the same x0 and x1.
type tabHit struct{ x0, x1, y, i int }

// lastClick remembers the previous left press in the text for double-click.
type lastClick struct {
	at   time.Time
	x, y int
	ok   bool
}

// handleMouse routes one mouse event.
func (a *App) handleMouse(ev api.MouseEvent) Action {
	if !a.WS.MouseEnabled() {
		return ActionNone
	}
	if a.hov != nil && a.hoverMouse(ev) {
		return ActionNone
	}
	if a.cmp != nil && a.cmpMouse(ev) {
		return ActionNone // the completion popup used it
	}
	switch {
	case a.dp != nil:
		return a.defPickMouse(ev)
	case a.spk != nil:
		return a.spkMouse(ev)
	case a.menu != nil:
		return a.menuMouse(ev)
	case a.pal != nil:
		return a.paletteMouse(ev)
	case a.pick != nil:
		return a.pickerMouse(ev)
	case a.prompt != nil:
		return ActionNone
	case a.rv != nil:
		return a.restoreMouse(ev)
	case a.sv != nil:
		return a.serversMouse(ev)
	case a.pv != nil:
		return a.problemsMouse(ev)
	case a.fsrch != nil:
		return a.fsMouse(ev)
	}
	e := a.active()
	switch ev.Button {
	case api.MouseWheelUp, api.MouseWheelDown:
		n := wheelStep
		if ev.Button == api.MouseWheelUp {
			n = -n
		}
		if a.sideWheel(ev.X, ev.Y, n) {
			return ActionNone // over the side tab list: scroll it, keep the active tab
		}
		// The wheel scrolls the pane under the pointer, focused or not.
		if p := a.panes.at(ev.X, ev.Y); p != nil {
			e = a.paneEditor(p, p.doc)
		}
		if e.inText(ev.X, ev.Y) {
			e.scrollWheel(n)
		}
	case api.MouseLeft:
		switch ev.Kind {
		case api.MousePress:
			return a.leftPress(e, ev)
		case api.MouseDrag:
			e.mouseDrag(ev.X, ev.Y)
		case api.MouseRelease:
			e.mouse.dragging = false
		}
	case api.MouseMiddle:
		if ev.Kind == api.MousePress {
			if i, ok := a.tabAtCell(ev.X, ev.Y); ok {
				a.WS.CloseTab(a.WS.Docs()[i]) // the same path as Tab: Close (Ctrl+W)
			}
		}
	}
	return ActionNone
}

func (a *App) leftPress(e *Editor, ev api.MouseEvent) Action {
	e.mouse.dragging = false
	// A press in a pane focuses it, then counts as an ordinary click there.
	if p := a.panes.at(ev.X, ev.Y); p != nil && p != a.panes.focus {
		a.focusPane(p)
		e = a.active()
		a.click.ok = false
	}
	switch {
	case a.lay.tabs.contains(ev.X, ev.Y):
		a.click.ok = false
		if a.menuBtn.contains(ev.X, ev.Y) {
			return a.RunCommand(menuCommand)
		}
		if i, ok := a.tabAtCell(ev.X, ev.Y); ok {
			a.WS.Activate(i)
		}
	case e.inText(ev.X, ev.Y):
		a.WS.Status = ""
		now := a.WS.Clock().Now()
		double := a.click.ok && a.click.x == ev.X && a.click.y == ev.Y && now.Sub(a.click.at) <= doubleClick
		// After a double-click the next press starts a new count.
		a.click = lastClick{at: now, x: ev.X, y: ev.Y, ok: !double}
		e.mousePress(ev.X, ev.Y, ev.Mods&api.ModShift != 0, double)
	}
	return ActionNone
}

// tabAt returns the tab drawn at column x of the tab bar's first row.
func (a *App) tabAt(x int) (int, bool) { return a.tabAtCell(x, a.lay.tabs.y) }

// tabAtCell returns the tab drawn at screen cell (x, y).
func (a *App) tabAtCell(x, y int) (int, bool) {
	for _, h := range a.tabHits {
		if y == h.y && x >= h.x0 && x < h.x1 {
			return h.i, true
		}
	}
	return 0, false
}

// paletteMouse handles mouse events while the palette is open.
func (a *App) paletteMouse(ev api.MouseEvent) Action {
	switch {
	case ev.Button == api.MouseWheelUp:
		a.pal.HandleWheel(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		a.pal.HandleWheel(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		return a.paletteResult(a.pal.HandleMouse(ev.X, ev.Y))
	}
	return ActionNone
}

// SyncMouse switches the screen's mouse reporting to match the pool's
// setting. It is cheap: the run loop calls it after every event.
func (a *App) SyncMouse(s api.Screen) {
	want := a.WS.MouseEnabled()
	if want == a.mouseApplied {
		return
	}
	a.mouseApplied = want
	if m, ok := s.(api.MouseSwitch); ok {
		m.SetMouse(want)
	}
}

// toggleMouse is View: Toggle Mouse.
func (a *App) toggleMouse() {
	on := !a.WS.MouseEnabled()
	a.forEachEditor(func(e *Editor) { e.mouse.dragging = false })
	a.click.ok = false
	if err := a.WS.SetMouseEnabled(on); err != nil {
		a.WS.Status = "Could not save the mouse setting: " + err.Error()
		return
	}
	if on {
		a.WS.Status = "Mouse on"
	} else {
		a.WS.Status = "Mouse off: the terminal's own selection works"
	}
}

// --- Editor: cell mapping and scrolling ---

// inText reports whether screen cell (x, y) is in the editor's text area (not
// its status line, not outside its rect).
func (e *Editor) inText(x, y int) bool {
	return x >= e.rect.x && x < e.rect.x+e.rect.w && y >= e.rect.y && y < e.rect.y+e.viewH
}

// posAtCell maps a cell of the text area to a buffer position. x is a column
// of the text area (0 is its left edge); y is relative to the text area's first row and may lie above (<0) or
// below (>= viewH) the view: rows above the document give its start, rows
// below give its end. It handles tabs and wide characters (via colAtX),
// horizontal scroll and soft wrap.
func (e *Editor) posAtCell(x, y int) buffer.Pos {
	tabW := e.Buf.TabWidth()
	if !e.Wrap {
		line := e.scrollY + y
		switch {
		case line < 0:
			return buffer.Pos{}
		case line >= e.Buf.LineCount():
			return e.Buf.DocEndPos()
		}
		text := e.Buf.Line(line)
		return buffer.Pos{Line: line, Col: colAtX(text, 0, len(text), x+e.scrollX, tabW, true)}
	}
	p := rowPos{e.scrollY, e.scrollSub}
	for ; y > 0; y-- {
		q, ok := e.nextRow(p)
		if !ok {
			return e.Buf.DocEndPos()
		}
		p = q
	}
	for ; y < 0; y++ {
		q, ok := e.prevRow(p)
		if !ok {
			return buffer.Pos{}
		}
		p = q
	}
	text := e.Buf.Line(p.line)
	starts := e.rows(p.line)
	to, last := len(text), p.row+1 == len(starts)
	if !last {
		to = starts[p.row+1]
	}
	return buffer.Pos{Line: p.line, Col: colAtX(text, starts[p.row], to, x, tabW, last)}
}

// mousePress handles a left press at screen cell (x, y) inside the text.
func (e *Editor) mousePress(x, y int, shift, double bool) {
	e.pinned = false
	pos := e.posAtCell(max(x-e.rect.x, 0), y-e.rect.y)
	c := e.Buf.Cursor()
	switch {
	case double:
		from, to := e.Buf.WordAt(pos)
		e.Buf.SetCursor(buffer.Cursor{Pos: to, Anchor: from, HasSel: from != to, PreferredCol: e.Buf.DisplayCol(to)})
		e.mouse.anchor = from
	case shift:
		anchor := c.Pos
		if c.HasSel {
			anchor = c.Anchor
		}
		e.Buf.SetCursor(buffer.Cursor{Pos: pos, Anchor: anchor, HasSel: true, PreferredCol: e.Buf.DisplayCol(pos)})
		e.mouse.anchor = anchor
	default:
		e.Buf.SetCursor(e.Buf.CursorAt(pos))
		e.mouse.anchor = pos
	}
	e.mouse.dragging = true
}

// mouseDrag extends the selection to screen cell (x, y). Above or below the
// text the cursor goes one row past the edge, and the next draw scrolls to it.
func (e *Editor) mouseDrag(x, y int) {
	if !e.mouse.dragging {
		return
	}
	e.pinned = false
	rel := max(-1, min(y-e.rect.y, e.viewH))
	pos := e.posAtCell(max(x-e.rect.x, 0), rel)
	e.Buf.SetCursor(buffer.Cursor{Pos: pos, Anchor: e.mouse.anchor, HasSel: true, PreferredCol: e.Buf.DisplayCol(pos)})
}

// scrollWheel scrolls the view by n lines (rows when wrapping; negative is
// up) without moving the cursor, and keeps Draw from scrolling back.
func (e *Editor) scrollWheel(n int) {
	e.pinned = true
	if !e.Wrap {
		e.scrollY = max(0, min(e.scrollY+n, e.Buf.LineCount()-1))
		return
	}
	e.clampWrapped()
	p := rowPos{e.scrollY, e.scrollSub}
	for ; n > 0; n-- {
		q, ok := e.nextRow(p)
		if !ok {
			break
		}
		p = q
	}
	for ; n < 0; n++ {
		q, ok := e.prevRow(p)
		if !ok {
			break
		}
		p = q
	}
	e.scrollY, e.scrollSub = p.line, p.row
}

// clampScroll keeps a scroll position that Draw did not derive from the
// cursor (the wheel's) on a real line or row.
func (e *Editor) clampScroll() {
	if e.Wrap {
		e.clampWrapped()
		return
	}
	e.scrollSub = 0
	e.scrollY = max(0, min(e.scrollY, e.Buf.LineCount()-1))
	e.scrollX = max(e.scrollX, 0)
}
