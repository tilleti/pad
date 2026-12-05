package ui

import (
	"fmt"
	"sort"
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/term/api"
)

// The find bar (P2-4, P2-11): one line above the status bar, or two with a
// replace field. It searches the active buffer incrementally, colours every
// match and selects the current one. The matching itself lives in
// internal/search; this file is the widget.

// findState is what the App remembers between uses of the bar: the options
// and the last query and replacement last for the session (per App, not per
// tab), bar is non-nil while the bar is open.
type findState struct {
	bar   *findBar
	opts  search.Options
	query string
	repl  string
}

type findField int

const (
	fieldFind findField = iota
	fieldReplace
)

// findBar is the open bar. Its two text fields are prompts, so they edit like
// every other line in PAD (cursor movement, word keys, ...); the bar only
// adds the keys of its own.
type findBar struct {
	a        *App
	ed       *Editor
	fields   [2]*prompt // indexed by findField
	allSel   [2]bool    // the field's text is "selected": typing replaces it
	focus    findField
	showRepl bool
	origin   buffer.Pos // where the search started; incremental typing jumps from here

	matcher *search.Matcher // nil when the query is empty or invalid
	err     error           // why the query did not compile
	hl      highlights      // the matches, in order, and which one is current
	ver     uint64          // buffer version the matches were computed for
}

// highlights are the matches the editor colours.
type highlights struct {
	matches []search.Match
	cur     int // index of the current match, -1 for none
}

// lineHL is the part of highlights that falls on one line.
type lineHL struct {
	ms        []search.Match
	base, cur int // base: index of ms[0] in the full list
}

// forLine returns the matches on a line. Matches are sorted, so this is a
// binary search; it is cheap enough to call for every drawn row. A nil
// *highlights (no bar open) has none.
func (h *highlights) forLine(line int) lineHL {
	if h == nil || len(h.matches) == 0 {
		return lineHL{}
	}
	i := sort.Search(len(h.matches), func(i int) bool { return h.matches[i].Line >= line })
	j := i
	for j < len(h.matches) && h.matches[j].Line == line {
		j++
	}
	return lineHL{ms: h.matches[i:j], base: i, cur: h.cur}
}

// at is the style of the cluster starting at byte offset off in the line.
func (l lineHL) at(off int) api.Style {
	for k, m := range l.ms {
		if off >= m.Start && off < m.End {
			if l.base+k == l.cur {
				return api.StyleMatchCurrent
			}
			return api.StyleMatch
		}
	}
	return api.StyleDefault
}

// --- opening and closing ---

// openFind opens the bar (with the replace field when replace is true). When
// it is already open it only moves focus: to the replace field for Ctrl+R, to
// the find field for Ctrl+F.
func (a *App) openFind(replace bool) {
	if b := a.find.bar; b != nil && b.ed == a.active() {
		if replace {
			b.showRepl, b.focus = true, fieldReplace
		} else {
			b.focus = fieldFind
		}
		return
	}
	ed := a.active()
	b := &findBar{a: a, ed: ed, showRepl: replace}
	query := a.find.query
	cur := ed.Buf.Cursor()
	b.origin = cur.Pos
	if from, to, ok := cur.Selection(); ok {
		b.origin = from
		if from.Line == to.Line {
			query = ed.Buf.Text(from, to) // a selection inside one line becomes the query
		}
	}
	b.fields[fieldFind] = newPrompt("Find:", query, false, nil)
	b.fields[fieldReplace] = newPrompt("Replace:", a.find.repl, false, nil)
	b.allSel = [2]bool{query != "", a.find.repl != ""}
	a.find.query = query
	a.find.bar = b
	ed.hl = &b.hl
	b.rebuild()
	b.jump()
}

// closeFind closes the bar and clears the highlights. With keepMatch the
// current match stays selected (Esc); a tab switch closes without touching
// the selection.
func (a *App) closeFind(keepMatch bool) {
	b := a.find.bar
	if b == nil {
		return
	}
	if keepMatch {
		b.refresh()
		b.selectCurrent()
	}
	b.ed.hl, b.ed.reserve = nil, 0
	a.find.bar = nil
}

// findSync closes the bar when the active tab is no longer its tab.
func (a *App) findSync() {
	if b := a.find.bar; b != nil && b.ed != a.active() {
		a.closeFind(false)
	}
}

// findPrepare readies the active editor for a frame: it reserves the rows
// the bar draws on and hands over the matches. h is the editor area's height.
func (a *App) findPrepare(e *Editor, h int) { // h: the editor area's height
	b := a.find.bar
	if b == nil || b.ed != e {
		e.hl, e.reserve = nil, 0
		return
	}
	b.refresh()
	e.hl = &b.hl
	e.reserve = b.rows()
	if h-1-e.reserve < 1 { // no room: the text area wins
		e.reserve = 0
	}
}

func (b *findBar) rows() int {
	if b.showRepl {
		return 2
	}
	return 1
}

// --- matching ---

// rebuild compiles the query and finds every match. It does not move the
// cursor.
func (b *findBar) rebuild() {
	b.matcher, b.err = search.Compile(string(b.fields[fieldFind].text), b.a.find.opts)
	if b.err != nil {
		b.matcher = nil
	}
	b.rescan()
}

// rescan finds every match with the current matcher.
func (b *findBar) rescan() {
	buf := b.ed.Buf
	b.ver = buf.Version()
	b.hl.matches, b.hl.cur = nil, -1
	if b.matcher == nil {
		return
	}
	lines := make([]string, buf.LineCount())
	for i := range lines {
		lines[i] = buf.Line(i)
	}
	b.hl.matches = search.FindAll(b.matcher, lines, 0)
	if len(b.hl.matches) > 0 {
		from := buf.Cursor().Pos
		if f, _, ok := buf.Cursor().Selection(); ok {
			from = f
		}
		b.hl.cur = search.Next(b.hl.matches, from.Line, from.Col)
	}
}

// refresh recomputes the matches if the buffer changed since (an undo, a
// replace, an edit with the mouse); it is a cheap comparison otherwise.
func (b *findBar) refresh() {
	if b.ver != b.ed.Buf.Version() {
		b.rescan()
	}
}

// jump selects the first match at or after where the search started.
func (b *findBar) jump() {
	if len(b.hl.matches) == 0 {
		b.hl.cur = -1
		return
	}
	b.hl.cur = search.Next(b.hl.matches, b.origin.Line, b.origin.Col)
	b.selectCurrent()
}

// step moves to the next (dir 1) or previous (dir -1) match, wrapping.
func (b *findBar) step(dir int) {
	b.refresh()
	n := len(b.hl.matches)
	if n == 0 {
		return
	}
	if b.hl.cur < 0 {
		b.hl.cur = 0
	} else {
		b.hl.cur = (b.hl.cur + dir + n) % n
	}
	b.selectCurrent()
	b.origin = b.matchStart()
}

func (b *findBar) matchStart() buffer.Pos {
	m := b.hl.matches[b.hl.cur]
	return buffer.Pos{Line: m.Line, Col: m.Start}
}

// selectCurrent selects the current match in the buffer and scrolls to it.
// The cursor goes to the match's start (the anchor at its end), so the view
// always shows where the match begins, however far the line scrolls.
func (b *findBar) selectCurrent() {
	if b.hl.cur < 0 || b.hl.cur >= len(b.hl.matches) {
		return
	}
	m := b.hl.matches[b.hl.cur]
	start := buffer.Pos{Line: m.Line, Col: m.Start}
	buf := b.ed.Buf
	buf.SetCursor(buffer.Cursor{
		Pos: start, Anchor: buffer.Pos{Line: m.Line, Col: m.End}, HasSel: true,
		PreferredCol: buf.DisplayCol(start),
	})
	b.ed.pinned = false
}

// --- replacing ---

// replaceCurrent replaces the current match and moves on to the next.
func (b *findBar) replaceCurrent() {
	b.refresh()
	buf := b.ed.Buf
	if buf.ReadOnly() {
		b.a.WS.Status = "Read-only: cannot replace"
		return
	}
	if b.hl.cur < 0 || b.hl.cur >= len(b.hl.matches) {
		return
	}
	m := b.hl.matches[b.hl.cur]
	text := b.matcher.Replace(buf.Line(m.Line), m, string(b.fields[fieldReplace].text))
	buf.ReplaceRanges([]buffer.Replacement{{
		From: buffer.Pos{Line: m.Line, Col: m.Start},
		To:   buffer.Pos{Line: m.Line, Col: m.End},
		Text: text,
	}})
	after := buffer.Pos{Line: m.Line, Col: m.Start + len(text)}
	b.origin = after
	b.rescan()
	if len(b.hl.matches) == 0 {
		buf.SetCursor(buf.CursorAt(after))
		return
	}
	// Next, from the end of what was just written, so a replacement that
	// contains the query is not replaced again.
	b.hl.cur = search.Next(b.hl.matches, after.Line, after.Col)
	b.selectCurrent()
	b.origin = b.matchStart()
}

// replaceAll replaces every match as one undo step.
func (b *findBar) replaceAll() {
	b.refresh()
	buf := b.ed.Buf
	if buf.ReadOnly() {
		b.a.WS.Status = "Read-only: cannot replace"
		return
	}
	if b.matcher == nil || len(b.hl.matches) == 0 {
		b.a.WS.Status = "No matches"
		return
	}
	lines := make([]string, buf.LineCount())
	for i := range lines {
		lines[i] = buf.Line(i)
	}
	edits := search.PlanReplace(b.matcher, lines, string(b.fields[fieldReplace].text))
	rs := make([]buffer.Replacement, len(edits))
	for i, e := range edits {
		rs[i] = buffer.Replacement{
			From: buffer.Pos{Line: e.Line, Col: e.Start},
			To:   buffer.Pos{Line: e.Line, Col: e.End},
			Text: e.New,
		}
	}
	n := buf.ReplaceRanges(rs)
	b.a.WS.Status = fmt.Sprintf("Replaced %d", n)
	b.rescan()
}

// --- keys ---

// findForwards lists the commands the bar passes on to the editor, so undo,
// save and the palette work while it is open.
func findForwards(id string) bool {
	switch id {
	case "edit.undo", "edit.redo", "file.save", "palette.go", "palette.commands", "app.quit":
		return true
	}
	return strings.HasPrefix(id, "tab.goto-")
}

// runEditorCommand is Editor.run reached through a variable: the registry
// builds the find commands, which reach this code, which would otherwise
// refer back to the registry (an initialization cycle, as with listCommands).
var runEditorCommand func(*Editor, string) Action

func init() {
	runEditorCommand = func(e *Editor, id string) Action { e.run(id); return e.action() }
}

// findKey handles one key while the bar is open.
func (a *App) findKey(ev api.KeyEvent) Action {
	b := a.find.bar
	mods := ev.Mods
	switch {
	case ev.Key == api.KeyEsc:
		a.closeFind(true)
	case ev.Key == api.KeyEnter && mods == 0:
		if b.focus == fieldReplace {
			b.replaceCurrent()
		} else {
			b.step(1)
		}
	case ev.Key == api.KeyDown && mods == 0:
		b.step(1)
	case ev.Key == api.KeyUp && mods == 0:
		b.step(-1)
	case ev.Key == api.KeyTab && mods == 0:
		if b.showRepl {
			b.focus = 1 - b.focus
		}
	case ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "f":
		a.openFind(false)
	case ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "r":
		a.openFind(true)
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "c":
		a.toggleFindCase()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "w":
		a.toggleFindWord()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "r":
		a.toggleFindRegex()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "a":
		b.replaceAll()
	default:
		if id, ok := keyIndex[chordOf(ev)]; ok && findForwards(id) {
			return runEditorCommand(b.ed, id)
		}
		b.editField(ev)
	}
	return ActionNone
}

// editField sends a key to the focused text field.
func (b *findBar) editField(ev api.KeyEvent) {
	if ev.Key == api.KeyEnter || ev.Key == api.KeyEsc || ev.Key == api.KeyTab {
		return // those belong to the bar, not to the line editor
	}
	f := b.fields[b.focus]
	old := string(f.text)
	if b.allSel[b.focus] {
		b.allSel[b.focus] = false
		plain := ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0
		switch {
		case ev.Key == api.KeyRune && plain:
			f.text, f.pos = nil, 0 // typing replaces the selected text
		case ev.Key == api.KeyBackspace || ev.Key == api.KeyDelete:
			f.text, f.pos = nil, 0
			b.fieldChanged(old)
			return
		}
	}
	f.handleKey(ev)
	b.fieldChanged(old)
}

// paste inserts pasted text (newlines dropped) into the focused field.
func (b *findBar) paste(text string) {
	f := b.fields[b.focus]
	old := string(f.text)
	if b.allSel[b.focus] {
		b.allSel[b.focus] = false
		f.text, f.pos = nil, 0
	}
	f.insert(strings.NewReplacer("\r", "", "\n", "").Replace(text))
	b.fieldChanged(old)
}

// fieldChanged remembers the texts and, if the query changed, searches again.
func (b *findBar) fieldChanged(oldText string) {
	f := b.fields[b.focus]
	if string(f.text) == oldText {
		return
	}
	if b.focus == fieldFind {
		b.a.find.query = string(f.text)
		b.rebuild()
		b.jump()
	} else {
		b.a.find.repl = string(f.text)
	}
}

// --- options ---

// findOptionChanged runs after an option toggle: it searches again, or
// reports the new setting when the bar is closed.
func (a *App) findOptionChanged(status string) {
	if b := a.find.bar; b != nil {
		b.rebuild()
		b.origin = b.ed.Buf.Cursor().Pos
		if f, _, ok := b.ed.Buf.Cursor().Selection(); ok {
			b.origin = f
		}
		b.jump()
		return
	}
	a.WS.Status = status
}

func (a *App) toggleFindCase() {
	if a.find.opts.Case == search.Sensitive {
		a.find.opts.Case = search.Smart
		a.findOptionChanged("Search: smart case")
		return
	}
	a.find.opts.Case = search.Sensitive
	a.findOptionChanged("Search: case sensitive")
}

func (a *App) toggleFindWord() {
	a.find.opts.WholeWord = !a.find.opts.WholeWord
	a.findOptionChanged("Search: whole word " + onOff(a.find.opts.WholeWord))
}

func (a *App) toggleFindRegex() {
	a.find.opts.Regex = !a.find.opts.Regex
	a.findOptionChanged("Search: regex " + onOff(a.find.opts.Regex))
}

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// --- commands ---

// findStep is Find Next / Find Previous: with the bar open it steps there;
// closed, it searches for the remembered query and selects the match.
func (a *App) findStep(dir int) {
	if b := a.find.bar; b != nil {
		b.step(dir)
		return
	}
	if a.find.query == "" {
		a.openFind(false)
		return
	}
	m, err := search.Compile(a.find.query, a.find.opts)
	if err != nil {
		a.WS.Status = "Search: " + errText(err)
		return
	}
	ed := a.active()
	buf := ed.Buf
	lines := make([]string, buf.LineCount())
	for i := range lines {
		lines[i] = buf.Line(i)
	}
	matches := search.FindAll(m, lines, 0)
	if len(matches) == 0 {
		a.WS.Status = "No results"
		return
	}
	cur := buf.Cursor()
	from, to := cur.Pos, cur.Pos
	if f, t, ok := cur.Selection(); ok {
		from, to = f, t
	}
	i := search.Next(matches, to.Line, to.Col)
	if dir < 0 {
		i = search.Prev(matches, from.Line, from.Col)
	}
	h := highlights{matches: matches, cur: i}
	(&findBar{a: a, ed: ed, hl: h}).selectCurrent()
	a.WS.Status = fmt.Sprintf("%d of %d", i+1, len(matches))
}

// findReplaceAll is Search: Replace All: with the bar open it replaces; closed
// it opens the replace field first, since there is no replacement yet.
func (a *App) findReplaceAll() {
	if b := a.find.bar; b != nil {
		b.replaceAll()
		return
	}
	a.openFind(true)
}

func findCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"search.find", "Search: Find…", on(func(a *App) { a.openFind(false) })},
		{"search.replace", "Search: Replace…", on(func(a *App) { a.openFind(true) })},
		{"search.next", "Search: Find Next", on(func(a *App) { a.findStep(1) })},
		{"search.prev", "Search: Find Previous", on(func(a *App) { a.findStep(-1) })},
		{"search.replace-all", "Search: Replace All", on((*App).findReplaceAll)},
		{"search.case", "Search: Toggle Case Sensitive", on((*App).toggleFindCase)},
		{"search.word", "Search: Toggle Whole Word", on((*App).toggleFindWord)},
		{"search.regex", "Search: Toggle Regex", on((*App).toggleFindRegex)},
	}
}

// --- drawing ---

// errText shortens a regexp error for the bar.
func errText(err error) string {
	return strings.TrimPrefix(err.Error(), "error parsing regexp: ")
}

// count is the text before the toggles: "3 of 17", "No results", the regex
// error, or nothing for an empty query.
func (b *findBar) count() string {
	switch {
	case b.err != nil:
		return errText(b.err)
	case len(b.fields[fieldFind].text) == 0:
		return ""
	case len(b.hl.matches) == 0:
		return "No results"
	}
	return fmt.Sprintf("%d of %d", b.hl.cur+1, len(b.hl.matches))
}

// findDraw draws the bar on the rows above the status line (the last row).
func (a *App) findDraw(s api.Screen, w, h int) {
	b := a.find.bar
	if b == nil || b.ed.reserve == 0 {
		return
	}
	y := h - 1 - b.ed.reserve
	labelW := displaywidth.String(" Find: ")
	if b.showRepl {
		labelW = displaywidth.String(" Replace: ")
	}
	for r := 0; r < b.ed.reserve; r++ {
		field := findField(r)
		for x := 0; x < w; x++ {
			s.SetCell(x, y+r, " ", api.StyleDim)
		}
		label := " " + b.fields[field].label + " "
		x0 := putString(s, 0, y+r, label+strings.Repeat(" ", max(labelW-displaywidth.String(label), 0)), w, api.StyleDim)
		maxW := w
		if field == fieldFind {
			maxW = b.drawInfo(s, w, y+r)
		}
		style := api.StyleDefault
		if b.allSel[field] {
			style = api.StyleReverse
		}
		cx := b.fields[field].drawText(s, x0, y+r, maxW, style)
		if field == b.focus {
			s.ShowCursor(cx, y+r)
		}
	}
}

// drawInfo draws "3 of 17  Aa W .*" at the right end of row y and returns the
// column where the field must stop. The toggles are highlighted when on.
func (b *findBar) drawInfo(s api.Screen, w, y int) int {
	o := b.a.find.opts
	toggles := []struct {
		label string
		on    bool
	}{{"Aa", o.Case == search.Sensitive}, {"W", o.WholeWord}, {".*", o.Regex}}
	tw := 0
	for _, t := range toggles {
		tw += displaywidth.String(t.label) + 1
	}
	count := b.count()
	cw := min(displaywidth.String(count), max(w/2, 10))
	total := cw + 2 + tw
	if w-total < 14 { // too narrow for a useful field: drop the info
		return w
	}
	x := w - total
	putString(s, x, y, count, x+cw, api.StyleDefault)
	x += cw + 2
	for _, t := range toggles {
		style := api.StyleDim
		if t.on {
			style = api.StyleReverse
		}
		x += putString(s, x, y, t.label, w, style) + 1
	}
	return w - total - 1
}
