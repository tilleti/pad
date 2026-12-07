package ui

import (
	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// Vertical tabs (P3-10, D-66). With tabs on the left or right, the tab list
// is a strip of sideStripW columns: sideListW cells of list and a one-cell
// rule against the text. Row 0 of the list holds the ≡ button and row 1 a ─
// divider under it; the tabs, one per row, start on row 2. The drawer fills
// the same tabHits list as the top bar, so clicks and middle-clicks need no
// special code.
//
// Choices:
//   - The ≡ button is the only grey block, so it reads as a button and not
//     as a tab. Tabs are plain text indented two cells, so a list of rows
//     reads as separate items (grey rows touching each other read as one slab).
//   - The active tab is bold, with a coloured ▌ in its first cell, and the
//     rule opens (a blank cell) beside it, like the top bar's open box. A tab
//     that is shown in a pane that does not have the focus is drawn dim.
//   - The list scrolls only to keep the active tab visible when the active
//     tab (or the number of tabs) changes. The wheel scrolls it without
//     changing the active tab, and the next draw leaves it where it is.
//   - ▲ and ▼ in the rule column say there are more tabs above or below.

// sideHeadRows is the rows above the first tab: the ≡ button and the divider.
const sideHeadRows = 2

// sideState is the side list's scroll position.
type sideState struct {
	top    int // index of the first tab shown
	rows   int // tab rows at the last draw
	active int // the active tab at the last draw, -1 before the first
	count  int // the number of tabs at the last draw
}

// sideActive reports whether the side list is being drawn.
func (a *App) sideActive() bool { return a.lay.side == app.TabsLeft || a.lay.side == app.TabsRight }

// drawSideTabs renders the side strip r. Left: list then rule. Right: rule
// then list.
func (a *App) drawSideTabs(s api.Screen, r rect) {
	a.tabHits, a.menuX0, a.menuBtn = a.tabHits[:0], 0, rect{}
	listX, ruleX := r.x, r.x+sideListW
	if a.lay.side == app.TabsRight {
		listX, ruleX = r.x+1, r.x
	}
	ss := &a.sideTabs
	docs := a.WS.Docs()
	active := a.WS.Active()
	rows := max(r.h-sideHeadRows, 0)

	// Row 0: the ≡ button, on a grey block like the top bar's; row 1: a
	// divider that sets it apart from the tabs.
	for x := 0; x < sideListW; x++ {
		s.SetCell(listX+x, r.y, " ", api.StyleTab)
		if r.h > 1 {
			s.SetCell(listX+x, r.y+1, "─", api.StyleDim)
		}
	}
	s.SetCell(listX+1, r.y, "≡", api.StyleTab)
	a.menuX0, a.menuBtn = listX, rect{listX, r.y, menuWidth, 1}

	// Scroll: keep the active tab visible when it (or the count) changed.
	if ss.active != active || ss.count != len(docs) || ss.rows != rows {
		ss.top = max(min(ss.top, active), active-rows+1)
	}
	ss.top = max(0, min(ss.top, len(docs)-rows))
	ss.active, ss.count, ss.rows = active, len(docs), rows

	shown := map[*app.Doc]bool{} // docs in panes that do not have the focus
	if !a.panes.single() {
		for _, p := range a.panes.leaves() {
			if p != a.panes.focus {
				shown[p.doc] = true
			}
		}
	}

	for k := 0; k < rows; k++ {
		y := r.y + sideHeadRows + k
		i := ss.top + k
		rule := "│"
		if i >= len(docs) {
			s.SetCell(ruleX, y, rule, api.StyleDim)
			continue
		}
		d := docs[i]
		st := api.StyleDefault
		switch {
		case i == active:
			st = api.StyleTabActive
			rule = " " // open towards the text
		case shown[d]:
			st = api.StyleDim
		}
		for x := 0; x < sideListW; x++ {
			s.SetCell(listX+x, y, " ", st)
		}
		if i == active {
			s.SetCell(listX, y, "▌", api.StyleTabMark)
		}
		x, end := listX+2, listX+sideListW-1 // two cells of indent, one blank at the end
		if d.Unsaved() {
			s.SetCell(end-1, y, "•", st)
			end -= 2
		}
		if d.Pinned {
			s.SetCell(x, y, "▪", st)
			x += 2
		}
		putTrunc(s, x, y, d.Title(), end-x, st)
		a.tabHits = append(a.tabHits, tabHit{listX, listX + sideListW, y, i})
		s.SetCell(ruleX, y, rule, api.StyleDim)
	}
	if rows > 0 {
		if ss.top > 0 {
			s.SetCell(ruleX, r.y+sideHeadRows, "▲", api.StyleDim)
		}
		if ss.top+rows < len(docs) {
			s.SetCell(ruleX, r.y+sideHeadRows+rows-1, "▼", api.StyleDim)
		}
	}
	for y := r.y; y < r.y+min(sideHeadRows, r.h); y++ {
		s.SetCell(ruleX, y, "│", api.StyleDim)
	}
}

// sideWheel scrolls the side list by n rows when the pointer is over it, and
// reports whether it was.
func (a *App) sideWheel(x, y, n int) bool {
	if !a.sideActive() || !a.lay.tabs.contains(x, y) {
		return false
	}
	ss := &a.sideTabs
	ss.top = max(0, min(ss.top+n, ss.count-ss.rows))
	return true
}

// setTabsPos is View: Tabs on Top / Left / Right.
func (a *App) setTabsPos(pos string) {
	if err := a.WS.SetTabsPosition(pos); err != nil {
		a.WS.Status = "Could not save the tab position: " + err.Error()
	} else {
		a.WS.Status = "Tabs on " + pos
		if pos != app.TabsTop && a.scrW > 0 && a.scrW < minSideScreen {
			a.WS.Status += " (the top bar is used below 60 columns)"
		}
	}
	a.click.ok = false
	a.sideTabs.active = -1 // scroll to the active tab at the next draw
	a.refreshPanes()
}

func tabCommands() []Command {
	set := func(pos string) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				e.app.setTabsPos(pos)
			}
		}
	}
	return []Command{
		{"view.tabs-top", "View: Tabs on Top", set(app.TabsTop)},
		{"view.tabs-left", "View: Tabs on Left", set(app.TabsLeft)},
		{"view.tabs-right", "View: Tabs on Right", set(app.TabsRight)},
	}
}
