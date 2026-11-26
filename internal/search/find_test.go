package search

import (
	"fmt"
	"math/rand"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"unicode/utf8"
)

func mustCompile(t testing.TB, q string, o Options) *Matcher {
	t.Helper()
	m, err := Compile(q, o)
	if err != nil {
		t.Fatalf("Compile(%q, %+v): %v", q, o, err)
	}
	return m
}

// spansOf renders matches as the matched substrings, "line:text".
func spansOf(lines []string, ms []Match) []string {
	var out []string
	for _, m := range ms {
		out = append(out, fmt.Sprintf("%d:%s", m.Line, lines[m.Line][m.Start:m.End]))
	}
	return out
}

func TestFindAll(t *testing.T) {
	tests := []struct {
		name  string
		query string
		opts  Options
		lines []string
		want  []string
	}{
		{"plain", "foo", Options{}, []string{"foo bar foo", "nope", "xfoox"}, []string{"0:foo", "0:foo", "2:foo"}},
		{"plain is not regex", "a.c", Options{}, []string{"abc a.c"}, []string{"0:a.c"}},
		{"smart lower matches any case", "foo", Options{}, []string{"Foo FOO foo"}, []string{"0:Foo", "0:FOO", "0:foo"}},
		{"smart upper is sensitive", "Foo", Options{}, []string{"Foo FOO foo"}, []string{"0:Foo"}},
		{"sensitive", "foo", Options{Case: Sensitive}, []string{"Foo foo"}, []string{"0:foo"}},
		{"insensitive overrides upper", "Foo", Options{Case: Insensitive}, []string{"Foo foo FOO"}, []string{"0:Foo", "0:foo", "0:FOO"}},
		{"non-overlapping", "aa", Options{}, []string{"aaaaa"}, []string{"0:aa", "0:aa"}},
		{"empty query", "", Options{}, []string{"abc"}, nil},
		{"empty lines", "a", Options{}, []string{"", "a", ""}, []string{"1:a"}},

		{"word basic", "foo", Options{WholeWord: true}, []string{"foo foobar barfoo foo_ _foo foo1 foo."}, []string{"0:foo", "0:foo"}},
		{"word digits", "x1", Options{WholeWord: true}, []string{"x1 x12 ax1 x1"}, []string{"0:x1", "0:x1"}},
		{"word underscore", "id", Options{WholeWord: true}, []string{"id my_id id_x (id)"}, []string{"0:id", "0:id"}},
		{"word non-ASCII letter", "cafe", Options{WholeWord: true}, []string{"cafe café cafés"}, []string{"0:cafe"}},
		{"word non-ASCII query", "café", Options{WholeWord: true}, []string{"café cafés écafé café!"}, []string{"0:café", "0:café"}},
		{"word CJK", "日本", Options{WholeWord: true}, []string{"日本語 日本 a日本"}, []string{"0:日本"}},
		{"word combining mark counts as word", "cafe", Options{WholeWord: true}, []string{"café cafe"}, []string{"0:cafe"}},
		{"word edge non-word char", "foo(", Options{WholeWord: true}, []string{"foo(x) afoo("}, []string{"0:foo("}},
		{"word retry shifted overlap", "aba", Options{WholeWord: true}, []string{"abaaba x"}, nil},
		{"word case-insens", "foo", Options{WholeWord: true}, []string{"FOO Foo fooX"}, []string{"0:FOO", "0:Foo"}},

		{"regex basic", `fo+`, Options{Regex: true}, []string{"f fo foo bar"}, []string{"0:fo", "0:foo"}},
		{"regex smart case lower", `fo+`, Options{Regex: true}, []string{"FOO foo"}, []string{"0:FOO", "0:foo"}},
		{"regex smart case upper", `Fo+`, Options{Regex: true}, []string{"FOO Foo foo"}, []string{"0:Foo"}},
		{"regex escape not upper", `\S+`, Options{Regex: true}, []string{"ab CD"}, []string{"0:ab", "0:CD"}},
		{"regex anchors per line", `^a`, Options{Regex: true}, []string{"ab", "ba", "a"}, []string{"0:a", "2:a"}},
		{"regex end anchor per line", `a$`, Options{Regex: true}, []string{"ba", "ab", "a"}, []string{"0:a", "2:a"}},
		{"regex empty matches skipped", `x*`, Options{Regex: true}, []string{"axxb", "", "c"}, []string{"0:xx"}},
		{"regex only empty", `^`, Options{Regex: true}, []string{"abc", ""}, nil},
		{"regex word", `fo+`, Options{Regex: true, WholeWord: true}, []string{"foo fooo_ xfo fo"}, []string{"0:foo", "0:fo"}},
		{"regex dot is rune", `.`, Options{Regex: true}, []string{"é日"}, []string{"0:é", "0:日"}},

		{"unicode combining", "e", Options{}, []string{"é"}, []string{"0:e"}},
		{"unicode emoji", "😀", Options{}, []string{"a😀b😀"}, []string{"0:😀", "0:😀"}},
		{"unicode emoji case-insens", "😀", Options{Case: Insensitive}, []string{"a😀b"}, []string{"0:😀"}},
		{"unicode CJK", "世界", Options{}, []string{"你好世界世界"}, []string{"0:世界", "0:世界"}},
		{"fold É", "é", Options{}, []string{"É é"}, []string{"0:É", "0:é"}},
		{"fold sharp s upper", "ẞ", Options{Case: Insensitive}, []string{"ß ẞ ss"}, []string{"0:ß", "0:ẞ"}},
		{"fold Kelvin", "k", Options{}, []string{"K k"}, []string{"0:K", "0:k"}},
		{"fold long s", "s", Options{}, []string{"ſ S"}, []string{"0:ſ", "0:S"}},
		// Simple folding only: dotted İ and dotless ı are not folded to i/I.
		{"turkish dotless i", "i", Options{}, []string{"I İ ı i"}, []string{"0:I", "0:i"}},
		{"turkish dotted capital", "İ", Options{}, []string{"i İ I"}, []string{"0:İ"}},
		{"sharp s not ss", "ß", Options{}, []string{"SS ss ß"}, []string{"0:ß"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := mustCompile(t, tc.query, tc.opts)
			got := spansOf(tc.lines, FindAll(m, tc.lines, 0))
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestFindAllLimit(t *testing.T) {
	lines := []string{"a a a", "a a"}
	m := mustCompile(t, "a", Options{})
	if got := len(FindAll(m, lines, 3)); got != 3 {
		t.Errorf("limit 3: got %d", got)
	}
	if got := len(FindAll(m, lines, 0)); got != 5 {
		t.Errorf("no limit: got %d", got)
	}
	if FindAll(nil, lines, 0) != nil {
		t.Error("nil matcher should find nothing")
	}
}

func TestCompileErrors(t *testing.T) {
	for _, q := range []string{"(", "a)", "[a-", `\`, "*a", "a{2,1}"} {
		_, err := Compile(q, Options{Regex: true})
		if err == nil {
			t.Errorf("Compile(%q): want error", q)
			continue
		}
		if !strings.HasPrefix(err.Error(), "invalid regex") || len(err.Error()) > 60 {
			t.Errorf("Compile(%q): message %q not short and user-facing", q, err)
		}
	}
	// The same text is fine as a plain query.
	if _, err := Compile("(", Options{}); err != nil {
		t.Errorf("plain ( : %v", err)
	}
	if _, err := Compile("\xff", Options{}); err == nil {
		t.Error("invalid UTF-8 query should error")
	}
}

func TestMatchOffsets(t *testing.T) {
	lines := []string{"é日😀a", "áb"}
	m := mustCompile(t, "a", Options{})
	got := FindAll(m, lines, 0)
	want := []Match{{0, len("é日😀"), len("é日😀a")}, {1, 0, 1}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v want %+v", got, want)
	}
	if got := m.FindInLine(7, "xa"); !reflect.DeepEqual(got, []Match{{7, 1, 2}}) {
		t.Errorf("FindInLine: %+v", got)
	}
}

// Invalid UTF-8 in the text must never produce a match that splits a rune.
func TestInvalidUTF8Text(t *testing.T) {
	line := "\x80a\xe6\x97b\xe6\x97\xa5"
	for _, q := range []string{"a", "b", "日"} {
		m := mustCompile(t, q, Options{})
		for _, mt := range FindAll(m, []string{line}, 0) {
			if !runeBoundary(line, mt.Start) || !runeBoundary(line, mt.End) {
				t.Errorf("%q: match %+v splits a rune", q, mt)
			}
		}
	}
}

// The hand-written case-insensitive scan must agree with regexp (?i).
func TestFoldMatchesRegexp(t *testing.T) {
	queries := []string{"foo", "k", "s", "ß", "ẞ", "İ", "ı", "é", "Σ", "ς", "straße", "日本", "😀", "a.b", "[x]"}
	rng := rand.New(rand.NewSource(1))
	alphabet := []rune("fFoOkKKsSſßẞiIİıéÉσΣς.[]xa b日本😀́")
	for _, q := range queries {
		m := mustCompile(t, q, Options{Case: Insensitive})
		re := regexp.MustCompile("(?i)" + regexp.QuoteMeta(q))
		for n := 0; n < 300; n++ {
			var sb strings.Builder
			for i := rng.Intn(14); i > 0; i-- {
				sb.WriteRune(alphabet[rng.Intn(len(alphabet))])
			}
			line := sb.String()
			var want [][2]int
			for _, loc := range re.FindAllStringIndex(line, -1) {
				want = append(want, [2]int{loc[0], loc[1]})
			}
			var got [][2]int
			for _, mt := range m.FindInLine(0, line) {
				got = append(got, [2]int{mt.Start, mt.End})
			}
			if !reflect.DeepEqual(got, want) {
				t.Fatalf("query %q line %q: got %v, regexp %v", q, line, got, want)
			}
		}
	}
}

func TestNextPrev(t *testing.T) {
	ms := []Match{{1, 2, 4}, {1, 8, 9}, {3, 0, 2}, {5, 4, 6}}
	tests := []struct {
		line, col  int
		next, prev int
	}{
		{0, 0, 0, 3}, // before everything: next first, prev wraps to last
		{1, 2, 0, 3}, // on a match: next is that match; prev wraps
		{1, 3, 1, 0}, // inside a match, after its start
		{1, 8, 1, 0}, // exactly on the second match
		{1, 9, 2, 1}, // just after the second
		{3, 0, 2, 1}, // line 3 col 0
		{4, 0, 3, 2}, // blank line between
		{5, 4, 3, 2}, // on the last match
		{5, 5, 0, 3}, // after the last: next wraps to first, prev is last
		{9, 0, 0, 3}, // far past the end
	}
	for _, tc := range tests {
		if got := Next(ms, tc.line, tc.col); got != tc.next {
			t.Errorf("Next(%d,%d)=%d want %d", tc.line, tc.col, got, tc.next)
		}
		if got := Prev(ms, tc.line, tc.col); got != tc.prev {
			t.Errorf("Prev(%d,%d)=%d want %d", tc.line, tc.col, got, tc.prev)
		}
	}
	if Next(nil, 0, 0) != -1 || Prev(nil, 0, 0) != -1 {
		t.Error("empty matches should give -1")
	}
	one := ms[:1]
	if Next(one, 9, 9) != 0 || Prev(one, 0, 0) != 0 || Prev(one, 9, 9) != 0 {
		t.Error("single match should always wrap to itself")
	}
}

func FuzzFindAll(f *testing.F) {
	f.Add("foo", "foo Foo\nbar\nfoobar", uint8(0))
	f.Add(`a+`, "aaa b\nçaç", uint8(5))
	f.Add("日", "日本語\n😀日́", uint8(2))
	f.Add(`^|x*`, "xx\n\nx", uint8(4))
	f.Add("ß", "ẞß SS", uint8(1))
	f.Fuzz(func(t *testing.T, query, text string, flags uint8) {
		o := Options{Case: CaseMode(flags % 3), WholeWord: flags&4 != 0, Regex: flags&8 != 0}
		m, err := Compile(query, o)
		if err != nil {
			return
		}
		lines := strings.Split(text, "\n")
		ms := FindAll(m, lines, 0)
		prevLine, prevEnd := -1, 0
		for _, mt := range ms {
			if mt.Line < 0 || mt.Line >= len(lines) {
				t.Fatalf("line out of range: %+v", mt)
			}
			l := lines[mt.Line]
			if mt.Start < 0 || mt.End > len(l) || mt.Start >= mt.End {
				t.Fatalf("bad bounds %+v in %q", mt, l)
			}
			if mt.Line < prevLine || (mt.Line == prevLine && mt.Start < prevEnd) {
				t.Fatalf("out of order or overlapping: %+v after line %d end %d", mt, prevLine, prevEnd)
			}
			if utf8.ValidString(l) && (!runeBoundary(l, mt.Start) || !runeBoundary(l, mt.End)) {
				t.Fatalf("match %+v splits a rune in %q", mt, l)
			}
			prevLine, prevEnd = mt.Line, mt.End
		}
		// Replace planning and applying must not panic and must keep line count.
		edits := PlanReplace(m, lines, "$1x")
		if out := ApplyEdits(lines, edits); len(out) != len(lines) {
			t.Fatalf("line count changed")
		}
		// ScanText agrees with FindAll on the same text.
		if utf8.ValidString(text) && !strings.Contains(text, "\r") {
			st := ScanText(m, []byte(text), 0)
			if len(st) != len(ms) {
				t.Fatalf("ScanText %d matches, FindAll %d", len(st), len(ms))
			}
		}
	})
}

// synthText builds a deterministic ~size-byte text of short words, with the
// needle appearing rarely.
func synthText(rng *rand.Rand, size int) []byte {
	words := []string{"alpha", "beta", "gamma", "delta", "epsilon", "scratch", "pad", "buffer", "line", "the", "of", "and", "café", "日本語"}
	var sb strings.Builder
	sb.Grow(size + 16)
	col := 0
	for sb.Len() < size {
		w := words[rng.Intn(len(words))]
		if rng.Intn(4000) == 0 {
			w = "Needle"
		}
		sb.WriteString(w)
		col += len(w) + 1
		if col > 70 {
			sb.WriteByte('\n')
			col = 0
		} else {
			sb.WriteByte(' ')
		}
	}
	return []byte(sb.String())
}

// BenchmarkScan5000x10KiB scans 5000 synthetic 10 KiB texts (about 50 MB) for
// a plain, case-insensitive query: the P2 "search in pool" workload.
func BenchmarkScan5000x10KiB(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	texts := make([][]byte, 5000)
	for i := range texts {
		texts[i] = synthText(rng, 10<<10)
	}
	m := mustCompile(b, "needle", Options{})
	b.SetBytes(int64(5000 * (10 << 10)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		hits := 0
		for _, tx := range texts {
			hits += len(ScanText(m, tx, 0))
		}
		if hits == 0 {
			b.Fatal("no hits")
		}
	}
}
