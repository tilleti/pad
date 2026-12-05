package ui

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// --- the tree on its own (no terminal, no documents) ---

func TestPaneTreeSplitAndRects(t *testing.T) {
	tr := newPaneTree(nil)
	a := tr.root
	b := tr.split(a, splitRight)
	tr.place(rect{0, 2, 81, 20})
	if a.rect != (rect{0, 2, 40, 20}) || b.rect != (rect{41, 2, 40, 20}) {
		t.Errorf("rects = %+v, %+v", a.rect, b.rect)
	}
	if len(tr.dividers) != 1 || tr.dividers[0] != (rect{40, 2, 1, 20}) {
		t.Errorf("dividers = %+v", tr.dividers)
	}
	// Split the right pane downwards.
	c := tr.split(b, splitDown)
	tr.place(rect{0, 2, 81, 20})
	if b.rect != (rect{41, 2, 40, 10}) || c.rect != (rect{41, 12, 40, 10}) {
		t.Errorf("down rects = %+v, %+v", b.rect, c.rect)
	}
	if a.rect.w != 40 {
		t.Errorf("left pane width = %d: a split across must not change it", a.rect.w)
	}
	if got := len(tr.leaves()); got != 3 {
		t.Errorf("leaves = %d", got)
	}
}

func TestPaneTreeThreeInARowAreEqual(t *testing.T) {
	tr := newPaneTree(nil)
	b := tr.split(tr.root, splitRight)
	c := tr.split(b, splitRight)
	tr.place(rect{0, 0, 62, 10})
	ls := tr.leaves()
	if ls[2] != c {
		t.Fatal("leaf order")
	}
	// 62 columns: two dividers leave 60, a third each.
	for i, l := range ls {
		if l.rect.w != 20 {
			t.Errorf("pane %d width = %d, want 20", i, l.rect.w)
		}
	}
}

func TestPaneTreeCloseAndFocusOrder(t *testing.T) {
	tr := newPaneTree(nil)
	a := tr.root
	b := tr.split(a, splitRight)
	c := tr.split(b, splitDown)
	tr.focus = a
	if tr.step(1) != b || tr.step(-1) != c {
		t.Error("next/previous from the first pane")
	}
	tr.focus = c
	if tr.step(1) != a {
		t.Error("next wraps to the first pane")
	}
	if !tr.remove(c) {
		t.Fatal("remove c")
	}
	if tr.focus != b {
		t.Errorf("focus after closing c should go to its sibling b")
	}
	if !tr.remove(b) || tr.root != a || !a.leaf() || a.parent != nil {
		t.Error("closing b leaves a as the only pane")
	}
	if tr.remove(a) {
		t.Error("the last pane cannot be closed")
	}
}

func TestPaneTreeMinimumSizes(t *testing.T) {
	// 41 columns split into two 20s; 40 cannot.
	for _, tc := range []struct {
		w, h int
		dir  splitDir
		ok   bool
	}{
		{41, 10, splitRight, true},
		{40, 10, splitRight, false},
		{80, 10, splitDown, true},
		{80, 9, splitDown, false},
	} {
		tr := newPaneTree(nil)
		tr.split(tr.root, tc.dir)
		tr.place(rect{0, 0, tc.w, tc.h})
		if got := !tr.tooSmall(); got != tc.ok {
			t.Errorf("%dx%d dir %d: allowed = %v, want %v", tc.w, tc.h, tc.dir, got, tc.ok)
		}
	}
}

func TestPaneTreeTinyScreenNeverNegative(t *testing.T) {
	tr := newPaneTree(nil)
	b := tr.split(tr.root, splitRight)
	tr.split(b, splitDown)
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {3, 2}, {10, 3}} {
		tr.place(rect{0, 2, sz[0], sz[1]})
		for _, l := range tr.leaves() {
			if l.rect.w < 0 || l.rect.h < 0 {
				t.Errorf("%v: negative rect %+v", sz, l.rect)
			}
		}
	}
}

// --- through the App ---

// paneEnv is an appEnv on a screen big enough to split both ways.
func paneEnv(t *testing.T) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(100, 20)
	e.send()
	return e
}

func (e *appEnv) cmd(id string) {
	e.t.Helper()
	e.a.RunCommand(id)
	e.send()
}

// text returns the text of the cells of screen row y between x0 and x1.
func (e *appEnv) cells(y, x0, x1 int) string {
	r := []rune(e.rows()[y] + strings.Repeat(" ", 300)) // rows may be trimmed
	return string(r[x0:x1])
}

func TestSplitRightSharesTextButNotCursor(t *testing.T) {
	e := paneEnv(t)
	e.typ("one\ntwo\nthree")
	e.cmd("view.split-right")
	ls := e.a.panes.leaves()
	if len(ls) != 2 || e.a.panes.focus != ls[1] {
		t.Fatalf("panes = %d, focus on new pane = %v", len(ls), e.a.panes.focus == ls[1])
	}
	if ls[0].doc != ls[1].doc {
		t.Fatal("the new pane shows the same buffer")
	}
	left, right := ls[0].rect, ls[1].rect
	// Move the right pane's cursor to the top and type there.
	e.send(key(api.KeyUp, 0), key(api.KeyUp, 0), key(api.KeyUp, 0), key(api.KeyHome, 0))
	e.typ("X")
	if got := e.cells(headerRows, right.x, right.x+4); got != "Xone" {
		t.Errorf("right pane first row = %q", got)
	}
	if got := e.cells(headerRows, left.x, left.x+4); got != "Xone" {
		t.Errorf("left pane shows the same text: first row = %q", got)
	}
	// The left pane's cursor stayed at the end of "three" (line 3).
	e.cmd("view.focus-prev")
	if c := e.cursor(); c.Pos.Line != 2 || c.Pos.Col != 5 {
		t.Errorf("left pane cursor = %+v, want line 2 col 5", c.Pos)
	}
	e.cmd("view.focus-next")
	if c := e.cursor(); c.Pos.Line != 0 || c.Pos.Col != 1 {
		t.Errorf("right pane cursor = %+v, want line 0 col 1", c.Pos)
	}
	// Undo is the buffer's: one step back removes the X in both.
	e.send(ctrlKey("z"))
	if got := e.cells(headerRows, left.x, left.x+3); got != "one" {
		t.Errorf("after undo left row = %q", got)
	}
}

func TestTypingKeepsOneUndoStepAcrossDraws(t *testing.T) {
	e := paneEnv(t)
	e.cmd("view.split-right")
	e.typ("hello") // each key is followed by a draw that swaps cursors
	e.send(ctrlKey("z"))
	if got := e.ws.ActiveDoc().Buf.Line(0); got != "" {
		t.Errorf("one undo should remove all of %q, left %q", "hello", got)
	}
}

func TestSwitchingTabsInOnePaneLeavesTheOther(t *testing.T) {
	e := paneEnv(t)
	e.typ("first tab")
	e.cmd("view.split-right")
	e.send(ctrlKey("n"))
	e.typ("second tab")
	ls := e.a.panes.leaves()
	if ls[0].doc == ls[1].doc {
		t.Fatal("the right pane should show the new tab")
	}
	if got := e.cells(headerRows, ls[0].rect.x, ls[0].rect.x+9); got != "first tab" {
		t.Errorf("left pane = %q", got)
	}
	if got := e.cells(headerRows, ls[1].rect.x, ls[1].rect.x+10); got != "second tab" {
		t.Errorf("right pane = %q", got)
	}
	// Alt+1 picks the first tab into the focused (right) pane.
	e.send(altKey("1"))
	if ls[1].doc != ls[0].doc {
		t.Error("Alt+1 shows the first tab in the focused pane")
	}
}

func TestClickFocusesPaneAndPlacesCursor(t *testing.T) {
	e := paneEnv(t)
	e.typ("alpha beta")
	e.cmd("view.split-right")
	ls := e.a.panes.leaves()
	// Click the left pane at column 3 of its first row.
	e.click(ls[0].rect.x+3, headerRows)
	if e.a.panes.focus != ls[0] {
		t.Fatal("click did not focus the left pane")
	}
	if c := e.cursor(); c.Pos.Col != 3 {
		t.Errorf("click placed cursor at col %d, want 3", c.Pos.Col)
	}
	// The other pane keeps its own cursor (the end of the line).
	e.click(ls[1].rect.x+1, headerRows)
	e.cmd("view.focus-prev")
	if c := e.cursor(); c.Pos.Col != 3 {
		t.Errorf("left cursor = %d after the round trip, want 3", c.Pos.Col)
	}
}

func TestWheelScrollsPaneUnderPointer(t *testing.T) {
	e := paneEnv(t)
	e.typ(strings.Repeat("line\n", 40))
	e.cmd("view.split-right")
	ls := e.a.panes.leaves()
	e.wheel(api.MouseWheelUp, ls[0].rect.x+1, headerRows+1)
	if e.a.panes.focus != ls[1] {
		t.Error("the wheel must not move focus")
	}
	l, r := e.a.paneEditor(ls[0], ls[0].doc), e.a.paneEditor(ls[1], ls[1].doc)
	if l.scrollY == r.scrollY {
		t.Errorf("only the left pane should scroll: %d vs %d", l.scrollY, r.scrollY)
	}
}

func TestClosePaneKeepsTheTab(t *testing.T) {
	e := paneEnv(t)
	e.typ("keep me")
	e.cmd("view.split-down")
	e.send(ctrlKey("n"))
	e.typ("other")
	e.cmd("view.close-pane")
	if got := len(e.a.panes.leaves()); got != 1 {
		t.Fatalf("panes = %d after close", got)
	}
	if got := len(e.ws.Docs()); got != 2 {
		t.Errorf("tabs = %d, the closed pane's tab must stay open", got)
	}
	e.cmd("view.close-pane")
	if e.ws.Status != "Only one pane" || len(e.a.panes.leaves()) != 1 {
		t.Errorf("closing the last pane: status %q", e.ws.Status)
	}
}

func TestSplitRefusedOnSmallScreen(t *testing.T) {
	e := newAppEnv(t)
	e.sc.SetSize(40, 20)
	e.send()
	e.cmd("view.split-right")
	if len(e.a.panes.leaves()) != 1 || !strings.Contains(e.ws.Status, "Not enough room") {
		t.Errorf("panes = %d, status %q", len(e.a.panes.leaves()), e.ws.Status)
	}
	e.sc.SetSize(100, 9)
	e.send()
	e.cmd("view.split-down")
	if len(e.a.panes.leaves()) != 1 {
		t.Error("split down on 9 rows should be refused (7 text rows + 2 header)")
	}
}

func TestShrinkingTheTerminalDoesNotCrash(t *testing.T) {
	e := paneEnv(t)
	e.cmd("view.split-right")
	e.cmd("view.split-down")
	for _, sz := range [][2]int{{30, 8}, {5, 3}, {1, 1}, {0, 0}, {100, 20}} {
		e.sc.SetSize(sz[0], sz[1])
		e.send()
		e.typ("x")
	}
}

func TestEachPaneHasItsOwnStatusLine(t *testing.T) {
	e := paneEnv(t)
	e.typ("hi")
	e.cmd("view.split-right")
	ls := e.a.panes.leaves()
	y := ls[0].rect.y + ls[0].rect.h - 1
	for _, l := range ls {
		if !strings.Contains(e.cells(y, l.rect.x, l.rect.x+l.rect.w), "1:") {
			t.Errorf("pane at x=%d has no status line", l.rect.x)
		}
	}
	// The divider column holds a line in the text rows.
	if e.cells(headerRows, ls[0].rect.x+ls[0].rect.w, ls[1].rect.x) != "│" {
		t.Errorf("divider = %q", e.cells(headerRows, ls[0].rect.x+ls[0].rect.w, ls[1].rect.x))
	}
	// The focused pane's status line has its own look.
	if e.sc.StyleAt(ls[1].rect.x+1, y) == e.sc.StyleAt(ls[0].rect.x+1, y) {
		t.Error("focused and unfocused status lines should differ")
	}
}

func TestClosingTabShownInTwoPanes(t *testing.T) {
	e := paneEnv(t)
	e.typ("a")
	e.send(ctrlKey("n"))
	e.typ("b")
	e.cmd("view.split-right") // both panes show tab 2
	e.send(ctrlKey("w"))
	for i, l := range e.a.panes.leaves() {
		if l.doc != e.ws.ActiveDoc() {
			t.Errorf("pane %d should show the tab that became active", i)
		}
	}
	if len(e.a.panes.leaves()) != 2 {
		t.Error("closing a tab must not close panes")
	}
}

func TestFindBarBelongsToFocusedPane(t *testing.T) {
	e := paneEnv(t)
	e.typ("needle in hay")
	e.cmd("view.split-right")
	e.send(ctrlKey("f"))
	ls := e.a.panes.leaves()
	right := ls[1].rect
	found := false
	for y := right.y; y < right.y+right.h-1; y++ {
		if strings.Contains(e.cells(y, right.x, right.x+right.w), "Find:") {
			found = true
		}
		if strings.Contains(e.cells(y, ls[0].rect.x, ls[0].rect.x+ls[0].rect.w), "Find:") {
			t.Error("find bar drawn in the unfocused pane")
		}
	}
	if !found {
		t.Error("no find bar in the focused pane")
	}
	// Moving focus closes it.
	e.cmd("view.focus-prev")
	if e.a.find.bar != nil {
		t.Error("find bar should close when focus moves")
	}
}

func TestPanesPaletteCommandsExist(t *testing.T) {
	have := map[string]bool{}
	for _, c := range Commands() {
		have[c.Title] = true
	}
	for _, title := range []string{"View: Split Right", "View: Split Down", "View: Close Pane", "View: Focus Next Pane", "View: Focus Previous Pane"} {
		if !have[title] {
			t.Errorf("no command %q", title)
		}
	}
}

// --- session ---

func TestLayoutSurvivesRestart(t *testing.T) {
	e := paneEnv(t)
	e.typ("one")
	e.send(ctrlKey("n"))
	e.typ("two")
	e.cmd("view.split-right")
	e.send(altKey("1")) // right pane shows tab 1, left shows tab 2
	e.cmd("view.split-down")
	wantTabs := []*app.Doc{}
	for _, l := range e.a.panes.leaves() {
		wantTabs = append(wantTabs, l.doc)
	}
	if err := e.ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	ws2, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(e.root, "pool"), State: filepath.Join(e.root, "state")},
		Clock: e.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws2.Shutdown() })
	a2 := NewApp(ws2)
	a2.Draw(e.sc)
	ls := a2.panes.leaves()
	if len(ls) != 3 {
		t.Fatalf("restored %d panes, want 3", len(ls))
	}
	if a2.panes.root.dir != splitRight || a2.panes.root.kids[1].dir != splitDown {
		t.Error("split directions were not restored")
	}
	if a2.panes.focus != ls[2] {
		t.Error("focus was not restored")
	}
	if ls[0].doc.ID != wantTabs[0].ID || ls[1].doc.ID != wantTabs[1].ID || ls[2].doc.ID != wantTabs[2].ID {
		t.Error("the tab each pane shows was not restored")
	}
	if ws2.ActiveDoc() != ls[2].doc {
		t.Error("the focused pane's tab should be the active tab")
	}
}

func TestOldSessionWithoutLayoutIsOnePane(t *testing.T) {
	e := paneEnv(t)
	e.typ("one")
	e.send(ctrlKey("n"))
	e.typ("two")
	e.ws.Flush()
	if err := e.ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(e.root, "state")
	// The session of a single pane has no layout key at all.
	data := readSession(t, path)
	if strings.Contains(data, `"layout"`) {
		t.Fatalf("single pane session should omit layout: %s", data)
	}
	ws2, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(e.root, "pool"), State: path},
		Clock: e.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws2.Shutdown() })
	a2 := NewApp(ws2)
	if len(a2.panes.leaves()) != 1 || a2.panes.focus.doc != ws2.ActiveDoc() {
		t.Error("an old session restores to one pane on the active tab")
	}
}

// readSession returns the session file(s) under the state folder.
func readSession(t *testing.T, stateRoot string) string {
	t.Helper()
	var out string
	err := filepath.WalkDir(stateRoot, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() == "session.json" {
			b, rerr := os.ReadFile(p)
			if rerr != nil {
				return rerr
			}
			out += string(b)
		}
		return err
	})
	if err != nil || out == "" {
		t.Fatalf("no session file under %s (%v)", stateRoot, err)
	}
	return out
}

func TestLayoutJSONRoundTrip(t *testing.T) {
	l := &app.PaneLayout{Split: "right",
		A: &app.PaneLayout{Tab: &app.TabRef{Kind: "scratch", ID: "abc"}},
		B: &app.PaneLayout{Split: "down",
			A: &app.PaneLayout{Tab: &app.TabRef{Kind: "file", Path: "/x"}, Focus: true},
			B: &app.PaneLayout{}}}
	data, err := json.Marshal(l)
	if err != nil {
		t.Fatal(err)
	}
	var back app.PaneLayout
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	again, _ := json.Marshal(&back)
	if string(data) != string(again) {
		t.Errorf("round trip changed the layout:\n%s\n%s", data, again)
	}
}

// TestSplitKeys: Ctrl+] splits right and Alt+O focuses the next pane (D-70),
// the two candidates that arrive in Ghostty, VS Code and Terminal.app.
func TestSplitKeys(t *testing.T) {
	e := paneEnv(t)
	e.typ("one")
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "]", Mods: api.ModCtrl})
	ls := e.a.panes.leaves()
	if len(ls) != 2 || e.a.panes.focus != ls[1] {
		t.Fatalf("Ctrl+]: panes = %d, focus on new pane = %v", len(ls), len(ls) == 2 && e.a.panes.focus == ls[1])
	}
	e.send(altKey("o"))
	if e.a.panes.focus != ls[0] {
		t.Error("Alt+O should focus the other pane")
	}
	e.send(altKey("o"))
	if e.a.panes.focus != ls[1] {
		t.Error("Alt+O should wrap around")
	}
	if KeyHint("view.split-right") != "Ctrl+]" || KeyHint("view.focus-next") != "Alt+O" {
		t.Errorf("hints %q %q", KeyHint("view.split-right"), KeyHint("view.focus-next"))
	}
}
