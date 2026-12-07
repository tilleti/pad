package ui

import (
	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// Problem underlines (P4-12). The editor gets the tab's merged problem list
// from the App before each draw (Editor.probs) and, for every text line it
// draws, asks for the line's underline segments. Only the visible lines are
// looked at: ProblemList.ForLine is a binary search, so a 10 000 line file
// with a thousand problems draws as fast as one without.
//
// A cluster's underline is added to whatever style it has from syntax
// colours; a find match or the selection replaces the underline (they "draw
// over" it, P3-7 precedence: match, then selection, then syntax).

// uSeg is the part of one line a problem covers, as byte offsets.
type uSeg struct {
	start, end int
	point      bool // an empty range: underlines the one cell at start
	u          api.Underline
}

// lineUnder is the segments of the line being drawn.
type lineUnder struct{ segs []uSeg }

// severityUnder maps a problem severity to its underline kind. Information
// and hints share the dim wave.
func severityUnder(sev int) api.Underline {
	switch sev {
	case app.ProblemError:
		return api.UnderError
	case app.ProblemWarning:
		return api.UnderWarning
	case app.ProblemSpelling:
		return api.UnderSpell
	}
	return api.UnderInfo
}

// underFor works out the segments for text line `line` (whose text is
// lineLen bytes long). The returned value is valid until the next call.
func (e *Editor) underFor(line, lineLen int) lineUnder {
	if e.probs == nil || len(e.probs.Items) == 0 {
		return lineUnder{}
	}
	e.uProbs = e.probs.ForLine(line, e.uProbs[:0])
	e.uSegs = e.uSegs[:0]
	for _, p := range e.uProbs {
		seg := uSeg{start: 0, end: lineLen, u: severityUnder(p.Severity)}
		if p.Start.Line == line {
			seg.start = min(p.Start.Col, lineLen)
		}
		if p.End.Line == line {
			seg.end = min(p.End.Col, lineLen)
		}
		if p.Point() {
			seg.point, seg.end = true, seg.start
		} else if seg.end <= seg.start {
			continue // nothing of the range is on this line
		}
		e.uSegs = append(e.uSegs, seg)
	}
	return lineUnder{e.uSegs}
}

// at is the underline of the cluster spanning bytes [from, to) of the line;
// the most severe wins (the kinds are numbered by severity).
func (l lineUnder) at(from, to int) api.Underline {
	best := api.UnderNone
	for _, s := range l.segs {
		hit := s.start < to && s.end > from
		if s.point {
			hit = s.start >= from && s.start < to
		}
		if hit && (best == api.UnderNone || s.u < best) {
			best = s.u
		}
	}
	return best
}

// atEnd is the underline for the cell just after the line's last character:
// where a point at the end of the line goes.
func (l lineUnder) atEnd(lineLen int) api.Underline {
	best := api.UnderNone
	for _, s := range l.segs {
		if s.point && s.start >= lineLen && (best == api.UnderNone || s.u < best) {
			best = s.u
		}
	}
	return best
}
