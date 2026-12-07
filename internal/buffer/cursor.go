package buffer

// Cursor is a caret with an optional selection. Movement functions on Buffer
// are pure: they take a Cursor and return a new one; hand the result to
// SetCursor to make it the buffer's cursor.
type Cursor struct {
	Pos Pos
	// Anchor is the fixed end of the selection when HasSel is true.
	Anchor Pos
	HasSel bool
	// PreferredCol is the display column that Up/Down/Page try to keep, so
	// moving through a short line and back returns to the original column.
	PreferredCol int
}

// Selection returns the selected range in document order.
func (c Cursor) Selection() (from, to Pos, ok bool) {
	if !c.HasSel || c.Anchor == c.Pos {
		return Pos{}, Pos{}, false
	}
	if c.Pos.Less(c.Anchor) {
		return c.Pos, c.Anchor, true
	}
	return c.Anchor, c.Pos, true
}

// Cursor returns the buffer's cursor.
func (b *Buffer) Cursor() Cursor { return b.cur }

// CursorAt returns a collapsed cursor at p (clamped, snapped to a grapheme
// boundary) with PreferredCol set to p's display column.
func (b *Buffer) CursorAt(p Pos) Cursor {
	p = b.Clamp(p)
	p.Col = snapDown(b.st.Line(p.Line), p.Col)
	return Cursor{Pos: p, PreferredCol: b.DisplayCol(p)}
}

// SetCursor replaces the buffer's cursor (positions are clamped and snapped
// to grapheme boundaries). Moving the caret ends the current undo group, so
// typing after a move is a new step.
func (b *Buffer) SetCursor(c Cursor) {
	pos := b.CursorAt(c.Pos).Pos
	anchor := b.CursorAt(c.Anchor).Pos
	if pos != b.cur.Pos {
		b.sealTop()
	}
	b.cur = Cursor{Pos: pos, Anchor: anchor, HasSel: c.HasSel && anchor != pos, PreferredCol: c.PreferredCol}
}

// moved builds the cursor after a move from c to np. horizontal moves reset
// the preferred column to np's display column; vertical ones pass it in.
func (b *Buffer) moved(c Cursor, np Pos, pref int, extend bool) Cursor {
	out := Cursor{Pos: np, PreferredCol: pref}
	if extend {
		out.Anchor = c.Pos
		if c.HasSel {
			out.Anchor = c.Anchor
		}
		out.HasSel = out.Anchor != np
	}
	return out
}

func (b *Buffer) movedH(c Cursor, np Pos, extend bool) Cursor {
	return b.moved(c, np, b.DisplayCol(np), extend)
}

// Left moves one grapheme cluster left, wrapping to the end of the previous
// line. Without extend, a selection collapses to its start instead.
func (b *Buffer) Left(c Cursor, extend bool) Cursor {
	if from, _, ok := c.Selection(); ok && !extend {
		return b.movedH(c, from, false)
	}
	p := c.Pos
	switch {
	case p.Col > 0:
		p.Col = prevBoundary(b.Line(p.Line), p.Col)
	case p.Line > 0:
		p = Pos{p.Line - 1, len(b.Line(p.Line - 1))}
	}
	return b.movedH(c, p, extend)
}

// Right moves one grapheme cluster right, wrapping to the next line. Without
// extend, a selection collapses to its end instead.
func (b *Buffer) Right(c Cursor, extend bool) Cursor {
	if _, to, ok := c.Selection(); ok && !extend {
		return b.movedH(c, to, false)
	}
	p := c.Pos
	line := b.Line(p.Line)
	switch {
	case p.Col < len(line):
		p.Col = nextBoundary(line, p.Col)
	case p.Line < b.LineCount()-1:
		p = Pos{p.Line + 1, 0}
	}
	return b.movedH(c, p, extend)
}

// WordLeft moves to the start of the previous word. Words are runs of
// letters, digits and underscore; other non-space characters form their own
// runs. At column 0 it moves to the end of the previous line.
func (b *Buffer) WordLeft(c Cursor, extend bool) Cursor {
	p := c.Pos
	line := b.Line(p.Line)
	if p.Col == 0 {
		if p.Line > 0 {
			p = Pos{p.Line - 1, len(b.Line(p.Line - 1))}
		}
		return b.movedH(c, p, extend)
	}
	bs := bounds(line)
	i := len(bs) - 1 // index of the boundary at or after p.Col
	for i > 0 && bs[i-1] >= p.Col {
		i--
	}
	cluster := func(k int) string { return line[bs[k]:bs[k+1]] } // cluster ending at boundary k+1
	for i > 0 && classOf(cluster(i-1)) == classSpace {
		i--
	}
	if i > 0 {
		cl := classOf(cluster(i - 1))
		for i > 0 && classOf(cluster(i-1)) == cl {
			i--
		}
	}
	return b.movedH(c, Pos{p.Line, bs[i]}, extend)
}

// WordRight moves to the end of the next word (see WordLeft for what a word
// is). At the end of a line it moves to the start of the next line.
func (b *Buffer) WordRight(c Cursor, extend bool) Cursor {
	p := c.Pos
	line := b.Line(p.Line)
	if p.Col >= len(line) {
		if p.Line < b.LineCount()-1 {
			p = Pos{p.Line + 1, 0}
		}
		return b.movedH(c, p, extend)
	}
	bs := bounds(line)
	n := len(bs) - 1 // number of clusters
	i := 0
	for i < n && bs[i] < p.Col {
		i++
	}
	cluster := func(k int) string { return line[bs[k]:bs[k+1]] }
	for i < n && classOf(cluster(i)) == classSpace {
		i++
	}
	if i < n {
		cl := classOf(cluster(i))
		for i < n && classOf(cluster(i)) == cl {
			i++
		}
	}
	return b.movedH(c, Pos{p.Line, bs[i]}, extend)
}

// vertical moves delta lines keeping the preferred display column. Past the
// first or last line it goes to the start or end of the document (like most
// editors) when already on that line.
func (b *Buffer) vertical(c Cursor, delta int, extend bool) Cursor {
	n := b.LineCount()
	line := c.Pos.Line
	target := line + delta
	switch {
	case target < 0 && line == 0:
		return b.movedH(c, Pos{0, 0}, extend)
	case target >= n && line == n-1:
		return b.movedH(c, Pos{line, len(b.Line(line))}, extend)
	}
	target = max(0, min(n-1, target))
	np := Pos{target, b.ColForDisplay(target, c.PreferredCol)}
	return b.moved(c, np, c.PreferredCol, extend)
}

// Up and Down move one line, keeping the preferred display column.
func (b *Buffer) Up(c Cursor, extend bool) Cursor   { return b.vertical(c, -1, extend) }
func (b *Buffer) Down(c Cursor, extend bool) Cursor { return b.vertical(c, 1, extend) }

// PageUp and PageDown move n lines (n is the visible height chosen by the UI).
func (b *Buffer) PageUp(c Cursor, n int, extend bool) Cursor   { return b.vertical(c, -n, extend) }
func (b *Buffer) PageDown(c Cursor, n int, extend bool) Cursor { return b.vertical(c, n, extend) }

// LineStart moves to column 0.
func (b *Buffer) LineStart(c Cursor, extend bool) Cursor {
	return b.movedH(c, Pos{c.Pos.Line, 0}, extend)
}

// LineEnd moves to the end of the line.
func (b *Buffer) LineEnd(c Cursor, extend bool) Cursor {
	return b.movedH(c, Pos{c.Pos.Line, len(b.Line(c.Pos.Line))}, extend)
}

// Home is the smart Home key: first to the first non-blank character, and to
// column 0 if already there.
func (b *Buffer) Home(c Cursor, extend bool) Cursor {
	line := b.Line(c.Pos.Line)
	first := 0
	for first < len(line) && (line[first] == ' ' || line[first] == '\t') {
		first++
	}
	col := first
	if c.Pos.Col == first {
		col = 0
	}
	return b.movedH(c, Pos{c.Pos.Line, col}, extend)
}

// DocStart and DocEnd move to the start or end of the document.
func (b *Buffer) DocStart(c Cursor, extend bool) Cursor { return b.movedH(c, Pos{}, extend) }
func (b *Buffer) DocEnd(c Cursor, extend bool) Cursor {
	return b.movedH(c, b.DocEndPos(), extend)
}

// SelectAll selects the whole document.
func (b *Buffer) SelectAll(c Cursor) Cursor {
	end := b.DocEndPos()
	return Cursor{Pos: end, Anchor: Pos{}, HasSel: end != Pos{}, PreferredCol: b.DisplayCol(end)}
}

// SelectLine selects the cursor's line including its line break (the last
// line has none, so it selects up to the end of the text).
func (b *Buffer) SelectLine(c Cursor) Cursor {
	l := c.Pos.Line
	end := Pos{l + 1, 0}
	if l+1 >= b.LineCount() {
		end = Pos{l, len(b.Line(l))}
	}
	start := Pos{l, 0}
	return Cursor{Pos: end, Anchor: start, HasSel: end != start, PreferredCol: b.DisplayCol(end)}
}

// WordAt returns the word under p as a range on p's line: the run of
// same-class characters (word characters, punctuation or blanks, see
// WordLeft) around the cluster starting at p. At the end of a line it is the
// run before p, and an empty line gives an empty range.
func (b *Buffer) WordAt(p Pos) (from, to Pos) {
	p = b.CursorAt(p).Pos
	line := b.Line(p.Line)
	bs := bounds(line)
	n := len(bs) - 1
	if n == 0 {
		return p, p
	}
	i := 0
	for i < n && bs[i] < p.Col {
		i++
	}
	if i >= n {
		i = n - 1 // past the last cluster: use the one before
	}
	cl := classOf(line[bs[i]:bs[i+1]])
	lo, hi := i, i+1
	for lo > 0 && classOf(line[bs[lo-1]:bs[lo]]) == cl {
		lo--
	}
	for hi < n && classOf(line[bs[hi]:bs[hi+1]]) == cl {
		hi++
	}
	return Pos{p.Line, bs[lo]}, Pos{p.Line, bs[hi]}
}

// SwapCursor makes c the cursor (clamped and snapped like SetCursor) and
// returns the previous one. Unlike SetCursor it does not end the undo group:
// two views of one buffer use it to show their own cursor while drawing, and
// the typing in the focused view must keep forming one undo step.
func (b *Buffer) SwapCursor(c Cursor) Cursor {
	old := b.cur
	pos := b.CursorAt(c.Pos).Pos
	anchor := b.CursorAt(c.Anchor).Pos
	b.cur = Cursor{Pos: pos, Anchor: anchor, HasSel: c.HasSel && anchor != pos, PreferredCol: c.PreferredCol}
	return old
}
