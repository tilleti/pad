package buffer

import "slices"

// storage is the small interface behind which the text lives, so the
// slice-of-lines implementation can be swapped (rope, piece table) later.
// Lines never contain a line terminator.
type storage interface {
	// Len is the number of lines; always at least 1.
	Len() int
	// Line returns line i without terminator.
	Line(i int) string
	// Splice replaces the range [from, to) with the given lines (at least
	// one). Positions must be valid and from <= to.
	Splice(from, to Pos, repl []string)
}

type lineStore struct {
	lines []string
}

func (s *lineStore) Len() int          { return len(s.lines) }
func (s *lineStore) Line(i int) string { return s.lines[i] }

func (s *lineStore) Splice(from, to Pos, repl []string) {
	head := s.lines[from.Line][:from.Col]
	tail := s.lines[to.Line][to.Col:]
	nl := make([]string, len(repl))
	copy(nl, repl)
	nl[0] = head + nl[0]
	nl[len(nl)-1] += tail // if len(nl)==1 this is head+repl+tail
	s.lines = slices.Replace(s.lines, from.Line, to.Line+1, nl...)
}
