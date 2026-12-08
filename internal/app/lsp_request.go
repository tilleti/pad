package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
)

// Requests to a tab's language server (hover, definition, completion). The
// UI for them is not here; this is the plumbing:
//
//   - the tab's text is sent to the server first (on the sender goroutine, in
//     order with the edits), so the answer is about the text the user sees;
//   - the position is converted to the server's encoding, and every position
//     in the answer back to byte columns;
//   - the call has a timeout (5 s, completion 2 s) and runs off the UI
//     goroutine; the callback is delivered on the UI goroutine through the
//     results channel, always asynchronously (even for an immediate error), so
//     a caller never sees its callback run inside its own call;
//   - an answer for a tab that was edited since is ErrStale, for a tab that
//     was closed ErrDocClosed.
//
// To add another request kind, write a helper like RequestHover: it picks the
// LSP call and how to convert its answer; lspRequest does the rest.

// Request errors besides the server's own and context.DeadlineExceeded.
var (
	// ErrNoServer: no language server is attached to the tab (none for its
	// language, not installed, off, still starting, crashed, buffer too big).
	ErrNoServer = errors.New("no language server for this tab")
	// ErrStale: the tab changed after the request was made; the answer is
	// about older text and was dropped. Ask again.
	ErrStale = errors.New("the text changed while waiting for the language server")
	// ErrDocClosed: the tab was closed (or moved to another server) meanwhile.
	ErrDocClosed = errors.New("the tab was closed while waiting for the language server")
)

// Request timeouts.
const (
	LSPRequestTimeout    = 5 * time.Second
	LSPCompletionTimeout = 2 * time.Second
)

// LSPRange is a span of the buffer in byte columns, End exclusive.
type LSPRange struct{ Start, End buffer.Pos }

// lspRequest is the shared plumbing. call runs on a goroutine of the server
// with the position already converted; its answer is converted by convert on
// the UI goroutine, with the buffer's lines as they were when the request was
// made (lines), then handed to deliver. A lenient request is delivered even
// if the tab was edited meanwhile; the others get ErrStale then.
func (ws *Workspace) lspRequest(d *Doc, timeout time.Duration, pos buffer.Pos, lenient bool,
	call func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error),
	convert func(answer any, enc lsp.Encoding, lines []string) any,
	deliver func(result any, err error)) {
	ws.lspRequestOn(d, d.lsp, timeout, pos, lenient, call, convert, deliver)
}

// lspRequestOn is lspRequest for one attachment of d (d.lsp or d.lspX).
func (ws *Workspace) lspRequestOn(d *Doc, ds *lspDoc, timeout time.Duration, pos buffer.Pos, lenient bool,
	call func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error),
	convert func(answer any, enc lsp.Encoding, lines []string) any,
	deliver func(result any, err error)) {

	fail := func(err error) {
		ws.lsp.bg.Add(1)
		go func() {
			defer ws.lsp.bg.Done()
			ws.lspPostAlways(func() { deliver(nil, err) })
		}()
	}
	if !ws.lsp.on || ws.lsp.closing || ds == nil || !ds.opened || ds.inst == nil || ds.ls == nil || ds.ls.inst != ds.inst {
		fail(ErrNoServer)
		return
	}
	lines := lspSnapshot(d.Buf)
	if lines == nil {
		fail(ErrNoServer)
		return
	}
	inst, uri := ds.inst, ds.uri
	enc := inst.srv.Encoding()
	ver := d.Buf.Version()
	p := lsp.BytesToPos(lines, lsp.BytePos{Line: pos.Line, Col: pos.Col}, enc)
	// The request carries the whole current text, so whatever was waiting to
	// be flushed is covered.
	ds.sentVer, ds.dirty = ver, false

	var answer any
	inst.srv.Request(uri, ver, lines, timeout, func(ctx context.Context, c *lsp.Client) error {
		var err error
		answer, err = call(ctx, c, uri, p)
		return err
	}, func(err error) {
		ws.lspPostAlways(func() {
			switch {
			case err != nil && (errors.Is(err, lsp.ErrStopped) || errors.Is(err, lsp.ErrDocNotOpen) || errors.Is(err, lsp.ErrClosed)):
				deliver(nil, ErrDocClosed)
			case err != nil:
				deliver(nil, err)
			case ws.indexOf(d) < 0 || ds.inst != inst || ds.uri != uri:
				deliver(nil, ErrDocClosed)
			case !lenient && d.Buf.Version() != ver:
				deliver(nil, ErrStale)
			default:
				deliver(convert(answer, enc, lines), nil)
			}
		})
	})
}

// --- hover ---

// LSPHover is the server's hover text (markdown or plain) for a position.
type LSPHover struct {
	Text  string
	Range *LSPRange // the text it is about, when the server said
}

// RequestHover asks for hover information at pos in d. cb gets nil, nil when
// the server has nothing to show.
func (ws *Workspace) RequestHover(d *Doc, pos buffer.Pos, cb func(*LSPHover, error)) {
	ws.lspRequest(d, LSPRequestTimeout, pos, false,
		func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error) {
			h, err := c.Hover(ctx, uri, p)
			if h == nil {
				return (*lsp.Hover)(nil), err
			}
			return h, err
		},
		func(answer any, enc lsp.Encoding, lines []string) any {
			h, _ := answer.(*lsp.Hover)
			if h == nil || strings.TrimSpace(h.Text()) == "" {
				return (*LSPHover)(nil)
			}
			out := &LSPHover{Text: h.Text()}
			if h.Range != nil {
				r := lspRange(lsp.RangeToBytes(lines, *h.Range, enc))
				out.Range = &r
			}
			return out
		},
		func(res any, err error) {
			h, _ := res.(*LSPHover)
			cb(h, err)
		})
}

func lspRange(r lsp.ByteRange) LSPRange {
	return LSPRange{
		Start: buffer.Pos{Line: r.Start.Line, Col: r.Start.Col},
		End:   buffer.Pos{Line: r.End.Line, Col: r.End.Col},
	}
}

// --- definition ---

// LSPTarget is a place a server pointed to, ready to open.
type LSPTarget struct {
	// Path is the file to open. For a location in a scratch's mirror it is
	// the scratch's own file in the pool, never the mirror.
	Path string
	// Doc is the open tab showing it, if any (a scratch's tab for a mirror
	// location).
	Doc *Doc
	// ScratchID is set when the location is in a scratch (its mirror).
	ScratchID string
	// Start and End are byte positions in that file's text.
	Start, End buffer.Pos
	// LineText is the text of Start's line, for a picker.
	LineText string
}

// RequestDefinition asks where the symbol at pos in d is defined. cb gets
// the targets (none: an empty slice).
func (ws *Workspace) RequestDefinition(d *Doc, pos buffer.Pos, cb func([]LSPTarget, error)) {
	ws.lspRequest(d, LSPRequestTimeout, pos, false,
		func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error) {
			locs, err := c.Definition(ctx, uri, p)
			return locs, err
		},
		func(answer any, enc lsp.Encoding, lines []string) any {
			locs, _ := answer.([]lsp.Location)
			var out []LSPTarget
			for _, l := range locs {
				if t, ok := ws.lspTarget(l, enc); ok {
					out = append(out, t)
				}
			}
			return out
		},
		func(res any, err error) {
			ts, _ := res.([]LSPTarget)
			cb(ts, err)
		})
}

// LSPLocate maps a server's location to a target: a file URI to its path, a
// location inside a scratch mirror to that scratch (its open tab, or its
// pool file), and the range to byte columns using the target's own text. ok
// is false for a location that cannot be opened (not a file URI, a scratch
// that no longer exists).
func (ws *Workspace) LSPLocate(l lsp.Location, enc lsp.Encoding) (LSPTarget, bool) {
	return ws.lspTarget(l, enc)
}

func (ws *Workspace) lspTarget(l lsp.Location, enc lsp.Encoding) (LSPTarget, bool) {
	path, err := lsp.URIToPath(l.URI)
	if err != nil {
		return LSPTarget{}, false
	}
	t := LSPTarget{Path: path}
	if id, ok := ws.lsp.mirrors.Owner(path); ok {
		t.ScratchID = id
		for _, d := range ws.docs {
			if d.Kind == Scratch && d.ID == id {
				t.Doc = d
			}
		}
		if t.Doc == nil {
			s, err := ws.pool.Get(id)
			if err != nil {
				return LSPTarget{}, false
			}
			t.Path = s.Path
		}
	} else {
		t.Doc = ws.docByPath(path)
		if t.Doc == nil {
			// The server may write the path another way (lsp.URIKey).
			for _, d := range ws.docs {
				if d.Kind == File && lsp.SamePath(d.Path, path) {
					t.Doc, t.Path = d, d.Path
					break
				}
			}
		}
		if t.Doc == nil {
			t.Path = ws.lspPADPath(path)
		}
	}
	// Lines of the target's text: the open tab's, else the file's.
	var lines []string
	if t.Doc != nil {
		n := min(l.Range.End.Line+1, t.Doc.Buf.LineCount())
		lines = make([]string, n)
		for i := range lines {
			lines[i] = t.Doc.Buf.Line(i)
		}
	} else {
		lines = lspFileLines(t.Path, l.Range.End.Line)
	}
	r := lsp.RangeToBytes(lines, l.Range, enc)
	t.Start = buffer.Pos{Line: r.Start.Line, Col: r.Start.Col}
	t.End = buffer.Pos{Line: r.End.Line, Col: r.End.Col}
	if t.Start.Line < len(lines) {
		t.LineText = lines[t.Start.Line]
	}
	return t, true
}

// lspFileLines reads the first upTo+1 lines of a file (as written on disk,
// without line endings); a file over LSPMaxDocBytes or unreadable gives none.
func lspFileLines(path string, upTo int) []string {
	fi, err := os.Stat(path)
	if err != nil || fi.Size() > LSPMaxDocBytes {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if upTo+1 < len(lines) {
		lines = lines[:upTo+1]
	}
	return lines
}

// --- completion ---

// LSPTextEdit replaces Range with NewText.
type LSPTextEdit struct {
	Range   LSPRange
	NewText string
}

// LSPCompletionItem is one completion, positions in byte columns of the text
// as it was when the request was made (LSPCompletion.Version).
type LSPCompletionItem struct {
	Label         string
	Kind          int // the protocol's CompletionItemKind number
	Detail        string
	Documentation string
	SortText      string
	FilterText    string
	// InsertText is what to insert when Edit is nil.
	InsertText string
	// Snippet: the text has snippet placeholders ($1, ${2:name}) that PAD does
	// not expand (it announces snippetSupport: false, but some servers send
	// them anyway).
	Snippet bool
	// Edit replaces a range with text (the server's textEdit); nil if the item
	// has none.
	Edit *LSPTextEdit
	// Additional are the extra edits (auto-imports) to apply with it.
	Additional []LSPTextEdit
}

// LSPCompletion is a completion answer.
type LSPCompletion struct {
	Items []LSPCompletionItem
	// Incomplete: the list is partial; ask again as the word grows.
	Incomplete bool
	// Triggers are the server's trigger characters.
	Triggers []string
	// Version is the buffer version the request was made at: positions in the
	// items refer to that text. The result is never marked stale for
	// completion; compare Version with the buffer's.
	Version uint64
}

// RequestCompletion asks for completions at pos in d. Unlike hover and
// definition, an answer is delivered even when the tab was edited since (the
// user keeps typing while the server thinks; the caller filters the list
// against the word as it is now), so only ErrDocClosed and ErrNoServer apply:
// check LSPCompletion.Version against the buffer's.
func (ws *Workspace) RequestCompletion(d *Doc, pos buffer.Pos, cb func(*LSPCompletion, error)) {
	var triggers []string
	if ds := d.lsp; ds != nil && ds.inst != nil && ds.inst.srv != nil {
		triggers = ds.inst.srv.Capabilities().CompletionTriggers
	}
	ver := d.Buf.Version()
	ws.lspRequest(d, LSPCompletionTimeout, pos, true,
		func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error) {
			r, err := c.Completion(ctx, uri, p)
			return r, err
		},
		func(answer any, enc lsp.Encoding, lines []string) any {
			r, _ := answer.(lsp.CompletionResult)
			out := &LSPCompletion{Incomplete: r.IsIncomplete, Triggers: triggers, Version: ver}
			conv := func(e lsp.TextEdit) LSPTextEdit {
				return LSPTextEdit{Range: lspRange(lsp.RangeToBytes(lines, e.Range, enc)), NewText: e.NewText}
			}
			for _, it := range r.Items {
				ci := LSPCompletionItem{
					Label: it.Label, Kind: int(it.Kind), Detail: it.Detail, Documentation: lspDocText(it.Documentation),
					SortText: it.SortText, FilterText: it.FilterText, InsertText: it.InsertText,
					Snippet: it.InsertTextFormat == 2,
				}
				if it.TextEdit != nil {
					if rg := it.TextEdit.EditRange(); rg != nil {
						ci.Edit = &LSPTextEdit{Range: lspRange(lsp.RangeToBytes(lines, *rg, enc)), NewText: it.TextEdit.NewText}
					}
				}
				for _, e := range it.AdditionalTextEdits {
					ci.Additional = append(ci.Additional, conv(e))
				}
				out.Items = append(out.Items, ci)
			}
			return out
		},
		func(res any, err error) {
			c, _ := res.(*LSPCompletion)
			cb(c, err)
		})
}

// LSPCompletionTriggers are the trigger characters of the server d is
// attached to (nil when none or not attached).
func (ws *Workspace) LSPCompletionTriggers(d *Doc) []string {
	if ds := d.lsp; ds != nil && ds.opened && ds.inst != nil && ds.inst.srv != nil {
		return ds.inst.srv.Capabilities().CompletionTriggers
	}
	return nil
}

func lspDocText(raw json.RawMessage) string {
	if len(raw) == 0 || string(raw) == "null" {
		return ""
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s
	}
	var m struct {
		Value string `json:"value"`
	}
	if json.Unmarshal(raw, &m) == nil {
		return m.Value
	}
	return ""
}

// lspPADPath writes a path a server sent the way PAD writes it. PAD sends
// long Windows names (lsp.LongPath), so a file under a server's root comes
// back as C:\Users\runneradmin\... where PAD's root is C:\Users\RUNNER~1\...:
// the root's prefix is put back, so the file opens as the same tab PAD would
// open for it. Other paths are returned unchanged.
func (ws *Workspace) lspPADPath(path string) string {
	for _, ls := range ws.lsp.servers {
		long := lsp.LongPath(ls.root)
		if long == ls.root {
			continue
		}
		if rel, err := filepath.Rel(long, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.Join(ls.root, rel)
		}
	}
	return path
}
