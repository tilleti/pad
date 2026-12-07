// Package ui implements the editor view and, in later PRs, tabs, palette and
// splits. It must not import tcell: it talks to the terminal only through
// internal/term/api, which CI enforces.
package ui

import (
	"fmt"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Action tells the run loop what to do after an event.
type Action int

// Actions.
const (
	ActionNone Action = iota
	ActionQuit
)

const statusHint = "Ctrl+P then > for commands"

// Editor is the view of one buffer: the text plus scroll state. It is the
// unit the tab bar will hold several of.
type Editor struct {
	Buf    *buffer.Buffer
	Title  string // shown in the status bar
	Tag    string // "#label" of a labelled scratch, shown after the title
	Notice string // extra status text, e.g. "[read-only]"
	// NoDirty hides the "•" unsaved mark (scratches save themselves).
	NoDirty bool

	// Wrap turns on soft word wrap (D-46). Unless the user toggled it on
	// this tab (wrapToggled), the App sets it from the document's extension.
	Wrap        bool
	wrapToggled bool

	scrollY   int // first visible line
	scrollSub int // with Wrap: first visible row within that line
	scrollX   int // first visible display column (0 with Wrap)

	// The column that wrapped Up/Down keep, valid while the cursor is
	// still where the last vertical move put it.
	goalSet bool
	goalPos buffer.Pos
	goalX   int
	viewW   int // text area size as of the last Draw
	viewH   int
	reserve int         // rows between the text and the status line that the App draws on (the find bar)
	hl      *highlights // find matches to colour, nil when the find bar is closed
	syn     *synState   // syntax highlighting, nil until the App sets it up (syntax.go)
	synOff  bool        // the user turned highlighting off for this tab
	curSyn  lineSyn     // the line being drawn, see synStyle

	// Problems (P4-12): the App sets probs and diagMsg before each draw.
	probs    *app.ProblemList // underlined ranges; nil or empty draws none
	diagMsg  string           // message of the problem under the cursor, "" for none
	curUnder lineUnder        // the line being drawn
	uProbs   []app.Problem    // scratch space for underFor
	uSegs    []uSeg
	rect     rect // screen cells this editor (text and status line) occupied at the last Draw

	// cur is this editor's own cursor while another pane's editor on the same
	// buffer holds the focus (see App.syncPanes); curValid says it was set.
	cur      buffer.Cursor
	curValid bool
	statusSt api.Style // look of the status line; StyleDefault (0) means StyleDim

	// pinned: the wheel scrolled the view away from the cursor, so Draw must
	// not scroll it back. Any key, paste, command or click clears it.
	pinned bool

	mouse mouseState // drag in progress, see mouse.go
	quit  bool
	app   *App      // the tabbed app this editor belongs to; nil when standalone
	clip  Clipboard // used only when app is nil
}

// NewEditor returns an Editor over buf.
func NewEditor(buf *buffer.Buffer) *Editor {
	return &Editor{Buf: buf, Title: "Untitled", viewW: 80, viewH: 23}
}

// HandleKey runs the command bound to ev, or types ev's text when no command
// is bound and no command modifier is held.
func (e *Editor) HandleKey(ev api.KeyEvent) Action {
	e.pinned = false
	if id, ok := keyIndex[chordOf(ev)]; ok {
		e.run(id)
	} else if ev.Key == api.KeyRune && ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0 {
		if text := printable(ev.Text); text != "" {
			e.Buf.Type(text)
		}
	}
	return e.action()
}

// HandlePaste inserts pasted text as a single undo step.
func (e *Editor) HandlePaste(text string) {
	e.pinned = false
	if text != "" {
		e.Buf.Type(text)
	}
}

// RunCommand runs a command by ID (the entry point for the future palette).
func (e *Editor) RunCommand(id string) Action {
	e.run(id)
	return e.action()
}

func (e *Editor) run(id string) {
	e.pinned = false
	if c, ok := byID[id]; ok {
		c.Run(e)
	}
}

func (e *Editor) action() Action {
	if e.quit {
		return ActionQuit
	}
	return ActionNone
}

// printable drops control characters from typed text.
func printable(s string) string {
	for _, r := range s {
		if unicode.IsControl(r) {
			out := make([]rune, 0, len(s))
			for _, r := range s {
				if !unicode.IsControl(r) {
					out = append(out, r)
				}
			}
			return string(out)
		}
	}
	return s
}

func (e *Editor) pageSize() int {
	if e.viewH < 2 {
		return 1
	}
	return e.viewH - 1
}

// cellWidth is the display width of a cluster starting at display column x.
func (e *Editor) cellWidth(cluster string, x int) int {
	if cluster == "\t" {
		tw := e.Buf.TabWidth()
		return tw - x%tw
	}
	return displaywidth.String(cluster)
}

// ensureVisible scrolls so the cursor is inside the text area.
func (e *Editor) ensureVisible() {
	if e.Wrap {
		e.ensureVisibleWrapped()
		return
	}
	e.scrollSub = 0
	cur := e.Buf.Cursor().Pos
	if e.viewH > 0 {
		if cur.Line < e.scrollY {
			e.scrollY = cur.Line
		}
		if cur.Line >= e.scrollY+e.viewH {
			e.scrollY = cur.Line - e.viewH + 1
		}
	}
	if e.scrollY < 0 {
		e.scrollY = 0
	}
	dcol := e.Buf.DisplayCol(cur)
	cw := 1
	if rest := e.Buf.Line(cur.Line)[cur.Col:]; rest != "" {
		it := graphemes.FromString(rest)
		if it.Next() {
			cw = max(e.cellWidth(it.Value(), dcol), 1)
		}
	}
	if dcol < e.scrollX {
		e.scrollX = dcol
	}
	if dcol+cw > e.scrollX+e.viewW {
		e.scrollX = dcol + cw - e.viewW
	}
	if e.scrollX < 0 {
		e.scrollX = 0
	}
}

// Draw renders the editor on the whole of s. The caller flushes with s.Show.
func (e *Editor) Draw(s api.Screen) {
	w, h := s.Size()
	s.Clear()
	e.rect = rect{0, 0, w, h}
	e.drawAt(s, 0, w, h)
}

// drawIn renders the editor into rect r of s: text, then the status line on
// the rect's last row. The drawing code below works in the rect's own
// coordinates (column 0, row 0 is its corner); view does the shifting.
func (e *Editor) drawIn(s api.Screen, r rect) {
	e.rect = r
	e.drawAt(view(s, r), 0, r.w, r.h)
}

// drawAt renders the editor in rows y0..y0+h-1 of s: text, then the status
// line on the last row.
func (e *Editor) drawAt(s api.Screen, y0, w, h int) {
	if w <= 0 || h <= 0 {
		return
	}
	e.viewW, e.viewH = w, max(h-1-e.reserve, 0)
	if e.pinned {
		e.clampScroll()
	} else {
		e.ensureVisible()
	}

	if e.Wrap {
		e.drawWrapped(s, y0, w)
		e.drawStatus(s, w, y0+h-1)
		if x, y := e.wrappedCursor(); e.viewH > 0 && y >= 0 && y < e.viewH {
			s.ShowCursor(x, y0+y)
		} else {
			s.HideCursor()
		}
		return
	}

	from, to, hasSel := e.Buf.Cursor().Selection()
	for row := 0; row < e.viewH; row++ {
		line := e.scrollY + row
		if line >= e.Buf.LineCount() {
			break
		}
		sel := selRange{}
		if hasSel && line >= from.Line && line <= to.Line {
			sel.on = true
			sel.start, sel.end = 0, len(e.Buf.Line(line))
			if line == from.Line {
				sel.start = from.Col
			}
			if line == to.Line {
				sel.end = to.Col
			}
			sel.newline = line < to.Line
		}
		e.curSyn = e.syn.forLine(line)
		e.curUnder = e.underFor(line, len(e.Buf.Line(line)))
		e.drawLine(s, y0+row, w, e.Buf.Line(line), sel, e.hl.forLine(line))
	}

	e.drawStatus(s, w, y0+h-1)

	cur := e.Buf.Cursor().Pos
	if cy := cur.Line - e.scrollY; e.viewH > 0 && cy >= 0 && cy < e.viewH {
		s.ShowCursor(e.Buf.DisplayCol(cur)-e.scrollX, y0+cy)
	} else {
		s.HideCursor()
	}
}

// selRange is the part of one line that is selected, as byte offsets.
type selRange struct {
	on         bool
	start, end int
	newline    bool // the selection continues past this line's break
}

func (e *Editor) drawLine(s api.Screen, row, w int, text string, sel selRange, hl lineHL) {
	x := 0
	it := graphemes.FromString(text)
	for it.Next() {
		if x >= e.scrollX+w {
			return
		}
		cl := it.Value()
		cw := e.cellWidth(cl, x)
		style := hl.at(it.Start()) // a find match shows over the selection
		if style == api.StyleDefault && sel.on && it.Start() >= sel.start && it.Start() < sel.end {
			style = api.StyleReverse
		}
		if style == api.StyleDefault { // matches and the selection win over syntax colours and underlines
			style = e.curSyn.at(it.Start()).WithUnder(e.curUnder.at(it.Start(), it.End()))
		}
		switch {
		case cl == "\t":
			for i := 0; i < cw; i++ {
				if xx := x + i - e.scrollX; xx >= 0 && xx < w {
					s.SetCell(xx, row, " ", style)
				}
			}
		case cw > 0 && x >= e.scrollX && x+cw <= e.scrollX+w:
			s.SetCell(x-e.scrollX, row, cl, style)
		}
		x += cw
	}
	// A selection that runs past the line break shows one extra reversed cell.
	if sel.on && sel.newline {
		if xx := x - e.scrollX; xx >= 0 && xx < w {
			s.SetCell(xx, row, " ", api.StyleReverse)
		}
	} else if u := e.curUnder.atEnd(len(text)); u != api.UnderNone {
		// A problem that sits at the end of the line: one underlined blank.
		if xx := x - e.scrollX; xx >= 0 && xx < w {
			s.SetCell(xx, row, " ", api.StyleDefault.WithUnder(u))
		}
	}
}

func (e *Editor) drawStatus(s api.Screen, w, y int) {
	st := e.statusSt
	if st == api.StyleDefault {
		st = api.StyleDim
	}
	for x := 0; x < w; x++ {
		s.SetCell(x, y, " ", st)
	}
	cur := e.Buf.Cursor().Pos
	left := " " + e.Title
	if !e.NoDirty && e.Buf.Dirty() {
		left += " •"
	}
	if e.Tag != "" {
		left += " " + e.Tag
	}
	left += fmt.Sprintf("  %d:%d", cur.Line+1, e.Buf.DisplayCol(cur)+1)
	if e.Notice != "" {
		left += "  " + e.Notice
	}
	used := putString(s, 0, y, left, w, st)
	if e.diagMsg != "" {
		// The message of the problem under the cursor takes the hint's place.
		if room := w - used - 3; room >= 8 {
			putString(s, used+2, y, fit(e.diagMsg, room, false), w, st)
		}
	} else if hw := displaywidth.String(statusHint); used+2+hw+1 <= w {
		putString(s, w-hw-1, y, statusHint, w, st)
	}
}

// putString writes text clipped to maxW cells starting at x and returns the
// cells used.
func putString(s api.Screen, x, y int, text string, maxW int, style api.Style) int {
	start := x
	it := graphemes.FromString(text)
	for it.Next() {
		cw := displaywidth.String(it.Value())
		if x+cw > maxW {
			break
		}
		if cw > 0 {
			s.SetCell(x, y, it.Value(), style)
		}
		x += cw
	}
	return x - start
}
