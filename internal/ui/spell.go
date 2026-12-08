package ui

import (
	"fmt"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Spelling: Suggestions…, Add to Dictionary and Ignore in This Session
// (P4-16). The commands work on the misspelled word at the cursor, found
// through the problems list (so they work the same for the built-in checker
// and for Harper). Suggestions open a small list over the top rows of the
// text area, like the Go to Definition list: the replacements, then "Add to
// Dictionary" and "Ignore in This Session". Enter on a replacement rewrites
// the word as one undo step.

// spellRow is one line of the suggestions list.
type spellRow struct {
	label string
	kind  int // spellReplace, spellAdd or spellIgnore
	text  string
}

const (
	spellReplace = iota
	spellAdd
	spellIgnore
)

type spellPicker struct {
	doc    *app.Doc
	target app.SpellTarget
	ver    uint64 // buffer version the target was found at
	rows   []spellRow
	sel    int
	top    int
	page   int
	listY  int
}

// spellWordAtCursor finds the misspelling at the cursor, or says there is none.
func (a *App) spellWordAtCursor() (*app.Doc, app.SpellTarget, bool) {
	e := a.active()
	d := a.WS.ActiveDoc()
	t, ok := a.WS.SpellTargetAt(d, e.Buf.Cursor().Pos)
	if !ok {
		a.WS.Status = "No spelling problem here"
	}
	return d, t, ok
}

// spellSuggestions is Spelling: Suggestions….
func (a *App) spellSuggestions() {
	d, t, ok := a.spellWordAtCursor()
	if !ok {
		return
	}
	a.spkReq++
	id, ver := a.spkReq, d.Buf.Version()
	a.WS.SpellSuggest(d, t, func(words []string) {
		if id != a.spkReq || a.WS.ActiveDoc() != d || a.modalOpen() {
			return
		}
		p := &spellPicker{doc: d, target: t, ver: ver}
		for _, w := range words {
			p.rows = append(p.rows, spellRow{label: w, kind: spellReplace, text: w})
		}
		p.rows = append(p.rows,
			spellRow{label: "Add to Dictionary", kind: spellAdd},
			spellRow{label: "Ignore in This Session", kind: spellIgnore})
		a.hov = nil
		a.spk = p
	})
}

// spellAdd is Spelling: Add to Dictionary.
func (a *App) spellAdd() {
	if _, t, ok := a.spellWordAtCursor(); ok {
		a.WS.SpellAddWord(t.Word)
	}
}

// spellIgnore is Spelling: Ignore in This Session.
func (a *App) spellIgnore() {
	if _, t, ok := a.spellWordAtCursor(); ok {
		a.WS.SpellIgnore(t.Word)
	}
}

func (p *spellPicker) move(n int) { p.sel = max(0, min(p.sel+n, len(p.rows)-1)) }

// spkChoose runs the selected row.
func (a *App) spkChoose() {
	p := a.spk
	a.spk = nil
	if p == nil || p.sel < 0 || p.sel >= len(p.rows) {
		return
	}
	r := p.rows[p.sel]
	switch r.kind {
	case spellAdd:
		a.WS.SpellAddWord(p.target.Word)
	case spellIgnore:
		a.WS.SpellIgnore(p.target.Word)
	default:
		if a.WS.ActiveDoc() != p.doc || p.doc.Buf.Version() != p.ver {
			a.WS.Status = "The text changed; ask for suggestions again"
			return
		}
		p.doc.Buf.ReplaceRanges([]buffer.Replacement{{From: p.target.Start, To: p.target.End, Text: r.text}})
	}
}

func (a *App) spkKey(ev api.KeyEvent) Action {
	p := a.spk
	switch ev.Key {
	case api.KeyEsc:
		a.spk = nil
	case api.KeyEnter:
		a.spkChoose()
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
		p.sel = len(p.rows) - 1
	}
	return ActionNone
}

func (a *App) spkMouse(ev api.MouseEvent) Action {
	p := a.spk
	fr := a.focusRect()
	ev.X -= fr.x
	ev.Y -= fr.y
	switch {
	case ev.Button == api.MouseWheelUp:
		p.move(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		p.move(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		if i := p.top + ev.Y - p.listY; ev.Y >= p.listY && ev.Y < p.listY+p.page && i < len(p.rows) {
			p.sel = i
			a.spkChoose()
		} else {
			a.spk = nil
		}
	}
	return ActionNone
}

// spkDraw draws the list over the top rows of the text area.
func (a *App) spkDraw(s api.Screen, w, h int) {
	p := a.spk
	if p == nil || h < 4 || w < 20 {
		return
	}
	p.page = min(len(p.rows), h-3)
	p.listY = 1
	p.sel = max(0, min(p.sel, len(p.rows)-1))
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
	title := fmt.Sprintf(" Spelling: %q   Enter chooses, Esc closes", p.target.Word)
	putString(s, 0, 0, fit(title, w, false), w, api.StyleDim)
	for i := 0; i < p.page; i++ {
		j := p.top + i
		y := p.listY + i
		st := api.StyleDefault
		if p.rows[j].kind != spellReplace {
			st = api.StyleDim
		}
		if j == p.sel {
			st = api.StyleReverse
			for x := 0; x < w; x++ {
				s.SetCell(x, y, " ", st)
			}
		}
		putString(s, 1, y, fit(p.rows[j].label, w-2, false), w, st)
	}
}

func spellCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"spell.suggest", "Spelling: Suggestions…", on((*App).spellSuggestions)},
		{"spell.add", "Spelling: Add to Dictionary", on((*App).spellAdd)},
		{"spell.ignore", "Spelling: Ignore in This Session", on((*App).spellIgnore)},
	}
}
