package ui

import (
	"strings"
	"testing"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/syntax"
)

func texts(ls []hoverLine) []string {
	var out []string
	for _, l := range ls {
		if l.Rule {
			out = append(out, "<rule>")
		} else {
			out = append(out, l.Text)
		}
	}
	return out
}

func TestHoverMarkdownCodeFenceAndProse(t *testing.T) {
	md := "```go\nfunc Add(a, b int) int\n```\n\n---\n\nAdds **two** numbers.\n"
	ls := hoverLines(md, nil, 60)
	want := []string{"func Add(a, b int) int", "", "<rule>", "", "Adds two numbers."}
	if got := texts(ls); strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("lines %q, want %q", got, want)
	}
	// The code line is coloured: "func" is a keyword span.
	if len(ls[0].Spans) == 0 || ls[0].Spans[0].Start != 0 || ls[0].Spans[0].End != 4 || ls[0].Spans[0].Class != syntax.Keyword {
		t.Errorf("code spans %+v", ls[0].Spans)
	}
	if len(ls[4].Spans) != 0 {
		t.Errorf("prose has spans %+v", ls[4].Spans)
	}
}

func TestHoverMarkdownFallbackLanguageAndUnknownTag(t *testing.T) {
	goLex := syntax.LexerFor(".go")
	for _, md := range []string{"```\nfunc f()\n```", "```nosuchlang\nfunc f()\n```"} {
		ls := hoverLines(md, goLex, 40)
		if len(ls) != 1 || len(ls[0].Spans) == 0 {
			t.Errorf("%q: no fallback colouring: %+v", md, ls)
		}
		if ls := hoverLines(md, nil, 40); len(ls) != 1 || len(ls[0].Spans) != 0 {
			t.Errorf("%q: coloured without a language: %+v", md, ls)
		}
	}
	// ~~~ fences and an unclosed fence work too.
	if ls := hoverLines("~~~python\ndef f(): pass", nil, 40); len(ls) != 1 || len(ls[0].Spans) == 0 {
		t.Errorf("tilde/unclosed: %+v", ls)
	}
}

func TestHoverMarkdownRulesBlanksAndPlain(t *testing.T) {
	md := "\n\n# Title\n\n\n\nsee `x` and [link](http://a)\n***\n___\n- item\n\n"
	got := texts(hoverLines(md, nil, 80))
	want := []string{"# Title", "", "see `x` and [link](http://a)", "<rule>", "<rule>", "- item"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("got %q, want %q", got, want)
	}
	// Blank lines inside code stay.
	got = texts(hoverLines("```\na\n\n\nb\n```", nil, 80))
	if strings.Join(got, "|") != "a|||b" {
		t.Errorf("code blanks: %q", got)
	}
}

func TestHoverMarkdownWrapping(t *testing.T) {
	got := texts(hoverLines("the quick brown fox jumps over the lazy dog", nil, 15))
	want := []string{"the quick brown", "fox jumps over", "the lazy dog"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("prose wrap %q", got)
	}
	// A word longer than the width is cut.
	got = texts(hoverLines("abcdefghijklmnop", nil, 6))
	if strings.Join(got, "|") != "abcdef|ghijkl|mnop" {
		t.Errorf("long word %q", got)
	}
	// Code wraps hard and its spans follow the pieces.
	ls := hoverLines("```go\nfunc LongName(x int) {}\n```", nil, 10)
	if len(ls) < 3 {
		t.Fatalf("code wrap: %q", texts(ls))
	}
	if strings.Join(texts(ls), "") != "func LongName(x int) {}" {
		t.Errorf("code pieces lose text: %q", texts(ls))
	}
	for _, l := range ls {
		for _, sp := range l.Spans {
			if sp.Start < 0 || sp.End > len(l.Text) || sp.Start >= sp.End {
				t.Errorf("span %+v outside %q", sp, l.Text)
			}
		}
	}
	if len(ls[0].Spans) == 0 || ls[0].Spans[0].Class != syntax.Keyword {
		t.Errorf("first piece lost its keyword colour: %+v", ls[0].Spans)
	}
}

func TestHoverMarkdownWideAndAstral(t *testing.T) {
	// Wide (2 cells) and astral characters never split and never overflow.
	for _, w := range []int{5, 6, 7} {
		ls := hoverLines("日本語のテキスト 😀😀😀 mixed ascii", nil, w)
		var all string
		for _, l := range ls {
			if cw := displaywidth.String(l.Text); cw > w {
				t.Errorf("width %d: %q is %d cells", w, l.Text, cw)
			}
			all += l.Text
		}
		for _, r := range []string{"日本語", "😀😀😀", "テキスト"} {
			if !strings.Contains(strings.ReplaceAll(all, " ", ""), r) && w >= 6 {
				t.Errorf("width %d: lost %q in %q", w, r, all)
			}
		}
	}
	// Tabs in code expand to 4 columns and spans move with them.
	ls := hoverLines("```go\n\treturn 日本\n```", nil, 40)
	if len(ls) != 1 || ls[0].Text != "    return 日本" {
		t.Fatalf("tabs: %q", texts(ls))
	}
	if sp := ls[0].Spans; len(sp) == 0 || sp[0].Start != 4 || sp[0].End != 10 {
		t.Errorf("keyword span after tab: %+v", sp)
	}
}
