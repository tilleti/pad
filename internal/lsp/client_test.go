package lsp_test

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand"
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// TestMain lets the test binary act as the fake language server when it is
// started by lsptest.StartProcess.
func TestMain(m *testing.M) {
	lsptest.MaybeRunServer()
	os.Exit(m.Run())
}

func ctxT(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

// startInProcess runs a fake server over a pipe and returns an initialized client.
func startInProcess(t *testing.T, cfg lsptest.Config, h lsp.Handlers) *lsp.Client {
	t.Helper()
	srv := lsptest.New(cfg)
	c := lsp.NewClient(srv.Pipe(), h)
	if err := c.Start(ctxT(t), lsp.StartParams{RootURI: "file:///proj", ProcessID: 42}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func serverState(t *testing.T, c *lsp.Client) lsptest.State {
	t.Helper()
	var st lsptest.State
	if err := c.Call(ctxT(t), "fake/state", nil, &st); err != nil {
		t.Fatal(err)
	}
	return st
}

func TestInitializeNegotiation(t *testing.T) {
	tests := []struct {
		name string
		cfg  lsptest.Config
		want lsp.Encoding
	}{
		{"server picks utf-8", lsptest.Config{Encoding: "utf-8"}, lsp.UTF8},
		{"server picks utf-16", lsptest.Config{Encoding: "utf-16"}, lsp.UTF16},
		{"server omits the answer", lsptest.Config{}, lsp.UTF16},
		{"server answers something unknown", lsptest.Config{Encoding: "utf-32"}, lsp.UTF16},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := startInProcess(t, tc.cfg, lsp.Handlers{})
			if c.Encoding != tc.want {
				t.Fatalf("encoding = %v, want %v", c.Encoding, tc.want)
			}
			if c.ServerName != "fake" {
				t.Errorf("server name %q", c.ServerName)
			}
			caps := c.Capabilities
			if !caps.HoverProvider || !caps.DefinitionProvider || !caps.CompletionProvider ||
				len(caps.CompletionTriggers) != 1 || caps.CompletionTriggers[0] != "." || caps.Sync != lsp.SyncIncremental {
				t.Errorf("capabilities: %+v", caps)
			}
			st := serverState(t, c)
			if !contains(st.Methods, "initialize") || !contains(st.Methods, "initialized") {
				t.Errorf("methods: %v", st.Methods)
			}
			var ip struct {
				ProcessID    int
				RootURI      string
				Capabilities struct {
					General struct{ PositionEncodings []string }
				}
			}
			json.Unmarshal(st.InitParams, &ip)
			if ip.ProcessID != 42 || ip.RootURI != "file:///proj" ||
				strings.Join(ip.Capabilities.General.PositionEncodings, ",") != "utf-8,utf-16" {
				t.Errorf("initialize params: %s", st.InitParams)
			}
		})
	}
}

func contains(s []string, v string) bool {
	for _, x := range s {
		if x == v {
			return true
		}
	}
	return false
}

func TestInitializeCapabilityShapes(t *testing.T) {
	c := startInProcess(t, lsptest.Config{
		Sync: "full", SyncObject: true, SaveIncludeText: true, PullDiagnostics: true,
		Capabilities: map[string]json.RawMessage{
			"hoverProvider":      json.RawMessage(`false`),
			"definitionProvider": json.RawMessage(`{"workDoneProgress":true}`),
			"completionProvider": json.RawMessage(`{}`),
		},
	}, lsp.Handlers{})
	want := lsp.ServerCapabilities{Sync: lsp.SyncFull, SyncSave: true, SaveIncludeText: true,
		DefinitionProvider: true, CompletionProvider: true, DiagnosticProvider: true}
	got := c.Capabilities
	if got.Sync != want.Sync || got.SyncSave != want.SyncSave || got.SaveIncludeText != want.SaveIncludeText ||
		got.HoverProvider || got.DefinitionProvider != true || got.CompletionProvider != true || got.DiagnosticProvider != true {
		t.Fatalf("got %+v", got)
	}
}

func TestInitializeFailures(t *testing.T) {
	t.Run("server error", func(t *testing.T) {
		srv := lsptest.New(lsptest.Config{Errors: map[string]*lsp.Error{"initialize": {Code: -32002, Message: "no thanks"}}})
		c := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
		err := c.Start(ctxT(t), lsp.StartParams{})
		var e *lsp.Error
		if !errors.As(err, &e) || e.Code != -32002 {
			t.Fatalf("got %v", err)
		}
		<-c.Conn().Done() // Start closed the connection
	})
	t.Run("timeout", func(t *testing.T) {
		srv := lsptest.New(lsptest.Config{DelayMS: map[string]int{"initialize": 5000}})
		c := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
		start := time.Now()
		err := c.Start(ctxT(t), lsp.StartParams{Timeout: 100 * time.Millisecond})
		if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 3*time.Second {
			t.Fatalf("got %v after %v", err, time.Since(start))
		}
		<-c.Conn().Done()
	})
	t.Run("server dies during initialize", func(t *testing.T) {
		srv := lsptest.New(lsptest.Config{CrashOn: "initialize"})
		c := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
		if err := c.Start(ctxT(t), lsp.StartParams{}); !errors.Is(err, lsp.ErrClosed) {
			t.Fatalf("got %v", err)
		}
	})
}

func TestRequestsAnswered(t *testing.T) {
	loc := `{"uri":"file:///x.go","range":{"start":{"line":1,"character":0},"end":{"line":1,"character":3}}}`
	c := startInProcess(t, lsptest.Config{Responses: map[string]json.RawMessage{
		"textDocument/hover":      json.RawMessage(`{"contents":{"kind":"markdown","value":"**f**"}}`),
		"textDocument/definition": json.RawMessage(`[` + loc + `]`),
		"textDocument/completion": json.RawMessage(`{"isIncomplete":true,"items":[{"label":"foo","kind":3}]}`),
	}}, lsp.Handlers{})
	h, err := c.Hover(ctxT(t), "file:///a.go", lsp.Position{})
	if err != nil || h.Text() != "**f**" {
		t.Fatalf("hover %v %v", h, err)
	}
	defs, err := c.Definition(ctxT(t), "file:///a.go", lsp.Position{})
	if err != nil || len(defs) != 1 || defs[0].URI != "file:///x.go" {
		t.Fatalf("definition %v %v", defs, err)
	}
	comp, err := c.Completion(ctxT(t), "file:///a.go", lsp.Position{})
	if err != nil || !comp.IsIncomplete || comp.Items[0].Label != "foo" {
		t.Fatalf("completion %v %v", comp, err)
	}
	// Unscripted answers are null.
	c2 := startInProcess(t, lsptest.Config{}, lsp.Handlers{})
	if h, err := c2.Hover(ctxT(t), "file:///a.go", lsp.Position{}); err != nil || h != nil {
		t.Fatalf("null hover: %v %v", h, err)
	}
	if d, err := c2.Definition(ctxT(t), "file:///a.go", lsp.Position{}); err != nil || d != nil {
		t.Fatalf("null definition: %v %v", d, err)
	}
	// A method the server lacks is an error with the code.
	err = c2.Call(ctxT(t), "textDocument/rename", nil, nil)
	var e *lsp.Error
	if !errors.As(err, &e) || e.Code != lsp.CodeMethodNotFound {
		t.Fatalf("got %v", err)
	}
	// Scripted error.
	c3 := startInProcess(t, lsptest.Config{Errors: map[string]*lsp.Error{"textDocument/hover": {Code: -32801, Message: "content modified"}}}, lsp.Handlers{})
	if _, err := c3.Hover(ctxT(t), "u", lsp.Position{}); !errors.As(err, &e) || e.Code != -32801 {
		t.Fatalf("got %v", err)
	}
}

func TestPullDiagnostics(t *testing.T) {
	uri := "file:///a.go"
	c := startInProcess(t, lsptest.Config{PullDiagnostics: true, Diagnostics: map[string][]lsp.Diagnostic{
		uri: {{Message: "bad", Severity: lsp.SeverityError}},
	}}, lsp.Handlers{})
	if !c.Capabilities.DiagnosticProvider {
		t.Fatal("no diagnostic provider")
	}
	r, err := c.PullDiagnostics(ctxT(t), uri)
	if err != nil || r.Kind != "full" || len(r.Items) != 1 || r.Items[0].Message != "bad" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestPublishedDiagnosticsAndMessages(t *testing.T) {
	uri := "file:///a.go"
	diags := make(chan lsp.PublishDiagnosticsParams, 4)
	shows := make(chan lsp.ShowMessageParams, 4)
	logs := make(chan lsp.LogMessageParams, 4)
	cfg := lsptest.Config{
		Diagnostics: map[string][]lsp.Diagnostic{uri: {{
			Range:    lsp.Range{Start: lsp.Position{Line: 0, Character: 1}, End: lsp.Position{Line: 0, Character: 2}},
			Severity: lsp.SeverityWarning, Code: json.RawMessage(`"E1"`), Source: "fake", Message: "careful"}}},
		AfterInitialized: []lsptest.Outgoing{
			{Method: "window/showMessage", Params: json.RawMessage(`{"type":2,"message":"hello"}`)},
			{Method: "window/logMessage", Params: json.RawMessage(`{"type":4,"message":"chatter"}`)},
		},
	}
	c := startInProcess(t, cfg, lsp.Handlers{
		Diagnostics: func(p lsp.PublishDiagnosticsParams) { diags <- p },
		ShowMessage: func(p lsp.ShowMessageParams) { shows <- p },
		LogMessage:  func(p lsp.LogMessageParams) { logs <- p },
	})
	if m := <-shows; m.Message != "hello" || m.Type != 2 {
		t.Errorf("show: %+v", m)
	}
	if m := <-logs; m.Message != "chatter" {
		t.Errorf("log: %+v", m)
	}
	d := c.NewDocument(uri, "go")
	if err := c.Open(d, []string{"abc"}); err != nil {
		t.Fatal(err)
	}
	p := <-diags
	if p.URI != uri || p.Version == nil || *p.Version != 1 || len(p.Diagnostics) != 1 ||
		p.Diagnostics[0].Message != "careful" || string(p.Diagnostics[0].Code) != `"E1"` || p.Diagnostics[0].Severity != lsp.SeverityWarning {
		t.Fatalf("%+v", p)
	}
	c.Change(d, []string{"abXc"})
	if p := <-diags; *p.Version != 2 {
		t.Fatalf("version %d", *p.Version)
	}
}

func TestServerToClientRequests(t *testing.T) {
	cfg := lsptest.Config{AfterInitialized: []lsptest.Outgoing{
		{Method: "workspace/configuration", Params: json.RawMessage(`{"items":[{"section":"gopls"},{"section":"other"}]}`), Request: true},
		{Method: "client/registerCapability", Params: json.RawMessage(`{"registrations":[]}`), Request: true},
		{Method: "window/workDoneProgress/create", Params: json.RawMessage(`{"token":1}`), Request: true},
		{Method: "workspace/applyEdit", Params: json.RawMessage(`{}`), Request: true},
	}}
	c := startInProcess(t, cfg, lsp.Handlers{Configuration: func(p lsp.ConfigurationParams) []json.RawMessage {
		if len(p.Items) != 2 || p.Items[0].Section != "gopls" {
			t.Errorf("items: %+v", p.Items)
		}
		return []json.RawMessage{json.RawMessage(`{"staticcheck":true}`)} // fewer than asked
	}})
	var st lsptest.State
	deadline := time.Now().Add(5 * time.Second)
	for {
		st = serverState(t, c)
		if len(st.Replies) == 4 || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if len(st.Replies) != 4 {
		t.Fatalf("replies: %v", st.Replies)
	}
	byID := map[int]struct {
		Result json.RawMessage
		Error  *lsp.Error
	}{}
	for _, r := range st.Replies {
		var m struct {
			ID     int
			Result json.RawMessage
			Error  *lsp.Error
		}
		json.Unmarshal(r, &m)
		byID[m.ID] = struct {
			Result json.RawMessage
			Error  *lsp.Error
		}{m.Result, m.Error}
	}
	if string(byID[1001].Result) != `[{"staticcheck":true},null]` {
		t.Errorf("configuration answer: %s", byID[1001].Result)
	}
	if byID[1002].Error != nil || byID[1003].Error != nil {
		t.Errorf("registerCapability / progress must be accepted: %+v %+v", byID[1002], byID[1003])
	}
	if e := byID[1004].Error; e == nil || e.Code != lsp.CodeMethodNotFound {
		t.Errorf("unsupported request: %+v", byID[1004])
	}
}

func TestCancelAndTimeoutAgainstSlowServer(t *testing.T) {
	c := startInProcess(t, lsptest.Config{DelayMS: map[string]int{"textDocument/hover": 3000}}, lsp.Handlers{})
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := c.Hover(ctx, "u", lsp.Position{})
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 2*time.Second {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
	// The server got $/cancelRequest and the connection still works.
	deadline := time.Now().Add(5 * time.Second)
	for !contains(serverState(t, c).Methods, "$/cancelRequest") {
		if time.Now().After(deadline) {
			t.Fatal("server never saw $/cancelRequest")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if _, err := c.Definition(ctxT(t), "u", lsp.Position{}); err != nil {
		t.Fatal(err)
	}
}

func TestShutdown(t *testing.T) {
	srv := lsptest.New(lsptest.Config{})
	c := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
	if err := c.Start(ctxT(t), lsp.StartParams{}); err != nil {
		t.Fatal(err)
	}
	if err := c.Shutdown(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	st := srv.State()
	if !st.ShutDown || !contains(st.Methods, "exit") && !waitMethod(srv, "exit") {
		t.Fatalf("server saw %v", st.Methods)
	}
	<-c.Conn().Done()
}

func waitMethod(srv *lsptest.Server, m string) bool {
	for i := 0; i < 200; i++ {
		if contains(srv.State().Methods, m) {
			return true
		}
		time.Sleep(10 * time.Millisecond)
	}
	return false
}

func TestShutdownDeadlineWithUnresponsiveServer(t *testing.T) {
	srv := lsptest.New(lsptest.Config{DelayMS: map[string]int{"shutdown": 10000}})
	c := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
	if err := c.Start(ctxT(t), lsp.StartParams{}); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := c.Shutdown(ctx)
	if err == nil || time.Since(start) > 3*time.Second {
		t.Fatalf("err %v after %v", err, time.Since(start))
	}
	<-c.Conn().Done()
}

func TestServerCrashAndMalformedOutput(t *testing.T) {
	t.Run("crash fails the call and ends the connection", func(t *testing.T) {
		c := startInProcess(t, lsptest.Config{CrashOn: "textDocument/hover"}, lsp.Handlers{})
		if _, err := c.Hover(ctxT(t), "u", lsp.Position{}); !errors.Is(err, lsp.ErrClosed) {
			t.Fatalf("got %v", err)
		}
		<-c.Conn().Done()
		if _, err := c.Hover(ctxT(t), "u", lsp.Position{}); !errors.Is(err, lsp.ErrClosed) {
			t.Fatalf("after crash: %v", err)
		}
	})
	t.Run("malformed header closes the connection", func(t *testing.T) {
		c := startInProcess(t, lsptest.Config{MalformedOn: "textDocument/hover"}, lsp.Handlers{})
		_, err := c.Hover(ctxT(t), "u", lsp.Position{})
		if err == nil || errors.Is(err, lsp.ErrClosed) || !strings.Contains(err.Error(), "Content-Length") {
			t.Fatalf("got %v", err)
		}
		<-c.Conn().Done()
	})
}

func TestNoGoroutineLeaksWithServer(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 10; i++ {
		srv := lsptest.New(lsptest.Config{Encoding: "utf-8"})
		c := lsp.NewClient(srv.Pipe(), lsp.Handlers{Diagnostics: func(lsp.PublishDiagnosticsParams) {}})
		if err := c.Start(ctxT(t), lsp.StartParams{}); err != nil {
			t.Fatal(err)
		}
		d := c.NewDocument("file:///a", "go")
		c.Open(d, []string{"x"})
		c.Change(d, []string{"xy"})
		if i%2 == 0 {
			c.Shutdown(ctxT(t))
		} else {
			c.Close()
		}
	}
	deadline := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before {
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			t.Fatalf("leak: %d goroutines, was %d\n%s", runtime.NumGoroutine(), before, buf[:runtime.Stack(buf, true)])
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// ---- subprocess mode ----

func TestSubprocessServer(t *testing.T) {
	proc, err := lsptest.StartProcess(lsptest.Config{Encoding: "utf-8", Responses: map[string]json.RawMessage{
		"textDocument/hover": json.RawMessage(`{"contents":"hi"}`),
	}})
	if err != nil {
		t.Fatal(err)
	}
	c := lsp.NewClient(proc, lsp.Handlers{})
	if err := c.Start(ctxT(t), lsp.StartParams{}); err != nil {
		t.Fatal(err)
	}
	if c.Encoding != lsp.UTF8 {
		t.Fatalf("encoding %v", c.Encoding)
	}
	d := c.NewDocument("file:///a.txt", "text")
	c.Open(d, []string{"héllo"})
	c.Change(d, []string{"héllo 😀"})
	h, err := c.Hover(ctxT(t), "file:///a.txt", lsp.Position{})
	if err != nil || h.Text() != "hi" {
		t.Fatalf("%v %v", h, err)
	}
	st := serverState(t, c)
	if st.Docs["file:///a.txt"].Text != "héllo 😀" || len(st.Violations) != 0 {
		t.Fatalf("%+v", st)
	}
	if err := c.Shutdown(ctxT(t)); err != nil {
		t.Fatal(err)
	}
	if err := proc.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestSubprocessCrash(t *testing.T) {
	proc, err := lsptest.StartProcess(lsptest.Config{CrashOn: "textDocument/hover"})
	if err != nil {
		t.Fatal(err)
	}
	c := lsp.NewClient(proc, lsp.Handlers{})
	if err := c.Start(ctxT(t), lsp.StartParams{}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Hover(ctxT(t), "u", lsp.Position{}); !errors.Is(err, lsp.ErrClosed) {
		t.Fatalf("got %v", err)
	}
	<-c.Conn().Done()
	proc.Close()
}

// ---- sync property test ----

var alphabet = []string{"a", "b", " ", "x", "é", "中", "😀", "😁", "\t", "́", "(", ")"}

func randText(r *rand.Rand, n int) string {
	var sb strings.Builder
	for i := 0; i < n; i++ {
		if r.Intn(6) == 0 {
			sb.WriteString("\n")
		} else {
			sb.WriteString(alphabet[r.Intn(len(alphabet))])
		}
	}
	return sb.String()
}

// editLines applies a random edit to lines the way a buffer would: choose a
// span between two character boundaries, replace it with random text.
func editLines(r *rand.Rand, lines []string) []string {
	text := strings.Join(lines, "\n")
	runes := []rune(text)
	a := r.Intn(len(runes) + 1)
	b := a + r.Intn(min(len(runes)-a, 6)+1)
	if r.Intn(8) == 0 { // sometimes a big deletion
		b = a + r.Intn(len(runes)-a+1)
	}
	ins := ""
	if r.Intn(5) != 0 {
		ins = randText(r, r.Intn(8))
	}
	return strings.Split(string(runes[:a])+ins+string(runes[b:]), "\n")
}

func TestSyncPropertyAgainstFakeServer(t *testing.T) {
	type combo struct {
		name string
		cfg  lsptest.Config
	}
	var combos []combo
	for _, enc := range []string{"utf-8", "utf-16", ""} {
		for _, sync := range []string{"incremental", "full"} {
			for _, obj := range []bool{false, true} {
				combos = append(combos, combo{
					name: "enc=" + enc + "/sync=" + sync + map[bool]string{false: "", true: "/object"}[obj],
					cfg:  lsptest.Config{Encoding: enc, Sync: sync, SyncObject: obj},
				})
			}
		}
	}
	for ci, cb := range combos {
		t.Run(cb.name, func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(ci) + 1))
			c := startInProcess(t, cb.cfg, lsp.Handlers{})
			uri := "file:///prop.txt"
			lines := strings.Split(randText(r, 40), "\n")
			d := c.NewDocument(uri, "text")
			if err := c.Open(d, lines); err != nil {
				t.Fatal(err)
			}
			for step := 0; step < 400; step++ {
				for n := 1 + r.Intn(3); n > 0; n-- { // several edits per flush
					lines = editLines(r, lines)
				}
				if err := c.Change(d, lines); err != nil {
					t.Fatal(err)
				}
				if step%7 == 0 || step == 399 { // asking costs a round trip; every flush is checked at the end of the next ask
					st := serverState(t, c)
					doc := st.Docs[uri]
					if want := strings.Join(lines, "\n"); doc.Text != want {
						t.Fatalf("step %d: server has %q, client has %q", step, doc.Text, want)
					}
					if doc.Version != d.Version() {
						t.Fatalf("step %d: server version %d, client %d", step, doc.Version, d.Version())
					}
					if len(st.Violations) != 0 {
						t.Fatalf("violations: %v", st.Violations)
					}
				}
			}
			// Every flush, checked one by one, on the same model.
			for step := 0; step < 150; step++ {
				lines = editLines(r, lines)
				c.Change(d, lines)
				st := serverState(t, c)
				if got, want := st.Docs[uri].Text, strings.Join(lines, "\n"); got != want {
					t.Fatalf("step %d: server has %q, client has %q", step, got, want)
				}
			}
			if v := serverState(t, c).Violations; len(v) != 0 {
				t.Fatalf("violations: %v", v)
			}
		})
	}
}

func TestSyncNoneSendsNoChanges(t *testing.T) {
	c := startInProcess(t, lsptest.Config{Sync: "none"}, lsp.Handlers{})
	d := c.NewDocument("file:///a", "text")
	c.Open(d, []string{"a"})
	c.Change(d, []string{"b"})
	st := serverState(t, c)
	if contains(st.Methods, "textDocument/didChange") || st.Docs["file:///a"].Text != "a" {
		t.Fatalf("%+v", st)
	}
}

func TestSaveAndClose(t *testing.T) {
	c := startInProcess(t, lsptest.Config{Sync: "full", SyncObject: true, SaveIncludeText: true}, lsp.Handlers{})
	uri := "file:///a"
	d := c.NewDocument(uri, "text")
	c.Open(d, []string{"a"})
	c.Change(d, []string{"a", "b"})
	if err := c.Save(d, []string{"a", "b"}); err != nil {
		t.Fatal(err)
	}
	c.CloseDocument(d)
	st := serverState(t, c)
	want := []string{"initialize", "initialized", "textDocument/didOpen", "textDocument/didChange", "textDocument/didSave", "textDocument/didClose"}
	if strings.Join(st.Methods[:len(want)], " ") != strings.Join(want, " ") {
		t.Fatalf("methods %v", st.Methods)
	}
	if len(st.Violations) != 0 || len(st.Docs) != 0 {
		t.Fatalf("%+v", st)
	}

	// A server that did not ask for didSave is not sent one.
	c2 := startInProcess(t, lsptest.Config{}, lsp.Handlers{})
	d2 := c2.NewDocument(uri, "text")
	c2.Open(d2, []string{"a"})
	c2.Save(d2, []string{"a"})
	if contains(serverState(t, c2).Methods, "textDocument/didSave") {
		t.Fatal("didSave sent to a server that did not ask for it")
	}
}

func FuzzDocumentChange(f *testing.F) {
	f.Add("abc\ndef", "abXc\ndef", true)
	f.Add("😀\nx", "😁\nx", false)
	f.Add("", "\n\n", true)
	f.Add("é", "è", false)
	f.Add("a\xffb", "a\xfeb", true)
	f.Fuzz(func(t *testing.T, a, b string, utf8enc bool) {
		enc := lsp.UTF16
		if utf8enc {
			enc = lsp.UTF8
		}
		doc := lsp.NewTestDocument(enc, strings.Split(a, "\n"))
		p, ok := doc.Change(strings.Split(b, "\n"))
		want := strings.Join(strings.Split(b, "\n"), "\n")
		got := a
		if ok {
			for _, ch := range p.ContentChanges {
				got = lsptest.ApplyChange(got, ch, enc)
			}
		}
		if got != want {
			t.Fatalf("applying the change to %q gave %q, want %q", a, got, want)
		}
		if !ok && a != b {
			t.Fatalf("no change produced for %q -> %q", a, b)
		}
	})
}
