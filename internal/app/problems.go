package app

import (
	"sort"

	"github.com/tilleti/pad/internal/buffer"
)

// Problems (P4-12): what is wrong with the text of a tab, from any number of
// sources. The language server is one source ("lsp", fed from
// LSPDiagnostics); the spell checker (work item 7) is another, through
// Workspace.SetProblems. Each source reports positions for the buffer version
// it looked at; the workspace carries them through the edits made since
// (buffer.EditsSince) so they stay on the right text until the source reports
// again, and merges them into one sorted list per tab.
//
// Everything here runs on the UI goroutine.

// Problem severities. 1 to 4 are the LSP ones; spelling is its own kind: it is
// drawn differently, listed with its own mark and not counted as an error or a
// warning.
const (
	ProblemError    = 1
	ProblemWarning  = 2
	ProblemInfo     = 3
	ProblemHint     = 4
	ProblemSpelling = 5
)

// LSPProblemSource is the name of the language server's source.
const LSPProblemSource = "lsp"

// Problem is one underlined range with its message.
type Problem struct {
	Start, End buffer.Pos // byte columns, End exclusive; Start == End is a point
	Severity   int        // ProblemError .. ProblemSpelling
	Message    string
	Source     string // who found it ("gopls", "harper", ...)
	Code       string
}

// Point reports whether the range is empty.
func (p Problem) Point() bool { return p.Start == p.End }

// Covers reports whether position q is on the problem's text. A point covers
// only its own position.
func (p Problem) Covers(q buffer.Pos) bool {
	if p.Point() {
		return q == p.Start
	}
	return !q.Less(p.Start) && q.Less(p.End)
}

// ProblemList is a tab's merged problems, mapped to the buffer's current
// text. It is immutable: a change makes a new list.
type ProblemList struct {
	// Items are sorted by Start, then severity (most severe first), then End.
	Items []Problem
	// Counts by kind. The status line shows Errors and Warnings only.
	Errors, Warnings, Infos, Hints, Spelling int

	multi []int // indexes of items that span lines, for ForLine
}

// Len is the number of items (0 for a nil list).
func (pl *ProblemList) Len() int {
	if pl == nil {
		return 0
	}
	return len(pl.Items)
}

// ForLine appends to dst the items that touch line (starting on it, or
// running over it from an earlier line) and returns it. Cost: a binary
// search plus the few multi-line items, so drawing a screen full of lines
// stays cheap with thousands of problems.
func (pl *ProblemList) ForLine(line int, dst []Problem) []Problem {
	if pl == nil {
		return dst
	}
	n := len(pl.Items)
	i := sort.Search(n, func(i int) bool { return pl.Items[i].Start.Line >= line })
	for ; i < n && pl.Items[i].Start.Line == line; i++ {
		dst = append(dst, pl.Items[i])
	}
	for _, j := range pl.multi {
		if it := pl.Items[j]; it.Start.Line < line && it.End.Line >= line {
			dst = append(dst, it)
		}
	}
	return dst
}

// At returns the most severe problem on the text at p. A range that ends
// exactly at p counts too (the cursor just after a word), but only when
// nothing covers p itself.
func (pl *ProblemList) At(p buffer.Pos) (Problem, bool) {
	var best, edge Problem
	var haveBest, haveEdge bool
	for _, it := range pl.ForLine(p.Line, nil) {
		switch {
		case it.Covers(p):
			if !haveBest || it.Severity < best.Severity {
				best, haveBest = it, true
			}
		case !it.Point() && it.End == p:
			if !haveEdge || it.Severity < edge.Severity {
				edge, haveEdge = it, true
			}
		}
	}
	if haveBest {
		return best, true
	}
	return edge, haveEdge
}

// Next returns the index of the first item that starts after cur, wrapping to
// the first one; -1 for an empty list.
func (pl *ProblemList) Next(cur buffer.Pos) int {
	n := pl.Len()
	if n == 0 {
		return -1
	}
	i := sort.Search(n, func(i int) bool { return cur.Less(pl.Items[i].Start) })
	if i == n {
		return 0
	}
	return i
}

// Prev returns the index of the first of the items at the last start before
// cur, wrapping to the last position; -1 for an empty list. (Several items
// can start at one position; stepping lands on the first of them, so the
// "3 of 7" count and Next agree.)
func (pl *ProblemList) Prev(cur buffer.Pos) int {
	n := pl.Len()
	if n == 0 {
		return -1
	}
	i := sort.Search(n, func(i int) bool { return !pl.Items[i].Start.Less(cur) }) // first with Start >= cur
	if i == 0 {
		i = n // wrap: the last item
	}
	at := pl.Items[i-1].Start
	return sort.Search(n, func(j int) bool { return !pl.Items[j].Start.Less(at) })
}

// problemSource is one source's problems, mapped as far as ver.
type problemSource struct {
	buf   *buffer.Buffer
	ver   uint64
	items []Problem
}

// advance carries the items to the buffer's current version. When the edits
// are not known any more (or the buffer is another one) the items are
// dropped: better nothing than the wrong text underlined.
func (s *problemSource) advance(buf *buffer.Buffer) {
	if len(s.items) == 0 || s.ver == buf.Version() && s.buf == buf {
		s.buf, s.ver = buf, buf.Version()
		return
	}
	edits, ok := buf.EditsSince(s.ver)
	if !ok || s.buf != buf {
		s.items = nil
	} else {
		for _, e := range edits {
			mapProblems(s.items, e)
		}
	}
	s.buf, s.ver = buf, buf.Version()
}

// mapProblems moves items through one edit in place. A range start moves
// with text inserted at it; a range end stays in front of text inserted at
// it; a range that was deleted collapses to the edit point.
func mapProblems(items []Problem, e buffer.Edit) {
	for i := range items {
		it := &items[i]
		it.Start = e.MapPos(it.Start, false)
		it.End = e.MapPos(it.End, true)
		if it.End.Less(it.Start) {
			it.End = it.Start // a point that moved: both ends go together
		}
	}
}

// docProblems is the per-tab state (Doc.probs).
type docProblems struct {
	srcs   map[string]*problemSource
	lspGen uint64 // LSPDiagnostics.Gen the "lsp" source was taken from
	list   *ProblemList
	buf    *buffer.Buffer
	ver    uint64
	dirty  bool // a source changed since list was built
}

func (ws *Workspace) docProblems(d *Doc) *docProblems {
	if d.probs == nil {
		d.probs = &docProblems{srcs: map[string]*problemSource{}}
	}
	return d.probs
}

// SetProblems replaces one source's problems for d. version is the buffer
// version the positions were computed for (d.Buf.Version() when they are
// fresh; an older version is fine: the workspace maps them forward through
// the edits since). Items need not be sorted. An empty items clears the
// source. This is the hook for the spell checker: it calls
// SetProblems(d, "spell", version, items) with Severity ProblemSpelling after
// each check. The name "lsp" belongs to the language server and is ignored.
func (ws *Workspace) SetProblems(d *Doc, source string, version uint64, items []Problem) {
	if source == LSPProblemSource {
		return
	}
	ws.setProblems(d, source, version, items)
}

func (ws *Workspace) setProblems(d *Doc, source string, version uint64, items []Problem) {
	dp := ws.docProblems(d)
	dp.dirty = true
	if len(items) == 0 {
		delete(dp.srcs, source)
		return
	}
	cp := append([]Problem(nil), items...)
	sortProblems(cp)
	version = min(version, d.Buf.Version())
	dp.srcs[source] = &problemSource{buf: d.Buf, ver: version, items: cp}
}

func sortProblems(items []Problem) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := items[i], items[j]
		switch {
		case a.Start != b.Start:
			return a.Start.Less(b.Start)
		case a.Severity != b.Severity:
			return a.Severity < b.Severity
		}
		return a.End.Less(b.End)
	})
}

// Problems returns d's problems for the buffer's current text: every source
// merged and mapped through the edits since it reported. The list is cached
// and rebuilt only when the text or a source changed, so calling it for every
// frame is cheap. The result is never nil.
func (ws *Workspace) Problems(d *Doc) *ProblemList {
	dp := ws.docProblems(d)
	if diag := ws.Diagnostics(d); diag.Gen != dp.lspGen {
		dp.lspGen = diag.Gen
		items := make([]Problem, len(diag.Items))
		for i, it := range diag.Items {
			items[i] = Problem{Start: it.Start, End: it.End, Severity: it.Severity, Message: it.Message, Source: it.Source, Code: it.Code}
		}
		ws.setProblems(d, LSPProblemSource, diag.Version, items)
	}
	if dp.list != nil && !dp.dirty && dp.buf == d.Buf && dp.ver == d.Buf.Version() {
		return dp.list
	}
	names := make([]string, 0, len(dp.srcs))
	for n := range dp.srcs {
		names = append(names, n)
	}
	sort.Strings(names) // "lsp" before "spell": a stable merge order
	var all []Problem
	nonEmpty := 0
	for _, n := range names {
		s := dp.srcs[n]
		s.advance(d.Buf)
		if len(s.items) > 0 {
			nonEmpty++
			all = append(all, s.items...)
		}
	}
	if nonEmpty > 1 {
		sortProblems(all) // one source is sorted already, and mapping keeps the order
	}
	dp.list = newProblemList(all)
	dp.buf, dp.ver, dp.dirty = d.Buf, d.Buf.Version(), false
	return dp.list
}

func newProblemList(items []Problem) *ProblemList {
	pl := &ProblemList{Items: items}
	for i, it := range items {
		if it.End.Line > it.Start.Line {
			pl.multi = append(pl.multi, i)
		}
		switch it.Severity {
		case ProblemError:
			pl.Errors++
		case ProblemWarning:
			pl.Warnings++
		case ProblemInfo:
			pl.Infos++
		case ProblemSpelling:
			pl.Spelling++
		default:
			pl.Hints++
		}
	}
	return pl
}
