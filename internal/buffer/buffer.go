package buffer

import (
	"bytes"
	"errors"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrInvalidUTF8 is returned by New alongside a usable, read-only Buffer when
// the input is not valid UTF-8. The caller shows a notice (D-39).
var ErrInvalidUTF8 = errors.New("buffer: file is not valid UTF-8; opened read-only")

const (
	// DefaultTabWidth is the tab stop distance used for display columns.
	DefaultTabWidth = 4
	// groupGap is the longest pause between two edits that still share one
	// undo step.
	groupGap = time.Second
)

// Buffer is the editing core: text, one cursor, and session-only undo (D-27).
// It has no terminal dependencies and is not safe for concurrent use.
type Buffer struct {
	st       storage
	ending   string // "\n" or "\r\n", applied by Bytes
	mixed    bool   // the data given to New had more than one kind of line break
	readOnly bool
	tabWidth int
	clock    func() time.Time

	cur Cursor

	version uint64 // bumps on every change, including undo and redo
	edits   []Edit // the last primitive edits, for EditsSince (editlog.go)
	logBase uint64 // versions below this are no longer reconstructible from edits

	undo   []*step
	redo   []*step
	tx     *step  // open transaction (several ops, one undo step), or nil
	nextID uint64 // ids for undo steps; 0 means "no step" (initial state)
	saved  uint64 // id of the top undo step when MarkSaved was last called
}

// New builds a Buffer from file contents.
//
// The line ending is CRLF if the first line break in data is CRLF, otherwise
// LF. Files with mixed endings are normalized to that first ending on save:
// every "\r\n" is read as a break and Bytes writes the detected ending for all
// of them. A trailing line break is kept exactly: "a\n" is the two lines "a"
// and "" and Bytes returns "a\n"; "a" stays "a". Empty input is one empty line.
//
// If data is not valid UTF-8 the buffer holds the bytes as they are, is
// read-only, and the returned error is ErrInvalidUTF8. The buffer is still
// non-nil and usable for viewing.
func New(data []byte) (*Buffer, error) {
	b := &Buffer{
		ending:   "\n",
		tabWidth: DefaultTabWidth,
		clock:    time.Now,
	}
	if i := bytes.IndexByte(data, '\n'); i > 0 && data[i-1] == '\r' {
		b.ending = "\r\n"
	}
	b.mixed = hasMixedEndings(data)
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines)-1; i++ { // the last line has no terminator to strip
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	b.st = &lineStore{lines: lines}
	if !utf8.Valid(data) {
		b.readOnly = true
		return b, ErrInvalidUTF8
	}
	return b, nil
}

// hasMixedEndings reports whether data uses more than one kind of line break:
// LF, CRLF, or a lone CR (a CR not followed by LF).
func hasMixedEndings(data []byte) bool {
	var lf, crlf, cr int
	for i, c := range data {
		switch {
		case c == '\n' && i > 0 && data[i-1] == '\r':
			crlf++
		case c == '\n':
			lf++
		case c == '\r' && (i+1 == len(data) || data[i+1] != '\n'):
			cr++
		}
	}
	kinds := 0
	for _, n := range []int{lf, crlf, cr} {
		if n > 0 {
			kinds++
		}
	}
	return kinds > 1
}

// MixedEndings reports whether the data given to New mixed line-break styles
// (for example both LF and CRLF). Bytes normalizes them all to LineEnding, so
// the caller may want to tell the user. It does not change after edits.
func (b *Buffer) MixedEndings() bool { return b.mixed }

// SetClock replaces the time source used for undo grouping (for tests).
func (b *Buffer) SetClock(now func() time.Time) { b.clock = now }

// SetTabWidth sets the tab stop distance (values below 1 are ignored).
func (b *Buffer) SetTabWidth(n int) {
	if n >= 1 {
		b.tabWidth = n
	}
}

// TabWidth returns the tab stop distance.
func (b *Buffer) TabWidth() int { return b.tabWidth }

// ReadOnly reports whether edits are refused (invalid UTF-8 input).
func (b *Buffer) ReadOnly() bool { return b.readOnly }

// LineEnding returns "\n" or "\r\n", what Bytes uses between lines.
func (b *Buffer) LineEnding() string { return b.ending }

// Bytes returns the contents joined with the detected line ending.
func (b *Buffer) Bytes() []byte {
	var sb bytes.Buffer
	for i := 0; i < b.st.Len(); i++ {
		if i > 0 {
			sb.WriteString(b.ending)
		}
		sb.WriteString(b.st.Line(i))
	}
	return sb.Bytes()
}

// LineCount returns the number of lines (at least 1).
func (b *Buffer) LineCount() int { return b.st.Len() }

// Line returns line i without terminator, or "" if i is out of range.
func (b *Buffer) Line(i int) string {
	if i < 0 || i >= b.st.Len() {
		return ""
	}
	return b.st.Line(i)
}

// Clamp forces p inside the document (line, then byte column). It does not
// snap to a grapheme boundary.
func (b *Buffer) Clamp(p Pos) Pos {
	if p.Line < 0 {
		return Pos{}
	}
	if p.Line >= b.st.Len() {
		last := b.st.Len() - 1
		return Pos{last, len(b.st.Line(last))}
	}
	if p.Col < 0 {
		p.Col = 0
	}
	if n := len(b.st.Line(p.Line)); p.Col > n {
		p.Col = n
	}
	return p
}

// DocEndPos returns the position after the last byte.
func (b *Buffer) DocEndPos() Pos {
	last := b.st.Len() - 1
	return Pos{last, len(b.st.Line(last))}
}

// Text returns the text in [from, to) with "\n" line breaks (always "\n",
// whatever the file's ending). The positions may be given in either order.
func (b *Buffer) Text(from, to Pos) string {
	from, to = b.Clamp(from), b.Clamp(to)
	if to.Less(from) {
		from, to = to, from
	}
	if from.Line == to.Line {
		return b.st.Line(from.Line)[from.Col:to.Col]
	}
	var sb strings.Builder
	sb.WriteString(b.st.Line(from.Line)[from.Col:])
	for i := from.Line + 1; i < to.Line; i++ {
		sb.WriteByte('\n')
		sb.WriteString(b.st.Line(i))
	}
	sb.WriteByte('\n')
	sb.WriteString(b.st.Line(to.Line)[:to.Col])
	return sb.String()
}

// DisplayCol returns the display column of byte offset col in the line.
func (b *Buffer) DisplayCol(p Pos) int {
	p = b.Clamp(p)
	return displayCol(b.st.Line(p.Line), p.Col, b.tabWidth)
}

// ColForDisplay returns the byte column on the line whose cluster covers the
// given display column (snapped to that cluster's start), or the line end.
func (b *Buffer) ColForDisplay(line, dcol int) int {
	return colForDisplay(b.Line(line), dcol, b.tabWidth)
}

// Version increases on every change to the text (edits, undo, redo).
func (b *Buffer) Version() uint64 { return b.version }

// Dirty reports whether the text differs from the last MarkSaved state (or
// from the loaded text). Undoing back to the saved state makes it clean.
func (b *Buffer) Dirty() bool { return b.topID() != b.saved }

// MarkSaved records the current state as saved. Later edits start a new undo
// step, so the saved state stays reachable by undo.
func (b *Buffer) MarkSaved() {
	b.saved = b.topID()
	b.sealTop()
}

// --- editing ---

// Insert inserts text at at (clamped) and returns the position just after it.
// "\r\n" and "\r" in text become line breaks; invalid UTF-8 is replaced with
// U+FFFD. The cursor moves to the end of the inserted text (collapsed). It
// does nothing on a read-only buffer.
func (b *Buffer) Insert(at Pos, text string) Pos {
	at = b.Clamp(at)
	if b.readOnly {
		return at
	}
	text = normalizeNewlines(strings.ToValidUTF8(text, "�"))
	if text == "" {
		return at
	}
	before := b.cur
	end := b.rawInsert(at, text)
	b.version++
	b.setCursorAfterEdit(end)
	b.record(op{insert: true, at: at, text: text}, before)
	return end
}

// Delete removes the text in [from, to) (either order). The cursor moves to
// the start of the removed range (collapsed). It does nothing on a read-only
// buffer.
func (b *Buffer) Delete(from, to Pos) {
	from, to = b.Clamp(from), b.Clamp(to)
	if to.Less(from) {
		from, to = to, from
	}
	if b.readOnly || from == to {
		return
	}
	before := b.cur
	text := b.rawDelete(from, to)
	b.version++
	b.setCursorAfterEdit(from)
	b.record(op{at: from, text: text}, before)
}

// rawInsert changes storage only (no undo, no cursor, no version) and logs the edit.
func (b *Buffer) rawInsert(at Pos, text string) Pos {
	b.st.Splice(at, at, strings.Split(text, "\n"))
	end := endOf(at, text)
	b.logEdit(at, at, end)
	return end
}

// rawDelete changes storage only and returns the removed text.
func (b *Buffer) rawDelete(from, to Pos) string {
	text := b.Text(from, to)
	b.st.Splice(from, to, []string{""})
	b.logEdit(from, to, from)
	return text
}

// setCursorAfterEdit collapses the cursor at p, nudged forward onto a
// grapheme boundary (an edit can merge clusters, e.g. inserting "e" in front
// of a combining accent).
func (b *Buffer) setCursorAfterEdit(p Pos) {
	p = b.Clamp(p)
	p.Col = snapUp(b.st.Line(p.Line), p.Col)
	b.cur = Cursor{Pos: p, PreferredCol: b.DisplayCol(p)}
}

// Type replaces the selection (if any) with text, or inserts it at the
// cursor. Replacing a selection is one undo step.
func (b *Buffer) Type(text string) {
	if b.readOnly {
		return
	}
	from, to, ok := b.cur.Selection()
	if !ok {
		b.Insert(b.cur.Pos, text)
		return
	}
	b.beginTx()
	b.Delete(from, to)
	b.Insert(from, text)
	b.endTx()
}

// DeleteSelection removes the selected text, if any.
func (b *Buffer) DeleteSelection() {
	if from, to, ok := b.cur.Selection(); ok {
		b.Delete(from, to)
	}
}

// SelectedText returns the selected text, or "" with no selection.
func (b *Buffer) SelectedText() string {
	if from, to, ok := b.cur.Selection(); ok {
		return b.Text(from, to)
	}
	return ""
}

// Backspace deletes the selection, or the grapheme before the cursor, or
// joins the line with the previous one at column 0.
func (b *Buffer) Backspace() {
	if from, to, ok := b.cur.Selection(); ok {
		b.Delete(from, to)
		return
	}
	p := b.cur.Pos
	switch {
	case p.Col > 0:
		b.Delete(Pos{p.Line, prevBoundary(b.st.Line(p.Line), p.Col)}, p)
	case p.Line > 0:
		b.Delete(Pos{p.Line - 1, len(b.st.Line(p.Line - 1))}, p)
	}
}

// DeleteForward deletes the selection, or the grapheme after the cursor, or
// joins the next line at the end of a line.
func (b *Buffer) DeleteForward() {
	if from, to, ok := b.cur.Selection(); ok {
		b.Delete(from, to)
		return
	}
	p := b.cur.Pos
	line := b.st.Line(p.Line)
	switch {
	case p.Col < len(line):
		b.Delete(p, Pos{p.Line, nextBoundary(line, p.Col)})
	case p.Line < b.st.Len()-1:
		b.Delete(p, Pos{p.Line + 1, 0})
	}
}
