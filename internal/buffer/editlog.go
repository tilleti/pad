package buffer

// maxEditLog is how many primitive edits the buffer remembers. Positions that
// belong to a text older than that cannot be carried forward, so a consumer
// (diagnostics) drops them and waits for fresh ones.
const maxEditLog = 4096

// Edit is one primitive change, in positions that are valid just before it
// was applied (From, OldEnd) and just after it (From, NewEnd).
//
// An insertion has From == OldEnd and NewEnd after From; a deletion has
// NewEnd == From and OldEnd after From. Version is the buffer version that
// came into being with the edit (an undo or redo step of several primitives
// shares one Version).
type Edit struct {
	Version uint64
	From    Pos
	OldEnd  Pos
	NewEnd  Pos
}

// logEdit records a primitive change. It runs before the version counter is
// bumped, so the edit belongs to version+1.
func (b *Buffer) logEdit(from, oldEnd, newEnd Pos) {
	if len(b.edits) >= maxEditLog {
		// Drop the oldest quarter in one go, so the copy is rare.
		n := maxEditLog / 4
		b.logBase = b.edits[n-1].Version
		b.edits = append(b.edits[:0], b.edits[n:]...)
	}
	b.edits = append(b.edits, Edit{Version: b.version + 1, From: from, OldEnd: oldEnd, NewEnd: newEnd})
}

// EditsSince returns the edits that turned the text of version v into the
// current text, oldest first. ok is false when that cannot be answered: v is
// newer than the buffer, or the edits are older than the log remembers.
// The slice is only valid until the next edit.
func (b *Buffer) EditsSince(v uint64) (edits []Edit, ok bool) {
	if v > b.version || v < b.logBase {
		return nil, false
	}
	// Versions rise along the log, so the first edit after v is found by
	// binary search.
	lo, hi := 0, len(b.edits)
	for lo < hi {
		m := (lo + hi) / 2
		if b.edits[m].Version <= v {
			lo = m + 1
		} else {
			hi = m
		}
	}
	return b.edits[lo:], true
}

// MapPos carries position p, valid before the edit, to where the same text
// is after it. Text inside a deleted range collapses to the edit point. For
// an insertion exactly at p, stickLeft says whether p stays in front of the
// new text (true: use it for the end of a range, so typing at the end of a
// word does not stretch the range) or moves behind it (false: a range start).
func (e Edit) MapPos(p Pos, stickLeft bool) Pos {
	insert := e.OldEnd == e.From
	switch {
	case p.Less(e.From):
		return p
	case p == e.From && (stickLeft || !insert):
		return p
	case p.Less(e.OldEnd):
		return e.From // inside the deleted text
	}
	// At or after the end of the old text: shift by the change in size.
	if p.Line == e.OldEnd.Line {
		return Pos{Line: e.NewEnd.Line, Col: e.NewEnd.Col + p.Col - e.OldEnd.Col}
	}
	return Pos{Line: p.Line + e.NewEnd.Line - e.OldEnd.Line, Col: p.Col}
}
