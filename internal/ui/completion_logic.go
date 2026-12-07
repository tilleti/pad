package ui

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/ui/palette"
)

// The terminal-free half of completion (P4-15): which character starts a
// request, the word being completed, the client-side filter and ranking, the
// kind letters, the snippet-to-text conversion and the plan for accepting an
// item. The popup itself (keys, drawing, requests) is in completion.go.

// isIdentRune reports whether r can be part of the word being completed.
func isIdentRune(r rune) bool {
	return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

// wordStart is the byte column where the word that ends at col begins (col
// itself when the character before it is not a word character).
func wordStart(line string, col int) int {
	col = min(col, len(line))
	for col > 0 {
		r, n := utf8.DecodeLastRuneInString(line[:col])
		if !isIdentRune(r) {
			break
		}
		col -= n
	}
	return col
}

// triggerBefore reports whether line, cut at col, ends with one of the
// server's trigger characters.
func triggerBefore(line string, col int, triggers []string) bool {
	col = min(col, len(line))
	for _, t := range triggers {
		if t != "" && strings.HasSuffix(line[:col], t) {
			return true
		}
	}
	return false
}

// minAutoChars is how many characters of the word must be typed before the
// popup opens by itself (a trigger character needs none).
const minAutoChars = 2

// autoTrigger decides whether the text just typed (line cut at col, after the
// edit) should ask the server: a trigger character always does, a word
// character does once the word has minAutoChars characters.
func autoTrigger(line string, col int, triggers []string) bool {
	col = min(col, len(line))
	if triggerBefore(line, col, triggers) {
		return true
	}
	r, _ := utf8.DecodeLastRuneInString(line[:col])
	if !isIdentRune(r) {
		return false
	}
	return utf8.RuneCountInString(line[wordStart(line, col):col]) >= minAutoChars
}

// kindLetter is the one-letter mark of a CompletionItemKind: f function,
// method or constructor; v variable, field or property; t type (class,
// interface, struct, enum, type parameter); k keyword; m module; c constant
// or enum member; s snippet; a space for everything else.
func kindLetter(kind int) string {
	switch kind {
	case 2, 3, 4:
		return "f"
	case 5, 6, 10:
		return "v"
	case 7, 8, 13, 22, 25:
		return "t"
	case 14:
		return "k"
	case 9:
		return "m"
	case 20, 21:
		return "c"
	case 15:
		return "s"
	}
	return " "
}

// cRow is one line of the popup: an item of the server's list.
type cRow struct {
	idx   int // index in the server's items
	score int
}

// filterItems keeps the items that match the word being typed and ranks them.
// The query for an item is the line's text from the start of the item's
// replace range (when it is on this line, at or before the cursor) or else
// from wordCol, up to curCol; the palette's matcher scores it against
// FilterText (or Label). Best score first, ties by SortText then Label; an
// empty query keeps the server's order (SortText, then Label).
func filterItems(items []app.LSPCompletionItem, line string, curCol, curLine, wordCol int) []cRow {
	curCol = min(curCol, len(line))
	queries := map[int]palette.Query{}
	query := func(start int) (palette.Query, bool) {
		if start > curCol || start < 0 {
			return palette.Query{}, false
		}
		if q, ok := queries[start]; ok {
			return q, true
		}
		q := palette.ParseQuery(line[start:curCol])
		queries[start] = q
		return q, true
	}
	rows := make([]cRow, 0, len(items))
	for i := range items {
		it := &items[i]
		start := wordCol
		if e := it.Edit; e != nil && e.Range.Start.Line == curLine && e.Range.Start.Col <= curCol {
			start = e.Range.Start.Col
		}
		q, ok := query(start)
		if !ok {
			continue
		}
		text := it.FilterText
		if text == "" {
			text = it.Label
		}
		score, _, ok := q.Match(text)
		if !ok {
			continue
		}
		rows = append(rows, cRow{idx: i, score: score})
	}
	sortKey := func(i int) string {
		if items[i].SortText != "" {
			return items[i].SortText
		}
		return items[i].Label
	}
	sort.SliceStable(rows, func(a, b int) bool {
		ra, rb := rows[a], rows[b]
		if ra.score != rb.score {
			return ra.score > rb.score
		}
		if ka, kb := sortKey(ra.idx), sortKey(rb.idx); ka != kb {
			return ka < kb
		}
		return items[ra.idx].Label < items[rb.idx].Label
	})
	return rows
}

// snippetText turns LSP snippet syntax into plain text: $1 and ${1} give
// nothing, ${1:default} gives the default (placeholders nest), ${1|a,b|}
// gives the first choice, a variable ($NAME, ${NAME:default}) gives its
// default or nothing, and \$ \} \\ are literal. cursor is the byte offset in
// text where the cursor goes: at $0, else at the first of the lowest-numbered
// tabstop, else the end.
func snippetText(s string) (text string, cursor int) {
	p := snippetParser{s: s, zero: -1, first: -1}
	p.parse(false)
	switch {
	case p.zero >= 0:
		cursor = p.zero
	case p.first >= 0:
		cursor = p.first
	default:
		cursor = len(p.out)
	}
	return string(p.out), cursor
}

type snippetParser struct {
	s     string
	i     int
	out   []byte
	zero  int // offset of $0, -1 if none
	first int // offset of the lowest-numbered tabstop above 0, -1 if none
	low   int // that tabstop's number
}

// stop records tabstop n at the current end of the output.
func (p *snippetParser) stop(n int) {
	switch {
	case n == 0:
		if p.zero < 0 {
			p.zero = len(p.out)
		}
	case p.first < 0 || n < p.low:
		p.first, p.low = len(p.out), n
	}
}

// parse reads text into out until the end, or (inside a default) up to the
// closing "}".
func (p *snippetParser) parse(inDefault bool) {
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == '\\' && p.i+1 < len(p.s) && strings.IndexByte(`$}\`, p.s[p.i+1]) >= 0:
			p.out = append(p.out, p.s[p.i+1])
			p.i += 2
		case c == '}' && inDefault:
			return
		case c == '$':
			p.dollar()
		default:
			p.out = append(p.out, c)
			p.i++
		}
	}
}

// dollar handles the "$" at p.i.
func (p *snippetParser) dollar() {
	s := p.s
	j := p.i + 1
	switch {
	case j >= len(s):
		p.out = append(p.out, '$')
		p.i = j
	case s[j] >= '0' && s[j] <= '9':
		n, k := number(s, j)
		p.stop(n)
		p.i = k
	case isWordByte(s[j]):
		k := j
		for k < len(s) && isWordByte(s[k]) {
			k++
		}
		p.i = k // a variable: no value
	case s[j] == '{':
		p.braced(j + 1)
	default:
		p.out = append(p.out, '$')
		p.i = j
	}
}

// braced handles ${...} whose content starts at j.
func (p *snippetParser) braced(j int) {
	s := p.s
	switch {
	case j < len(s) && s[j] >= '0' && s[j] <= '9':
		n, k := number(s, j)
		p.stop(n)
		switch {
		case k < len(s) && s[k] == ':':
			p.i = k + 1
			p.parse(true)
		case k < len(s) && s[k] == '|':
			end := strings.Index(s[k+1:], "|}")
			if end < 0 {
				p.i = len(s)
				return
			}
			p.out = append(p.out, strings.SplitN(s[k+1:k+1+end], ",", 2)[0]...)
			p.i = k + 1 + end + 1
		default:
			p.i = k
		}
	case j < len(s) && isWordByte(s[j]):
		k := j
		for k < len(s) && isWordByte(s[k]) {
			k++
		}
		if k < len(s) && s[k] == ':' {
			p.i = k + 1
			p.parse(true)
		} else {
			p.i = k
		}
	default:
		p.i = j
		return
	}
	if p.i < len(s) && s[p.i] == '}' {
		p.i++
	}
}

func number(s string, j int) (n, next int) {
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		n = n*10 + int(s[j]-'0')
		j++
	}
	return n, j
}

func isWordByte(b byte) bool {
	return b == '_' || b >= 'a' && b <= 'z' || b >= 'A' && b <= 'Z'
}

// acceptCtx is the state accepting an item is planned against.
type acceptCtx struct {
	Cur     buffer.Pos // the cursor now
	WordCol int        // start of the word at the cursor now
	ReqCol  int        // the cursor's column when the list was asked
	SameVer bool       // the buffer is exactly as it was when the list was asked
}

// acceptPlan is what accepting an item does: all the edits as one
// ReplaceRanges call (so one undo step) and where the cursor ends.
type acceptPlan struct {
	Edits  []buffer.Replacement
	Cursor buffer.Pos
	// Skipped: the item's additional edits (auto-imports) could not be mapped
	// safely and were left out.
	Skipped bool
}

// planAccept maps an item onto the text as it is now. The main edit is the
// item's text edit with its range's end extended over what was typed since
// the list was asked (the range start is where the word starts, so it holds),
// or else the word before the cursor replaced by InsertText (or Label).
// Additional edits are positions in the old text: they are applied when the
// text is as it was, or when they lie on other lines or before the main edit
// on its line (typing happened after that); otherwise all are skipped, as
// they are when they overlap each other or the main edit.
func planAccept(it *app.LSPCompletionItem, x acceptCtx) acceptPlan {
	cur := x.Cur
	from, to := buffer.Pos{Line: cur.Line, Col: x.WordCol}, cur
	text := it.InsertText
	if text == "" {
		text = it.Label
	}
	if e := it.Edit; e != nil && e.Range.Start.Line == cur.Line && e.Range.Start.Col <= cur.Col &&
		(e.Range.End.Line == e.Range.Start.Line || x.SameVer) {
		from, to, text = e.Range.Start, e.Range.End, e.NewText
		if to.Line == from.Line && !x.SameVer && cur.Col != x.ReqCol {
			if to.Col >= x.ReqCol {
				to.Col += cur.Col - x.ReqCol
			}
			to.Col = max(to.Col, cur.Col)
		}
		to.Col = max(to.Col, from.Col)
	}
	off := len(text)
	if it.Snippet {
		text, off = snippetText(text)
	}
	main := buffer.Replacement{From: from, To: to, Text: text}

	var extra []buffer.Replacement
	skipped := false
	for _, a := range it.Additional {
		r := buffer.Replacement{From: a.Range.Start, To: a.Range.End, Text: a.NewText}
		onLine := r.From.Line == cur.Line || r.To.Line == cur.Line
		if r.To.Less(r.From) || !x.SameVer && onLine && !(r.From.Line == r.To.Line && r.To.Col <= from.Col) {
			skipped = true
			break
		}
		extra = append(extra, r)
	}
	sort.SliceStable(extra, func(i, j int) bool { return extra[i].From.Less(extra[j].From) })
	var before, after []buffer.Replacement
	prev := buffer.Pos{}
	for _, r := range extra {
		if skipped {
			break
		}
		switch {
		case r.From.Less(prev):
			skipped = true
		case !main.From.Less(r.To):
			before = append(before, r)
		case !r.From.Less(main.To):
			after = append(after, r)
		default:
			skipped = true // overlaps the main edit
		}
		prev = r.To
	}
	if skipped {
		before, after = nil, nil
	}

	cursor := posAfter(main.From, main.Text[:min(off, len(main.Text))])
	for i := len(before) - 1; i >= 0; i-- {
		cursor = shiftThrough(cursor, before[i])
	}
	edits := append(append(append([]buffer.Replacement(nil), before...), main), after...)
	return acceptPlan{Edits: edits, Cursor: cursor, Skipped: skipped && len(it.Additional) > 0}
}

// posAfter is where the end of text lands when text is inserted at start.
func posAfter(start buffer.Pos, text string) buffer.Pos {
	n := strings.Count(text, "\n")
	if n == 0 {
		return buffer.Pos{Line: start.Line, Col: start.Col + len(text)}
	}
	return buffer.Pos{Line: start.Line + n, Col: len(text) - strings.LastIndexByte(text, '\n') - 1}
}

// shiftThrough moves p, which lies at or after r.To in the old text, to where
// that spot is once r has been applied.
func shiftThrough(p buffer.Pos, r buffer.Replacement) buffer.Pos {
	end := posAfter(r.From, r.Text)
	if p.Line == r.To.Line {
		return buffer.Pos{Line: end.Line, Col: end.Col + p.Col - r.To.Col}
	}
	return buffer.Pos{Line: p.Line + end.Line - r.To.Line, Col: p.Col}
}
