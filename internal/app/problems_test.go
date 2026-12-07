package app

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/buffer"
)

func pos(l, c int) buffer.Pos { return buffer.Pos{Line: l, Col: c} }

// probDoc is a Doc over text, for problem tests that need no workspace.
func probDoc(t *testing.T, text string) (*Workspace, *Doc) {
	t.Helper()
	b, _ := buffer.New([]byte(text))
	return &Workspace{}, &Doc{Buf: b}
}

// words marks each occurrence of word in the buffer as a problem.
func word(d *Doc, w string, sev int) Problem {
	for l := 0; l < d.Buf.LineCount(); l++ {
		if c := strings.Index(d.Buf.Line(l), w); c >= 0 {
			return Problem{Start: pos(l, c), End: pos(l, c+len(w)), Severity: sev, Message: w}
		}
	}
	panic("no " + w)
}

// textOf is the text a problem covers now.
func textOf(d *Doc, p Problem) string { return d.Buf.Text(p.Start, p.End) }

func items(pl *ProblemList) string {
	var out []string
	for _, p := range pl.Items {
		out = append(out, fmt.Sprintf("%d:%d-%d:%d", p.Start.Line, p.Start.Col, p.End.Line, p.End.Col))
	}
	return strings.Join(out, " ")
}

func TestProblemsStayOnTheirText(t *testing.T) {
	ws, d := probDoc(t, "alpha beta\ngamma delta\nepsilon")
	v := d.Buf.Version()
	ws.SetProblems(d, "x", v, []Problem{word(d, "beta", 1), word(d, "delta", 2), word(d, "epsilon", 3)})

	check := func(want ...string) {
		t.Helper()
		pl := ws.Problems(d)
		var got []string
		for _, p := range pl.Items {
			got = append(got, textOf(d, p))
		}
		if strings.Join(got, ",") != strings.Join(want, ",") {
			t.Errorf("underlined %q, want %q (%s)", got, want, items(pl))
		}
	}
	check("beta", "delta", "epsilon")

	d.Buf.Insert(pos(0, 0), "XX ") // before, same line
	check("beta", "delta", "epsilon")
	d.Buf.Insert(pos(0, 0), "new line\n") // a line above everything
	check("beta", "delta", "epsilon")
	d.Buf.Insert(pos(1, 5), "ZZ") // inside "XX alpha" (before beta)
	check("beta", "delta", "epsilon")
	d.Buf.Delete(pos(1, 0), pos(1, 3)) // delete "XX "
	check("beta", "delta", "epsilon")
	d.Buf.Insert(pos(2, 0), "ab\ncd") // newline in the middle of a line before "gamma delta"? line 2 is "ZZalpha beta"?
	check("beta", "delta", "epsilon")
	d.Buf.Undo()
	d.Buf.Undo()
	check("beta", "delta", "epsilon")
}

func TestProblemInsideAndAtEdges(t *testing.T) {
	ws, d := probDoc(t, "say hello there")
	ws.SetProblems(d, "x", d.Buf.Version(), []Problem{word(d, "hello", 1)})
	get := func() Problem { return ws.Problems(d).Items[0] }

	d.Buf.Insert(pos(0, 7), "--") // inside: the range grows
	if got := textOf(d, get()); got != "hel--lo" {
		t.Errorf("inside: %q", got)
	}
	d.Buf.Insert(pos(0, 4), ">") // at the start: moves with the word
	if got := textOf(d, get()); got != "hel--lo" {
		t.Errorf("at start: %q", got)
	}
	end := get().End
	d.Buf.Insert(end, "!") // at the end: does not stretch the range
	if got := textOf(d, get()); got != "hel--lo" {
		t.Errorf("at end: %q", got)
	}
	d.Buf.Delete(pos(0, 8), pos(0, 10)) // delete "--" inside
	if got := textOf(d, get()); got != "hello" {
		t.Errorf("deleted inside: %q", got)
	}
}

func TestProblemDeletedTextCollapses(t *testing.T) {
	ws, d := probDoc(t, "one two three")
	ws.SetProblems(d, "x", d.Buf.Version(), []Problem{word(d, "two", 1), word(d, "three", 2)})
	d.Buf.Delete(pos(0, 3), pos(0, 8)) // " two " goes
	pl := ws.Problems(d)
	if p := pl.Items[0]; p.Start != (pos(0, 3)) || !p.Point() {
		t.Errorf("deleted range should collapse to the edit point: %+v", p)
	}
	if got := textOf(d, pl.Items[1]); got != "three" {
		t.Errorf("after: %q", got)
	}
}

func TestProblemMultiLineRange(t *testing.T) {
	ws, d := probDoc(t, "aaa\nbbb\nccc\nddd")
	ws.SetProblems(d, "x", d.Buf.Version(), []Problem{{Start: pos(1, 1), End: pos(2, 2), Severity: 1}})
	d.Buf.Insert(pos(0, 0), "new\n")
	p := ws.Problems(d).Items[0]
	if p.Start != (pos(2, 1)) || p.End != (pos(3, 2)) {
		t.Errorf("shifted by a line: %+v", p)
	}
	d.Buf.Delete(pos(3, 0), pos(4, 0)) // join line 3 and 4: "ccc" + "ddd"... removes the end line's start
	p = ws.Problems(d).Items[0]
	if textOf(d, p) == "" && !p.Point() {
		t.Errorf("odd: %+v", p)
	}
	// A range spanning lines is found from every line it covers.
	ws2, d2 := probDoc(t, "aaa\nbbb\nccc\nddd")
	ws2.SetProblems(d2, "x", d2.Buf.Version(), []Problem{{Start: pos(0, 1), End: pos(2, 2), Severity: 2}})
	pl := ws2.Problems(d2)
	for line, want := range []int{1, 1, 1, 0} {
		if got := len(pl.ForLine(line, nil)); got != want {
			t.Errorf("ForLine(%d) = %d items, want %d", line, got, want)
		}
	}
}

func TestProblemsVersionGap(t *testing.T) {
	ws, d := probDoc(t, "foo bar baz")
	old := d.Buf.Version()
	d.Buf.Insert(pos(0, 0), "x ") // the source looked at the text before this edit
	d.Buf.Insert(pos(0, 0), "y ")
	// Positions are for the old text: "bar" at 4..7.
	ws.SetProblems(d, "x", old, []Problem{{Start: pos(0, 4), End: pos(0, 7), Severity: 1}})
	if got := textOf(d, ws.Problems(d).Items[0]); got != "bar" {
		t.Errorf("a report for an older version is carried forward: %q", got)
	}
}

func TestProblemsDroppedWhenEditsForgotten(t *testing.T) {
	ws, d := probDoc(t, "foo bar")
	old := d.Buf.Version()
	for i := 0; i < 6000; i++ { // more edits than the log keeps
		d.Buf.Insert(pos(0, 0), "a")
	}
	ws.SetProblems(d, "x", old, []Problem{{Start: pos(0, 0), End: pos(0, 3), Severity: 1}})
	if n := ws.Problems(d).Len(); n != 0 {
		t.Errorf("problems that cannot be mapped must be dropped, got %d", n)
	}
}

func TestProblemsManyEdits(t *testing.T) {
	ws, d := probDoc(t, strings.Repeat("word word word\n", 50))
	var ps []Problem
	for l := 0; l < 50; l++ {
		ps = append(ps, Problem{Start: pos(l, 5), End: pos(l, 9), Severity: 2})
	}
	ws.SetProblems(d, "x", d.Buf.Version(), ps)
	for i := 0; i < 200; i++ {
		d.Buf.Insert(pos(i%50, 0), "-")
		if i%7 == 0 {
			ws.Problems(d) // mapping step by step or all at once must agree
		}
	}
	for i, p := range ws.Problems(d).Items {
		if got := textOf(d, p); got != "word" {
			t.Fatalf("problem %d on %q", i, got)
		}
	}
}

func TestProblemSourcesMerge(t *testing.T) {
	ws, d := probDoc(t, "teh code here")
	v := d.Buf.Version()
	ws.SetProblems(d, "spell", v, []Problem{{Start: pos(0, 0), End: pos(0, 3), Severity: ProblemSpelling, Message: "teh"}})
	ws.SetProblems(d, "other", v, []Problem{{Start: pos(0, 0), End: pos(0, 3), Severity: ProblemWarning, Message: "w"}, {Start: pos(0, 9), End: pos(0, 13), Severity: ProblemHint}})
	pl := ws.Problems(d)
	if pl.Len() != 3 || pl.Items[0].Severity != ProblemWarning || pl.Items[1].Severity != ProblemSpelling {
		t.Fatalf("merge order: %+v", pl.Items)
	}
	if pl.Spelling != 1 || pl.Warnings != 1 || pl.Hints != 1 || pl.Errors != 0 {
		t.Errorf("counts: %+v", pl)
	}
	if p, ok := pl.At(pos(0, 1)); !ok || p.Severity != ProblemWarning {
		t.Errorf("At picks the most severe: %+v %v", p, ok)
	}
	ws.SetProblems(d, "spell", v, nil) // clearing one source leaves the other
	if pl := ws.Problems(d); pl.Len() != 2 || pl.Spelling != 0 {
		t.Errorf("after clearing: %+v", pl.Items)
	}
	ws.SetProblems(d, LSPProblemSource, v, []Problem{{Severity: 1}}) // reserved name: ignored
	if ws.Problems(d).Len() != 2 {
		t.Error("the lsp source name must be reserved")
	}
}

func TestProblemsAtEdgeAndPoint(t *testing.T) {
	ws, d := probDoc(t, "abc def")
	ws.SetProblems(d, "x", d.Buf.Version(), []Problem{{Start: pos(0, 0), End: pos(0, 3), Severity: 1, Message: "m1"}, {Start: pos(0, 5), End: pos(0, 5), Severity: 2, Message: "pt"}})
	pl := ws.Problems(d)
	if p, ok := pl.At(pos(0, 3)); !ok || p.Message != "m1" {
		t.Errorf("just after the word: %+v %v", p, ok)
	}
	if _, ok := pl.At(pos(0, 4)); ok {
		t.Error("nothing at 0:4")
	}
	if p, ok := pl.At(pos(0, 5)); !ok || p.Message != "pt" {
		t.Errorf("a point covers its own position: %+v %v", p, ok)
	}
}

func TestProblemsNextPrev(t *testing.T) {
	ws, d := probDoc(t, "a\nb\nc\nd\ne")
	var ps []Problem
	for _, l := range []int{3, 1, 1, 4} { // unsorted, with two on one position
		ps = append(ps, Problem{Start: pos(l, 0), End: pos(l, 1), Severity: 1 + len(ps)%2})
	}
	ws.SetProblems(d, "x", d.Buf.Version(), ps)
	pl := ws.Problems(d)
	if pl.Len() != 4 {
		t.Fatal(pl.Len())
	}
	line := func(i int) int { return pl.Items[i].Start.Line }
	cases := []struct {
		cur        buffer.Pos
		next, prev int // expected start lines
	}{
		{pos(0, 0), 1, 4}, // before all: next is the first, prev wraps to the last
		{pos(1, 0), 3, 4}, // on the first: next skips the second at the same place
		{pos(2, 0), 3, 1},
		{pos(3, 0), 4, 1},
		{pos(4, 0), 1, 3}, // on the last: next wraps
		{pos(4, 1), 1, 4},
	}
	for _, c := range cases {
		if got := line(pl.Next(c.cur)); got != c.next {
			t.Errorf("Next(%v) -> line %d, want %d", c.cur, got, c.next)
		}
		if got := line(pl.Prev(c.cur)); got != c.prev {
			t.Errorf("Prev(%v) -> line %d, want %d", c.cur, got, c.prev)
		}
	}
	if i := pl.Prev(pos(3, 0)); i != 0 {
		t.Errorf("Prev lands on the first item at its position: %d", i)
	}
	var none *ProblemList
	if none.Next(pos(0, 0)) != -1 || none.Prev(pos(0, 0)) != -1 || none.Len() != 0 {
		t.Error("a nil list is empty")
	}
}

func TestProblemsForLineLarge(t *testing.T) {
	ws, d := probDoc(t, strings.Repeat("x y\n", 3000))
	var ps []Problem
	for l := 0; l < 3000; l += 3 {
		ps = append(ps, Problem{Start: pos(l, 0), End: pos(l, 1), Severity: 2})
	}
	ws.SetProblems(d, "x", d.Buf.Version(), ps)
	pl := ws.Problems(d)
	for l := 0; l < 3000; l++ {
		want := 0
		if l%3 == 0 {
			want = 1
		}
		if got := len(pl.ForLine(l, nil)); got != want {
			t.Fatalf("line %d: %d items", l, got)
		}
	}
}
