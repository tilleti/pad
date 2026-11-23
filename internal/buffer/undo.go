package buffer

import (
	"time"
	"unicode"
	"unicode/utf8"
)

// op is one primitive change. For an insert, text was inserted at at; for a
// delete, text was removed starting at at. text uses "\n" breaks.
type op struct {
	insert bool
	at     Pos
	text   string
}

func (o op) end() Pos { return endOf(o.at, o.text) }

// step is one undo step: usually one op, a run of grouped typing or
// deleting, or a transaction (e.g. replace selection).
type step struct {
	id            uint64
	ops           []op
	before, after Cursor
	last          op        // most recent op, for the grouping rules
	lastTime      time.Time // when it happened
	sealed        bool      // no further ops may join this step
}

func (b *Buffer) topStep() *step {
	if len(b.undo) == 0 {
		return nil
	}
	return b.undo[len(b.undo)-1]
}

func (b *Buffer) topID() uint64 {
	if s := b.topStep(); s != nil {
		return s.id
	}
	return 0
}

func (b *Buffer) sealTop() {
	if s := b.topStep(); s != nil {
		s.sealed = true
	}
}

func (b *Buffer) push(s *step) {
	b.nextID++
	s.id = b.nextID
	b.undo = append(b.undo, s)
}

// beginTx starts collecting every following edit into one undo step.
func (b *Buffer) beginTx() {
	b.tx = &step{before: b.cur, sealed: true}
}

func (b *Buffer) endTx() {
	s := b.tx
	b.tx = nil
	if s == nil || len(s.ops) == 0 {
		return
	}
	s.after = b.cur
	b.redo = nil
	b.push(s)
}

// record notes an edit that has already been applied. before is the cursor
// from before the edit.
func (b *Buffer) record(o op, before Cursor) {
	if b.tx != nil {
		b.tx.ops = append(b.tx.ops, o)
		return
	}
	now := b.clock()
	b.redo = nil
	mergeable := singleCluster(o.text)
	if top := b.topStep(); top != nil && mergeable && b.canMerge(top, o, now) {
		top.ops = append(top.ops, o)
		top.after = b.cur
		top.last, top.lastTime = o, now
		return
	}
	s := &step{
		ops:      []op{o},
		before:   before,
		after:    b.cur,
		last:     o,
		lastTime: now,
		sealed:   !mergeable,
	}
	b.push(s)
}

// canMerge implements the grouping rules: same kind, contiguous, within
// groupGap, and (typing) not past a word boundary. Both ops are single
// clusters. A space or newline ends a group: it joins the word before it, and
// the first non-space character after it starts a new group.
func (b *Buffer) canMerge(top *step, o op, now time.Time) bool {
	if top.sealed || top.last.insert != o.insert {
		return false
	}
	if d := now.Sub(top.lastTime); d < 0 || d > groupGap {
		return false
	}
	if o.insert {
		if o.at != top.last.end() {
			return false
		}
		r, _ := utf8.DecodeLastRuneInString(top.last.text)
		if unicode.IsSpace(r) {
			first, _ := utf8.DecodeRuneInString(o.text)
			if r == '\n' || (first != ' ' && first != '\t') {
				return false
			}
		}
		return true
	}
	// Delete: backspace runs end where the previous delete began; forward
	// deletes begin where it began.
	return o.end() == top.last.at || o.at == top.last.at
}

// Undo reverts the last undo step and restores the cursor to where it was
// before that step. It reports whether anything was undone.
func (b *Buffer) Undo() bool {
	if b.readOnly || len(b.undo) == 0 {
		return false
	}
	s := b.undo[len(b.undo)-1]
	b.undo = b.undo[:len(b.undo)-1]
	for i := len(s.ops) - 1; i >= 0; i-- {
		o := s.ops[i]
		if o.insert {
			b.rawDelete(o.at, o.end())
		} else {
			b.rawInsert(o.at, o.text)
		}
	}
	b.redo = append(b.redo, s)
	b.version++
	b.cur = s.before
	b.sealTop()
	return true
}

// Redo re-applies the last undone step and restores the cursor to where that
// step left it. It reports whether anything was redone.
func (b *Buffer) Redo() bool {
	if b.readOnly || len(b.redo) == 0 {
		return false
	}
	s := b.redo[len(b.redo)-1]
	b.redo = b.redo[:len(b.redo)-1]
	for _, o := range s.ops {
		if o.insert {
			b.rawInsert(o.at, o.text)
		} else {
			b.rawDelete(o.at, o.end())
		}
	}
	s.sealed = true
	b.undo = append(b.undo, s)
	b.version++
	b.cur = s.after
	return true
}

// CanUndo and CanRedo report whether Undo or Redo would do anything.
func (b *Buffer) CanUndo() bool { return !b.readOnly && len(b.undo) > 0 }
func (b *Buffer) CanRedo() bool { return !b.readOnly && len(b.redo) > 0 }
