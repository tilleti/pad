package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Code: Go to Definition, Code: Go Back and Code: Go Forward (P4-14).
//
// One target opens at once; several open a small list (path:line and the
// line's text) to choose from; none says "No definition found". The cursor
// goes to the start of the target (nothing is selected) and the line is
// scrolled to about the middle of the text area. A jump records where it
// started (the jump list lives in app.Workspace); Go Back returns there.

// defPicker is the list shown for several definitions.
type defPicker struct {
	origin *app.Doc // where the request was made
	from   buffer.Pos
	items  []app.LSPTarget
	labels []string // "path:line", per item
	sel    int
	top    int
	page   int
	listY  int // first list row in text-rect coordinates at the last draw
}

// goDefinition is Code: Go to Definition.
func (a *App) goDefinition() {
	e := a.active()
	d := a.WS.ActiveDoc()
	pos := e.Buf.Cursor().Pos
	a.defReq++
	id := a.defReq
	a.WS.RequestDefinition(d, pos, func(ts []app.LSPTarget, err error) {
		if id != a.defReq || a.WS.ActiveDoc() != d || a.modalOpen() {
			return
		}
		switch {
		case err != nil:
			a.codeError(err)
		case len(ts) == 0:
			a.WS.Status = "No definition found"
		case len(ts) == 1:
			a.jumpTo(d, pos, ts[0])
		default:
			a.hov = nil
			a.dp = a.newDefPicker(d, pos, ts)
		}
	})
}

// jumpTo opens target t and records the origin (d at from) on success.
func (a *App) jumpTo(d *app.Doc, from buffer.Pos, t app.LSPTarget) {
	nd, err := a.WS.OpenTarget(t)
	if err != nil {
		a.WS.Status = "Cannot open " + t.Path + ": " + err.Error()
		return
	}
	if nd != d || t.Start != from { // jumping onto yourself is not worth a Go Back
		a.WS.JumpPush(d, from)
	}
	a.showAt(nd, t.Start)
}

// showAt puts the cursor of the (already active) tab d at pos and scrolls so
// that line is near the middle of the text area.
func (a *App) showAt(d *app.Doc, pos buffer.Pos) {
	e := a.active() // syncs the panes first: the cursor handover must come before ours
	e.Buf.SetCursor(e.Buf.CursorAt(pos))
	h := a.focusRect().h - 1 - e.reserve
	if h <= 0 {
		h = e.viewH
	}
	e.scrollY = max(0, min(pos.Line-h/2, e.Buf.LineCount()-1))
	e.scrollSub = 0
	e.pinned = false
}

func (a *App) goBack() {
	a.jumpStep("Nothing to go back to", a.WS.JumpBack)
}

func (a *App) goForward() {
	a.jumpStep("Nothing to go forward to", a.WS.JumpForward)
}

func (a *App) jumpStep(empty string, step func(*app.Doc, buffer.Pos) (*app.Doc, buffer.Pos, bool)) {
	a.hov = nil
	e := a.active()
	nd, pos, ok := step(a.WS.ActiveDoc(), e.Buf.Cursor().Pos)
	if !ok {
		a.WS.Status = empty
		return
	}
	a.showAt(nd, pos)
}

// --- the list for several targets ---

func (a *App) newDefPicker(origin *app.Doc, from buffer.Pos, ts []app.LSPTarget) *defPicker {
	home, _ := os.UserHomeDir()
	p := &defPicker{origin: origin, from: from, items: ts}
	for _, t := range ts {
		p.labels = append(p.labels, fmt.Sprintf("%s:%d", a.targetName(t, home), t.Start.Line+1))
	}
	return p
}

// targetName is how a target's file is shown: a scratch by its title, a file
// by the shortest of its absolute path, its path from the folder PAD works
// in (a.cwd) and its path from the home folder (~/...).
func (a *App) targetName(t app.LSPTarget, home string) string {
	if t.ScratchID != "" {
		if t.Doc != nil {
			return "scratch " + t.Doc.Title()
		}
		return "scratch " + filepath.Base(t.Path)
	}
	return shortPath(t.Path, a.cwd, home)
}

// shortPath returns the shortest of path, path relative to base, and path
// under home written as ~/...
func shortPath(path, base, home string) string {
	best := path
	if base != "" {
		if r, err := filepath.Rel(base, path); err == nil && !strings.HasPrefix(r, "..") && len(r) < len(best) {
			best = r
		}
	}
	if home != "" {
		if r, err := filepath.Rel(home, path); err == nil && !strings.HasPrefix(r, "..") {
			if h := "~" + string(filepath.Separator) + r; len(h) < len(best) {
				best = h
			}
		}
	}
	return best
}

func (p *defPicker) move(n int) { p.sel = max(0, min(p.sel+n, len(p.items)-1)) }

func (a *App) closeDefPicker() { a.dp = nil }

// choose opens the selected target.
func (a *App) defPickChoose() {
	p := a.dp
	a.dp = nil
	if p.sel < 0 || p.sel >= len(p.items) {
		return
	}
	a.jumpTo(p.origin, p.from, p.items[p.sel])
}

// defPickKey handles one key while the list is open.
func (a *App) defPickKey(ev api.KeyEvent) Action {
	p := a.dp
	switch ev.Key {
	case api.KeyEsc:
		a.dp = nil
	case api.KeyEnter:
		a.defPickChoose()
	case api.KeyUp:
		p.move(-1)
	case api.KeyDown:
		p.move(1)
	case api.KeyPgUp:
		p.move(-max(p.page, 1))
	case api.KeyPgDn:
		p.move(max(p.page, 1))
	case api.KeyHome:
		p.sel = 0
	case api.KeyEnd:
		p.sel = len(p.items) - 1
	}
	return ActionNone
}

// defPickMouse: a click on a row opens it, the wheel moves the selection, a
// click outside the list closes it.
func (a *App) defPickMouse(ev api.MouseEvent) Action {
	p := a.dp
	fr := a.focusRect()
	ev.X -= fr.x
	ev.Y -= fr.y
	switch {
	case ev.Button == api.MouseWheelUp:
		p.move(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		p.move(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		if i := p.top + ev.Y - p.listY; ev.Y >= p.listY && ev.Y < p.listY+p.page && i < len(p.items) {
			p.sel = i
			a.defPickChoose()
		} else {
			a.dp = nil
		}
	}
	return ActionNone
}

// dpDraw draws the list over the top rows of the text area (s is a view of
// that rect).
func (a *App) dpDraw(s api.Screen, w, h int) {
	p := a.dp
	if p == nil || h < 4 || w < 20 {
		return
	}
	p.page = min(len(p.items), h-3)
	p.listY = 1
	p.sel = max(0, min(p.sel, len(p.items)-1))
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+p.page {
		p.top = p.sel - p.page + 1
	}
	for y := 0; y < p.page+1; y++ {
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", api.StyleDefault)
		}
	}
	putString(s, 0, 0, fit(" Definitions   Enter opens, Esc closes", w, false), w, api.StyleDim)
	lw := 0
	for _, l := range p.labels {
		lw = max(lw, len([]rune(l)))
	}
	lw = min(lw, w/2)
	for i := 0; i < p.page; i++ {
		j := p.top + i
		y := p.listY + i
		st := api.StyleDefault
		if j == p.sel {
			st = api.StyleReverse
			for x := 0; x < w; x++ {
				s.SetCell(x, y, " ", st)
			}
		}
		putString(s, 1, y, fit(p.labels[j], lw, true), w, st)
		x := 1 + lw + 2
		putString(s, x, y, fit(strings.TrimSpace(p.items[j].LineText), max(w-x-1, 0), false), w, st)
	}
}
