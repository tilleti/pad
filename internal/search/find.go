package search

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// CaseMode says how letter case is treated when matching.
type CaseMode int

const (
	// Smart is case-insensitive unless the query contains an uppercase letter
	// (P2-4). It is the zero value, so it is the default.
	Smart CaseMode = iota
	// Sensitive always distinguishes case.
	Sensitive
	// Insensitive never distinguishes case.
	Insensitive
)

// Options are the find toggles (P2-4).
type Options struct {
	Case      CaseMode
	WholeWord bool // a match may not touch a letter, digit, mark or '_' on a word edge
	Regex     bool // the query is a Go regexp (RE2) pattern
}

// Match is one hit inside a line. Start and End are byte offsets into that
// line (End is exclusive) and always fall on rune boundaries.
type Match struct {
	Line       int // 0-based, like the buffer
	Start, End int
}

// Matcher is a compiled query. It is safe for concurrent use.
type Matcher struct {
	opts  Options
	query string

	empty bool           // empty query: matches nothing
	fold  bool           // case-insensitive
	re    *regexp.Regexp // regex mode only
	// plain mode, case-insensitive: the query as runes, and the first rune's
	// fold orbit (every rune that equals it ignoring case) for fast scanning.
	qrunes []rune
	first  string
}

// Compile prepares query for matching. An empty query is valid and matches
// nothing. An invalid regex (or a query that is not valid UTF-8) returns an
// error whose text is short enough to show in the find bar.
func Compile(query string, o Options) (*Matcher, error) {
	m := &Matcher{opts: o, query: query}
	if query == "" {
		m.empty = true
		return m, nil
	}
	if !utf8.ValidString(query) {
		return nil, errors.New("query is not valid UTF-8")
	}
	switch o.Case {
	case Sensitive:
	case Insensitive:
		m.fold = true
	default:
		m.fold = !hasUpper(query, o.Regex)
	}
	if o.Regex {
		pat := query
		if m.fold {
			pat = "(?i)" + pat
		}
		re, err := regexp.Compile(pat)
		if err != nil {
			var se *syntax.Error
			if errors.As(err, &se) {
				return nil, fmt.Errorf("invalid regex: %s", se.Code)
			}
			return nil, errors.New("invalid regex")
		}
		m.re = re
		return m, nil
	}
	if m.fold {
		m.qrunes = []rune(query)
		m.first = orbit(m.qrunes[0])
	}
	return m, nil
}

// Query returns the query text the matcher was compiled from.
func (m *Matcher) Query() string { return m.query }

// Options returns the options the matcher was compiled with.
func (m *Matcher) Options() Options { return m.opts }

// IsRegex reports whether the matcher is in regex mode.
func (m *Matcher) IsRegex() bool { return m != nil && m.re != nil }

// hasUpper reports whether q contains an uppercase letter. In regex mode the
// rune after a backslash is skipped so escapes like \S, \D and \W do not
// switch smart case on.
func hasUpper(q string, regex bool) bool {
	esc := false
	for _, r := range q {
		if regex {
			if esc {
				esc = false
				continue
			}
			if r == '\\' {
				esc = true
				continue
			}
		}
		if unicode.IsUpper(r) {
			return true
		}
	}
	return false
}

// orbit returns r and every rune that is equal to it when case is ignored
// (Unicode simple case folding, the same relation Go's regexp (?i) uses).
func orbit(r rune) string {
	var sb strings.Builder
	sb.WriteRune(r)
	for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
		sb.WriteRune(f)
	}
	return sb.String()
}

// foldEq reports whether a and b are equal ignoring case (simple folding).
func foldEq(a, b rune) bool {
	if a == b {
		return true
	}
	for f := unicode.SimpleFold(a); f != a; f = unicode.SimpleFold(f) {
		if f == b {
			return true
		}
	}
	return false
}

// span is one match inside a line; sub holds regexp submatch offsets when
// they were asked for.
type span struct {
	start, end int
	sub        []int
}

func isWordRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
}

// wholeWord applies the whole-word rule to line[s:e]. Like VS Code, a side is
// only checked when the match itself has a word character on that edge, so
// "foo(" still matches in "foo(x" while "foo" does not match in "foobar".
// Go's \b is ASCII-only, so this is done by hand.
func wholeWord(line string, s, e int) bool {
	if s > 0 {
		if r, _ := utf8.DecodeRuneInString(line[s:]); isWordRune(r) {
			if p, _ := utf8.DecodeLastRuneInString(line[:s]); isWordRune(p) {
				return false
			}
		}
	}
	if e < len(line) {
		if r, _ := utf8.DecodeLastRuneInString(line[s:e]); isWordRune(r) {
			if n, _ := utf8.DecodeRuneInString(line[e:]); isWordRune(n) {
				return false
			}
		}
	}
	return true
}

// index finds the next plain-mode occurrence at or after byte pos and returns
// its [start, end), or -1, -1.
func (m *Matcher) index(line string, pos int) (int, int) {
	if m.fold {
		return m.foldIndex(line, pos)
	}
	for pos <= len(line) {
		i := strings.Index(line[pos:], m.query)
		if i < 0 {
			return -1, -1
		}
		s := pos + i
		e := s + len(m.query)
		if runeBoundary(line, s) && runeBoundary(line, e) {
			return s, e
		}
		pos = s + 1
	}
	return -1, -1
}

func runeBoundary(s string, i int) bool {
	return i <= 0 || i >= len(s) || utf8.RuneStart(s[i])
}

// foldIndex is the case-insensitive plain search. It jumps between runes that
// equal the query's first rune ignoring case, then compares the rest rune by
// rune. This is the same relation as regexp "(?i)" + QuoteMeta(query), without
// the regexp engine's per-byte cost (a test checks the two agree).
func (m *Matcher) foldIndex(line string, pos int) (int, int) {
	for pos < len(line) {
		i := strings.IndexAny(line[pos:], m.first)
		if i < 0 {
			return -1, -1
		}
		s := pos + i
		j := s
		ok := true
		for _, q := range m.qrunes {
			if j >= len(line) {
				ok = false
				break
			}
			r, w := utf8.DecodeRuneInString(line[j:])
			if !foldEq(r, q) {
				ok = false
				break
			}
			j += w
		}
		if ok {
			return s, j
		}
		_, w := utf8.DecodeRuneInString(line[s:])
		pos = s + w
	}
	return -1, -1
}

// spans appends the matches in line to dst, in order and non-overlapping.
// With sub set, regex spans carry their submatch offsets.
func (m *Matcher) spans(dst []span, line string, sub bool) []span {
	if m == nil || m.empty || line == "" {
		return dst
	}
	if m.re != nil {
		return m.regexSpans(dst, line, sub)
	}
	pos := 0
	for pos < len(line) {
		s, e := m.index(line, pos)
		if s < 0 {
			break
		}
		if m.opts.WholeWord && !wholeWord(line, s, e) {
			_, w := utf8.DecodeRuneInString(line[s:])
			pos = s + w // retry one rune later: a shifted match may be valid
			continue
		}
		dst = append(dst, span{start: s, end: e})
		pos = e
	}
	return dst
}

// regexSpans is spans for regex mode. Empty matches are skipped. With
// WholeWord, a regex match that fails the boundary test is dropped, not
// retried at another length.
func (m *Matcher) regexSpans(dst []span, line string, sub bool) []span {
	var all [][]int
	if sub {
		all = m.re.FindAllStringSubmatchIndex(line, -1)
	} else {
		all = m.re.FindAllStringIndex(line, -1)
	}
	for _, loc := range all {
		s, e := loc[0], loc[1]
		if e <= s {
			continue
		}
		if m.opts.WholeWord && !wholeWord(line, s, e) {
			continue
		}
		sp := span{start: s, end: e}
		if sub {
			sp.sub = loc
		}
		dst = append(dst, sp)
	}
	return dst
}

// FindAll returns the matches in lines, in order. Each line is matched on its
// own, so ^ and $ anchor to the line and nothing spans lines. limit <= 0 means
// no limit. A nil matcher or an empty query finds nothing.
func FindAll(m *Matcher, lines []string, limit int) []Match {
	if m == nil || m.empty {
		return nil
	}
	var out []Match
	var buf []span
	for i, line := range lines {
		buf = m.spans(buf[:0], line, false)
		for _, sp := range buf {
			out = append(out, Match{Line: i, Start: sp.start, End: sp.end})
			if limit > 0 && len(out) >= limit {
				return out
			}
		}
	}
	return out
}

// FindInLine returns the matches in a single line, all with the given line
// number. It is for re-matching one edited line.
func (m *Matcher) FindInLine(lineNo int, line string) []Match {
	var out []Match
	for _, sp := range m.spans(nil, line, false) {
		out = append(out, Match{Line: lineNo, Start: sp.start, End: sp.end})
	}
	return out
}

// Next returns the index in matches of the first match that starts at or after
// (line, col), wrapping to the first match when there is none. It returns -1
// when matches is empty. matches must be in order, as FindAll returns them.
func Next(matches []Match, line, col int) int {
	if len(matches) == 0 {
		return -1
	}
	// Binary search for the first match not before the cursor.
	lo, hi := 0, len(matches)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if before(matches[mid], line, col) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == len(matches) {
		return 0
	}
	return lo
}

// Prev returns the index of the last match that starts before (line, col),
// wrapping to the last match when there is none. It returns -1 when matches is
// empty.
func Prev(matches []Match, line, col int) int {
	if len(matches) == 0 {
		return -1
	}
	// First match at or after the cursor, without wrapping.
	lo, hi := 0, len(matches)
	for lo < hi {
		mid := int(uint(lo+hi) >> 1)
		if before(matches[mid], line, col) {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	if lo == 0 {
		return len(matches) - 1 // nothing before the cursor: wrap
	}
	return lo - 1
}

// before reports whether m starts before (line, col).
func before(m Match, line, col int) bool {
	return m.Line < line || (m.Line == line && m.Start < col)
}
