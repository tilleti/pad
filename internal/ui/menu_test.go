package ui

import (
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

// --- building the menu from the registry (no App) ---

func catByName(cats []menuCat, name string) (menuCat, bool) {
	for _, c := range cats {
		if c.Name == name {
			return c, true
		}
	}
	return menuCat{}, false
}

func TestBuildMenuCategoriesAndQuiet(t *testing.T) {
	cats := buildMenu(Commands(), quietCommand, KeyHint)
	var names []string
	for _, c := range cats {
		names = append(names, c.Name)
	}
	want := "File Edit Selection View Search Language Scratch Tabs"
	if got := strings.Join(names, " "); got != want {
		t.Errorf("categories = %q, want %q", got, want)
	}
	seen := map[string]bool{}
	for _, c := range cats {
		for _, it := range c.Items {
			seen[it.ID] = true
			if quietCommand(it.ID) {
				t.Errorf("quiet command %s is in the menu", it.ID)
			}
			if strings.Contains(it.Title, ": ") {
				t.Errorf("title %q still has its prefix", it.Title)
			}
		}
	}
	for _, id := range []string{"cursor.left", "tab.goto-1", "edit.backspace", "palette.commands", "menu.open"} {
		if seen[id] {
			t.Errorf("%s should not be in the menu", id)
		}
	}
	file, _ := catByName(cats, "File")
	ids := map[string]bool{}
	for _, it := range file.Items {
		ids[it.ID] = true
	}
	if !ids["app.quit"] || !ids["app.reveal-pool"] {
		t.Errorf("File lacks Quit or Reveal Pool Folder: %+v", file.Items)
	}
}

func TestBuildMenuOrderAndHints(t *testing.T) {
	cats := buildMenu(Commands(), quietCommand, KeyHint)
	edit, _ := catByName(cats, "Edit")
	var ids []string
	for _, it := range edit.Items {
		ids = append(ids, it.ID)
	}
	if got := strings.Join(ids[:5], " "); got != "edit.undo edit.redo edit.cut edit.copy edit.paste" {
		t.Errorf("Edit starts %q", got)
	}
	if edit.Items[0].Hint != "Ctrl+Z" {
		t.Errorf("Undo hint = %q", edit.Items[0].Hint)
	}
	sel, _ := catByName(cats, "Selection")
	if sel.Items[0].ID != "select.all" || sel.Items[1].ID != "select.line" {
		t.Errorf("Selection starts %+v", sel.Items[:2])
	}
	for i := 3; i < len(sel.Items); i++ { // after the curated two: alphabetical
		if sel.Items[i-1].Title > sel.Items[i].Title && i > 2 {
			t.Errorf("Selection not alphabetical at %d: %q > %q", i, sel.Items[i-1].Title, sel.Items[i].Title)
		}
	}
}

func TestBuildMenuNewCommandAppearsAndEmptyHidden(t *testing.T) {
	cmds := []Command{
		{ID: "x.thing", Title: "Edit: Zebra"},
		{ID: "edit.undo", Title: "Edit: Undo"},
		{ID: "x.quiet", Title: "Edit: Quiet"},
		{ID: "x.other", Title: "Unknown: Thing"},
		{ID: "x.noprefix", Title: "Plain"},
	}
	quiet := func(id string) bool { return id == "x.quiet" }
	cats := buildMenu(cmds, quiet, func(string) string { return "" })
	if len(cats) != 1 || cats[0].Name != "Edit" {
		t.Fatalf("cats = %+v", cats)
	}
	if got := cats[0].Items; len(got) != 2 || got[0].ID != "edit.undo" || got[1].ID != "x.thing" {
		t.Errorf("items = %+v (curated first, then the rest)", got)
	}
}

// --- driven through the App on the fake screen ---

// menuEnv is an appEnv on a screen big enough for the whole menu.
func menuEnv(t *testing.T) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(120, 30)
	e.send() // draw once so the App knows the size
	return e
}

func (e *appEnv) mustMenu() *menu {
	e.t.Helper()
	if e.a.menu == nil {
		e.t.Fatalf("menu is not open; screen:\n%s", e.screenText())
	}
	return e.a.menu
}

func (e *appEnv) topCat(name string) int {
	e.t.Helper()
	for i, en := range e.mustMenu().topL.entries {
		if en.label == name {
			return i
		}
	}
	e.t.Fatalf("no category %q", name)
	return -1
}

func TestMenuOpensFromF10CommandAndButton(t *testing.T) {
	e := menuEnv(t)
	e.send(key(api.KeyF10, 0))
	e.mustMenu()
	e.send(key(api.KeyEsc, 0))
	if e.a.menu != nil {
		t.Fatal("Esc did not close the menu")
	}

	e.command("menu.open")
	e.mustMenu()
	e.send(key(api.KeyF10, 0)) // F10 again closes it
	if e.a.menu != nil {
		t.Fatal("F10 did not close the menu")
	}

	e.click(e.a.menuX0+1, 0)
	m := e.mustMenu()
	if e.a.pal != nil {
		t.Error("button opened the palette too")
	}
	text := e.screenText()
	for _, want := range []string{"File", "Selection", "Tabs", allCommands} {
		if !strings.Contains(text, want) {
			t.Errorf("screen lacks %q:\n%s", want, text)
		}
	}
	if m.topL.x+m.topL.w != 120 {
		t.Errorf("dropdown right edge at %d, want the screen edge", m.topL.x+m.topL.w)
	}
	if e.a.menuX0 < m.topL.x {
		t.Errorf("dropdown starts right of the button")
	}
}

func TestMenuKeysNavigateAndRun(t *testing.T) {
	e := menuEnv(t)
	n := len(e.ws.Docs())
	e.send(key(api.KeyF10, 0))
	m := e.mustMenu()
	if m.subOpen {
		t.Error("submenu open before any arrow")
	}
	e.send(key(api.KeyDown, 0)) // Edit
	if !m.subOpen || m.cats[m.subCat].Name != "Edit" {
		t.Fatalf("arrowing onto Edit did not open it: %+v", m.subCat)
	}
	if !strings.Contains(e.screenText(), "Undo") || !strings.Contains(e.screenText(), "Ctrl+Z") {
		t.Errorf("Edit submenu missing Undo + hint:\n%s", e.screenText())
	}
	if m.subL.x+m.subL.w != m.topL.x {
		t.Errorf("submenu is not directly left of the dropdown")
	}
	e.send(key(api.KeyUp, 0), key(api.KeyUp, 0)) // File, then wraps to All Commands…
	if m.subOpen {
		t.Error("submenu stays open on All Commands…")
	}
	e.send(key(api.KeyDown, 0)) // All Commands… was skipped to File: Down from File is Edit again
	tabs := e.topCat("Tabs")
	for m.topL.sel != tabs {
		e.send(key(api.KeyDown, 0))
	}
	e.send(key(api.KeyRight, 0)) // into the submenu, on New Scratch
	if !m.inSub {
		t.Fatal("Right did not enter the submenu")
	}
	e.send(key(api.KeyEnter, 0))
	if e.a.menu != nil {
		t.Error("menu still open after running a command")
	}
	if len(e.ws.Docs()) != n+1 {
		t.Errorf("tabs = %d, want %d", len(e.ws.Docs()), n+1)
	}
}

func TestMenuLeftEscLevels(t *testing.T) {
	e := menuEnv(t)
	e.send(key(api.KeyF10, 0), key(api.KeyRight, 0))
	m := e.mustMenu()
	if !m.inSub {
		t.Fatal("Right on File did not enter its submenu")
	}
	e.send(key(api.KeyLeft, 0))
	if m.inSub || !m.subOpen {
		t.Errorf("Left in the submenu: inSub=%v subOpen=%v", m.inSub, m.subOpen)
	}
	e.send(key(api.KeyLeft, 0))
	if m.subOpen {
		t.Error("Left on the top level did not close the submenu")
	}
	e.send(key(api.KeyRight, 0), key(api.KeyEsc, 0)) // Esc inside the submenu: back to the top
	if e.a.menu == nil || m.inSub {
		t.Fatal("Esc in the submenu should only leave it")
	}
	e.send(key(api.KeyEsc, 0))
	if e.a.menu != nil {
		t.Error("Esc on the top level did not close the menu")
	}
}

func TestMenuFirstLetterJump(t *testing.T) {
	e := menuEnv(t)
	e.send(key(api.KeyF10, 0))
	m := e.mustMenu()
	e.typ("v")
	if got := m.topL.entries[m.topL.sel].label; got != "View" || !m.subOpen {
		t.Errorf("v -> %q (open %v)", got, m.subOpen)
	}
	e.typ("s") // Selection, Search, Scratch: cycles
	if got := m.topL.entries[m.topL.sel].label; got != "Search" {
		t.Errorf("s after View -> %q, want Search (next after the current row)", got)
	}
	e.typ("S")
	if got := m.topL.entries[m.topL.sel].label; got != "Scratch" {
		t.Errorf("S -> %q, want Scratch", got)
	}
	e.typ("a")
	if got := m.topL.entries[m.topL.sel].label; got != allCommands || m.subOpen {
		t.Errorf("a -> %q (open %v)", got, m.subOpen)
	}
	// In a submenu the jump is over its commands.
	e.typ("t")
	e.send(key(api.KeyRight, 0))
	e.typ("c") // Close
	if got := m.subL.entries[m.subL.sel].label; got != "Close" {
		t.Errorf("c in Tabs -> %q", got)
	}
	n := len(e.ws.Docs())
	e.send(key(api.KeyEnter, 0))
	if len(e.ws.Docs()) != n-1 && len(e.ws.Docs()) != n {
		t.Errorf("unexpected tab count %d", len(e.ws.Docs()))
	}
	if e.a.menu != nil {
		t.Error("menu open after running Close")
	}
}

func TestMenuClickCategoryThenCommand(t *testing.T) {
	e := menuEnv(t)
	e.command("menu.open")
	m := e.mustMenu()
	i := e.topCat("Edit")
	e.click(m.topL.x+2, m.topL.y+1+i)
	if !m.subOpen || !m.inSub || m.cats[m.subCat].Name != "Edit" {
		t.Fatalf("click on Edit: open=%v inSub=%v", m.subOpen, m.inSub)
	}
	e.typ("hello") // letters jump inside the menu; they never reach the editor
	if e.a.menu == nil {
		t.Fatal("menu closed on letters")
	}
	if e.a.active().Buf.Line(0) != "" {
		t.Error("typing while the menu is open reached the editor")
	}
	e.send(api.PasteEvent{Text: "pasted"})
	if e.a.active().Buf.Line(0) != "" {
		t.Error("paste reached the editor while the menu was open")
	}
	// Select-all text first so Cut has an effect.
	e.send(key(api.KeyEsc, 0), key(api.KeyEsc, 0))
	e.typ("abc")
	e.command("select.all")
	e.command("menu.open")
	m = e.mustMenu()
	e.click(m.topL.x+2, m.topL.y+1+e.topCat("Edit"))
	var cut int
	for j, en := range m.subL.entries {
		if en.id == "edit.cut" {
			cut = j
		}
	}
	e.click(m.subL.x+3, m.subL.y+1+cut)
	if e.a.menu != nil {
		t.Error("menu open after clicking a command")
	}
	if got := e.a.active().Buf.Line(0); got != "" {
		t.Errorf("Cut did not run: %q", got)
	}
}

func TestMenuClickOutsideCloses(t *testing.T) {
	e := menuEnv(t)
	e.typ("abc")
	e.command("menu.open")
	e.click(3, 10) // in the text area, far from the menu
	if e.a.menu != nil {
		t.Fatal("click outside did not close the menu")
	}
	if got := e.cursor(); got.Pos.Col != 3 {
		t.Errorf("the closing click also moved the cursor: %+v", got)
	}
	// Clicking the menu's own border or separator does not close it.
	e.command("menu.open")
	m := e.mustMenu()
	e.click(m.topL.x, m.topL.y+2) // left border
	e.mustMenu()
	e.click(m.topL.x+m.topL.w-1, m.topL.y) // corner
	e.mustMenu()
	// Clicking the ≡ button again closes it.
	e.click(e.a.menuX0+1, 0)
	if e.a.menu != nil {
		t.Error("clicking ≡ while open should close")
	}
}

func TestMenuAllCommandsOpensPalette(t *testing.T) {
	e := menuEnv(t)
	e.command("menu.open")
	m := e.mustMenu()
	e.click(m.topL.x+2, m.topL.y+len(m.topL.entries)) // last row: All Commands…
	if e.a.menu != nil || e.a.pal == nil || !e.a.pal.CommandMode() {
		t.Fatalf("All Commands… by click: menu=%v pal=%v", e.a.menu != nil, e.a.pal != nil)
	}
	e.send(key(api.KeyEsc, 0))
	e.send(key(api.KeyF10, 0), key(api.KeyUp, 0), key(api.KeyEnter, 0)) // wraps to All Commands…
	if e.a.menu != nil || e.a.pal == nil || !e.a.pal.CommandMode() {
		t.Fatalf("All Commands… by keys: menu=%v pal=%v", e.a.menu != nil, e.a.pal != nil)
	}
}

func TestMenuTinyScreenOpensPalette(t *testing.T) {
	e := newAppEnv(t)
	e.sc.SetSize(25, 20)
	e.send()
	e.send(key(api.KeyF10, 0))
	if e.a.menu != nil || e.a.pal == nil || !e.a.pal.CommandMode() {
		t.Fatalf("narrow screen: menu=%v pal=%v", e.a.menu != nil, e.a.pal != nil)
	}
	e.send(key(api.KeyEsc, 0))
	e.sc.SetSize(100, 6)
	e.send()
	e.command("menu.open")
	if e.a.menu != nil || e.a.pal == nil {
		t.Fatal("short screen did not fall back to the palette")
	}
}

func TestMenuScrollsOnShortScreen(t *testing.T) {
	e := newAppEnv(t)
	e.sc.SetSize(60, 10)
	e.send()
	e.send(key(api.KeyF10, 0))
	m := e.mustMenu()
	if m.topL.rows >= len(m.topL.entries) {
		t.Fatalf("top list should be clipped on 10 rows: %d of %d", m.topL.rows, len(m.topL.entries))
	}
	// Arrow down to the end of the top list: it scrolls and All Commands… shows.
	e.send(key(api.KeyUp, 0))
	if !strings.Contains(e.screenText(), allCommands) {
		t.Errorf("selected row not scrolled into view:\n%s", e.screenText())
	}
	// Selection has many rows: it clips, the wheel scrolls it.
	e.send(key(api.KeyHome, 0)) // File
	e.typ("s")                  // Selection
	for m.cats[m.subCat].Name != "Selection" {
		e.typ("s")
	}
	if m.subL.rows >= len(m.subL.entries) {
		t.Fatalf("Selection should be clipped: %d of %d", m.subL.rows, len(m.subL.entries))
	}
	if m.subL.y+m.subL.rows+2 > 10 {
		t.Errorf("submenu runs off the screen: y=%d rows=%d", m.subL.y, m.subL.rows)
	}
	e.wheel(api.MouseWheelDown, m.subL.x+3, m.subL.y+2)
	if m.subL.top == 0 {
		t.Error("wheel did not scroll the submenu")
	}
	e.wheel(api.MouseWheelUp, m.subL.x+3, m.subL.y+2)
	if m.subL.top != 0 {
		t.Errorf("wheel up: top = %d", m.subL.top)
	}
	e.wheel(api.MouseWheelDown, 2, 6) // over the editor: ignored, menu stays
	e.mustMenu()
}
