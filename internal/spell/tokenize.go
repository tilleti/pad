package spell

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Token is a word candidate found in the text: a run of letters (with inner
// apostrophes), in byte columns of one line. When the run is camelCase it has
// Parts; the whole run is checked first, then the parts.
type Token struct {
	Line       int
	Start, End int // byte columns on the line, End exclusive
	Text       string
	Parts      []Token
}

// Range is a part of a line to look at (code comments and strings), in byte
// columns. String marks a string literal: one without any space in it is
// taken for an identifier or a key, not for prose.
type Range struct {
	Start, End int
	String     bool
}

// ProseExt reports whether a file with this extension (with the dot, any case,
// or "") is prose: everything in it is checked.
func ProseExt(ext string) bool {
	switch strings.ToLower(ext) {
	case "", ".md", ".markdown", ".txt", ".text", ".rst", ".org", ".adoc":
		return true
	}
	return false
}

// DataExt reports extensions of data files that are never spell checked even
// as code (their strings are keys and values, not prose).
func DataExt(ext string) bool {
	switch strings.ToLower(ext) {
	case ".json", ".jsonl", ".csv", ".tsv", ".lock", ".sum", ".svg", ".map", ".log":
		return true
	}
	return false
}

// ProseTokens finds the words of prose lines: all text, except fenced code
// blocks, inline code, link targets, HTML tags, URLs, email addresses and
// paths.
func ProseTokens(lines []string) []Token {
	var out []Token
	fence := ""
	for i, line := range lines {
		t := strings.TrimLeft(line, " ")
		if len(line)-len(t) <= 3 {
			if f := fenceOf(t); f != "" {
				switch {
				case fence == "":
					fence = f
					continue
				case strings.HasPrefix(t, fence) && strings.TrimSpace(strings.TrimLeft(t, fence[:1])) == "":
					fence = ""
					continue
				}
			}
		}
		if fence != "" {
			continue
		}
		out = scanRange(out, i, line, 0, len(line), maskProse(line))
	}
	return out
}

func fenceOf(t string) string {
	for _, c := range []string{"`", "~"} {
		n := 0
		for n < len(t) && t[n] == c[0] {
			n++
		}
		if n >= 3 {
			return strings.Repeat(c, n)
		}
	}
	return ""
}

// CodeTokens finds the words in the given ranges of code lines. ranges[i] are
// the ranges of lines[i] (nil for none).
func CodeTokens(lines []string, ranges [][]Range) []Token {
	var out []Token
	for i, line := range lines {
		if i >= len(ranges) {
			break
		}
		for _, r := range ranges[i] {
			if r.End > len(line) {
				r.End = len(line)
			}
			if r.Start >= r.End {
				continue
			}
			seg := line[r.Start:r.End]
			if r.String && !strings.ContainsAny(strings.Trim(seg, "\"'`"), " \t") {
				continue
			}
			mask := maskEscapes(line, r)
			out = scanRange(out, i, line, r.Start, r.End, mask)
		}
	}
	return out
}

// maskEscapes returns a skip mask for a range of a string or comment:
// backslash escapes (\n, \t, é) are not words.
func maskEscapes(line string, r Range) []bool {
	mask := make([]bool, len(line))
	for i := r.Start; i < r.End; i++ {
		if line[i] == '\\' && r.String {
			mask[i] = true
			if i+1 < r.End {
				mask[i+1] = true
				i++
			}
		}
	}
	return mask
}

// maskProse marks the bytes of a prose line that are not text: inline code
// spans, link targets "](...)", HTML tags and autolinks.
func maskProse(line string) []bool {
	var mask []bool
	set := func(a, b int) {
		if mask == nil {
			mask = make([]bool, len(line))
		}
		for i := a; i < b; i++ {
			mask[i] = true
		}
	}
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case '`':
			n := 1
			for i+n < len(line) && line[i+n] == '`' {
				n++
			}
			closer := strings.Repeat("`", n)
			if j := strings.Index(line[i+n:], closer); j >= 0 {
				set(i, i+n+j+n)
				i += n + j + n - 1
			} else {
				i += n - 1
			}
		case ']':
			if i+1 < len(line) && line[i+1] == '(' {
				if j := strings.IndexByte(line[i+2:], ')'); j >= 0 {
					set(i+1, i+2+j+1)
					i += 2 + j
				}
			}
		case '<':
			if i+1 < len(line) && (isASCIILetter(line[i+1]) || line[i+1] == '/' || line[i+1] == '!') {
				if j := strings.IndexByte(line[i:], '>'); j >= 0 {
					set(i, i+j+1)
					i += j
				}
			}
		}
	}
	return mask
}

func isASCIILetter(b byte) bool { return b|0x20 >= 'a' && b|0x20 <= 'z' }

// scanRange appends the tokens of line[from:to], leaving out masked bytes and
// chunks (whitespace-separated pieces) that are URLs, emails, paths or tags.
func scanRange(out []Token, lineNo int, line string, from, to int, mask []bool) []Token {
	i := from
	for i < to {
		for i < to && (isSpace(line[i]) || mask != nil && mask[i]) {
			i++
		}
		j := i
		for j < to && !isSpace(line[j]) && (mask == nil || !mask[j]) {
			j++
		}
		if j > i {
			if !skipChunk(line[i:j]) {
				out = scanChunk(out, lineNo, line, i, j, mask)
			}
		}
		i = j
	}
	return out
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\r' || b == '\n' }

// skipChunk reports whether a whitespace-separated chunk is not prose: a URL,
// an email address, a path, a @handle or #tag.
func skipChunk(c string) bool {
	c = strings.Trim(c, "()[]{}<>\"'`,.;:!?*_")
	switch {
	case c == "":
		return false
	case strings.Contains(c, "://"), strings.HasPrefix(c, "www."), strings.HasPrefix(c, "mailto:"):
		return true
	case strings.HasPrefix(c, "@"), len(c) > 1 && c[0] == '#' && isASCIILetter(c[1]):
		return true
	}
	if at := strings.IndexByte(c, '@'); at > 0 && strings.Contains(c[at:], ".") {
		return true
	}
	if strings.HasPrefix(c, "/") || strings.HasPrefix(c, "./") || strings.HasPrefix(c, "../") ||
		strings.HasPrefix(c, "~/") || strings.HasPrefix(c, `\`) {
		return true
	}
	if len(c) > 2 && c[1] == ':' && (c[2] == '\\' || c[2] == '/') {
		return true
	}
	if strings.Contains(c, "/") && (strings.Contains(c, ".") || strings.Count(c, "/") >= 2) {
		return true
	}
	return false
}

// scanChunk finds the runs of letters and digits in line[a:b].
func scanChunk(out []Token, lineNo int, line string, a, b int, mask []bool) []Token {
	i := a
	for i < b {
		r, n := utf8.DecodeRuneInString(line[i:b])
		if mask != nil && mask[i] || !(unicode.IsLetter(r) || unicode.IsDigit(r)) {
			i += n
			continue
		}
		start := i
		prevLetter := false
		for i < b {
			r, n := utf8.DecodeRuneInString(line[i:b])
			if mask != nil && mask[i] {
				break
			}
			switch {
			case unicode.IsLetter(r) || unicode.IsMark(r):
				prevLetter = true
			case unicode.IsDigit(r):
				prevLetter = false
			case (r == '\'' || r == '’') && prevLetter && i+n < b:
				nr, _ := utf8.DecodeRuneInString(line[i+n : b])
				if !unicode.IsLetter(nr) || mask != nil && mask[i+n] {
					goto done
				}
				prevLetter = false
			default:
				goto done
			}
			i += n
		}
	done:
		if tok, ok := makeToken(lineNo, line, start, i); ok {
			out = append(out, tok)
		}
	}
	return out
}

// makeToken turns a run into a Token, or says it is not worth checking: it
// has digits, or it is too short, or all capitals.
func makeToken(lineNo int, line string, start, end int) (Token, bool) {
	run := line[start:end]
	for _, r := range run {
		if unicode.IsDigit(r) {
			return Token{}, false
		}
	}
	// A possessive belongs to the word before it.
	for _, suf := range []string{"'s", "'S", "’s", "’S"} {
		if len(run) > len(suf) && strings.HasSuffix(run, suf) {
			end -= len(suf)
			run = line[start:end]
			break
		}
	}
	whole := Token{Line: lineNo, Start: start, End: end, Text: run}
	parts := splitCamel(line, start, end)
	if len(parts) > 1 {
		for _, p := range parts {
			if skipWord(p.Text) {
				continue
			}
			p.Line = lineNo
			whole.Parts = append(whole.Parts, p)
		}
		if len(whole.Parts) == 0 {
			return Token{}, false
		}
		if skipWord(run) && !hasLower(run) {
			return Token{}, false
		}
		return whole, true
	}
	if skipWord(run) {
		return Token{}, false
	}
	return whole, true
}

func hasLower(s string) bool {
	for _, r := range s {
		if unicode.IsLower(r) {
			return true
		}
	}
	return false
}

// skipWord: fewer than MinWordLen letters, or all capitals.
func skipWord(w string) bool {
	n := 0
	for _, r := range w {
		if unicode.IsLetter(r) {
			n++
		}
	}
	return n < MinWordLen || classify(w) == caseUpper
}

// splitCamel splits line[start:end] at camelCase boundaries: "fooBar" is foo
// and Bar, "HTTPServer" is HTTP and Server. Apostrophes count as lower case.
func splitCamel(line string, start, end int) []Token {
	s := line[start:end]
	type rc struct {
		r   rune
		off int
	}
	var rs []rc
	for off, r := range s {
		rs = append(rs, rc{r, off})
	}
	var parts []Token
	from := 0
	for k := 1; k < len(rs); k++ {
		cur, prev := rs[k].r, rs[k-1].r
		cut := false
		switch {
		case unicode.IsUpper(cur) && !unicode.IsUpper(prev):
			cut = true
		case unicode.IsUpper(cur) && unicode.IsUpper(prev) && k+1 < len(rs) && unicode.IsLower(rs[k+1].r):
			cut = true
		}
		if cut {
			parts = append(parts, Token{Start: start + rs[from].off, End: start + rs[k].off, Text: s[rs[from].off:rs[k].off]})
			from = k
		}
	}
	parts = append(parts, Token{Start: start + rs[from].off, End: end, Text: s[rs[from].off:]})
	return parts
}

// Misspelled returns the tokens (or, for a camelCase run that is not a known
// word as a whole, its parts) that c does not know.
func (c *Checker) Misspelled(toks []Token) []Token {
	var out []Token
	for _, t := range toks {
		if c.Check(t.Text) {
			continue
		}
		if len(t.Parts) == 0 {
			out = append(out, t)
			continue
		}
		for _, p := range t.Parts {
			if !c.Check(p.Text) {
				out = append(out, p)
			}
		}
	}
	return out
}
