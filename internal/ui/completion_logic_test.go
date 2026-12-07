package ui

import (
	"fmt"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
)

func TestWordStart(t *testing.T) {
	for _, c := range []struct {
		line string
		col  int
		want int
	}{
		{"foo.bar", 7, 4}, {"foo.", 4, 4}, {"  é_x1", 7, 2}, {"", 0, 0}, {"abc", 99, 0},
	} {
		if got := wordStart(c.line, c.col); got != c.want {
			t.Errorf("wordStart(%q, %d) = %d, want %d", c.line, c.col, got, c.want)
		}
	}
}

func TestAutoTriggerRules(t *testing.T) {
	trig := []string{"."}
	for _, c := range []struct {
		line string
		col  int
		want bool
	}{
		{"f", 1, false},       // one character: not yet
		{"fo", 2, true},       // two
		{"x = fm", 6, true},   // two characters of a word after other text
		{"x.", 2, true},       // a trigger character
		{"x ", 2, false},      // a space
		{"(", 1, false},       // punctuation that is no trigger
		{"é1", 3, true},       // two runes (three bytes)
		{"fo", 1, false},      // the cursor is after one character
		{"foo.b", 5, false},   // one character after the trigger
		{"foo.ba", 6, true},   // two
		{"a->", 3, false},     // "->" is not a trigger of this server
		{"", 0, false},        // empty line
		{"foo bar", 4, false}, // after a space
	} {
		if got := autoTrigger(c.line, c.col, trig); got != c.want {
			t.Errorf("autoTrigger(%q, %d) = %v, want %v", c.line, c.col, got, c.want)
		}
	}
	if !autoTrigger("a->", 3, []string{"->", "."}) {
		t.Error("a two-character trigger was not recognised")
	}
}

func TestKindLetters(t *testing.T) {
	want := map[int]string{
		1: " ", 2: "f", 3: "f", 4: "f", 5: "v", 6: "v", 7: "t", 8: "t", 9: "m", 10: "v", 11: " ", 12: " ",
		13: "t", 14: "k", 15: "s", 16: " ", 17: " ", 18: " ", 19: " ", 20: "c", 21: "c", 22: "t", 23: " ",
		24: " ", 25: "t", 0: " ", 99: " ",
	}
	for k, w := range want {
		if got := kindLetter(k); got != w {
			t.Errorf("kindLetter(%d) = %q, want %q", k, got, w)
		}
	}
}

func items(labels ...string) []app.LSPCompletionItem {
	var out []app.LSPCompletionItem
	for _, l := range labels {
		out = append(out, app.LSPCompletionItem{Label: l})
	}
	return out
}

func rowLabels(its []app.LSPCompletionItem, rows []cRow) []string {
	var out []string
	for _, r := range rows {
		out = append(out, its[r.idx].Label)
	}
	return out
}

func TestFilterRanksWithPaletteMatcher(t *testing.T) {
	its := items("Println", "Printf", "Sprintf", "Fprint", "Errorf")
	its[1].SortText = "0" // wins a tie against Println
	rows := filterItems(its, "fmt.pri", 7, 0, 4)
	got := rowLabels(its, rows)
	// "pri" is a prefix of Printf and Println (equal score: SortText first),
	// then the mid-word matches.
	if len(got) < 3 || got[0] != "Printf" || got[1] != "Println" {
		t.Errorf("ranked %v", got)
	}
	for _, g := range got {
		if g == "Errorf" {
			t.Errorf("Errorf does not match %q", "pri")
		}
	}
}

func TestFilterEmptyQueryKeepsServerOrder(t *testing.T) {
	its := items("b", "a", "c")
	its[0].SortText, its[1].SortText, its[2].SortText = "1", "3", "2"
	got := rowLabels(its, filterItems(its, "x.", 2, 0, 2))
	if fmt.Sprint(got) != "[b c a]" {
		t.Errorf("empty query order %v, want by SortText [b c a]", got)
	}
}

func TestFilterUsesFilterTextAndReplaceRange(t *testing.T) {
	its := []app.LSPCompletionItem{
		{Label: "Foo(x)", FilterText: "Foo"},
		// A range starting earlier than the word: the query is ".Ba".
		{Label: ".Bar", Edit: &app.LSPTextEdit{Range: app.LSPRange{Start: buffer.Pos{Line: 0, Col: 3}, End: buffer.Pos{Line: 0, Col: 6}}}},
	}
	if got := rowLabels(its, filterItems(its, "x.Fo", 4, 0, 3)); fmt.Sprint(got) != "[Foo(x)]" {
		t.Errorf("FilterText: %v", got)
	}
	if got := rowLabels(its, filterItems(its, "x..Ba", 5, 0, 4)); fmt.Sprint(got) != "[.Bar]" {
		t.Errorf("range start query: %v", got)
	}
}

func TestSnippetText(t *testing.T) {
	for _, c := range []struct {
		in, out string
		cursor  int
	}{
		{"plain", "plain", 5},
		{"foo($1)", "foo()", 4},
		{"foo(${1:x}, ${2:y})$0", "foo(x, y)", 9},
		{"for ${1:i} := range ${2:xs} {\n\t$0\n}", "for i := range xs {\n\t\n}", 21},
		{"${1:a ${2:b}} $3", "a b ", 0},
		{"${1|one,two|} end", "one end", 0},
		{`a\$b \} \\`, `a$b } \`, 7},
		{"$TM_FILENAME x ${NAME:def}", " x def", 6},
		{"cost: $", "cost: $", 7},
		{"${3:c}${1:a}${2:b}", "cab", 1},
		{"x${0}y${1:z}", "xyz", 1},
	} {
		out, cur := snippetText(c.in)
		if out != c.out || cur != c.cursor {
			t.Errorf("snippetText(%q) = %q, %d; want %q, %d", c.in, out, cur, c.out, c.cursor)
		}
	}
}

func edit(l1, c1, l2, c2 int, text string) *app.LSPTextEdit {
	return &app.LSPTextEdit{Range: app.LSPRange{Start: buffer.Pos{Line: l1, Col: c1}, End: buffer.Pos{Line: l2, Col: c2}}, NewText: text}
}

func apply(t *testing.T, text string, plan acceptPlan) string {
	t.Helper()
	b, _ := buffer.New([]byte(text))
	if n := b.ReplaceRanges(plan.Edits); n != len(plan.Edits) {
		t.Fatalf("applied %d of %d edits", n, len(plan.Edits))
	}
	b.SetCursor(b.CursorAt(plan.Cursor))
	return string(b.Bytes())
}

func TestPlanAcceptWordPrefix(t *testing.T) {
	it := &app.LSPCompletionItem{Label: "Println"}
	plan := planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 7}, WordCol: 4, ReqCol: 7, SameVer: true})
	if got := apply(t, "fmt.Pri", plan); got != "fmt.Println" || plan.Cursor != (buffer.Pos{Line: 0, Col: 11}) {
		t.Errorf("got %q cursor %v", got, plan.Cursor)
	}
	it.InsertText = "Print"
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 7}, WordCol: 4, ReqCol: 7})
	if got := apply(t, "fmt.Pri", plan); got != "fmt.Print" {
		t.Errorf("InsertText: %q", got)
	}
}

func TestPlanAcceptExtendsTextEditOverTypedText(t *testing.T) {
	// Asked at "fmt.P" (col 5), the edit replaces [4,5); two characters were
	// typed since, so the range must now cover [4,7).
	it := &app.LSPCompletionItem{Label: "Println", Edit: edit(0, 4, 0, 5, "Println")}
	plan := planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 7}, WordCol: 4, ReqCol: 5})
	if got := apply(t, "fmt.Pri", plan); got != "fmt.Println" {
		t.Errorf("got %q", got)
	}
	// Backspace since: asked at col 7, now at col 6.
	it.Edit = edit(0, 4, 0, 7, "Println")
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 6}, WordCol: 4, ReqCol: 7})
	if got := apply(t, "fmt.Pr", plan); got != "fmt.Println" {
		t.Errorf("after backspace: %q", got)
	}
	// A range that reaches past the cursor (replace the whole word) moves with
	// the typed text: "fmt.Prx" asked at col 6 with range [4,7) → typed one.
	it.Edit = edit(0, 4, 0, 7, "Println")
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 7}, WordCol: 4, ReqCol: 6})
	if got := apply(t, "fmt.Prix", plan); got != "fmt.Println" {
		t.Errorf("replace range follows typing: %q", got)
	}
}

func TestPlanAcceptAdditionalEditsOneUndoStep(t *testing.T) {
	it := &app.LSPCompletionItem{
		Label: "Println", Edit: edit(1, 4, 1, 7, "Println"),
		Additional: []app.LSPTextEdit{*edit(0, 0, 0, 0, "import \"fmt\"\n")},
	}
	text := "package x\nfmt.Pri"
	// Nothing typed since: fine.
	plan := planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 1, Col: 7}, WordCol: 4, ReqCol: 7, SameVer: true})
	if plan.Skipped || len(plan.Edits) != 2 {
		t.Fatalf("plan %+v", plan)
	}
	// The additional edit is on another line, so it also maps after typing.
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 1, Col: 7}, WordCol: 4, ReqCol: 7})
	if plan.Skipped {
		t.Fatal("an edit on another line should map")
	}
	b, _ := buffer.New([]byte(text))
	b.SetCursor(b.CursorAt(buffer.Pos{Line: 1, Col: 7}))
	if n := b.ReplaceRanges(plan.Edits); n != 2 {
		t.Fatalf("applied %d", n)
	}
	b.SetCursor(b.CursorAt(plan.Cursor))
	if got := string(b.Bytes()); got != "import \"fmt\"\npackage x\nfmt.Println" {
		t.Errorf("text %q", got)
	}
	// The cursor is after "Println" on the shifted line.
	if plan.Cursor != (buffer.Pos{Line: 2, Col: 11}) {
		t.Errorf("cursor %v", plan.Cursor)
	}
	if !b.Undo() || string(b.Bytes()) != text {
		t.Errorf("one undo should restore %q, got %q", text, b.Bytes())
	}
}

func TestPlanAcceptSkipsUnsafeAdditionalEdits(t *testing.T) {
	main := edit(0, 4, 0, 6, "Println")
	for name, add := range map[string]*app.LSPTextEdit{
		"on the cursor line after the word start": edit(0, 8, 0, 8, "x"),
		"overlapping the main edit":               edit(1, 0, 1, 0, "z"),
	} {
		it := &app.LSPCompletionItem{Label: "Println", Edit: main, Additional: []app.LSPTextEdit{*add}}
		same := name == "overlapping the main edit"
		ctx := acceptCtx{Cur: buffer.Pos{Line: 0, Col: 6}, WordCol: 4, ReqCol: 6, SameVer: same}
		if name == "overlapping the main edit" {
			it.Additional[0].Range = app.LSPRange{Start: buffer.Pos{Line: 0, Col: 5}, End: buffer.Pos{Line: 0, Col: 6}}
		}
		plan := planAccept(it, ctx)
		if !plan.Skipped || len(plan.Edits) != 1 {
			t.Errorf("%s: plan %+v", name, plan)
		}
	}
	// Two additional edits that overlap each other are all dropped too.
	it := &app.LSPCompletionItem{Label: "x", Additional: []app.LSPTextEdit{*edit(0, 0, 0, 3, "a"), *edit(0, 1, 0, 2, "b")}}
	plan := planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 3, Col: 1}, WordCol: 0, ReqCol: 1, SameVer: true})
	if !plan.Skipped || len(plan.Edits) != 1 {
		t.Errorf("overlapping additional: %+v", plan)
	}
	// Edits on the cursor line before the word start are fine, in any order.
	it = &app.LSPCompletionItem{Label: "xy", Additional: []app.LSPTextEdit{*edit(0, 2, 0, 2, "B"), *edit(0, 0, 0, 0, "A")}}
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 5}, WordCol: 4, ReqCol: 5})
	if plan.Skipped || len(plan.Edits) != 3 {
		t.Fatalf("plan %+v", plan)
	}
	if got := apply(t, "1234x", plan); got != "A12B34xy" || plan.Cursor.Col != 8 {
		t.Errorf("got %q cursor %v", got, plan.Cursor)
	}
}

func TestPlanAcceptSnippet(t *testing.T) {
	it := &app.LSPCompletionItem{Label: "foo", Snippet: true, InsertText: "foo(${1:a}, ${2:b})$0"}
	plan := planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 2}, WordCol: 0, ReqCol: 2})
	if got := apply(t, "fo", plan); got != "foo(a, b)" || plan.Cursor.Col != 9 {
		t.Errorf("got %q cursor %v", got, plan.Cursor)
	}
	it.InsertText = "foo(${1:a}, ${2:b})"
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 2}, WordCol: 0, ReqCol: 2})
	if plan.Cursor.Col != 4 {
		t.Errorf("cursor should be at the first placeholder, got %v", plan.Cursor)
	}
	it = &app.LSPCompletionItem{Label: "if", Snippet: true, InsertText: "if ${1:c} {\n\t$0\n}"}
	plan = planAccept(it, acceptCtx{Cur: buffer.Pos{Line: 0, Col: 2}, WordCol: 0, ReqCol: 2})
	if got := apply(t, "if", plan); got != "if c {\n\t\n}" || plan.Cursor != (buffer.Pos{Line: 1, Col: 1}) {
		t.Errorf("got %q cursor %v", got, plan.Cursor)
	}
}

// 1 000 items re-filtered per keystroke must take under 5 ms (spec).
func TestCompletionFilterPerformance(t *testing.T) {
	perfOnly(t)
	var its []app.LSPCompletionItem
	for i := 0; i < 1000; i++ {
		its = append(its, app.LSPCompletionItem{
			Label: fmt.Sprintf("someFunctionName%dWithSuffix", i), SortText: fmt.Sprintf("%04d", i),
			Edit: edit(0, 4, 0, 7, "x"),
		})
	}
	line := "fmt.sfn"
	best := time.Hour
	for i := 0; i < 5; i++ {
		start := time.Now()
		rows := filterItems(its, line, len(line), 0, 4)
		if d := time.Since(start); d < best {
			best = d
		}
		if len(rows) != 1000 {
			t.Fatalf("matched %d", len(rows))
		}
	}
	limit := perfLimit(5 * time.Millisecond)
	if raceEnabled {
		limit *= 8
	}
	if best > limit {
		t.Errorf("filtering 1000 items took %v, limit %v", best, limit)
	}
	t.Logf("filtering 1000 items: %v", best)
}
