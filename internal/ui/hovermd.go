package ui

import (
	"strings"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/syntax"
)

// Hover text (P4-13): the server sends markdown, PAD shows it as text.
//
//   - A fenced code block (``` or ~~~, with a language tag) is coloured with
//     Chroma by its tag; with no tag, or one Chroma does not know, by the
//     language of the tab the hover was asked in.
//   - A line made only of three or more of `-`, `*` or `_` is a rule, drawn
//     as a thin line across the box.
//   - Everything else is plain text. The only markdown removed is `**` (bold
//     marks); backticks around inline code, `#` of headings, list marks and
//     links stay as written, so nothing the server said is hidden.
//   - Prose wraps at spaces (a word longer than the box is cut); code wraps
//     at the width without regard to spaces. Tabs in code become spaces up to
//     the next multiple of 4. Runs of blank prose lines shrink to one, and
//     blank lines at the start and end are dropped.

// hoverLine is one row of the hover box.
type hoverLine struct {
	Text  string
	Spans []syntax.Span // byte ranges of Text with a colour (code only)
	Rule  bool          // draw a thin line instead of Text
	code  bool
}

// hoverLines turns markdown into rows no wider than width cells. fallback
// colours code blocks that name no known language (nil: plain).
func hoverLines(md string, fallback *syntax.Lexer, width int) []hoverLine {
	width = max(width, 1)
	md = strings.ReplaceAll(md, "\r\n", "\n")
	md = strings.ReplaceAll(md, "\r", "\n")
	var out []hoverLine
	var code []string
	var lex *syntax.Lexer
	inFence := false
	fence := ""
	flush := func() {
		out = append(out, codeRows(code, lex, width)...)
		code = nil
	}
	for _, line := range strings.Split(md, "\n") {
		trim := strings.TrimSpace(line)
		if inFence {
			if isFenceEnd(trim, fence) {
				flush()
				inFence = false
				continue
			}
			code = append(code, strings.TrimRight(line, "\r"))
			continue
		}
		if mark, info, ok := fenceStart(trim); ok {
			inFence, fence = true, mark
			lex = syntax.LexerByName(firstWord(info))
			if lex == nil {
				lex = fallback
			}
			continue
		}
		if isRule(trim) {
			out = append(out, hoverLine{Rule: true})
			continue
		}
		text := strings.ReplaceAll(strings.TrimRight(line, " \t"), "**", "")
		if text == "" {
			if n := len(out); n > 0 && out[n-1].Text == "" && !out[n-1].Rule && !out[n-1].code {
				continue // one blank line is enough
			}
			out = append(out, hoverLine{})
			continue
		}
		for _, r := range wrapRanges(text, width, true) {
			out = append(out, hoverLine{Text: text[r[0]:r[1]]})
		}
	}
	if inFence { // an unclosed fence runs to the end
		flush()
	}
	for len(out) > 0 && out[0].Text == "" && !out[0].Rule {
		out = out[1:]
	}
	for len(out) > 0 && out[len(out)-1].Text == "" && !out[len(out)-1].Rule {
		out = out[:len(out)-1]
	}
	return out
}

// codeRows colours and wraps the lines of one code block.
func codeRows(lines []string, lex *syntax.Lexer, width int) []hoverLine {
	if len(lines) == 0 {
		return nil
	}
	var spans [][]syntax.Span
	if lex != nil {
		if r := lex.Highlight(0, lines); !r.Skipped {
			spans = r.Spans
		}
	}
	var out []hoverLine
	for i, line := range lines {
		var sp []syntax.Span
		if i < len(spans) {
			sp = spans[i]
		}
		line, sp = expandTabs(line, sp)
		for _, r := range wrapRanges(line, width, false) {
			out = append(out, hoverLine{Text: line[r[0]:r[1]], Spans: clipSpans(sp, r[0], r[1]), code: true})
		}
	}
	return out
}

// expandTabs replaces tabs with spaces (tab stops of 4) and moves the spans
// to the new byte offsets.
func expandTabs(line string, sp []syntax.Span) (string, []syntax.Span) {
	if !strings.Contains(line, "\t") {
		return line, sp
	}
	var sb strings.Builder
	at := make([]int, len(line)+1) // new offset of each old offset
	col := 0
	for i, r := range line {
		at[i] = sb.Len()
		if r == '\t' {
			n := 4 - col%4
			sb.WriteString(strings.Repeat(" ", n))
			col += n
			continue
		}
		sb.WriteRune(r)
		col += displaywidth.Rune(r)
	}
	at[len(line)] = sb.Len()
	// Offsets inside a multi-byte rune are not span edges; fill them anyway.
	for i := 1; i <= len(line); i++ {
		if at[i] == 0 && i > 0 {
			at[i] = at[i-1]
		}
	}
	out := make([]syntax.Span, len(sp))
	for i, s := range sp {
		out[i] = syntax.Span{Start: at[s.Start], End: at[min(s.End, len(line))], Class: s.Class}
	}
	return sb.String(), out
}

// clipSpans keeps the part of sp inside [a, b) and shifts it by -a.
func clipSpans(sp []syntax.Span, a, b int) []syntax.Span {
	var out []syntax.Span
	for _, s := range sp {
		st, en := max(s.Start, a), min(s.End, b)
		if st < en {
			out = append(out, syntax.Span{Start: st - a, End: en - a, Class: s.Class})
		}
	}
	return out
}

// wrapRanges splits text into byte ranges of at most width cells (a single
// cluster wider than width gets its own range). With soft, a break goes at
// the last space that fits and the space is dropped; with no space to break
// at, or without soft, the text is cut at the width.
func wrapRanges(text string, width int, soft bool) [][2]int {
	var out [][2]int
	start, w := 0, 0
	lastSpace := -1
	it := graphemes.FromString(text)
	for it.Next() {
		cl := it.Value()
		cw := displaywidth.String(cl)
		if soft && cl == " " && w > 0 && w+cw > width {
			// A space just past the edge is where the line ends.
			out = append(out, [2]int{start, it.Start()})
			start, w, lastSpace = it.Start()+1, 0, -1
			continue
		}
		if w+cw > width && w > 0 {
			if soft && lastSpace > start {
				out = append(out, [2]int{start, lastSpace})
				start = lastSpace + 1
				w = displaywidth.String(text[start:it.Start()])
			} else {
				out = append(out, [2]int{start, it.Start()})
				start, w = it.Start(), 0
			}
			lastSpace = -1
		}
		if soft && cl == " " && it.Start() > start {
			lastSpace = it.Start()
		}
		w += cw
	}
	return append(out, [2]int{start, len(text)})
}

func fenceStart(trim string) (mark, info string, ok bool) {
	for _, c := range []string{"```", "~~~"} {
		if strings.HasPrefix(trim, c) {
			ch := string(c[0])
			rest := strings.TrimLeft(trim, ch)
			return strings.Repeat(ch, len(trim)-len(rest)), strings.TrimSpace(rest), true
		}
	}
	return "", "", false
}

// isFenceEnd: a line of the same character, at least as long as the opening.
func isFenceEnd(trim, mark string) bool {
	return len(trim) >= len(mark) && strings.Trim(trim, string(mark[0])) == ""
}

func isRule(trim string) bool {
	if len(trim) < 3 {
		return false
	}
	switch trim[0] {
	case '-', '*', '_':
		return strings.Trim(trim, string(trim[0])) == ""
	}
	return false
}

func firstWord(s string) string {
	f := strings.Fields(strings.Trim(s, "{}"))
	if len(f) == 0 {
		return ""
	}
	return strings.TrimPrefix(f[0], ".")
}
