package ui

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Completion popup (P4-15). The pure parts (filter, snippets, the plan for
// accepting) are in completion_logic.go; this file is the popup's life:
//
//   - Asking: typing a word character (once the word has two characters) or a
//     server trigger character schedules a request 50 ms later on the
//     workspace clock (completionDelay; the event loop wakes for it through
//     App.NextDeadline). Code: Complete asks at once and also works with an
//     empty word. One request is in flight at a time; typing meanwhile
//     schedules the next one for when it returns. Nothing here waits for the
//     server: the answer arrives as a callback on the UI goroutine.
//   - Showing: the answer is filtered against the word as typed now (the user
//     kept typing while the server thought). It is dropped if the cursor left
//     the word, the tab is not the active one, or something else has the focus.
//   - Closing: Esc, a non-word character, the cursor leaving the word,
//     Left/Right/Home/End, a click elsewhere. Esc and accepting also mute
//     automatic requests for the same word.

// completionDelay is the pause between the last typed character and the
// request.
const completionDelay = 50 * time.Millisecond

// maxCompletionRows is the most rows the popup shows.
const maxCompletionRows = 10

// maxDetailCells is the most cells of an item's detail text shown.
const maxDetailCells = 30

// cmpState is an open popup.
type cmpState struct {
	d          *app.Doc
	items      []app.LSPCompletionItem
	incomplete bool
	ver        uint64 // buffer version the list was asked at
	line       int    // the cursor's line (the popup lives on it)
	reqCol     int    // the cursor's column when asked
	wordCol    int    // where the word starts
	lead       string // the line's text before wordCol when asked
	nlines     int    // line count when asked
	manual     bool   // opened by Code: Complete
	keepEmpty  bool   // stays open when the word is empty: opened by hand or right after a trigger character

	rows     []cRow
	sel, top int
	page     int  // rows shown at the last draw
	box      rect // screen cells of the rows at the last draw (zero when not drawn)

	fver uint64 // buffer version and cursor column of the last filter
	fcol int

	labelW, detailW int // widest label and (cut) detail among the rows
}

// cmpMute remembers a word that must not open the popup by itself again.
type cmpMute struct {
	on         bool
	d          *app.Doc
	line, wcol int
}

// cmpQueue is the request side: a scheduled request, the one in flight.
type cmpQueue struct {
	on     bool // a request is scheduled
	due    time.Time
	manual bool
	d      *app.Doc
	pos    buffer.Pos // where the cursor was when it was scheduled

	inflight bool
	epoch    int // bumped when the popup closes: older answers are dropped
	mute     cmpMute
}

// NextDeadline is when Tick next has work to start: the workspace's, or the
// scheduled completion request.
func (a *App) NextDeadline() (time.Time, bool) {
	t, ok := a.WS.NextDeadline()
	if q := &a.cmpq; q.on && !q.inflight && (!ok || q.due.Before(t)) {
		t, ok = q.due, true
	}
	return t, ok
}

// Tick is Workspace.Tick plus the completion request if it is due.
func (a *App) Tick() {
	a.WS.Tick()
	q := &a.cmpq
	if q.on && !q.inflight && !a.WS.Clock().Now().Before(q.due) {
		a.cmpFire()
	}
}

// cmpFocus reports whether the text has the focus (no overlay, prompt or bar).
func (a *App) cmpFocus() bool {
	return a.menu == nil && a.pal == nil && a.pick == nil && a.prompt == nil &&
		a.sv == nil && a.rv == nil && a.fsrch == nil && a.find.bar == nil &&
		a.pv == nil && a.dp == nil && a.spk == nil
}

// cmpAllowed reports whether a request may be made for d now.
func (a *App) cmpAllowed(d *app.Doc) bool {
	if d == nil || d.ReadOnly() || !a.cmpFocus() || a.WS.ActiveDoc() != d {
		return false
	}
	return !d.Buf.Cursor().HasSel
}

// cmpClose closes the popup and drops the answers still on their way.
func (a *App) cmpClose() {
	a.cmp = nil
	a.cmpq.epoch++
	a.cmpq.on = false
}

// cmpMuteWord stops automatic requests for the word at the cursor.
func (a *App) cmpMuteWord() {
	d := a.WS.ActiveDoc()
	cur := d.Buf.Cursor().Pos
	a.cmpq.mute = cmpMute{true, d, cur.Line, wordStart(d.Buf.Line(cur.Line), cur.Col)}
}

// cmpSchedule asks for a completion after the pause (at once when manual).
func (a *App) cmpSchedule(d *app.Doc, manual bool) {
	q := &a.cmpq
	q.on, q.manual, q.d = true, manual, d
	q.pos = d.Buf.Cursor().Pos
	q.due = a.WS.Clock().Now()
	if !manual {
		q.due = q.due.Add(completionDelay)
	}
}

// completeNow is Code: Complete.
func (a *App) completeNow() {
	d := a.WS.ActiveDoc()
	switch {
	case d.ReadOnly():
		a.WS.Status = "Completion: this tab is read-only"
		return
	case !a.cmpAllowed(d):
		return
	}
	if _, ok := a.WS.LSPAttached(d); !ok {
		a.WS.Status = "Completion: no language server for this tab (see LSP: Show Servers)"
		return
	}
	a.cmp = nil
	a.cmpq.epoch++
	a.cmpSchedule(d, true)
	if !a.cmpq.inflight {
		a.cmpFire()
	}
}

// cmpFire sends the scheduled request.
func (a *App) cmpFire() {
	q := &a.cmpq
	q.on = false
	d := q.d
	if d == nil || !a.cmpAllowed(d) || d.Buf.Cursor().Pos != q.pos {
		return
	}
	if _, ok := a.WS.LSPAttached(d); !ok {
		return
	}
	b := d.Buf
	pos := q.pos
	line := b.Line(pos.Line)
	wcol := wordStart(line, pos.Col)
	req := &cmpState{
		d: d, line: pos.Line, reqCol: pos.Col, wordCol: wcol, lead: line[:wcol],
		nlines: b.LineCount(), manual: q.manual,
	}
	epoch := q.epoch
	q.inflight = true
	a.WS.RequestCompletion(d, pos, func(c *app.LSPCompletion, err error) {
		q.inflight = false
		if epoch != q.epoch {
			return
		}
		a.cmpResult(req, c, err)
	})
}

// cmpResult takes the server's answer for req.
func (a *App) cmpResult(req *cmpState, c *app.LSPCompletion, err error) {
	if err != nil {
		if req.manual && err != app.ErrDocClosed {
			a.WS.Status = "Completion: " + err.Error()
		}
		return
	}
	d := req.d
	if c == nil || !a.cmpAllowed(d) {
		return
	}
	b := d.Buf
	cur := b.Cursor().Pos
	if cur.Line != req.line || cur.Col < req.wordCol || b.LineCount() != req.nlines {
		return // the cursor left the word
	}
	line := b.Line(cur.Line)
	if !strings.HasPrefix(line, req.lead) || wordStart(line, cur.Col) != req.wordCol {
		return
	}
	if len(c.Items) == 0 {
		a.cmp = nil
		if req.manual {
			a.WS.Status = "No completions"
		}
		return
	}
	req.items, req.incomplete, req.ver = c.Items, c.Incomplete, c.Version
	req.keepEmpty = req.manual || req.reqCol == req.wordCol
	req.page = maxCompletionRows
	if !req.manual && a.cmp != nil && a.cmp.manual {
		req.manual, req.keepEmpty = true, true // a refresh of a popup asked for by hand
	}
	a.cmp = req
	a.cmpFilter(req, line, cur)
	if len(req.rows) == 0 {
		a.cmp = nil
		if req.manual {
			a.WS.Status = "No completions"
		} else if !c.Incomplete {
			a.cmpMuteWord()
		}
	}
}

// cmpFilter recomputes the rows for the text as it is now.
func (a *App) cmpFilter(c *cmpState, line string, cur buffer.Pos) {
	c.rows = filterItems(c.items, line, cur.Col, cur.Line, c.wordCol)
	c.fver, c.fcol = c.d.Buf.Version(), cur.Col
	c.sel, c.top = 0, 0
	c.labelW, c.detailW = 0, 0
	for _, r := range c.rows {
		it := &c.items[r.idx]
		c.labelW = max(c.labelW, displaywidth.String(it.Label))
		c.detailW = max(c.detailW, min(displaywidth.String(oneLine(it.Detail)), maxDetailCells))
	}
}

func oneLine(s string) string {
	if !strings.ContainsAny(s, "\r\n\t") {
		return s
	}
	return strings.Join(strings.Fields(s), " ")
}

// cmpSync keeps the popup in step with the text after any event: it closes
// when the cursor left the word (or the tab, or another overlay opened) and
// re-filters when the word changed.
func (a *App) cmpSync() {
	c := a.cmp
	if c == nil {
		return
	}
	d := a.WS.ActiveDoc()
	if d != c.d || !a.cmpFocus() {
		a.cmpClose()
		return
	}
	b := d.Buf
	cur := b.Cursor()
	if cur.HasSel || cur.Pos.Line != c.line || b.LineCount() != c.nlines {
		a.cmpClose()
		return
	}
	line := b.Line(c.line)
	if cur.Pos.Col < c.wordCol || !strings.HasPrefix(line, c.lead) || wordStart(line, cur.Pos.Col) != c.wordCol ||
		(cur.Pos.Col == c.wordCol && !c.keepEmpty) {
		a.cmpClose()
		return
	}
	if b.Version() == c.fver && cur.Pos.Col == c.fcol {
		return
	}
	a.cmpFilter(c, line, cur.Pos)
	if len(c.rows) == 0 {
		inc := c.incomplete
		a.cmpClose()
		if !inc {
			a.cmpMuteWord()
		}
	}
}

// cmpAfter runs at the end of every event: it syncs the popup and, after a
// typed character, decides whether to ask the server.
func (a *App) cmpAfter(typed bool) {
	a.cmpSync()
	q := &a.cmpq
	d := a.WS.ActiveDoc()
	if q.on && (q.d != d || d.Buf.Cursor().Pos != q.pos) {
		q.on = false // the cursor moved on: do not ask for the old place
	}
	if !typed || !a.WS.Settings().Completion.Auto || !a.cmpAllowed(d) {
		return
	}
	if _, ok := a.WS.LSPAttached(d); !ok {
		return
	}
	cur := d.Buf.Cursor().Pos
	line := d.Buf.Line(cur.Line)
	triggers := a.WS.LSPCompletionTriggers(d)
	if triggerBefore(line, cur.Col, triggers) {
		a.cmpClose()
		a.cmpSchedule(d, false)
		return
	}
	r, _ := utf8.DecodeLastRuneInString(line[:min(cur.Col, len(line))])
	if !isIdentRune(r) {
		a.cmpClose() // a non-word character ends the word
		return
	}
	if !autoTrigger(line, cur.Col, triggers) {
		return
	}
	wcol := wordStart(line, cur.Col)
	if m := q.mute; m.on && m.d == d && m.line == cur.Line && m.wcol == wcol {
		return
	}
	if a.cmp == nil || a.cmp.incomplete {
		a.cmpSchedule(d, false) // an incomplete list is asked again as the word grows
	}
}

// isTyped reports whether ev types text into the buffer.
func isTyped(ev api.KeyEvent) bool {
	return ev.Key == api.KeyRune && ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0 && printable(ev.Text) != ""
}

// cmpKey handles a key while the popup is open and reports whether it was
// used. Keys that move the cursor close the popup and still move it.
func (a *App) cmpKey(ev api.KeyEvent) bool {
	c := a.cmp
	if ev.Mods != 0 {
		// A command key (Alt+K, Ctrl+S...) closes the popup and runs; Ctrl+Space
		// is Code: Complete itself and refreshes it. Shift alone is typing.
		if ev.Mods&^api.ModShift != 0 && !isCtrlSpace(ev) {
			a.cmpClose()
		}
		return false
	}
	switch ev.Key {
	case api.KeyEsc:
		a.cmpMuteWord()
		a.cmpClose()
	case api.KeyUp:
		c.move(-1, true)
	case api.KeyDown:
		c.move(1, true)
	case api.KeyPgUp:
		c.move(-max(c.page, 1), false)
	case api.KeyPgDn:
		c.move(max(c.page, 1), false)
	case api.KeyTab, api.KeyEnter:
		a.cmpAccept(c.sel)
	case api.KeyLeft, api.KeyRight, api.KeyHome, api.KeyEnd:
		a.cmpClose()
		return false
	default:
		if ev.Key >= api.KeyF1 && ev.Key <= api.KeyF12 { // F8, F12...
			a.cmpClose()
		}
		return false
	}
	return true
}

func isCtrlSpace(ev api.KeyEvent) bool {
	return ev.Key == api.KeyRune && ev.Text == " " && ev.Mods == api.ModCtrl
}

// move changes the selection by n rows, wrapping around the ends when wrap.
func (c *cmpState) move(n int, wrap bool) {
	if len(c.rows) == 0 {
		return
	}
	s := c.sel + n
	switch {
	case wrap && s < 0:
		s = len(c.rows) - 1
	case wrap && s >= len(c.rows):
		s = 0
	default:
		s = max(0, min(s, len(c.rows)-1))
	}
	c.sel = s
	c.scrollToSel()
}

func (c *cmpState) scrollToSel() {
	page := max(c.page, 1)
	if c.sel < c.top {
		c.top = c.sel
	}
	if c.sel >= c.top+page {
		c.top = c.sel - page + 1
	}
	c.top = max(0, min(c.top, max(len(c.rows)-page, 0)))
}

// cmpAccept inserts row i of the popup.
func (a *App) cmpAccept(i int) {
	c := a.cmp
	if c == nil || i < 0 || i >= len(c.rows) {
		return
	}
	d := c.d
	b := d.Buf
	it := &c.items[c.rows[i].idx]
	cur := b.Cursor().Pos
	line := b.Line(cur.Line)
	plan := planAccept(it, acceptCtx{
		Cur: cur, WordCol: wordStart(line, cur.Col), ReqCol: c.reqCol, SameVer: c.ver == b.Version(),
	})
	a.cmpClose()
	if b.ReadOnly() || b.ReplaceRanges(plan.Edits) == 0 {
		return
	}
	b.SetCursor(b.CursorAt(plan.Cursor))
	a.cmpMuteWord()
	if plan.Skipped {
		a.WS.Status = "Completion: the automatic import was skipped because the text changed"
	}
}

// cmpMouse handles a mouse event while the popup is open and reports whether
// it was used: a click on a row accepts it, the wheel over the popup scrolls
// it, a click anywhere else closes it (and is then handled as usual).
func (a *App) cmpMouse(ev api.MouseEvent) bool {
	c := a.cmp
	if !a.cmpFocus() {
		return false
	}
	in := c.box.contains(ev.X, ev.Y)
	switch {
	case in && (ev.Button == api.MouseWheelUp || ev.Button == api.MouseWheelDown):
		n := wheelStep
		if ev.Button == api.MouseWheelUp {
			n = -n
		}
		page := max(c.page, 1)
		c.top = max(0, min(c.top+n, max(len(c.rows)-page, 0)))
		c.sel = max(c.top, min(c.sel, c.top+page-1))
		return true
	case in && ev.Button == api.MouseLeft:
		if ev.Kind == api.MousePress {
			a.cmpAccept(c.top + ev.Y - c.box.y)
		}
		return true
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress, ev.Button == api.MouseMiddle:
		a.cmpClose()
	}
	return false
}

// cmpDraw draws the popup in the focused pane's text area (s is a view of
// rect fr).
func (a *App) cmpDraw(s api.Screen, fr rect) {
	c := a.cmp
	if c == nil {
		return
	}
	c.box = rect{}
	if a.WS.ActiveDoc() != c.d || !a.cmpFocus() {
		a.cmpClose()
		return
	}
	e := a.active()
	cx, cy, ok := e.cursorCell()
	if !ok || len(c.rows) == 0 || fr.w < 6 {
		return
	}
	n := min(maxCompletionRows, len(c.rows))
	below, above := e.viewH-(cy+1), cy
	top := cy + 1
	switch {
	case below >= n:
	case above > below:
		n = min(n, above)
		top = cy - n
	default:
		n = below
	}
	if n <= 0 {
		return
	}
	c.page = n
	c.scrollToSel()

	// Width: a space, the label, a space and the kind letter, then the detail
	// (cut), and a last cell for the scroll hint.
	line := c.d.Buf.Line(c.line)
	prefix := line[min(c.wordCol, len(line)):min(c.d.Buf.Cursor().Pos.Col, len(line))]
	x0 := cx - displaywidth.String(prefix)
	labelW := min(c.labelW, max(fr.w-6, 1))
	w := 1 + labelW + 3 + 1
	detailW := 0
	if c.detailW > 0 {
		detailW = min(c.detailW, max(fr.w-w-1, 0))
		if detailW > 0 {
			w += 1 + detailW
		}
	}
	w = min(w, fr.w)
	x0 = max(0, min(x0, fr.w-w))

	for i := 0; i < n; i++ {
		ri := c.top + i
		if ri >= len(c.rows) {
			break
		}
		it := &c.items[c.rows[ri].idx]
		st, dim := api.StyleTab, api.StyleDim
		if ri == c.sel {
			st, dim = api.StyleReverse, api.StyleReverse
		}
		y := top + i
		for x := 0; x < w; x++ {
			s.SetCell(x0+x, y, " ", st)
		}
		putString(s, x0+1, y, it.Label, x0+1+labelW, st)
		putString(s, x0+1+labelW+1, y, kindLetter(it.Kind), x0+w, st)
		if detailW > 0 {
			putString(s, x0+labelW+4, y, fit(oneLine(it.Detail), detailW, false), x0+w-1, dim)
		}
		switch {
		case i == 0 && c.top > 0:
			s.SetCell(x0+w-1, y, "↑", st)
		case i == n-1 && ri < len(c.rows)-1:
			s.SetCell(x0+w-1, y, "↓", st)
		}
	}
	c.box = rect{fr.x + x0, fr.y + top, w, min(n, len(c.rows)-c.top)}
}

func completionCommands() []Command {
	return []Command{
		{"code.complete", "Code: Complete", func(e *Editor) {
			if e.app != nil {
				e.app.completeNow()
			}
		}},
	}
}
