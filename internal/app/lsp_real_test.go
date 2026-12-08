package app

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
)

// Tests against real language servers (Phase 4, work item 8). They run only
// when PAD_REAL_LSP=1 and the server is on PATH (CI installs gopls and
// basedpyright in the "real language servers" step). The workspace uses an
// empty settings file, so the built-in server table and the real PATH decide
// what starts: this is what a user with no settings gets.

// realLSPTimeout bounds each wait: gopls on a cold CI machine can need a
// minute before it answers the first request.
const realLSPTimeout = 120 * time.Second

func requireRealLSP(t *testing.T, cmds ...string) {
	t.Helper()
	if os.Getenv("PAD_REAL_LSP") != "1" {
		t.Skip("set PAD_REAL_LSP=1 to run the real language server tests")
	}
	for _, c := range cmds {
		if _, err := exec.LookPath(c); err == nil {
			return
		}
	}
	t.Skipf("none of %v is on PATH", cmds)
}

// startReal starts a workspace with an empty settings file and the real server
// table.
func (e *env) startReal() *Workspace {
	e.t.Helper()
	cfg := filepath.Join(e.t.TempDir(), "settings.toml")
	if err := os.WriteFile(cfg, nil, 0o644); err != nil {
		e.t.Fatal(err)
	}
	ws, _ := e.startWithSettings(cfg, "")
	ws.StartLSP()
	e.t.Cleanup(func() { ws.Shutdown() })
	return ws
}

// pumpReal is pump for slow servers: the fake clock moves 60 ms a round (so
// the 50 ms flush of edits fires) and each round really waits a little.
func (e *env) pumpReal(ws *Workspace, what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(realLSPTimeout)
	for {
		e.clock.Advance(60 * time.Millisecond)
		ws.Tick()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			dumpLSPLogs(e.t, ws)
			e.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case f := <-ws.Results():
			f()
		case <-time.After(10 * time.Millisecond):
		}
	}
}

// askUntil repeats a request (a server that is still loading may answer
// nothing, or time out) until ok accepts the answer.
func askUntil[T any](e *env, ws *Workspace, what string, ask func(cb func(T, error)), ok func(T, error) bool) T {
	e.t.Helper()
	deadline := time.Now().Add(realLSPTimeout)
	var last T
	var lastErr error
	for time.Now().Before(deadline) {
		var got res[T]
		ask(func(v T, err error) { got = res[T]{v, err, true} })
		e.pumpReal(ws, what, func() bool { return got.done })
		last, lastErr = got.v, got.err
		e.t.Logf("%s: attempt gave err=%v", what, got.err)
		if ok(got.v, got.err) {
			return got.v
		}
		time.Sleep(300 * time.Millisecond)
	}
	e.t.Fatalf("%s: no usable answer in time (last error %v, last value %+v)", what, lastErr, last)
	return last
}

// realCase describes one language.
type realCase struct {
	ext string
	// src is a file that parses and has exactly the known problem.
	src     string
	errWord string // text of the diagnostic's range
	// The call of helper: hover there must contain hoverWord, and its
	// definition is on line defLine.
	helperLine, helperCol int
	hoverWord             string
	defLine               int
	// tail is inserted as a new line before line tailLine, to ask for
	// completions at its end.
	tail     string
	tailLine int
	wantItem string
	// The project marker file.
	marker, markerText string
}

var realGo = realCase{
	ext: ".go",
	src: `package main

import "fmt"

func helper() int { return 1 }

func main() {
	var unused int
	fmt.Println(helper())
}
`,
	errWord: "unused", helperLine: 8, helperCol: 14, hoverWord: "helper", defLine: 4,
	tail: "\tfmt.", tailLine: 9, wantItem: "Println",
	marker: "go.mod", markerText: "module realtest\n\ngo 1.21\n",
}

var realPy = realCase{
	ext: ".py",
	src: `import os

x: int = "s"


def helper() -> int:
    return 1


print(helper())
`,
	errWord: `"s"`, helperLine: 9, helperCol: 7, hoverWord: "helper", defLine: 5,
	tail: "os.", tailLine: 10, wantItem: "path",
	marker: "pyproject.toml", markerText: "[project]\nname = \"realtest\"\nversion = \"0\"\n",
}

// runReal drives one open document through diagnostics, hover, definition and
// completion. inScratch says the document is a scratch (its definition must
// map back to the scratch tab).
func runReal(t *testing.T, e *env, ws *Workspace, d *Doc, c realCase, inScratch bool) {
	t.Helper()
	ws.SetShownDocs([]*Doc{d})
	e.pumpReal(ws, "the document to attach to a server", e.attached(ws, d))

	// Diagnostics: the known error appears, on the right text.
	e.pumpReal(ws, "a diagnostic for "+c.errWord, func() bool {
		for _, it := range ws.Diagnostics(d).Items {
			if it.Severity == 1 && d.Buf.Text(it.Start, it.End) == c.errWord {
				return true
			}
		}
		return false
	})

	// Hover on the call of helper.
	pos := buffer.Pos{Line: c.helperLine, Col: c.helperCol}
	h := askUntil(e, ws, "hover", func(cb func(*LSPHover, error)) { ws.RequestHover(d, pos, cb) },
		func(h *LSPHover, err error) bool {
			return err == nil && h != nil && strings.Contains(h.Text, c.hoverWord)
		})
	t.Logf("hover: %q", h.Text)

	// Definition: the line where helper is defined, in the same tab.
	targets := askUntil(e, ws, "definition", func(cb func([]LSPTarget, error)) { ws.RequestDefinition(d, pos, cb) },
		func(ts []LSPTarget, err error) bool { return err == nil && len(ts) > 0 })
	tg := targets[0]
	if tg.Start.Line != c.defLine {
		t.Errorf("definition at line %d, want %d (%+v)", tg.Start.Line, c.defLine, tg)
	}
	if inScratch && (tg.Doc != d || tg.ScratchID != d.ID) {
		t.Errorf("definition in a scratch did not map back to the scratch tab: %+v", tg)
	}
	if !inScratch && tg.Path != d.Path {
		t.Errorf("definition path %q, want %q", tg.Path, d.Path)
	}

	// Completion: type the start of an expression at the end and ask there.
	d.Buf.Insert(buffer.Pos{Line: c.tailLine, Col: 0}, c.tail+"\n")
	ws.Tick()
	cpos := buffer.Pos{Line: c.tailLine, Col: len(c.tail)}
	comp := askUntil(e, ws, "completion", func(cb func(*LSPCompletion, error)) { ws.RequestCompletion(d, cpos, cb) },
		func(cm *LSPCompletion, err error) bool {
			if err != nil || cm == nil {
				return false
			}
			for _, it := range cm.Items {
				if it.Label == c.wantItem {
					return true
				}
			}
			return false
		})
	t.Logf("completion: %d items", len(comp.Items))
}

func realFile(t *testing.T, c realCase, cmds ...string) {
	requireRealLSP(t, cmds...)
	e := newEnv(t)
	dir := e.project("proj")
	if err := os.WriteFile(filepath.Join(dir, c.marker), []byte(c.markerText), 0o644); err != nil {
		t.Fatal(err)
	}
	f := e.writeFile("proj/main"+c.ext, c.src)
	ws := e.startReal()
	d, err := ws.OpenFile(f)
	if err != nil {
		t.Fatal(err)
	}
	runReal(t, e, ws, d, c, false)
}

func realScratch(t *testing.T, c realCase, cmds ...string) {
	requireRealLSP(t, cmds...)
	e := newEnv(t)
	ws := e.startReal()
	d := ws.NewScratch()
	ws.SetLanguage(d, c.ext)
	d.Buf.Type(c.src)
	ws.Tick()
	e.step(ws, time.Second) // autosave: the scratch gets its ID
	if d.ID == "" {
		t.Fatal("scratch was not written")
	}
	runReal(t, e, ws, d, c, true)
}

var pyServers = []string{"basedpyright-langserver", "pyright-langserver", "pylsp"}

func TestRealLSPGoFile(t *testing.T)        { realFile(t, realGo, "gopls") }
func TestRealLSPGoScratch(t *testing.T)     { realScratch(t, realGo, "gopls") }
func TestRealLSPPythonFile(t *testing.T)    { realFile(t, realPy, pyServers...) }
func TestRealLSPPythonScratch(t *testing.T) { realScratch(t, realPy, pyServers...) }

// dumpLSPLogs prints the servers' log files, to see on CI why a server did
// not answer.
func dumpLSPLogs(t *testing.T, ws *Workspace) {
	t.Helper()
	logs, _ := filepath.Glob(filepath.Join(ws.lsp.dir, "*.log"))
	for _, p := range logs {
		b, _ := os.ReadFile(p)
		if len(b) > 8000 {
			b = b[len(b)-8000:]
		}
		t.Logf("%s:\n%s", filepath.Base(p), b)
	}
	for _, ls := range ws.lsp.servers {
		for u := range ls.byURI {
			t.Logf("open in %s: %s", ls.key, u)
		}
	}
}
