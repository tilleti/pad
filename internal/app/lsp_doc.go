package app

import (
	"path/filepath"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
)

// lspDoc is a tab's language server state (Doc.lsp). UI goroutine only.
type lspDoc struct {
	ls     *lspServer // the server the tab is attached to; nil when not
	inst   *lspInst   // the instance the tab was opened on; nil until opened
	uri    string     // the document's URI on that server
	mirror string     // scratch: the ID whose mirror holds the tab's text
	opened bool       // didOpen has been queued on inst

	off  bool // LSP: Toggle for This Tab turned it off
	big  bool // over LSPMaxDocBytes: never sent
	root lspRootCache

	// A scratch is opened on the server only after its mirror is on disk.
	mirrorWriting bool
	mirrorFailed  bool // writing failed: try again at the next save

	sentVer uint64    // buffer version the server was last brought up to
	dirty   bool      // edits are waiting to be sent
	dirtyAt time.Time // when the first of them was seen

	diag LSPDiagnostics

	extra bool // the second attachment (Doc.lspX): Harper
}

// dsFor is the state of d's attachment to ls (primary or second), or nil.
func dsFor(d *Doc, ls *lspServer) *lspDoc {
	if d.lsp != nil && d.lsp.ls == ls {
		return d.lsp
	}
	if d.lspX != nil && d.lspX.ls == ls {
		return d.lspX
	}
	return nil
}

// lspRootCache remembers the project root found for a folder and language, so
// the walk up the folders happens once per tab, not on every Tick.
type lspRootCache struct{ dir, key, root string }

func (ws *Workspace) lspDocOf(d *Doc) *lspDoc {
	if d.lsp == nil {
		d.lsp = &lspDoc{}
	}
	return d.lsp
}

// lspWant is what d should be attached to.
type lspWant struct {
	spec    *lsp.Spec
	root    string
	uri     string
	langID  string
	mirror  string // scratch ID, or ""
	ext     string
	hasSpec bool
}

// lspWanted works out where d belongs. (Harper, work item 7, checks prose next
// to the language's own server, so a tab will need a second attachment; the
// table already has the "harper" entry, flagged NoExtStart, and this is the
// function to extend, together with lspDoc.ls and lspReconcile.)
// ok is false when it should not be on
// any server (LSP off for it, read-only, too big, never written, or no server
// for its language).
func (ws *Workspace) lspWanted(d *Doc, ds *lspDoc) (w lspWant, ok bool) {
	st := &ws.lsp
	if ds.off || ds.big || d.Buf.ReadOnly() {
		return w, false
	}
	var path, ext string
	switch d.Kind {
	case Scratch:
		if d.ID == "" {
			return w, false // never written: it has no mirror to show
		}
		ext, path = d.Ext, st.mirrors.Path(d.ID, d.Ext)
	default:
		if d.Path == "" || d.stamp.Size > LSPMaxDocBytes {
			return w, false
		}
		ext, path = filepath.Ext(d.Path), d.Path
	}
	sp := st.table.ForExt(ext)
	if sp == nil {
		return w, false
	}
	w = lspWant{spec: sp, uri: lsp.PathToURI(path), langID: sp.LanguageIDFor(ext), ext: ext}
	if d.Kind == Scratch {
		w.root, w.mirror = st.mirrors.Dir(d.ID), d.ID
	} else {
		dir := filepath.Dir(path)
		if r := &ds.root; r.dir != dir || r.key != sp.Key || r.root == "" {
			r.dir, r.key, r.root = dir, sp.Key, lsp.FindRoot(dir, sp.RootMarkers)
		}
		w.root = ds.root.root
	}
	return w, true
}

func (ws *Workspace) lspReconcileAll() {
	if !ws.lsp.on || ws.lsp.closing {
		return
	}
	for _, d := range ws.docs {
		ws.lspReconcile(d)
	}
	for _, ls := range ws.lsp.servers {
		ws.lspEnsureStarted(ls)
	}
}

// lspReconcile makes d's attachment match what it should be.
func (ws *Workspace) lspReconcile(d *Doc) {
	ws.lspReconcilePrimary(d)
	ws.harperReconcile(d)
}

func (ws *Workspace) lspReconcilePrimary(d *Doc) {
	ds := ws.lspDocOf(d)
	w, ok := ws.lspWanted(d, ds)
	if ds.ls != nil && (!ok || ds.ls.key != w.spec.Key || ds.ls.root != w.root || ds.uri != w.uri) {
		ws.lspDetach(d)
	}
	if !ok {
		return
	}
	if ds.ls == nil {
		if !ws.lspShown(d) {
			return // not yet: a tab nobody looks at starts nothing
		}
		ls := ws.lspServerFor(w.spec, w.root)
		ls.docs[d] = true
		ls.byURI[w.uri] = d
		ls.idleSince = time.Time{}
		ds.ls, ds.uri, ds.mirror = ls, w.uri, w.mirror
		ds.opened, ds.inst, ds.mirrorFailed = false, nil, false
	}
	ls := ds.ls
	ls.spec = w.spec
	if ls.inst != nil && ds.inst != ls.inst && !ds.mirrorWriting && !ds.mirrorFailed {
		ws.lspOpen(d, ds, w)
	}
}

// lspDetach takes d off its server (didClose) and forgets its diagnostics.
func (ws *Workspace) lspDetach(d *Doc) {
	ws.lspDetachDS(d, d.lsp)
}

// lspDetachDS detaches one attachment of d (ds is d.lsp or d.lspX).
func (ws *Workspace) lspDetachDS(d *Doc, ds *lspDoc) {
	if ds == nil || ds.ls == nil {
		return
	}
	ls := ds.ls
	if ds.opened && ds.inst != nil && ds.inst == ls.inst {
		ds.inst.srv.Close(ds.uri)
	}
	delete(ls.docs, d)
	delete(ls.byURI, ds.uri)
	if len(ls.docs) == 0 {
		ls.idleSince = ws.clock.Now()
	}
	// A mirror whose scratch became a file (Save As) is no longer needed; one
	// whose scratch changed language is rewritten under the new name.
	if ds.mirror != "" && (d.Kind != Scratch || d.ID != ds.mirror) {
		ws.lspRemoveMirror(ds.mirror)
	}
	ds.ls, ds.inst, ds.uri, ds.mirror, ds.opened = nil, nil, "", "", false
	ds.dirty = false
	if ds.extra {
		ws.setProblems(d, HarperSource, 0, nil)
		ws.lspDiagChanged(d)
		return
	}
	if len(ds.diag.Items) > 0 || ds.diag.Version != 0 {
		ws.lsp.diagGen++
		ds.diag = LSPDiagnostics{Gen: ws.lsp.diagGen}
		ws.lspDiagChanged(d)
	}
}

// lspDocGone is called when tab d closes.
func (ws *Workspace) lspDocGone(d *Doc) {
	if ws.lsp.on {
		ws.lspDetachDS(d, d.lsp)
		ws.lspDetachDS(d, d.lspX)
	}
}

// lspRemoveMirror deletes a scratch's mirror folder, off the UI goroutine.
func (ws *Workspace) lspRemoveMirror(id string) {
	if !ws.lsp.on || ws.lsp.closing || id == "" {
		return
	}
	m := ws.lsp.mirrors
	ws.lspBackground(func() func() { m.Remove(id); return func() {} })
}

// lspSnapshot copies the buffer's lines for the sender (cheap: the strings
// are shared). nil means the buffer is over LSPMaxDocBytes.
func lspSnapshot(b *buffer.Buffer) []string {
	n := b.LineCount()
	lines := make([]string, n)
	total := 0
	for i := range lines {
		l := b.Line(i)
		total += len(l) + 1
		if total > LSPMaxDocBytes {
			return nil
		}
		lines[i] = l
	}
	return lines
}

// lspOpen opens d on ls's running instance. A scratch is first written to
// its mirror (the server sees a real file; the text it works from still comes
// from the buffer through didOpen and didChange).
func (ws *Workspace) lspOpen(d *Doc, ds *lspDoc, w lspWant) {
	ls := ds.ls
	if d.Kind != Scratch {
		ws.lspSendOpen(d, ds, w.langID)
		return
	}
	ds.mirrorWriting = true
	inst, uri := ls.inst, ds.uri
	data, id, ext := d.Buf.Bytes(), d.ID, d.Ext
	m := ws.lsp.mirrors
	ws.lspBackground(func() func() {
		_, err := m.Write(id, ext, data)
		return func() {
			ds.mirrorWriting = false
			if err != nil {
				ds.mirrorFailed = true
				ws.lspLog(ls.key).Printf("cannot write the mirror of scratch %s: %v", id, err)
				return
			}
			// Still wanted where it was? Otherwise the next reconcile redoes it.
			if ds.ls == ls && ds.uri == uri && ls.inst == inst && ds.inst != inst {
				ws.lspSendOpen(d, ds, w.langID)
			}
		}
	})
}

func (ws *Workspace) lspSendOpen(d *Doc, ds *lspDoc, langID string) {
	ls := ds.ls
	lines := lspSnapshot(d.Buf)
	if lines == nil {
		ds.big = true
		ws.lspDetachDS(d, ds)
		return
	}
	v := d.Buf.Version()
	ls.inst.srv.Open(ds.uri, langID, v, lines)
	ds.inst, ds.opened = ls.inst, true
	ds.sentVer, ds.dirty = v, false
}

// lspFlushDue sends d's edits when they have waited LSPFlushDelay.
func (ws *Workspace) lspFlushDue(d *Doc, now time.Time) {
	ws.lspFlushDS(d, d.lsp, now)
	ws.lspFlushDS(d, d.lspX, now)
}

func (ws *Workspace) lspFlushDS(d *Doc, ds *lspDoc, now time.Time) {
	if ds == nil || !ds.opened || ds.inst == nil || ds.ls == nil || ds.ls.inst != ds.inst {
		return
	}
	if v := d.Buf.Version(); v != ds.sentVer && !ds.dirty {
		ds.dirty, ds.dirtyAt = true, now
	}
	if !ds.dirty || now.Before(ds.dirtyAt.Add(LSPFlushDelay)) {
		return
	}
	lines := lspSnapshot(d.Buf)
	if lines == nil {
		ds.big = true
		ws.lspDetachDS(d, ds)
		return
	}
	v := d.Buf.Version()
	ds.inst.srv.Change(ds.uri, v, lines)
	ds.sentVer, ds.dirty = v, false
}

// lspSaved is called after a successful save of d (explicit or autosave): the
// server gets didSave, and a scratch's mirror is rewritten first.
func (ws *Workspace) lspSaved(d *Doc) {
	ws.lspSavedDS(d, d.lsp)
	ws.lspSavedDS(d, d.lspX)
}

func (ws *Workspace) lspSavedDS(d *Doc, ds *lspDoc) {
	if !ws.lsp.on || ws.lsp.closing || ds == nil || ds.ls == nil {
		return
	}
	if ds.mirrorFailed && d.Kind == Scratch && !ds.extra {
		ds.mirrorFailed = false // try the mirror again
		return
	}
	if !ds.opened || ds.inst == nil || ds.ls.inst != ds.inst {
		return
	}
	inst, uri := ds.inst, ds.uri
	send := func() {
		lines := lspSnapshot(d.Buf) // the text now, so the server never goes back to an older one
		if lines == nil {
			return
		}
		v := d.Buf.Version()
		inst.srv.Save(uri, v, lines)
		ds.sentVer, ds.dirty = v, false
	}
	if d.Kind != Scratch || ds.extra { // the second attachment has no mirror of its own
		send()
		return
	}
	data, id, ext := d.Buf.Bytes(), d.ID, d.Ext
	m := ws.lsp.mirrors
	ws.lspBackground(func() func() {
		_, err := m.Write(id, ext, data)
		return func() {
			if err == nil && ds.opened && ds.inst == inst && ds.uri == uri && ds.ls != nil && ds.ls.inst == inst {
				send()
			}
		}
	})
}

// --- diagnostics ---

// LSPDiagnostic is one problem a language server reported, in buffer terms.
type LSPDiagnostic struct {
	Start, End buffer.Pos // byte columns, End exclusive
	Severity   int        // 1 error, 2 warning, 3 information, 4 hint
	Message    string
	Source     string
	Code       string
}

// LSPDiagnostics is a tab's current diagnostics.
type LSPDiagnostics struct {
	// Items are in the server's order. Their positions refer to the text of
	// buffer version Version; the buffer has moved on if Buf.Version() is
	// larger, and a consumer that wants to keep them on the right text maps
	// them through the edits made since.
	Items   []LSPDiagnostic
	Version uint64
	// Gen is different for every replacement of a tab's diagnostics (never
	// reused within a run), so a consumer can tell "new" from "same as before".
	Gen uint64
	// Counts by severity.
	Errors, Warnings, Infos, Hints int
}

// Diagnostics returns d's current diagnostics (the zero value when there are
// none or no server).
func (ws *Workspace) Diagnostics(d *Doc) LSPDiagnostics {
	if d.lsp == nil {
		return LSPDiagnostics{}
	}
	return d.lsp.diag
}

// SetDiagnosticsChanged registers f to run (on the UI goroutine) whenever a
// tab's diagnostics were replaced.
func (ws *Workspace) SetDiagnosticsChanged(f func(*Doc)) { ws.lsp.onDiag = f }

func (ws *Workspace) lspDiagChanged(d *Doc) {
	if ws.lsp.onDiag != nil {
		ws.lsp.onDiag(d)
	}
}

// lspDiagnostics stores an update from a server.
func (ws *Workspace) lspDiagnostics(ls *lspServer, inst *lspInst, u lsp.DiagnosticsUpdate) {
	d := ls.docFor(u.URI)
	if d == nil {
		ws.lspLog(ls.key).Printf("diagnostics for a document that is not open: %s", u.URI)
		return
	}
	ds := dsFor(d, ls)
	if ds == nil || ds.inst != inst {
		return
	}
	if ds.extra {
		ws.harperDiagnostics(d, u)
		return
	}
	ws.lsp.diagGen++
	out := LSPDiagnostics{Gen: ws.lsp.diagGen, Version: u.Tag, Items: make([]LSPDiagnostic, 0, len(u.Items))}
	for _, it := range u.Items {
		out.Items = append(out.Items, LSPDiagnostic{
			Start:    buffer.Pos{Line: it.Range.Start.Line, Col: it.Range.Start.Col},
			End:      buffer.Pos{Line: it.Range.End.Line, Col: it.Range.End.Col},
			Severity: it.Severity, Message: it.Message, Source: it.Source, Code: it.Code,
		})
		switch it.Severity {
		case lsp.SeverityError:
			out.Errors++
		case lsp.SeverityWarning:
			out.Warnings++
		case lsp.SeverityInformation:
			out.Infos++
		default:
			out.Hints++
		}
	}
	ds.diag = out
	ws.lspDiagChanged(d)
}

// docFor finds the open document a server's URI names: the URI PAD sent, or
// failing that the same file written another way (see lsp.URIKey).
func (ls *lspServer) docFor(uri string) *Doc {
	if d := ls.byURI[uri]; d != nil {
		return d
	}
	key := lsp.URIKey(uri)
	for u, d := range ls.byURI {
		if lsp.URIKey(u) == key {
			return d
		}
	}
	return nil
}
