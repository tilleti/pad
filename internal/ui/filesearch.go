package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/term/api"
)

// Search across the pool and a folder (P2-3): a full-screen overlay between
// the tab bar and the status line, with a query field, the Aa / W / .*
// toggles of the find bar, a scope toggle and the results grouped by file.
// The search itself is app.Workspace.StartSearch: it runs on a worker and its
// batches arrive here through the results channel, so typing never waits.
//
// Choices (all recorded in docs/assumptions-and-open-questions.md):
//   - the overlay's options and scope are its own; a new overlay starts from
//     the find bar's last query and options, "Show Last Results" restores the
//     overlay as it was;
//   - Up/Down/PgUp/PgDn work from the query field too (and move focus to the
//     list); Enter runs the search in the query field and opens the selected
//     row in the list;
//   - a toggle or scope change runs the search again when one was run before;
//   - one row per matching line (all matches on it are highlighted); a click
//     on a file header row opens the file at its first match.

// fsRow is one row of the results list: a file header (hit < 0) or one
// matching line (the n hits starting at hit, all on the same line).
type fsRow struct {
	file int // index into fileSearch.files
	hit  int
	n    int
}

// fsHit is a clickable part of the top rows, from the last draw.
type fsHit struct {
	x0, x1, y int
	act       func()
}

type fileSearch struct {
	a      *App
	q      *prompt
	allSel bool // the query text is "selected": typing replaces it

	opts  search.Options
	scope app.SearchScope

	focusList bool

	files    []app.SearchFile
	rows     []fsRow
	matches  int
	maxLine  int // largest line number shown, for the gutter width
	sum      app.SearchSummary
	running  bool
	ran      bool   // a search was started
	err      error  // the query did not compile
	queryRun string // the query the results are for
	folder   string // the folder the search used

	gen    int // bumped by each search, so late batches of an older one are ignored
	cancel context.CancelFunc

	// Replace across files (filereplace.go).
	optsRun search.Options // the options the results were found with
	stale   bool           // a replace ran: the results are from before it
	rp      replaceState

	sel, top int  // selected row (-1 none) and first visible row
	pinned   bool // the view was scrolled by hand: do not pull it back to the selection

	// Layout of the last draw, for the mouse.
	listY, page int
	hits        []fsHit
}

// --- opening and closing ---

// openFileSearch is Search: In Pool and Folder…. It prefills from the find
// bar (its query and options), or from a selection inside one line.
func (a *App) openFileSearch() {
	query, opts := a.find.query, a.find.opts
	if ed := a.active(); ed != nil {
		if from, to, ok := ed.Buf.Cursor().Selection(); ok && from.Line == to.Line {
			query = ed.Buf.Text(from, to)
		}
	}
	a.closeFind(true)
	fs := &fileSearch{a: a, opts: opts, sel: -1}
	fs.q = newPrompt("Find in files:", query, false, nil)
	fs.allSel = query != ""
	a.fsrch = fs
}

// showLastSearch is Search: Show Last Results: the overlay as the last search
// left it, without searching again.
func (a *App) showLastSearch() {
	fs := a.fsLast
	if fs == nil {
		a.WS.Status = "No previous search"
		return
	}
	a.closeFind(true)
	fs.focusList = len(fs.rows) > 0
	a.fsrch = fs
}

// close hides the overlay and stops a running search; the results stay for
// Show Last Results.
func (fs *fileSearch) close() {
	fs.stop()
	if fs.a.fsrch == fs {
		fs.a.fsrch = nil
	}
}

func (fs *fileSearch) stop() {
	if fs.cancel != nil {
		fs.cancel()
		fs.cancel = nil
	}
}

// --- running ---

// run starts a search for the query field's text, replacing the results.
func (fs *fileSearch) run() {
	query := string(fs.q.text)
	if query == "" {
		return
	}
	m, err := search.Compile(query, fs.opts)
	if fs.err = err; err != nil {
		return
	}
	fs.stop()
	fs.gen++
	gen := fs.gen
	fs.optsRun, fs.stale = fs.opts, false
	fs.files, fs.rows, fs.sum = nil, nil, app.SearchSummary{}
	fs.matches, fs.maxLine, fs.sel, fs.top, fs.pinned = 0, 0, -1, 0, false
	fs.running, fs.ran = true, true
	fs.queryRun = query
	fs.folder = fs.a.searchFolder()
	ctx, cancel := context.WithCancel(context.Background())
	fs.cancel = cancel
	fs.a.fsLast = fs
	fs.a.WS.StartSearch(ctx, m, fs.scope, fs.folder,
		func(batch []app.SearchFile) {
			if fs.gen == gen {
				fs.add(batch)
			}
		},
		func(sum app.SearchSummary) {
			if fs.gen == gen {
				fs.sum, fs.running = sum, false
			}
		})
}

// add appends a batch of files to the rows.
func (fs *fileSearch) add(batch []app.SearchFile) {
	for _, f := range batch {
		fi := len(fs.files)
		fs.files = append(fs.files, f)
		fs.rows = append(fs.rows, fsRow{file: fi, hit: -1})
		for i := 0; i < len(f.Hits); {
			j := i + 1
			for j < len(f.Hits) && f.Hits[j].Line == f.Hits[i].Line {
				j++
			}
			fs.rows = append(fs.rows, fsRow{file: fi, hit: i, n: j - i})
			fs.maxLine = max(fs.maxLine, f.Hits[i].Line+1)
			i = j
		}
		fs.matches += len(f.Hits)
	}
	if fs.sel < 0 {
		fs.sel = fs.firstLine(0, 1)
	}
}

// firstLine returns the first line row at or after i going in direction dir
// (1 or -1), or -1.
func (fs *fileSearch) firstLine(i, dir int) int {
	for ; i >= 0 && i < len(fs.rows); i += dir {
		if fs.rows[i].hit >= 0 {
			return i
		}
	}
	return -1
}

// move moves the selection by n line rows (negative is up), skipping file
// headers.
func (fs *fileSearch) move(n int) {
	dir := 1
	if n < 0 {
		dir, n = -1, -n
	}
	fs.pinned = false
	if fs.sel < 0 {
		fs.sel = fs.firstLine(0, 1)
		return
	}
	for ; n > 0; n-- {
		i := fs.firstLine(fs.sel+dir, dir)
		if i < 0 {
			break
		}
		fs.sel = i
	}
}

// --- opening a result ---

// open opens row i's file at its line, closes the overlay and returns.
func (fs *fileSearch) open(i int) {
	if i < 0 || i >= len(fs.rows) {
		return
	}
	r := fs.rows[i]
	f := fs.files[r.file]
	hit := f.Hits[max(r.hit, 0)] // a header row opens at the file's first match
	fs.close()
	fs.a.openHit(f, hit)
}

// openHit opens the file or scratch of f in a tab, with the cursor on the
// match selected. If the text there is no longer what the search saw (the
// file changed since) the cursor goes to the line only.
func (a *App) openHit(f app.SearchFile, h app.SearchHit) {
	var d *app.Doc
	var err error
	if f.Source.Kind == app.SourceScratch && !f.Source.Conflict {
		d, err = a.WS.OpenScratch(f.Source.ID)
	} else {
		// A conflict copy opens as a plain file, saved in place: as a scratch
		// it would share an ID with (and save over) the scratch it came from.
		d, err = a.WS.OpenFile(f.Source.Path)
	}
	if err != nil {
		a.WS.Status = "Cannot open: " + err.Error()
		return
	}
	e := a.editor(d)
	b := d.Buf
	line := min(max(h.Line, 0), b.LineCount()-1)
	text := b.Line(line)
	want := h.Text[min(max(h.Start-h.Off, 0), len(h.Text)):min(max(h.End-h.Off, 0), len(h.Text))]
	if line == h.Line && h.End <= len(text) && text[h.Start:h.End] == want && utf8.ValidString(want) {
		start, end := buffer.Pos{Line: line, Col: h.Start}, buffer.Pos{Line: line, Col: h.End}
		b.SetCursor(buffer.Cursor{Pos: start, Anchor: end, HasSel: true, PreferredCol: b.DisplayCol(start)})
	} else {
		b.SetCursor(b.CursorAt(buffer.Pos{Line: line}))
		a.WS.Status = "The text changed since the search"
	}
	e.pinned = false
	e.ensureVisible()
}

// --- keys ---

func fsForwards(id string) bool {
	switch id {
	case "palette.go", "palette.commands", "app.quit":
		return true
	}
	return false
}

// fsKey handles one key while the overlay is open.
func (a *App) fsKey(ev api.KeyEvent) Action {
	fs := a.fsrch
	mods := ev.Mods
	if fs.rp.mode != fsResults {
		return a.fsModeKey(ev)
	}
	switch {
	case ev.Key == api.KeyEsc:
		fs.close()
	case ev.Key == api.KeyEnter && mods == 0:
		if fs.focusList {
			fs.open(fs.sel)
		} else {
			fs.run()
		}
	case ev.Key == api.KeyTab && mods == 0:
		fs.focusList = !fs.focusList && len(fs.rows) > 0
	case ev.Key == api.KeyDown && mods == 0:
		fs.focusList = len(fs.rows) > 0 || fs.focusList
		fs.move(1)
	case ev.Key == api.KeyUp && mods == 0:
		fs.focusList = len(fs.rows) > 0 || fs.focusList
		fs.move(-1)
	case ev.Key == api.KeyPgDn && mods == 0:
		fs.focusList = len(fs.rows) > 0 || fs.focusList
		fs.move(max(fs.page, 1))
	case ev.Key == api.KeyPgUp && mods == 0:
		fs.focusList = len(fs.rows) > 0 || fs.focusList
		fs.move(-max(fs.page, 1))
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "c":
		fs.toggleCase()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "w":
		fs.toggleWord()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "r":
		fs.toggleRegex()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "s":
		fs.cycleScope()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "p":
		fs.beginReplace()
	default:
		if id, ok := keyIndex[chordOf(ev)]; ok && fsForwards(id) {
			fs.close() // the palette (or quit) takes over; the results stay for Show Last Results
			return runEditorCommand(a.active(), id)
		}
		if !fs.focusList {
			fs.editQuery(ev)
		}
	}
	return ActionNone
}

func (fs *fileSearch) editQuery(ev api.KeyEvent) {
	if ev.Key == api.KeyEnter || ev.Key == api.KeyEsc || ev.Key == api.KeyTab {
		return
	}
	if fs.allSel {
		fs.allSel = false
		plain := ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0
		switch {
		case ev.Key == api.KeyRune && plain:
			fs.q.text, fs.q.pos = nil, 0 // typing replaces the selected text
		case ev.Key == api.KeyBackspace || ev.Key == api.KeyDelete:
			fs.q.text, fs.q.pos = nil, 0
			return
		}
	}
	fs.q.handleKey(ev)
}

// paste inserts pasted text (newlines dropped) into the query.
func (fs *fileSearch) paste(text string) {
	if fs.rp.mode != fsResults {
		fs.pasteReplace(text)
		return
	}
	if fs.focusList {
		return
	}
	if fs.allSel {
		fs.allSel = false
		fs.q.text, fs.q.pos = nil, 0
	}
	fs.q.insert(strings.NewReplacer("\r", "", "\n", "").Replace(text))
}

// optionChanged searches again when there are results to refresh.
func (fs *fileSearch) optionChanged() {
	if fs.ran {
		fs.run()
	}
}

func (fs *fileSearch) toggleCase() {
	if fs.opts.Case == search.Sensitive {
		fs.opts.Case = search.Smart
	} else {
		fs.opts.Case = search.Sensitive
	}
	fs.optionChanged()
}

func (fs *fileSearch) toggleWord() {
	fs.opts.WholeWord = !fs.opts.WholeWord
	fs.optionChanged()
}

func (fs *fileSearch) toggleRegex() {
	fs.opts.Regex = !fs.opts.Regex
	fs.optionChanged()
}

// cycleScope goes pool and folder, pool, folder, and around.
func (fs *fileSearch) cycleScope() {
	switch fs.scope {
	case app.ScopeBoth:
		fs.scope = app.ScopePool
	case app.ScopePool:
		fs.scope = app.ScopeFolder
	default:
		fs.scope = app.ScopeBoth
	}
	fs.optionChanged()
}

func scopeName(s app.SearchScope) string {
	switch s {
	case app.ScopePool:
		return "pool"
	case app.ScopeFolder:
		return "folder"
	}
	return "pool + folder"
}

// --- mouse ---

// fsMouse handles mouse events while the overlay is open: the wheel scrolls
// the list, a click on a row opens it, a click on a toggle flips it, a click
// on the query row focuses the field.
func (a *App) fsMouse(ev api.MouseEvent) Action {
	fs := a.fsrch
	// The overlay draws in the text rect's own coordinates (fsDraw), so its
	// hit areas are too: move the event there.
	ev.X -= a.focusRect().x
	ev.Y -= a.focusRect().y
	if fs.rp.mode != fsResults {
		return a.fsModeMouse(ev)
	}
	switch {
	case ev.Button == api.MouseWheelUp:
		fs.scroll(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		fs.scroll(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		for _, h := range fs.hits {
			if ev.Y == h.y && ev.X >= h.x0 && ev.X < h.x1 {
				h.act()
				return ActionNone
			}
		}
		if ev.Y == 0 {
			fs.focusList = false
			return ActionNone
		}
		if i := fs.top + ev.Y - fs.listY; ev.Y >= fs.listY && ev.Y < fs.listY+fs.page && i < len(fs.rows) {
			fs.open(i)
		}
	}
	return ActionNone
}

// scroll moves the view by n rows without moving the selection.
func (fs *fileSearch) scroll(n int) {
	fs.top = max(0, min(fs.top+n, len(fs.rows)-1))
	fs.pinned = true // until the selection moves
}

// --- drawing ---

// header returns the file row's text: scratch title and label, or the
// folder-relative path.
func fileRowText(f app.SearchFile) string {
	s := f.Source
	if s.Kind == app.SourceFile {
		return s.Rel
	}
	t := f.Title
	if s.Label != "" {
		t += "  #" + s.Label
	}
	if s.Conflict {
		t += "  [conflict copy]"
	}
	return t
}

// countText is the result count shown in the header.
func (fs *fileSearch) countText() string {
	switch {
	case fs.err != nil:
		return errText(fs.err)
	case !fs.ran:
		return "Enter searches"
	case fs.stale:
		return "results are from before the replace; Enter to search again"
	}
	n := len(fs.files)
	s := fmt.Sprintf("%d %s in %d %s", fs.matches, plural(fs.matches, "match", "matches"), n, plural(n, "file", "files"))
	if fs.matches == 0 && !fs.running {
		s = "No matches"
	}
	switch {
	case fs.running:
		s += "  searching…"
	case fs.sum.Truncated:
		s += "  results truncated"
	case fs.sum.Cancelled:
		s += "  stopped"
	}
	if fs.ran && !fs.running {
		if skipped := fs.sum.Binary + fs.sum.Large + fs.sum.Invalid; skipped > 0 {
			s += fmt.Sprintf("  (%d skipped)", skipped)
		}
	}
	if fs.ran && fs.queryRun != string(fs.q.text) {
		s += "  query changed: Enter searches again"
	}
	return s
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// fsDraw draws the overlay over the editor's text area (s is a view of that
// rect, w and h its size), above the status line.
func (a *App) fsDraw(s api.Screen, w, h int) {
	fs := a.fsrch
	top, bottom := 0, h-1 // rows [top, bottom) of the editor area belong to the overlay
	if fs == nil || bottom-top < 4 || w < 20 {
		return
	}
	fs.hits = fs.hits[:0]
	for y := top; y < bottom; y++ {
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", api.StyleDefault)
		}
	}
	if fs.rp.mode != fsResults {
		fs.drawMode(s, w, top, bottom)
		return
	}

	// Row 1: the query field and the toggles at the right.
	for x := 0; x < w; x++ {
		s.SetCell(x, top, " ", api.StyleDim)
	}
	label := " " + fs.q.label + " "
	x0 := putString(s, 0, top, label, w, api.StyleDim)
	maxW := fs.drawToggles(s, w, top)
	style := api.StyleDefault
	if fs.allSel {
		style = api.StyleReverse
	}
	cx := fs.q.drawText(s, x0, top, maxW, style)
	if fs.focusList {
		s.HideCursor() // the editor's cursor is under the overlay
	} else {
		s.ShowCursor(cx, top)
	}

	// Row 2: scope and counts.
	for x := 0; x < w; x++ {
		s.SetCell(x, top+1, " ", api.StyleDim)
	}
	scope := " Scope: " + scopeName(fs.scope) + " (Alt+S)  "
	sx := putString(s, 0, top+1, scope, w, api.StyleDim)
	fs.hits = append(fs.hits, fsHit{0, sx, top + 1, fs.cycleScope})
	putString(s, sx, top+1, fit(fs.countText(), w-sx-1, false), w, api.StyleDefault)

	fs.drawList(s, w, top, bottom)
}

// drawList draws the results below the two header rows.
func (fs *fileSearch) drawList(s api.Screen, w, top, bottom int) {
	fs.listY = top + 2
	fs.page = bottom - fs.listY
	if len(fs.rows) == 0 {
		msg := " Type a query and press Enter"
		if fs.ran && !fs.running && fs.err == nil {
			msg = " No matches in " + scopeName(fs.scope)
		}
		putString(s, 0, fs.listY, fit(msg, w, false), w, api.StyleDim)
		return
	}
	fs.top = max(0, min(fs.top, len(fs.rows)-1))
	if fs.sel >= 0 && !fs.pinned {
		lo := fs.sel
		if lo > 0 && fs.rows[lo-1].hit < 0 {
			lo-- // keep the file's header with its first line
		}
		if fs.top > lo {
			fs.top = lo
		}
		if fs.sel >= fs.top+fs.page {
			fs.top = fs.sel - fs.page + 1
		}
	}
	gw := max(len(strconv.Itoa(fs.maxLine)), 3)
	for i := 0; i < fs.page && fs.top+i < len(fs.rows); i++ {
		y := fs.listY + i
		r := fs.rows[fs.top+i]
		f := fs.files[r.file]
		if r.hit < 0 {
			putString(s, 1, y, fit(fileRowText(f), w-2, false), w, api.StyleTabActive)
			continue
		}
		sel := fs.top+i == fs.sel
		base := api.StyleDefault
		if sel {
			base = api.StyleReverse
			for x := 0; x < w; x++ {
				s.SetCell(x, y, " ", base)
			}
		}
		num := fmt.Sprintf("%*d ", gw, f.Hits[r.hit].Line+1)
		dim := api.StyleDim
		if sel {
			dim = api.StyleReverse // Dim cannot combine with Reverse
		}
		nx := putString(s, 2, y, num, w, dim)
		drawHitLine(s, 2+nx+1, y, w, f.Hits[r.hit:r.hit+r.n], base, sel)
	}
	if len(fs.rows) > fs.page { // position, as the picker's footer does
		pos := fmt.Sprintf(" %d/%d ", fs.sel+1, len(fs.rows))
		if fs.sel >= 0 {
			putString(s, w-displaywidth.String(pos), bottom-1, pos, w, api.StyleDim)
		}
	}
}

// drawToggles draws "Aa W .*" at the right end of row y, records their click
// areas and returns the column where the query field must stop.
func (fs *fileSearch) drawToggles(s api.Screen, w, y int) int {
	o := fs.opts
	toggles := []struct {
		label string
		on    bool
		act   func()
	}{{"Aa", o.Case == search.Sensitive, fs.toggleCase}, {"W", o.WholeWord, fs.toggleWord}, {".*", o.Regex, fs.toggleRegex}}
	tw := 0
	for _, t := range toggles {
		tw += displaywidth.String(t.label) + 1
	}
	if w-tw-2 < 16 {
		return w
	}
	x := w - tw - 1
	for _, t := range toggles {
		style := api.StyleDim
		if t.on {
			style = api.StyleReverse
		}
		n := putString(s, x, y, t.label, w, style)
		fs.hits = append(fs.hits, fsHit{x, x + n, y, t.act})
		x += n + 1
	}
	return w - tw - 2
}

// drawHitLine draws one result line starting at column x: the leading
// whitespace dropped and the text scrolled so the first match shows, with
// every match on the line highlighted. A text cut on the left starts with "…".
func drawHitLine(s api.Screen, x, y, w int, hits []app.SearchHit, base api.Style, selected bool) {
	first := hits[0]
	text := strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' ' // tabs and control characters: one cell, same byte length
		}
		return r
	}, first.Text)
	room := w - x - 1
	if room < 4 {
		return
	}
	lead := len(text) - len(strings.TrimLeft(text, " ")) // skip indentation
	ms := min(max(first.Start-first.Off, 0), len(text))
	me := min(max(first.End-first.Off, ms), len(text))
	from := min(lead, ms)
	if displaywidth.String(text[from:me]) > room-1 {
		// The match does not fit from the start: keep ~10 cells of context
		// before it and cut the rest on the left.
		from = ms
		for ctx := 0; from > lead && ctx < 10; {
			_, n := utf8.DecodeLastRuneInString(text[:from])
			ctx += displaywidth.String(text[from-n : from])
			from -= n
		}
	}
	cx := x
	if from > lead {
		cx += putString(s, cx, y, "…", w, base)
	}
	it := graphemes.FromString(text[from:])
	off := from
	for it.Next() {
		g := it.Value()
		cw := displaywidth.String(g)
		if cx+cw > w-1 {
			break
		}
		st := base
		for _, h := range hits {
			if off >= h.Start-h.Off && off < h.End-h.Off {
				st = api.StyleMatch
				if selected {
					st = api.StyleMatchCurrent
				}
				break
			}
		}
		if cw > 0 {
			s.SetCell(cx, y, g, st)
		}
		cx += cw
		off += len(g)
	}
}

// --- commands ---

func fileSearchCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"search.files", "Search: In Pool and Folder…", on((*App).openFileSearch)},
		{"search.last", "Search: Show Last Results", on((*App).showLastSearch)},
		{"search.replace-files", "Search: Replace in Results…", on((*App).replaceInResults)},
	}
}
