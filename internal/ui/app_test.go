package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// appEnv is an App over a temp pool, a fake screen and a fake clock.
type appEnv struct {
	t     *testing.T
	root  string
	clock *app.FakeClock
	ws    *app.Workspace
	a     *App
	sc    *api.Fake
}

func newAppEnv(t *testing.T, files ...string) *appEnv {
	t.Helper()
	root := t.TempDir()
	e := &appEnv{t: t, root: root, clock: app.NewFakeClock(), sc: api.NewFake(200, 8)}
	ws, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		Files: files, Clock: e.clock,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.ws = ws
	e.a = NewApp(ws)
	e.a.cwd = root
	t.Cleanup(func() { ws.Shutdown() })
	return e
}

// send delivers events one by one and redraws.
func (e *appEnv) send(events ...api.Event) {
	e.t.Helper()
	for _, ev := range events {
		e.a.HandleEvent(ev)
	}
	e.ws.Drain() // let background writes finish so the next frame shows them
	e.a.HandleEvent(api.ResizeEvent{})
	e.a.Draw(e.sc)
}

func (e *appEnv) typ(s string) {
	e.t.Helper()
	var evs []api.Event
	for _, r := range s {
		if r == '\n' {
			evs = append(evs, api.KeyEvent{Key: api.KeyEnter})
		} else {
			evs = append(evs, api.KeyEvent{Key: api.KeyRune, Text: string(r)})
		}
	}
	e.send(evs...)
}

func altKey(c string) api.KeyEvent { return api.KeyEvent{Key: api.KeyRune, Text: c, Mods: api.ModAlt} }

func (e *appEnv) rows() []string { return e.sc.Lines() }

func (e *appEnv) scratchFiles() []string {
	e.t.Helper()
	ents, err := os.ReadDir(filepath.Join(e.root, "pool"))
	if err != nil {
		e.t.Fatal(err)
	}
	var out []string
	for _, en := range ents {
		if !en.IsDir() && !strings.HasPrefix(en.Name(), ".") {
			out = append(out, filepath.Join(e.root, "pool", en.Name()))
		}
	}
	return out
}

func TestNewTabSwitchAndClose(t *testing.T) {
	e := newAppEnv(t)
	e.typ("alpha")
	e.send(ctrlKey("n"))
	e.typ("beta")
	if r := e.rows(); !strings.Contains(r[0], "alpha") || !strings.Contains(r[0], "beta") || r[2] != "beta" {
		t.Fatalf("after Ctrl+N: %q", r[:3])
	}
	// The active tab (beta) is highlighted, the other is not.
	betaX := strings.Index(e.rows()[0], "beta")
	alphaX := strings.Index(e.rows()[0], "alpha")
	if e.sc.StyleAt(betaX, 0) != api.StyleTabActive || e.sc.StyleAt(alphaX, 0) != api.StyleTab {
		t.Error("active tab not highlighted")
	}
	// The rule under the tab bar is open below the active tab only (D-45).
	runeX := func(i int) int { return len([]rune(e.rows()[0][:i])) }
	rule := []rune(e.rows()[1])
	if rule[runeX(alphaX)] != '─' || rule[runeX(betaX)] != ' ' {
		t.Errorf("rule row = %q", e.rows()[1])
	}

	e.send(altKey("1"))
	if e.ws.Active() != 0 || e.rows()[2] != "alpha" {
		t.Fatalf("Alt+1: active %d rows %q", e.ws.Active(), e.rows()[:3])
	}
	e.send(altKey("2"))
	if e.ws.Active() != 1 || e.rows()[2] != "beta" {
		t.Fatalf("Alt+2: active %d rows %q", e.ws.Active(), e.rows()[:3])
	}
	e.send(altKey("9")) // no ninth tab: nothing happens
	if e.ws.Active() != 1 {
		t.Fatal("Alt+9 changed the tab")
	}

	e.send(ctrlKey("w"))
	if len(e.ws.Docs()) != 1 || !strings.Contains(e.rows()[0], "alpha") || strings.Contains(e.rows()[0], "beta") {
		t.Fatalf("after Ctrl+W: %q", e.rows()[0])
	}
	if got := len(e.scratchFiles()); got != 2 {
		t.Errorf("pool has %d files after close, want 2 (closed scratch saved)", got)
	}
	// Closing the last tab leaves a fresh empty scratch, never an empty window.
	e.send(ctrlKey("w"))
	if len(e.ws.Docs()) != 1 || e.rows()[2] != "" {
		t.Errorf("after closing last tab: docs %d row %q", len(e.ws.Docs()), e.rows()[2])
	}
}

func TestNextPrevAreCommands(t *testing.T) {
	e := newAppEnv(t)
	e.ws.NewScratch()
	e.a.RunCommand("tab.prev")
	if e.ws.Active() != 0 {
		t.Errorf("tab.prev: active %d", e.ws.Active())
	}
	e.a.RunCommand("tab.next")
	if e.ws.Active() != 1 {
		t.Errorf("tab.next: active %d", e.ws.Active())
	}
	for _, id := range []string{"tab.new", "tab.close", "tab.next", "tab.prev", "file.open", "file.save", "file.save-as", "tab.goto-1", "tab.goto-9"} {
		if _, ok := CommandByID(id); !ok {
			t.Errorf("command %s is not registered", id)
		}
	}
}

func TestOpenPromptWithCompletion(t *testing.T) {
	e := newAppEnv(t)
	file := filepath.Join(e.root, "notes-todo.txt")
	if err := os.WriteFile(file, []byte("buy milk"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.send(ctrlKey("o"))
	if r := e.rows(); !strings.HasPrefix(r[7], " Open: ") || !strings.Contains(r[7], e.root) {
		t.Fatalf("prompt row = %q", r[7])
	}
	e.typ("notes-t")
	e.send(key(api.KeyTab, 0))
	if !strings.HasSuffix(e.rows()[7], "notes-todo.txt") {
		t.Fatalf("after Tab: %q", e.rows()[7])
	}
	e.send(key(api.KeyEnter, 0))
	d := e.ws.ActiveDoc()
	if d.Path != file || e.rows()[2] != "buy milk" || !strings.Contains(e.rows()[0], "notes-todo.txt") {
		t.Fatalf("after open: path %q rows %q", d.Path, e.rows()[:3])
	}
	if strings.HasPrefix(e.rows()[7], " Open:") {
		t.Error("prompt still showing")
	}

	// Esc cancels; opening a missing file reports instead of crashing.
	e.send(ctrlKey("o"), key(api.KeyEsc, 0))
	if len(e.ws.Docs()) != 2 {
		t.Fatalf("Esc opened something: %d tabs", len(e.ws.Docs()))
	}
	e.send(ctrlKey("o"))
	e.typ("nope.txt")
	e.send(key(api.KeyEnter, 0))
	if !strings.Contains(e.rows()[7], "Cannot open") {
		t.Errorf("status = %q", e.rows()[7])
	}
}

func TestSaveFileShowsDirtyMark(t *testing.T) {
	file := filepath.Join(t.TempDir(), "f.txt")
	if err := os.WriteFile(file, []byte("base"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, file)
	e.typ("x")
	if !strings.Contains(e.rows()[0], "f.txt •") {
		t.Fatalf("no dirty mark: %q", e.rows()[0])
	}
	e.send(ctrlKey("s"))
	if strings.Contains(e.rows()[0], "•") || !strings.Contains(e.rows()[7], "Saved f.txt") {
		t.Fatalf("after save: tab %q status %q", e.rows()[0], e.rows()[7])
	}
	if got, _ := os.ReadFile(file); string(got) != "xbase" {
		t.Errorf("file = %q", got)
	}
}

func TestSaveAsPromotesViaPrompt(t *testing.T) {
	e := newAppEnv(t)
	e.typ("Meeting notes\nitem")
	e.a.RunCommand("file.save-as")
	e.a.Draw(e.sc)
	want := filepath.Join(e.root, "Meeting-notes.txt")
	if !strings.Contains(e.rows()[7], want) {
		t.Fatalf("prompt = %q, want it to hold %q", e.rows()[7], want)
	}
	e.send(key(api.KeyEnter, 0))
	d := e.ws.ActiveDoc()
	if d.Kind != app.File || d.Path != want {
		t.Fatalf("doc after Save As: kind %v path %q status %q", d.Kind, d.Path, e.ws.Status)
	}
	if got, _ := os.ReadFile(want); string(got) != "Meeting notes\nitem" {
		t.Errorf("dest = %q", got)
	}
	if n := len(e.scratchFiles()); n != 0 {
		t.Errorf("pool still holds %d files", n)
	}
	e.send(ctrlKey("z")) // undo history survived
	if got := string(d.Buf.Bytes()); got == "Meeting notes\nitem" {
		t.Error("undo did nothing after Save As")
	}
}

func TestReadOnlyShownInStatus(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bin")
	if err := os.WriteFile(file, []byte("a\xffb"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newAppEnv(t, file)
	e.typ("zzz")
	if !strings.Contains(e.rows()[7], "[read-only]") {
		t.Errorf("status = %q", e.rows()[7])
	}
	if got := string(e.ws.ActiveDoc().Buf.Bytes()); got != "a\xffb" {
		t.Errorf("read-only buffer edited: %q", got)
	}
}

func TestStatusShowsConflict(t *testing.T) {
	e := newAppEnv(t)
	e.typ("one")
	e.clock.Advance(time.Second)
	e.ws.Settle()
	files := e.scratchFiles()
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	if err := os.WriteFile(files[0], []byte("changed under us"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.typ(" two")
	e.clock.Advance(time.Second)
	e.ws.Settle()
	e.a.Draw(e.sc)
	if !strings.Contains(e.rows()[7], "Changed elsewhere") {
		t.Errorf("status = %q", e.rows()[7])
	}
}

func TestRunLoopAutosavesOnTimer(t *testing.T) {
	e := newAppEnv(t)
	done := make(chan error, 1)
	go func() { done <- Run(e.sc, e.a) }()

	e.sc.Type("timer test")
	deadline := time.Now().Add(10 * time.Second)
	for len(e.scratchFiles()) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("scratch never autosaved")
		}
		e.clock.Advance(time.Second) // no real waiting: the fake clock jumps
		time.Sleep(2 * time.Millisecond)
	}
	// Ctrl+Q ends the loop; the caller then does the final save.
	e.sc.Inject(ctrlKey("q"))
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if err := e.ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	files := e.scratchFiles()
	if len(files) != 1 {
		t.Fatalf("files = %v", files)
	}
	if got, _ := os.ReadFile(files[0]); string(got) != "timer test" {
		t.Errorf("scratch = %q", got)
	}
}

func TestFocusLostSaves(t *testing.T) {
	e := newAppEnv(t)
	e.typ("leaving")
	e.a.HandleEvent(api.FocusEvent{Focused: false})
	e.ws.Drain()
	if len(e.scratchFiles()) != 1 {
		t.Fatal("focus loss did not save")
	}
}
