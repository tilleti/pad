package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/term/api"
)

// File: Restore Previous Version… and File: Revert to Opened Version (P3-6).
//
// The overlay lists the active buffer's local-history snapshots, newest
// first, over the text area (it draws in the text rect like the search
// overlay). Below the list is a preview of the selected version: where it
// first differs from the current text. Enter (or a double-click) restores it
// as one undo step; app.Workspace.RestoreVersion does the work.
//
// Choices (recorded in docs/assumptions-and-open-questions.md):
//   - the filter matches the age text and the reason words;
//   - the line counts are computed on worker goroutines and fill in after the
//     list is drawn, so opening is quick even with large snapshots;
//   - Up/Down/PgUp/PgDn/wheel move the selection, and the preview follows it.

const (
	rvPreviewMax = 9 // most rows the preview may take
	rvContext    = 2 // unchanged lines shown before the first difference
)

// rvRow is one snapshot in the list.
type rvRow struct {
	snap           history.Snapshot
	age            string // "5m": what the filter matches, with the reason
	reason         string // in words
	added, removed int
	counted        bool // the line counts have arrived
	approx         bool // the counts are an estimate
}

type restoreView struct {
	a      *App
	d      *app.Doc
	key    string
	cur    []byte // the current text, what versions are compared with
	rows   []rvRow
	filter prompt // the filter line: text and cursor only

	shown    []int // indices into rows that match the filter
	sel, top int

	prevName string // the snapshot the cached preview is for
	prev     app.Hunk
	prevOK   bool // prev is valid (the texts differ)
	prevErr  error

	// Layout of the last draw, for the mouse (text-rect coordinates).
	listY, page int
	previewH    int
	click       lastClick
	clickRow    int
}

// reasonWords turns a stored reason into words: "before-reload" -> "before reload".
func reasonWords(r history.Reason) string {
	if r == "" {
		return "unknown"
	}
	return strings.ReplaceAll(string(r), "-", " ")
}

// ageOf is the age text of a snapshot taken at t, as the go-anywhere list
// shows ages ("now", "5m", "2h", "3d", "4w", "1y").
func ageOf(now, t time.Time) string { return formatAge(max(now.Sub(t), 0)) }

// humanSize writes a byte count in a few characters: 812 B, 1.5 KiB, 2.0 MiB.
func humanSize(n int64) string {
	switch {
	case n < 1024:
		return fmt.Sprintf("%d B", n)
	case n < 1<<20:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MiB", float64(n)/(1<<20))
}

// openRestore is File: Restore Previous Version….
func (a *App) openRestore() {
	d := a.WS.ActiveDoc()
	key, snaps, err := a.WS.Versions(d)
	if err != nil {
		a.WS.Status = "Restore: " + err.Error()
		return
	}
	if len(snaps) == 0 {
		a.WS.Status = "No earlier versions yet"
		return
	}
	a.closeFind(true)
	now := a.WS.Clock().Now()
	rv := &restoreView{a: a, d: d, key: key, cur: d.Buf.Bytes(), rows: make([]rvRow, len(snaps)), clickRow: -1}
	for i, sn := range snaps {
		rv.rows[i] = rvRow{snap: sn, age: ageOf(now, sn.Time), reason: reasonWords(sn.Reason)}
	}
	rv.refilter()
	a.rv = rv
	// The line counts fill in as the workers finish.
	a.WS.CountVersionDiffs(key, snaps, rv.cur, func(vs []app.VersionDiff) {
		if a.rv != rv {
			return // closed meanwhile
		}
		for _, v := range vs {
			r := &rv.rows[v.Index]
			r.added, r.removed, r.approx, r.counted = v.Added, v.Removed, v.Approx, true
		}
	})
}

// revertToOpened is File: Revert to Opened Version.
func (a *App) revertToOpened() {
	d := a.WS.ActiveDoc()
	now := a.WS.Clock().Now()
	sn, err := a.WS.RevertToOpened(d)
	switch {
	case err == nil:
		a.WS.Status = restoredStatus(ageOf(now, sn.Time))
	case err == app.ErrNoOpened:
		a.WS.Status = "No opened version in the history"
	case err == app.ErrSameAsText:
		a.WS.Status = "Already the same as the opened version"
	default:
		a.WS.Status = "Revert: " + err.Error()
	}
}

func restoredStatus(age string) string {
	if age == "now" {
		age = "under a minute"
	}
	return "Restored version from " + age + " ago (Ctrl+Z to undo)"
}

func (rv *restoreView) close() {
	if rv.a.rv == rv {
		rv.a.rv = nil
	}
}

// matches reports whether row r passes the filter.
func (rv *restoreView) matches(r *rvRow, q string) bool {
	return q == "" || strings.Contains(strings.ToLower(r.age+" "+r.reason), q)
}

// refilter rebuilds the shown list, keeping the selection on the same
// snapshot when it still passes, else on the first row.
func (rv *restoreView) refilter() {
	var keep string
	if rv.sel >= 0 && rv.sel < len(rv.shown) {
		keep = rv.rows[rv.shown[rv.sel]].snap.Name
	}
	q := strings.ToLower(strings.TrimSpace(string(rv.filter.text)))
	rv.shown = rv.shown[:0]
	rv.sel, rv.top = 0, 0
	for i := range rv.rows {
		if rv.matches(&rv.rows[i], q) {
			if rv.rows[i].snap.Name == keep {
				rv.sel = len(rv.shown)
			}
			rv.shown = append(rv.shown, i)
		}
	}
}

func (rv *restoreView) move(n int) {
	rv.sel = max(0, min(rv.sel+n, len(rv.shown)-1))
}

// selected returns the selected row, if any.
func (rv *restoreView) selected() (*rvRow, bool) {
	if rv.sel < 0 || rv.sel >= len(rv.shown) {
		return nil, false
	}
	return &rv.rows[rv.shown[rv.sel]], true
}

// restore replaces the buffer's text with the selected version and closes.
func (rv *restoreView) restore() {
	r, ok := rv.selected()
	if !ok {
		return
	}
	a := rv.a
	now := a.WS.Clock().Now()
	err := a.WS.RestoreVersion(rv.d, rv.key, r.snap)
	rv.close()
	switch err {
	case nil:
		a.WS.Status = restoredStatus(ageOf(now, r.snap.Time))
	case app.ErrSameAsText:
		a.WS.Status = "That version is the same as the current text"
	default:
		a.WS.Status = "Restore: " + err.Error()
	}
}

// loadPreview reads the selected version and finds where it first differs.
func (rv *restoreView) loadPreview() {
	r, ok := rv.selected()
	if !ok {
		rv.prevName, rv.prevOK, rv.prevErr = "", false, nil
		return
	}
	if r.snap.Name == rv.prevName {
		return
	}
	rv.prevName = r.snap.Name
	data, err := rv.a.WS.VersionText(rv.key, r.snap)
	rv.prevErr = err
	rv.prev, rv.prevOK = app.Hunk{}, false
	if err == nil {
		rv.prev, rv.prevOK = app.FirstDiff(rv.cur, data, rvContext)
	}
}

// --- keys ---

// restoreKey handles one key while the overlay is open.
func (a *App) restoreKey(ev api.KeyEvent) Action {
	rv := a.rv
	switch {
	case ev.Key == api.KeyEsc:
		rv.close()
	case ev.Key == api.KeyEnter:
		rv.restore()
	case ev.Key == api.KeyUp:
		rv.move(-1)
	case ev.Key == api.KeyDown:
		rv.move(1)
	case ev.Key == api.KeyPgUp:
		rv.move(-max(rv.page, 1))
	case ev.Key == api.KeyPgDn:
		rv.move(max(rv.page, 1))
	default:
		if id, ok := keyIndex[chordOf(ev)]; ok && fsForwards(id) {
			rv.close() // the palette (or quit) takes over
			return runEditorCommand(a.active(), id)
		}
		before := string(rv.filter.text)
		rv.filter.handleKey(ev)
		if string(rv.filter.text) != before {
			rv.refilter()
		}
	}
	return ActionNone
}

// restorePaste puts pasted text (newlines dropped) in the filter.
func (a *App) restorePaste(text string) {
	rv := a.rv
	rv.filter.insert(strings.NewReplacer("\r", "", "\n", "").Replace(text))
	rv.refilter()
}

// restoreMouse handles the mouse while the overlay is open: a click on a row
// selects it, a second click on it (a double-click) restores it, the wheel
// moves the selection.
func (a *App) restoreMouse(ev api.MouseEvent) Action {
	rv := a.rv
	// The overlay draws in the text rect's own coordinates.
	ev.X -= a.focusRect().x
	ev.Y -= a.focusRect().y
	switch {
	case ev.Button == api.MouseWheelUp:
		rv.move(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		rv.move(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		i := rv.top + ev.Y - rv.listY
		if ev.Y < rv.listY || ev.Y >= rv.listY+rv.page || i >= len(rv.shown) {
			rv.click.ok = false
			return ActionNone
		}
		now := a.WS.Clock().Now()
		double := rv.click.ok && rv.clickRow == i && now.Sub(rv.click.at) <= doubleClick
		rv.sel = i
		rv.click = lastClick{at: now, ok: !double}
		rv.clickRow = i
		if double {
			rv.restore()
		}
	}
	return ActionNone
}

// --- drawing ---

// rowText is the list row: age, reason, size and line counts.
func (r *rvRow) text() string {
	counts := "…"
	if r.counted {
		mark := ""
		if r.approx {
			mark = "~"
		}
		counts = fmt.Sprintf("%s+%d −%d", mark, r.added, r.removed)
		if r.added == 0 && r.removed == 0 {
			counts = "same"
		}
	}
	return fmt.Sprintf(" %-4s %-15s %9s   %s", r.age, r.reason, humanSize(r.snap.Size), counts)
}

// rvDraw draws the overlay over the text area (s is a view of that rect, w
// and h its size), above the status line.
func (a *App) rvDraw(s api.Screen, w, h int) {
	rv := a.rv
	top, bottom := 0, h-1
	avail := bottom - top - 2 // rows below the two header rows
	if rv == nil || avail < 3 || w < 20 {
		return
	}
	for y := top; y < bottom; y++ {
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", api.StyleDefault)
		}
	}
	// Row 0: what this is. Row 1: the filter.
	for x := 0; x < w; x++ {
		s.SetCell(x, top, " ", api.StyleDim)
		s.SetCell(x, top+1, " ", api.StyleDim)
	}
	head := fmt.Sprintf(" Restore previous version of %s  (%d of %d)  Enter restores, Esc closes",
		rv.d.Title(), len(rv.shown), len(rv.rows))
	putString(s, 0, top, fit(head, w, false), w, api.StyleDim)
	x0 := putString(s, 0, top+1, " Filter by age: ", w, api.StyleDim)
	cx := rv.filter.drawText(s, x0, top+1, w, api.StyleDim)
	s.ShowCursor(cx, top+1)

	previewH := min(rvPreviewMax, (avail-1)/2)
	listH := avail - 1 - previewH
	rv.previewH = previewH
	rv.listY, rv.page = top+2, listH
	rv.sel = max(0, min(rv.sel, len(rv.shown)-1))
	if rv.sel < rv.top {
		rv.top = rv.sel
	}
	if rv.sel >= rv.top+listH {
		rv.top = rv.sel - listH + 1
	}
	if len(rv.shown) == 0 {
		putString(s, 0, rv.listY, " No versions match", w, api.StyleDim)
	}
	for i := 0; i < listH && rv.top+i < len(rv.shown); i++ {
		r := &rv.rows[rv.shown[rv.top+i]]
		y := rv.listY + i
		st := api.StyleDefault
		if rv.top+i == rv.sel {
			st = api.StyleReverse
			for x := 0; x < w; x++ {
				s.SetCell(x, y, " ", st)
			}
		}
		putString(s, 0, y, fit(r.text(), w, false), w, st)
	}
	if len(rv.shown) > listH {
		pos := fmt.Sprintf(" %d/%d ", rv.sel+1, len(rv.shown))
		putString(s, w-len(pos), rv.listY+listH-1, pos, w, api.StyleDim)
	}

	// The preview under the list.
	sepY := rv.listY + listH
	for x := 0; x < w; x++ {
		s.SetCell(x, sepY, "─", api.StyleDim)
	}
	rv.loadPreview()
	py := sepY + 1
	rows := previewH
	put := func(text string, st api.Style) {
		if rows > 0 {
			putString(s, 0, py, fit(text, w, false), w, st)
			py++
			rows--
		}
	}
	switch {
	case len(rv.shown) == 0:
	case rv.prevErr != nil:
		put(" Cannot read this version: "+rv.prevErr.Error(), api.StyleDim)
	case !rv.prevOK:
		put(" Same lines as the current text", api.StyleDim)
	default:
		rv.drawHunk(put, w)
	}
}

// drawHunk writes the preview lines: a header, the context, then the lines the
// restore would remove ("-", current text) and add ("+", the version).
func (rv *restoreView) drawHunk(put func(string, api.Style), w int) {
	h := rv.prev
	put(fmt.Sprintf(" First difference at line %d (- current, + this version)", h.Line+1), api.StyleDim)
	gw := len(fmt.Sprint(h.Line + len(h.Removed) + len(h.Added) + 1))
	line := func(mark string, n int, text string, st api.Style) {
		put(fmt.Sprintf(" %*d %s %s", gw, n, mark, strings.ReplaceAll(text, "\t", "    ")), st)
	}
	for i, t := range h.Before {
		line(" ", h.Line-len(h.Before)+i+1, t, api.StyleDim)
	}
	// Share what is left of the preview between removed and added lines.
	room := rv.previewH - 1 - len(h.Before)
	nr, na := len(h.Removed), len(h.Added)
	showR, showA := nr, na
	if nr+na > room {
		room-- // keep a row for "… more"
		showR = min(nr, max(room/2, room-na))
		showA = min(na, room-showR)
	}
	for i := 0; i < showR; i++ {
		line("-", h.Line+i+1, h.Removed[i], api.StyleDefault)
	}
	for i := 0; i < showA; i++ {
		line("+", h.Line+i+1, h.Added[i], api.StyleDefault)
	}
	if more := nr - showR + na - showA; more > 0 {
		put(fmt.Sprintf(" … %d more changed lines", more), api.StyleDim)
	}
}

// --- commands ---

func restoreCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"file.restore-version", "File: Restore Previous Version…", on((*App).openRestore)},
		{"file.revert-opened", "File: Revert to Opened Version", on((*App).revertToOpened)},
	}
}
