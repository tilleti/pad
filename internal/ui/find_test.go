package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/term/api"
)

const findH = 14 // screen height: status on row 13, the find bar above it

// findEnv is an App on an 80x14 screen with text typed into the scratch.
func findEnv(t *testing.T, text string) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc = api.NewFake(80, findH)
	e.typ(text)
	return e
}

// bar returns the find bar's rows (the find row, then the replace row if shown).
func (e *appEnv) bar(rows int) []string {
	r := e.rows()
	return r[findH-1-rows : findH-1]
}

func (e *appEnv) buf() *buffer.Buffer { return e.ws.ActiveDoc().Buf }

func (e *appEnv) text() string { return string(e.buf().Bytes()) }

// cellOf finds the column of the first occurrence of s on screen row y.
func (e *appEnv) cellOf(y int, s string) int {
	e.t.Helper()
	x := strings.Index(string(e.sc.Lines()[y]), s)
	if x < 0 {
		e.t.Fatalf("%q not on row %d: %q", s, y, e.sc.Lines()[y])
	}
	return len([]rune(string(e.sc.Lines()[y])[:x])) // ASCII rows: bytes are cells
}

func TestFindTypeShowsCountAndHighlights(t *testing.T) {
	e := findEnv(t, "foo bar foo\nbaz foo")
	e.send(ctrlKey("f"))
	e.typ("foo")
	row := e.bar(1)[0]
	if !strings.Contains(row, "Find: foo") || !strings.Contains(row, "1 of 3") {
		t.Fatalf("find row %q", row)
	}
	// Text starts on screen row 2. The first match is current, the rest plain matches.
	if got := e.sc.StyleAt(0, 2); got != api.StyleMatchCurrent {
		t.Errorf("current match style %v", got)
	}
	if got := e.sc.StyleAt(8, 2); got != api.StyleMatch {
		t.Errorf("second match style %v", got)
	}
	if got := e.sc.StyleAt(4, 3); got != api.StyleMatch {
		t.Errorf("third match style %v", got)
	}
	if got := e.sc.StyleAt(5, 2); got != api.StyleDefault {
		t.Errorf("text between matches has style %v", got)
	}
	// The text area gave up a row to the bar.
	if r := e.rows(); !strings.Contains(r[findH-1], "Ctrl+P") {
		t.Errorf("status row lost: %q", r[findH-1])
	}
}

func TestFindEnterUpCycleAndWrap(t *testing.T) {
	e := findEnv(t, "foo bar foo\nbaz foo")
	e.send(ctrlKey("f"))
	e.typ("foo")
	count := func() string {
		r := e.bar(1)[0]
		i := strings.Index(r, " of ")
		return r[i-1 : i+5]
	}
	steps := []struct {
		k    api.KeyEvent
		want string
	}{
		{key(api.KeyEnter, 0), "2 of 3"},
		{key(api.KeyDown, 0), "3 of 3"},
		{key(api.KeyEnter, 0), "1 of 3"}, // wraps
		{key(api.KeyUp, 0), "3 of 3"},    // wraps backwards
		{key(api.KeyUp, 0), "2 of 3"},
	}
	for i, s := range steps {
		e.send(s.k)
		if got := count(); got != s.want {
			t.Fatalf("step %d: count %q, want %q", i, got, s.want)
		}
	}
	// The second match is selected in the buffer; Esc keeps it.
	e.send(key(api.KeyEsc, 0))
	if e.a.find.bar != nil {
		t.Fatal("bar still open")
	}
	if got := e.buf().SelectedText(); got != "foo" {
		t.Fatalf("selection %q", got)
	}
	if got := e.buf().Cursor().Pos; got != (buffer.Pos{Line: 0, Col: 8}) {
		t.Fatalf("cursor %+v", got)
	}
	if got := e.sc.StyleAt(8, 2); got != api.StyleReverse {
		t.Errorf("after Esc the match is selected (reverse), got %v", got)
	}
	if got := e.sc.StyleAt(0, 2); got != api.StyleDefault {
		t.Errorf("highlights not cleared: %v", got)
	}
}

func TestFindStartsFromCursor(t *testing.T) {
	e := findEnv(t, "foo\nfoo\nfoo")
	e.buf().SetCursor(e.buf().CursorAt(buffer.Pos{Line: 1, Col: 1}))
	e.send(ctrlKey("f"))
	e.typ("foo")
	// Incremental search jumps to the first match at or after the cursor.
	if got := e.buf().Cursor().Pos; got != (buffer.Pos{Line: 2, Col: 0}) {
		t.Fatalf("cursor %+v, want start of the third match", got)
	}
	if !strings.Contains(e.bar(1)[0], "3 of 3") {
		t.Errorf("row %q", e.bar(1)[0])
	}
}

func TestFindToggles(t *testing.T) {
	e := findEnv(t, "Foo foo foobar")
	e.send(ctrlKey("f"))
	e.typ("foo")
	has := func(s string) bool { return strings.Contains(e.bar(1)[0], s) }
	if !has("1 of 3") {
		t.Fatalf("smart case, lowercase query: %q", e.bar(1)[0])
	}
	aa := e.cellOf(findH-2, "Aa")
	if got := e.sc.StyleAt(aa, findH-2); got == api.StyleReverse {
		t.Error("Aa highlighted while off")
	}
	e.send(altKey("c"))
	if !has("1 of 2") || e.a.find.opts.Case != search.Sensitive {
		t.Fatalf("Alt+C: %q", e.bar(1)[0])
	}
	if got := e.sc.StyleAt(aa, findH-2); got != api.StyleReverse {
		t.Errorf("Aa not highlighted when on: %v", got)
	}
	e.send(altKey("c"))
	// The search restarts from the selected match (the second one), so the
	// count stays at 2.
	if !has("2 of 3") || e.a.find.opts.Case != search.Smart {
		t.Fatalf("Alt+C again: %q", e.bar(1)[0])
	}
	e.send(altKey("w"))
	if !has("of 2") || !e.a.find.opts.WholeWord {
		t.Fatalf("Alt+W: %q", e.bar(1)[0])
	}
	e.send(altKey("w"), altKey("r"))
	e.send(key(api.KeyHome, 0))
	e.typ("o+") // the query is now "o+foo": no match
	if !has("No results") || !e.a.find.opts.Regex {
		t.Fatalf("Alt+R: %q", e.bar(1)[0])
	}
}

func TestFindTogglesFromPalette(t *testing.T) {
	e := findEnv(t, "Foo foo foobar")
	e.send(ctrlKey("f"))
	e.typ("foo")
	run := func(title string) {
		e.send(ctrlKey("p"))
		e.typ(">" + title)
		e.send(key(api.KeyEnter, 0))
	}
	run("Toggle Case Sensitive")
	if e.a.find.opts.Case != search.Sensitive || !strings.Contains(e.bar(1)[0], "1 of 2") {
		t.Fatalf("case: %q", e.bar(1)[0])
	}
	run("Toggle Whole Word")
	if !e.a.find.opts.WholeWord || !strings.Contains(e.bar(1)[0], "1 of 1") {
		t.Fatalf("word: %q", e.bar(1)[0])
	}
	run("Toggle Regex")
	if !e.a.find.opts.Regex {
		t.Fatal("regex not on")
	}
	if e.a.find.bar == nil {
		t.Fatal("the palette closed the bar")
	}
	// Find Next / Previous from the palette with the bar open.
	e.send(altKey("w"), altKey("r"), altKey("c")) // back to defaults: 3 matches
	before := e.buf().Cursor().Pos
	run("Find Next")
	if e.buf().Cursor().Pos == before {
		t.Fatalf("Find Next did not move: %q", e.bar(1)[0])
	}
	run("Find Previous")
	if e.buf().Cursor().Pos != before {
		t.Fatalf("Find Previous did not come back: %+v", e.buf().Cursor().Pos)
	}
}

func TestFindNextPreviousWithBarClosed(t *testing.T) {
	e := findEnv(t, "x foo\nfoo x\nfoo")
	e.send(ctrlKey("f"))
	e.typ("foo")
	e.send(key(api.KeyEsc, 0)) // first match selected
	e.a.RunCommand("search.next")
	if got := e.buf().Cursor().Pos; got != (buffer.Pos{Line: 1, Col: 0}) {
		t.Fatalf("next: cursor %+v", got)
	}
	if e.a.WS.Status != "2 of 3" {
		t.Errorf("status %q", e.a.WS.Status)
	}
	e.a.RunCommand("search.prev")
	if got := e.buf().Cursor().Pos; got != (buffer.Pos{Line: 0, Col: 2}) {
		t.Fatalf("prev: cursor %+v", got)
	}
}

func TestFindInvalidRegex(t *testing.T) {
	e := findEnv(t, "(foo)")
	e.send(ctrlKey("f"), altKey("r"))
	e.typ("(foo")
	row := e.bar(1)[0]
	if !strings.Contains(row, "missing closing") || strings.Contains(row, " of ") {
		t.Fatalf("row %q", row)
	}
	for x := 0; x < 10; x++ {
		if got := e.sc.StyleAt(x, 2); got == api.StyleMatch || got == api.StyleMatchCurrent {
			t.Fatalf("invalid regex highlighted cell %d", x)
		}
	}
	e.typ(")") // now valid: group "foo" matches inside the parentheses
	if !strings.Contains(e.bar(1)[0], "1 of 1") {
		t.Fatalf("row %q", e.bar(1)[0])
	}
}

func TestFindPrefillFromSelection(t *testing.T) {
	e := findEnv(t, "hello world hello")
	e.buf().SetCursor(buffer.Cursor{Pos: buffer.Pos{Col: 11}, Anchor: buffer.Pos{Col: 6}, HasSel: true})
	e.send(ctrlKey("f"))
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "world" {
		t.Fatalf("query %q", got)
	}
	if !strings.Contains(e.bar(1)[0], "1 of 1") {
		t.Errorf("row %q", e.bar(1)[0])
	}
	// Opening again only focuses the find field: the query is untouched.
	e.send(ctrlKey("f"))
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "world" {
		t.Fatalf("query after second Ctrl+F %q", got)
	}
	// After Esc, Ctrl+F reopens with the last query selected: typing replaces it.
	e.send(key(api.KeyEsc, 0))
	e.buf().SetCursor(e.buf().CursorAt(buffer.Pos{}))
	e.send(ctrlKey("f"))
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "world" {
		t.Fatalf("reopened query %q", got)
	}
	e.typ("hel")
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "hel" {
		t.Fatalf("typing over the selected query gave %q", got)
	}
}

func TestFindMultiLineSelectionKeepsLastQuery(t *testing.T) {
	e := findEnv(t, "ab\ncd")
	e.send(ctrlKey("f"))
	e.typ("cd")
	e.send(key(api.KeyEsc, 0))
	e.send(ctrlKey("a")) // select all: spans lines
	e.send(ctrlKey("f"))
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "cd" {
		t.Fatalf("query %q", got)
	}
}

func TestFindFieldEditsLikePrompt(t *testing.T) {
	e := findEnv(t, "abcd")
	e.send(ctrlKey("f"))
	e.typ("abd")
	e.send(key(api.KeyLeft, 0))
	e.typ("c")
	if got := string(e.a.find.bar.fields[fieldFind].text); got != "abcd" {
		t.Fatalf("query %q", got)
	}
	if !strings.Contains(e.bar(1)[0], "1 of 1") {
		t.Errorf("row %q", e.bar(1)[0])
	}
	x, y, shown := e.sc.Cursor()
	if !shown || y != findH-2 || x != e.cellOf(findH-2, "abcd")+3 {
		t.Errorf("cursor at %d,%d shown %v", x, y, shown)
	}
}

func TestReplaceOneThenAllThenUndo(t *testing.T) {
	e := findEnv(t, "a1 a2 a3")
	e.send(ctrlKey("r"))
	e.typ("a")
	bar := e.bar(2)
	if !strings.Contains(bar[0], "Find:") || !strings.Contains(bar[1], "Replace:") {
		t.Fatalf("bar %q", bar)
	}
	e.send(key(api.KeyTab, 0))
	e.typ("b")
	e.send(key(api.KeyEnter, 0)) // replaces the first match, moves to the second
	if got := e.text(); got != "b1 a2 a3" {
		t.Fatalf("after Enter: %q", got)
	}
	if !strings.Contains(e.bar(2)[0], "1 of 2") {
		t.Errorf("count %q", e.bar(2)[0])
	}
	if got := e.buf().SelectedText(); got != "a" || e.buf().Cursor().Pos != (buffer.Pos{Col: 3}) {
		t.Errorf("selection %q at %+v", got, e.buf().Cursor().Pos)
	}
	e.send(altKey("a")) // replace the rest, one step
	if got := e.text(); got != "b1 b2 b3" {
		t.Fatalf("after Alt+A: %q", got)
	}
	if e.a.WS.Status != "Replaced 2" {
		t.Errorf("status %q", e.a.WS.Status)
	}
	e.send(ctrlKey("z"))
	if got := e.text(); got != "b1 a2 a3" {
		t.Fatalf("undo of Replace All: %q", got)
	}
	if e.a.find.bar == nil || !strings.Contains(e.bar(2)[0], "of 2") {
		t.Errorf("matches not recomputed after undo: %q", e.bar(2)[0])
	}
	e.send(ctrlKey("z"))
	if got := e.text(); got != "a1 a2 a3" {
		t.Fatalf("undo of single replace: %q", got)
	}
}

func TestReplaceAllCommandAndClosedBar(t *testing.T) {
	e := findEnv(t, "x x")
	e.a.RunCommand("search.replace-all") // bar closed: opens the replace field
	if e.a.find.bar == nil || !e.a.find.bar.showRepl {
		t.Fatal("Replace All did not open the replace bar")
	}
	e.typ("x")
	e.send(key(api.KeyTab, 0))
	e.typ("yy")
	e.a.RunCommand("search.replace-all")
	if got := e.text(); got != "yy yy" {
		t.Fatalf("text %q", got)
	}
}

func TestReplaceDoesNotRescanItsOwnOutput(t *testing.T) {
	e := findEnv(t, "a a")
	e.send(ctrlKey("r"))
	e.typ("a")
	e.send(key(api.KeyTab, 0))
	e.typ("aa")
	e.send(key(api.KeyEnter, 0), key(api.KeyEnter, 0))
	if got := e.text(); got != "aa aa" {
		t.Fatalf("text %q", got)
	}
}

func TestReplaceRegexGroups(t *testing.T) {
	e := findEnv(t, "john smith\nada lovelace")
	e.send(ctrlKey("r"), altKey("r"))
	e.typ(`(\w+) (\w+)`)
	e.send(key(api.KeyTab, 0))
	e.typ("$2 ${1}!")
	e.send(altKey("a"))
	if got := e.text(); got != "smith john!\nlovelace ada!" {
		t.Fatalf("text %q", got)
	}
}

func TestReplaceRefusedOnReadOnlyBuffer(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(file, []byte("a\xffa"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, file)
	e.sc = api.NewFake(80, findH)
	e.send(ctrlKey("r"))
	e.typ("a")
	e.send(key(api.KeyTab, 0))
	e.typ("x")
	e.send(key(api.KeyEnter, 0))
	if !strings.Contains(e.rows()[findH-1], "Read-only: cannot replace") {
		t.Errorf("status %q", e.rows()[findH-1])
	}
	e.send(altKey("a"))
	if !strings.Contains(e.rows()[findH-1], "Read-only: cannot replace") {
		t.Errorf("status after Alt+A %q", e.rows()[findH-1])
	}
	if got := e.text(); got != "a\xffa" {
		t.Fatalf("read-only buffer edited: %q", got)
	}
}

func TestFindHighlightsWithWrap(t *testing.T) {
	e := findEnv(t, "")
	e.sc = api.NewFake(12, findH)
	e.typ("aaaa bbbb cccc dddd eeee")
	if !e.a.active().Wrap {
		t.Skip("scratch does not wrap by default")
	}
	e.send(ctrlKey("f"))
	e.typ("d")
	// Wrapped at 12 columns: "aaaa bbbb " / "cccc dddd " / "eeee"; the d's are on screen row 3.
	for x := 5; x < 9; x++ {
		want := api.StyleMatch
		if x == 5 {
			want = api.StyleMatchCurrent
		}
		if got := e.sc.StyleAt(x, 3); got != want {
			t.Errorf("cell (%d,3) style %v, want %v", x, got, want)
		}
	}
	if got := e.sc.StyleAt(4, 3); got != api.StyleDefault {
		t.Errorf("space before the match has style %v", got)
	}
}

func TestFindHighlightsScrolledTabsAndWide(t *testing.T) {
	e := findEnv(t, "")
	e.sc = api.NewFake(40, findH)
	e.send(ctrlKey("a"))
	e.a.RunCommand("view.wrap") // off: horizontal scroll
	if e.a.active().Wrap {
		e.a.RunCommand("view.wrap")
	}
	e.send(key(api.KeyTab, 0))
	e.typ("日本x日本\n" + strings.Repeat("k", 50) + "日本")
	e.send(ctrlKey("f"))
	e.typ("日本")
	// Line 0: tab (4 cells), then 日本 at cells 4-7 and x at 8, 日本 at 9-12.
	// The cursor starts at the end, so the search wraps to the first match,
	// and the view scrolls left only as far as that match's start.
	sx := e.a.active().scrollX
	if got := e.sc.StyleAt(4-sx, 2); got != api.StyleMatchCurrent {
		t.Errorf("wide match after a tab (scrollX %d): %v", sx, got)
	}
	if got := e.sc.StyleAt(5-sx, 2); got != api.StyleMatchCurrent {
		t.Errorf("second cell of the wide match: %v", got)
	}
	if got := e.sc.StyleAt(9-sx, 2); got != api.StyleMatch {
		t.Errorf("second wide match: %v", got)
	}
	if got := e.sc.StyleAt(8-sx, 2); got != api.StyleDefault {
		t.Errorf("x between matches: %v", got)
	}
	// The match on line 1 starts at cell 50; step to it and the view scrolls.
	e.send(key(api.KeyEnter, 0), key(api.KeyEnter, 0))
	if !strings.Contains(e.bar(1)[0], "3 of 3") {
		t.Fatalf("row %q", e.bar(1)[0])
	}
	if e.a.active().scrollX == 0 {
		t.Fatal("view did not scroll to the match")
	}
	sx = e.a.active().scrollX
	if got := e.sc.StyleAt(50-sx, 3); got != api.StyleMatchCurrent {
		t.Errorf("scrolled match at %d (scrollX %d): %v", 50-sx, sx, got)
	}
}

func TestFindBarClosesOnTabSwitch(t *testing.T) {
	e := findEnv(t, "foo")
	e.send(ctrlKey("f"))
	e.typ("foo")
	e.send(ctrlKey("n")) // forwarded? no: Ctrl+N is not passed on, so use the tab command
	if e.a.find.bar == nil {
		t.Fatal("Ctrl+N closed the bar")
	}
	e.a.RunCommand("tab.new")
	e.send(key(api.KeyRune, 0))
	if e.a.find.bar != nil {
		t.Fatal("bar still open on another tab")
	}
	if e.a.active().reserve != 0 || e.a.active().hl != nil {
		t.Error("find state left on the editor")
	}
}

func TestFindBarSurvivesBufferEditAndRecomputes(t *testing.T) {
	e := findEnv(t, "foo foo")
	e.send(ctrlKey("f"))
	e.typ("foo")
	e.buf().Insert(buffer.Pos{Line: 0, Col: 7}, " foo")
	e.send(api.ResizeEvent{})
	if !strings.Contains(e.bar(1)[0], "of 3") {
		t.Fatalf("row %q", e.bar(1)[0])
	}
}

func TestFindOptionsPersistAcrossTabsAndReopen(t *testing.T) {
	e := findEnv(t, "Foo foo")
	e.send(ctrlKey("f"), altKey("c"))
	e.typ("foo")
	e.send(key(api.KeyEsc, 0))
	e.a.RunCommand("tab.new")
	e.typ("foo Foo")
	e.send(ctrlKey("f"))
	if !strings.Contains(e.bar(1)[0], "foo") || !strings.Contains(e.bar(1)[0], "1 of 1") {
		t.Fatalf("row %q (case sensitive should persist)", e.bar(1)[0])
	}
}

func TestSearchCommandsListedAndKeyed(t *testing.T) {
	for _, id := range []string{
		"search.find", "search.replace", "search.next", "search.prev", "search.replace-all",
		"search.case", "search.word", "search.regex",
	} {
		if _, ok := CommandByID(id); !ok {
			t.Errorf("command %s missing", id)
		}
	}
	if KeyHint("search.find") != "Ctrl+F" || KeyHint("search.replace") != "Ctrl+R" {
		t.Errorf("hints %q %q", KeyHint("search.find"), KeyHint("search.replace"))
	}
}
