package ui

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// hdEnv is an App whose workspace runs the fake language server for Go: the
// settings point "go" at this test binary (see lsp_main_test.go).
type hdEnv struct {
	*appEnv
	proj     string // a Go project folder (the launch folder)
	stateDir string // the pool's machine-local state folder
}

// newHDEnv builds the env. prep, if set, runs before the workspace starts
// (to put files in the pool); cfgFor builds the server's script once the
// folders are known.
func newHDEnv(t *testing.T, prep func(e *hdEnv), cfgFor func(e *hdEnv) lsptest.Config) *hdEnv {
	t.Helper()
	root := t.TempDir()
	e := &hdEnv{appEnv: &appEnv{t: t, root: root, clock: app.NewFakeClock(), sc: api.NewFake(100, 30)}}
	e.proj = filepath.Join(root, "proj")
	if err := os.MkdirAll(e.proj, 0o755); err != nil {
		t.Fatal(err)
	}
	e.write("proj/go.mod", "module x\n")
	poolDir, stateRoot := filepath.Join(root, "pool"), filepath.Join(root, "state")
	if err := os.MkdirAll(poolDir, 0o700); err != nil {
		t.Fatal(err)
	}
	sd, err := state.EnsurePoolState(stateRoot, poolDir)
	if err != nil {
		t.Fatal(err)
	}
	e.stateDir = sd
	if prep != nil {
		prep(e)
	}
	cfg := lsptest.Config{}
	if cfgFor != nil {
		cfg = cfgFor(e)
	}
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	toml := fmt.Sprintf("[lsp.go]\ncommand = ['%s']\nenv = { PAD_FAKE_LSP = '1', PAD_FAKE_LSP_CONFIG = '%s' }\n", os.Args[0], b)
	cfgPath := filepath.Join(root, "settings.toml")
	if err := os.WriteFile(cfgPath, []byte(toml), 0o644); err != nil {
		t.Fatal(err)
	}
	l := config.NewLoader(cfgPath, "/home/me")
	l.Reload(true)
	ws, err := app.Start(app.StartOptions{
		Dirs:     state.Dirs{Pool: poolDir, State: stateRoot},
		Clock:    e.clock,
		Settings: l,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.ws = ws
	e.a = NewApp(ws)
	e.a.cwd = e.proj
	t.Cleanup(func() { ws.Shutdown() })
	ws.StartLSP()
	e.send() // draw once so the panes are placed
	return e
}

// write makes a file under the env's root (slash path) and returns its
// absolute path.
func (e *hdEnv) write(name, text string) string {
	e.t.Helper()
	p := filepath.Join(e.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// until runs the event loop's background work (results, ticks) and redraws
// until cond holds.
func (e *hdEnv) until(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		e.ws.Tick()
		if cond() {
			e.a.Draw(e.sc)
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case f := <-e.ws.Results():
			f()
			e.a.Draw(e.sc)
		case <-time.After(5 * time.Millisecond):
		}
	}
}

// open opens a file, waits for its language server and puts the cursor at
// (line, col).
func (e *hdEnv) open(path string, line, col int) *app.Doc {
	e.t.Helper()
	d, err := e.ws.OpenFile(path)
	if err != nil {
		e.t.Fatal(err)
	}
	e.send()
	e.until("attach", func() bool { _, ok := e.ws.LSPAttached(d); return ok })
	e.at(line, col)
	return d
}

func (e *hdEnv) at(line, col int) {
	e.t.Helper()
	ed := e.a.active()
	ed.Buf.SetCursor(ed.Buf.CursorAt(buffer.Pos{Line: line, Col: col}))
	e.send()
}

// cmd runs a command from the palette.
func (e *hdEnv) cmd(query string) { e.t.Helper(); e.runViaPalette(query) }

func (e *hdEnv) cursor() buffer.Pos { return e.a.active().Buf.Cursor().Pos }

// box is the rows of the hover box: the first row with a top-left corner and
// the next row with a bottom-left corner (-1, -1 when there is none). The tab
// bar's own corners are above the text area and do not count.
func (e *hdEnv) box() (top, bottom int) {
	top, bottom = -1, -1
	for i, l := range e.rows() {
		if i < 2 {
			continue
		}
		if top < 0 && strings.Contains(l, "┌") {
			top = i
		} else if top >= 0 && strings.Contains(l, "└") {
			return top, i
		}
	}
	return top, -1
}

// rowOf is the first screen row containing sub, or -1.
func (e *hdEnv) rowOf(sub string) int {
	for i, l := range e.rows() {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

func raw(s string) json.RawMessage { return json.RawMessage(s) }

func hoverCfg(markdown string) func(*hdEnv) lsptest.Config {
	return func(*hdEnv) lsptest.Config {
		v, _ := json.Marshal(markdown)
		return lsptest.Config{Responses: map[string]json.RawMessage{
			"textDocument/hover": raw(`{"contents":{"kind":"markdown","value":` + string(v) + `}}`),
		}}
	}
}

const hoverMD = "```go\nfunc add()\n```\n\nAdds **two** things."

func TestHoverBoxBelowTheCursor(t *testing.T) {
	e := newHDEnv(t, nil, hoverCfg(hoverMD))
	f := e.write("proj/a.go", "package main\n\nfunc add() {}\n")
	e.open(f, 2, 6)
	e.cmd("show hover")
	e.until("hover", func() bool { return e.a.hov != nil })
	top, bottom := e.box()
	cursorRow := 2 + 2 // two header rows, then line 2
	if top != cursorRow+1 || bottom != top+4 {
		t.Fatalf("box rows %d..%d, want top just below the cursor row %d:\n%s", top, bottom, cursorRow, strings.Join(e.rows(), "\n"))
	}
	if !e.screenHas("func add()") || !e.screenHas("Adds two things.") || e.screenHas("**") {
		t.Errorf("hover text not shown plainly:\n%s", strings.Join(e.rows(), "\n"))
	}
	// The box starts at the cursor's column (6, after the 2-cell... text starts at x=0).
	if x := strings.Index(e.rows()[top], "┌"); x != 6 {
		t.Errorf("box left edge at %d, want the cursor column 6", x)
	}
	// "func" in the box is a keyword colour.
	if st := e.sc.StyleAt(strings.Index(e.rows()[top+1], "func"), top+1); st != api.StyleKeyword {
		t.Errorf("code style %v, want keyword", st)
	}
}

func TestHoverBoxAboveWhenNoRoomBelow(t *testing.T) {
	e := newHDEnv(t, nil, hoverCfg(hoverMD))
	f := e.write("proj/a.go", "package main\n"+strings.Repeat("// filler\n", 40))
	e.open(f, 26, 3) // the last text row of the screen
	cx, cy, ok := e.a.active().cursorCell()
	if !ok || cy != 26 {
		t.Fatalf("cursor cell %d,%d ok=%v", cx, cy, ok)
	}
	e.cmd("show hover")
	e.until("hover", func() bool { return e.a.hov != nil })
	top, bottom := e.box()
	cursorRow := 2 + cy
	if bottom != cursorRow-1 || bottom-top != 4 {
		t.Fatalf("box rows %d..%d, want it to end just above the cursor row %d", top, bottom, cursorRow)
	}
}

func TestHoverScrollAndClose(t *testing.T) {
	var sb strings.Builder
	for i := 1; i <= 40; i++ {
		fmt.Fprintf(&sb, "- item %d\n", i)
	}
	e := newHDEnv(t, nil, hoverCfg(sb.String()))
	f := e.write("proj/a.go", "package main\n")
	d := e.open(f, 0, 0)
	e.cmd("show hover")
	e.until("hover", func() bool { return e.a.hov != nil })
	// 60 % of the 27 text rows is 16: 14 content rows plus the border.
	if top, bottom := e.box(); bottom-top+1 != 16 {
		t.Fatalf("box is %d rows tall, want 16 (60%% of 27)", bottom-top+1)
	}
	if e.rowOf("- item 1") < 0 || e.screenHas("- item 15") || !e.screenHas("▼") || e.screenHas("▲") {
		t.Fatalf("first page wrong:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.send(key(api.KeyDown, 0))
	if e.a.hov == nil || e.a.hov.top != 1 || !e.screenHas("- item 15") || !e.screenHas("▲") {
		t.Fatalf("Down did not scroll by one: %+v", e.a.hov)
	}
	e.send(key(api.KeyPgDn, 0))
	if e.a.hov.top != 14 || e.rowOf("- item 15") < 0 {
		t.Fatalf("PgDn: top %d", e.a.hov.top)
	}
	e.send(key(api.KeyPgUp, 0))
	e.send(key(api.KeyUp, 0))
	if e.a.hov.top != 0 {
		t.Fatalf("PgUp, Up: top %d", e.a.hov.top)
	}
	// The cursor did not move and nothing was typed while scrolling.
	if e.cursor() != (buffer.Pos{}) || d.Buf.Dirty() {
		t.Error("scroll keys reached the editor")
	}
	// Esc only closes.
	e.send(key(api.KeyEsc, 0))
	if e.a.hov != nil || e.screenHas("┌") {
		t.Fatal("Esc did not close the box")
	}
	// Any other key closes it and is then handled: Right moves the cursor.
	e.cmd("show hover")
	e.until("hover again", func() bool { return e.a.hov != nil })
	e.send(key(api.KeyRight, 0))
	if e.a.hov != nil || e.cursor() != (buffer.Pos{Line: 0, Col: 1}) {
		t.Fatalf("Right: hover %v cursor %v", e.a.hov != nil, e.cursor())
	}
	// Typing too.
	e.cmd("show hover")
	e.until("hover third", func() bool { return e.a.hov != nil })
	e.typ("z")
	if e.a.hov != nil || !strings.HasPrefix(e.rows()[2], "pzackage") {
		t.Fatalf("typing: hover %v row %q", e.a.hov != nil, e.rows()[2])
	}
}

func TestHoverMessagesAndReplacedRequests(t *testing.T) {
	// A server answering null: "No hover information".
	e := newHDEnv(t, nil, func(*hdEnv) lsptest.Config {
		return lsptest.Config{Responses: map[string]json.RawMessage{"textDocument/hover": raw("null")}}
	})
	f := e.write("proj/a.go", "package main\n")
	e.open(f, 0, 0)
	e.cmd("show hover")
	e.until("empty answer", func() bool { return e.ws.Status != "" })
	if e.ws.Status != "No hover information" || e.a.hov != nil {
		t.Errorf("status %q", e.ws.Status)
	}
	// A scratch of plain text has no server.
	sc := e.ws.NewScratch()
	sc.Buf.Type("hello")
	e.send()
	e.cmd("show hover")
	e.until("no server", func() bool { return e.ws.Status != "" })
	if !strings.Contains(e.ws.Status, "No language server for this file (LSP: Show Servers)") {
		t.Errorf("status %q", e.ws.Status)
	}
	// Timeouts and other errors are worded for the user; stale answers are silent.
	e.ws.Status = ""
	e.a.codeError(context.DeadlineExceeded)
	if e.ws.Status != "The language server did not answer" {
		t.Errorf("timeout status %q", e.ws.Status)
	}
	e.ws.Status = ""
	e.a.codeError(app.ErrStale)
	e.a.codeError(app.ErrDocClosed)
	if e.ws.Status != "" {
		t.Errorf("stale answer said %q", e.ws.Status)
	}
}

func TestHoverSecondRequestReplacesFirstAndStaleIsDropped(t *testing.T) {
	e := newHDEnv(t, nil, func(*hdEnv) lsptest.Config {
		return lsptest.Config{
			Responses: map[string]json.RawMessage{"textDocument/hover": raw(`{"contents":"slow answer"}`)},
			DelayMS:   map[string]int{"textDocument/hover": 150},
		}
	})
	f := e.write("proj/a.go", "package main\n")
	e.open(f, 0, 0)
	e.a.RunCommand("code.hover")
	e.a.RunCommand("code.hover")
	if e.a.hovReq != 2 {
		t.Fatalf("hovReq %d", e.a.hovReq)
	}
	shown := 0
	e.until("answer", func() bool {
		if e.a.hov != nil {
			shown++
		}
		return e.a.hov != nil
	})
	if !e.screenHas("slow answer") {
		t.Error("answer not shown")
	}
	e.send(key(api.KeyEsc, 0))
	// A request answered after the text changed is dropped without a word.
	e.a.RunCommand("code.hover")
	e.typ("x")
	end := time.Now().Add(600 * time.Millisecond)
	e.until("delay", func() bool { return time.Now().After(end) })
	if e.a.hov != nil || e.ws.Status != "" {
		t.Errorf("stale answer shown: hover %v status %q", e.a.hov != nil, e.ws.Status)
	}
}

func TestCodeCommandsInPaletteAndMenu(t *testing.T) {
	e := newHDEnv(t, nil, nil)
	e.send(ctrlKey("p"))
	e.typ(">code")
	for _, want := range []string{"Code: Show Hover", "Code: Go to Definition", "Code: Go Back", "Code: Go Forward"} {
		if !e.screenHas(want) {
			t.Errorf("palette lacks %q", want)
		}
	}
	e.send(key(api.KeyEsc, 0))
	found := map[string]bool{}
	for _, cat := range buildMenu(Commands(), quietCommand, KeyHint) {
		for _, it := range cat.Items {
			if strings.HasPrefix(it.ID, "code.") {
				found[it.ID] = cat.Name == "Language"
			}
		}
	}
	if len(found) != 5 { // hover, definition, back, forward, complete (work item 6)
		t.Errorf("menu has %v, want the five code commands under Language", found)
	}
	for id, ok := range found {
		if !ok {
			t.Errorf("%s is not in the Language menu", id)
		}
	}
}

// --- go to definition ---

func loc(path string, l, c0, c1 int) json.RawMessage {
	b, _ := json.Marshal([]lsp.Location{{URI: lsp.PathToURI(path), Range: lsp.Range{
		Start: lsp.Position{Line: l, Character: c0}, End: lsp.Position{Line: l, Character: c1}}}})
	return b
}

func defCfg(resp json.RawMessage) lsptest.Config {
	return lsptest.Config{Responses: map[string]json.RawMessage{"textDocument/definition": resp}}
}

const mainSrc = "package main\n\nfunc main() { target() }\n"

func TestDefinitionIntoAnotherFileAndBackForward(t *testing.T) {
	var other string
	e := newHDEnv(t, func(e *hdEnv) { other = e.write("proj/other.go", "package main\n\nfunc target() {}\n") },
		func(e *hdEnv) lsptest.Config { return defCfg(loc(other, 2, 5, 11)) })
	mainPath := e.write("proj/main.go", mainSrc)
	d := e.open(mainPath, 2, 14)

	e.cmd("go to definition")
	e.until("jump", func() bool { return e.ws.ActiveDoc() != d })
	if got := e.ws.ActiveDoc(); got.Path != other || len(e.ws.Docs()) != 3 { // blank scratch, main.go, other.go
		t.Fatalf("active %q, %d tabs", got.Path, len(e.ws.Docs()))
	}
	if e.cursor() != (buffer.Pos{Line: 2, Col: 5}) || e.a.active().Buf.Cursor().HasSel {
		t.Errorf("cursor %v, want 2:5 with no selection", e.cursor())
	}
	if !e.screenHas("func target() {}") {
		t.Error("target not on screen")
	}

	e.cmd("go back")
	if e.ws.ActiveDoc() != d || e.cursor() != (buffer.Pos{Line: 2, Col: 14}) {
		t.Fatalf("back: tab %q cursor %v", e.ws.ActiveDoc().Path, e.cursor())
	}
	e.cmd("go back")
	if e.ws.Status != "Nothing to go back to" {
		t.Errorf("status %q", e.ws.Status)
	}
	e.cmd("go forward")
	if e.ws.ActiveDoc().Path != other || e.cursor() != (buffer.Pos{Line: 2, Col: 5}) {
		t.Fatalf("forward: tab %q cursor %v", e.ws.ActiveDoc().Path, e.cursor())
	}
	e.cmd("go forward")
	if e.ws.Status != "Nothing to go forward to" {
		t.Errorf("status %q", e.ws.Status)
	}
}

func TestDefinitionScrollsTargetToTheMiddle(t *testing.T) {
	var other string
	e := newHDEnv(t, func(e *hdEnv) {
		other = e.write("proj/long.go", "package main\n"+strings.Repeat("// pad\n", 99)+"func target() {}\n")
	}, func(e *hdEnv) lsptest.Config { return defCfg(loc(other, 100, 5, 11)) })
	d := e.open(e.write("proj/main.go", mainSrc), 2, 14)
	e.cmd("go to definition")
	e.until("jump", func() bool { return e.ws.ActiveDoc() != d })
	e.send()
	row := e.rowOf("func target() {}")
	if row < 2+27/2-2 || row > 2+27/2+2 {
		t.Errorf("target on row %d, want near the middle of the text area", row)
	}
}

func TestDefinitionIntoScratchAndOpenTab(t *testing.T) {
	var id, mirror string
	e := newHDEnv(t, func(e *hdEnv) {
		var err error
		if id, err = pool.NewID(time.Now(), rand.Reader); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(e.root, "pool", id+".go"), []byte("package main\n\nfunc target() {}\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		mirror = filepath.Join(e.stateDir, "lsp", "scratch", id, id+".go")
	}, func(e *hdEnv) lsptest.Config { return defCfg(loc(mirror, 2, 5, 11)) })
	d := e.open(e.write("proj/main.go", mainSrc), 2, 14)

	// The scratch is not open: the jump opens it from the pool, not the mirror.
	e.cmd("go to definition")
	e.until("jump into the scratch", func() bool { return e.ws.ActiveDoc() != d })
	sc := e.ws.ActiveDoc()
	if sc.Kind != app.Scratch || sc.ID != id || e.cursor() != (buffer.Pos{Line: 2, Col: 5}) {
		t.Fatalf("active %+v cursor %v", sc.Kind, e.cursor())
	}
	// Back, then again: the open scratch tab is switched to, not duplicated.
	e.cmd("go back")
	if e.ws.ActiveDoc() != d {
		t.Fatal("back did not return")
	}
	e.cmd("go to definition")
	e.until("second jump", func() bool { return e.ws.ActiveDoc() != d })
	if e.ws.ActiveDoc() != sc || len(e.ws.Docs()) != 3 { // blank scratch, main.go, the scratch
		t.Fatalf("tabs %d, active is the same scratch: %v", len(e.ws.Docs()), e.ws.ActiveDoc() == sc)
	}
}

func TestDefinitionIntoAlreadyOpenTab(t *testing.T) {
	var other string
	e := newHDEnv(t, func(e *hdEnv) { other = e.write("proj/other.go", "package main\n\nfunc target() {}\n") },
		func(e *hdEnv) lsptest.Config { return defCfg(loc(other, 2, 5, 11)) })
	od, err := e.ws.OpenFile(other)
	if err != nil {
		t.Fatal(err)
	}
	e.send()
	d := e.open(e.write("proj/main.go", mainSrc), 2, 14)
	n := len(e.ws.Docs())
	e.cmd("go to definition")
	e.until("jump", func() bool { return e.ws.ActiveDoc() != d })
	if e.ws.ActiveDoc() != od || len(e.ws.Docs()) != n || e.cursor() != (buffer.Pos{Line: 2, Col: 5}) {
		t.Fatalf("active other=%v tabs %d (was %d) cursor %v", e.ws.ActiveDoc() == od, len(e.ws.Docs()), n, e.cursor())
	}
}

func TestDefinitionSeveralTargetsPicker(t *testing.T) {
	var other, third string
	e := newHDEnv(t, func(e *hdEnv) {
		other = e.write("proj/other.go", "package main\n\nfunc target() {}\n")
		third = e.write("proj/sub/third.go", "package sub\n\nvar a = 1\nvar target = 2\n")
	}, func(e *hdEnv) lsptest.Config {
		var l1, l2 []lsp.Location
		_ = json.Unmarshal(loc(other, 2, 5, 11), &l1)
		_ = json.Unmarshal(loc(third, 3, 4, 10), &l2)
		b, _ := json.Marshal(append(l1, l2...))
		return defCfg(b)
	})
	d := e.open(e.write("proj/main.go", mainSrc), 2, 14)
	e.cmd("go to definition")
	e.until("picker", func() bool { return e.a.dp != nil })
	if !e.screenHas("other.go:3") || !e.screenHas(filepath.Join("sub", "third.go")+":4") ||
		!e.screenHas("func target() {}") || !e.screenHas("var target = 2") {
		t.Fatalf("picker rows missing:\n%s", strings.Join(e.rows(), "\n"))
	}
	// Esc leaves everything as it was.
	e.send(key(api.KeyEsc, 0))
	if e.a.dp != nil || e.ws.ActiveDoc() != d {
		t.Fatal("Esc did not close the picker")
	}
	e.cmd("go to definition")
	e.until("picker again", func() bool { return e.a.dp != nil })
	e.send(key(api.KeyDown, 0))
	e.send(key(api.KeyEnter, 0))
	if e.a.dp != nil || e.ws.ActiveDoc().Path != third || e.cursor() != (buffer.Pos{Line: 3, Col: 4}) {
		t.Fatalf("chose the second target: tab %q cursor %v", e.ws.ActiveDoc().Path, e.cursor())
	}
	e.cmd("go back")
	if e.ws.ActiveDoc() != d || e.cursor() != (buffer.Pos{Line: 2, Col: 14}) {
		t.Errorf("back: %q %v", e.ws.ActiveDoc().Path, e.cursor())
	}
}

func TestDefinitionNoneAndNoServer(t *testing.T) {
	e := newHDEnv(t, nil, func(*hdEnv) lsptest.Config { return defCfg(raw("null")) })
	d := e.open(e.write("proj/main.go", mainSrc), 2, 14)
	e.cmd("go to definition")
	e.until("answer", func() bool { return e.ws.Status != "" })
	if e.ws.Status != "No definition found" || e.ws.ActiveDoc() != d {
		t.Errorf("status %q", e.ws.Status)
	}
	if b, _ := e.ws.JumpCounts(); b != 0 {
		t.Error("a failed jump recorded an origin")
	}
	sc := e.ws.NewScratch()
	sc.Buf.Type("text")
	e.send()
	e.cmd("go to definition")
	e.until("no server", func() bool { return e.ws.Status != "" })
	if !strings.Contains(e.ws.Status, "No language server for this file") {
		t.Errorf("status %q", e.ws.Status)
	}
}

func TestShortPath(t *testing.T) {
	sep := string(filepath.Separator)
	base := sep + filepath.Join("work", "proj")
	home := sep + filepath.Join("home", "me")
	cases := []struct{ path, want string }{
		{filepath.Join(base, "a.go"), "a.go"},
		{filepath.Join(base, "sub", "a.go"), filepath.Join("sub", "a.go")},
		{filepath.Join(home, "go", "pkg", "mod", "x", "y.go"), "~" + sep + filepath.Join("go", "pkg", "mod", "x", "y.go")},
		{sep + filepath.Join("usr", "lib", "z.go"), sep + filepath.Join("usr", "lib", "z.go")},
	}
	for _, c := range cases {
		if got := shortPath(c.path, base, home); got != c.want {
			t.Errorf("shortPath(%q) = %q, want %q", c.path, got, c.want)
		}
	}
}
