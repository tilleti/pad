package ui

import (
	"path/filepath"
	"strings"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// Soft word wrap (D-46). PAD draws every cell itself, so the terminal cannot
// wrap for it: long lines are split into screen rows here. Only the view
// changes; the buffer still holds one logical line.
//
// A row ends after the last space that fits. A word wider than the row is
// split between clusters. Spaces that would start the next row hang at the
// end of this one instead (they are not drawn), as in most editors. Tabs
// expand from the start of their row.

// proseExts are the extensions that wrap by default.
var proseExts = map[string]bool{"": true, ".txt": true, ".md": true, ".markdown": true}

// WrapByDefault reports whether a document with extension ext (with the dot,
// any case) wraps unless the user toggles it.
func WrapByDefault(ext string) bool { return proseExts[strings.ToLower(ext)] }

// wrapByDefaultPath is WrapByDefault for a file path.
func wrapByDefaultPath(path string) bool { return WrapByDefault(filepath.Ext(path)) }

// wrapLine returns the byte offset at which each row of line starts; the first
// is always 0. w is the row width in cells.
func wrapLine(line string, w, tabW int) []int {
	starts := []int{0}
	if w < 1 || line == "" {
		return starts
	}
	type cluster struct {
		off int
		s   string
	}
	var cls []cluster
	it := graphemes.FromString(line)
	for it.Next() {
		cls = append(cls, cluster{it.Start(), it.Value()})
	}
	i := 0
	for i < len(cls) {
		rowStart, x, brk := i, 0, -1 // brk: first cluster after the last space
		for i < len(cls) {
			cw := clusterWidth(cls[i].s, x, tabW)
			if x+cw > w && i > rowStart {
				break
			}
			x += cw
			i++
			if cls[i-1].s == " " {
				brk = i
			}
		}
		switch {
		case i == len(cls):
			return starts
		case cls[i].s == " ":
			for i < len(cls) && cls[i].s == " " { // hanging spaces
				i++
			}
			if i == len(cls) {
				return starts
			}
		case brk > rowStart:
			i = brk
		}
		starts = append(starts, cls[i].off)
	}
	return starts
}

// clusterWidth is the display width of cluster s at row column x.
func clusterWidth(s string, x, tabW int) int {
	if s == "\t" {
		return tabW - x%tabW
	}
	return displaywidth.String(s)
}

// rowOf returns the row (index into starts) holding byte offset col: the last
// row starting at or before it.
func rowOf(starts []int, col int) int {
	r := 0
	for k, s := range starts {
		if s <= col {
			r = k
		}
	}
	return r
}

// rowX is the display column of byte offset col within the row starting at
// byte offset from.
func rowX(line string, from, col, tabW int) int {
	x := 0
	it := graphemes.FromString(line[from:])
	for it.Next() && from+it.Start() < col {
		x += clusterWidth(it.Value(), x, tabW)
	}
	return x
}

// colAtX is the byte offset in row [from, to) of line whose cluster covers
// display column x, or the row's end. A row that is not the line's last ends
// before its final cluster, so the cursor stays on that row.
func colAtX(line string, from, to, x, tabW int, last bool) int {
	cx := 0
	it := graphemes.FromString(line[from:to])
	prev := from
	for it.Next() {
		start := from + it.Start()
		cw := clusterWidth(it.Value(), cx, tabW)
		if cx+cw > x {
			return start
		}
		cx += cw
		prev = start
	}
	if last {
		return to
	}
	return prev
}

// rowPos is a screen row of the document: line and row within the line.
type rowPos struct{ line, row int }

func (a rowPos) less(b rowPos) bool {
	return a.line < b.line || a.line == b.line && a.row < b.row
}

// rows returns the row starts of a buffer line at the editor's width.
func (e *Editor) rows(line int) []int {
	return wrapLine(e.Buf.Line(line), e.viewW, e.Buf.TabWidth())
}

// prevRow and nextRow step one screen row; ok is false at the document's
// edge.
func (e *Editor) prevRow(p rowPos) (rowPos, bool) {
	if p.row > 0 {
		return rowPos{p.line, p.row - 1}, true
	}
	if p.line == 0 {
		return p, false
	}
	return rowPos{p.line - 1, len(e.rows(p.line-1)) - 1}, true
}

func (e *Editor) nextRow(p rowPos) (rowPos, bool) {
	if p.row+1 < len(e.rows(p.line)) {
		return rowPos{p.line, p.row + 1}, true
	}
	if p.line+1 >= e.Buf.LineCount() {
		return p, false
	}
	return rowPos{p.line + 1, 0}, true
}

// cursorRow is the screen row of a buffer position and its column in it.
func (e *Editor) cursorRow(p buffer.Pos) (rowPos, int) {
	line := e.Buf.Line(p.Line)
	starts := e.rows(p.Line)
	r := rowOf(starts, p.Col)
	return rowPos{p.Line, r}, rowX(line, starts[r], p.Col, e.Buf.TabWidth())
}

// clampWrapped forces the scroll position onto a real row.
func (e *Editor) clampWrapped() {
	e.scrollX = 0
	e.scrollY = max(0, min(e.scrollY, e.Buf.LineCount()-1))
	if n := len(e.rows(e.scrollY)); e.scrollSub >= n {
		e.scrollSub = n - 1
	}
	e.scrollSub = max(e.scrollSub, 0)
}

// ensureVisibleWrapped scrolls so the cursor's row is on screen.
func (e *Editor) ensureVisibleWrapped() {
	e.clampWrapped()
	top := rowPos{e.scrollY, e.scrollSub}
	cur, _ := e.cursorRow(e.Buf.Cursor().Pos)
	if cur.less(top) {
		e.scrollY, e.scrollSub = cur.line, cur.row
		return
	}
	// The lowest top that still shows the cursor: viewH-1 rows above it.
	low := cur
	for i := 1; i < e.viewH; i++ {
		p, ok := e.prevRow(low)
		if !ok {
			break
		}
		low = p
	}
	if top.less(low) {
		e.scrollY, e.scrollSub = low.line, low.row
	}
}

// drawWrapped renders the text area with soft wrap.
func (e *Editor) drawWrapped(s api.Screen, y0, w int) {
	tabW := e.Buf.TabWidth()
	from, to, hasSel := e.Buf.Cursor().Selection()
	p, ok := rowPos{e.scrollY, e.scrollSub}, true
	for row := 0; row < e.viewH && ok; row++ {
		line := e.Buf.Line(p.line)
		starts := e.rows(p.line)
		a, b := starts[p.row], len(line)
		last := p.row+1 == len(starts)
		if !last {
			b = starts[p.row+1]
		}
		sel := selRange{}
		if hasSel && p.line >= from.Line && p.line <= to.Line {
			sel.on = true
			sel.start, sel.end = 0, len(line)
			if p.line == from.Line {
				sel.start = from.Col
			}
			if p.line == to.Line {
				sel.end = to.Col
			}
			sel.newline = last && p.line < to.Line
		}
		hl := e.hl.forLine(p.line)
		e.curSyn = e.syn.forLine(p.line)
		e.curUnder = e.underFor(p.line, len(line))
		x := 0
		it := graphemes.FromString(line[a:b])
		for it.Next() && x < w {
			cl, off := it.Value(), a+it.Start()
			cw := clusterWidth(cl, x, tabW)
			style := hl.at(off) // a find match shows over the selection
			if style == api.StyleDefault && sel.on && off >= sel.start && off < sel.end {
				style = api.StyleReverse
			}
			if style == api.StyleDefault {
				style = e.curSyn.at(off).WithUnder(e.curUnder.at(off, off+len(cl)))
			}
			switch {
			case cl == "\t":
				for i := 0; i < cw && x+i < w; i++ {
					s.SetCell(x+i, y0+row, " ", style)
				}
			case cw > 0 && x+cw <= w:
				s.SetCell(x, y0+row, cl, style)
			}
			x += cw
		}
		if sel.newline && x < w {
			s.SetCell(x, y0+row, " ", api.StyleReverse)
		} else if u := e.curUnder.atEnd(len(line)); u != api.UnderNone && last && x < w {
			s.SetCell(x, y0+row, " ", api.StyleDefault.WithUnder(u))
		}
		p, ok = e.nextRow(p)
	}
}

// wrappedCursor is the cursor's screen cell relative to the text area.
func (e *Editor) wrappedCursor() (x, y int) {
	cur, cx := e.cursorRow(e.Buf.Cursor().Pos)
	top := rowPos{e.scrollY, e.scrollSub}
	if cur.less(top) {
		return 0, -1 // scrolled away with the wheel: above the view
	}
	for p := top; p.less(cur); {
		p, _ = e.nextRow(p)
		y++
	}
	return min(cx, max(e.viewW-1, 0)), y
}

// verticalWrapped moves n screen rows (negative is up), keeping the column
// the run of vertical moves started from. Past the first or last row it goes
// to the document's start or end, like the unwrapped Up and Down.
func (e *Editor) verticalWrapped(c buffer.Cursor, n int, extend bool) buffer.Cursor {
	p, x := e.cursorRow(c.Pos)
	if e.goalSet && e.goalPos == c.Pos {
		x = e.goalX
	}
	moved := 0
	for ; n != 0; n -= sign(n) {
		q, ok := e.nextRow(p)
		if n < 0 {
			q, ok = e.prevRow(p)
		}
		if !ok {
			break
		}
		p = q
		moved++
	}
	var np buffer.Pos
	switch {
	case moved == 0 && n < 0:
		np = buffer.Pos{}
	case moved == 0 && n > 0:
		np = e.Buf.DocEndPos()
	default:
		line := e.Buf.Line(p.line)
		starts := e.rows(p.line)
		to, last := len(line), p.row+1 == len(starts)
		if !last {
			to = starts[p.row+1]
		}
		np = buffer.Pos{Line: p.line, Col: colAtX(line, starts[p.row], to, x, e.Buf.TabWidth(), last)}
	}
	out := buffer.Cursor{Pos: np, PreferredCol: e.Buf.DisplayCol(np)}
	if extend {
		out.Anchor = c.Pos
		if c.HasSel {
			out.Anchor = c.Anchor
		}
		out.HasSel = out.Anchor != np
	}
	e.goalSet, e.goalPos, e.goalX = true, np, x
	return out
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}
