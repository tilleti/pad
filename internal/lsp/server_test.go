package lsp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// events collects what a Server reports.
type events struct {
	mu    sync.Mutex
	diags []lsp.DiagnosticsUpdate
	msgs  []string
	exits []error
}

func (e *events) cb() lsp.Callbacks {
	return lsp.Callbacks{
		Diagnostics: func(u lsp.DiagnosticsUpdate) { e.mu.Lock(); e.diags = append(e.diags, u); e.mu.Unlock() },
		Message:     func(l int, t string) { e.mu.Lock(); e.msgs = append(e.msgs, fmt.Sprint(l, ":", t)); e.mu.Unlock() },
		Exit:        func(err error) { e.mu.Lock(); e.exits = append(e.exits, err); e.mu.Unlock() },
	}
}

func (e *events) lastDiag() (lsp.DiagnosticsUpdate, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.diags) == 0 {
		return lsp.DiagnosticsUpdate{}, false
	}
	return e.diags[len(e.diags)-1], true
}

func (e *events) numExits() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.exits)
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func startFake(t *testing.T, cfg lsptest.Config, ev *events, mod func(*lsp.ServerOptions)) *lsp.Server {
	t.Helper()
	b, _ := json.Marshal(cfg)
	opt := lsp.ServerOptions{
		Name:    "fake",
		Command: []string{os.Args[0]},
		Env:     []string{lsptest.EnvVar + "=1", lsptest.EnvConfig + "=" + string(b)},
		RootURI: "file:///proj",
		Log:     lsp.NewLog(filepath.Join(t.TempDir(), "fake.log"), 0),
	}
	if ev != nil {
		opt.Callbacks = ev.cb()
	}
	if mod != nil {
		mod(&opt)
	}
	t.Cleanup(opt.Log.Close) // runs after Kill (cleanups run last-in first-out), before the temp folder goes
	srv, err := lsp.StartServer(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Kill)
	return srv
}

func fakeState(t *testing.T, srv *lsp.Server) lsptest.State {
	t.Helper()
	if err := srv.Barrier(); err != nil {
		t.Fatal(err)
	}
	var st lsptest.State
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Call(ctx, "fake/state", nil, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func count(methods []string, m string) int {
	n := 0
	for _, x := range methods {
		if x == m {
			n++
		}
	}
	return n
}

func TestServerSyncSequenceAndText(t *testing.T) {
	srv := startFake(t, lsptest.Config{Sync: "incremental", SyncObject: true}, nil, nil)
	uri := "file:///proj/a.go"
	lines := []string{"package a", "", "func f() {}"}
	srv.Open(uri, "go", 1, lines)
	for i := 0; i < 100; i++ {
		lines = append([]string(nil), lines...)
		lines[1] = strings.Repeat("x", i)
		srv.Change(uri, uint64(i+2), lines)
	}
	srv.Save(uri, 200, lines)
	st := fakeState(t, srv)
	if got := st.Docs[uri].Text; got != strings.Join(lines, "\n") {
		t.Errorf("server text %q, want %q", got, strings.Join(lines, "\n"))
	}
	if len(st.Violations) != 0 {
		t.Errorf("violations: %v", st.Violations)
	}
	if n := count(st.Methods, "textDocument/didChange"); n > 100 || n < 1 {
		t.Errorf("%d didChange", n)
	}
	if count(st.Methods, "textDocument/didSave") != 1 || count(st.Methods, "textDocument/didOpen") != 1 {
		t.Errorf("methods: %v", st.Methods)
	}
	srv.Close(uri)
	st = fakeState(t, srv)
	if _, ok := st.Docs[uri]; ok || count(st.Methods, "textDocument/didClose") != 1 {
		t.Errorf("after close: docs=%v methods=%v", st.Docs, st.Methods)
	}
	// Methods arrive in the order they were queued.
	var order []string
	for _, m := range st.Methods {
		if strings.HasPrefix(m, "textDocument/did") {
			order = append(order, strings.TrimPrefix(m, "textDocument/did"))
		}
	}
	if order[0] != "Open" || order[len(order)-1] != "Close" || order[len(order)-2] != "Save" {
		t.Errorf("order: %v", order)
	}
}

// A server that stops reading must not cost unbounded memory or block the
// caller: the queue merges changes.
func TestServerStuckQueueCollapsesChanges(t *testing.T) {
	srv := startFake(t, lsptest.Config{HangAfterInit: true}, nil, nil)
	uri := "file:///proj/big.txt"
	// A text far bigger than a pipe buffer blocks the sender inside the write.
	big := make([]string, 2000)
	for i := range big {
		big[i] = strings.Repeat("y", 1000)
	}
	srv.Open(uri, "text", 1, big)
	waitFor(t, "sender to take the open", func() bool { return srv.QueueLen() == 0 })
	time.Sleep(50 * time.Millisecond) // it is now blocked writing

	start := time.Now()
	for i := 0; i < 5000; i++ {
		lines := append([]string(nil), big...)
		lines[0] = fmt.Sprint(i)
		srv.Change(uri, uint64(i+2), lines)
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("queueing 5000 changes took %v", d)
	}
	if n := srv.QueueLen(); n != 1 {
		t.Errorf("queue holds %d operations, want 1 merged change", n)
	}
	// Killing frees the stuck sender; nothing hangs.
	done := make(chan struct{})
	go func() { srv.Kill(); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Kill did not finish")
	}
}

func TestServerDiagnosticsBytePositions(t *testing.T) {
	uri := "file:///proj/u.go"
	for _, enc := range []string{"utf-16", "utf-8"} {
		t.Run(enc, func(t *testing.T) {
			col := func(utf16, utf8 int) int {
				if enc == "utf-8" {
					return utf8
				}
				return utf16
			}
			// "x😀y": x is 1 byte/1 unit, the emoji 4 bytes/2 units.
			cfg := lsptest.Config{Encoding: enc, Diagnostics: map[string][]lsp.Diagnostic{uri: {{
				Range:    lsp.Range{Start: lsp.Position{Line: 0, Character: col(3, 5)}, End: lsp.Position{Line: 0, Character: col(4, 6)}},
				Severity: lsp.SeverityWarning, Source: "fake", Message: "bad y", Code: json.RawMessage(`"E1"`),
			}, {
				Range:   lsp.Range{Start: lsp.Position{Line: 1, Character: 0}, End: lsp.Position{Line: 1, Character: col(1, 2)}},
				Message: "second", Code: json.RawMessage(`42`),
			}}}}
			ev := &events{}
			srv := startFake(t, cfg, ev, nil)
			srv.Open(uri, "go", 7, []string{"x😀y", "é=1"})
			waitFor(t, "diagnostics", func() bool { _, ok := ev.lastDiag(); return ok })
			u, _ := ev.lastDiag()
			if u.URI != uri || u.Tag != 7 || len(u.Items) != 2 {
				t.Fatalf("update %+v", u)
			}
			d := u.Items[0]
			if d.Range.Start != (lsp.BytePos{Line: 0, Col: 5}) || d.Range.End != (lsp.BytePos{Line: 0, Col: 6}) {
				t.Errorf("range %+v", d.Range)
			}
			if d.Severity != lsp.SeverityWarning || d.Message != "bad y" || d.Source != "fake" || d.Code != "E1" {
				t.Errorf("item %+v", d)
			}
			// No severity counts as an error; é is 2 bytes, 1 unit.
			if d2 := u.Items[1]; d2.Severity != lsp.SeverityError || d2.Code != "42" || d2.Range.End != (lsp.BytePos{Line: 1, Col: 2}) {
				t.Errorf("second %+v", d2)
			}
		})
	}
}

// Diagnostics refer to the version the server saw: the tag of that version
// comes back, not the newest one.
func TestServerDiagnosticsTagFollowsVersion(t *testing.T) {
	uri := "file:///proj/v.go"
	cfg := lsptest.Config{Diagnostics: map[string][]lsp.Diagnostic{uri: {{
		Range: lsp.Range{End: lsp.Position{Character: 1}}, Message: "m"}}}}
	ev := &events{}
	srv := startFake(t, cfg, ev, nil)
	srv.Open(uri, "go", 10, []string{"a"})
	waitFor(t, "first", func() bool { u, ok := ev.lastDiag(); return ok && u.Tag == 10 })
	srv.Change(uri, 11, []string{"ab"})
	waitFor(t, "second", func() bool { u, ok := ev.lastDiag(); return ok && u.Tag == 11 })
}

func TestServerPullDiagnostics(t *testing.T) {
	uri := "file:///proj/p.go"
	cfg := lsptest.Config{PullDiagnostics: true, Diagnostics: map[string][]lsp.Diagnostic{uri: {{
		Range: lsp.Range{End: lsp.Position{Character: 1}}, Message: "pulled"}}}}
	ev := &events{}
	// The fake also pushes after each change; pulled ones arrive on top.
	srv := startFake(t, cfg, ev, func(o *lsp.ServerOptions) { o.PullDelay = 20 * time.Millisecond })
	srv.Open(uri, "go", 1, []string{"a"})
	waitFor(t, "a pulled diagnostic", func() bool {
		ev.mu.Lock()
		defer ev.mu.Unlock()
		return len(ev.diags) >= 2
	})
	if u, _ := ev.lastDiag(); len(u.Items) != 1 || u.Items[0].Message != "pulled" {
		t.Errorf("update %+v", u)
	}
}

func TestServerRequestFlushesFirst(t *testing.T) {
	srv := startFake(t, lsptest.Config{}, nil, nil)
	uri := "file:///proj/r.go"
	srv.Open(uri, "go", 1, []string{"one"})
	srv.Change(uri, 2, []string{"two"})
	var st lsptest.State
	errc := make(chan error, 1)
	// The request carries the newest text; the server must have it when the
	// request arrives.
	srv.Request(uri, 3, []string{"three"}, 5*time.Second, func(ctx context.Context, c *lsp.Client) error {
		return c.Call(ctx, "fake/state", nil, &st)
	}, func(err error) { errc <- err })
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
	if st.Docs[uri].Text != "three" {
		t.Errorf("server text at request time: %q", st.Docs[uri].Text)
	}
	// A request for a document the server does not have.
	srv.Request("file:///proj/none.go", 1, []string{""}, time.Second, nil, func(err error) { errc <- err })
	if err := <-errc; err != lsp.ErrDocNotOpen {
		t.Errorf("err = %v, want ErrDocNotOpen", err)
	}
}

func TestServerRequestTimeout(t *testing.T) {
	srv := startFake(t, lsptest.Config{DelayMS: map[string]int{"textDocument/hover": 3000}}, nil, nil)
	uri := "file:///proj/t.go"
	srv.Open(uri, "go", 1, []string{"a"})
	errc := make(chan error, 1)
	start := time.Now()
	srv.Request(uri, 1, []string{"a"}, 100*time.Millisecond, func(ctx context.Context, c *lsp.Client) error {
		_, err := c.Hover(ctx, uri, lsp.Position{})
		return err
	}, func(err error) { errc <- err })
	err := <-errc
	if err != context.DeadlineExceeded || time.Since(start) > 2*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

func TestServerMessagesAndConfiguration(t *testing.T) {
	cfg := lsptest.Config{AfterInitialized: []lsptest.Outgoing{
		{Method: "window/showMessage", Params: json.RawMessage(`{"type":1,"message":"boom"}`)},
		{Method: "window/showMessage", Params: json.RawMessage(`{"type":3,"message":"fyi"}`)},
		{Method: "window/logMessage", Params: json.RawMessage(`{"type":4,"message":"chatter"}`)},
		{Method: "workspace/configuration", Request: true,
			Params: json.RawMessage(`{"items":[{"section":"python.analysis"},{"section":"other"},{}]}`)},
	}}
	ev := &events{}
	logPath := filepath.Join(t.TempDir(), "x.log")
	srv := startFake(t, cfg, ev, func(o *lsp.ServerOptions) {
		o.InitOptions = map[string]any{"python": map[string]any{"analysis": map[string]any{"strict": true}}}
		o.Log = lsp.NewLog(logPath, 0)
	})
	waitFor(t, "the error message", func() bool { ev.mu.Lock(); defer ev.mu.Unlock(); return len(ev.msgs) > 0 })
	waitFor(t, "the configuration reply", func() bool { return len(fakeState(t, srv).Replies) == 1 })
	st := fakeState(t, srv)
	ev.mu.Lock()
	msgs := append([]string(nil), ev.msgs...)
	ev.mu.Unlock()
	if len(msgs) != 1 || msgs[0] != "1:boom" {
		t.Errorf("status messages %v: only errors and warnings", msgs)
	}
	var rep struct{ Result []json.RawMessage }
	json.Unmarshal(st.Replies[0], &rep)
	if len(rep.Result) != 3 || string(rep.Result[0]) != `{"strict":true}` || string(rep.Result[1]) != "null" ||
		!strings.Contains(string(rep.Result[2]), `"python"`) {
		t.Errorf("configuration answers: %s", st.Replies[0])
	}
	var init struct {
		InitializationOptions map[string]any
		RootURI               string
		WorkspaceFolders      []struct{ URI, Name string }
	}
	json.Unmarshal(st.InitParams, &init)
	if init.InitializationOptions["python"] == nil || init.RootURI != "file:///proj" ||
		len(init.WorkspaceFolders) != 1 || init.WorkspaceFolders[0].Name != "proj" {
		t.Errorf("initialize params: %s", st.InitParams)
	}
	srv.Kill()
	b, _ := os.ReadFile(logPath)
	if !strings.Contains(string(b), "chatter") || !strings.Contains(string(b), "fyi") {
		t.Errorf("log lacks info and log messages:\n%s", b)
	}
}

func TestServerStderrGoesToLog(t *testing.T) {
	logPath := filepath.Join(t.TempDir(), "err.log")
	srv := startFake(t, lsptest.Config{StderrText: "hello from stderr"}, nil, func(o *lsp.ServerOptions) {
		o.Log = lsp.NewLog(logPath, 0)
	})
	waitFor(t, "stderr in the log", func() bool {
		b, _ := os.ReadFile(logPath)
		return strings.Contains(string(b), "hello from stderr")
	})
	srv.Kill()
}

func TestServerCrashIsReportedOnce(t *testing.T) {
	ev := &events{}
	srv := startFake(t, lsptest.Config{CrashOn: "textDocument/didOpen"}, ev, nil)
	srv.Open("file:///proj/c.go", "go", 1, []string{"a"})
	waitFor(t, "the exit report", func() bool { return ev.numExits() == 1 })
	select {
	case <-srv.Done():
	case <-time.After(5 * time.Second):
		t.Fatal("process not reaped")
	}
	// Calls after the crash fail instead of hanging.
	errc := make(chan error, 1)
	srv.Request("file:///proj/c.go", 2, []string{"b"}, time.Second, func(context.Context, *lsp.Client) error { return nil }, func(err error) { errc <- err })
	select {
	case err := <-errc:
		if err == nil {
			t.Error("request after a crash should fail")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("request after a crash hangs")
	}
	srv.Kill()
	srv.Kill() // idempotent
	time.Sleep(50 * time.Millisecond)
	if ev.numExits() != 1 {
		t.Errorf("%d exit reports", ev.numExits())
	}
}

func TestServerKillIsNotACrash(t *testing.T) {
	ev := &events{}
	srv := startFake(t, lsptest.Config{}, ev, nil)
	srv.Kill()
	time.Sleep(100 * time.Millisecond)
	if ev.numExits() != 0 {
		t.Error("Kill must not be reported as a crash")
	}
}

func TestServerShutdownPolite(t *testing.T) {
	ev := &events{}
	srv := startFake(t, lsptest.Config{}, ev, nil)
	srv.Open("file:///proj/s.go", "go", 1, []string{"a"})
	start := time.Now()
	srv.Shutdown(2 * time.Second)
	if d := time.Since(start); d > time.Second {
		t.Errorf("polite shutdown took %v", d)
	}
	select {
	case <-srv.Done():
	default:
		t.Error("process still running")
	}
	if ev.numExits() != 0 {
		t.Error("a shutdown is not a crash")
	}
}

func TestServerShutdownHungIsBounded(t *testing.T) {
	srv := startFake(t, lsptest.Config{HangAfterInit: true}, nil, nil)
	uri := "file:///proj/h.txt"
	big := make([]string, 2000)
	for i := range big {
		big[i] = strings.Repeat("z", 1000)
	}
	srv.Open(uri, "text", 1, big) // the sender is stuck in this write
	time.Sleep(100 * time.Millisecond)
	start := time.Now()
	srv.Shutdown(300 * time.Millisecond)
	if d := time.Since(start); d > 900*time.Millisecond {
		t.Errorf("shutdown of a hung server took %v", d)
	}
	select {
	case <-srv.Done():
	default:
		t.Error("the hung process is still running")
	}
}

func TestStartServerInitTimeout(t *testing.T) {
	b, _ := json.Marshal(lsptest.Config{DelayMS: map[string]int{"initialize": 5000}})
	start := time.Now()
	_, err := lsp.StartServer(lsp.ServerOptions{
		Command: []string{os.Args[0]}, Env: []string{lsptest.EnvVar + "=1", lsptest.EnvConfig + "=" + string(b)},
		InitTimeout: 200 * time.Millisecond,
	})
	if err == nil || time.Since(start) > 3*time.Second {
		t.Errorf("err = %v after %v", err, time.Since(start))
	}
}

func TestStartServerMissingProgram(t *testing.T) {
	if _, err := lsp.StartServer(lsp.ServerOptions{Command: []string{filepath.Join(t.TempDir(), "nope")}}); err == nil {
		t.Error("starting a missing program should fail")
	}
	if _, err := lsp.StartServer(lsp.ServerOptions{}); err == nil {
		t.Error("an empty command should fail")
	}
}

func TestProcessCloseUnblocksRead(t *testing.T) {
	b, _ := json.Marshal(lsptest.Config{})
	p, err := lsp.StartProcess(lsp.ProcessOptions{Command: []string{os.Args[0]},
		Env: []string{lsptest.EnvVar + "=1", lsptest.EnvConfig + "=" + string(b)}})
	if err != nil {
		t.Fatal(err)
	}
	defer p.Kill()
	read := make(chan error, 1)
	go func() { _, err := p.Read(make([]byte, 10)); read <- err }()
	time.Sleep(50 * time.Millisecond)
	p.Close()
	p.Close() // idempotent
	select {
	case err := <-read:
		if err == nil {
			t.Error("Read should fail after Close")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Close did not unblock Read")
	}
	if _, err := p.Write([]byte("x")); err == nil {
		t.Error("Write after Close should fail")
	}
}
