package syntax

import (
	"strings"
	"testing"

	"github.com/alecthomas/chroma/v2"
)

func TestLexerForExtensions(t *testing.T) {
	for _, ext := range []string{".go", ".py", ".js", ".ts", ".tsx", ".json", ".yaml", ".yml", ".md", ".sh", ".c", ".h", ".GO"} {
		if LexerFor(ext) == nil {
			t.Errorf("no lexer for %s", ext)
		}
	}
	for _, ext := range []string{"", ".", ".txt", ".nosuchext"} {
		if LexerFor(ext) != nil {
			t.Errorf("lexer for %q, want none", ext)
		}
	}
	if LexerFor(".go") != LexerFor(".GO") {
		t.Error("lexers not cached by lower-case extension")
	}
}

func TestClassOf(t *testing.T) {
	cases := map[chroma.TokenType]Class{
		chroma.Keyword:              Keyword,
		chroma.KeywordDeclaration:   Keyword,
		chroma.KeywordType:          Type,
		chroma.NameBuiltin:          Type,
		chroma.LiteralString:        String,
		chroma.LiteralStringDouble:  String,
		chroma.LiteralNumberInteger: Number,
		chroma.CommentSingle:        Comment,
		chroma.CommentMultiline:     Comment,
		chroma.Operator:             Punct,
		chroma.Punctuation:          Punct,
		chroma.Text:                 Plain,
		chroma.Name:                 Plain,
	}
	for tt, want := range cases {
		if got := ClassOf(tt); got != want {
			t.Errorf("ClassOf(%v) = %v, want %v", tt, got, want)
		}
	}
}

// classes returns the class of the first byte of sub on its line.
func classAt(r *Result, line int, sub string) Class {
	return r.At(line, strings.Index(r.Lines[line], sub))
}

func TestHighlightLanguages(t *testing.T) {
	cases := []struct {
		ext, src, sub string
		want          Class
	}{
		{".go", "package main\nfunc main() {}", "func", Keyword},
		{".py", "def f():\n    return 'x'", "'x'", String},
		{".js", "const a = 1;", "const", Keyword},
		{".ts", "let n: number = 42;", "42", Number},
		{".json", "{\"a\": true}", "\"a\"", Type},
		{".yaml", "key: value # note", "# note", Comment},
		{".md", "# Title\ntext", "# Title", Keyword},
		{".sh", "if true; then echo hi; fi", "if", Keyword},
		{".c", "int main() { return 0; }", "return", Keyword},
		{".c", "#include <stdio.h>", "#include", Keyword},
	}
	for _, c := range cases {
		r := LexerFor(c.ext).Highlight(1, strings.Split(c.src, "\n"))
		line := 0
		for i, l := range r.Lines {
			if strings.Contains(l, c.sub) {
				line = i
			}
		}
		if got := classAt(r, line, c.sub); got != c.want {
			t.Errorf("%s %q: class %v, want %v", c.ext, c.sub, got, c.want)
		}
	}
}

func TestMultilineTokenSpansLines(t *testing.T) {
	r := LexerFor(".go").Highlight(1, []string{"/* a", "b */ x := 1"})
	if classAt(r, 0, "/*") != Comment || classAt(r, 1, "b") != Comment || classAt(r, 1, "1") != Number {
		t.Errorf("spans: %+v", r.Spans)
	}
}

func TestLimits(t *testing.T) {
	long := strings.Repeat("a", MaxLine+1)
	r := LexerFor(".go").Highlight(1, []string{"func a() {}", "var s = \"" + long + "\"", "func b() {}"})
	if classAt(r, 0, "func") != Keyword || classAt(r, 2, "func") != Keyword {
		t.Error("normal lines near a long line must still highlight")
	}
	if len(r.Spans[1]) != 0 {
		t.Error("a line over MaxLine must stay plain")
	}
	big := make([]string, MaxBytes/10+10)
	for i := range big {
		big[i] = "func x(){}"
	}
	if r := LexerFor(".go").Highlight(1, big); !r.Skipped {
		t.Error("a file over MaxBytes must be skipped")
	}
	if r := (*Lexer)(nil).Highlight(1, []string{"x"}); !r.Skipped {
		t.Error("nil lexer must skip")
	}
}

func TestFirstChanged(t *testing.T) {
	old := []string{"a", "b", "c"}
	r := &Result{Lines: old}
	get := func(ls []string) func(int) string { return func(i int) string { return ls[i] } }
	cases := []struct {
		now  []string
		want int
	}{
		{[]string{"a", "b", "c"}, 3},
		{[]string{"a", "X", "c"}, 1},
		{[]string{"a", "b"}, 2},
		{[]string{"a", "b", "c", "d"}, 3},
		{[]string{"Z", "b", "c"}, 0},
	}
	for _, c := range cases {
		if got := r.FirstChanged(len(c.now), get(c.now)); got != c.want {
			t.Errorf("%v: %d, want %d", c.now, got, c.want)
		}
	}
}

func TestHighlightLargeIsFast(t *testing.T) {
	// Timing is in internal/ui (perf test); here only check it works.
	lines := make([]string, 5000)
	for i := range lines {
		lines[i] = "func f() int { return 42 } // c"
	}
	if r := LexerFor(".go").Highlight(1, lines); r.Skipped || classAt(r, 4999, "return") != Keyword {
		t.Error("bad result")
	}
}
