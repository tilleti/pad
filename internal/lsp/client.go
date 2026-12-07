package lsp

import (
	"context"
	"encoding/json"
	"io"
	"time"
)

// Handlers receive what the server sends unasked. They run on the
// connection's reading goroutine, in order: hand the data to another
// goroutine and return. Nil functions are ignored.
type Handlers struct {
	Diagnostics func(PublishDiagnosticsParams)
	ShowMessage func(ShowMessageParams)
	LogMessage  func(LogMessageParams)
	// Configuration answers workspace/configuration with one value per item
	// (PAD's init_options table). Nil, or too few values, answers null.
	Configuration func(ConfigurationParams) []json.RawMessage
}

// StartParams is what the caller decides about the initialize request.
type StartParams struct {
	ProcessID             int               // PAD's process id; 0 sends null
	RootURI               string            // "" sends null
	WorkspaceFolders      []WorkspaceFolder // nil sends null
	InitializationOptions json.RawMessage   // optional
	ClientName            string            // default "pad"
	ClientVersion         string
	Timeout               time.Duration // for initialize; 0 = 30 s
}

// DefaultInitTimeout bounds initialize when StartParams.Timeout is 0.
const DefaultInitTimeout = 30 * time.Second

// Client is one initialized language server session. Starting and stopping
// the process is the caller's job; Client only speaks the protocol.
type Client struct {
	conn     *Conn
	handlers Handlers

	// Set by Start, read-only afterwards.
	Capabilities ServerCapabilities
	Encoding     Encoding
	ServerName   string
}

// NewClient starts reading from rwc (the server's stdio). Call Start next.
func NewClient(rwc io.ReadWriteCloser, h Handlers) *Client {
	c := &Client{handlers: h}
	c.conn = NewConn(rwc, Handler{Notification: c.notification, Request: c.request})
	return c
}

// Conn is the underlying connection (for Done, Err, Close).
func (c *Client) Conn() *Conn { return c.conn }

// Call makes a raw request on the connection.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	return c.conn.Call(ctx, method, params, result)
}

// Start performs initialize and initialized. On failure it closes the
// connection and returns the error. On success Capabilities and Encoding
// are set.
func (c *Client) Start(ctx context.Context, p StartParams) error {
	timeout := p.Timeout
	if timeout <= 0 {
		timeout = DefaultInitTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	params := InitializeParams{
		ClientInfo:            &ClientInfo{Name: p.ClientName, Version: p.ClientVersion},
		InitializationOptions: p.InitializationOptions,
		Capabilities:          DefaultClientCapabilities(),
		WorkspaceFolders:      p.WorkspaceFolders,
	}
	if params.ClientInfo.Name == "" {
		params.ClientInfo.Name = "pad"
	}
	if p.ProcessID != 0 {
		params.ProcessID = &p.ProcessID
	}
	if p.RootURI != "" {
		params.RootURI = &p.RootURI
	}
	var res InitializeResult
	if err := c.conn.Call(ctx, MethodInitialize, params, &res); err != nil {
		c.conn.Close()
		return err
	}
	c.Capabilities = res.Capabilities
	c.Encoding = ParseEncoding(res.Capabilities.PositionEncoding)
	if res.ServerInfo != nil {
		c.ServerName = res.ServerInfo.Name
	}
	if err := c.conn.NotifyContext(ctx, MethodInitialized, struct{}{}); err != nil {
		c.conn.Close()
		return err
	}
	return nil
}

// Shutdown sends shutdown, then exit, then closes the connection. ctx bounds
// the wait (the caller kills the process afterwards if it lingers). It
// always closes the connection and returns the first error.
func (c *Client) Shutdown(ctx context.Context) error {
	err := c.conn.Call(ctx, MethodShutdown, nil, nil)
	if nerr := c.conn.NotifyContext(ctx, MethodExit, nil); err == nil {
		err = nerr
	}
	c.conn.Close()
	return err
}

// Close closes the connection without the shutdown handshake.
func (c *Client) Close() error { return c.conn.Close() }

func (c *Client) notification(method string, params json.RawMessage) {
	switch method {
	case MethodPublishDiagnostics:
		var p PublishDiagnosticsParams
		if c.handlers.Diagnostics != nil && json.Unmarshal(params, &p) == nil {
			c.handlers.Diagnostics(p)
		}
	case MethodShowMessage:
		var p ShowMessageParams
		if c.handlers.ShowMessage != nil && json.Unmarshal(params, &p) == nil {
			c.handlers.ShowMessage(p)
		}
	case MethodLogMessage:
		var p LogMessageParams
		if c.handlers.LogMessage != nil && json.Unmarshal(params, &p) == nil {
			c.handlers.LogMessage(p)
		}
	}
}

func (c *Client) request(method string, params json.RawMessage) (any, error) {
	switch method {
	case MethodConfiguration:
		var p ConfigurationParams
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, &Error{Code: -32602, Message: "invalid params"}
		}
		var vals []json.RawMessage
		if c.handlers.Configuration != nil {
			vals = c.handlers.Configuration(p)
		}
		out := make([]json.RawMessage, len(p.Items))
		for i := range out {
			if i < len(vals) && len(vals[i]) > 0 {
				out[i] = vals[i]
			} else {
				out[i] = json.RawMessage("null")
			}
		}
		return out, nil
	case "client/registerCapability", "client/unregisterCapability", "window/workDoneProgress/create":
		// Accepted and ignored: PAD does not use dynamic registration or
		// progress, but servers wait for the answer.
		return nil, nil
	}
	return nil, MethodNotFound(method)
}

// Hover asks for hover information. It returns nil when there is none.
func (c *Client) Hover(ctx context.Context, uri string, pos Position) (*Hover, error) {
	var h *Hover
	err := c.conn.Call(ctx, MethodHover, TextDocumentPositionParams{TextDocumentIdentifier{uri}, pos}, &h)
	return h, err
}

// Definition asks for the definition locations (LocationLinks reduced to
// locations).
func (c *Client) Definition(ctx context.Context, uri string, pos Position) ([]Location, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, MethodDefinition, TextDocumentPositionParams{TextDocumentIdentifier{uri}, pos}, &raw); err != nil {
		return nil, err
	}
	return ParseLocations(raw)
}

// Completion asks for completions at pos.
func (c *Client) Completion(ctx context.Context, uri string, pos Position) (CompletionResult, error) {
	var raw json.RawMessage
	if err := c.conn.Call(ctx, MethodCompletion, TextDocumentPositionParams{TextDocumentIdentifier{uri}, pos}, &raw); err != nil {
		return CompletionResult{}, err
	}
	return ParseCompletion(raw)
}

// PullDiagnostics asks for a document's diagnostics (for servers that only
// offer textDocument/diagnostic).
func (c *Client) PullDiagnostics(ctx context.Context, uri string) (DocumentDiagnosticReport, error) {
	var r DocumentDiagnosticReport
	err := c.conn.Call(ctx, MethodPullDiagnostics, DocumentDiagnosticParams{TextDocument: TextDocumentIdentifier{uri}}, &r)
	return r, err
}

// NewDocument returns the sync state for a document on this server, using
// the negotiated encoding and sync kind. Nothing is sent yet.
func (c *Client) NewDocument(uri, languageID string) *Document {
	return &Document{URI: uri, LanguageID: languageID, enc: c.Encoding, caps: c.Capabilities}
}

// Open sends didOpen with the document's lines.
func (c *Client) Open(d *Document, lines []string) error {
	return c.conn.Notify(MethodDidOpen, d.Open(lines))
}

// Change sends didChange if the text differs from what the server has. It
// does nothing (and returns nil) if nothing changed or the server does not
// want changes.
func (c *Client) Change(d *Document, lines []string) error {
	p, ok := d.Change(lines)
	if !ok {
		return nil
	}
	return c.conn.Notify(MethodDidChange, p)
}

// Save sends didSave, if the server asked for it.
func (c *Client) Save(d *Document, lines []string) error {
	p, ok := d.Save(lines)
	if !ok {
		return nil
	}
	return c.conn.Notify(MethodDidSave, p)
}

// CloseDocument sends didClose.
func (c *Client) CloseDocument(d *Document) error {
	return c.conn.Notify(MethodDidClose, d.Close())
}
