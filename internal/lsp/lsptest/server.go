// Package lsptest is a scriptable fake language server for tests.
//
// # Running it
//
// In process (fast; the usual choice):
//
//	srv := lsptest.New(lsptest.Config{Encoding: "utf-16", Sync: "incremental"})
//	client := lsp.NewClient(srv.Pipe(), lsp.Handlers{})
//	err := client.Start(ctx, lsp.StartParams{})
//
// Pipe returns the client's end of an in-memory connection; closing it ends
// the server.
//
// As a separate process (to test real stdio, exit and crash behaviour):
// call lsptest.MaybeRunServer() first thing in the package's TestMain, then
//
//	proc, err := lsptest.StartProcess(cfg)
//	client := lsp.NewClient(proc, lsp.Handlers{})
//
// The test binary starts itself again with PAD_FAKE_LSP=1; MaybeRunServer
// sees that variable, serves on stdin/stdout and exits instead of running
// the tests. The Config travels in PAD_FAKE_LSP_CONFIG as JSON, which is why
// every Config field is JSON-friendly.
//
// # What it does
//
// It answers initialize from Config, keeps every document's text by applying
// didOpen/didChange exactly as the protocol says (ranges counted in the
// configured encoding, changes applied in order), publishes scripted
// diagnostics on open and change, and answers hover, definition, completion
// and pull diagnostics from Config.Responses. Unknown requests get "method
// not found". Requests run on their own goroutines (so a delayed request can
// be cancelled with $/cancelRequest); notifications run in order.
//
// To inspect it, send the request "fake/state" (via Client.Call): the answer
// is a State with every open document's text and version, the methods
// received, protocol violations seen (a version that did not increase, a
// range sent when the server asked for full text) and the replies the client
// gave to the server's own requests.
package lsptest

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/lsp"
)

// Environment variables of subprocess mode.
const (
	EnvVar    = "PAD_FAKE_LSP"
	EnvConfig = "PAD_FAKE_LSP_CONFIG"
	// EnvSleep makes the test binary just sleep (the child of SpawnChild).
	EnvSleep = "PAD_FAKE_LSP_SLEEP"
)

// Config scripts the server. The zero value is a UTF-16 server with
// incremental sync, hover, definition and completion (trigger "."), all
// answering null.
type Config struct {
	// Encoding is the positionEncoding to announce ("utf-8", "utf-16"), or ""
	// to omit it (the client must then assume UTF-16).
	Encoding string `json:",omitempty"`
	// Sync is "none", "full" or "incremental" (default).
	Sync string `json:",omitempty"`
	// SyncObject announces sync as an object {openClose, change, save}
	// instead of a number; SaveIncludeText adds save {includeText: true}.
	SyncObject      bool `json:",omitempty"`
	SaveIncludeText bool `json:",omitempty"`
	// PullDiagnostics adds diagnosticProvider.
	PullDiagnostics bool `json:",omitempty"`
	// Capabilities overrides or adds top-level capabilities (raw JSON), e.g.
	// {"hoverProvider": {"workDoneProgress": true}} or {"hoverProvider": false}.
	Capabilities map[string]json.RawMessage `json:",omitempty"`
	// Responses maps a method to the raw JSON result to answer with.
	Responses map[string]json.RawMessage `json:",omitempty"`
	// Errors maps a method to an error response.
	Errors map[string]*lsp.Error `json:",omitempty"`
	// Diagnostics maps a document URI to the diagnostics published after
	// every didOpen and didChange of it (and answered to a pull).
	Diagnostics map[string][]lsp.Diagnostic `json:",omitempty"`
	// DelayMS delays the answer to a method by this many milliseconds.
	DelayMS map[string]int `json:",omitempty"`
	// CrashOn: when this method arrives the server dies without answering
	// (the connection closes; in a subprocess it exits with status 3).
	CrashOn string `json:",omitempty"`
	// MalformedOn: instead of answering this method the server writes a
	// broken header.
	MalformedOn string `json:",omitempty"`
	// AfterInitialized lists messages sent after the client's "initialized".
	AfterInitialized []Outgoing `json:",omitempty"`
	// CrashMax limits CrashOn to that many crashes across server processes
	// (0 = every time); CrashState is the file that counts them. Without a
	// CrashState file CrashOn always crashes.
	CrashMax   int    `json:",omitempty"`
	CrashState string `json:",omitempty"`
	// HangAfterInit makes a subprocess stop reading its input after
	// "initialized": it never answers again and never exits by itself (a hung
	// server). Subprocess only.
	HangAfterInit bool `json:",omitempty"`
	// SpawnChild makes the server start a child process (the test binary,
	// sleeping) during initialize and write its pid to this file: for tests
	// of killing a whole process tree. Subprocess only.
	SpawnChild string `json:",omitempty"`
	// PidFile receives the server's own process id during initialize, so a
	// test can check that the process is gone. Subprocess only.
	PidFile string `json:",omitempty"`
	// StderrText is written to stderr during initialize.
	StderrText string `json:",omitempty"`
}

// Outgoing is a server-initiated message.
type Outgoing struct {
	Method  string
	Params  json.RawMessage `json:",omitempty"`
	Request bool            `json:",omitempty"` // a request (the reply is kept in State.Replies) rather than a notification
}

// DocState is one open document.
type DocState struct {
	Text    string
	Version int32
}

// State is the answer to the "fake/state" request.
type State struct {
	Docs       map[string]DocState
	Methods    []string // methods received, in order
	Violations []string
	Replies    []json.RawMessage // the client's replies to Outgoing requests
	InitParams json.RawMessage
	ShutDown   bool
}

// Server is the fake server.
type Server struct {
	cfg Config
	enc lsp.Encoding

	mu       sync.Mutex
	st       State
	cancels  map[string]context.CancelFunc
	nextOut  int
	rwc      io.ReadWriteCloser
	wmu      sync.Mutex
	exitFunc func() // set in subprocess mode: how a crash ends the process
}

// New returns a server scripted by cfg.
func New(cfg Config) *Server {
	return &Server{
		cfg:     cfg,
		enc:     lsp.ParseEncoding(cfg.Encoding),
		st:      State{Docs: map[string]DocState{}},
		cancels: map[string]context.CancelFunc{},
	}
}

// Pipe starts the server on an in-memory pipe and returns the client's end.
func (s *Server) Pipe() io.ReadWriteCloser {
	c, srv := net.Pipe()
	go s.Serve(srv)
	return c
}

// State returns a copy of the server's state (in-process use).
func (s *Server) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.st
	st.Docs = make(map[string]DocState, len(s.st.Docs))
	for k, v := range s.st.Docs {
		st.Docs[k] = v
	}
	st.Methods = append([]string(nil), s.st.Methods...)
	st.Violations = append([]string(nil), s.st.Violations...)
	st.Replies = append([]json.RawMessage(nil), s.st.Replies...)
	return st
}

// MaybeRunServer is for TestMain: if this process was started by
// StartProcess it serves on stdin/stdout and exits; otherwise it returns.
func MaybeRunServer() {
	// A race-detector build sleeps one second at process exit by default, which
	// would make every fake server exit slowly; children inherit this.
	if os.Getenv("GORACE") == "" {
		os.Setenv("GORACE", "atexit_sleep_ms=0")
	}
	if os.Getenv(EnvSleep) == "1" {
		time.Sleep(10 * time.Minute)
		os.Exit(0)
	}
	if os.Getenv(EnvVar) != "1" {
		return
	}
	var cfg Config
	if v := os.Getenv(EnvConfig); v != "" {
		if err := json.Unmarshal([]byte(v), &cfg); err != nil {
			fmt.Fprintln(os.Stderr, "lsptest: bad config:", err)
			os.Exit(2)
		}
	}
	s := New(cfg)
	s.exitFunc = func() { os.Exit(3) }
	s.Serve(stdio{})
	os.Exit(0)
}

type stdio struct{}

func (stdio) Read(p []byte) (int, error)  { return os.Stdin.Read(p) }
func (stdio) Write(p []byte) (int, error) { return os.Stdout.Write(p) }
func (stdio) Close() error                { return nil }

// Process is a fake server running as a subprocess; it is the client's
// io.ReadWriteCloser.
type Process struct {
	cmd    *exec.Cmd
	stdin  io.WriteCloser
	stdout io.ReadCloser

	waitOnce sync.Once
	waitErr  error
}

// StartProcess re-executes the test binary as the server (see the package
// comment: TestMain must call MaybeRunServer).
func StartProcess(cfg Config) (*Process, error) {
	b, err := json.Marshal(cfg)
	if err != nil {
		return nil, err
	}
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), EnvVar+"=1", EnvConfig+"="+string(b))
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Process{cmd: cmd, stdin: in, stdout: out}, nil
}

func (p *Process) Read(b []byte) (int, error)  { return p.stdout.Read(b) }
func (p *Process) Write(b []byte) (int, error) { return p.stdin.Write(b) }

// Close closes the server's stdin, gives it two seconds to exit, kills it if
// it does not, and waits for it.
func (p *Process) Close() error {
	p.stdin.Close()
	timer := time.AfterFunc(2*time.Second, func() { p.cmd.Process.Kill() })
	defer timer.Stop()
	p.Wait()
	return nil
}

// Wait waits for the process to exit (after a crash, say) and returns its
// exit error, if any. Safe to call from several goroutines and repeatedly:
// exec.Cmd.Wait itself may be called only once.
func (p *Process) Wait() error {
	p.waitOnce.Do(func() { p.waitErr = p.cmd.Wait() })
	return p.waitErr
}

// ---- framing (independent of package lsp on purpose) ----

func readFrame(br *bufio.Reader) ([]byte, error) {
	n := -1
	for {
		line, err := br.ReadString('\n')
		if err != nil {
			return nil, err
		}
		line = strings.TrimRight(line, "\r\n")
		if line == "" {
			break
		}
		if name, v, ok := strings.Cut(line, ":"); ok && strings.EqualFold(name, "Content-Length") {
			n, _ = strconv.Atoi(strings.TrimSpace(v))
		}
	}
	if n < 0 {
		return nil, fmt.Errorf("lsptest: no Content-Length")
	}
	body := make([]byte, n)
	_, err := io.ReadFull(br, body)
	return body, err
}

func (s *Server) write(v any) {
	body, err := json.Marshal(v)
	if err != nil {
		return
	}
	s.wmu.Lock()
	defer s.wmu.Unlock()
	fmt.Fprintf(s.rwc, "Content-Length: %d\r\n\r\n%s", len(body), body)
}

type inMsg struct {
	ID     json.RawMessage `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

// Serve talks to the client on rwc until the client hangs up, sends exit, or
// the script crashes the server.
func (s *Server) Serve(rwc io.ReadWriteCloser) error {
	s.rwc = rwc
	br := bufio.NewReader(rwc)
	ctx, cancel := context.WithCancel(context.Background())
	var wg sync.WaitGroup
	defer wg.Wait()
	defer cancel()
	defer rwc.Close()
	for {
		body, err := readFrame(br)
		if err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		var m inMsg
		if json.Unmarshal(body, &m) != nil {
			continue
		}
		if m.Method != "" {
			s.mu.Lock()
			s.st.Methods = append(s.st.Methods, m.Method)
			s.mu.Unlock()
			if m.Method == s.cfg.CrashOn && s.cfg.CrashOn != "" && s.shouldCrash() {
				if s.exitFunc != nil {
					s.exitFunc()
				}
				return nil
			}
		}
		switch {
		case m.Method == "" && len(m.ID) > 0: // a reply to our request
			s.mu.Lock()
			s.st.Replies = append(s.st.Replies, json.RawMessage(body))
			s.mu.Unlock()
		case len(m.ID) == 0: // notification
			if m.Method == "exit" {
				return nil
			}
			s.notification(m)
			if m.Method == lsp.MethodInitialized && s.cfg.HangAfterInit && s.exitFunc != nil {
				time.Sleep(time.Hour) // stop reading: a hung server (not select{}: the runtime would call that a deadlock and exit)
			}
		default:
			rctx, rcancel := context.WithCancel(ctx)
			s.mu.Lock()
			s.cancels[string(m.ID)] = rcancel
			s.mu.Unlock()
			wg.Add(1)
			go func() {
				defer wg.Done()
				defer rcancel()
				s.request(rctx, m)
				s.mu.Lock()
				delete(s.cancels, string(m.ID))
				s.mu.Unlock()
			}()
		}
	}
}

// shouldCrash applies CrashMax and CrashState.
func (s *Server) shouldCrash() bool {
	if s.cfg.CrashState == "" {
		return true
	}
	n := 0
	if b, err := os.ReadFile(s.cfg.CrashState); err == nil {
		n, _ = strconv.Atoi(strings.TrimSpace(string(b)))
	}
	if s.cfg.CrashMax > 0 && n >= s.cfg.CrashMax {
		return false
	}
	os.WriteFile(s.cfg.CrashState, []byte(strconv.Itoa(n+1)), 0o644)
	return true
}

func (s *Server) violate(format string, a ...any) {
	s.mu.Lock()
	s.st.Violations = append(s.st.Violations, fmt.Sprintf(format, a...))
	s.mu.Unlock()
}

func (s *Server) notification(m inMsg) {
	switch m.Method {
	case lsp.MethodInitialized:
		for _, o := range s.cfg.AfterInitialized {
			msg := map[string]any{"jsonrpc": "2.0", "method": o.Method}
			if len(o.Params) > 0 {
				msg["params"] = o.Params
			}
			if o.Request {
				s.mu.Lock()
				s.nextOut++
				msg["id"] = 1000 + s.nextOut
				s.mu.Unlock()
			}
			s.write(msg)
		}
	case "$/cancelRequest":
		var p struct {
			ID json.RawMessage `json:"id"`
		}
		if json.Unmarshal(m.Params, &p) == nil {
			s.mu.Lock()
			cancel := s.cancels[string(p.ID)]
			s.mu.Unlock()
			if cancel != nil {
				cancel()
			}
		}
	case lsp.MethodDidOpen:
		var p lsp.DidOpenParams
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		s.mu.Lock()
		s.st.Docs[p.TextDocument.URI] = DocState{Text: p.TextDocument.Text, Version: p.TextDocument.Version}
		s.mu.Unlock()
		s.publish(p.TextDocument.URI, p.TextDocument.Version)
	case lsp.MethodDidChange:
		var p lsp.DidChangeParams
		if json.Unmarshal(m.Params, &p) != nil {
			return
		}
		uri := p.TextDocument.URI
		s.mu.Lock()
		doc, ok := s.st.Docs[uri]
		s.mu.Unlock()
		if !ok {
			s.violate("didChange for unopened %s", uri)
			return
		}
		if p.TextDocument.Version <= doc.Version {
			s.violate("version %d after %d for %s", p.TextDocument.Version, doc.Version, uri)
		}
		for _, ch := range p.ContentChanges {
			if ch.Range != nil && s.syncKind() != lsp.SyncIncremental {
				s.violate("range sent to a server that wants %q sync", s.cfg.Sync)
			}
			doc.Text = ApplyChange(doc.Text, ch, s.enc)
		}
		doc.Version = p.TextDocument.Version
		s.mu.Lock()
		s.st.Docs[uri] = doc
		s.mu.Unlock()
		s.publish(uri, doc.Version)
	case lsp.MethodDidSave:
		var p lsp.DidSaveParams
		if json.Unmarshal(m.Params, &p) == nil && p.Text != nil {
			s.mu.Lock()
			doc := s.st.Docs[p.TextDocument.URI]
			if doc.Text != *p.Text {
				s.st.Violations = append(s.st.Violations, "didSave text differs from the server's text")
			}
			s.mu.Unlock()
		}
	case lsp.MethodDidClose:
		var p lsp.DidCloseParams
		if json.Unmarshal(m.Params, &p) == nil {
			s.mu.Lock()
			delete(s.st.Docs, p.TextDocument.URI)
			s.mu.Unlock()
		}
	}
}

func (s *Server) syncKind() lsp.SyncKind {
	switch s.cfg.Sync {
	case "none":
		return lsp.SyncNone
	case "full":
		return lsp.SyncFull
	}
	return lsp.SyncIncremental
}

func (s *Server) publish(uri string, version int32) {
	diags, ok := s.cfg.Diagnostics[uri]
	if !ok {
		return
	}
	s.write(map[string]any{"jsonrpc": "2.0", "method": lsp.MethodPublishDiagnostics,
		"params": lsp.PublishDiagnosticsParams{URI: uri, Version: &version, Diagnostics: diags}})
}

func (s *Server) capabilities() map[string]json.RawMessage {
	caps := map[string]json.RawMessage{
		"hoverProvider":      json.RawMessage("true"),
		"definitionProvider": json.RawMessage("true"),
	}
	trig := `["."]`
	caps["completionProvider"] = json.RawMessage(`{"triggerCharacters":` + trig + `}`)
	kind := int(s.syncKind())
	if s.cfg.SyncObject {
		save := "true"
		if s.cfg.SaveIncludeText {
			save = `{"includeText":true}`
		}
		caps["textDocumentSync"] = json.RawMessage(fmt.Sprintf(`{"openClose":true,"change":%d,"save":%s}`, kind, save))
	} else {
		caps["textDocumentSync"] = json.RawMessage(strconv.Itoa(kind))
	}
	if s.cfg.Encoding != "" {
		caps["positionEncoding"] = json.RawMessage(strconv.Quote(s.cfg.Encoding))
	}
	if s.cfg.PullDiagnostics {
		caps["diagnosticProvider"] = json.RawMessage(`{"interFileDependencies":false,"workspaceDiagnostics":false}`)
	}
	for k, v := range s.cfg.Capabilities {
		caps[k] = v
	}
	return caps
}

func (s *Server) request(ctx context.Context, m inMsg) {
	reply := func(result any) {
		s.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": result})
	}
	fail := func(e *lsp.Error) {
		s.write(map[string]any{"jsonrpc": "2.0", "id": m.ID, "error": e})
	}
	if d := s.cfg.DelayMS[m.Method]; d > 0 {
		select {
		case <-time.After(time.Duration(d) * time.Millisecond):
		case <-ctx.Done():
			fail(&lsp.Error{Code: lsp.CodeRequestCancelled, Message: "cancelled"})
			return
		}
	}
	if m.Method == s.cfg.MalformedOn && m.Method != "" {
		s.wmu.Lock()
		fmt.Fprint(s.rwc, "Content-Length: not-a-number\r\n\r\n{")
		s.wmu.Unlock()
		return
	}
	if e := s.cfg.Errors[m.Method]; e != nil {
		fail(e)
		return
	}
	switch m.Method {
	case lsp.MethodInitialize:
		s.mu.Lock()
		s.st.InitParams = m.Params
		s.mu.Unlock()
		if s.cfg.StderrText != "" {
			fmt.Fprintln(os.Stderr, s.cfg.StderrText)
		}
		if s.cfg.PidFile != "" && s.exitFunc != nil {
			os.WriteFile(s.cfg.PidFile, []byte(strconv.Itoa(os.Getpid())), 0o644)
		}
		if s.cfg.SpawnChild != "" && s.exitFunc != nil {
			cmd := exec.Command(os.Args[0])
			cmd.Env = append(os.Environ(), EnvSleep+"=1", EnvVar+"=")
			if cmd.Start() == nil {
				os.WriteFile(s.cfg.SpawnChild, []byte(strconv.Itoa(cmd.Process.Pid)), 0o644)
			}
		}
		reply(map[string]any{"capabilities": s.capabilities(), "serverInfo": map[string]string{"name": "fake"}})
	case lsp.MethodShutdown:
		s.mu.Lock()
		s.st.ShutDown = true
		s.mu.Unlock()
		reply(nil)
	case "fake/state":
		reply(s.State())
	default:
		if r, ok := s.cfg.Responses[m.Method]; ok {
			reply(r)
			return
		}
		switch m.Method {
		case lsp.MethodHover, lsp.MethodDefinition, lsp.MethodCompletion:
			reply(nil)
		case lsp.MethodPullDiagnostics:
			var p lsp.DocumentDiagnosticParams
			json.Unmarshal(m.Params, &p)
			items := s.cfg.Diagnostics[p.TextDocument.URI]
			if items == nil {
				items = []lsp.Diagnostic{}
			}
			reply(lsp.DocumentDiagnosticReport{Kind: "full", Items: items})
		default:
			fail(lsp.MethodNotFound(m.Method))
		}
	}
}

// ---- applying edits, written from the LSP specification ----

// ApplyChange applies one content change to text the way a server must: a
// change without a range replaces everything; otherwise the range (lines
// split on "\n", characters counted in enc) is replaced. Positions past the
// end of a line or of the text are clamped.
func ApplyChange(text string, ch lsp.ContentChange, enc lsp.Encoding) string {
	if ch.Range == nil {
		return ch.Text
	}
	start := offset(text, ch.Range.Start, enc)
	end := offset(text, ch.Range.End, enc)
	if end < start {
		end = start
	}
	return text[:start] + ch.Text + text[end:]
}

// offset converts a position to a byte offset in text.
func offset(text string, p lsp.Position, enc lsp.Encoding) int {
	off := 0
	for l := 0; l < p.Line; l++ {
		i := strings.IndexByte(text[off:], '\n')
		if i < 0 {
			return len(text) // line past the end: the end of the text
		}
		off += i + 1
	}
	end := len(text)
	if i := strings.IndexByte(text[off:], '\n'); i >= 0 {
		end = off + i
	}
	line := text[off:end]
	if enc == lsp.UTF8 {
		return off + min(p.Character, len(line))
	}
	units := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		u := 1
		if r >= 0x10000 {
			u = 2
		}
		if units+u > p.Character {
			return off + i
		}
		units += u
		i += size
	}
	return end
}
