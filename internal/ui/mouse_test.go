package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// --- cell -> position mapping (no terminal, no App) ---

// mapEditor is an Editor with a known text area, as Draw would leave it.
func mapEditor(t *testing.T, content string, w, h int, wrap bool) *Editor {
	t.Helper()
	b, err := buffer.New([]byte(content))
	if err != nil {
		t.Fatal(err)
	}
	e := NewEditor(b)
	e.Wrap = wrap
	e.viewW, e.viewH = w, h
	return e
}

func TestPosAtCell(t *testing.T) {
	tests := []struct {
		name    string
		content string
		wrap    bool
		w       int
		scrollX int
		scrollY int
		sub     int
		x, y    int
		want    buffer.Pos
	}{
		{"plain", "hello\nworld", false, 20, 0, 0, 0, 3, 0, buffer.Pos{Line: 0, Col: 3}},
		{"second line", "hello\nworld", false, 20, 0, 0, 0, 2, 1, buffer.Pos{Line: 1, Col: 2}},
		{"past line end", "hi\nworld", false, 20, 0, 0, 0, 9, 0, buffer.Pos{Line: 0, Col: 2}},
		{"below the text", "hi\nworld", false, 20, 0, 0, 0, 1, 7, buffer.Pos{Line: 1, Col: 5}},
		{"above the text", "hi\nworld", false, 20, 0, 0, 0, 1, -1, buffer.Pos{}},
		// A tab at the start of a line is 4 cells wide (columns 0-3).
		{"inside a tab", "\tx", false, 20, 0, 0, 0, 3, 0, buffer.Pos{Line: 0, Col: 0}},
		{"after a tab", "\tx", false, 20, 0, 0, 0, 4, 0, buffer.Pos{Line: 0, Col: 1}},
		{"tab after text", "ab\tx", false, 20, 0, 0, 0, 3, 0, buffer.Pos{Line: 0, Col: 2}},
		{"after tab after text", "ab\tx", false, 20, 0, 0, 0, 4, 0, buffer.Pos{Line: 0, Col: 3}},
		// Each of these characters is 2 cells wide and 3 bytes long.
		{"wide first half", "日本語", false, 20, 0, 0, 0, 0, 0, buffer.Pos{Line: 0, Col: 0}},
		{"wide second half", "日本語", false, 20, 0, 0, 0, 3, 0, buffer.Pos{Line: 0, Col: 3}},
		{"wide third", "日本語", false, 20, 0, 0, 0, 4, 0, buffer.Pos{Line: 0, Col: 6}},
		{"after wide", "日本語", false, 20, 0, 0, 0, 6, 0, buffer.Pos{Line: 0, Col: 9}},
		{"wide then ascii", "日a", false, 20, 0, 0, 0, 2, 0, buffer.Pos{Line: 0, Col: 3}},
		// Scrolling.
		{"scrolled right", "abcdefgh", false, 4, 2, 0, 0, 1, 0, buffer.Pos{Line: 0, Col: 3}},
		{"scrolled down", "a\nb\nc\nd", false, 20, 0, 2, 0, 0, 1, buffer.Pos{Line: 3, Col: 0}},
		// Wrapped at width 5: rows "aaa " / "bbb " / "ccc".
		{"wrap row 0", "aaa bbb ccc", true, 5, 0, 0, 0, 2, 0, buffer.Pos{Line: 0, Col: 2}},
		{"wrap row 1", "aaa bbb ccc", true, 5, 0, 0, 0, 2, 1, buffer.Pos{Line: 0, Col: 6}},
		{"wrap row 2 end", "aaa bbb ccc", true, 5, 0, 0, 0, 4, 2, buffer.Pos{Line: 0, Col: 11}},
		{"wrap row 0 right edge stays on the row", "aaa bbb ccc", true, 5, 0, 0, 0, 4, 0, buffer.Pos{Line: 0, Col: 3}},
		{"wrap scrolled by a sub-row", "aaa bbb ccc", true, 5, 0, 0, 1, 1, 0, buffer.Pos{Line: 0, Col: 5}},
		{"wrap crosses to the next line", "aaa bbb ccc\nzz", true, 5, 0, 0, 0, 1, 3, buffer.Pos{Line: 1, Col: 1}},
		{"wrap below the text", "aaa bbb ccc", true, 5, 0, 0, 0, 1, 9, buffer.Pos{Line: 0, Col: 11}},
		{"wrap with a wide character", "日本語日本語", true, 5, 0, 0, 0, 2, 1, buffer.Pos{Line: 0, Col: 9}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			e := mapEditor(t, tc.content, tc.w, 6, tc.wrap)
			e.scrollX, e.scrollY, e.scrollSub = tc.scrollX, tc.scrollY, tc.sub
			if got := e.posAtCell(tc.x, tc.y); got != tc.want {
				t.Errorf("posAtCell(%d, %d) = %+v, want %+v", tc.x, tc.y, got, tc.want)
			}
		})
	}
}

// --- App-level tests on the fake screen ---

func (e *appEnv) mouseEv(kind api.MouseKind, b api.MouseButton, x, y int, mods api.Mods) {
	e.t.Helper()
	e.send(api.MouseEvent{X: x, Y: y, Button: b, Kind: kind, Mods: mods})
}

func (e *appEnv) click(x, y int) { e.clickMods(x, y, 0) }

func (e *appEnv) clickMods(x, y int, mods api.Mods) {
	e.t.Helper()
	e.mouseEv(api.MousePress, api.MouseLeft, x, y, mods)
	e.mouseEv(api.MouseRelease, api.MouseLeft, x, y, mods)
}

func (e *appEnv) wheel(b api.MouseButton, x, y int) { e.mouseEv(api.MousePress, b, x, y, 0) }

func (e *appEnv) cursor() buffer.Cursor { return e.ws.ActiveDoc().Buf.Cursor() }

func (e *appEnv) command(id string) {
	e.t.Helper()
	e.a.RunCommand(id)
	e.send()
}

// textY is the screen row of text row r (the tab bar takes two rows).
func textY(r int) int { return headerRows + r }

// numbered returns "line 0\nline 1\n..." with n lines.
func numbered(n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			sb.WriteByte('\n')
		}
		sb.WriteString("line ")
		sb.WriteString(string(rune('a' + i)))
	}
	return sb.String()
}

// plainEnv is an env with unwrapped text typed in (scratches wrap by default).
func plainEnv(t *testing.T, content string) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.command("view.wrap")
	e.typ(content)
	return e
}

func TestClickPlacesCursorAndClearsSelection(t *testing.T) {
	e := plainEnv(t, "hello world\nsecond line")
	e.command("select.all")
	if !e.cursor().HasSel {
		t.Fatal("no selection to clear")
	}
	e.click(4, textY(0))
	c := e.cursor()
	if c.Pos != (buffer.Pos{Line: 0, Col: 4}) || c.HasSel {
		t.Errorf("cursor = %+v", c)
	}
	if x, y, shown := e.sc.Cursor(); !shown || x != 4 || y != textY(0) {
		t.Errorf("drawn cursor = %d,%d shown=%v", x, y, shown)
	}
	e.click(100, textY(1)) // beyond the end of line 1
	if got := e.cursor().Pos; got != (buffer.Pos{Line: 1, Col: 11}) {
		t.Errorf("click past the line end = %+v", got)
	}
}

func TestShiftClickExtendsSelection(t *testing.T) {
	e := plainEnv(t, "hello world")
	e.click(2, textY(0))
	e.clickMods(8, textY(0), api.ModShift)
	from, to, ok := e.cursor().Selection()
	if !ok || from.Col != 2 || to.Col != 8 {
		t.Fatalf("selection = %+v %+v %v", from, to, ok)
	}
	e.clickMods(5, textY(0), api.ModShift) // the anchor stays at 2
	from, to, ok = e.cursor().Selection()
	if !ok || from.Col != 2 || to.Col != 5 {
		t.Errorf("second shift+click selection = %+v %+v %v", from, to, ok)
	}
	e.clickMods(0, textY(0), api.ModShift) // across the anchor
	from, to, ok = e.cursor().Selection()
	if !ok || from.Col != 0 || to.Col != 2 {
		t.Errorf("shift+click before the anchor = %+v %+v %v", from, to, ok)
	}
}

func TestDragSelects(t *testing.T) {
	e := plainEnv(t, "hello world")
	e.mouseEv(api.MousePress, api.MouseLeft, 2, textY(0), 0)
	e.mouseEv(api.MouseDrag, api.MouseLeft, 5, textY(0), 0)
	e.mouseEv(api.MouseDrag, api.MouseLeft, 7, textY(0), 0)
	e.mouseEv(api.MouseRelease, api.MouseLeft, 7, textY(0), 0)
	from, to, ok := e.cursor().Selection()
	if !ok || from.Col != 2 || to.Col != 7 {
		t.Fatalf("selection = %+v %+v %v", from, to, ok)
	}
	e.mouseEv(api.MouseDrag, api.MouseLeft, 9, textY(0), 0) // after release: ignored
	if _, to, _ := e.cursor().Selection(); to.Col != 7 {
		t.Errorf("a drag after release moved the selection to %+v", to)
	}
}

func TestDragAutoScrolls(t *testing.T) {
	e := plainEnv(t, numbered(20))
	e.command("cursor.doc-start")
	e.mouseEv(api.MousePress, api.MouseLeft, 0, textY(0), 0)
	status := textY(0) + e.a.active().viewH // the row below the text
	for i := 0; i < 3; i++ {
		e.mouseEv(api.MouseDrag, api.MouseLeft, 3, status, 0)
	}
	if got := e.a.active().scrollY; got != 3 {
		t.Errorf("scrollY after dragging below = %d, want 3", got)
	}
	_, to, ok := e.cursor().Selection()
	if !ok || to.Line != 7 {
		t.Errorf("selection end = %+v ok=%v", to, ok)
	}
	// Dragging onto the tab bar scrolls back up.
	e.mouseEv(api.MouseDrag, api.MouseLeft, 3, 0, 0)
	e.mouseEv(api.MouseDrag, api.MouseLeft, 3, 0, 0)
	if got := e.a.active().scrollY; got != 1 {
		t.Errorf("scrollY after dragging above = %d, want 1", got)
	}
}

func TestDoubleClickSelectsWord(t *testing.T) {
	e := plainEnv(t, "foo bar_baz qux")
	e.click(6, textY(0))
	e.clock.Advance(100 * time.Millisecond)
	e.click(6, textY(0))
	from, to, ok := e.cursor().Selection()
	if !ok || from.Col != 4 || to.Col != 11 {
		t.Fatalf("double-click selection = %+v %+v %v", from, to, ok)
	}
	// The next click starts a new count: a single click.
	e.clock.Advance(100 * time.Millisecond)
	e.click(14, textY(0))
	if e.cursor().HasSel {
		t.Error("third click selected")
	}
	// Too slow, or another cell: no double-click.
	e.clock.Advance(time.Second)
	e.click(1, textY(0))
	if e.cursor().HasSel {
		t.Error("slow second click selected")
	}
	e.clock.Advance(50 * time.Millisecond)
	e.click(2, textY(0))
	if e.cursor().HasSel {
		t.Error("click on another cell selected")
	}
}

func TestDoubleClickThenDragKeepsWordAnchor(t *testing.T) {
	e := plainEnv(t, "foo bar_baz qux")
	e.click(6, textY(0))
	e.mouseEv(api.MousePress, api.MouseLeft, 6, textY(0), 0)
	e.mouseEv(api.MouseDrag, api.MouseLeft, 13, textY(0), 0)
	from, to, _ := e.cursor().Selection()
	if from.Col != 4 || to.Col != 13 {
		t.Errorf("selection = %+v %+v", from, to)
	}
}

func TestWheelScrollsWithoutMovingCursor(t *testing.T) {
	e := plainEnv(t, numbered(20))
	e.command("cursor.doc-start")
	e.wheel(api.MouseWheelDown, 5, textY(1))
	if got := e.a.active().scrollY; got != 3 {
		t.Errorf("scrollY = %d, want 3", got)
	}
	if got := e.cursor().Pos; got != (buffer.Pos{}) {
		t.Errorf("cursor moved to %+v", got)
	}
	if first := e.rows()[textY(0)]; !strings.HasPrefix(first, "line d") {
		t.Errorf("first text row = %q", first)
	}
	if _, _, shown := e.sc.Cursor(); shown {
		t.Error("the cursor is off screen but drawn")
	}
	e.wheel(api.MouseWheelUp, 5, textY(1))
	e.wheel(api.MouseWheelUp, 5, textY(1))
	if got := e.a.active().scrollY; got != 0 {
		t.Errorf("scrollY after scrolling past the top = %d", got)
	}
	e.wheel(api.MouseWheelDown, 5, textY(1))
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "x"}) // typing brings the cursor back
	if got := e.a.active().scrollY; got != 0 {
		t.Errorf("scrollY after typing = %d", got)
	}
	// Over the tab bar the wheel does nothing.
	e.wheel(api.MouseWheelDown, 5, 0)
	if got := e.a.active().scrollY; got != 0 {
		t.Errorf("wheel over tabs scrolled to %d", got)
	}
}

func TestWheelScrollsRowsWhenWrapping(t *testing.T) {
	e := newAppEnv(t)
	e.sc.SetSize(10, 8)
	e.typ(strings.Repeat("aaaa ", 12)) // wraps to many rows of one line
	e.command("cursor.doc-start")
	e.wheel(api.MouseWheelDown, 2, textY(0))
	ed := e.a.active()
	if ed.scrollY != 0 || ed.scrollSub != 3 {
		t.Errorf("scroll = line %d row %d, want 0/3", ed.scrollY, ed.scrollSub)
	}
	if got := e.cursor().Pos; got != (buffer.Pos{}) {
		t.Errorf("cursor moved to %+v", got)
	}
	// A click now maps through the scrolled, wrapped view.
	e.click(1, textY(0))
	if got := e.cursor().Pos; got.Col != 3*10+1 {
		t.Errorf("click after wheel = %+v, want col 31", got)
	}
}

func TestTabClickAndMiddleClick(t *testing.T) {
	e := newAppEnv(t)
	e.typ("one")
	e.command("tab.new")
	e.typ("two")
	if e.ws.Active() != 1 || len(e.a.tabHits) != 2 {
		t.Fatalf("active=%d hits=%v", e.ws.Active(), e.a.tabHits)
	}
	h0 := e.a.tabHits[0]
	e.click(h0.x0+1, 0)
	if e.ws.Active() != 0 {
		t.Errorf("click did not activate tab 0")
	}
	// A click on the gap or beyond the last tab does nothing.
	e.click(150, 0)
	if e.ws.Active() != 0 {
		t.Error("click on empty tab bar changed the tab")
	}
	h1 := e.a.tabHits[1]
	e.mouseEv(api.MousePress, api.MouseMiddle, h1.x0+1, 0, 0)
	if n := len(e.ws.Docs()); n != 1 {
		t.Fatalf("tabs after middle-click = %d", n)
	}
	if !strings.Contains(e.rows()[0], "one") {
		t.Errorf("wrong tab closed: %q", e.rows()[0])
	}
	// Middle-click in the text does nothing.
	e.mouseEv(api.MousePress, api.MouseMiddle, 3, textY(0), 0)
	if n := len(e.ws.Docs()); n != 1 {
		t.Errorf("tabs = %d", n)
	}
}

func TestMenuButtonRunsItsCommand(t *testing.T) {
	e := newAppEnv(t)
	e.send()
	w, _ := e.sc.Size()
	if !strings.HasSuffix(e.rows()[0], "≡") {
		t.Fatalf("no ≡ button on the tab bar: %q", e.rows()[0])
	}
	e.click(w-2, 0)
	if e.a.pal == nil {
		t.Fatal("clicking ≡ did not open the palette")
	}
	if !e.a.pal.CommandMode() {
		t.Error("palette is not in command mode")
	}
	// The button is not part of any tab.
	if _, ok := e.a.tabAt(w - 2); ok {
		t.Error("the button counts as a tab")
	}
}

func TestPaletteRowClickAndOutsideClick(t *testing.T) {
	e := newAppEnv(t)
	e.send(ctrlKey("p"))
	e.typ(">toggle word wrap")
	if e.a.pal == nil || len(e.a.pal.Results()) == 0 {
		t.Fatal("palette has no results")
	}
	title := e.a.pal.Results()[0].Title
	row := -1
	for y, l := range e.rows() {
		if strings.Contains(l, title) {
			row = y
		}
	}
	if row < 0 {
		t.Fatalf("result %q not on screen", title)
	}
	before := e.a.active().Wrap
	e.click(100, row)
	if e.a.pal != nil {
		t.Error("palette still open after choosing a row")
	}
	if e.a.active().Wrap == before {
		t.Error("the clicked command did not run")
	}

	e.send(ctrlKey("p"))
	e.click(0, textY(2)) // outside the box
	if e.a.pal != nil {
		t.Error("palette still open after clicking outside")
	}
	// A click inside the box on the query line keeps it open.
	e.send(ctrlKey("p"))
	e.typ(">")
	e.click(100, 1)
	if e.a.pal == nil {
		t.Error("clicking the query line closed the palette")
	}
	// The wheel moves the selection; clicks never reach the editor.
	e.wheel(api.MouseWheelDown, 100, 4)
	if e.a.pal.Selected() == 0 {
		t.Error("wheel did not move the palette selection")
	}
}

func TestMouseIgnoredWhilePromptOpen(t *testing.T) {
	e := plainEnv(t, "hello world")
	e.click(3, textY(0))
	e.command("file.save-as")
	if e.a.prompt == nil {
		t.Fatal("no prompt")
	}
	e.click(8, textY(0))
	e.wheel(api.MouseWheelDown, 8, textY(0))
	if got := e.cursor().Pos; got.Col != 3 {
		t.Errorf("a click moved the cursor to %+v while a prompt was open", got)
	}
	if e.a.prompt == nil {
		t.Error("the prompt closed")
	}
}

func TestStatusLineClickIgnored(t *testing.T) {
	e := plainEnv(t, "hello")
	e.click(2, textY(0))
	_, h := e.sc.Size()
	e.click(5, h-1)
	if got := e.cursor().Pos; got.Col != 2 {
		t.Errorf("status-line click moved the cursor to %+v", got)
	}
}

func TestToggleMouseOffIgnoresEventsAndDisablesCapture(t *testing.T) {
	e := plainEnv(t, "hello world")
	e.a.SyncMouse(e.sc)
	if !e.sc.MouseOn() {
		t.Fatal("capture is not on by default")
	}
	e.click(3, textY(0))
	e.command("view.mouse")
	if e.ws.MouseEnabled() {
		t.Fatal("still enabled")
	}
	e.a.SyncMouse(e.sc)
	if e.sc.MouseOn() {
		t.Error("capture not released")
	}
	if !strings.Contains(e.rows()[len(e.rows())-1], "Mouse off") {
		t.Errorf("no status: %q", e.rows()[len(e.rows())-1])
	}
	e.click(8, textY(0))
	if got := e.cursor().Pos; got.Col != 3 {
		t.Errorf("click moved the cursor to %+v while mouse is off", got)
	}
	e.command("view.mouse")
	e.a.SyncMouse(e.sc)
	if !e.sc.MouseOn() || !e.ws.MouseEnabled() {
		t.Error("not switched back on")
	}
	e.click(8, textY(0))
	if got := e.cursor().Pos; got.Col != 8 {
		t.Errorf("click ignored after turning the mouse on: %+v", got)
	}
}

func TestMouseChoiceIsPerPoolAndAppliedAtStartup(t *testing.T) {
	root := t.TempDir()
	dirs := state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")}
	start := func() (*app.Workspace, *App) {
		ws, err := app.Start(app.StartOptions{Dirs: dirs, Clock: app.NewFakeClock()})
		if err != nil {
			t.Fatal(err)
		}
		return ws, NewApp(ws)
	}
	runOnce := func(a *App) *api.Fake {
		sc := api.NewFake(80, 10)
		sc.Inject(ctrlKey("q"))
		if err := Run(sc, a); err != nil {
			t.Fatal(err)
		}
		return sc
	}

	ws, a := start()
	if sc := runOnce(a); !sc.MouseOn() {
		t.Error("mouse is not on by default")
	}
	a.RunCommand("view.mouse")
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}

	ws, a = start()
	defer ws.Shutdown()
	if ws.MouseEnabled() {
		t.Fatal("the choice was not kept")
	}
	if sc := runOnce(a); sc.MouseOn() {
		t.Error("capture is on at startup although the pool has it off")
	}
}
