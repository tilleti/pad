package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// sideEnv is an appEnv on a 100x20 screen with tabs on the given side.
func sideEnv(t *testing.T, pos string) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(100, 20)
	if err := e.ws.SetTabsPosition(pos); err != nil {
		t.Fatal(err)
	}
	e.send()
	return e
}

// addTabs types a title into n new scratches (the first tab exists already).
func (e *appEnv) addTabs(titles ...string) {
	e.t.Helper()
	for i, s := range titles {
		if i > 0 || len(e.ws.Docs()) > 1 || e.ws.ActiveDoc().Buf.Line(0) != "" {
			e.send(ctrlKey("n"))
		}
		e.typ(s)
	}
}

func TestLayoutRectsTopLeftRightAndNarrow(t *testing.T) {
	e := newAppEnv(t)
	cases := []struct {
		pos        string
		w          int
		tabs, text rect
	}{
		{app.TabsTop, 100, rect{0, 0, 100, 2}, rect{0, 2, 100, 18}},
		{app.TabsLeft, 100, rect{0, 0, 25, 20}, rect{25, 0, 75, 20}},
		{app.TabsRight, 100, rect{75, 0, 25, 20}, rect{0, 0, 75, 20}},
		{app.TabsLeft, 60, rect{0, 0, 25, 20}, rect{25, 0, 35, 20}},
		{app.TabsLeft, 59, rect{0, 0, 59, 2}, rect{0, 2, 59, 18}},
		{app.TabsRight, 59, rect{0, 0, 59, 2}, rect{0, 2, 59, 18}},
	}
	for _, c := range cases {
		if err := e.ws.SetTabsPosition(c.pos); err != nil {
			t.Fatal(err)
		}
		l := e.a.computeLayout(c.w, 20)
		if l.tabs != c.tabs || l.text != c.text {
			t.Errorf("%s at %d: tabs %v text %v, want %v %v", c.pos, c.w, l.tabs, l.text, c.tabs, c.text)
		}
	}
	// The setting itself is kept below 60 columns.
	if e.ws.TabsPosition() != app.TabsRight {
		t.Error("setting lost")
	}
}

func TestSideTabsDrawing(t *testing.T) {
	file := filepath.Join(t.TempDir(), "alpha.txt")
	if err := os.WriteFile(file, []byte("base"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, file)
	e.sc.SetSize(100, 20)
	if err := e.ws.SetTabsPosition(app.TabsLeft); err != nil {
		t.Fatal(err)
	}
	if err := e.ws.SetAutosaveFiles(false); err != nil {
		t.Fatal(err)
	}
	e.typ("x") // alpha.txt is now unsaved
	e.send(ctrlKey("n"))
	e.typ("a very long tab title that cannot fit")
	e.send(ctrlKey("n"))
	e.typ("gamma")
	e.send(altKey("1"))
	e.a.WS.TogglePin(e.ws.Docs()[1])
	e.send()
	rows := e.rows()
	if got := e.cells(0, 0, 25); !strings.HasPrefix(got, " ≡") {
		t.Errorf("first row = %q, want the ≡ button", got)
	}
	if e.sc.StyleAt(1, 0) != api.StyleTab {
		t.Errorf("≡ style = %v, want the grey block", e.sc.StyleAt(1, 0))
	}
	if got := e.cells(1, 0, 25); got != strings.Repeat("─", 24)+"│" {
		t.Errorf("row 1 = %q, want the divider", got)
	}
	if got := e.cells(2, 0, 25); !strings.HasPrefix(got, "▌ alpha.txt") || !strings.Contains(got, "•") {
		t.Errorf("row 2 = %q", got)
	}
	if !strings.Contains(rows[2], "•") {
		t.Errorf("no unsaved dot: %q", rows[2])
	}
	if got := e.cells(3, 0, 25); !strings.HasPrefix(got, "  ▪ a very long") || !strings.Contains(got, "…") {
		t.Errorf("pinned truncated row = %q", got)
	}
	if got := []rune(e.cells(3, 0, 25)); got[24] != '│' {
		t.Errorf("rule column = %q", string(got[24]))
	}
	// Styles: active bold with a coloured ▌, others plain (no grey slab);
	// the open rule beside the active row.
	if e.sc.StyleAt(0, 2) != api.StyleTabMark || e.sc.StyleAt(2, 2) != api.StyleTabActive || e.sc.StyleAt(2, 3) != api.StyleDefault {
		t.Errorf("styles: mark %v active %v other %v", e.sc.StyleAt(0, 2), e.sc.StyleAt(2, 2), e.sc.StyleAt(2, 3))
	}
	if r := []rune(e.cells(2, 0, 25)); r[24] != ' ' {
		t.Errorf("rule beside the active tab = %q, want open", string(r[24]))
	}
	// The editor draws right of the rule; no top rows are used.
	if got := e.cells(0, 25, 30); strings.TrimSpace(got) != "xbase" {
		t.Errorf("text row 0 = %q", got)
	}
	if len(e.a.tabHits) != 3 {
		t.Fatalf("hits = %v", e.a.tabHits)
	}
	for k, h := range e.a.tabHits {
		if h.x0 != 0 || h.x1 != 24 || h.y != k+2 || h.i != k {
			t.Errorf("hit %d = %+v", k, h)
		}
	}
	if e.a.menuBtn != (rect{0, 0, 3, 1}) {
		t.Errorf("menuBtn = %v", e.a.menuBtn)
	}
}

func TestSideTabsRightDrawing(t *testing.T) {
	e := sideEnv(t, app.TabsRight)
	e.typ("alpha")
	e.send(ctrlKey("n"))
	e.typ("beta")
	if got := e.cells(2, 75, 100); !strings.HasPrefix(got, "│  alpha") {
		t.Errorf("row 2 = %q", got)
	}
	if got := []rune(e.cells(3, 75, 100)); got[0] != ' ' || got[1] != '▌' || !strings.Contains(string(got), "beta") {
		t.Errorf("active row = %q", string(got))
	}
	if h := e.a.tabHits[0]; h.x0 != 76 || h.x1 != 100 {
		t.Errorf("hit = %+v", h)
	}
	if e.a.menuBtn != (rect{76, 0, 3, 1}) {
		t.Errorf("menuBtn = %v", e.a.menuBtn)
	}
	// Text stays at column 0.
	if got := e.cells(0, 0, 4); got != "beta" {
		t.Errorf("text row = %q", got)
	}
}

func TestSideTabsDimForUnfocusedPane(t *testing.T) {
	e := sideEnv(t, app.TabsLeft)
	e.typ("one")
	e.send(ctrlKey("n"))
	e.typ("two")
	e.cmd("view.split-right")
	e.send(altKey("1")) // the new (focused) pane shows tab one; the left pane still shows two
	if e.ws.Active() != 0 {
		t.Fatalf("active = %d", e.ws.Active())
	}
	if e.sc.StyleAt(3, 2) != api.StyleTabActive || e.sc.StyleAt(3, 3) != api.StyleDim {
		t.Errorf("styles: active %v, other-pane tab %v", e.sc.StyleAt(3, 2), e.sc.StyleAt(3, 3))
	}
	// A tab in no pane stays plain.
	e.send(ctrlKey("n"))
	e.typ("three")
	if e.sc.StyleAt(3, 4) != api.StyleTabActive || e.sc.StyleAt(3, 2) != api.StyleDefault {
		t.Errorf("styles after new tab: %v %v", e.sc.StyleAt(3, 4), e.sc.StyleAt(3, 2))
	}
}

func TestSideTabsScrollToActiveAndWheel(t *testing.T) {
	e := sideEnv(t, app.TabsLeft) // 20 rows: 18 tab rows
	for i := 0; i < 30; i++ {
		e.addTabs(fmt.Sprintf("tab%02d", i))
	}
	if e.ws.Active() != 29 {
		t.Fatalf("active = %d", e.ws.Active())
	}
	if got := e.cells(19, 0, 25); !strings.Contains(got, "tab29") {
		t.Errorf("last row = %q, want the active tab at the bottom", got)
	}
	if got := e.cells(2, 0, 25); !strings.Contains(got, "tab12") {
		t.Errorf("first tab row = %q", got)
	}
	// The wheel scrolls the list, not the active tab, and sticks.
	e.wheel(api.MouseWheelUp, 5, 5)
	if e.ws.Active() != 29 || !strings.Contains(e.cells(2, 0, 25), "tab09") {
		t.Errorf("after wheel up: active %d first %q", e.ws.Active(), e.cells(2, 0, 25))
	}
	e.send()
	if !strings.Contains(e.cells(2, 0, 25), "tab09") {
		t.Error("a redraw scrolled the list back")
	}
	if r := []rune(e.cells(2, 0, 25)); r[24] != '▲' {
		t.Errorf("no ▲ marker: %q", string(r[24]))
	}
	for i := 0; i < 20; i++ {
		e.wheel(api.MouseWheelUp, 5, 5)
	}
	if !strings.Contains(e.cells(2, 0, 25), "tab00") {
		t.Errorf("did not stop at the top: %q", e.cells(2, 0, 25))
	}
	// Wheel over the text still scrolls the text, not the list.
	e.wheel(api.MouseWheelDown, 50, 5)
	if !strings.Contains(e.cells(2, 0, 25), "tab00") {
		t.Error("wheel over text moved the list")
	}
	// Switching tab brings it into view.
	e.send(altKey("9"))
	if e.ws.Active() != 8 {
		t.Fatalf("active = %d", e.ws.Active())
	}
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "x"}) // no-op for the list
	e.command("tab.prev")
	e.command("tab.next")
	for i := 0; i < 25; i++ {
		e.command("tab.next")
	}
	if got := e.ws.Active(); got != 33%30 {
		t.Fatalf("active = %d", got)
	}
	found := false
	for _, h := range e.a.tabHits {
		found = found || h.i == e.ws.Active()
	}
	if !found {
		t.Error("the active tab is not visible")
	}
}

func TestSideTabsClickAndMiddleClick(t *testing.T) {
	e := sideEnv(t, app.TabsRight)
	e.typ("one")
	e.send(ctrlKey("n"))
	e.typ("two")
	e.send(ctrlKey("n"))
	e.typ("three")
	e.click(80, 2) // tab one
	if e.ws.Active() != 0 {
		t.Errorf("click: active = %d", e.ws.Active())
	}
	e.click(80, 1)  // the divider
	e.click(80, 10) // empty list area
	e.click(75, 3)  // the rule
	if e.ws.Active() != 0 {
		t.Errorf("divider, empty area or rule changed the tab: %d", e.ws.Active())
	}
	e.mouseEv(api.MousePress, api.MouseMiddle, 80, 3, 0) // closes two
	docs := e.ws.Docs()
	if len(docs) != 2 || docs[0].Title() != "one" || docs[1].Title() != "three" {
		t.Errorf("middle-click closed the wrong tab: %d docs", len(docs))
	}
}

func TestSideTabsMenuButtonAndMenuPlacement(t *testing.T) {
	for _, pos := range []string{app.TabsLeft, app.TabsRight} {
		e := sideEnv(t, pos)
		bx := e.a.menuBtn.x
		e.click(bx+1, 0)
		m := e.mustMenu()
		switch pos {
		case app.TabsLeft:
			if m.topL.x != 25 || m.topL.y != 0 {
				t.Errorf("left: menu at %d,%d", m.topL.x, m.topL.y)
			}
		default:
			if m.topL.x+m.topL.w != 75 || m.topL.y != 0 {
				t.Errorf("right: menu ends at %d, y %d", m.topL.x+m.topL.w, m.topL.y)
			}
		}
		// Open the View submenu: both lists stay on screen and clickable.
		e.send(key(api.KeyDown, 0), key(api.KeyDown, 0), key(api.KeyDown, 0)) // File, Edit, Selection, View
		if m.cats[m.subCat].Name != "View" {
			t.Fatalf("on %q", m.cats[m.subCat].Name)
		}
		if m.subL.x < 0 || m.subL.x+m.subL.w > 100 {
			t.Errorf("%s: submenu off screen: x %d w %d", pos, m.subL.x, m.subL.w)
		}
		if pos == app.TabsLeft && m.subL.x != m.topL.x+m.topL.w {
			t.Errorf("left: submenu not right of the menu")
		}
		text := e.screenText()
		for _, want := range []string{"Tabs on Top", "Tabs on Left", "Tabs on Right"} {
			if !strings.Contains(text, want) {
				t.Errorf("%s: View menu lacks %q:\n%s", pos, want, text)
			}
		}
		// Pick "Tabs on Top" by clicking it.
		for i, it := range m.subL.entries {
			if it.label == "Tabs on Top" {
				e.click(m.subL.x+3, m.subL.y+1+i-m.subL.top)
			}
		}
		if e.ws.TabsPosition() != app.TabsTop || e.a.lay.side != app.TabsTop {
			t.Errorf("%s: menu click did not move the tabs to the top", pos)
		}
		if e.a.menu != nil {
			t.Error("menu still open")
		}
	}
}

func TestTabsCommandsByPaletteAndPersistence(t *testing.T) {
	root := t.TempDir()
	dirs := state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")}
	start := func(d state.Dirs) (*app.Workspace, *App) {
		ws, err := app.Start(app.StartOptions{Dirs: d, Clock: app.NewFakeClock()})
		if err != nil {
			t.Fatal(err)
		}
		return ws, NewApp(ws)
	}
	run := func(a *App, w int) *api.Fake {
		sc := api.NewFake(w, 12)
		sc.Inject(ctrlKey("q"))
		if err := Run(sc, a); err != nil {
			t.Fatal(err)
		}
		return sc
	}

	ws, a := start(dirs)
	e := &appEnv{t: t, ws: ws, a: a, sc: api.NewFake(100, 12), clock: app.NewFakeClock()}
	e.send()
	if a.lay.side != app.TabsTop {
		t.Fatal("default is not top")
	}
	e.runViaPalette("Tabs on Left")
	if ws.TabsPosition() != app.TabsLeft || a.lay.side != app.TabsLeft {
		t.Fatalf("palette: position %q side %q", ws.TabsPosition(), a.lay.side)
	}
	e.runViaPalette("Tabs on Right")
	if ws.TabsPosition() != app.TabsRight {
		t.Fatalf("palette right: %q", ws.TabsPosition())
	}
	e.runViaPalette("Tabs on Top")
	if ws.TabsPosition() != app.TabsTop {
		t.Fatalf("palette top: %q", ws.TabsPosition())
	}
	a.RunCommand("view.tabs-left")
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}

	// Restart: kept; a different pool is unaffected.
	ws, a = start(dirs)
	if ws.TabsPosition() != app.TabsLeft {
		t.Fatalf("after restart: %q", ws.TabsPosition())
	}
	sc := run(a, 80)
	if got := sc.Lines()[0]; !strings.HasPrefix(got, " ≡") {
		t.Errorf("restarted app does not show the side list: %q", got)
	}
	ws.Shutdown()
	ws2, a2 := start(state.Dirs{Pool: filepath.Join(root, "pool2"), State: filepath.Join(root, "state2")})
	defer ws2.Shutdown()
	if ws2.TabsPosition() != app.TabsTop {
		t.Errorf("another pool got %q", ws2.TabsPosition())
	}
	// Narrow terminal: top bar whatever the setting.
	ws3, a3 := start(dirs)
	defer ws3.Shutdown()
	sc = run(a3, 50)
	if got := sc.Lines()[0]; strings.HasPrefix(got, " ≡") || !strings.HasSuffix(got, "≡") {
		t.Errorf("narrow screen row 0 = %q, want the top bar", got)
	}
	if ws3.TabsPosition() != app.TabsLeft {
		t.Error("the narrow fallback changed the setting")
	}
	_ = a2
}

func TestSideTabsWithSplitPanes(t *testing.T) {
	for _, pos := range []string{app.TabsLeft, app.TabsRight} {
		e := sideEnv(t, pos)
		e.typ("hello")
		e.cmd("view.split-right")
		ls := e.a.panes.leaves()
		if len(ls) != 2 {
			t.Fatal("no split")
		}
		text := e.a.lay.text
		for _, p := range ls {
			if p.rect.x < text.x || p.rect.x+p.rect.w > text.x+text.w || p.rect.y != 0 {
				t.Errorf("%s: pane %v outside text rect %v", pos, p.rect, text)
			}
		}
		// Click in the left pane's text focuses it and places the cursor.
		e.click(ls[0].rect.x+1, 0)
		if e.a.panes.focus != ls[0] {
			t.Errorf("%s: click did not focus the left pane", pos)
		}
		// The prompt replaces the status line of the text area only.
		e.send(ctrlKey("s"))
		if e.a.prompt != nil {
			rows := e.rows()
			last := rows[len(rows)-1]
			if pos == app.TabsLeft && !strings.HasPrefix(last, strings.Repeat(" ", 1)) {
				t.Errorf("prompt row overwrote the list: %q", last)
			}
			e.send(key(api.KeyEsc, 0))
		}
		// Closing the pane keeps layout valid.
		e.cmd("view.close-pane")
		if !e.a.panes.single() {
			t.Errorf("%s: pane not closed", pos)
		}
	}
}
