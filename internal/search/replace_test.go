package search

import (
	"reflect"
	"strconv"
	"testing"
)

func TestPlanAndApply(t *testing.T) {
	tests := []struct {
		name  string
		query string
		opts  Options
		repl  string
		lines []string
		want  []string
	}{
		{"plain", "foo", Options{}, "bar", []string{"foo x foo", "none", "Foo"}, []string{"bar x bar", "none", "bar"}},
		{"plain keeps dollar", "foo", Options{}, "$1 $$", []string{"foo"}, []string{"$1 $$"}},
		{"plain delete", "x", Options{}, "", []string{"axbxc"}, []string{"abc"}},
		{"plain grow shrink", "ab", Options{}, "xyz", []string{"ab ab", "cab"}, []string{"xyz xyz", "cxyz"}},
		{"unicode", "é", Options{}, "e", []string{"éé日é"}, []string{"ee日e"}},
		{"regex group", `(\w+)@(\w+)`, Options{Regex: true}, "$2 at $1", []string{"bob@home x"}, []string{"home at bob x"}},
		{"regex named", `(?P<k>\w+)=(?P<v>\w+)`, Options{Regex: true}, "${v}=${k}", []string{"a=b c=d"}, []string{"b=a d=c"}},
		{"regex dollar escape", `\d+`, Options{Regex: true}, "$$$0", []string{"cost 5 and 10"}, []string{"cost $5 and $10"}},
		{"regex group braces", `(a)`, Options{Regex: true}, "${1}b", []string{"a"}, []string{"ab"}},
		{"regex missing group empty", `a`, Options{Regex: true}, "<$1>", []string{"a"}, []string{"<>"}},
		{"regex anchor per line", `^`, Options{Regex: true}, "# ", []string{"a"}, []string{"a"}},
		{"regex anchor plus text", `^\w`, Options{Regex: true}, "#$0", []string{"ab", "cd"}, []string{"#ab", "#cd"}},
		{"regex whole word", `\w+`, Options{Regex: true, WholeWord: true}, "X", []string{"ab cd"}, []string{"X X"}},
		{"no match", "zzz", Options{}, "y", []string{"abc"}, []string{"abc"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			m := mustCompile(t, tc.query, tc.opts)
			orig := append([]string(nil), tc.lines...)
			edits := PlanReplace(m, tc.lines, tc.repl)
			got := ApplyEdits(tc.lines, edits)
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
			if !reflect.DeepEqual(tc.lines, orig) {
				t.Error("ApplyEdits modified its input")
			}
			// Edits are in order, non-overlapping, and Old matches the text.
			pl, pe := -1, 0
			for _, e := range edits {
				if e.Line < pl || (e.Line == pl && e.Start < pe) {
					t.Errorf("edit %+v out of order", e)
				}
				if tc.lines[e.Line][e.Start:e.End] != e.Old {
					t.Errorf("edit %+v: Old does not match text", e)
				}
				pl, pe = e.Line, e.End
			}
		})
	}
}

// Replacing then planning with the matched text again must reproduce the
// original (a round trip through Old).
func TestRoundTrip(t *testing.T) {
	lines := []string{"foo bar foo", "no", "FOO", "héllo wörld héllo"}
	for _, q := range []string{"foo", "héllo", "o"} {
		m := mustCompile(t, q, Options{})
		edits := PlanReplace(m, lines, "<>")
		after := ApplyEdits(lines, edits)
		// Build the inverse edits against the new text.
		var inv []Edit
		shift := map[int]int{}
		for _, e := range edits {
			s := e.Start + shift[e.Line]
			inv = append(inv, Edit{Line: e.Line, Start: s, End: s + len(e.New), Old: e.New, New: e.Old})
			shift[e.Line] += len(e.New) - len(e.Old)
		}
		if back := ApplyEdits(after, inv); !reflect.DeepEqual(back, lines) {
			t.Errorf("query %q: round trip got %q, want %q", q, back, lines)
		}
	}
}

func TestApplyEditsRobust(t *testing.T) {
	lines := []string{"abcdef", "xyz"}
	// Unsorted, overlapping and out-of-range edits: sorted, bad ones ignored.
	edits := []Edit{
		{Line: 1, Start: 0, End: 1, New: "X"},
		{Line: 0, Start: 3, End: 5, New: "Y"},
		{Line: 0, Start: 1, End: 4, New: "OVERLAP"}, // overlaps the next-sorted edit
		{Line: 0, Start: 0, End: 1, New: "A"},
		{Line: 5, Start: 0, End: 1, New: "Z"},
		{Line: 1, Start: 2, End: 9, New: "Z"},
		{Line: -1, Start: 0, End: 0, New: "Q"},
	}
	got := ApplyEdits(lines, edits)
	want := []string{"AOVERLAPef", "Xyz"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %q want %q", got, want)
	}
	if got := ApplyEdits(lines, nil); !reflect.DeepEqual(got, lines) {
		t.Error("no edits should copy")
	}
}

func TestSelectiveApply(t *testing.T) {
	lines := []string{"a", "a", "a"}
	m := mustCompile(t, "a", Options{})
	edits := PlanReplace(m, lines, "b")
	// Untick the middle line.
	got := ApplyEdits(lines, []Edit{edits[0], edits[2]})
	if !reflect.DeepEqual(got, []string{"b", "a", "b"}) {
		t.Errorf("got %q", got)
	}
}

func TestPreviewLine(t *testing.T) {
	line := "foo and foo"
	m := mustCompile(t, "foo", Options{})
	edits := PlanReplace(m, []string{line}, "bar")
	before, after := PreviewLine(line, edits)
	if before != line || after != "bar and bar" {
		t.Errorf("got %q -> %q", before, after)
	}
	// Only the second edit.
	_, after = PreviewLine(line, edits[1:])
	if after != "foo and bar" {
		t.Errorf("got %q", after)
	}
}

func TestMatcherReplace(t *testing.T) {
	line := "key=val other=thing"
	m := mustCompile(t, `(\w+)=(\w+)`, Options{Regex: true})
	ms := FindAll(m, []string{line}, 0)
	if got := m.Replace(line, ms[1], "$2:$1"); got != "thing:other" {
		t.Errorf("got %q", got)
	}
	if got := m.Replace(line, Match{Start: 1, End: 2}, "$1"); got != "e" {
		t.Errorf("stale match: got %q", got)
	}
	p := mustCompile(t, "key", Options{})
	if got := p.Replace(line, Match{Start: 0, End: 3}, "$1"); got != "$1" {
		t.Errorf("plain is literal: got %q", got)
	}
	// ^ context is preserved when replacing the second match of a line.
	a := mustCompile(t, `^a|b`, Options{Regex: true})
	l := "ab"
	if got := a.Replace(l, Match{Start: 1, End: 2}, "<$0>"); got != "<b>" {
		t.Errorf("got %q", got)
	}
}

func TestScanText(t *testing.T) {
	m := mustCompile(t, "foo", Options{})
	tests := []struct {
		name string
		data string
		want []string // "line:start:text"
	}{
		{"lf", "a\nfoo\nxfoo foo", []string{"1:0:foo", "2:1:xfoo foo", "2:5:xfoo foo"}},
		{"crlf", "a\r\nfoo\r\n", []string{"1:0:foo"}},
		{"trailing break", "foo\n", []string{"0:0:foo"}},
		{"lone CR is not a break", "a\rfoo\rb", []string{"0:2:a\rfoo\rb"}},
		{"empty", "", nil},
		{"crlf last line keeps cr", "x\r\nfoo\r", []string{"1:0:foo\r"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got []string
			for _, r := range ScanText(m, []byte(tc.data), 0) {
				got = append(got, strconv.Itoa(r.Line)+":"+strconv.Itoa(r.Start)+":"+r.Text)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %q want %q", got, tc.want)
			}
			// Agrees with FindAll over SplitLines.
			lines := SplitLines([]byte(tc.data))
			if n := len(FindAll(m, lines, 0)); n != len(got) {
				t.Errorf("FindAll over SplitLines found %d, ScanText %d", n, len(got))
			}
		})
	}
	if got := ScanText(m, []byte("foo foo\nfoo"), 2); len(got) != 2 {
		t.Errorf("limit: got %d", len(got))
	}
}

func TestSplitLines(t *testing.T) {
	tests := map[string][]string{
		"":         {""},
		"a":        {"a"},
		"a\n":      {"a", ""},
		"a\r\nb":   {"a", "b"},
		"a\r\nb\r": {"a", "b\r"},
		"\n\n":     {"", "", ""},
	}
	for in, want := range tests {
		if got := SplitLines([]byte(in)); !reflect.DeepEqual(got, want) {
			t.Errorf("SplitLines(%q)=%q want %q", in, got, want)
		}
	}
}
