package ui

import (
	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// rect is a rectangle of screen cells: top-left corner (x, y), width w and
// height h. Everything that draws in a region of the screen (the tab bar, the
// editor, the find bar, the search overlays) is given one and works inside it,
// so a later split pane or side tab list only has to hand out different rects.
type rect struct{ x, y, w, h int }

// contains reports whether screen cell (x, y) is inside r.
func (r rect) contains(x, y int) bool {
	return x >= r.x && x < r.x+r.w && y >= r.y && y < r.y+r.h
}

// layout is where the parts of the screen go. App.Draw computes it once per
// frame (computeLayout) and everything else reads it.
type layout struct {
	tabs rect   // the tab bar, or the side strip (list plus rule) when side is not top
	text rect   // the editor area: text rows plus its status line
	side string // app.TabsTop, TabsLeft or TabsRight: where the tabs really are
}

// Side tab list (P3-10, D-66): 24 cells of list and one cell of rule, used
// only when the terminal is at least minSideScreen columns wide.
const (
	sideListW     = 24
	sideStripW    = sideListW + 1
	minSideScreen = 60
)

// computeLayout places the tab bar on the top two rows and gives the rest of
// the screen to the editor. A test can replace it through App.layoutHook.
func (a *App) computeLayout(w, h int) layout {
	if a.layoutHook != nil {
		return a.layoutHook(w, h)
	}
	switch pos := a.WS.TabsPosition(); {
	case pos == app.TabsLeft && w >= minSideScreen:
		return layout{
			tabs: rect{0, 0, sideStripW, h},
			text: rect{sideStripW, 0, w - sideStripW, h},
			side: pos,
		}
	case pos == app.TabsRight && w >= minSideScreen:
		return layout{
			tabs: rect{w - sideStripW, 0, sideStripW, h},
			text: rect{0, 0, w - sideStripW, h},
			side: pos,
		}
	}
	return layout{
		tabs: rect{0, 0, w, headerRows},
		text: rect{0, headerRows, w, h - headerRows},
		side: app.TabsTop,
	}
}

// subScreen is a view of part of a Screen: it moves every cell by the rect's
// corner and drops anything outside the rect. Code written for "column 0, row
// 0, the whole screen" (the editor's drawing, the overlays) can draw into a
// rect unchanged, and cannot paint over its neighbours.
type subScreen struct {
	api.Screen // the real screen; Events, Show and Fini pass straight through
	r          rect
}

// view returns a Screen that is the rect r of s. A view of a view is fine.
func view(s api.Screen, r rect) api.Screen { return &subScreen{s, r} }

func (v *subScreen) Size() (int, int) { return v.r.w, v.r.h }

func (v *subScreen) SetCell(x, y int, s string, style api.Style) {
	if x < 0 || y < 0 || y >= v.r.h || x >= v.r.w {
		return
	}
	// A wide cluster must not spill into the next rect.
	if x+1 >= v.r.w && displaywidth.String(s) > 1 {
		return
	}
	v.Screen.SetCell(v.r.x+x, v.r.y+y, s, style)
}

func (v *subScreen) ShowCursor(x, y int) {
	if x < 0 || y < 0 || y >= v.r.h || x >= v.r.w {
		v.Screen.HideCursor()
		return
	}
	v.Screen.ShowCursor(v.r.x+x, v.r.y+y)
}

// Clear blanks the rect only.
func (v *subScreen) Clear() {
	for y := 0; y < v.r.h; y++ {
		for x := 0; x < v.r.w; x++ {
			v.SetCell(x, y, " ", api.StyleDefault)
		}
	}
}
