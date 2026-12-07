package app

import (
	"os"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/buffer"
)

// The jump list (P4-14): where "Code: Go to Definition" came from, so "Code:
// Go Back" returns there and "Code: Go Forward" undoes that. It works like a
// browser's history:
//
//   - a jump pushes its origin on the back list and clears the forward list;
//   - Go Back pops the newest origin and pushes the place it left on the
//     forward list; Go Forward does the same the other way;
//   - each list keeps the last JumpListMax entries (the oldest fall off).
//
// The list lives in memory in this instance only: nothing is saved, nothing
// goes in the pool. An entry holds the Doc and a position. If the text of
// that Doc changed since, the position is clamped to the text as it is now
// (no attempt to follow edits). A Doc whose tab was closed is reopened when
// it is a file that still exists or a scratch that is still in the pool;
// otherwise the entry is skipped.

// JumpListMax is how many origins each direction remembers.
const JumpListMax = 50

type jumpLoc struct {
	doc *Doc // may be closed since: its Kind, ID and Path say what to reopen
	pos buffer.Pos
}

type jumpList struct{ back, fwd []jumpLoc }

func pushCapped(l []jumpLoc, x jumpLoc) []jumpLoc {
	l = append(l, x)
	if len(l) > JumpListMax {
		l = append([]jumpLoc(nil), l[len(l)-JumpListMax:]...)
	}
	return l
}

// JumpPush records the place a jump starts from (d at pos) and forgets the
// forward list.
func (ws *Workspace) JumpPush(d *Doc, pos buffer.Pos) {
	if d == nil {
		return
	}
	ws.jumps.back = pushCapped(ws.jumps.back, jumpLoc{d, pos})
	ws.jumps.fwd = nil
}

// JumpCounts is the length of the back and forward lists (for tests).
func (ws *Workspace) JumpCounts() (back, forward int) {
	return len(ws.jumps.back), len(ws.jumps.fwd)
}

// JumpBack goes to the newest origin on the back list, remembering the place
// it leaves (d at pos) on the forward list. It returns the Doc now active
// and the position to put the cursor on; ok is false when there is nothing
// to go back to (entries that cannot be reopened are dropped on the way).
func (ws *Workspace) JumpBack(d *Doc, pos buffer.Pos) (*Doc, buffer.Pos, bool) {
	return ws.jumpStep(d, pos, &ws.jumps.back, &ws.jumps.fwd)
}

// JumpForward is JumpBack the other way.
func (ws *Workspace) JumpForward(d *Doc, pos buffer.Pos) (*Doc, buffer.Pos, bool) {
	return ws.jumpStep(d, pos, &ws.jumps.fwd, &ws.jumps.back)
}

func (ws *Workspace) jumpStep(d *Doc, pos buffer.Pos, from, to *[]jumpLoc) (*Doc, buffer.Pos, bool) {
	for len(*from) > 0 {
		n := len(*from) - 1
		loc := (*from)[n]
		*from = (*from)[:n]
		nd, ok := ws.reopen(loc.doc)
		if !ok {
			continue
		}
		if d != nil {
			*to = pushCapped(*to, jumpLoc{d, pos})
		}
		return nd, ClampPos(nd.Buf, loc.pos), true
	}
	return nil, buffer.Pos{}, false
}

// reopen makes d's tab the active one, reopening it when it was closed.
func (ws *Workspace) reopen(d *Doc) (*Doc, bool) {
	if i := ws.indexOf(d); i >= 0 {
		ws.Activate(i)
		return d, true
	}
	switch d.Kind {
	case File:
		if _, err := os.Stat(d.Path); err != nil {
			return nil, false
		}
		nd, err := ws.OpenFile(d.Path)
		return nd, err == nil
	case Scratch:
		if d.ID == "" {
			return nil, false // never written: nothing to come back to
		}
		nd, err := ws.OpenScratch(d.ID)
		return nd, err == nil
	}
	return nil, false
}

// OpenTarget opens an LSP target's tab (switching to it if it is open): its
// Doc when still open, else the scratch it is in, else the file.
func (ws *Workspace) OpenTarget(t LSPTarget) (*Doc, error) {
	if t.Doc != nil {
		if i := ws.indexOf(t.Doc); i >= 0 {
			ws.Activate(i)
			return t.Doc, nil
		}
	}
	if t.ScratchID != "" {
		return ws.OpenScratch(t.ScratchID)
	}
	return ws.OpenFile(t.Path)
}

// ClampPos moves pos inside b's text: a line past the end becomes the end of
// the last line, a column past the end of its line the end of that line, and
// a column inside a character the start of that character.
func ClampPos(b *buffer.Buffer, pos buffer.Pos) buffer.Pos {
	if pos.Line < 0 {
		pos = buffer.Pos{}
	}
	if n := b.LineCount(); pos.Line >= n {
		pos.Line = n - 1
		pos.Col = len(b.Line(pos.Line))
	}
	line := b.Line(pos.Line)
	pos.Col = max(0, min(pos.Col, len(line)))
	for pos.Col > 0 && pos.Col < len(line) && !utf8.RuneStart(line[pos.Col]) {
		pos.Col--
	}
	return pos
}
