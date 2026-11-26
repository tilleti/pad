package buffer

// Replacement is one range to rewrite: [From, To) becomes Text.
type Replacement struct {
	From, To Pos
	Text     string
}

// ReplaceRanges rewrites several ranges as ONE undo step (find and replace
// all). The ranges must be in document order and must not overlap; one that
// is out of order, overlaps the previous range or is empty with no text is
// skipped. Positions refer to the text before the call. The cursor ends
// collapsed after the first rewritten range, and Undo puts back both the text
// and the cursor from before. It reports how many ranges were applied and does
// nothing on a read-only buffer.
func (b *Buffer) ReplaceRanges(rs []Replacement) int {
	if b.readOnly {
		return 0
	}
	var ok []Replacement
	prev := Pos{}
	for _, r := range rs {
		r.From, r.To = b.Clamp(r.From), b.Clamp(r.To)
		if r.To.Less(r.From) || r.From.Less(prev) || (r.From == r.To && r.Text == "") {
			continue
		}
		ok = append(ok, r)
		prev = r.To
	}
	if len(ok) == 0 {
		return 0
	}
	b.beginTx()
	// Last range first: an edit never moves the positions of the ranges
	// before it, so the remaining positions stay valid.
	for i := len(ok) - 1; i >= 0; i-- {
		r := ok[i]
		b.Delete(r.From, r.To)
		b.Insert(r.From, r.Text)
	}
	b.endTx()
	return len(ok)
}
