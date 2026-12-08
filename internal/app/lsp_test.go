package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// --- helpers ---

// lspTOML writes the settings that point each language's command at the test
// binary acting as the fake server, scripted with its own Config.
func lspTOML(t *testing.T, langs map[string]lsptest.Config, extra string) string {
	t.Helper()
	var keys []string
	for k := range langs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for _, k := range keys {
		b, err := json.Marshal(langs[k])
		if err != nil {
			t.Fatal(err)
		}
		fmt.Fprintf(&sb, "[lsp.%s]\ncommand = ['%s']\nenv = { PAD_FAKE_LSP = '1', PAD_FAKE_LSP_CONFIG = '%s' }\n\n", k, os.Args[0], b)
	}
	return sb.String() + extra
}

// startLSP starts a workspace whose settings script the fake servers, and
// switches the language server manager on. It shuts the workspace down at
// the end of the test (the instance lock and the servers are released).
func (e *env) startLSP(langs map[string]lsptest.Config, extra string) (*Workspace, string) {
	e.t.Helper()
	cfg := filepath.Join(e.t.TempDir(), "settings.toml")
	if err := os.WriteFile(cfg, []byte(lspTOML(e.t, langs, extra)), 0o644); err != nil {
		e.t.Fatal(err)
	}
	ws, _ := e.startWithSettings(cfg, "")
	ws.StartLSP()
	e.t.Cleanup(func() { ws.Shutdown() })
	return ws, cfg
}

// project makes a Go project folder (with a go.mod) and returns it.
func (e *env) project(name string) string {
	e.t.Helper()
	dir := filepath.Join(e.work, name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return dir
}

// pump runs the event loop's work (Tick, results) until cond holds.
func (e *env) pump(ws *Workspace, what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		ws.Tick()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case f := <-ws.Results():
			f()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func (e *env) attached(ws *Workspace, d *Doc) func() bool {
	return func() bool { _, ok := ws.LSPAttached(d); return ok }
}

// serverOf returns the fake server d is attached to.
func serverOf(t *testing.T, d *Doc) *lsp.Server {
	t.Helper()
	if d.lsp == nil || d.lsp.inst == nil || d.lsp.inst.srv == nil {
		t.Fatal("tab is not attached to a server")
	}
	return d.lsp.inst.srv
}

// stateOf asks the fake server for its state once everything queued for it
// has been written.
func stateOf(t *testing.T, srv *lsp.Server) lsptest.State {
	t.Helper()
	if err := srv.Barrier(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	var st lsptest.State
	if err := srv.Call(ctx, "fake/state", nil, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func methodCount(st lsptest.State, m string) int {
	n := 0
	for _, x := range st.Methods {
		if x == m {
			n++
		}
	}
	return n
}

// serverText is the text of d as its server has it.
func serverText(t *testing.T, d *Doc) string {
	t.Helper()
	return stateOf(t, serverOf(t, d)).Docs[d.lsp.uri].Text
}

func waitProcessGone(t *testing.T, pid int) {
	t.Helper()
	if !canCheckPids {
		return
	}
	deadline := time.Now().Add(10 * time.Second)
	for pidAlive(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("process %d is still running", pid)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func goConfig() map[string]lsptest.Config {
	return map[string]lsptest.Config{"go": {SyncObject: true}}
}

// res collects the one outcome of an asynchronous request.
type res[T any] struct {
	v    T
	err  error
	done bool
}

// --- tests ---

func TestLSPNothingStartsWithoutStartLSP(t *testing.T) {
	e := newEnv(t)
	proj := e.project("p")
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	os.WriteFile(cfg, []byte(lspTOML(t, goConfig(), "")), 0o644)
	ws, _ := e.startWithSettings(cfg, "")
	e.writeFile("p/a.go", "package a\n")
	d, err := ws.OpenFile(filepath.Join(proj, "a.go"))
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 5; i++ {
		e.clock.Advance(time.Second)
		ws.Tick()
	}
	if ws.LSPStarted() || len(ws.lsp.servers) != 0 || d.lsp != nil {
		t.Error("a workspace that did not call StartLSP must start no servers")
	}
	if _, ok := ws.LSPAttached(d); ok {
		t.Error("attached without StartLSP")
	}
}

func TestLSPLazyStartOnlyForShownDocs(t *testing.T) {
	e := newEnv(t)
	pa, pb := e.project("a"), e.project("b")
	fa := e.writeFile("a/a.go", "package a\n")
	fb := e.writeFile("b/b.go", "package b\n")
	ws, _ := e.startLSP(goConfig(), "")
	a, _ := ws.OpenFile(fa)
	b, _ := ws.OpenFile(fb) // active
	e.pump(ws, "the shown tab to attach", e.attached(ws, b))
	if _, ok := ws.LSPAttached(a); ok {
		t.Error("a tab nobody looks at must not start a server")
	}
	if len(ws.lsp.servers) != 1 || ws.lsp.servers[0].root != pb {
		t.Fatalf("servers: %+v", ws.lsp.servers)
	}
	// Showing it (switching to it, or a pane) starts the second one.
	ws.Activate(ws.indexOf(a))
	e.pump(ws, "the second tab to attach", e.attached(ws, a))
	if len(ws.lsp.servers) != 2 {
		t.Errorf("%d servers, want one per project root", len(ws.lsp.servers))
	}
	roots := []string{ws.lsp.servers[0].root, ws.lsp.servers[1].root}
	sort.Strings(roots)
	if roots[0] != pa || roots[1] != pb {
		t.Errorf("roots %v", roots)
	}
	// The initialize request carried the root.
	var init struct{ RootURI string }
	json.Unmarshal(stateOf(t, serverOf(t, a)).InitParams, &init)
	if init.RootURI != lsp.PathToURI(pa) {
		t.Errorf("rootUri = %q, want %q", init.RootURI, lsp.PathToURI(pa))
	}
}

func TestLSPSyncSequenceAndCoalescing(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n\nfunc f() {}\n")
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	srv := serverOf(t, d)
	if got := stateOf(t, srv); got.Docs[d.lsp.uri].Text != "package a\n\nfunc f() {}\n" || got.Docs[d.lsp.uri].Version != 1 {
		t.Fatalf("after open: %+v", got.Docs)
	}

	// A burst of keys: nothing is sent before the 50 ms are up, then one change.
	for i := 0; i < 10; i++ {
		d.Buf.Insert(buffer.Pos{Line: 1, Col: 0}, "x")
		ws.Tick()
	}
	e.clock.Advance(LSPFlushDelay - time.Millisecond)
	ws.Tick()
	if n := methodCount(stateOf(t, srv), "textDocument/didChange"); n != 0 {
		t.Errorf("%d didChange before the delay", n)
	}
	e.clock.Advance(time.Millisecond)
	ws.Tick()
	st := stateOf(t, srv)
	if n := methodCount(st, "textDocument/didChange"); n != 1 {
		t.Errorf("%d didChange after the delay, want 1", n)
	}
	if got := st.Docs[d.lsp.uri].Text; got != text(d) {
		t.Errorf("server text %q, buffer %q", got, text(d))
	}
	if dl, ok := ws.lspDeadline(); ok && !dl.After(e.clock.Now()) {
		t.Error("a deadline is still due after the flush")
	}
	// The next edit schedules the next deadline 50 ms away.
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "// c\n")
	ws.Tick()
	if dl, ok := ws.lspDeadline(); !ok || dl.Sub(e.clock.Now()) != LSPFlushDelay {
		t.Errorf("deadline %v ok=%v, want %v away", dl.Sub(e.clock.Now()), ok, LSPFlushDelay)
	}

	// Save: didSave arrives (the file also autosaves; either way one is enough).
	ws.Save(d)
	ws.Settle()
	e.pump(ws, "didSave", func() bool { return methodCount(stateOf(t, srv), "textDocument/didSave") >= 1 })

	// Close: didClose, and the server's list of documents is empty.
	ws.CloseTab(d)
	st = stateOf(t, srv)
	if len(st.Docs) != 0 || methodCount(st, "textDocument/didClose") != 1 || len(st.Violations) != 0 {
		t.Errorf("after close: docs=%d closes=%d violations=%v", len(st.Docs), methodCount(st, "textDocument/didClose"), st.Violations)
	}
}

// Random edits at random times: whenever the server is brought up to date, its
// text is the buffer's.
func TestLSPServerTextEqualsBufferAfterRandomTyping(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n\nfunc é() {}\n")
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	rnd := rand.New(rand.NewSource(7))
	pieces := []string{"a", "😀", "é", "\n", "x y", "\t", "日本"}
	for i := 0; i < 300; i++ {
		n := d.Buf.LineCount()
		line := rnd.Intn(n)
		l := []rune(d.Buf.Line(line))
		idx := rnd.Intn(len(l) + 1)
		col := len(string(l[:idx]))
		if rnd.Intn(3) == 0 && idx < len(l) {
			end := col + len(string(l[idx]))
			d.Buf.Delete(buffer.Pos{Line: line, Col: col}, buffer.Pos{Line: line, Col: end})
		} else {
			d.Buf.Insert(buffer.Pos{Line: line, Col: col}, pieces[rnd.Intn(len(pieces))])
		}
		ws.Tick()
		e.clock.Advance(time.Duration(rnd.Intn(80)) * time.Millisecond)
		ws.Tick()
		if i%97 == 0 {
			e.clock.Advance(LSPFlushDelay)
			ws.Tick()
			if got := serverText(t, d); got != text(d) {
				t.Fatalf("step %d: server text %q, buffer %q", i, got, text(d))
			}
		}
	}
	ws.Settle()
	e.clock.Advance(LSPFlushDelay)
	ws.Tick()
	srv := serverOf(t, d)
	if got := stateOf(t, srv); got.Docs[d.lsp.uri].Text != text(d) || len(got.Violations) != 0 {
		t.Errorf("final: server text %q, buffer %q, violations %v", got.Docs[d.lsp.uri].Text, text(d), got.Violations)
	}
}

func newGoScratch(e *env, ws *Workspace, body string) *Doc {
	e.t.Helper()
	d := ws.NewScratch()
	ws.SetLanguage(d, ".go")
	d.Buf.Type(body)
	ws.Tick()
	e.step(ws, time.Second) // autosave: the scratch gets its ID
	if d.ID == "" {
		e.t.Fatal("scratch was not written")
	}
	return d
}

func TestLSPScratchMirrorsAreSeparateProjects(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startLSP(goConfig(), "")
	d1 := newGoScratch(e, ws, "package main\n\nfunc a() {}\n")
	d2 := newGoScratch(e, ws, "package main\n\nfunc a() {}\n") // the same name: would clash in one folder
	ws.SetShownDocs([]*Doc{d1, d2})
	e.pump(ws, "both scratches to attach", func() bool {
		_, a := ws.LSPAttached(d1)
		_, b := ws.LSPAttached(d2)
		return a && b
	})
	if len(ws.lsp.servers) != 2 {
		t.Fatalf("%d servers, want one process per scratch", len(ws.lsp.servers))
	}
	for _, d := range []*Doc{d1, d2} {
		mirror := filepath.Join(ws.StateDir(), "lsp", "scratch", d.ID, d.ID+".go")
		if d.lsp.uri != lsp.PathToURI(mirror) {
			t.Errorf("uri %q, want the mirror %q", d.lsp.uri, mirror)
		}
		if got := readFile(t, mirror); got != text(d) {
			t.Errorf("mirror content %q, want %q", got, text(d))
		}
		var init struct{ RootURI string }
		st := stateOf(t, serverOf(t, d))
		json.Unmarshal(st.InitParams, &init)
		if init.RootURI != lsp.PathToURI(filepath.Dir(mirror)) {
			t.Errorf("root %q, want the mirror folder", init.RootURI)
		}
		if len(st.Docs) != 1 {
			t.Errorf("a server holds %d documents: scratches must not share a project", len(st.Docs))
		}
		if st.Docs[d.lsp.uri].Text != text(d) {
			t.Errorf("server text %q", st.Docs[d.lsp.uri].Text)
		}
	}
	if serverOf(t, d1) == serverOf(t, d2) {
		t.Error("two scratches share a server process")
	}
	// The mirror carries neither the pin marker nor the label.
	ws.TogglePin(d1)
	ws.Settle()
	if _, err := os.Stat(filepath.Join(ws.StateDir(), "lsp", "scratch", d1.ID, d1.ID+".go")); err != nil {
		t.Errorf("pinning moved the mirror: %v", err)
	}
	// After the next save the mirror has the new text and the server got didSave.
	d1.Buf.Insert(buffer.Pos{Line: 2, Col: 0}, "// more\n")
	ws.Tick()
	e.step(ws, time.Second)
	mirror := filepath.Join(ws.StateDir(), "lsp", "scratch", d1.ID, d1.ID+".go")
	e.pump(ws, "the mirror to follow the save", func() bool {
		b, _ := os.ReadFile(mirror)
		return string(b) == text(d1)
	})
	e.pump(ws, "didSave", func() bool { return methodCount(stateOf(t, serverOf(t, d1)), "textDocument/didSave") >= 1 })
}

func TestLSPNeverWrittenScratchIsNotSent(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startLSP(goConfig(), "")
	d := ws.NewScratch()
	ws.SetLanguage(d, ".go")
	d.Buf.Type("package x\n")
	ws.Tick()
	if d.ID != "" || len(ws.lsp.servers) != 0 {
		t.Fatalf("id %q servers %d: a scratch without an ID has no mirror to show", d.ID, len(ws.lsp.servers))
	}
	e.step(ws, time.Second) // the autosave gives it an ID
	e.pump(ws, "attach after the first save", e.attached(ws, d))
}

func TestLSPSetLanguageMovesTheScratch(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": {}, "python": {}}, "")
	d := newGoScratch(e, ws, "x = 1\n")
	e.pump(ws, "go attach", e.attached(ws, d))
	goSrv := serverOf(t, d)
	oldURI := d.lsp.uri
	ws.SetLanguage(d, "py")
	e.pump(ws, "python attach", func() bool { k, ok := ws.LSPAttached(d); return ok && k == "python" })
	if d.lsp.uri == oldURI || !strings.HasSuffix(d.lsp.uri, d.ID+".py") {
		t.Errorf("uri %q", d.lsp.uri)
	}
	st := stateOf(t, goSrv)
	if _, open := st.Docs[oldURI]; open || methodCount(st, "textDocument/didClose") != 1 {
		t.Errorf("the old server still has the document: %v %v", st.Docs, st.Methods)
	}
	if got := serverText(t, d); got != "x = 1\n" {
		t.Errorf("python server text %q", got)
	}
	dir := filepath.Join(ws.StateDir(), "lsp", "scratch", d.ID)
	ents, _ := os.ReadDir(dir)
	if len(ents) != 1 || ents[0].Name() != d.ID+".py" {
		t.Errorf("mirror folder: %v", ents)
	}
	// To a language without a server: closed, nothing opened.
	ws.SetLanguage(d, "txt")
	e.pump(ws, "detach", func() bool { _, ok := ws.LSPAttached(d); return !ok })
}

func TestLSPPromoteOpensTheRealFile(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	ws, _ := e.startLSP(goConfig(), "")
	d := newGoScratch(e, ws, "package p\n")
	e.pump(ws, "attach", e.attached(ws, d))
	srv := serverOf(t, d)
	mirrorDir := filepath.Join(ws.StateDir(), "lsp", "scratch", d.ID)
	oldURI := d.lsp.uri
	dest := filepath.Join(e.work, "p", "real.go")
	if err := ws.SaveAs(d, dest); err != nil {
		t.Fatal(err)
	}
	e.pump(ws, "the real file to attach", func() bool { return d.lsp.uri == lsp.PathToURI(dest) && d.lsp.opened && d.lsp.inst != nil })
	if _, ok := stateOf(t, srv).Docs[oldURI]; ok {
		t.Error("the mirror document is still open")
	}
	if got := serverText(t, d); got != "package p\n" {
		t.Errorf("server text %q", got)
	}
	e.pump(ws, "the mirror to be removed", func() bool { _, err := os.Stat(mirrorDir); return err != nil })
}

func TestLSPDeleteRemovesMirrorAndStartupSweeps(t *testing.T) {
	e := newEnv(t)
	// A mirror of a scratch that no longer exists, made before startup.
	ws0 := e.start()
	scratchDir := filepath.Join(ws0.StateDir(), "lsp", "scratch")
	os.MkdirAll(filepath.Join(scratchDir, "gone-1"), 0o755)
	os.WriteFile(filepath.Join(scratchDir, "gone-1", "gone-1.go"), []byte("x"), 0o644)
	ws0.Shutdown()

	ws, _ := e.startLSP(goConfig(), "")
	d := newGoScratch(e, ws, "package m\n")
	e.pump(ws, "attach", e.attached(ws, d))
	e.pump(ws, "the sweep", func() bool { _, err := os.Stat(filepath.Join(scratchDir, "gone-1")); return err != nil })
	live := filepath.Join(scratchDir, d.ID)
	if _, err := os.Stat(live); err != nil {
		t.Fatalf("the live scratch's mirror was swept: %v", err)
	}
	ws.DeleteScratch(d)
	e.pump(ws, "the mirror to be removed", func() bool { _, err := os.Stat(live); return err != nil })
}

func TestLSPIdleServerStopsAfterAMinute(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	srv := serverOf(t, d)
	ws.CloseTab(d)
	if len(ws.lsp.servers) != 1 {
		t.Fatal("the server should wait for a minute")
	}
	closed := e.clock.Now()
	if dl, ok := ws.NextDeadline(); !ok || dl.After(closed.Add(LSPIdleStop)) {
		t.Errorf("NextDeadline %v: the idle stop at %v must be scheduled", dl, closed.Add(LSPIdleStop))
	}
	e.clock.Advance(LSPIdleStop - time.Second)
	ws.Tick()
	if len(ws.lsp.servers) != 1 {
		t.Fatal("stopped too early")
	}
	// A tab opened meanwhile cancels the wait.
	d2, _ := ws.OpenFile(f)
	e.pump(ws, "reattach", e.attached(ws, d2))
	if len(ws.lsp.servers) != 1 || serverOf(t, d2) != srv {
		t.Fatal("the idle server should have been reused")
	}
	ws.CloseTab(d2)
	e.clock.Advance(LSPIdleStop)
	ws.Tick()
	if len(ws.lsp.servers) != 0 {
		t.Fatal("not stopped after a minute")
	}
	select {
	case <-srv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the idle server's process is still running")
	}
}

func crashConfig(t *testing.T, max int) map[string]lsptest.Config {
	return map[string]lsptest.Config{"go": {
		SyncObject: true, CrashOn: "textDocument/didOpen", CrashMax: max,
		CrashState: filepath.Join(t.TempDir(), "crashes"),
	}}
}

func TestLSPCrashRestartsAndReopens(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(crashConfig(t, 1), "")
	d, _ := ws.OpenFile(f)
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 9}, " // edited")
	e.pump(ws, "the restart and reopen", func() bool {
		_, ok := ws.LSPAttached(d)
		return ok && len(ws.lsp.langs["go"].crashes) == 1
	})
	e.clock.Advance(LSPFlushDelay)
	ws.Tick()
	st := stateOf(t, serverOf(t, d))
	if dd := st.Docs[d.lsp.uri]; dd.Text != text(d) || dd.Version < 1 {
		t.Errorf("reopened text %q (version %d), buffer %q", dd.Text, dd.Version, text(d))
	}
	if ws.lsp.langs["go"].stopped {
		t.Error("one crash must not stop the language")
	}
}

func TestLSPFourthCrashStopsUntilRestart(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(crashConfig(t, 4), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "the language to be given up", func() bool { return ws.lsp.langs["go"] != nil && ws.lsp.langs["go"].stopped })
	if !strings.Contains(ws.Status, "stopped (crashed 4 times)") || !strings.Contains(ws.Status, strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")) {
		t.Errorf("status %q", ws.Status)
	}
	// It stays stopped: more ticks start nothing.
	for i := 0; i < 5; i++ {
		ws.Tick()
		time.Sleep(10 * time.Millisecond)
	}
	if ws.lsp.servers[0].inst != nil || ws.lsp.servers[0].pending != nil {
		t.Error("a stopped server was started again")
	}
	info := ws.LSPServers()
	for _, in := range info {
		if in.Key == "go" && (!in.Stopped || in.LastError == "") {
			t.Errorf("server list: %+v", in)
		}
	}
	// "LSP: Restart Servers" brings it back (the fifth process does not crash).
	ws.LSPRestart()
	e.pump(ws, "the restart", e.attached(ws, d))
	if ws.lsp.langs["go"].stopped || len(ws.lsp.langs["go"].crashes) != 0 {
		t.Error("restart should clear the crash history")
	}
}

func TestLSPCrashesSpreadOverTimeDoNotStop(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	// Crashes more than five minutes apart never add up to the limit.
	for i := 0; i < 8; i++ {
		e.pump(ws, "attach", e.attached(ws, d))
		ls := ws.lsp.servers[0]
		ws.lspCrashed(ls, ls.inst, errors.New("test crash"))
		e.clock.Advance(LSPCrashWindow + time.Second)
	}
	e.pump(ws, "attach", e.attached(ws, d))
	if ws.lsp.langs["go"].stopped {
		t.Error("crashes more than five minutes apart must not add up")
	}
	// Four quick ones do.
	for i := 0; i < LSPMaxRestarts+1; i++ {
		e.pump(ws, "attach", e.attached(ws, d))
		ls := ws.lsp.servers[0]
		ws.lspCrashed(ls, ls.inst, errors.New("test crash"))
		e.clock.Advance(time.Second)
	}
	if !ws.lsp.langs["go"].stopped {
		t.Error("four crashes within five minutes should stop the language")
	}
}

func TestLSPHungServerNeverBlocksTypingOrQuit(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	var sb strings.Builder
	for i := 0; i < 2000; i++ {
		sb.WriteString(strings.Repeat("v", 999) + "\n")
	}
	f := e.writeFile("p/big.go", sb.String())
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": {HangAfterInit: true}}, "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	pid := serverOf(t, d).Pid()
	time.Sleep(100 * time.Millisecond) // the sender is now stuck writing the 2 MB open

	var worst time.Duration
	for i := 0; i < 150; i++ {
		start := time.Now()
		d.Buf.Insert(buffer.Pos{Line: i % 100, Col: 0}, "k")
		e.clock.Advance(LSPFlushDelay)
		ws.Tick()
		if el := time.Since(start); el > worst {
			worst = el
		}
	}
	if worst > 250*time.Millisecond {
		t.Errorf("a keystroke plus Tick took %v with a hung server", worst)
	}
	if n := serverOf(t, d).QueueLen(); n > 1 {
		t.Errorf("queue holds %d operations: changes must merge", n)
	}
	// Quit: saved first, then the servers get at most LSPQuitWait in total.
	start := time.Now()
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if el := time.Since(start); el > LSPQuitWait+400*time.Millisecond {
		t.Errorf("Shutdown took %v with a hung server; the limit is %v plus a margin", el, LSPQuitWait)
	}
	if got := readFile(t, f); !strings.Contains(got, "k") {
		t.Error("the text was not saved on quit")
	}
	waitProcessGone(t, pid)
}

func TestLSPQuitWithManyHungServersIsStillBounded(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": {HangAfterInit: true}}, "")
	var pids []int
	var docs []*Doc
	for i := 0; i < 4; i++ {
		e.project(fmt.Sprint("p", i))
		f := e.writeFile(fmt.Sprintf("p%d/a.go", i), "package a\n")
		d, _ := ws.OpenFile(f)
		docs = append(docs, d)
	}
	ws.SetShownDocs(docs)
	e.pump(ws, "all attached", func() bool {
		for _, d := range docs {
			if _, ok := ws.LSPAttached(d); !ok {
				return false
			}
		}
		return true
	})
	for _, d := range docs {
		pids = append(pids, serverOf(t, d).Pid())
	}
	start := time.Now()
	ws.Shutdown()
	if el := time.Since(start); el > LSPQuitWait+500*time.Millisecond {
		t.Errorf("Shutdown with 4 hung servers took %v", el)
	}
	for _, pid := range pids {
		waitProcessGone(t, pid)
	}
}

func TestLSPQuitKillsTheProcessTree(t *testing.T) {
	if !canCheckPids {
		t.Skip("process checks are Unix only")
	}
	e := newEnv(t)
	e.project("p")
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": {SpawnChild: pidFile}}, "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	var child int
	e.pump(ws, "the child's pid", func() bool {
		b, _ := os.ReadFile(pidFile)
		fmt.Sscan(string(b), &child)
		return child > 0
	})
	if !pidAlive(child) {
		t.Fatal("the helper is not running")
	}
	pid := serverOf(t, d).Pid()
	ws.Shutdown()
	waitProcessGone(t, pid)
	waitProcessGone(t, child)
}

func TestLSPNoLeaksAfterShutdown(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	before := runtime.NumGoroutine()
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	d.Buf.Type("// typing\n")
	e.clock.Advance(LSPFlushDelay)
	ws.Tick()
	pid := serverOf(t, d).Pid()
	ws.Shutdown()
	waitProcessGone(t, pid)
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before+1 {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			n := runtime.Stack(buf, true)
			t.Fatalf("goroutines: %d before, %d after Shutdown\n%s", before, runtime.NumGoroutine(), buf[:n])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestLSPSettingsChangeRestartsOnlyTheAffectedServer(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	fg := e.writeFile("p/a.go", "package a\n")
	fp := e.writeFile("p/a.py", "x = 1\n")
	langs := map[string]lsptest.Config{"go": {}, "python": {}}
	ws, cfg := e.startLSP(langs, "")
	g, _ := ws.OpenFile(fg)
	p, _ := ws.OpenFile(fp)
	ws.SetShownDocs([]*Doc{g, p})
	e.pump(ws, "both attached", func() bool {
		_, a := ws.LSPAttached(g)
		_, b := ws.LSPAttached(p)
		return a && b
	})
	goSrv, pySrv := serverOf(t, g), serverOf(t, p)

	// Only [lsp.go] changes.
	toml := lspTOML(t, langs, "") + "[lsp.go.init_options]\nstrict = true\n"
	os.WriteFile(cfg, []byte(toml), 0o644)
	ws.ReloadSettings(true)
	e.pump(ws, "the go server to restart", func() bool {
		s, ok := ws.LSPAttached(g)
		return ok && s == "go" && serverOf(t, g) != goSrv
	})
	select {
	case <-goSrv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the old go server is still running")
	}
	if serverOf(t, p) != pySrv {
		t.Error("the python server was restarted for a change that did not concern it")
	}
	var init struct{ InitializationOptions map[string]any }
	json.Unmarshal(stateOf(t, serverOf(t, g)).InitParams, &init)
	if init.InitializationOptions["strict"] != true {
		t.Errorf("new init options: %v", init.InitializationOptions)
	}
	// Switching a language off stops it and detaches its tabs.
	os.WriteFile(cfg, []byte(strings.Replace(toml, "[lsp.python]", "[lsp.python]\nenabled = false", 1)), 0o644)
	ws.ReloadSettings(true)
	e.pump(ws, "python to detach", func() bool { _, ok := ws.LSPAttached(p); return !ok })
	select {
	case <-pySrv.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the disabled python server is still running")
	}
	if _, ok := ws.LSPAttached(g); !ok {
		t.Error("go lost its server")
	}
}

func TestLSPMissingServerHintOnce(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	t.Setenv("PATH", t.TempDir()) // nothing is installed
	ws.StartLSP()
	t.Cleanup(func() { ws.Shutdown() })
	pyA := e.writeFile("a.py", "x = 1\n")
	pyB := e.writeFile("b.py", "y = 2\n")
	rs := e.writeFile("c.rs", "fn main() {}\n")
	ws.OpenFile(pyA)
	ws.Tick()
	if want := "No Python language server (LSP: Show Servers)"; ws.Status != want {
		t.Fatalf("status %q, want %q", ws.Status, want)
	}
	ws.Status = ""
	ws.Tick()
	ws.OpenFile(pyB)
	ws.Tick()
	if ws.Status != "" {
		t.Errorf("the hint was repeated: %q", ws.Status)
	}
	ws.OpenFile(rs)
	ws.Tick()
	if want := "No Rust language server (LSP: Show Servers)"; ws.Status != want {
		t.Errorf("status %q, want %q", ws.Status, want)
	}
	if len(ws.lsp.servers) == 0 || ws.lsp.servers[0].inst != nil {
		t.Error("no server can be running")
	}
	// The list says so, with this OS's install hint.
	var py LSPServerInfo
	for _, in := range ws.LSPServers() {
		if in.Key == "python" {
			py = in
		}
	}
	if py.Found || py.Hint == "" || !py.Enabled || len(py.Roots) != 0 {
		t.Errorf("python row: %+v", py)
	}
}

func TestLSPDiagnosticsInBytePositions(t *testing.T) {
	for _, enc := range []string{"utf-16", "utf-8"} {
		t.Run(enc, func(t *testing.T) {
			e := newEnv(t)
			e.project("p")
			f := e.writeFile("p/a.go", "x😀y := 1\nz\n")
			col := func(u16, u8 int) int {
				if enc == "utf-8" {
					return u8
				}
				return u16
			}
			uri := lsp.PathToURI(f)
			cfg := lsptest.Config{Encoding: enc, Diagnostics: map[string][]lsp.Diagnostic{uri: {
				{Range: lsp.Range{Start: lsp.Position{Character: col(3, 5)}, End: lsp.Position{Character: col(4, 6)}},
					Severity: 1, Source: "fake", Message: "bad y", Code: json.RawMessage(`"E1"`)},
				{Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 1}}, Severity: 2, Message: "warn"},
				{Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 1}}, Severity: 4, Message: "hint"},
			}}}
			ws, _ := e.startLSP(map[string]lsptest.Config{"go": cfg}, "")
			var changed []*Doc
			ws.SetDiagnosticsChanged(func(d *Doc) { changed = append(changed, d) })
			d, _ := ws.OpenFile(f)
			v := d.Buf.Version()
			e.pump(ws, "diagnostics", func() bool { return len(ws.Diagnostics(d).Items) == 3 })
			got := ws.Diagnostics(d)
			it := got.Items[0]
			if it.Start != (buffer.Pos{Line: 0, Col: 5}) || it.End != (buffer.Pos{Line: 0, Col: 6}) ||
				it.Severity != 1 || it.Message != "bad y" || it.Source != "fake" || it.Code != "E1" {
				t.Errorf("first diagnostic %+v", it)
			}
			if got.Errors != 1 || got.Warnings != 1 || got.Hints != 1 || got.Infos != 0 || got.Version != v {
				t.Errorf("counts %+v (version %d, want %d)", got, got.Version, v)
			}
			if len(changed) == 0 || changed[0] != d {
				t.Error("the diagnostics hook was not called")
			}
			// Closing the tab forgets them.
			ws.CloseTab(d)
			if len(ws.Diagnostics(d).Items) != 0 {
				t.Error("diagnostics stay after the tab closed")
			}
		})
	}
}

func TestLSPToggleForThisTab(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(goConfig(), "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	srv := serverOf(t, d)
	if ws.LSPToggle(d) {
		t.Error("toggle should report off")
	}
	if _, ok := ws.LSPAttached(d); ok || ws.LSPEnabledFor(d) {
		t.Error("still attached after toggling off")
	}
	if _, open := stateOf(t, srv).Docs[lsp.PathToURI(f)]; open {
		t.Error("the server still has the document")
	}
	for i := 0; i < 3; i++ {
		e.clock.Advance(time.Second)
		ws.Tick()
	}
	if _, ok := ws.LSPAttached(d); ok {
		t.Error("reattached by itself")
	}
	if !ws.LSPToggle(d) {
		t.Error("toggle should report on")
	}
	e.pump(ws, "reattach", e.attached(ws, d))
}

func TestLSPSkipsReadOnlyAndHugeBuffers(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	ro := e.writeFile("p/ro.go", "package a\n\xff\xfe\n") // invalid UTF-8: read-only
	huge := filepath.Join(e.work, "p", "huge.go")
	os.WriteFile(huge, []byte(strings.Repeat("// "+strings.Repeat("x", 1000)+"\n", 10500)), 0o644) // 10.5 MiB
	ws, _ := e.startLSP(goConfig(), "")
	r, _ := ws.OpenFile(ro)
	h, _ := ws.OpenFile(huge)
	if !r.ReadOnly() {
		t.Fatal("the test file should open read-only")
	}
	ws.SetShownDocs([]*Doc{r, h})
	for i := 0; i < 5; i++ {
		ws.Tick()
		time.Sleep(10 * time.Millisecond)
	}
	if len(ws.lsp.servers) != 0 {
		t.Errorf("%d servers for a read-only and a huge buffer", len(ws.lsp.servers))
	}
	// A buffer that grows past the limit while open is dropped from the server.
	ok := e.writeFile("p/ok.go", "package a\n")
	d, _ := ws.OpenFile(ok)
	e.pump(ws, "attach", e.attached(ws, d))
	d.Buf.Insert(buffer.Pos{Line: 1, Col: 0}, strings.Repeat(strings.Repeat("y", 1000)+"\n", LSPMaxDocBytes/1000+10))
	ws.Tick() // notices the edit
	e.clock.Advance(LSPFlushDelay)
	ws.Tick()
	if _, attached := ws.LSPAttached(d); attached {
		t.Error("a buffer over 10 MiB must be taken off the server")
	}
}

func TestLSPStderrAndLogFile(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package a\n")
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": {StderrText: "gopls says hi"}}, "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))
	log := filepath.Join(ws.StateDir(), "lsp", "go.log")
	e.pump(ws, "the log", func() bool {
		b, _ := os.ReadFile(log)
		return strings.Contains(string(b), "gopls says hi") && strings.Contains(string(b), "starting ")
	})
	var row LSPServerInfo
	for _, in := range ws.LSPServers() {
		if in.Key == "go" {
			row = in
		}
	}
	if row.LogPath != log || !row.Found || len(row.Roots) != 1 {
		t.Errorf("go row: %+v", row)
	}
}

func TestLSPRequestsFlushConvertAndDropStale(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "x😀y := 1\nfoo\n")
	cfg := lsptest.Config{
		Responses: map[string]json.RawMessage{
			// "y" is UTF-16 column 3..4 on line 0.
			"textDocument/hover":      json.RawMessage(`{"contents":{"kind":"markdown","value":"**y** int"},"range":{"start":{"line":0,"character":3},"end":{"line":0,"character":4}}}`),
			"textDocument/definition": nil,
			"textDocument/completion": json.RawMessage(`{"isIncomplete":true,"items":[{"label":"foo","kind":3,"detail":"func()","insertTextFormat":2,"textEdit":{"range":{"start":{"line":1,"character":0},"end":{"line":1,"character":2}},"newText":"foo()"},"additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import x\n"}]}]}`),
		},
		DelayMS: map[string]int{"textDocument/definition": 300},
	}
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": cfg}, "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "attach", e.attached(ws, d))

	// Hover: the doc is edited but not yet flushed; the request must carry the
	// new text, and the answer converts back to byte columns (relative to the
	// text the request carried).
	d.Buf.Insert(buffer.Pos{Line: 1, Col: 3}, "!")
	var hover res[*LSPHover]
	ws.RequestHover(d, buffer.Pos{Line: 0, Col: 5}, func(h *LSPHover, err error) { hover = res[*LSPHover]{h, err, true} })
	e.pump(ws, "hover", func() bool { return hover.done })
	if hover.err != nil || hover.v == nil || !strings.Contains(hover.v.Text, "int") {
		t.Fatalf("hover: %+v", hover)
	}
	if r := hover.v.Range; r == nil || r.Start != (buffer.Pos{Line: 0, Col: 5}) || r.End != (buffer.Pos{Line: 0, Col: 6}) {
		t.Errorf("hover range %+v, want bytes 5..6", r)
	}
	if got := serverText(t, d); got != text(d) {
		t.Errorf("the server did not have the edited text when asked: %q vs %q", got, text(d))
	}

	// Completion converts edits and is delivered even if the tab was edited since.
	var comp res[*LSPCompletion]
	ws.RequestCompletion(d, buffer.Pos{Line: 1, Col: 2}, func(c *LSPCompletion, err error) { comp = res[*LSPCompletion]{c, err, true} })
	d.Buf.Insert(buffer.Pos{Line: 1, Col: 0}, "_")
	e.pump(ws, "completion", func() bool { return comp.done })
	if comp.err != nil || comp.v == nil || len(comp.v.Items) != 1 || !comp.v.Incomplete {
		t.Fatalf("completion: %+v", comp)
	}
	it := comp.v.Items[0]
	if it.Label != "foo" || !it.Snippet || it.Edit == nil || it.Edit.NewText != "foo()" ||
		it.Edit.Range != (LSPRange{Start: buffer.Pos{Line: 1, Col: 0}, End: buffer.Pos{Line: 1, Col: 2}}) ||
		len(it.Additional) != 1 || it.Additional[0].NewText != "import x\n" {
		t.Errorf("completion item %+v", it)
	}
	if comp.v.Version == d.Buf.Version() {
		t.Error("the completion should carry the (older) version it was asked at")
	}
	if len(comp.v.Triggers) != 1 || comp.v.Triggers[0] != "." {
		t.Errorf("triggers %v", comp.v.Triggers)
	}

	// Definition: slow answer, tab edited meanwhile -> stale.
	var def res[[]LSPTarget]
	ws.RequestDefinition(d, buffer.Pos{Line: 0, Col: 0}, func(ts []LSPTarget, err error) { def = res[[]LSPTarget]{ts, err, true} })
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, " ")
	e.pump(ws, "definition", func() bool { return def.done })
	if def.err != ErrStale {
		t.Errorf("definition err = %v, want ErrStale", def.err)
	}

	// Closed meanwhile.
	var def2 res[[]LSPTarget]
	ws.RequestDefinition(d, buffer.Pos{}, func(ts []LSPTarget, err error) { def2 = res[[]LSPTarget]{ts, err, true} })
	ws.CloseTab(d)
	e.pump(ws, "definition after close", func() bool { return def2.done })
	if def2.err != ErrDocClosed {
		t.Errorf("err = %v, want ErrDocClosed", def2.err)
	}
	// No server: an error, delivered later on the UI goroutine.
	var none res[*LSPHover]
	d3 := ws.NewScratch()
	ws.RequestHover(d3, buffer.Pos{}, func(h *LSPHover, err error) { none = res[*LSPHover]{h, err, true} })
	if none.done {
		t.Error("the callback ran inside the call")
	}
	e.pump(ws, "no-server error", func() bool { return none.done })
	if none.err != ErrNoServer {
		t.Errorf("err = %v, want ErrNoServer", none.err)
	}
}

func TestLSPDefinitionMapsMirrorsAndFiles(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	other := e.writeFile("p/other.go", "package a\nfunc 日本() {}\n")
	ws, _ := e.startLSP(goConfig(), "")
	sc := newGoScratch(e, ws, "package main\n")
	// Which scratch the server will point into: its own mirror, and a real file.
	mirror := filepath.Join(ws.StateDir(), "lsp", "scratch", sc.ID, sc.ID+".go")
	locs := []lsp.Location{
		{URI: lsp.PathToURI(mirror), Range: lsp.Range{Start: lsp.Position{Line: 0, Character: 8}, End: lsp.Position{Line: 0, Character: 12}}},
		{URI: lsp.PathToURI(other), Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 5}, End: lsp.Position{Line: 1, Character: 7}}},
		{URI: "untitled:x", Range: lsp.Range{}},
	}
	e.pump(ws, "attach", e.attached(ws, sc))
	t1, ok := ws.LSPLocate(locs[0], lsp.UTF16)
	if !ok || t1.Doc != sc || t1.ScratchID != sc.ID || t1.Start != (buffer.Pos{Line: 0, Col: 8}) || t1.LineText != "package main" {
		t.Errorf("mirror target %+v", t1)
	}
	t2, ok := ws.LSPLocate(locs[1], lsp.UTF16)
	// "func 日本() {}": 日本 is columns 5..7 in UTF-16 and bytes 5..11.
	if !ok || !lsp.SamePath(t2.Path, other) || t2.Doc != nil || t2.ScratchID != "" || t2.Start.Col != 5 || t2.End.Col != 11 || !strings.Contains(t2.LineText, "日本") {
		t.Errorf("file target %+v", t2)
	}
	// A mirror of a scratch whose tab is closed maps to its pool file.
	ws.CloseTab(sc)
	t3, ok := ws.LSPLocate(locs[0], lsp.UTF16)
	poolFile, _ := ws.Pool().Get(sc.ID)
	if !ok || t3.Doc != nil || t3.Path != poolFile.Path {
		t.Errorf("closed scratch target %+v, want pool file %q", t3, poolFile.Path)
	}
	if _, ok := ws.LSPLocate(locs[2], lsp.UTF16); ok {
		t.Error("a non-file URI cannot be opened")
	}
	// A scratch that no longer exists is skipped.
	gone := lsp.Location{URI: lsp.PathToURI(filepath.Join(ws.StateDir(), "lsp", "scratch", "nope", "nope.go"))}
	if _, ok := ws.LSPLocate(gone, lsp.UTF16); ok {
		t.Error("a mirror of a missing scratch should not resolve")
	}
}
