package ui

import (
	"fmt"
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Problems: Show, Problems: Next and Problems: Previous (P4-12).
//
// The overlay is drawn like the search results (a title row, then a list
// below it, over the text area, above the status line). It lists the active
// tab's problems, or with Alt+S those of every open tab grouped by tab.
// Enter (or a click) jumps: it switches to the tab, puts the cursor at the
// start of the problem and selects its range. Esc closes. Up/Down/PgUp/PgDn/
// Home/End and the mouse wheel work as in the search overlay.
//
// Choices (recorded in docs/assumptions-and-open-questions.md): the list is a
// snapshot taken when the overlay opens or Alt+S is pressed (nothing can edit
// the text while it is open, and a server's late report does not reshuffle
// rows under the cursor); the severity marks are ✖ ⚠ ℹ · and "abc" for
// spelling.

// probEntry is one problem of one tab.
type probEntry struct {
	doc *app.Doc
	p   app.Problem
	n   int // 1-based index in the tab's list, for "3 of 7"
	of  int
}

// probRow is a row of the list: a tab header (entry < 0) or a problem.
type probRow struct {
	doc   *app.Doc // header rows
	entry int      // index into problemsView.entries, -1 for a header
}

type problemsView struct {
	a        *App
	all      bool // every open tab, not just the active one
	entries  []probEntry
	rows     []probRow
	sel, top int  // selected row (-1 none) and first visible row
	pinned   bool // the wheel scrolled the view away from the selection
	listY    int  // first list row, in text-rect coordinates, of the last draw
	page     int
	click    lastClick
	clickRow int
	title    string // the active tab's title, for the header
}

// --- opening ---

// openProblems is Problems: Show.
func (a *App) openProblems() {
	a.closeFind(true)
	pv := &problemsView{a: a, sel: -1, clickRow: -1}
	pv.load()
	a.pv = pv
}

func (pv *problemsView) close() {
	if pv.a.pv == pv {
		pv.a.pv = nil
	}
}

// load (re)builds the rows from the current problems.
func (pv *problemsView) load() {
	a := pv.a
	pv.entries, pv.rows = pv.entries[:0], pv.rows[:0]
	act := a.WS.ActiveDoc()
	pv.title = act.Title()
	add := func(d *app.Doc, header bool) {
		pl := a.WS.Problems(d)
		if pl.Len() == 0 {
			return
		}
		if header {
			pv.rows = append(pv.rows, probRow{doc: d, entry: -1})
		}
		for i, p := range pl.Items {
			pv.rows = append(pv.rows, probRow{entry: len(pv.entries)})
			pv.entries = append(pv.entries, probEntry{doc: d, p: p, n: i + 1, of: pl.Len()})
		}
	}
	if pv.all {
		for _, d := range a.WS.Docs() {
			add(d, true)
		}
	} else {
		add(act, false)
	}
	pv.sel, pv.top, pv.pinned = pv.firstEntry(0, 1), 0, false
	// Start on the problem at or after the cursor in the active tab, so the
	// list opens where you are.
	if !pv.all && pv.sel >= 0 {
		cur := a.active().Buf.Cursor().Pos
		for i, r := range pv.rows {
			if !pv.entries[r.entry].p.Start.Less(cur) {
				pv.sel = i
				break
			}
		}
	}
}

// firstEntry returns the first problem row at or beyond i in direction dir, or -1.
func (pv *problemsView) firstEntry(i, dir int) int {
	for ; i >= 0 && i < len(pv.rows); i += dir {
		if pv.rows[i].entry >= 0 {
			return i
		}
	}
	return -1
}

func (pv *problemsView) toggleAll() {
	pv.all = !pv.all
	pv.load()
}

// move moves the selection by n problem rows (negative is up), skipping tab
// headers.
func (pv *problemsView) move(n int) {
	dir := 1
	if n < 0 {
		dir, n = -1, -n
	}
	pv.pinned = false
	if pv.sel < 0 {
		pv.sel = pv.firstEntry(0, 1)
		return
	}
	for ; n > 0; n-- {
		i := pv.firstEntry(pv.sel+dir, dir)
		if i < 0 {
			break
		}
		pv.sel = i
	}
}

// scroll moves the view by n rows without moving the selection.
func (pv *problemsView) scroll(n int) {
	pv.top = max(0, min(pv.top+n, len(pv.rows)-1))
	pv.pinned = true
}

// jump goes to row i's problem.
func (pv *problemsView) jump(i int) {
	if i < 0 || i >= len(pv.rows) {
		return
	}
	e := pv.rows[i].entry
	if e < 0 { // a header: its first problem
		if e = pv.firstEntry(i, 1); e < 0 {
			return
		}
		e = pv.rows[e].entry
	}
	en := pv.entries[e]
	pv.close()
	pv.a.goToProblem(en.doc, en.p)
}

// goToProblem switches to d and selects the problem's range, the cursor at
// its start.
func (a *App) goToProblem(d *app.Doc, p app.Problem) {
	for i, o := range a.WS.Docs() {
		if o == d {
			a.WS.Activate(i)
			break
		}
	}
	e := a.editor(d)
	b := d.Buf
	start, end := b.Clamp(p.Start), b.Clamp(p.End)
	b.SetCursor(buffer.Cursor{Pos: start, Anchor: end, HasSel: end != start, PreferredCol: b.DisplayCol(start)})
	e.pinned = false
	e.ensureVisible()
}

// --- keys and mouse ---

func (a *App) problemsKey(ev api.KeyEvent) Action {
	pv := a.pv
	switch {
	case ev.Key == api.KeyEsc:
		pv.close()
	case ev.Key == api.KeyEnter && ev.Mods == 0:
		pv.jump(pv.sel)
	case ev.Key == api.KeyUp && ev.Mods == 0:
		pv.move(-1)
	case ev.Key == api.KeyDown && ev.Mods == 0:
		pv.move(1)
	case ev.Key == api.KeyPgUp && ev.Mods == 0:
		pv.move(-max(pv.page, 1))
	case ev.Key == api.KeyPgDn && ev.Mods == 0:
		pv.move(max(pv.page, 1))
	case ev.Key == api.KeyHome && ev.Mods == 0:
		pv.pinned, pv.sel = false, pv.firstEntry(0, 1)
	case ev.Key == api.KeyEnd && ev.Mods == 0:
		pv.pinned, pv.sel = false, pv.firstEntry(len(pv.rows)-1, -1)
	case ev.Key == api.KeyRune && ev.Mods == api.ModAlt && ev.Text == "s":
		pv.toggleAll()
	default:
		if id, ok := keyIndex[chordOf(ev)]; ok && fsForwards(id) {
			pv.close() // the palette (or quit) takes over
			return runEditorCommand(a.active(), id)
		}
	}
	return ActionNone
}

// problemsMouse: the wheel scrolls the list, a click on a problem jumps to it.
func (a *App) problemsMouse(ev api.MouseEvent) Action {
	pv := a.pv
	ev.X -= a.focusRect().x
	ev.Y -= a.focusRect().y
	switch {
	case ev.Button == api.MouseWheelUp:
		pv.scroll(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		pv.scroll(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		if i := pv.top + ev.Y - pv.listY; ev.Y >= pv.listY && ev.Y < pv.listY+pv.page && i < len(pv.rows) {
			pv.jump(i)
		}
	}
	return ActionNone
}

// --- drawing ---

// severityMark is the three-cell mark before a problem.
func severityMark(sev int) string {
	switch sev {
	case app.ProblemError:
		return "✖"
	case app.ProblemWarning:
		return "⚠"
	case app.ProblemInfo:
		return "ℹ"
	case app.ProblemSpelling:
		return "abc"
	}
	return "·"
}

// firstLine is s up to its first line break.
func firstLine(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		return s[:i]
	}
	return s
}

// problemFlag is the status line's "✖2 ⚠5": only the kinds that are present;
// information, hints and spelling are not counted there.
func problemFlag(pl *app.ProblemList) string {
	if pl == nil {
		return ""
	}
	var parts []string
	if pl.Errors > 0 {
		parts = append(parts, fmt.Sprintf("✖%d", pl.Errors))
	}
	if pl.Warnings > 0 {
		parts = append(parts, fmt.Sprintf("⚠%d", pl.Warnings))
	}
	return strings.Join(parts, " ")
}

// pvDraw draws the overlay over the text area (s is a view of that rect).
func (a *App) pvDraw(s api.Screen, w, h int) {
	pv := a.pv
	top, bottom := 0, h-1
	if pv == nil || bottom-top < 3 || w < 20 {
		return
	}
	for y := top; y < bottom; y++ {
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", api.StyleDefault)
		}
	}
	for x := 0; x < w; x++ {
		s.SetCell(x, top, " ", api.StyleDim)
	}
	scope := "tab " + pv.title
	if pv.all {
		scope = "all tabs"
	}
	head := fmt.Sprintf(" Problems in %s: %d   Alt+S switches between this tab and all tabs, Enter jumps, Esc closes", scope, len(pv.entries))
	putString(s, 0, top, fit(head, w, false), w, api.StyleDim)

	pv.listY = top + 1
	pv.page = bottom - pv.listY
	if len(pv.rows) == 0 {
		putString(s, 0, pv.listY, " No problems", w, api.StyleDim)
		return
	}
	pv.top = max(0, min(pv.top, len(pv.rows)-1))
	if pv.sel >= 0 && !pv.pinned {
		lo := pv.sel
		if lo > 0 && pv.rows[lo-1].entry < 0 {
			lo-- // keep the tab's header with its first problem
		}
		if pv.top > lo {
			pv.top = lo
		}
		if pv.sel >= pv.top+pv.page {
			pv.top = pv.sel - pv.page + 1
		}
	}
	for i := 0; i < pv.page && pv.top+i < len(pv.rows); i++ {
		y := pv.listY + i
		r := pv.rows[pv.top+i]
		if r.entry < 0 {
			putString(s, 1, y, fit(r.doc.Title(), w-2, false), w, api.StyleTabActive)
			continue
		}
		pv.drawEntry(s, w, y, pv.entries[r.entry], pv.top+i == pv.sel)
	}
	if len(pv.rows) > pv.page && pv.sel >= 0 {
		pos := fmt.Sprintf(" %d/%d ", pv.sel+1, len(pv.rows))
		putString(s, w-displaywidth.String(pos), bottom-1, pos, w, api.StyleDim)
	}
}

// drawEntry draws one problem: mark, line:col, first line of the message and
// the source dimmed at the end.
func (pv *problemsView) drawEntry(s api.Screen, w, y int, en probEntry, sel bool) {
	base, dim := api.StyleDefault, api.StyleDim
	if sel {
		base, dim = api.StyleReverse, api.StyleReverse // Dim cannot combine with Reverse
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", base)
		}
	}
	x := 1
	x += putString(s, x, y, fmt.Sprintf("%-3s ", severityMark(en.p.Severity)), w, base)
	loc := fmt.Sprintf("%d:%d", en.p.Start.Line+1, en.doc.Buf.DisplayCol(en.p.Start)+1)
	x += putString(s, x, y, fmt.Sprintf("%-8s ", loc), w, dim)
	src := en.p.Source
	if en.p.Code != "" && src != "" {
		src += " " + en.p.Code
	}
	msg := firstLine(en.p.Message)
	room := w - x - 1
	if src != "" && room > displaywidth.String(src)+12 {
		sw := displaywidth.String(src)
		putString(s, w-sw-1, y, src, w, dim)
		room -= sw + 2
	}
	putString(s, x, y, fit(msg, room, false), w, base)
}

// --- Next and Previous ---

// stepProblem is Problems: Next (dir 1) and Problems: Previous (dir -1): the
// cursor goes to the next or previous problem of the active tab, wrapping,
// and the problem's range is selected.
func (a *App) stepProblem(dir int) {
	d := a.WS.ActiveDoc()
	pl := a.WS.Problems(d)
	if pl.Len() == 0 {
		a.WS.Status = "No problems"
		return
	}
	cur := a.active().Buf.Cursor().Pos
	i := pl.Next(cur)
	if dir < 0 {
		i = pl.Prev(cur)
	}
	a.goToProblem(d, pl.Items[i])
	a.WS.Status = fmt.Sprintf("Problem %d of %d: %s", i+1, pl.Len(), firstLine(pl.Items[i].Message))
}

func problemCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"problems.show", "Problems: Show", on((*App).openProblems)},
		{"problems.next", "Problems: Next", on(func(a *App) { a.stepProblem(1) })},
		{"problems.prev", "Problems: Previous", on(func(a *App) { a.stepProblem(-1) })},
	}
}
