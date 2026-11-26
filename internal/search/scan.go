package search

import "strings"

// TextMatch is a Match plus the text of its line, which is what a results
// list shows and what replace planning needs.
type TextMatch struct {
	Match
	Text string // the line, without its terminator
}

// SplitLines splits file contents into lines exactly as buffer.New does: on
// "\n", dropping one "\r" before each "\n" (so CRLF files work), with the
// last line (which has no terminator) kept as is and a trailing break giving
// a final empty line. A lone "\r" is not a break, matching the buffer.
func SplitLines(data []byte) []string {
	lines := strings.Split(string(data), "\n")
	for i := 0; i < len(lines)-1; i++ {
		lines[i] = strings.TrimSuffix(lines[i], "\r")
	}
	return lines
}

// ScanText finds matches in file contents, splitting lines the way SplitLines
// does but without building the slice. Line numbers are 0-based, the same as
// the buffer; add 1 for display. limit <= 0 means no limit.
func ScanText(m *Matcher, data []byte, limit int) []TextMatch {
	if m == nil || m.empty {
		return nil
	}
	s := string(data) // one copy; the lines below are substrings of it
	var out []TextMatch
	var buf []span
	for n, start := 0, 0; start <= len(s); n++ {
		var line string
		if end := strings.IndexByte(s[start:], '\n'); end < 0 {
			line = s[start:]
			start = len(s) + 1
		} else {
			line = strings.TrimSuffix(s[start:start+end], "\r")
			start += end + 1
		}
		buf = m.spans(buf[:0], line, false)
		for _, sp := range buf {
			out = append(out, TextMatch{Match: Match{Line: n, Start: sp.start, End: sp.end}, Text: line})
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}
