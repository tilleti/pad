package lsp

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"sync"
	"time"
)

// Errors a request can end with besides the server's own.
var (
	// ErrDocNotOpen: the server has not been told about the document (yet, or
	// any more).
	ErrDocNotOpen = errors.New("lsp: document is not open on the server")
	// ErrStopped: the server was stopped or died before the work was done.
	ErrStopped = errors.New("lsp: server stopped")
)

// DiagItem is one diagnostic in PAD's terms.
type DiagItem struct {
	Range    ByteRange // byte columns in the text the update refers to
	Severity int       // SeverityError .. SeverityHint (an omitted severity counts as an error)
	Message  string
	Source   string
	Code     string
}

// DiagnosticsUpdate is the diagnostics of one document, converted to byte
// positions in the text version the server analysed. Tag is the tag the
// caller gave that version when it sent it (the app uses the buffer's
// version), so the receiver knows which text the ranges refer to.
type DiagnosticsUpdate struct {
	URI   string
	Tag   uint64
	Items []DiagItem
}

// Callbacks are called on goroutines of the Server (never the caller's), in no
// particular thread: they must return quickly and must not call back into
// the Server and wait. The app posts their data to the UI goroutine.
type Callbacks struct {
	Diagnostics func(DiagnosticsUpdate)
	// Message is window/showMessage of type error or warning (level 1 or 2);
	// lesser messages go to the log.
	Message func(level int, text string)
	// Exit is called once when the server ends by itself (it crashed or hung
	// up), never after Shutdown or Kill.
	Exit func(err error)
}

// ServerOptions describe a server to start.
type ServerOptions struct {
	Name        string // for the log and messages
	Command     []string
	Env         []string
	Dir         string
	RootURI     string
	InitOptions map[string]any // initializationOptions, and the answers to workspace/configuration
	InitTimeout time.Duration  // 0 = DefaultServerInit
	Log         *Log           // stderr and logMessage go here; may be nil
	PullDelay   time.Duration  // debounce for pull diagnostics; 0 = 300 ms
	// Cancel aborts StartServer while it is still starting: closing it kills
	// the process and makes StartServer return an error.
	Cancel    <-chan struct{}
	Callbacks Callbacks
}

// historyDepth is how many sent versions of a document are kept to convert
// diagnostics that arrive a little late.
const historyDepth = 4

// Server is one running, initialized language server. All methods are safe
// from any goroutine and none blocks on the server: they queue work for the
// sender goroutine.
//
// The sender is the only goroutine that writes document notifications, in
// queue order, so a didChange can never overtake the didOpen before it. The
// UI goroutine therefore never touches a pipe, and a server that stops
// reading only stalls its own sender. While the sender waits, consecutive
// changes to one document merge in the queue (the later text replaces the
// earlier one), so a stuck server costs a bounded amount of memory.
type Server struct {
	opt  ServerOptions
	proc *Process
	cl   *Client
	enc  Encoding

	ctx    context.Context // ends when the server is stopped
	cancel context.CancelFunc

	mu       sync.Mutex // guards the fields below
	queue    []*op
	docs     map[string]*docEntry
	timers   map[string]*time.Timer // pending pull-diagnostic debounces
	stopping bool
	wake     chan struct{}
	stop     chan struct{}
	wg       sync.WaitGroup // sender, watcher and request goroutines
	downOnce sync.Once
}

type docEntry struct {
	doc  *Document // used by the sender goroutine only
	hist []sentVersion
}

type sentVersion struct {
	version int32
	tag     uint64
	lines   []string
}

type opKind int

const (
	opOpen opKind = iota
	opChange
	opSave
	opClose
	opRequest
	opBarrier
)

type op struct {
	kind    opKind
	uri     string
	langID  string
	tag     uint64
	lines   []string
	timeout time.Duration
	fn      func(ctx context.Context, c *Client) error
	done    func(error)
}

// StartServer starts the process and performs the initialize handshake. It
// blocks for as long as that takes (up to the init timeout): call it from a
// goroutine that may wait, never from the UI goroutine. On failure nothing is
// left running.
func StartServer(opt ServerOptions) (*Server, error) {
	if opt.Log == nil {
		opt.Log = NewLog(os.DevNull, 0)
	}
	if opt.PullDelay <= 0 {
		opt.PullDelay = 300 * time.Millisecond
	}
	timeout := opt.InitTimeout
	if timeout <= 0 {
		timeout = DefaultServerInit
	}
	proc, err := StartProcess(ProcessOptions{Command: opt.Command, Env: opt.Env, Dir: opt.Dir, Stderr: opt.Log})
	if err != nil {
		return nil, err
	}
	s := &Server{
		opt: opt, proc: proc,
		docs: map[string]*docEntry{}, timers: map[string]*time.Timer{},
		wake: make(chan struct{}, 1), stop: make(chan struct{}),
	}
	s.ctx, s.cancel = context.WithCancel(context.Background())
	s.cl = NewClient(proc, Handlers{
		Diagnostics:   s.onDiagnostics,
		ShowMessage:   s.onShowMessage,
		LogMessage:    s.onLogMessage,
		Configuration: s.configuration,
	})
	sp := StartParams{ProcessID: os.Getpid(), RootURI: opt.RootURI, Timeout: timeout, ClientName: "pad"}
	if opt.RootURI != "" {
		sp.WorkspaceFolders = []WorkspaceFolder{{URI: opt.RootURI, Name: baseName(opt.RootURI)}}
	}
	if len(opt.InitOptions) > 0 {
		if b, err := json.Marshal(opt.InitOptions); err == nil {
			sp.InitializationOptions = b
		}
	}
	initDone := make(chan struct{})
	defer close(initDone)
	if opt.Cancel != nil {
		go func() {
			select {
			case <-opt.Cancel:
				proc.Kill()
			case <-initDone:
			}
		}()
	}
	if err := s.cl.Start(context.Background(), sp); err != nil {
		proc.Kill()
		<-proc.Exited()
		s.cancel()
		return nil, err
	}
	s.enc = s.cl.Encoding
	s.wg.Add(2)
	go s.sender()
	go s.watch()
	return s, nil
}

func baseName(uri string) string {
	uri = strings.TrimRight(uri, "/")
	if i := strings.LastIndexByte(uri, '/'); i >= 0 {
		return uri[i+1:]
	}
	return uri
}

// Encoding is the position encoding negotiated with the server.
func (s *Server) Encoding() Encoding { return s.enc }

// Capabilities are what the server announced.
func (s *Server) Capabilities() ServerCapabilities { return s.cl.Capabilities }

// Pid is the server's process id.
func (s *Server) Pid() int { return s.proc.Pid() }

// Done is closed when the server's process has ended and been reaped.
func (s *Server) Done() <-chan struct{} { return s.proc.Exited() }

// QueueLen is the number of operations waiting for the sender (for tests and
// diagnosis).
func (s *Server) QueueLen() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.queue)
}

// --- queueing ---

func (s *Server) push(o *op) {
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		if o.done != nil {
			o.done(ErrStopped)
		}
		return
	}
	if o.kind == opChange {
		// Merge with the newest queued change of this document, if nothing
		// else for it was queued after that change.
		for i := len(s.queue) - 1; i >= 0; i-- {
			q := s.queue[i]
			if q.uri != o.uri {
				continue
			}
			if q.kind == opChange {
				q.lines, q.tag = o.lines, o.tag
				s.mu.Unlock()
				return
			}
			break
		}
	}
	s.queue = append(s.queue, o)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Open queues didOpen for a document with the given text. tag identifies this
// text version to the caller (see DiagnosticsUpdate).
func (s *Server) Open(uri, languageID string, tag uint64, lines []string) {
	s.push(&op{kind: opOpen, uri: uri, langID: languageID, tag: tag, lines: lines})
}

// Change queues didChange so the server's text becomes lines. Several changes
// queued before the sender gets to them become one.
func (s *Server) Change(uri string, tag uint64, lines []string) {
	s.push(&op{kind: opChange, uri: uri, tag: tag, lines: lines})
}

// Save queues didSave (after a didChange for lines, if the text differs).
func (s *Server) Save(uri string, tag uint64, lines []string) {
	s.push(&op{kind: opSave, uri: uri, tag: tag, lines: lines})
}

// Close queues didClose.
func (s *Server) Close(uri string) { s.push(&op{kind: opClose, uri: uri}) }

// Request runs fn after the server has been brought up to date with lines
// (the sender sends the didChange first), on a goroutine of its own with a
// context that ends after timeout. done is called exactly once, on that
// goroutine, with fn's error, or ErrDocNotOpen or ErrStopped when fn could
// not run. The position of the request must have been converted by the caller
// with the same lines and Encoding.
func (s *Server) Request(uri string, tag uint64, lines []string, timeout time.Duration,
	fn func(ctx context.Context, c *Client) error, done func(error)) {
	s.push(&op{kind: opRequest, uri: uri, tag: tag, lines: lines, timeout: timeout, fn: fn, done: done})
}

// Barrier waits until the sender has written everything queued before the
// call, or the server stops (the error is then ErrStopped). It does not wait
// for the server to process the messages. For tests and shutdown paths; the
// UI goroutine must not call it.
func (s *Server) Barrier() error {
	ch := make(chan error, 1)
	s.push(&op{kind: opBarrier, done: func(err error) { ch <- err }})
	return <-ch
}

// Call makes a raw request on the connection, bypassing the queue: it is not
// ordered with the queued notifications (use Barrier first if it must be).
// For tests and tools.
func (s *Server) Call(ctx context.Context, method string, params, result any) error {
	return s.cl.Call(ctx, method, params, result)
}

func (s *Server) pop() *op {
	for {
		s.mu.Lock()
		if s.stopping {
			s.mu.Unlock()
			return nil
		}
		if len(s.queue) > 0 {
			o := s.queue[0]
			s.queue[0] = nil
			s.queue = s.queue[1:]
			s.mu.Unlock()
			return o
		}
		s.mu.Unlock()
		select {
		case <-s.wake:
		case <-s.stop:
			return nil
		}
	}
}

// sender is the one goroutine that writes document notifications.
func (s *Server) sender() {
	defer s.wg.Done()
	for {
		o := s.pop()
		if o == nil {
			break
		}
		s.exec(o)
	}
	// Whoever is waiting for a request must hear that it will not happen.
	s.mu.Lock()
	rest := s.queue
	s.queue = nil
	s.mu.Unlock()
	for _, o := range rest {
		if o.done != nil {
			o.done(ErrStopped)
		}
	}
}

func (s *Server) exec(o *op) {
	conn := s.cl.Conn()
	switch o.kind {
	case opOpen:
		e := &docEntry{doc: s.cl.NewDocument(o.uri, o.langID)}
		p := e.doc.Open(o.lines)
		s.mu.Lock()
		s.docs[o.uri] = e
		s.record(e, 1, o.tag, o.lines)
		s.mu.Unlock()
		if conn.Notify(MethodDidOpen, p) == nil {
			s.schedulePull(o.uri)
		}
	case opChange:
		s.flush(o.uri, o.tag, o.lines)
	case opSave:
		e := s.entry(o.uri)
		if e == nil {
			return
		}
		s.flush(o.uri, o.tag, o.lines)
		if p, ok := e.doc.Save(o.lines); ok {
			conn.Notify(MethodDidSave, p)
		}
	case opClose:
		e := s.entry(o.uri)
		if e == nil {
			return
		}
		p := e.doc.Close()
		s.mu.Lock()
		delete(s.docs, o.uri)
		if t := s.timers[o.uri]; t != nil {
			t.Stop()
			delete(s.timers, o.uri)
		}
		s.mu.Unlock()
		conn.Notify(MethodDidClose, p)
	case opBarrier:
		o.done(nil)
	case opRequest:
		if s.entry(o.uri) == nil {
			if o.done != nil {
				o.done(ErrDocNotOpen)
			}
			return
		}
		s.flush(o.uri, o.tag, o.lines)
		// The write of the flush has finished; the call itself may wait for
		// the answer without holding up the queue.
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			ctx, cancel := context.WithTimeout(s.ctx, o.timeout)
			defer cancel()
			err := o.fn(ctx, s.cl)
			if o.done != nil {
				o.done(err)
			}
		}()
	}
}

func (s *Server) entry(uri string) *docEntry {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docs[uri]
}

// flush sends didChange for uri if lines differ from what the server has.
func (s *Server) flush(uri string, tag uint64, lines []string) {
	e := s.entry(uri)
	if e == nil {
		return
	}
	p, ok := e.doc.Change(lines)
	if !ok {
		return
	}
	s.mu.Lock()
	s.record(e, p.TextDocument.Version, tag, lines)
	s.mu.Unlock()
	if s.cl.Conn().Notify(MethodDidChange, p) == nil {
		s.schedulePull(uri)
	}
}

// record remembers a sent version (s.mu held).
func (s *Server) record(e *docEntry, version int32, tag uint64, lines []string) {
	e.hist = append(e.hist, sentVersion{version, tag, lines})
	if len(e.hist) > historyDepth {
		e.hist = append(e.hist[:0], e.hist[len(e.hist)-historyDepth:]...)
	}
}

// --- diagnostics ---

func (s *Server) convert(items []Diagnostic, lines []string) []DiagItem {
	out := make([]DiagItem, 0, len(items))
	for _, d := range items {
		sev := d.Severity
		if sev == 0 {
			sev = SeverityError
		}
		out = append(out, DiagItem{
			Range:    RangeToBytes(lines, d.Range, s.enc),
			Severity: sev,
			Message:  d.Message,
			Source:   d.Source,
			Code:     codeString(d.Code),
		})
	}
	return out
}

func codeString(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var str string
	if json.Unmarshal(raw, &str) == nil {
		return str
	}
	return string(raw)
}

// docLocked finds a document PAD sent by the URI a server wrote for it: the
// same URI, or failing that the same file written another way (on Windows a
// server may send file:///c%3A/... for file:///C:/...; see URIKey). It
// returns PAD's URI. s.mu must be held.
func (s *Server) docLocked(uri string) (string, *docEntry) {
	if e := s.docs[uri]; e != nil {
		return uri, e
	}
	key := URIKey(uri)
	for u, e := range s.docs {
		if URIKey(u) == key {
			return u, e
		}
	}
	return uri, nil
}

// onDiagnostics runs on the connection's reading goroutine.
func (s *Server) onDiagnostics(p PublishDiagnosticsParams) {
	if s.opt.Callbacks.Diagnostics == nil {
		return
	}
	s.mu.Lock()
	uri, e := s.docLocked(p.URI)
	var hist []sentVersion
	if e != nil {
		hist = append(hist, e.hist...)
	}
	s.mu.Unlock()
	if len(hist) == 0 {
		return // not a document we sent: other files of the project
	}
	sv := hist[len(hist)-1]
	if p.Version != nil {
		found := false
		for _, h := range hist {
			if h.version == *p.Version {
				sv, found = h, true
			}
		}
		if !found {
			return // too old to convert; a newer answer follows the newer text
		}
	}
	s.opt.Callbacks.Diagnostics(DiagnosticsUpdate{URI: uri, Tag: sv.tag, Items: s.convert(p.Diagnostics, sv.lines)})
}

// schedulePull asks for the document's diagnostics a little after its last
// change, when the server offers pull diagnostics (it may push as well; both
// are accepted).
func (s *Server) schedulePull(uri string) {
	if !s.cl.Capabilities.DiagnosticProvider || s.opt.Callbacks.Diagnostics == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopping {
		return
	}
	if t := s.timers[uri]; t != nil {
		t.Reset(s.opt.PullDelay)
		return
	}
	s.timers[uri] = time.AfterFunc(s.opt.PullDelay, func() { s.pull(uri) })
}

func (s *Server) pull(uri string) {
	s.mu.Lock()
	delete(s.timers, uri)
	e := s.docs[uri]
	var sv sentVersion
	if e != nil && len(e.hist) > 0 && !s.stopping {
		sv = e.hist[len(e.hist)-1]
	}
	if sv.lines == nil {
		s.mu.Unlock()
		return
	}
	s.wg.Add(1)
	s.mu.Unlock()
	defer s.wg.Done()
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	rep, err := s.cl.PullDiagnostics(ctx, uri)
	if err != nil || rep.Kind != "full" {
		return
	}
	s.opt.Callbacks.Diagnostics(DiagnosticsUpdate{URI: uri, Tag: sv.tag, Items: s.convert(rep.Items, sv.lines)})
}

// --- messages and configuration ---

func (s *Server) onShowMessage(p ShowMessageParams) {
	if p.Type == 1 || p.Type == 2 {
		if s.opt.Callbacks.Message != nil {
			s.opt.Callbacks.Message(p.Type, p.Message)
		}
	}
	s.opt.Log.Printf("%s: showMessage(%d): %s", s.opt.Name, p.Type, p.Message)
}

func (s *Server) onLogMessage(p LogMessageParams) {
	s.opt.Log.Printf("%s: %s", s.opt.Name, p.Message)
}

// configuration answers workspace/configuration from init_options: an item
// without a section gets the whole table; an item with one gets the entry at
// that dotted path ("python.analysis" is table["python"]["analysis"]) or
// null.
func (s *Server) configuration(p ConfigurationParams) []json.RawMessage {
	out := make([]json.RawMessage, len(p.Items))
	for i, it := range p.Items {
		out[i] = json.RawMessage("null")
		if len(s.opt.InitOptions) == 0 {
			continue
		}
		var v any = s.opt.InitOptions
		if it.Section != "" {
			for _, part := range strings.Split(it.Section, ".") {
				m, ok := v.(map[string]any)
				if !ok {
					v = nil
					break
				}
				v = m[part]
			}
		}
		if v == nil {
			continue
		}
		if b, err := json.Marshal(v); err == nil {
			out[i] = b
		}
	}
	return out
}

// --- ending ---

// watch reports a server that ends by itself.
func (s *Server) watch() {
	// Kill waits for this goroutine too, so it must be counted out before
	// the final Kill below.
	counted := true
	defer func() {
		if counted {
			s.wg.Done()
		}
	}()
	select {
	case <-s.cl.Conn().Done():
	case <-s.proc.Exited():
		// The process is gone; let the reader take what is left in the pipe.
		select {
		case <-s.cl.Conn().Done():
		case <-time.After(100 * time.Millisecond):
		}
	case <-s.stop:
		return
	}
	s.mu.Lock()
	stopping := s.stopping
	s.mu.Unlock()
	if stopping {
		return
	}
	err := s.cl.Conn().Err()
	if err == nil || errors.Is(err, ErrClosed) {
		if xe := s.proc.ExitErr(); xe != nil {
			err = xe
		}
	}
	if err == nil {
		err = errors.New("server exited")
	}
	s.opt.Log.Printf("%s: ended unexpectedly: %v", s.opt.Name, err)
	if s.opt.Callbacks.Exit != nil {
		s.opt.Callbacks.Exit(err)
	}
	counted = false
	s.wg.Done()
	s.Kill() // the process tree may still be there
}

// markStopping stops the sender and the watcher's reporting. It reports
// whether this call did it.
func (s *Server) markStopping() bool {
	s.mu.Lock()
	if s.stopping {
		s.mu.Unlock()
		return false
	}
	s.stopping = true
	for _, t := range s.timers {
		t.Stop()
	}
	s.timers = map[string]*time.Timer{}
	s.mu.Unlock()
	close(s.stop)
	return true
}

// Kill ends the server at once, with its whole process tree, and waits for
// everything it started to finish. It is the last resort; Shutdown is the
// polite way. Safe to call repeatedly.
func (s *Server) Kill() {
	s.markStopping()
	s.cancel()
	s.proc.Kill()
	s.cl.Close()
	<-s.proc.Exited()
	s.wg.Wait()
}

// Shutdown asks the server to exit (shutdown, then exit), waits at most
// timeout for it, then kills whatever is left. It blocks for at most about
// timeout plus a moment: call it from a goroutine, not the UI's. Safe to
// call repeatedly.
func (s *Server) Shutdown(timeout time.Duration) {
	if !s.markStopping() {
		s.Kill()
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	// The handshake writes through the connection with ctx, not through the
	// queue: a server that stopped reading cannot hold it up past timeout.
	s.cl.Shutdown(ctx) // always closes the connection
	select {
	case <-s.proc.Exited():
	case <-ctx.Done():
	}
	s.Kill()
}
