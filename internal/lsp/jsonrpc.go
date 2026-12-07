package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// MaxMessageSize is the largest message body the reader accepts.
const MaxMessageSize = 64 << 20

// JSON-RPC and LSP error codes PAD produces or checks.
const (
	CodeMethodNotFound   = -32601
	CodeInternalError    = -32603
	CodeRequestCancelled = -32800
)

// ErrClosed is returned by calls on a Conn that was closed (by Close, or
// because the other side hung up).
var ErrClosed = errors.New("lsp: connection closed")

// Error is an error response sent by the other side of a call.
type Error struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("lsp error %d: %s", e.Code, e.Message) }

// Handler receives what the other side sends unasked. Both functions run on
// the connection's single reading goroutine, in arrival order, so they must
// return quickly (hand work to another goroutine) and must not call Close or
// wait for a Call result. A nil function means: ignore notifications, answer
// requests with "method not found".
type Handler struct {
	// Notification gets every incoming notification.
	Notification func(method string, params json.RawMessage)
	// Request answers an incoming request. Return the result to send, or an
	// error: an *Error is sent as is, any other error becomes -32603.
	Request func(method string, params json.RawMessage) (any, error)
}

// message is any incoming JSON-RPC message.
type message struct {
	ID     json.RawMessage `json:"id,omitempty"`
	Method string          `json:"method,omitempty"`
	Params json.RawMessage `json:"params,omitempty"`
	Result json.RawMessage `json:"result,omitempty"`
	Error  *Error          `json:"error,omitempty"`
}

type outRequest struct {
	JSONRPC string `json:"jsonrpc"`
	ID      int64  `json:"id"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type outNotification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params,omitempty"`
}

type outResult struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result"`
}

type outError struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Error   *Error          `json:"error"`
}

type response struct {
	result json.RawMessage
	err    error
}

// Conn is a JSON-RPC 2.0 connection with Content-Length framing. It is safe
// for concurrent use. A goroutine reads incoming messages from the moment
// NewConn returns until the connection ends.
type Conn struct {
	rwc     io.ReadWriteCloser
	h       Handler
	wmu     sync.Mutex // serializes writes
	mu      sync.Mutex // guards the fields below
	pending map[int64]chan response
	nextID  int64
	err     error // why the connection ended; nil while open
	closing atomic.Bool
	done    chan struct{} // closed when the reading goroutine has exited
}

// NewConn starts reading from rwc.
func NewConn(rwc io.ReadWriteCloser, h Handler) *Conn {
	c := &Conn{rwc: rwc, h: h, pending: map[int64]chan response{}, done: make(chan struct{})}
	go c.readLoop()
	return c
}

// Done is closed when the connection has ended.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended (ErrClosed after Close or a clean hang-up,
// otherwise the read or framing error), or nil while it is open.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// Close closes the transport and waits for the reading goroutine to exit.
// Pending calls fail with ErrClosed. It is safe to call more than once.
func (c *Conn) Close() error {
	c.closing.Store(true)
	c.rwc.Close()
	<-c.done
	return nil
}

func (c *Conn) readLoop() {
	defer close(c.done)
	br := bufio.NewReaderSize(c.rwc, 64<<10)
	var err error
	for {
		var body []byte
		if body, err = readFrame(br); err != nil {
			break
		}
		var m message
		if err = json.Unmarshal(body, &m); err != nil {
			err = fmt.Errorf("lsp: bad JSON message: %w", err)
			break
		}
		c.dispatch(&m)
	}
	c.fail(err)
}

// fail ends the connection: records why, fails pending calls, closes the
// transport (so a malformed stream is not read further).
func (c *Conn) fail(err error) {
	if err == nil || err == io.EOF || c.closing.Load() {
		err = ErrClosed
	}
	c.mu.Lock()
	if c.err == nil {
		c.err = err
	}
	pending := c.pending
	c.pending = map[int64]chan response{}
	c.mu.Unlock()
	for _, ch := range pending {
		ch <- response{err: err} // buffered: never blocks
	}
	c.rwc.Close()
}

func (c *Conn) dispatch(m *message) {
	switch {
	case m.Method != "" && len(m.ID) > 0:
		c.serveRequest(m)
	case m.Method != "":
		if c.h.Notification != nil {
			c.h.Notification(m.Method, m.Params)
		}
	case len(m.ID) > 0:
		id, err := strconv.ParseInt(string(m.ID), 10, 64)
		if err != nil {
			return // not one of our ids (e.g. null)
		}
		c.mu.Lock()
		ch := c.pending[id]
		delete(c.pending, id)
		c.mu.Unlock()
		if ch == nil {
			return // cancelled or unknown
		}
		if m.Error != nil {
			ch <- response{err: m.Error}
		} else {
			ch <- response{result: m.Result}
		}
	}
}

func (c *Conn) serveRequest(m *message) {
	var out any
	if c.h.Request == nil {
		out = outError{JSONRPC: "2.0", ID: m.ID, Error: MethodNotFound(m.Method)}
	} else if res, err := c.h.Request(m.Method, m.Params); err != nil {
		var e *Error
		if !errors.As(err, &e) {
			e = &Error{Code: CodeInternalError, Message: err.Error()}
		}
		out = outError{JSONRPC: "2.0", ID: m.ID, Error: e}
	} else {
		out = outResult{JSONRPC: "2.0", ID: m.ID, Result: res}
	}
	// Written from another goroutine: if the peer stopped reading, the
	// reading goroutine must not block here. It ends when the pipe closes.
	go c.write(context.Background(), out)
}

// MethodNotFound returns the error to answer an unsupported request with.
func MethodNotFound(method string) *Error {
	return &Error{Code: CodeMethodNotFound, Message: "method not found: " + method}
}

// write marshals v and sends it as one frame. It gives up waiting when ctx
// ends (the frame may still be written later if the pipe unblocks).
func (c *Conn) write(ctx context.Context, v any) error {
	body, err := json.Marshal(v)
	if err != nil {
		return err
	}
	send := func() error {
		c.wmu.Lock()
		defer c.wmu.Unlock()
		return writeFrame(c.rwc, body)
	}
	if ctx.Done() == nil {
		return send()
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	errc := make(chan error, 1)
	go func() { errc <- send() }()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

// Notify sends a notification. Params may be nil. It blocks while the
// transport is full; call it from a goroutine that may wait.
func (c *Conn) Notify(method string, params any) error {
	return c.NotifyContext(context.Background(), method, params)
}

// NotifyContext is Notify that stops waiting when ctx ends.
func (c *Conn) NotifyContext(ctx context.Context, method string, params any) error {
	if err := c.Err(); err != nil {
		return err
	}
	return c.write(ctx, outNotification{JSONRPC: "2.0", Method: method, Params: params})
}

// Call sends a request and waits for the answer, decoding the result into
// result (a pointer; nil to ignore it). A server error is returned as an
// *Error. If ctx ends first, Call returns ctx.Err() and tells the server with
// $/cancelRequest.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.err != nil {
		err := c.err
		c.mu.Unlock()
		return err
	}
	c.nextID++
	id := c.nextID
	c.pending[id] = ch
	c.mu.Unlock()

	forget := func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}
	if err := c.write(ctx, outRequest{JSONRPC: "2.0", ID: id, Method: method, Params: params}); err != nil {
		forget()
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if result != nil && len(r.result) > 0 {
			if err := json.Unmarshal(r.result, result); err != nil {
				return fmt.Errorf("lsp: decoding %s result: %w", method, err)
			}
		}
		return nil
	case <-ctx.Done():
		forget()
		// Tell the server, without making the caller wait for a stuck pipe.
		go func() {
			cctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c.NotifyContext(cctx, "$/cancelRequest", struct {
				ID int64 `json:"id"`
			}{id})
		}()
		return ctx.Err()
	}
}

// readFrame reads one message body. It returns io.EOF only when the stream
// ends cleanly between messages. Header lines other than Content-Length are
// ignored.
func readFrame(br *bufio.Reader) ([]byte, error) {
	length := -1
	first := true
	for {
		line, err := br.ReadSlice('\n')
		if err != nil {
			if err == io.EOF && first && len(line) == 0 {
				return nil, io.EOF
			}
			if err == io.EOF {
				err = io.ErrUnexpectedEOF
			}
			return nil, fmt.Errorf("lsp: reading header: %w", err)
		}
		first = false
		s := strings.TrimRight(string(line), "\r\n")
		if s == "" {
			break
		}
		name, val, ok := strings.Cut(s, ":")
		if !ok {
			return nil, fmt.Errorf("lsp: malformed header line %q", s)
		}
		if strings.EqualFold(strings.TrimSpace(name), "Content-Length") {
			n, err := strconv.Atoi(strings.TrimSpace(val))
			if err != nil || n < 0 {
				return nil, fmt.Errorf("lsp: bad Content-Length %q", strings.TrimSpace(val))
			}
			if n > MaxMessageSize {
				return nil, fmt.Errorf("lsp: message of %d bytes exceeds the %d byte limit", n, MaxMessageSize)
			}
			length = n
		}
	}
	if length < 0 {
		return nil, errors.New("lsp: header without Content-Length")
	}
	if length <= 1<<20 {
		body := make([]byte, length)
		if _, err := io.ReadFull(br, body); err != nil {
			return nil, fmt.Errorf("lsp: reading body: %w", unexpected(err))
		}
		return body, nil
	}
	// Large body: grow as bytes arrive rather than trusting the header.
	var buf bytes.Buffer
	if _, err := io.CopyN(&buf, br, int64(length)); err != nil {
		return nil, fmt.Errorf("lsp: reading body: %w", unexpected(err))
	}
	return buf.Bytes(), nil
}

func unexpected(err error) error {
	if err == io.EOF {
		return io.ErrUnexpectedEOF
	}
	return err
}

// writeFrame writes header and body in a single Write so a frame is never
// interleaved or split by the caller.
func writeFrame(w io.Writer, body []byte) error {
	buf := make([]byte, 0, len(body)+32)
	buf = append(buf, "Content-Length: "...)
	buf = strconv.AppendInt(buf, int64(len(body)), 10)
	buf = append(buf, "\r\n\r\n"...)
	buf = append(buf, body...)
	_, err := w.Write(buf)
	return err
}
