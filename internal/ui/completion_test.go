package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/lsp/lsptest"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// The fake server answers completion with this list whatever the position;
// PAD filters it as the word is typed.
const cmpItems = `[
 {"label":"Println","kind":3,"detail":"func(a ...any)","sortText":"1"},
 {"label":"Printf","kind":3,"detail":"func(format string, a ...any)","sortText":"2"},
 {"label":"Print","kind":3,"sortText":"3"},
 {"label":"Sprint","kind":3,"sortText":"4"},
 {"label":"Pi","kind":21,"detail":"const","sortText":"5"}]`

func cmpList(incomplete bool, items string) json.RawMessage {
	return json.RawMessage(fmt.Sprintf(`{"isIncomplete":%v,"items":%s}`, incomplete, items))
}

// cmpEnv is an App on a Go file in a project, attached to a fake gopls.
type cmpEnv struct {
	*appEnv
	path string
}

// newCmpEnv starts the app with the fake server (scripted by cfg), the extra
// settings text, and a file whose text is content, opened with the cursor at
// its end.
func newCmpEnv(t *testing.T, cfg lsptest.Config, extra, content string) *cmpEnv {
	t.Helper()
	root := t.TempDir()
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	toml := fmt.Sprintf("[lsp.go]\ncommand = ['%s']\nenv = { PAD_FAKE_LSP = '1', PAD_FAKE_LSP_CONFIG = '%s' }\n\n%s", os.Args[0], b, extra)
	cfgPath := filepath.Join(root, "settings.toml")
	proj := filepath.Join(root, "proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	for p, s := range map[string]string{cfgPath: toml, filepath.Join(proj, "go.mod"): "module x\n", filepath.Join(proj, "a.go"): content} {
		if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l := config.NewLoader(cfgPath, "/home/me")
	l.Reload(true)
	e := &appEnv{t: t, root: root, clock: app.NewFakeClock(), sc: api.NewFake(100, 24)}
	ws, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		Clock: e.clock, Settings: l,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.ws = ws
	e.a = NewApp(ws)
	e.a.cwd = root
	t.Cleanup(func() { ws.Shutdown() })
	ws.StartLSP()
	c := &cmpEnv{appEnv: e, path: filepath.Join(proj, "a.go")}
	d, err := ws.OpenFile(c.path)
	if err != nil {
		t.Fatal(err)
	}
	c.until("the server to attach", func() bool { _, ok := ws.LSPAttached(d); return ok })
	c.send(key(api.KeyEnd, ctrl))
	return c
}

// until runs the event loop's work (Tick, results) until cond holds.
func (c *cmpEnv) until(what string, cond func() bool) {
	c.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		c.a.Tick()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			c.t.Fatalf("timed out waiting for %s; q=%+v cmp=%v screen:\n%s", what, c.a.cmpq, c.a.cmp != nil, strings.Join(c.rows(), "\n"))
		}
		select {
		case f := <-c.ws.Results():
			f()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// popup lets the 50 ms pause pass and waits for the popup to open.
func (c *cmpEnv) popup() {
	c.t.Helper()
	c.clock.Advance(completionDelay)
	c.until("the completion popup", func() bool { return c.a.cmp != nil })
	c.send(api.ResizeEvent{})
}

// idle lets the pause pass and checks nothing opens or is asked.
func (c *cmpEnv) idle() {
	c.t.Helper()
	c.clock.Advance(completionDelay)
	c.a.Tick()
	deadline := time.Now().Add(150 * time.Millisecond)
	for time.Now().Before(deadline) {
		select {
		case f := <-c.ws.Results():
			f()
		case <-time.After(10 * time.Millisecond):
		}
		c.a.Tick()
	}
	c.send(api.ResizeEvent{})
	if c.a.cmp != nil || c.a.cmpq.on || c.a.cmpq.inflight {
		c.t.Fatalf("a completion was asked for or opened:\n%s", strings.Join(c.rows(), "\n"))
	}
}

func (c *cmpEnv) labels() []string {
	var out []string
	if cm := c.a.cmp; cm != nil {
		for _, r := range cm.rows {
			out = append(out, cm.items[r.idx].Label)
		}
	}
	return out
}

func (c *cmpEnv) docText() string { return string(c.ws.ActiveDoc().Buf.Bytes()) }

func goCfg(incomplete bool) lsptest.Config {
	return lsptest.Config{Responses: map[string]json.RawMessage{"textDocument/completion": cmpList(incomplete, cmpItems)}}
}

func oneItemCfg(item string) lsptest.Config {
	return lsptest.Config{Responses: map[string]json.RawMessage{"textDocument/completion": cmpList(false, "["+item+"]")}}
}

const goBase = "package x\n\n"

func TestCompletionAutoPopupAfterTwoCharacters(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("P")
	c.idle() // one character is not enough
	c.typ("r")
	c.popup()
	if got := strings.Join(c.labels(), " "); got != "Println Printf Print Sprint" {
		t.Errorf("rows %q", got)
	}
	// Label, kind letter and the dimmed detail are on screen.
	y := c.rowIndex("Printf")
	row := c.rows()[y]
	if !strings.Contains(row, " f func(format") {
		t.Errorf("row %q", row)
	}
	if st := c.sc.StyleAt(len([]rune(row[:strings.Index(row, "func(f")])), y); st != api.StyleDim {
		t.Errorf("detail style %v, want dim", st)
	}
}

func TestCompletionKindLetterOnScreen(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.")
	c.popup()
	if row := c.rows()[c.rowIndex("Pi ")]; !strings.Contains(row, " c ") {
		t.Errorf("Pi should show the constant mark: %q", row)
	}
}

func TestCompletionAutoPopupAfterTriggerCharacter(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.")
	c.popup()
	if got := c.labels(); len(got) != 5 || got[0] != "Println" || got[4] != "Pi" {
		t.Errorf("with an empty word every item shows, in server order: %v", got)
	}
}

func TestCompletionAutoOffOnlyByCommand(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "[completion]\nauto = false\n", goBase)
	c.typ("fmt.Pr")
	c.idle()
	c.runViaPalette("code: complete")
	c.until("the popup", func() bool { return c.a.cmp != nil })
	c.send(api.ResizeEvent{})
	if got := c.labels(); len(got) != 4 || got[0] != "Println" {
		t.Errorf("rows %v", got)
	}
}

func TestCompletionCommandWithEmptyWordStaysOpen(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("x ")
	c.runViaPalette("code: complete")
	c.until("the popup", func() bool { return c.a.cmp != nil })
	if len(c.labels()) != 5 {
		t.Errorf("rows %v", c.labels())
	}
	// A popup asked for by hand stays open when the word is empty again.
	c.typ("P")
	c.send(key(api.KeyBackspace, 0))
	if c.a.cmp == nil {
		t.Error("a popup asked for by hand closed on an empty word")
	}
}

func TestCompletionFiltersWhileTyping(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pr")
	c.popup()
	c.typ("in")
	if got := strings.Join(c.labels(), " "); got != "Println Printf Print Sprint" {
		t.Errorf("after 'in': %q", got)
	}
	c.typ("tl")
	if got := strings.Join(c.labels(), " "); got != "Println" {
		t.Errorf("after 'tl': %q", got)
	}
	if c.screenHas("Printf") {
		t.Error("filtered row still on screen")
	}
}

func TestCompletionTabAccepts(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(key(api.KeyDown, 0)) // Printf
	c.send(key(api.KeyTab, 0))
	if got := c.docText(); got != goBase+"fmt.Printf" {
		t.Errorf("text %q", got)
	}
	if c.a.cmp != nil || c.cursor().Pos.Col != 10 {
		t.Errorf("popup %v cursor %v", c.a.cmp != nil, c.cursor().Pos)
	}
	// Accepting is one undo step back to what was typed.
	c.send(ctrlKey("z"))
	if got := c.docText(); got != goBase+"fmt.Pri" {
		t.Errorf("after undo %q", got)
	}
}

func TestCompletionAcceptedWordDoesNotReopen(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(key(api.KeyTab, 0))
	c.typ("x")
	c.idle()
}

func TestCompletionEnterAccepts(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(key(api.KeyEnter, 0))
	if got := c.docText(); got != goBase+"fmt.Println" {
		t.Errorf("text %q (Enter must accept, not break the line)", got)
	}
}

func TestCompletionEscClosesOnly(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(key(api.KeyEsc, 0))
	if c.a.cmp != nil || c.docText() != goBase+"fmt.Pri" {
		t.Errorf("popup %v text %q", c.a.cmp != nil, c.docText())
	}
	c.typ("n") // the same word: muted
	c.idle()
	c.typ(" Pr") // a new word asks again
	c.popup()
}

func TestCompletionNonWordCharacterClosesAndTypes(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.typ("(")
	if c.a.cmp != nil || c.docText() != goBase+"fmt.Pri(" {
		t.Errorf("popup %v text %q", c.a.cmp != nil, c.docText())
	}
	c.idle()
}

func TestCompletionBackspaceKeepsOpenAndRefilters(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Prin")
	c.popup()
	c.typ("tl")
	if got := strings.Join(c.labels(), " "); got != "Println" {
		t.Fatalf("rows %q", got)
	}
	c.send(key(api.KeyBackspace, 0))
	if c.a.cmp == nil || len(c.labels()) < 3 {
		t.Errorf("popup should stay open and widen: %v", c.labels())
	}
	for i := 0; i < 5; i++ {
		c.send(key(api.KeyBackspace, 0))
	}
	if c.a.cmp != nil {
		t.Error("the popup should close when the word is empty")
	}
}

func TestCompletionCursorKeysCloseAndMove(t *testing.T) {
	for _, k := range []api.Key{api.KeyLeft, api.KeyHome} {
		c := newCmpEnv(t, goCfg(false), "", goBase)
		c.typ("fmt.Pri")
		c.popup()
		before := c.cursor().Pos
		c.send(key(k, 0))
		if c.a.cmp != nil || c.cursor().Pos == before {
			t.Errorf("key %v: popup %v cursor %v (was %v)", k, c.a.cmp != nil, c.cursor().Pos, before)
		}
	}
}

func TestCompletionUpDownWrap(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.")
	c.popup()
	c.send(key(api.KeyUp, 0))
	if c.a.cmp.sel != 4 {
		t.Errorf("Up from the first row should wrap to the last, sel = %d", c.a.cmp.sel)
	}
	c.send(key(api.KeyDown, 0))
	if c.a.cmp.sel != 0 {
		t.Errorf("Down from the last row should wrap, sel = %d", c.a.cmp.sel)
	}
	c.send(key(api.KeyPgDn, 0))
	if c.a.cmp.sel != 4 {
		t.Errorf("PgDn clamps at the end, sel = %d", c.a.cmp.sel)
	}
}

func TestCompletionAutoImportIsOneUndoStep(t *testing.T) {
	// The server's range is the word "Pri" it was asked about.
	c := newCmpEnv(t, oneItemCfg(`{"label":"Println","kind":3,"textEdit":{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":7}},"newText":"Println"},
	 "additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import \"fmt\"\n"}]}`),
		"", "package x\n\nfmt.")
	c.typ("Pri")
	c.popup()
	c.typ("n") // typed after the answer: the range must follow
	c.send(key(api.KeyTab, 0))
	want := "import \"fmt\"\npackage x\n\nfmt.Println"
	if got := c.docText(); got != want {
		t.Fatalf("text %q, want %q", got, want)
	}
	if p := c.cursor().Pos; p.Line != 3 || p.Col != 11 {
		t.Errorf("cursor %v", p)
	}
	c.send(ctrlKey("z"))
	if got := c.docText(); got != "package x\n\nfmt.Prin" {
		t.Errorf("one Ctrl+Z should undo the import and the insert, got %q", got)
	}
}

func TestCompletionIncompleteListIsAskedAgain(t *testing.T) {
	c := newCmpEnv(t, goCfg(true), "", goBase)
	c.typ("fmt.Pr")
	c.popup()
	first := c.a.cmp
	c.typ("i")
	if c.a.cmp != first {
		t.Fatal("the list should be filtered at once, before the new answer")
	}
	c.clock.Advance(completionDelay)
	c.until("a second answer", func() bool { return c.a.cmp != nil && c.a.cmp != first })
	// A complete list is not asked again.
	c2 := newCmpEnv(t, goCfg(false), "", goBase)
	c2.typ("fmt.Pr")
	c2.popup()
	c2.typ("i")
	if c2.a.cmpq.on {
		t.Error("a complete list was asked for again")
	}
}

func TestCompletionStaleResultDropped(t *testing.T) {
	cfg := goCfg(false)
	cfg.DelayMS = map[string]int{"textDocument/completion": 300}
	c := newCmpEnv(t, cfg, "", goBase)
	c.typ("fmt.Pr")
	c.clock.Advance(completionDelay)
	c.until("the request to go out", func() bool { return c.a.cmpq.inflight })
	c.send(key(api.KeyHome, 0)) // the cursor leaves the word
	c.until("the answer", func() bool { return !c.a.cmpq.inflight })
	c.send(api.ResizeEvent{})
	if c.a.cmp != nil {
		t.Error("an answer for a word the cursor left was shown")
	}
	// A closed tab drops it too.
	c.send(key(api.KeyEnd, 0))
	c.typ("i")
	c.clock.Advance(completionDelay)
	c.until("the request to go out", func() bool { return c.a.cmpq.inflight })
	c.send(ctrlKey("w"))
	c.until("the answer", func() bool { return !c.a.cmpq.inflight })
	if c.a.cmp != nil {
		t.Error("an answer for a closed tab was shown")
	}
}

func TestCompletionPopupAboveAtTheBottom(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase+strings.Repeat("x\n", 40))
	c.typ("fmt.")
	c.popup()
	pop, cur := c.rowIndex("Println"), c.rowIndex("fmt.")
	if pop < 0 || cur < 0 || pop >= cur {
		t.Errorf("popup row %d, cursor row %d; the popup should be above:\n%s", pop, cur, strings.Join(c.rows(), "\n"))
	}
	// Near the top it goes below.
	c.send(key(api.KeyEsc, 0))
	c.send(key(api.KeyHome, ctrl))
	c.send(key(api.KeyEnd, 0))
	c.typ(" Pr")
	c.popup()
	if pop, cur := c.rowIndex("Println"), c.rowIndex("package x Pr"); pop <= cur || cur < 0 {
		t.Errorf("popup row %d, cursor row %d; the popup should be below:\n%s", pop, cur, strings.Join(c.rows(), "\n"))
	}
}

func TestCompletionMouseClickAcceptsAndWheelScrolls(t *testing.T) {
	var many []string
	for i := 0; i < 30; i++ {
		many = append(many, fmt.Sprintf(`{"label":"Item%02d","kind":6,"sortText":"%02d"}`, i, i))
	}
	c := newCmpEnv(t, oneItemCfg(strings.Join(many, ",")), "", goBase)
	c.typ("fmt.")
	c.popup()
	if n := c.a.cmp.box.h; n != maxCompletionRows {
		t.Fatalf("popup shows %d rows, want %d", n, maxCompletionRows)
	}
	if !c.screenHas("↓") {
		t.Error("no hint that more rows follow")
	}
	box := c.a.cmp.box
	c.wheel(api.MouseWheelDown, box.x+2, box.y+1)
	if c.a.cmp == nil || c.a.cmp.top == 0 {
		t.Fatalf("the wheel did not scroll the popup: %+v", c.a.cmp)
	}
	top := c.a.cmp.top
	if !c.screenHas("↑") {
		t.Error("no hint that rows came before")
	}
	c.click(box.x+2, box.y+2)
	if want := fmt.Sprintf("fmt.Item%02d", top+2); !strings.HasSuffix(c.docText(), want) {
		t.Errorf("text %q, want the clicked row %q", c.docText(), want)
	}
	if c.a.cmp != nil {
		t.Error("popup still open")
	}
}

func TestCompletionClosesWhenFindBarTakesFocus(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(ctrlKey("f"))
	if c.a.cmp != nil {
		t.Error("the popup stayed open under the find bar")
	}
	c.typ("Pr") // typed into the find bar: nothing is asked
	c.idle()
}

func TestCompletionServerTextEditRange(t *testing.T) {
	c := newCmpEnv(t, oneItemCfg(`{"label":"Println","textEdit":{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":8}},"newText":"Println(x)"}}`),
		"", "package x\n\nfmt.Pri")
	c.typ("n")
	c.popup()
	c.typ("t")
	c.send(key(api.KeyTab, 0))
	if got := c.docText(); got != "package x\n\nfmt.Println(x)" {
		t.Errorf("text %q", got)
	}
}

func TestCompletionSnippetItemInsertsDefaults(t *testing.T) {
	c := newCmpEnv(t, oneItemCfg(`{"label":"foreach","insertTextFormat":2,"insertText":"foreach ${1:item} in ${2:list}$0"}`),
		"", goBase)
	c.typ("fo")
	c.popup()
	c.send(key(api.KeyTab, 0))
	if got := c.docText(); got != goBase+"foreach item in list" || c.cursor().Pos.Col != 20 {
		t.Errorf("text %q cursor %v", got, c.cursor().Pos)
	}
}

func TestCompletionClosesOnSelectionAndNotAskedInside(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("fmt.Pri")
	c.popup()
	c.send(key(api.KeyLeft, api.ModShift)) // selects a character
	if c.a.cmp != nil {
		t.Error("the popup stayed open over a selection")
	}
	c.runViaPalette("code: complete")
	c.a.Tick()
	c.idle() // not asked inside a selection
}
