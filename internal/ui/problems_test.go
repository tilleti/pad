package ui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/term/api"
)

// probEnv is an App on an 80x14 screen with text typed into the scratch.
func probEnv(t *testing.T, text string) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc = api.NewFake(80, 14)
	e.typ(text)
	return e
}

func bp(l, c int) buffer.Pos { return buffer.Pos{Line: l, Col: c} }

// wordProblem is a problem on the first occurrence of w in the buffer.
func (e *appEnv) wordProblem(w string, sev int, msg string) app.Problem {
	e.t.Helper()
	b := e.buf()
	for l := 0; l < b.LineCount(); l++ {
		if c := strings.Index(b.Line(l), w); c >= 0 {
			return app.Problem{Start: bp(l, c), End: bp(l, c+len(w)), Severity: sev, Message: msg, Source: "fake"}
		}
	}
	e.t.Fatalf("no %q in the buffer", w)
	return app.Problem{}
}

// setProblems gives the active tab these problems (as from a source that
// looked at the current text) and redraws.
func (e *appEnv) setProblems(ps ...app.Problem) {
	e.t.Helper()
	d := e.ws.ActiveDoc()
	e.ws.SetProblems(d, "test", d.Buf.Version(), ps)
	e.send()
}

// underAt is the underline of the cell of text row r, column x.
func (e *appEnv) underAt(r, x int) api.Underline { return e.sc.StyleAt(x, textY(r)).Under() }

// underRun returns the underline kinds of the first n cells of text row r
// from column x0 as a string of digits (0 none, 1 error, 2 warning, 3 info, 4 spelling).
func (e *appEnv) underRun(r, x0, n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		fmt.Fprint(&sb, int(e.underAt(r, x0+i)))
	}
	return sb.String()
}

func (e *appEnv) status() string { return e.rows()[13] }

func TestUnderlineKindPerSeverity(t *testing.T) {
	e := probEnv(t, "err warn info hint spell tail")
	e.setProblems(
		e.wordProblem("err", app.ProblemError, "e"),
		e.wordProblem("warn", app.ProblemWarning, "w"),
		e.wordProblem("info", app.ProblemInfo, "i"),
		e.wordProblem("hint", app.ProblemHint, "h"),
		e.wordProblem("spell", app.ProblemSpelling, "s"),
	)
	// Each word's cells carry the kind; the blanks and the tail do not.
	want := "111" + "0" + "2222" + "0" + "3333" + "0" + "3333" + "0" + "44444" + "0" + "0000"
	if got := e.underRun(0, 0, 29); got != want {
		t.Errorf("underline kinds = %s, want %s", got, want)
	}
	// The look under the wave is the plain text's.
	if st := e.sc.StyleAt(0, textY(0)); st.Base() != api.StyleDefault {
		t.Errorf("base style %v", st.Base())
	}
}

func TestUnderlineKeepsSyntaxColour(t *testing.T) {
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	d := e.ws.ActiveDoc()
	e.ws.SetProblems(d, "test", d.Buf.Version(), []app.Problem{{Start: bp(2, 0), End: bp(2, 4), Severity: app.ProblemError, Message: "x"}})
	e.settle()
	st := e.styleOf(4, "func")
	if st.Base() != api.StyleKeyword || st.Under() != api.UnderError {
		t.Errorf("keyword under a problem: base %v under %v", st.Base(), st.Under())
	}
}

func TestUnderlineMostSevereWinsWhereTheyOverlap(t *testing.T) {
	e := probEnv(t, "abcdef")
	e.setProblems(
		app.Problem{Start: bp(0, 0), End: bp(0, 4), Severity: app.ProblemHint},
		app.Problem{Start: bp(0, 2), End: bp(0, 6), Severity: app.ProblemError},
	)
	if got := e.underRun(0, 0, 7); got != "3311110" {
		t.Errorf("overlap: %s", got)
	}
}

func TestUnderlinePointAndEndOfLine(t *testing.T) {
	e := probEnv(t, "abc\nxyz")
	e.setProblems(
		app.Problem{Start: bp(0, 1), End: bp(0, 1), Severity: app.ProblemWarning}, // on "b"
		app.Problem{Start: bp(1, 3), End: bp(1, 3), Severity: app.ProblemError},   // after "xyz"
	)
	if got := e.underRun(0, 0, 4); got != "0200" {
		t.Errorf("point in the text: %s", got)
	}
	if got := e.underRun(1, 0, 5); got != "00010" {
		t.Errorf("point at the end of the line: %s", got)
	}
}

func TestUnderlineMultiLineRange(t *testing.T) {
	e := probEnv(t, "abcdef\nghij\nklmnop")
	e.setProblems(app.Problem{Start: bp(0, 4), End: bp(2, 2), Severity: app.ProblemError})
	for r, want := range []string{"0000110", "11110", "11000"} {
		if got := e.underRun(r, 0, len(want)); got != want {
			t.Errorf("row %d: %s, want %s", r, got, want)
		}
	}
}

func TestUnderlineWithWrap(t *testing.T) {
	e := probEnv(t, "aaaa bbbb cccc dddd eeee ffff gggg hhhh iiii jjjj kkkk llll mmmm nnnn oooo pppp qqqq rrrr ssss tttt uuuu")
	e.setWrap(true)
	e.setProblems(e.wordProblem("tttt", app.ProblemError, "wrapped"))
	found := false
	for y := 2; y < 13; y++ {
		if x := strings.Index(e.rows()[y], "tttt"); x >= 0 {
			found = true
			for i := 0; i < 4; i++ {
				if e.sc.StyleAt(x+i, y).Under() != api.UnderError {
					t.Errorf("cell %d of the word is not underlined", i)
				}
			}
			if e.sc.StyleAt(x-1, y).Under() != api.UnderNone {
				t.Error("blank before the word is underlined")
			}
		}
	}
	if !found {
		t.Fatalf("word not on screen:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestSelectionAndFindDrawOverUnderline(t *testing.T) {
	e := probEnv(t, "foo bar baz")
	e.setProblems(
		e.wordProblem("foo", app.ProblemError, "e"),
		e.wordProblem("bar", app.ProblemWarning, "w"),
		e.wordProblem("baz", app.ProblemError, "e"),
	)
	if e.underAt(0, 0) != api.UnderError {
		t.Fatal("not underlined to begin with")
	}
	// Select "foo": the selection replaces the underline.
	b := e.buf()
	b.SetCursor(buffer.Cursor{Pos: bp(0, 3), Anchor: bp(0, 0), HasSel: true})
	e.send()
	for x := 0; x < 3; x++ {
		if st := e.sc.StyleAt(x, textY(0)); st != api.StyleReverse {
			t.Errorf("selected cell %d: %v (base %v under %v)", x, st, st.Base(), st.Under())
		}
	}
	if e.underAt(0, 4) != api.UnderWarning {
		t.Error("an unselected word keeps its underline")
	}
	// A find match over "bar" replaces the underline too.
	b.SetCursor(b.CursorAt(bp(0, 11)))
	e.send(ctrlKey("f"))
	e.typ("bar")
	if st := e.sc.StyleAt(4, textY(0)); st.Base() != api.StyleMatchCurrent || st.Under() != api.UnderNone {
		t.Errorf("find match over underline: base %v under %v", st.Base(), st.Under())
	}
	if e.underAt(0, 8) != api.UnderError {
		t.Error("baz is not matched and keeps its underline")
	}
}

func TestStatusLineCountsAndMessage(t *testing.T) {
	e := probEnv(t, "one two three four  tail")
	e.setProblems(
		e.wordProblem("one", app.ProblemError, "first error"),
		e.wordProblem("two", app.ProblemError, "second error"),
		e.wordProblem("three", app.ProblemWarning, "a warning\nwith more text"),
		e.wordProblem("four", app.ProblemInfo, "only info"),
		e.wordProblem("four", app.ProblemSpelling, "spelling"),
	)
	st := e.status()
	if !strings.Contains(st, "✖2 ⚠1") {
		t.Errorf("counts missing: %q", st)
	}
	if strings.Contains(st, "ℹ") || strings.Contains(st, "abc") {
		t.Errorf("information and spelling are not counted in the line: %q", st)
	}
	// The cursor sits at the end of the line, on no problem.
	if strings.Contains(st, "error") || strings.Contains(st, "only info") {
		t.Errorf("no message away from problems: %q", st)
	}
	// Just after "four" (the range ends there): the most severe of the two.
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 18)))
	e.send()
	if st := e.status(); !strings.Contains(st, "only info") {
		t.Errorf("message of the problem ending at the cursor: %q", st)
	}
	// Move onto "three": the first line of its message only.
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 9)))
	e.send()
	if st := e.status(); !strings.Contains(st, "a warning") || strings.Contains(st, "with more text") {
		t.Errorf("status %q", st)
	}
	// Off any problem: no message, the hint comes back.
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 20)))
	e.send()
	if st := e.status(); strings.Contains(st, "error") || !strings.Contains(st, "Ctrl+P") {
		t.Errorf("status without a problem under the cursor: %q", st)
	}
	// A transient message wins over the problem's.
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 1)))
	e.send()
	if !strings.Contains(e.status(), "first error") {
		t.Fatalf("status %q", e.status())
	}
	e.ws.Status = "Saved something"
	e.a.Draw(e.sc)
	if st := e.status(); !strings.Contains(st, "Saved something") || strings.Contains(st, "first error") {
		t.Errorf("transient message: %q", st)
	}
}

func TestStatusLineMostSevereFirst(t *testing.T) {
	e := probEnv(t, "word")
	e.setProblems(
		app.Problem{Start: bp(0, 0), End: bp(0, 4), Severity: app.ProblemHint, Message: "hint here"},
		app.Problem{Start: bp(0, 0), End: bp(0, 4), Severity: app.ProblemError, Message: "error here"},
		app.Problem{Start: bp(0, 0), End: bp(0, 4), Severity: app.ProblemWarning, Message: "warning here"},
	)
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 1)))
	e.send()
	if st := e.status(); !strings.Contains(st, "error here") {
		t.Errorf("status %q", st)
	}
}

func TestStatusMessageIsCutToFit(t *testing.T) {
	e := probEnv(t, "word")
	e.sc = api.NewFake(40, 8)
	e.setProblems(app.Problem{Start: bp(0, 0), End: bp(0, 4), Severity: app.ProblemError, Message: strings.Repeat("long ", 30)})
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 1)))
	e.send()
	st := e.rows()[7]
	if !strings.Contains(st, "…") || len([]rune(st)) > 40 {
		t.Errorf("status %q", st)
	}
}

func TestUnderlinesStayOnTheirWordsWhileTyping(t *testing.T) {
	e := probEnv(t, "alpha beta\ngamma delta")
	e.setProblems(e.wordProblem("beta", app.ProblemError, "e"), e.wordProblem("delta", app.ProblemWarning, "w"))
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 0)))
	e.typ("XYZ ") // before the words on the same line
	e.buf().SetCursor(e.buf().CursorAt(bp(1, 0)))
	e.typ("new\n") // a line pushed in above "gamma delta"
	rows := e.rows()
	for _, c := range []struct {
		word string
		want api.Underline
	}{{"beta", api.UnderError}, {"delta", api.UnderWarning}} {
		y := -1
		for i := 2; i < 13; i++ { // the text rows: the tab title and status line repeat the words
			if strings.Contains(rows[i], c.word) {
				y = i
			}
		}
		if y < 0 {
			t.Fatalf("%s not on screen: %q", c.word, rows)
		}
		x := strings.Index(rows[y], c.word)
		for i := 0; i < len(c.word); i++ {
			if got := e.sc.StyleAt(x+i, y).Under(); got != c.want {
				t.Errorf("%s cell %d under %v, want %v", c.word, i, got, c.want)
			}
		}
		if e.sc.StyleAt(x+len(c.word), y).Under() != api.UnderNone {
			t.Errorf("%s: the cell after the word is underlined", c.word)
		}
	}
}

// --- the Problems overlay ---

func (e *appEnv) problemsOverlay() string { return strings.Join(e.rows(), "\n") }

func TestProblemsOverlayListsActiveTab(t *testing.T) {
	e := probEnv(t, "one\ntwo\nthree")
	e.setProblems(
		app.Problem{Start: bp(0, 0), End: bp(0, 3), Severity: app.ProblemError, Message: "bad one", Source: "gopls", Code: "E1"},
		app.Problem{Start: bp(1, 1), End: bp(1, 2), Severity: app.ProblemWarning, Message: "careful\nsecond line"},
		app.Problem{Start: bp(2, 0), End: bp(2, 5), Severity: app.ProblemSpelling, Message: "thre"},
	)
	e.runViaPalette("problems: show")
	if e.a.pv == nil {
		t.Fatal("overlay not open")
	}
	e.mustHave("Problems in tab", "✖", "1:1", "bad one", "gopls E1", "⚠", "2:2", "careful", "abc", "3:1", "thre")
	if e.screenHas("second line") {
		t.Error("only the first line of a message is shown")
	}
	// Esc closes.
	e.send(key(api.KeyEsc, 0))
	if e.a.pv != nil {
		t.Error("Esc did not close the overlay")
	}
}

func TestProblemsOverlayEmptyState(t *testing.T) {
	e := probEnv(t, "clean")
	e.runViaPalette("problems: show")
	e.mustHave("No problems")
	e.send(key(api.KeyEnter, 0)) // Enter on nothing must not fail
	e.send(key(api.KeyEsc, 0))
	if e.a.pv != nil {
		t.Error("still open")
	}
}

func TestProblemsOverlayEnterJumpsAndSelects(t *testing.T) {
	e := probEnv(t, "one\ntwo words\nthree")
	e.setProblems(
		app.Problem{Start: bp(0, 0), End: bp(0, 3), Severity: app.ProblemError, Message: "m1"},
		app.Problem{Start: bp(1, 4), End: bp(1, 9), Severity: app.ProblemWarning, Message: "m2"},
	)
	e.buf().SetCursor(e.buf().CursorAt(bp(2, 0)))
	e.runViaPalette("problems: show")
	// Down to the second problem, Enter jumps there.
	e.send(key(api.KeyHome, 0), key(api.KeyDown, 0), key(api.KeyEnter, 0))
	if e.a.pv != nil {
		t.Fatal("overlay still open")
	}
	c := e.cursor()
	if c.Pos != bp(1, 4) || !c.HasSel || c.Anchor != bp(1, 9) {
		t.Errorf("cursor %+v: want position 1:4 with 1:9 selected", c)
	}
	if got := e.buf().SelectedText(); got != "words" {
		t.Errorf("selected %q", got)
	}
}

func TestProblemsOverlayAllTabsAndJumpAcrossTabs(t *testing.T) {
	e := probEnv(t, "first tab text")
	e.setProblems(app.Problem{Start: bp(0, 0), End: bp(0, 5), Severity: app.ProblemError, Message: "in first"})
	e.send(ctrlKey("n"))
	e.typ("second tab text")
	e.setProblems(app.Problem{Start: bp(0, 7), End: bp(0, 10), Severity: app.ProblemWarning, Message: "in second"})
	e.send(altKey("1")) // back to the first tab
	e.runViaPalette("problems: show")
	if !e.screenHas("in first") || e.screenHas("in second") {
		t.Fatalf("this tab only at first:\n%s", e.problemsOverlay())
	}
	e.send(altKey("s"))
	e.mustHave("all tabs", "first tab text", "in first", "second tab text", "in second")
	// The row of the second tab's problem: Down, Down (a header sits between).
	e.send(key(api.KeyEnd, 0), key(api.KeyEnter, 0))
	if e.ws.Active() != 1 {
		t.Fatalf("active tab %d, want 1", e.ws.Active())
	}
	if c := e.cursor(); c.Pos != bp(0, 7) || e.buf().SelectedText() != "tab" {
		t.Errorf("cursor %+v, selected %q", c, e.buf().SelectedText())
	}
	// Alt+S toggles back.
	e.runViaPalette("problems: show")
	e.send(altKey("s"), altKey("s"))
	if e.a.pv == nil || e.a.pv.all {
		t.Error("Alt+S twice must be back to this tab")
	}
}

func TestProblemsOverlayScrollsAndKeys(t *testing.T) {
	var ps []app.Problem
	var sb strings.Builder
	for i := 0; i < 40; i++ {
		fmt.Fprintf(&sb, "line %d\n", i)
		ps = append(ps, app.Problem{Start: bp(i, 0), End: bp(i, 4), Severity: app.ProblemError, Message: fmt.Sprintf("problem number %d", i)})
	}
	e := probEnv(t, sb.String())
	e.setProblems(ps...)
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 0)))
	e.runViaPalette("problems: show")
	e.mustHave("problem number 0")
	e.send(key(api.KeyEnd, 0))
	e.mustHave("problem number 39", "/40")
	if e.screenHas("problem number 0 ") {
		t.Error("the list did not scroll")
	}
	e.send(key(api.KeyPgUp, 0), key(api.KeyPgUp, 0))
	e.send(key(api.KeyHome, 0))
	e.mustHave("problem number 0")
	e.send(key(api.KeyPgDn, 0))
	if e.a.pv.sel < 5 {
		t.Errorf("PgDn moved to row %d", e.a.pv.sel)
	}
	// The wheel scrolls the view; a click on a row jumps to its problem.
	e.wheel(api.MouseWheelDown, 10, 6)
	top := e.a.pv.top
	if top == 0 {
		t.Error("wheel did not scroll")
	}
	e.click(10, e.a.pv.listY+headerRows+1)
	if e.a.pv != nil {
		t.Fatal("click did not close the overlay")
	}
	if got := e.cursor().Pos; got != bp(top+1, 0) {
		t.Errorf("clicked row %d: cursor %v", top+1, got)
	}
}

func TestProblemsEmptyForeignKeysDoNotLeak(t *testing.T) {
	e := probEnv(t, "text")
	e.runViaPalette("problems: show")
	e.typ("abc")
	if e.text() != "text" {
		t.Errorf("typing into the overlay changed the text: %q", e.text())
	}
}

// --- Next and Previous ---

func TestProblemsNextPreviousWrapAndSelect(t *testing.T) {
	e := probEnv(t, "aa\nbb\ncc\ndd")
	e.setProblems(
		app.Problem{Start: bp(1, 0), End: bp(1, 2), Severity: app.ProblemWarning, Message: "second"},
		app.Problem{Start: bp(0, 1), End: bp(0, 2), Severity: app.ProblemError, Message: "first"},
		app.Problem{Start: bp(3, 0), End: bp(3, 0), Severity: app.ProblemHint, Message: "third\nmore"},
	)
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 0)))
	step := func(id string) {
		e.send()
		e.a.RunCommand(id)
		e.send()
	}
	want := []struct {
		id   string
		pos  buffer.Pos
		sel  string
		stat string
	}{
		{"problems.next", bp(0, 1), "a", "Problem 1 of 3: first"},
		{"problems.next", bp(1, 0), "bb", "Problem 2 of 3: second"},
		{"problems.next", bp(3, 0), "", "Problem 3 of 3: third"},
		{"problems.next", bp(0, 1), "a", "Problem 1 of 3: first"}, // wraps
		{"problems.prev", bp(3, 0), "", "Problem 3 of 3: third"},  // wraps back
		{"problems.prev", bp(1, 0), "bb", "Problem 2 of 3: second"},
	}
	for i, w := range want {
		step(w.id)
		if c := e.cursor(); c.Pos != w.pos {
			t.Errorf("step %d: cursor %v, want %v", i, c.Pos, w.pos)
		}
		if got := e.buf().SelectedText(); got != w.sel {
			t.Errorf("step %d: selected %q, want %q", i, got, w.sel)
		}
		if !strings.Contains(e.status(), w.stat) {
			t.Errorf("step %d: status %q, want %q", i, e.status(), w.stat)
		}
	}
}

func TestProblemsNextWithoutProblems(t *testing.T) {
	e := probEnv(t, "clean")
	e.a.RunCommand("problems.next")
	e.send()
	if !strings.Contains(e.status(), "No problems") {
		t.Errorf("status %q", e.status())
	}
}

func TestProblemsCommandsInPaletteAndMenu(t *testing.T) {
	for _, id := range []string{"problems.show", "problems.next", "problems.prev"} {
		if _, ok := CommandByID(id); !ok {
			t.Errorf("%s is not a command", id)
		}
	}
	var lang []string
	for _, c := range buildMenu(Commands(), func(string) bool { return false }, func(string) string { return "" }) {
		if c.Name == "Language" {
			for _, it := range c.Items {
				lang = append(lang, it.ID)
			}
		}
	}
	got := strings.Join(lang, "|")
	for _, want := range []string{"problems.show", "problems.next", "problems.prev"} {
		if !strings.Contains(got, want) {
			t.Errorf("%q missing from the Language menu: %s", want, got)
		}
	}
}

// Spelling problems from another source are drawn dim straight, listed with
// "abc", and left out of the ✖/⚠ counts.
func TestSpellingProblemsShareThePipeline(t *testing.T) {
	e := probEnv(t, "teh word")
	d := e.ws.ActiveDoc()
	e.ws.SetProblems(d, "spell", d.Buf.Version(), []app.Problem{{Start: bp(0, 0), End: bp(0, 3), Severity: app.ProblemSpelling, Message: "Unknown word: teh", Source: "spell"}})
	e.send()
	if got := e.underRun(0, 0, 5); got != "44400" {
		t.Errorf("spelling underline %s", got)
	}
	if strings.Contains(e.status(), "✖") || strings.Contains(e.status(), "⚠") {
		t.Errorf("spelling must not be counted as an error or warning: %q", e.status())
	}
	e.runViaPalette("problems: show")
	e.mustHave("abc", "Unknown word: teh")
}
