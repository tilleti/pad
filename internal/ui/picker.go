package ui

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
	"github.com/tilleti/pad/internal/ui/palette"
)

// The Ctrl+O folder picker (D-64): an overlay like the palette with a header
// showing the current folder, a filter line and a list. The folder listing,
// the recents and the path parsing live in internal/app; this file is the
// widget. The filter line reuses the prompt's line editing (cursor moves,
// word keys, Delete), so only the keys the picker itself owns (Enter, Tab,
// Esc, the arrows and PgUp/PgDn, Backspace on an empty filter) are handled here.

const (
	pickerMaxRows  = 12
	pickerMaxWidth = 80
	pickerPrompt   = "› "
)

type picker struct {
	ws    *app.Workspace
	start string // the folder the picker opened in (recents show only here)
	dir   string // the folder being shown; "" is the Windows drive list

	folder  app.Folder
	recents []app.Entry
	filter  prompt // the filter line: text and cursor only

	results []app.Entry // what the list shows for the current filter
	cands   []app.Entry // path mode: candidate names after an ambiguous Tab
	sel     int
	top     int
	errMsg  string // transient message that replaces the header

	// Layout of the last draw, for mouse hits.
	boxX, boxY, boxW, boxH, rowsY, page int
}

// openPicker is File: Open… (Ctrl+O). It starts in the active file tab's
// folder, or the launch folder for a scratch.
func (a *App) openPicker() {
	start := a.cwd
	if d := a.WS.ActiveDoc(); d.Kind == app.File && d.Path != "" {
		start = filepath.Dir(d.Path)
	}
	a.pick = newPicker(a.WS, start)
}

func newPicker(ws *app.Workspace, start string) *picker {
	p := &picker{ws: ws, start: start, recents: ws.RecentEntries(), page: pickerMaxRows}
	p.load(start, "")
	return p
}

// pickerKey feeds a key to the open picker and closes it when it is done.
func (a *App) pickerKey(ev api.KeyEvent) {
	if a.pick.handleKey(ev) {
		a.pick = nil
	}
}

// pickerMouse handles mouse events while the picker is open: a click on a row
// selects and accepts it, a click outside the box closes the picker, the
// wheel moves the selection.
func (a *App) pickerMouse(ev api.MouseEvent) Action {
	switch {
	case ev.Button == api.MouseWheelUp:
		a.pick.move(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		a.pick.move(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		if a.pick.click(ev.X, ev.Y) {
			a.pick = nil
		}
	}
	return ActionNone
}

// load shows dir ("" is the drive list): it reads the folder once, clears the
// filter and selects the entry whose path is selectPath, or else the first
// real entry (not "..") when entering a folder.
func (p *picker) load(dir, selectPath string) {
	p.dir = dir
	p.folder = app.ReadFolder(dir)
	p.filter.text, p.filter.pos = nil, 0
	p.errMsg, p.cands = "", nil
	p.refilter()
	p.top = 0
	p.sel = 0
	for i, e := range p.results {
		if selectPath != "" && e.Path == selectPath && e.Kind != app.EntryRecentFile {
			p.sel = i
			return
		}
	}
	if dir != p.start {
		for i, e := range p.results {
			if e.Kind != app.EntryParent {
				p.sel = i
				return
			}
		}
	}
}

func (p *picker) text() string { return string(p.filter.text) }

// pathMode reports whether the filter text is a path to jump to.
func (p *picker) pathMode() bool { return app.IsPathInput(p.text()) }

// base is the folder relative paths are taken from.
func (p *picker) base() string {
	if p.dir == "" {
		return p.start
	}
	return p.dir
}

// refilter rebuilds the list for the current filter. An empty filter shows
// the recents (in the start folder only) and then the folder; a name filters
// the folder, and in the start folder the recents too, with the fuzzy
// matcher; a path shows only Tab's candidates.
func (p *picker) refilter() {
	q := p.text()
	switch {
	case p.pathMode():
		p.results = p.cands
	case q == "":
		p.results = nil
		if p.dir == p.start {
			p.results = append(p.results, p.recents...)
		}
		p.results = append(p.results, p.folder.Entries...)
	default:
		type hit struct {
			e     app.Entry
			score int
		}
		var hits []hit
		add := func(e app.Entry) {
			if sc, _, ok := palette.Match(q, e.Name); ok {
				hits = append(hits, hit{e, sc})
			}
		}
		for _, e := range p.folder.Entries {
			if e.Kind != app.EntryParent {
				add(e)
			}
		}
		if p.dir == p.start {
			for _, e := range p.recents {
				// A recent file from this very folder is already listed.
				if e.Kind == app.EntryRecentFile && filepath.Dir(e.Path) == p.dir {
					continue
				}
				add(e)
			}
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].score > hits[j].score })
		p.results = make([]app.Entry, len(hits))
		for i, h := range hits {
			p.results[i] = h.e
		}
	}
	p.sel = max(0, min(p.sel, len(p.results)-1))
	p.top = min(p.top, p.sel)
}

// handleKey returns true when the picker should close.
func (p *picker) handleKey(ev api.KeyEvent) bool {
	plain := ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0
	switch {
	case ev.Key == api.KeyEsc:
		return true
	case ev.Key == api.KeyEnter:
		return p.accept()
	case ev.Key == api.KeyTab && ev.Mods&api.ModShift == 0:
		p.tab()
	case ev.Key == api.KeyUp:
		p.move(-1)
	case ev.Key == api.KeyDown:
		p.move(1)
	case ev.Key == api.KeyPgUp:
		p.move(-p.page)
	case ev.Key == api.KeyPgDn:
		p.move(p.page)
	case ev.Key == api.KeyBackspace && plain && len(p.filter.text) == 0:
		p.up()
	default:
		p.edit(func() { p.filter.handleKey(ev) })
	}
	return false
}

// handlePaste inserts pasted text (newlines dropped) into the filter.
func (p *picker) handlePaste(text string) {
	p.edit(func() { p.filter.insert(strings.NewReplacer("\r", "", "\n", "").Replace(text)) })
}

// edit runs a filter edit and, if the text changed, refilters.
func (p *picker) edit(f func()) {
	before := p.text()
	f()
	if p.text() == before {
		return
	}
	p.errMsg, p.cands = "", nil
	if p.enterTypedFolder() {
		return
	}
	p.sel, p.top = 0, 0
	p.refilter()
}

// enterTypedFolder handles "src/": a separator typed right after the name of a
// subfolder enters it. The name must match exactly (case aside).
func (p *picker) enterTypedFolder() bool {
	t := p.filter.text
	if p.pathMode() || len(t) < 2 || p.filter.pos != len(t) {
		return false
	}
	if last := t[len(t)-1]; last != '/' && last != filepath.Separator {
		return false
	}
	name := string(t[:len(t)-1])
	var found *app.Entry
	for i, e := range p.folder.Entries {
		if e.Kind != app.EntryDir {
			continue
		}
		if e.Name == name {
			found = &p.folder.Entries[i]
			break
		}
		if found == nil && strings.EqualFold(e.Name, name) {
			found = &p.folder.Entries[i]
		}
	}
	if found == nil {
		return false
	}
	p.load(found.Path, "")
	return true
}

// tab completes a typed path (the same completion as the Save As prompt).
func (p *picker) tab() {
	if !p.pathMode() || p.filter.pos != len(p.filter.text) {
		return
	}
	done, names := app.CompletePath(p.base(), p.text())
	p.filter.text = []rune(done)
	p.filter.pos = len(p.filter.text)
	p.errMsg, p.cands = "", nil
	if len(names) > 1 {
		sep := string(filepath.Separator)
		for _, n := range names {
			e := app.Entry{Kind: app.EntryFile, Name: n}
			if strings.HasSuffix(n, sep) {
				e.Kind, e.Name = app.EntryDir, strings.TrimSuffix(n, sep)
			}
			p.cands = append(p.cands, e)
		}
	}
	p.refilter()
}

// up goes to the parent folder (Backspace on an empty filter), selecting the
// folder we came from.
func (p *picker) up() {
	parent, ok := app.ParentFolder(p.dir)
	if !ok {
		return
	}
	p.load(parent, p.dir)
}

func (p *picker) move(d int) {
	p.sel = max(0, min(p.sel+d, len(p.results)-1))
}

// accept is Enter: jump to a typed path, or act on the selected row. It
// returns true when a file was opened and the picker should close.
func (p *picker) accept() bool {
	if p.pathMode() {
		return p.jump(strings.TrimSpace(p.text()))
	}
	if p.sel < 0 || p.sel >= len(p.results) {
		return false
	}
	e := p.results[p.sel]
	if !e.IsFolder() {
		return p.openFile(e.Path)
	}
	sel := ""
	if e.Kind == app.EntryParent {
		sel = p.dir
	}
	p.load(e.Path, sel)
	return false
}

// jump opens the file or enters the folder a typed path names. A path that
// does not exist keeps the picker open with an error in the header.
func (p *picker) jump(text string) bool {
	path := app.ResolvePath(p.base(), text)
	fi, err := os.Stat(path)
	switch {
	case err != nil && os.IsNotExist(err):
		p.errMsg = "Not found: " + text
	case err != nil:
		p.errMsg = "Cannot open: " + err.Error()
	case fi.IsDir():
		p.load(path, "")
	default:
		return p.openFile(path)
	}
	return false
}

func (p *picker) openFile(path string) bool {
	if _, err := p.ws.OpenFile(path); err != nil {
		p.errMsg = "Cannot open: " + err.Error()
		return false
	}
	return true
}

// click handles a left click at screen cell (x, y) using the layout of the
// last draw. It returns true when the picker should close.
func (p *picker) click(x, y int) bool {
	if x < p.boxX || x >= p.boxX+p.boxW || y < p.boxY || y >= p.boxY+p.boxH {
		return true
	}
	i := p.top + y - p.rowsY
	if y >= p.rowsY && y-p.rowsY < p.page && i < len(p.results) && !p.pathMode() {
		p.sel = i
		return p.accept()
	}
	return false
}

// --- drawing ---

// fit shortens s to at most w cells, ending in "…" when it cut. With left
// set the end of s is kept instead (a path's last folders matter most).
func fit(s string, w int, left bool) string {
	if w <= 0 {
		return ""
	}
	if displaywidth.String(s) <= w {
		return s
	}
	r := []rune(s)
	used := 1
	if left {
		i := len(r)
		for i > 0 {
			rw := displaywidth.String(string(r[i-1]))
			if used+rw > w {
				break
			}
			used += rw
			i--
		}
		return "…" + string(r[i:])
	}
	i := 0
	for i < len(r) {
		rw := displaywidth.String(string(r[i]))
		if used+rw > w {
			break
		}
		used += rw
		i++
	}
	return string(r[:i]) + "…"
}

// draw renders the picker over the frame and places the cursor in the filter.
func (p *picker) draw(s api.Screen) {
	w, h := s.Size()
	if w < 12 || h < 8 {
		return
	}
	bw := min(pickerMaxWidth, w-4)
	x0 := (w - bw) / 2
	y0 := 0
	if h >= 14 {
		y0 = 1
	}
	tx, tw := x0+2, bw-4

	// Rows: border, header, filter, separator, list..., footer, border.
	rows := min(pickerMaxRows, max(len(p.results), 1))
	rows = min(rows, max(h-y0-6, 1))
	p.page = rows
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+rows {
		p.top = p.sel - rows + 1
	}
	bh := rows + 6
	p.boxX, p.boxY, p.boxW, p.boxH, p.rowsY = x0, y0, bw, bh, y0+4

	fill := func(y int, st api.Style) {
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, " ", st)
		}
		s.SetCell(x0, y, "│", api.StyleDefault)
		s.SetCell(x0+bw-1, y, "│", api.StyleDefault)
	}
	horiz := func(y int, l, r string) {
		s.SetCell(x0, y, l, api.StyleDefault)
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, "─", api.StyleDefault)
		}
		s.SetCell(x0+bw-1, y, r, api.StyleDefault)
	}
	horiz(y0, "┌", "┐")
	horiz(y0+3, "├", "┤")
	horiz(y0+bh-1, "└", "┘")

	// Header: the current folder, or an error from the last action.
	fill(y0+1, api.StyleDefault)
	switch {
	case p.errMsg != "":
		putString(s, tx, y0+1, fit(p.errMsg, tw, false), tx+tw, api.StyleDefault)
	case p.dir == "":
		putString(s, tx, y0+1, "Drives", tx+tw, api.StyleDim)
	default:
		putString(s, tx, y0+1, fit(p.dir, tw, true), tx+tw, api.StyleDim)
	}

	// Filter line: scroll so that the cursor stays visible.
	fy := y0 + 2
	fill(fy, api.StyleDefault)
	pw := putString(s, tx, fy, pickerPrompt, tx+tw, api.StyleDefault)
	p.filter.clampPos()
	room := tw - pw - 1
	start, used := p.filter.pos, 0
	for start > 0 {
		rw := displaywidth.String(string(p.filter.text[start-1]))
		if used+rw > room {
			break
		}
		used += rw
		start--
	}
	putString(s, tx+pw, fy, string(p.filter.text[start:]), tx+tw, api.StyleDefault)
	s.ShowCursor(min(tx+pw+used, x0+bw-2), fy)

	// List.
	for i := 0; i < rows; i++ {
		fill(y0+4+i, api.StyleDefault)
	}
	if len(p.results) == 0 {
		msg := "No matches"
		if p.pathMode() {
			msg = "Enter opens the path · Tab completes"
		}
		putString(s, tx, y0+4, fit(msg, tw, false), tx+tw, api.StyleDim)
	}
	home, _ := os.UserHomeDir()
	for i := 0; i < rows && p.top+i < len(p.results); i++ {
		e := p.results[p.top+i]
		y := y0 + 4 + i
		selected := p.top+i == p.sel && !p.pathMode()
		st := api.StyleDefault
		switch {
		case selected:
			st = api.StyleReverse
			fill(y, st)
		case e.Hidden || p.pathMode():
			st = api.StyleDim
		}
		hint := e.Hint
		if home != "" && strings.HasPrefix(hint, home) {
			hint = "~" + strings.TrimPrefix(hint, home)
		}
		hw := displaywidth.String(hint)
		labelW := tw
		if hw > 0 && hw+2 < tw-4 {
			hint = fit(hint, min(hw, tw/2), true)
			hw = displaywidth.String(hint)
			labelW = tw - hw - 2
		} else {
			hint, hw = "", 0
		}
		putString(s, tx, y, fit(e.Label(), labelW, e.Kind == app.EntryRecentFolder), tx+labelW, st)
		if hw > 0 {
			hst := api.StyleDim
			if selected {
				hst = api.StyleReverse // Dim cannot combine with Reverse
			}
			putString(s, tx+tw-hw, y, hint, tx+tw, hst)
		}
	}

	// Footer: a folder that could not be read, else the key hints.
	foot := "Enter opens · Backspace goes up · Esc closes"
	if p.pathMode() {
		foot = "Enter opens · Tab completes · Esc closes"
	}
	if p.folder.Err != nil && !p.pathMode() {
		foot = p.folder.Err.Error()
	} else if len(p.results) > rows {
		foot += "  " + strconv.Itoa(p.sel+1) + "/" + strconv.Itoa(len(p.results))
	}
	fill(y0+4+rows, api.StyleDefault)
	putString(s, tx, y0+4+rows, fit(foot, tw, false), tx+tw, api.StyleDim)
}
