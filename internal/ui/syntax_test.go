package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/syntax"
	"github.com/tilleti/pad/internal/term/api"
)

const goSrc = "package main\n\nfunc main() {\n\tx := \"hi\" // note\n\ty := 42\n}\n"

// synEnv opens a file with the given name and text in an App.
func synEnv(t *testing.T, name, text string) *appEnv {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, p)
	e.sc = api.NewFake(120, 14)
	return e
}

// settle draws and applies background results until highlighting is current.
func (e *appEnv) settle() {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		e.a.Draw(e.sc)
		if ed := e.a.active(); ed.synOff || ed.syn.idle(ed.Buf.Version()) {
			return
		}
		select {
		case f := <-e.ws.Results():
			f()
		case <-time.After(2 * time.Millisecond):
		}
		if time.Now().After(deadline) {
			e.t.Fatal("highlighting did not settle")
		}
	}
}

// styleOf returns the style of the first cell of sub on screen row `row`.
func (e *appEnv) styleOf(row int, sub string) api.Style {
	e.t.Helper()
	line := e.rows()[row]
	i := strings.Index(line, sub)
	if i < 0 {
		e.t.Fatalf("row %d = %q has no %q", row, line, sub)
	}
	return e.sc.StyleAt(len([]rune(line[:i])), row)
}

func TestSyntaxGoKeywordColour(t *testing.T) {
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	for _, c := range []struct {
		row  int
		sub  string
		want api.Style
	}{
		{4, "func", api.StyleKeyword},
		{5, "\"hi\"", api.StyleString},
		{5, "// note", api.StyleComment},
		{6, "42", api.StyleNumber},
		{5, "x", api.StyleDefault},
	} {
		if got := e.styleOf(c.row, c.sub); got != c.want {
			t.Errorf("%q: style %v, want %v", c.sub, got, c.want)
		}
	}
}

func TestSyntaxWithWrapOnAndOff(t *testing.T) {
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	for _, wrap := range []bool{false, true} {
		e.a.active().Wrap, e.a.active().wrapToggled = wrap, true
		e.a.Draw(e.sc)
		if got := e.styleOf(4, "func"); got != api.StyleKeyword {
			t.Errorf("wrap=%v: func style %v", wrap, got)
		}
	}
	// A long line wrapped over several rows keeps its colours on every row.
	e = synEnv(t, "b.go", "var s = \""+strings.Repeat("word ", 60)+"\"\n")
	e.sc = api.NewFake(40, 12)
	e.a.active().Wrap, e.a.active().wrapToggled = true, true
	e.settle()
	if got := e.styleOf(2, "var"); got != api.StyleKeyword {
		t.Errorf("first row: %v", got)
	}
	if got := e.styleOf(4, "word"); got != api.StyleString {
		t.Errorf("continuation row: %v", got)
	}
}

func TestSyntaxSelectionAndFindWin(t *testing.T) {
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	e.send(ctrlKey("a")) // select all
	if got := e.styleOf(4, "func"); got != api.StyleReverse {
		t.Errorf("selected keyword: %v, want reverse", got)
	}
	e.send(key(api.KeyLeft, 0)) // collapse the selection
	e.send(ctrlKey("f"))
	e.typ("func")
	if got := e.styleOf(4, "func"); got != api.StyleMatch && got != api.StyleMatchCurrent {
		t.Errorf("find match over a keyword: %v", got)
	}
}

func TestSyntaxPlainAfterFirstEditedLine(t *testing.T) {
	old := synDebounce
	synDebounce = time.Hour // no new result arrives during the test
	t.Cleanup(func() { synDebounce = old })
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	e.send(ctrlKey("a"), key(api.KeyLeft, 0)) // cursor to the start
	e.send(key(api.KeyDown, 0), key(api.KeyDown, 0), key(api.KeyDown, 0))
	e.typ("// ") // an edit on line 3: "\tx := ..."
	// Line 2 ("func main") is before the edit: still highlighted. Line 3
	// onwards is plain until a new result arrives.
	if got := e.styleOf(4, "func"); got != api.StyleKeyword {
		t.Errorf("line before the edit: %v", got)
	}
	for _, c := range []struct {
		row int
		sub string
	}{{5, "\"hi\""}, {6, "42"}} {
		if got := e.styleOf(c.row, c.sub); got != api.StyleDefault {
			t.Errorf("%q after the edit: %v, want plain", c.sub, got)
		}
	}
}

func TestSyntaxStaleResultIgnored(t *testing.T) {
	old := synDebounce
	synDebounce = 0
	t.Cleanup(func() { synDebounce = old })
	e := synEnv(t, "a.go", goSrc)
	ed := e.a.active()
	e.a.Draw(e.sc)       // starts the timer
	(<-e.ws.Results())() // fire: the worker starts, tagged with this version and language
	ed.synOff = true
	e.a.Draw(e.sc)       // the toggle drops work in flight
	(<-e.ws.Results())() // the worker's result arrives
	if ed.syn.res != nil {
		t.Error("a result from before the toggle was applied")
	}
	ed.synOff = false
	e.settle()
	if got := e.styleOf(4, "func"); got != api.StyleKeyword {
		t.Errorf("after turning highlighting back on: %v", got)
	}
}

func TestSyntaxForLineStopsAtCut(t *testing.T) {
	s := &synState{}
	s.res = &syntax.Result{Version: 1, Spans: [][]syntax.Span{{{Start: 0, End: 2, Class: syntax.Keyword}}, {{Start: 0, End: 2, Class: syntax.Keyword}}}}
	s.cut = 1
	if len(s.forLine(0).sp) != 1 || len(s.forLine(1).sp) != 0 {
		t.Error("forLine must stop at the first edited line")
	}
	if len((*synState)(nil).forLine(0).sp) != 0 {
		t.Error("nil state must have no spans")
	}
}

func TestSyntaxToggle(t *testing.T) {
	e := synEnv(t, "a.go", goSrc)
	e.settle()
	e.send(ctrlKey("p"))
	e.typ(">toggle syntax")
	e.send(key(api.KeyEnter, 0))
	if got := e.styleOf(4, "func"); got != api.StyleDefault {
		t.Errorf("after toggling off: %v", got)
	}
	e.send(ctrlKey("p"))
	e.typ(">toggle syntax")
	e.send(key(api.KeyEnter, 0))
	e.settle()
	if got := e.styleOf(4, "func"); got != api.StyleKeyword {
		t.Errorf("after toggling on: %v", got)
	}
	found := false
	for _, cat := range buildMenu(Commands(), quietCommand, KeyHint) {
		for _, it := range cat.Items {
			found = found || it.ID == "view.syntax"
		}
	}
	if !found {
		t.Error("the View menu has no syntax toggle")
	}
}

func TestSyntaxSetLanguageOnScratch(t *testing.T) {
	e := newAppEnv(t)
	e.sc = api.NewFake(120, 14)
	e.typ("func main() {}")
	e.settle()
	if got := e.styleOf(2, "func"); got != api.StyleDefault {
		t.Errorf("plain scratch: %v", got)
	}
	e.ws.SetLanguage(e.ws.ActiveDoc(), ".go")
	e.settle()
	if got := e.styleOf(2, "func"); got != api.StyleKeyword {
		t.Errorf("after Set Language .go: %v", got)
	}
}

func TestSyntaxLongLineStaysPlain(t *testing.T) {
	e := synEnv(t, "a.go", "func a() {}\nvar s = \""+strings.Repeat("x", syntax.MaxLine+10)+"\"\nfunc b() {}\n")
	e.settle()
	if got := e.styleOf(2, "func"); got != api.StyleKeyword {
		t.Errorf("line 0: %v", got)
	}
	if got := e.styleOf(3, "var"); got != api.StyleDefault {
		t.Errorf("long line: %v", got)
	}
	if got := e.styleOf(4, "func"); got != api.StyleKeyword {
		t.Errorf("line after the long one: %v", got)
	}
}

// TestSyntaxTypingIsFast: typing in a 10 000-line Go file with highlighting on
// draws a frame in under 16 ms per key (D-67: twice that on CI).
func TestSyntaxTypingIsFast(t *testing.T) {
	perfOnly(t)
	if raceEnabled {
		t.Skip("timing test; the race detector makes it meaningless")
	}
	src := strings.Join(goLines(10_000), "\n") + "\n"
	e := synEnv(t, "big.go", src)
	e.settle()
	if got := e.styleOf(3, "package"); got != api.StyleKeyword {
		t.Fatalf("not highlighted before typing: %v", got)
	}
	for i := 0; i < 5; i++ {
		e.a.HandleEvent(key(api.KeyDown, 0))
	}
	const n = 60
	var worst, total time.Duration
	for i := 0; i < n; i++ {
		start := time.Now()
		e.a.HandleEvent(api.KeyEvent{Key: api.KeyRune, Text: "z"})
		e.a.Draw(e.sc)
		d := time.Since(start)
		total += d
		worst = max(worst, d)
		select { // results arrive as they would in the event loop
		case f := <-e.ws.Results():
			f()
		default:
		}
		time.Sleep(3 * time.Millisecond) // typing speed: workers get to run
	}
	avg := total / n
	t.Logf("key to frame in a 10 000-line Go file: avg %v, worst %v", avg, worst)
	if limit := perfLimit(16 * time.Millisecond); avg > limit {
		t.Errorf("average %v, limit %v", avg, limit)
	}
}

// goLines returns n lines of varied Go source.
func goLines(n int) []string {
	blk := []string{
		"// Package demo is a demo.",
		"package demo",
		"",
		"type T struct{ a, b int }",
		"",
		"func (t *T) Sum(xs []int) (s int) {",
		"\tfor _, x := range xs {",
		"\t\tif x > 0x10 && t.a != 3 {",
		"\t\t\ts += x * 2 // add",
		"\t\t}",
		"\t}",
		"\treturn s",
		"}",
		"",
	}
	out := make([]string, 0, n)
	for len(out) < n {
		out = append(out, blk...)
	}
	return out[:n]
}
