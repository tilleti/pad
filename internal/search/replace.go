package search

import (
	"slices"
	"strings"
)

// Edit replaces line[Start:End] (which holds Old) with New. Offsets are bytes
// within the line.
type Edit struct {
	Line       int
	Start, End int
	Old, New   string
}

// Replace returns the text that should replace match in line. Plain queries
// use repl as is. Regex queries expand $1, ${name} and $$ with Go's
// regexp.Expand rules (note that "$1abc" reads "1abc" as a group name; write
// "${1}abc"). repl is expected to be one line.
func (m *Matcher) Replace(line string, match Match, repl string) string {
	if m == nil || m.re == nil {
		return repl
	}
	for _, sp := range m.regexSpans(nil, line, true) {
		if sp.start == match.Start && sp.end == match.End {
			return string(m.re.ExpandString(nil, repl, line, sp.sub))
		}
	}
	// The match no longer exists in this line: leave the text unchanged.
	if match.Start >= 0 && match.End <= len(line) && match.Start <= match.End {
		return line[match.Start:match.End]
	}
	return ""
}

// PlanReplace lists the edits that replace every match in lines with repl,
// in order and non-overlapping. Nothing is changed.
func PlanReplace(m *Matcher, lines []string, repl string) []Edit {
	if m == nil || m.empty {
		return nil
	}
	var edits []Edit
	var buf []span
	needSub := m.re != nil
	for i, line := range lines {
		buf = m.spans(buf[:0], line, needSub)
		for _, sp := range buf {
			n := repl
			if needSub {
				n = string(m.re.ExpandString(nil, repl, line, sp.sub))
			}
			edits = append(edits, Edit{Line: i, Start: sp.start, End: sp.end, Old: line[sp.start:sp.end], New: n})
		}
	}
	return edits
}

// ApplyEdits returns a copy of lines with edits applied; lines is not
// modified. Edits are taken in (Line, Start) order. An edit that is out of
// range or overlaps the previous edit on its line is ignored, so a filtered
// plan (for example with some preview rows unticked) is always safe to apply.
func ApplyEdits(lines []string, edits []Edit) []string {
	out := slices.Clone(lines)
	if len(edits) == 0 {
		return out
	}
	sorted := sortedEdits(edits)
	for i := 0; i < len(sorted); {
		j := i
		for j < len(sorted) && sorted[j].Line == sorted[i].Line {
			j++
		}
		if l := sorted[i].Line; l >= 0 && l < len(out) {
			out[l] = applyLine(out[l], sorted[i:j])
		}
		i = j
	}
	return out
}

// PreviewLine returns line before and after applying edits, for the "each
// changed line before and after" preview. Pass the edits for this one line
// (their Line field is not checked).
func PreviewLine(line string, edits []Edit) (before, after string) {
	return line, applyLine(line, sortedEdits(edits))
}

func cmpEdit(a, b Edit) int {
	if a.Line != b.Line {
		return a.Line - b.Line
	}
	return a.Start - b.Start
}

// sortedEdits returns edits in (Line, Start) order, copying only if needed.
func sortedEdits(edits []Edit) []Edit {
	if slices.IsSortedFunc(edits, cmpEdit) {
		return edits
	}
	s := slices.Clone(edits)
	slices.SortStableFunc(s, cmpEdit)
	return s
}

// applyLine applies same-line edits sorted by Start.
func applyLine(line string, edits []Edit) string {
	var sb strings.Builder
	pos := 0
	applied := false
	for _, e := range edits {
		if e.Start < pos || e.End < e.Start || e.End > len(line) {
			continue
		}
		sb.WriteString(line[pos:e.Start])
		sb.WriteString(e.New)
		pos = e.End
		applied = true
	}
	if !applied {
		return line
	}
	sb.WriteString(line[pos:])
	return sb.String()
}
