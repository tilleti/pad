package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

func (e *appEnv) screenText() string { return strings.Join(e.rows(), "\n") }

func TestCtrlPGoesToTabByTitle(t *testing.T) {
	e := newAppEnv(t)
	e.typ("alpha")
	e.send(ctrlKey("n"))
	e.typ("beta")
	e.send(ctrlKey("p"))
	if e.a.pal == nil {
		t.Fatal("palette did not open")
	}
	e.typ("alp")
	e.send(key(api.KeyEnter, 0))
	if e.a.pal != nil {
		t.Error("palette still open")
	}
	if got := e.ws.ActiveDoc().Title(); got != "alpha" {
		t.Errorf("active tab = %q, want alpha", got)
	}
}

func TestPaletteCommandModeRunsCommand(t *testing.T) {
	e := newAppEnv(t)
	n := len(e.ws.Docs())
	e.send(ctrlKey("p"))
	e.typ(">new")
	e.send(key(api.KeyEnter, 0))
	if e.a.pal != nil {
		t.Error("palette still open")
	}
	if got := len(e.ws.Docs()); got != n+1 {
		t.Errorf("tabs = %d, want %d", got, n+1)
	}
}

func TestPaletteEscHasNoSideEffects(t *testing.T) {
	e := newAppEnv(t)
	e.typ("hello")
	n := len(e.ws.Docs())
	e.send(ctrlKey("p"))
	e.typ(">new")
	e.send(key(api.KeyEsc, 0))
	if e.a.pal != nil {
		t.Error("palette still open")
	}
	if len(e.ws.Docs()) != n || e.a.active().Buf.Line(0) != "hello" {
		t.Error("Esc changed something")
	}
}

func TestF1OpensCommandMode(t *testing.T) {
	e := newAppEnv(t)
	e.send(key(api.KeyF1, 0))
	if e.a.pal == nil || e.a.pal.Query() != ">" || !e.a.pal.CommandMode() {
		t.Fatalf("F1 palette = %+v", e.a.pal)
	}
}

func TestPaletteSwallowsKeysAndPastes(t *testing.T) {
	e := newAppEnv(t)
	e.send(ctrlKey("p"))
	e.typ("xyz")
	e.send(api.PasteEvent{Text: "pasted"})
	if got := e.a.pal.Query(); got != "xyzpasted" {
		t.Errorf("query = %q", got)
	}
	if e.a.active().Buf.Line(0) != "" {
		t.Error("editor received input")
	}
}

// Invariant 6 guard: every registered command is reachable from the
// palette. Quiet ones are left out of the full list (D-48) but come first
// when their title is typed.
func TestPaletteReachesEveryCommand(t *testing.T) {
	e := newAppEnv(t)
	e.send(key(api.KeyF1, 0))
	listed := map[string]bool{}
	for _, it := range e.a.pal.Results() {
		listed[it.ID] = true
	}
	titles := map[string]string{}
	for _, c := range Commands() {
		if strings.TrimSpace(c.Title) == "" {
			t.Errorf("command %s has no title", c.ID)
		}
		if prev, dup := titles[c.Title]; dup {
			t.Errorf("title %q used by %s and %s", c.Title, prev, c.ID)
		}
		titles[c.Title] = c.ID
		if listed[c.ID] == quietCommand(c.ID) {
			t.Errorf("command %s: listed %v, quiet %v", c.ID, listed[c.ID], quietCommand(c.ID))
		}
		e.a.pal.Reset(">" + c.Title)
		if r := e.a.pal.Results(); len(r) == 0 || r[0].ID != c.ID {
			t.Errorf("typing %q does not put %s first", c.Title, c.ID)
		}
	}
	// A guard against a crowded list (D-59): Phase 3 adds pane, history, reload
	// and toggle commands, so the cap moved from 60 to 80.
	if len(listed) < 20 || len(listed) > 80 {
		t.Errorf("full list has %d commands", len(listed))
	}
}

func TestPaletteListsRecentFirst(t *testing.T) {
	e := newAppEnv(t)
	run := func(title string) {
		e.send(key(api.KeyF1, 0))
		e.a.pal.Reset(">" + title)
		e.send(key(api.KeyEnter, 0))
	}
	run("Select: All")
	run("Cursor: Document End") // quiet, but run from here: listed while recent
	e.send(key(api.KeyF1, 0))
	r := e.a.pal.Results()
	if len(r) < 3 || r[0].ID != "cursor.doc-end" || r[1].ID != "select.all" {
		t.Fatalf("first results %v", r[:3])
	}
	// The rest is sorted by title, so categories group together.
	for i := 3; i < len(r); i++ {
		if r[i-1].Title > r[i].Title {
			t.Fatalf("not sorted: %q before %q", r[i-1].Title, r[i].Title)
		}
	}
}

func TestKeyHints(t *testing.T) {
	for id, want := range map[string]string{
		"tab.new": "Ctrl+N", "tab.goto-3": "Alt+3", "palette.commands": "F1",
		"select.left": "Shift+Left", "edit.copy": "Ctrl+C", "tab.next": "", "select.line": "",
	} {
		if got := KeyHint(id); got != want {
			t.Errorf("KeyHint(%s) = %q, want %q", id, got, want)
		}
	}
	e := newAppEnv(t)
	e.send(key(api.KeyF1, 0))
	e.typ("go to tab 3")
	if r := e.a.pal.Results(); len(r) == 0 || r[0].Hint != "Alt+3" {
		t.Errorf("results = %+v", r)
	}
}

// fakeClip is an in-memory Clipboard.
type fakeClip struct {
	text    string
	notice  string
	pasteEr error
}

func (f *fakeClip) Copy(s string) (string, error) {
	f.text = s
	n := f.notice
	f.notice = ""
	return n, nil
}
func (f *fakeClip) Paste() (string, error) { return f.text, f.pasteEr }

func clipEnv(t *testing.T) (*appEnv, *fakeClip) {
	e := newAppEnv(t)
	c := &fakeClip{}
	e.a.SetClipboard(c)
	return e, c
}

func TestCopySelectionAndLine(t *testing.T) {
	e, c := clipEnv(t)
	e.typ("one\ntwo")
	e.send(ctrlKey("c")) // no selection: current line (last, no break)
	if c.text != "two" {
		t.Errorf("line copy = %q", c.text)
	}
	e.send(key(api.KeyUp, 0), ctrlKey("c"))
	if c.text != "one\n" {
		t.Errorf("line copy = %q", c.text)
	}
	e.send(ctrlKey("a"), ctrlKey("c"))
	if c.text != "one\ntwo" {
		t.Errorf("selection copy = %q", c.text)
	}
	if e.a.active().Buf.Line(0) != "one" {
		t.Error("copy changed the text")
	}
}

func TestCutIsOneUndoStep(t *testing.T) {
	e, c := clipEnv(t)
	e.typ("one\ntwo\nthree")
	e.send(key(api.KeyUp, 0), ctrlKey("x")) // no selection: cuts "two\n"
	b := e.a.active().Buf
	if c.text != "two\n" || b.Line(0) != "one" || b.Line(1) != "three" || b.LineCount() != 2 {
		t.Fatalf("after cut: clip %q, lines %d", c.text, b.LineCount())
	}
	e.send(ctrlKey("z"))
	if b.LineCount() != 3 || b.Line(1) != "two" {
		t.Errorf("undo did not restore: %d lines", b.LineCount())
	}
	e.send(ctrlKey("a"), ctrlKey("x"))
	if c.text != "one\ntwo\nthree" || b.LineCount() != 1 || b.Line(0) != "" {
		t.Errorf("select-all cut: %q", c.text)
	}
	e.send(ctrlKey("z"))
	if b.LineCount() != 3 {
		t.Error("undo after select-all cut failed")
	}
}

func TestPasteCommandIsOneUndoStep(t *testing.T) {
	e, c := clipEnv(t)
	c.text = "a b\r\nc d"
	e.typ("x")
	e.send(ctrlKey("v"))
	b := e.a.active().Buf
	if b.LineCount() != 2 || b.Line(0) != "xa b" || b.Line(1) != "c d" {
		t.Fatalf("pasted: %q %q", b.Line(0), b.Line(1))
	}
	e.send(ctrlKey("z"))
	if b.LineCount() != 1 || b.Line(0) != "x" {
		t.Errorf("undo left %d lines, %q", b.LineCount(), b.Line(0))
	}
}

func TestPasteErrorAndTerminalPaste(t *testing.T) {
	e, c := clipEnv(t)
	c.pasteEr = errors.New("boom")
	e.send(ctrlKey("v"))
	if !strings.Contains(e.screenText(), "Cannot paste: boom") {
		t.Errorf("no error shown:\n%s", e.screenText())
	}
	e.send(api.PasteEvent{Text: "term"})
	if e.a.active().Buf.Line(0) != "term" {
		t.Error("terminal paste broke")
	}
}

func TestCopyNoticeShownOnce(t *testing.T) {
	e, c := clipEnv(t)
	c.notice = "NOTICE-X"
	e.typ("hi")
	e.send(ctrlKey("c"))
	if !strings.Contains(e.screenText(), "NOTICE-X") {
		t.Errorf("notice not shown:\n%s", e.screenText())
	}
	e.send(ctrlKey("c"))
	if strings.Contains(e.screenText(), "NOTICE-X") {
		t.Error("notice shown twice")
	}
}

func TestClipboardCommandsViaPalette(t *testing.T) {
	e, c := clipEnv(t)
	e.typ("hi")
	e.send(key(api.KeyF1, 0))
	e.typ("edit: copy")
	e.send(key(api.KeyEnter, 0))
	if c.text != "hi" {
		t.Errorf("palette copy = %q", c.text)
	}
}

func TestSetLanguageCommandViaPalette(t *testing.T) {
	e := newAppEnv(t)
	e.typ("hello")
	e.clock.Advance(app.AutosaveDelay)
	e.ws.Settle()
	e.send(ctrlKey("p"))
	e.typ(">set lang")
	e.send(key(api.KeyEnter, 0))
	if e.a.prompt == nil || string(e.a.prompt.text) != "txt" {
		t.Fatalf("prompt = %+v", e.a.prompt)
	}
	for i := 0; i < 3; i++ {
		e.send(key(api.KeyBackspace, 0))
	}
	e.typ(".md")
	e.send(key(api.KeyEnter, 0))
	if e.ws.Status != "Language set: .md" || e.ws.ActiveDoc().Ext != ".md" {
		t.Errorf("status %q ext %q", e.ws.Status, e.ws.ActiveDoc().Ext)
	}
}

func TestRevealPoolFolder(t *testing.T) {
	e := newAppEnv(t)
	var got string
	e.a.RevealFolder = func(dir string) { got = dir }
	e.a.RunCommand("app.reveal-pool")
	want := e.ws.Pool().Root()
	if got != want || e.ws.Status != "Pool: "+want {
		t.Errorf("launched %q, status %q, want %q", got, e.ws.Status, want)
	}
}

func TestLanguageAndRevealCommandsListed(t *testing.T) {
	for id, title := range map[string]string{
		"scratch.set-language": "Scratch: Set Language…",
		"app.reveal-pool":      "PAD: Reveal Pool Folder",
	} {
		c, ok := CommandByID(id)
		if !ok || c.Title != title {
			t.Errorf("%s: %+v", id, c)
		}
	}
}
