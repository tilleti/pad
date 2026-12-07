package ui

import (
	"sort"
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// The ≡ dropdown menu (D-62, P2-8). It is built from the command registry:
// a command's category comes from its title prefix ("Edit: Undo" is in Edit),
// so a new command appears without any menu code. Within a category a curated
// list (menuOrder) comes first, then the rest alphabetically.
//
// Choices:
//   - Terminals report only press and drag (no hover), so a category opens
//     when you arrow onto it (Up/Down after the menu is open), click it, or
//     press Right/Enter. Right/Enter and a click also move the focus into the
//     submenu; Left or Esc moves it back; Left on the top level closes the
//     preview; Esc on the top level closes the menu.
//   - The dropdown sits at the right edge, so submenus open to its left.
//   - Quiet commands (D-59) are left out. Prefixes without a category here
//     (Cursor, Menu, anything new) stay out of the menu but are always in the
//     palette, so "All Commands…" reaches everything (invariant 6).
//   - Narrower than minMenuWidth or shorter than minMenuHeight, the menu opens
//     the palette in command mode instead.

const (
	minMenuWidth  = 30
	minMenuHeight = 8
	allCommands   = "All Commands…"
)

// menuCategories is the display order of the categories.
var menuCategories = []string{"File", "Edit", "Selection", "View", "Search", "Language", "Scratch", "Tabs"}

// menuPrefix maps a title prefix to its category. "PAD" holds Quit and Reveal
// Pool Folder, which belong under File; the Palette and (later) find and
// go-anywhere commands are searching, so they go under Search.
var menuPrefix = map[string]string{
	"File": "File", "PAD": "File", "Settings": "File",
	"Edit":   "Edit",
	"Select": "Selection",
	"View":   "View",
	"Search": "Search", "Find": "Search", "Go Anywhere": "Search", "Palette": "Search",
	"LSP":      "Language",
	"Problems": "Language",
	"Scratch":  "Scratch",
	"Tab":      "Tabs",
	"Code":     "Language",
	"Spelling": "Language",
}

// menuOrder lists command IDs in the order they lead their submenu.
var menuOrder = []string{
	"file.open", "file.save", "file.save-as", "file.autosave", "file.restore-version", "file.revert-opened", "file.reload", "file.keep-mine", "file.delete", "app.reveal-pool", "settings.open", "app.quit",
	"edit.undo", "edit.redo", "edit.cut", "edit.copy", "edit.paste",
	"select.all", "select.line",
	"view.wrap", "view.syntax", "view.mouse", "view.tabs-top", "view.tabs-left", "view.tabs-right",
	"view.split-right", "view.split-down", "view.close-pane", "view.focus-next", "view.focus-prev",
	"palette.go",
	"scratch.set-label", "scratch.pin", "scratch.set-language", "scratch.delete",
	"code.complete", "code.hover", "code.definition", "code.back", "code.forward",
	"lsp.servers", "lsp.restart", "lsp.toggle",
	"problems.show", "problems.next", "problems.prev",
	"spell.suggest", "spell.add", "spell.ignore",
	"tab.new", "tab.close", "tab.next", "tab.prev",
}

// menuItem is one command in a submenu.
type menuItem struct {
	ID, Title, Hint string
}

// menuCat is a category and its commands.
type menuCat struct {
	Name  string
	Items []menuItem
}

// buildMenu groups cmds into categories, leaving out quiet commands (and
// categories that end up empty).
func buildMenu(cmds []Command, quiet func(id string) bool, hint func(id string) string) []menuCat {
	rank := map[string]int{}
	for i, id := range menuOrder {
		rank[id] = i
	}
	byCat := map[string][]menuItem{}
	for _, c := range cmds {
		prefix, title, ok := strings.Cut(c.Title, ": ")
		cat := menuPrefix[prefix]
		if !ok || cat == "" || quiet(c.ID) {
			continue
		}
		byCat[cat] = append(byCat[cat], menuItem{ID: c.ID, Title: title, Hint: hint(c.ID)})
	}
	var out []menuCat
	for _, name := range menuCategories {
		items := byCat[name]
		if len(items) == 0 {
			continue
		}
		sort.SliceStable(items, func(i, j int) bool {
			ri, iok := rank[items[i].ID]
			rj, jok := rank[items[j].ID]
			switch {
			case iok && jok:
				return ri < rj
			case iok != jok:
				return iok // curated first
			}
			return items[i].Title < items[j].Title
		})
		out = append(out, menuCat{name, items})
	}
	return out
}

// menuEntry is one row of a list: a command, a category, the separator or
// "All Commands…".
type menuEntry struct {
	label, hint, id string
	sep, all        bool
}

// menuList is a scrolling list drawn in a box. x, y, w, rows are where it was
// last drawn (the box including its border); the mouse uses them.
type menuList struct {
	entries       []menuEntry
	sel, top      int
	x, y, w, rows int
}

// selectable reports whether row i can be highlighted.
func (l *menuList) selectable(i int) bool { return i >= 0 && i < len(l.entries) && !l.entries[i].sep }

// step moves the highlight by d rows (+1, -1, or 0 to settle on a selectable
// row), skipping separators and wrapping around.
func (l *menuList) step(d int) {
	n := len(l.entries)
	if d == 0 && l.selectable(l.sel) {
		l.reveal()
		return
	}
	if d == 0 {
		d = 1
	}
	for k := 0; k < n; k++ {
		l.sel = (l.sel + d + n) % n
		if l.selectable(l.sel) {
			break
		}
	}
	l.reveal()
}

// jump highlights the next row after the current one whose label starts with
// r (case-insensitive), wrapping, and reports whether one was found.
func (l *menuList) jump(r string) bool {
	n := len(l.entries)
	if r == "" {
		return false
	}
	for k := 1; k <= n; k++ {
		i := (l.sel + k) % n
		if l.selectable(i) && strings.HasPrefix(strings.ToLower(l.entries[i].label), strings.ToLower(r)) {
			l.sel = i
			l.reveal()
			return true
		}
	}
	return false
}

// reveal scrolls so the highlighted row is visible.
func (l *menuList) reveal() {
	rows := l.rows
	if rows <= 0 {
		rows = len(l.entries)
	}
	if l.sel < l.top {
		l.top = l.sel
	}
	if l.sel >= l.top+rows {
		l.top = l.sel - rows + 1
	}
}

// scroll moves the view by n rows (the wheel); the highlight stays.
func (l *menuList) scroll(n int) {
	l.top = max(0, min(l.top+n, len(l.entries)-max(l.rows, 1)))
}

// clamp keeps the scroll offset in range after a resize.
func (l *menuList) clamp() {
	l.top = max(0, min(l.top, len(l.entries)-l.rows))
}

// contains reports whether cell (x, y) is inside the list's box.
func (l *menuList) contains(x, y int) bool {
	return l.w > 0 && x >= l.x && x < l.x+l.w && y >= l.y && y < l.y+l.rows+2
}

// rowAt returns the entry index under (x, y), or -1 (border or empty).
func (l *menuList) rowAt(x, y int) int {
	if !l.contains(x, y) || x == l.x || x == l.x+l.w-1 {
		return -1
	}
	i := l.top + y - l.y - 1
	if y <= l.y || y > l.y+l.rows || i < 0 || i >= len(l.entries) {
		return -1
	}
	return i
}

// menu is the open dropdown.
type menu struct {
	cats    []menuCat
	topL    menuList // categories, a separator, All Commands…
	subL    menuList // the open category's commands
	subCat  int      // index into cats of the submenu being shown
	subOpen bool     // the submenu is drawn
	inSub   bool     // keys go to the submenu
}

func newMenu(cats []menuCat) *menu {
	m := &menu{cats: cats}
	for _, c := range cats {
		m.topL.entries = append(m.topL.entries, menuEntry{label: c.Name})
	}
	m.topL.entries = append(m.topL.entries, menuEntry{sep: true}, menuEntry{label: allCommands, all: true})
	return m
}

// openSub shows category i's submenu with nothing highlighted yet.
func (m *menu) openSub(i int) {
	m.topL.sel = i
	m.topL.reveal()
	if m.subOpen && m.subCat == i {
		return
	}
	m.subOpen, m.subCat = true, i
	m.subL = menuList{}
	for _, it := range m.cats[i].Items {
		m.subL.entries = append(m.subL.entries, menuEntry{label: it.Title, hint: it.Hint, id: it.ID})
	}
}

// focusSub moves the keys into the submenu, on its first row.
func (m *menu) focusSub() {
	m.inSub = true
	m.subL.sel, m.subL.top = 0, 0
}

// onCategory reports whether the top highlight is a category (not All Commands…).
func (m *menu) onCategory() bool { return m.topL.sel < len(m.cats) }

// topMoved opens the submenu of the category now highlighted, or closes the
// preview when the highlight is on All Commands….
func (m *menu) topMoved() {
	if m.onCategory() {
		m.openSub(m.topL.sel)
	} else {
		m.subOpen = false
	}
}

// menuResult is what a key or click asks the App to do.
type menuResult struct {
	close bool
	cmd   string // command ID to run after closing; "" for none
	all   bool   // open the palette in command mode after closing
}

// key handles one key event.
func (m *menu) key(ev api.KeyEvent) menuResult {
	if ev.Mods&(api.ModCtrl|api.ModAlt) != 0 {
		return menuResult{}
	}
	l := &m.topL
	if m.inSub {
		l = &m.subL
	}
	switch ev.Key {
	case api.KeyEsc:
		if m.inSub {
			m.inSub = false
			return menuResult{}
		}
		return menuResult{close: true}
	case api.KeyF10:
		return menuResult{close: true}
	case api.KeyUp, api.KeyDown:
		d := 1
		if ev.Key == api.KeyUp {
			d = -1
		}
		l.step(d)
		if !m.inSub {
			m.topMoved()
		}
	case api.KeyHome, api.KeyEnd:
		l.sel = 0
		if ev.Key == api.KeyEnd {
			l.sel = len(l.entries) - 1
		}
		l.step(0)
		if !m.inSub {
			m.topMoved()
		}
	case api.KeyLeft:
		if m.inSub {
			m.inSub = false
		} else {
			m.subOpen = false
		}
	case api.KeyRight:
		if !m.inSub && m.onCategory() {
			m.openSub(m.topL.sel)
			m.focusSub()
		}
	case api.KeyEnter:
		return m.activate()
	case api.KeyRune:
		if l.jump(ev.Text) && !m.inSub {
			m.topMoved()
		}
	}
	return menuResult{}
}

// activate runs or opens the highlighted row.
func (m *menu) activate() menuResult {
	if m.inSub {
		if m.subL.selectable(m.subL.sel) {
			return menuResult{close: true, cmd: m.subL.entries[m.subL.sel].id}
		}
		return menuResult{}
	}
	if m.onCategory() {
		m.openSub(m.topL.sel)
		m.focusSub()
		return menuResult{}
	}
	return menuResult{close: true, all: true}
}

// click handles a left press at (x, y).
func (m *menu) click(x, y int) menuResult {
	if m.subOpen {
		if i := m.subL.rowAt(x, y); i >= 0 {
			return menuResult{close: true, cmd: m.subL.entries[i].id}
		}
		if m.subL.contains(x, y) {
			return menuResult{}
		}
	}
	if m.topL.contains(x, y) {
		i := m.topL.rowAt(x, y)
		switch {
		case i < 0 || !m.topL.selectable(i):
		case i < len(m.cats):
			m.openSub(i)
			m.focusSub()
		default:
			return menuResult{close: true, all: true}
		}
		return menuResult{}
	}
	return menuResult{close: true}
}

// wheel scrolls whichever list is under the pointer.
func (m *menu) wheel(x, y, n int) {
	switch {
	case m.subOpen && m.subL.contains(x, y):
		m.subL.scroll(n)
	case m.topL.contains(x, y):
		m.topL.scroll(n)
	}
}

// --- drawing ---

func textW(s string) int { return displaywidth.String(s) }

// draw lays out and renders the dropdown with its top border on row y0, at
// the right edge, and the open submenu to its left.
func (m *menu) draw(s api.Screen, y0 int, side string, edge int) {
	w, h := s.Size()
	lw := 0
	for _, e := range m.topL.entries {
		lw = max(lw, textW(e.label))
	}
	m.topL.w = lw + 6 // border, pad, label, gap, "›", pad, border
	// The dropdown hangs from the screen's right edge (tabs on top), from the
	// right of a left side list, or ends at the left of a right one.
	m.topL.x = edge - m.topL.w
	if side == app.TabsLeft {
		m.topL.x = edge
	}
	m.topL.y = y0
	m.topL.rows = max(1, min(len(m.topL.entries), h-y0-2))
	m.topL.clamp()
	m.topL.drawBox(s, func(e menuEntry) string {
		if e.sep || e.all {
			return ""
		}
		return "›"
	}, !m.inSub, m.inSub)

	if !m.subOpen {
		m.subL.w = 0
		return
	}
	iw := 0
	for _, e := range m.subL.entries {
		cw := textW(e.label)
		if e.hint != "" {
			cw += 2 + textW(e.hint)
		}
		iw = max(iw, cw)
	}
	if side == app.TabsLeft { // submenus open to the right of the dropdown
		m.subL.w = min(max(iw+4, 14), w-m.topL.x-m.topL.w)
		m.subL.x = m.topL.x + m.topL.w
	} else {
		m.subL.w = min(max(iw+4, 14), m.topL.x) // border and a space of padding each side
		m.subL.x = m.topL.x - m.subL.w
	}
	// Level with its category, shifted up when it would run off the bottom.
	y := m.topL.y + 1 + m.subCat - m.topL.top
	rows := min(len(m.subL.entries), h-y0-2)
	if y+rows+2 > h {
		y = max(y0, h-rows-2)
	}
	m.subL.y = y
	m.subL.rows = max(1, min(rows, h-y-2))
	m.subL.clamp()
	m.subL.drawBox(s, func(e menuEntry) string { return e.hint }, m.inSub, !m.inSub)
}

// drawBox renders the list in a bordered box; right gives each row's
// right-aligned text. The highlighted row is Reverse when the list has the
// keys, and a grey block (the open path) when dimSel.
func (l *menuList) drawBox(s api.Screen, right func(menuEntry) string, focused, dimSel bool) {
	x0, y0, bw := l.x, l.y, l.w
	horiz := func(y int, left, rt string) {
		s.SetCell(x0, y, left, api.StyleDefault)
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, "─", api.StyleDefault)
		}
		s.SetCell(x0+bw-1, y, rt, api.StyleDefault)
	}
	horiz(y0, "┌", "┐")
	horiz(y0+l.rows+1, "└", "┘")
	if l.top > 0 {
		s.SetCell(x0+bw-2, y0, "▲", api.StyleDefault)
	}
	if l.top+l.rows < len(l.entries) {
		s.SetCell(x0+bw-2, y0+l.rows+1, "▼", api.StyleDefault)
	}
	for r := 0; r < l.rows; r++ {
		y := y0 + 1 + r
		i := l.top + r
		var e menuEntry
		if i < len(l.entries) {
			e = l.entries[i]
		}
		if e.sep {
			horiz(y, "├", "┤")
			continue
		}
		st := api.StyleDefault
		if i == l.sel && l.selectable(i) {
			switch {
			case focused:
				st = api.StyleReverse
			case dimSel:
				st = api.StyleTab
			}
		}
		s.SetCell(x0, y, "│", api.StyleDefault)
		s.SetCell(x0+bw-1, y, "│", api.StyleDefault)
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, " ", st)
		}
		tw := bw - 4
		rt := right(e)
		rw := textW(rt)
		titleW := tw
		if rw > 0 && rw+2 < tw {
			titleW = tw - rw - 2
		} else {
			rt, rw = "", 0
		}
		putTrunc(s, x0+2, y, e.label, titleW, st)
		if rw > 0 {
			putTrunc(s, x0+bw-2-rw, y, rt, rw, st)
		}
	}
}

// putTrunc writes text at (x, y) in at most limit cells, ending in "…" if cut.
func putTrunc(s api.Screen, x, y int, text string, limit int, st api.Style) {
	used := 0
	budget := limit
	if textW(text) > limit {
		budget-- // room for the ellipsis
	}
	for _, r := range text {
		rs := string(r)
		cw := textW(rs)
		if cw == 0 {
			continue
		}
		if used+cw > budget {
			break
		}
		s.SetCell(x+used, y, rs, st)
		used += cw
	}
	if budget < limit && limit > 0 {
		s.SetCell(x+used, y, "…", st)
	}
}

// --- App glue ---

// openMenu shows the dropdown, or the palette's command list when the screen
// is too small for it.
func (a *App) openMenu() {
	if a.scrW > 0 && (a.scrW < minMenuWidth || a.scrH < minMenuHeight) {
		a.openPalette(">")
		return
	}
	a.menu = newMenu(buildMenu(listCommands(), quietCommand, KeyHint))
}

// drawMenu draws the open menu next to the ≡ button: under the top bar's
// rule, or level with the side list's first row.
func (a *App) drawMenu(s api.Screen) {
	switch a.lay.side {
	case app.TabsLeft:
		a.menu.draw(s, 0, app.TabsLeft, a.lay.tabs.x+a.lay.tabs.w)
	case app.TabsRight:
		a.menu.draw(s, 0, app.TabsRight, a.lay.tabs.x)
	default:
		a.menu.draw(s, a.lay.tabs.y+a.lay.tabs.h-1, app.TabsTop, a.scrW)
	}
}

// menuKey gives a key to the open menu.
func (a *App) menuKey(ev api.KeyEvent) Action { return a.menuResult(a.menu.key(ev)) }

// menuMouse gives a mouse event to the open menu.
func (a *App) menuMouse(ev api.MouseEvent) Action {
	switch {
	case ev.Button == api.MouseWheelUp:
		a.menu.wheel(ev.X, ev.Y, -wheelStep)
	case ev.Button == api.MouseWheelDown:
		a.menu.wheel(ev.X, ev.Y, wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		return a.menuResult(a.menu.click(ev.X, ev.Y))
	}
	return ActionNone
}

// menuResult closes the menu if asked, then runs what it chose: closing first
// lets the command open another overlay.
func (a *App) menuResult(r menuResult) Action {
	if !r.close {
		return ActionNone
	}
	a.menu = nil
	switch {
	case r.all:
		a.openPalette(">")
	case r.cmd != "":
		return a.RunCommand(r.cmd)
	}
	return ActionNone
}
