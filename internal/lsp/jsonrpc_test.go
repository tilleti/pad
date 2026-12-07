package lsp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"runtime"
	"strings"
	"testing"
	"testing/iotest"
	"time"
)

func frame(body string) string {
	return fmt.Sprintf("Content-Length: %d\r\n\r\n%s", len(body), body)
}

func TestReadFrame(t *testing.T) {
	long := strings.Repeat("x", 3<<20) // above the 1 MiB single-allocation path
	tests := []struct {
		name  string
		in    string
		wants []string // bodies expected, in order
		err   string   // substring of the error after wants, "" for clean EOF
	}{
		{"one", frame(`{"a":1}`), []string{`{"a":1}`}, ""},
		{"back to back", frame(`{"a":1}`) + frame(`{"b":2}`) + frame(`{}`), []string{`{"a":1}`, `{"b":2}`, `{}`}, ""},
		{"extra headers", "Content-Type: application/vscode-jsonrpc; charset=utf-8\r\nContent-Length: 2\r\nX-Other: y\r\n\r\n{}", []string{`{}`}, ""},
		{"lowercase and spaces", "content-length:   2 \r\n\r\n{}", []string{`{}`}, ""},
		{"bare newlines", "Content-Length: 2\n\n{}", []string{`{}`}, ""},
		{"big", frame(long), []string{long}, ""},
		{"empty stream", "", nil, ""},
		{"no content length", "Content-Type: x\r\n\r\n{}", nil, "without Content-Length"},
		{"non-numeric length", "Content-Length: abc\r\n\r\n{}", nil, "bad Content-Length"},
		{"negative length", "Content-Length: -5\r\n\r\n{}", nil, "bad Content-Length"},
		{"too big", fmt.Sprintf("Content-Length: %d\r\n\r\n", MaxMessageSize+1), nil, "exceeds"},
		{"no colon", "Content-Length 2\r\n\r\n{}", nil, "malformed header"},
		{"truncated body", "Content-Length: 10\r\n\r\n{}", nil, "unexpected EOF"},
		{"truncated header", "Content-Length: 2\r\n", nil, "unexpected EOF"},
		{"header line too long", "X: " + strings.Repeat("y", 5000) + "\r\n\r\n", nil, "buffer full"},
		{"good then bad", frame(`{}`) + "garbage\r\n\r\n", []string{`{}`}, "malformed header"},
	}
	readers := map[string]func(io.Reader) io.Reader{
		"whole":   func(r io.Reader) io.Reader { return r },
		"1 byte":  iotest.OneByteReader,
		"halving": iotest.HalfReader,
	}
	for _, tc := range tests {
		for rn, wrap := range readers {
			if rn == "1 byte" && len(tc.in) > 1<<20 {
				continue // slow and adds nothing
			}
			t.Run(tc.name+"/"+rn, func(t *testing.T) {
				br := bufio.NewReaderSize(wrap(strings.NewReader(tc.in)), 4096)
				for i, want := range tc.wants {
					got, err := readFrame(br)
					if err != nil || string(got) != want {
						t.Fatalf("message %d: got %d bytes, err %v; want %d bytes", i, len(got), err, len(want))
					}
				}
				_, err := readFrame(br)
				switch {
				case tc.err == "" && err != io.EOF:
					t.Fatalf("want clean EOF, got %v", err)
				case tc.err != "" && (err == nil || !strings.Contains(err.Error(), tc.err)):
					t.Fatalf("want error containing %q, got %v", tc.err, err)
				}
			})
		}
	}
}

func TestWriteFrameRoundTrip(t *testing.T) {
	var buf bytes.Buffer
	for _, b := range []string{`{"a":"é😀"}`, `{}`} {
		if err := writeFrame(&buf, []byte(b)); err != nil {
			t.Fatal(err)
		}
	}
	br := bufio.NewReader(&buf)
	for _, want := range []string{`{"a":"é😀"}`, `{}`} {
		got, err := readFrame(br)
		if err != nil || string(got) != want {
			t.Fatalf("got %q, %v", got, err)
		}
	}
}

// peer is the test's hand-driven other end of a Conn.
type peer struct {
	t  *testing.T
	c  net.Conn
	br *bufio.Reader
}

func newPair(t *testing.T, h Handler) (*Conn, *peer) {
	a, b := net.Pipe()
	conn := NewConn(a, h)
	t.Cleanup(func() { conn.Close(); b.Close() })
	return conn, &peer{t: t, c: b, br: bufio.NewReader(b)}
}

func (p *peer) read() message {
	p.t.Helper()
	p.c.SetReadDeadline(time.Now().Add(5 * time.Second))
	body, err := readFrame(p.br)
	if err != nil {
		p.t.Fatalf("peer read: %v", err)
	}
	var m message
	if err := json.Unmarshal(body, &m); err != nil {
		p.t.Fatal(err)
	}
	return m
}

func (p *peer) send(s string) {
	p.t.Helper()
	p.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(p.c, frame(s)); err != nil {
		p.t.Fatalf("peer write: %v", err)
	}
}

func (p *peer) reply(id json.RawMessage, result string) {
	p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":%s}`, id, result))
}

func TestCallResult(t *testing.T) {
	conn, p := newPair(t, Handler{})
	var out struct{ N int }
	errc := make(chan error, 1)
	go func() { errc <- conn.Call(context.Background(), "m", map[string]int{"x": 1}, &out) }()
	m := p.read()
	if m.Method != "m" || string(m.Params) != `{"x":1}` || len(m.ID) == 0 {
		t.Fatalf("request: %+v", m)
	}
	p.reply(m.ID, `{"N":7}`)
	if err := <-errc; err != nil || out.N != 7 {
		t.Fatalf("err %v out %+v", err, out)
	}
}

func TestCallNullResultAndNilParams(t *testing.T) {
	conn, p := newPair(t, Handler{})
	errc := make(chan error, 1)
	var out *struct{ A int }
	go func() { errc <- conn.Call(context.Background(), "m", nil, &out) }()
	m := p.read()
	if m.Params != nil {
		t.Fatalf("nil params must be omitted, got %s", m.Params)
	}
	p.reply(m.ID, `null`)
	if err := <-errc; err != nil || out != nil {
		t.Fatalf("err %v out %v", err, out)
	}
}

func TestCallConcurrentIDs(t *testing.T) {
	conn, p := newPair(t, Handler{})
	const n = 20
	errc := make(chan error, n)
	for i := 0; i < n; i++ {
		go func() {
			var s string
			errc <- conn.Call(context.Background(), "echo", nil, &s)
		}()
	}
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		m := p.read()
		if seen[string(m.ID)] {
			t.Fatalf("duplicate id %s", m.ID)
		}
		seen[string(m.ID)] = true
		p.reply(m.ID, fmt.Sprintf(`"%s"`, m.ID))
	}
	for i := 0; i < n; i++ {
		if err := <-errc; err != nil {
			t.Fatal(err)
		}
	}
}

func TestErrorResponse(t *testing.T) {
	conn, p := newPair(t, Handler{})
	errc := make(chan error, 1)
	go func() { errc <- conn.Call(context.Background(), "m", nil, nil) }()
	m := p.read()
	p.send(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32801,"message":"content modified","data":{"k":1}}}`, m.ID))
	err := <-errc
	var e *Error
	if !errors.As(err, &e) || e.Code != -32801 || e.Message != "content modified" || string(e.Data) != `{"k":1}` {
		t.Fatalf("got %#v", err)
	}
	if !strings.Contains(err.Error(), "-32801") {
		t.Fatalf("message: %q", err.Error())
	}
}

func TestNotify(t *testing.T) {
	conn, p := newPair(t, Handler{})
	go conn.Notify("textDocument/didSave", map[string]string{"a": "b"})
	m := p.read()
	if m.Method != "textDocument/didSave" || len(m.ID) != 0 || string(m.Params) != `{"a":"b"}` {
		t.Fatalf("got %+v", m)
	}
}

func TestCallTimeoutSendsCancel(t *testing.T) {
	conn, p := newPair(t, Handler{})
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	errc := make(chan error, 1)
	go func() { errc <- conn.Call(ctx, "slow", nil, nil) }()
	req := p.read()
	if err := <-errc; !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	c := p.read()
	var params struct{ ID json.RawMessage }
	json.Unmarshal(c.Params, &params)
	if c.Method != "$/cancelRequest" || string(params.ID) != string(req.ID) {
		t.Fatalf("cancel: %+v for request %s", c, req.ID)
	}
	// A late answer to the cancelled call is ignored and the connection works.
	p.reply(req.ID, `1`)
	go func() { errc <- conn.Call(context.Background(), "next", nil, nil) }()
	m := p.read()
	p.reply(m.ID, `null`)
	if err := <-errc; err != nil {
		t.Fatal(err)
	}
}

func TestCallCancelBeforeWriteDoesNotBlock(t *testing.T) {
	// The peer never reads: a Call with a deadline must still return.
	a, b := net.Pipe()
	defer b.Close()
	conn := NewConn(a, Handler{})
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- conn.Call(ctx, "m", nil, nil) }()
	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Call blocked on a peer that does not read")
	}
}

func TestIncomingNotification(t *testing.T) {
	got := make(chan string, 2)
	_, p := newPair(t, Handler{Notification: func(m string, params json.RawMessage) {
		got <- m + " " + string(params)
	}})
	p.send(`{"jsonrpc":"2.0","method":"a","params":{"x":1}}`)
	p.send(`{"jsonrpc":"2.0","method":"b"}`)
	if v := <-got; v != `a {"x":1}` {
		t.Fatal(v)
	}
	if v := <-got; v != `b ` {
		t.Fatal(v)
	}
}

func TestServerRequests(t *testing.T) {
	_, p := newPair(t, Handler{Request: func(method string, params json.RawMessage) (any, error) {
		switch method {
		case "ok":
			return []int{1, 2}, nil
		case "nil":
			return nil, nil
		case "typed":
			return nil, &Error{Code: -32602, Message: "bad params"}
		}
		return nil, errors.New("boom")
	}})
	p.send(`{"jsonrpc":"2.0","id":"s1","method":"ok"}`)
	p.send(`{"jsonrpc":"2.0","id":2,"method":"nil"}`)
	p.send(`{"jsonrpc":"2.0","id":3,"method":"typed"}`)
	p.send(`{"jsonrpc":"2.0","id":4,"method":"other"}`)
	// Replies may arrive in any order (written from separate goroutines).
	got := map[string]message{}
	for i := 0; i < 4; i++ {
		m := p.read()
		got[string(m.ID)] = m
	}
	if m := got[`"s1"`]; string(m.Result) != `[1,2]` {
		t.Errorf("ok: %+v", m)
	}
	if m := got[`2`]; string(m.Result) != `null` || m.Error != nil {
		t.Errorf("nil result must be sent as null: %+v", m)
	}
	if m := got[`3`]; m.Error == nil || m.Error.Code != -32602 {
		t.Errorf("typed: %+v", m)
	}
	if m := got[`4`]; m.Error == nil || m.Error.Code != CodeInternalError || m.Error.Message != "boom" {
		t.Errorf("plain error: %+v", m)
	}
}

func TestUnsupportedServerRequestIsMethodNotFound(t *testing.T) {
	_, p := newPair(t, Handler{}) // no handlers at all
	p.send(`{"jsonrpc":"2.0","id":9,"method":"workspace/applyEdit","params":{}}`)
	m := p.read()
	if string(m.ID) != `9` || m.Error == nil || m.Error.Code != CodeMethodNotFound {
		t.Fatalf("got %+v", m)
	}
}

func TestMalformedStreamClosesConnection(t *testing.T) {
	for name, bad := range map[string]string{
		"bad length":   "Content-Length: nope\r\n\r\n",
		"no length":    "Foo: bar\r\n\r\n",
		"bad json":     frame(`{not json`),
		"too big":      fmt.Sprintf("Content-Length: %d\r\n\r\n", MaxMessageSize+1),
		"junk header":  "this is not a header\r\n\r\n",
		"binary noise": "\x00\x01\x02\r\n\r\n",
	} {
		t.Run(name, func(t *testing.T) {
			conn, p := newPair(t, Handler{})
			errc := make(chan error, 1)
			go func() { errc <- conn.Call(context.Background(), "m", nil, nil) }()
			p.read()
			p.send2(bad)
			select {
			case err := <-errc:
				if err == nil || errors.Is(err, ErrClosed) {
					t.Fatalf("pending call should fail with the framing error, got %v", err)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("pending call not failed")
			}
			<-conn.Done()
			if err := conn.Call(context.Background(), "m", nil, nil); err == nil {
				t.Fatal("call on a closed connection succeeded")
			}
		})
	}
}

// send2 writes raw bytes.
func (p *peer) send2(s string) {
	p.c.SetWriteDeadline(time.Now().Add(5 * time.Second))
	io.WriteString(p.c, s)
}

func TestPeerHangUpFailsPendingCalls(t *testing.T) {
	conn, p := newPair(t, Handler{})
	errc := make(chan error, 1)
	go func() { errc <- conn.Call(context.Background(), "m", nil, nil) }()
	p.read()
	p.c.Close()
	if err := <-errc; !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}
	if !errors.Is(conn.Err(), ErrClosed) {
		t.Fatalf("Err: %v", conn.Err())
	}
}

func TestCloseFailsPendingAndIsIdempotent(t *testing.T) {
	conn, p := newPair(t, Handler{})
	errc := make(chan error, 1)
	go func() { errc <- conn.Call(context.Background(), "m", nil, nil) }()
	p.read()
	conn.Close()
	if err := <-errc; !errors.Is(err, ErrClosed) {
		t.Fatalf("got %v", err)
	}
	conn.Close()
	if err := conn.Notify("x", nil); !errors.Is(err, ErrClosed) {
		t.Fatalf("Notify after Close: %v", err)
	}
}

func settledGoroutines(t *testing.T, max int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		n := runtime.NumGoroutine()
		if n <= max {
			return
		}
		if time.Now().After(deadline) {
			buf := make([]byte, 1<<16)
			buf = buf[:runtime.Stack(buf, true)]
			t.Fatalf("goroutine leak: %d running, expected at most %d\n%s", n, max, buf)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestNoGoroutineLeaks(t *testing.T) {
	before := runtime.NumGoroutine()
	for i := 0; i < 20; i++ {
		a, b := net.Pipe()
		conn := NewConn(a, Handler{Request: func(string, json.RawMessage) (any, error) { return 1, nil }})
		peerDone := make(chan struct{})
		go func() { // a tiny echo server
			defer close(peerDone)
			br := bufio.NewReader(b)
			for {
				body, err := readFrame(br)
				if err != nil {
					return
				}
				var m message
				json.Unmarshal(body, &m)
				if len(m.ID) > 0 && m.Method != "" {
					io.WriteString(b, frame(fmt.Sprintf(`{"jsonrpc":"2.0","id":%s,"result":true}`, m.ID)))
				}
			}
		}()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		if err := conn.Call(ctx, "m", nil, nil); err != nil {
			t.Fatal(err)
		}
		cancel()
		// A call that times out, and a server request answered.
		ctx, cancel = context.WithTimeout(context.Background(), time.Millisecond)
		_ = conn.Call(ctx, "m", nil, nil)
		cancel()
		io.WriteString(b, frame(`{"jsonrpc":"2.0","id":5,"method":"x"}`))
		conn.Close()
		b.Close()
		<-peerDone
	}
	settledGoroutines(t, before)
}

func TestNoGoroutineLeakWhenPeerStopsReading(t *testing.T) {
	before := runtime.NumGoroutine()
	a, b := net.Pipe()
	conn := NewConn(a, Handler{})
	for i := 0; i < 5; i++ {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
		conn.Call(ctx, "m", nil, nil) // blocked write, abandoned at the deadline
		cancel()
	}
	conn.Close() // unblocks the stuck writers
	b.Close()
	settledGoroutines(t, before)
}
