// Package syntax implements syntax highlighting on top of Chroma. It has no
// terminal imports: it turns text into spans of abstract token classes, and
// the UI decides how each class looks.
package syntax

import (
	"runtime"
	"strings"
	"sync"

	"github.com/alecthomas/chroma/v2"
	"github.com/alecthomas/chroma/v2/lexers"
)

// Limits: a file over MaxBytes is not highlighted at all, and a line over
// MaxLine bytes is left plain (a minified file would otherwise stall the lexer).
const (
	MaxBytes = 2 << 20
	MaxLine  = 4000
)

// Class is the small set of token kinds the UI colours.
type Class uint8

// Token classes. Plain is the zero value: text without a span.
const (
	Plain Class = iota
	Keyword
	String
	Comment
	Number
	Type // types and builtins
	Punct
)

// Span is a coloured run of one line, in byte offsets: [Start, End).
type Span struct {
	Start, End int
	Class      Class
}

// Lexer wraps a Chroma lexer. The zero *Lexer (nil) means "no highlighting".
type Lexer struct {
	name string
	lex  chroma.Lexer
}

// Name is the language name, e.g. "Go".
func (l *Lexer) Name() string { return l.name }

var (
	lexMu    sync.Mutex
	lexCache = map[string]*Lexer{}
)

// LexerFor chooses a lexer by file extension (with the dot, any case); it
// returns nil when there is none, so the text stays plain. The answer is
// cached because Chroma's lookup scans every lexer.
func LexerFor(ext string) *Lexer {
	ext = strings.ToLower(ext)
	if ext == "" || ext == "." {
		return nil
	}
	lexMu.Lock()
	defer lexMu.Unlock()
	if l, ok := lexCache[ext]; ok {
		return l
	}
	var out *Lexer
	if cl := lexers.Match("file" + ext); cl != nil {
		name := cl.Config().Name
		if name != "plaintext" && name != "fallback" {
			out = &Lexer{name: name, lex: cl}
		}
	}
	lexCache[ext] = out
	return out
}

// ClassOf maps a Chroma token type to a Class.
func ClassOf(t chroma.TokenType) Class {
	switch t {
	case chroma.KeywordType, chroma.NameBuiltin, chroma.NameBuiltinPseudo,
		chroma.NameClass, chroma.NameTag, chroma.NameDecorator:
		return Type
	case chroma.CommentPreproc, chroma.CommentPreprocFile:
		return Keyword
	case chroma.GenericHeading, chroma.GenericSubheading:
		return Keyword
	}
	switch t.SubCategory() {
	case chroma.LiteralString:
		return String
	case chroma.LiteralNumber:
		return Number
	}
	switch t.Category() {
	case chroma.Keyword:
		return Keyword
	case chroma.Comment:
		return Comment
	case chroma.Operator, chroma.Punctuation:
		return Punct
	}
	return Plain
}

// Result is the highlighting of one version of a text.
type Result struct {
	Version uint64   // the buffer version it was computed for
	Lines   []string // the lines it covers, to find the first one edited since
	Spans   [][]Span // per line; nil for a plain line
	Skipped bool     // too large: nothing is highlighted
}

// Highlight tokenizes lines (without terminators) and returns the result
// tagged with version. It is safe to call from any goroutine on a snapshot.
func (l *Lexer) Highlight(version uint64, lines []string) *Result {
	r := &Result{Version: version, Lines: lines}
	total := 0
	for _, s := range lines {
		total += len(s) + 1
	}
	if l == nil || total > MaxBytes {
		r.Skipped = true
		return r
	}
	r.Spans = make([][]Span, len(lines))
	cuts := chunkCuts(lines, total)
	if len(cuts) == 2 {
		l.run(lines, r.Spans)
		return r
	}
	var wg sync.WaitGroup
	for i := 0; i+1 < len(cuts); i++ {
		wg.Add(1)
		go func(a, b int) {
			defer wg.Done()
			l.run(lines[a:b], r.Spans[a:b]) // each chunk writes only its own part of Spans
		}(cuts[i], cuts[i+1])
	}
	wg.Wait()
	return r
}

// ParallelMin is the size above which Highlight splits the text into chunks
// lexed in parallel. Chunks start at blank lines, so a multi-line comment or
// string that holds a blank line can mis-colour the rest of its chunk; below
// this size the text is lexed in one piece and is exact.
const ParallelMin = 256 << 10

// chunkCuts returns line indexes 0 = c[0] < ... < c[n] = len(lines) at which
// to split; just {0, len} when the text is lexed whole.
func chunkCuts(lines []string, total int) []int {
	n := min(runtime.GOMAXPROCS(0), 8)
	if total < ParallelMin || n < 2 {
		return []int{0, len(lines)}
	}
	cuts := []int{0}
	target, size := total/n, 0
	for i, s := range lines {
		size += len(s) + 1
		if size >= target && strings.TrimSpace(s) == "" && i+1 < len(lines) && len(cuts) < n {
			cuts = append(cuts, i+1)
			size = 0
		}
	}
	return append(cuts, len(lines))
}

// run lexes lines and fills out (same length) with their spans.
func (l *Lexer) run(lines []string, out [][]Span) {
	var sb strings.Builder
	for i, s := range lines {
		if i > 0 {
			sb.WriteByte('\n')
		}
		if len(s) <= MaxLine { // a long line is fed empty: no spans for it
			sb.WriteString(s)
		}
	}
	it, err := l.lex.Tokenise(nil, sb.String())
	if err != nil {
		return
	}
	line, col := 0, 0
	for tok := it(); tok != chroma.EOF; tok = it() {
		c := ClassOf(tok.Type)
		v := tok.Value
		for v != "" && line < len(lines) {
			seg, rest, nl := strings.Cut(v, "\n")
			if len(seg) > 0 && c != Plain && len(lines[line]) <= MaxLine {
				end := min(col+len(seg), len(lines[line]))
				if col < end {
					add(out, line, col, end, c)
				}
			}
			col += len(seg)
			if nl {
				line++
				col = 0
			}
			v = rest
		}
	}
}

// add appends a span, merging it into the previous one when they touch.
func add(out [][]Span, line, a, b int, c Class) {
	sp := out[line]
	if n := len(sp); n > 0 && sp[n-1].End == a && sp[n-1].Class == c {
		sp[n-1].End = b
		return
	}
	out[line] = append(sp, Span{a, b, c})
}

// At is the class of byte offset off on line.
func (r *Result) At(line, off int) Class {
	if r == nil || line < 0 || line >= len(r.Spans) {
		return Plain
	}
	sp := r.Spans[line]
	lo, hi := 0, len(sp)
	for lo < hi { // first span ending after off
		m := (lo + hi) / 2
		if sp[m].End <= off {
			lo = m + 1
		} else {
			hi = m
		}
	}
	if lo < len(sp) && sp[lo].Start <= off {
		return sp[lo].Class
	}
	return Plain
}

// FirstChanged returns the first line where the text now (n lines, line(i))
// differs from the text the result was computed for, or n when nothing
// before the end differs. Lines before it still have valid spans.
func (r *Result) FirstChanged(n int, line func(int) string) int {
	m := min(n, len(r.Lines))
	for i := 0; i < m; i++ {
		if r.Lines[i] != line(i) { // same string data: Go compares pointers first
			return i
		}
	}
	if n != len(r.Lines) {
		return m
	}
	return n
}
