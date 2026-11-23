package buffer

import (
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"
)

// Pos is a position in the buffer. Col is a BYTE offset into the line and,
// for positions handed out by cursor movement, always lies on a grapheme
// cluster boundary.
type Pos struct {
	Line, Col int
}

// Less reports whether p comes before q.
func (p Pos) Less(q Pos) bool {
	return p.Line < q.Line || (p.Line == q.Line && p.Col < q.Col)
}

// bounds returns the byte offsets of every grapheme cluster start in s,
// followed by len(s). For "" it returns [0].
func bounds(s string) []int {
	out := make([]int, 0, len(s)+1)
	it := graphemes.FromString(s)
	for it.Next() {
		out = append(out, it.Start())
	}
	return append(out, len(s))
}

// prevBoundary returns the largest cluster start strictly less than col
// (0 if there is none).
func prevBoundary(s string, col int) int {
	last := 0
	it := graphemes.FromString(s)
	for it.Next() {
		if it.Start() >= col {
			break
		}
		last = it.Start()
	}
	return last
}

// nextBoundary returns the smallest cluster end strictly greater than col
// (len(s) if there is none).
func nextBoundary(s string, col int) int {
	it := graphemes.FromString(s)
	for it.Next() {
		if it.End() > col {
			return it.End()
		}
	}
	return len(s)
}

// snapUp moves col forward to the nearest cluster boundary (itself if it is
// one). snapDown moves it backward.
func snapUp(s string, col int) int {
	if col <= 0 {
		return 0
	}
	if col >= len(s) {
		return len(s)
	}
	it := graphemes.FromString(s)
	for it.Next() {
		if it.Start() == col {
			return col
		}
		if it.End() > col {
			return it.End()
		}
	}
	return len(s)
}

func snapDown(s string, col int) int {
	if col <= 0 {
		return 0
	}
	if col >= len(s) {
		return len(s)
	}
	it := graphemes.FromString(s)
	for it.Next() {
		if it.End() > col {
			return it.Start()
		}
	}
	return len(s)
}

// clusterWidth is the display width of one cluster that starts at display
// column x.
func clusterWidth(cluster string, x, tabWidth int) int {
	if cluster == "\t" {
		return tabWidth - x%tabWidth
	}
	return displaywidth.String(cluster)
}

// displayCol returns the display column of byte offset col within line s.
func displayCol(s string, col, tabWidth int) int {
	x := 0
	it := graphemes.FromString(s)
	for it.Next() {
		if it.End() > col {
			break
		}
		x += clusterWidth(it.Value(), x, tabWidth)
	}
	return x
}

// colForDisplay returns the byte offset of the cluster that covers display
// column dcol (its start), or len(s) if dcol is past the end of the line.
func colForDisplay(s string, dcol, tabWidth int) int {
	x := 0
	it := graphemes.FromString(s)
	for it.Next() {
		w := clusterWidth(it.Value(), x, tabWidth)
		if dcol < x+w {
			return it.Start()
		}
		x += w
	}
	return len(s)
}

// endOf returns the position just after text inserted at at. text uses "\n"
// line breaks.
func endOf(at Pos, text string) Pos {
	n := strings.Count(text, "\n")
	if n == 0 {
		return Pos{at.Line, at.Col + len(text)}
	}
	last := text[strings.LastIndexByte(text, '\n')+1:]
	return Pos{at.Line + n, len(last)}
}

// singleCluster reports whether text is "\n" or exactly one grapheme
// cluster. Only such small edits take part in undo grouping.
func singleCluster(text string) bool {
	if text == "\n" {
		return true
	}
	if text == "" || strings.Contains(text, "\n") {
		return false
	}
	return nextBoundary(text, 0) == len(text)
}

type charClass int

const (
	classSpace charClass = iota
	classWord
	classPunct
)

// classOf classifies a grapheme cluster by its first rune.
func classOf(cluster string) charClass {
	for _, r := range cluster {
		switch {
		case r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r):
			return classWord
		case unicode.IsSpace(r):
			return classSpace
		default:
			return classPunct
		}
	}
	return classSpace
}

// normalizeNewlines turns "\r\n" and lone "\r" into "\n".
func normalizeNewlines(s string) string {
	if !strings.Contains(s, "\r") {
		return s
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return strings.ReplaceAll(s, "\r", "\n")
}
