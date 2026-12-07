package app

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
)

// Harper (P4-17): harper-ls is run by the language server manager as a second
// attachment of a tab (Doc.lspX), next to the tab's own language server
// (Doc.lsp). It has its own lspDoc (document version, sync state, URI) on
// its own lspServer, so the two servers never share state; the manager's
// loops visit both. One Harper process serves every tab (its root is the
// state folder lsp/, not a project: Harper does not need one).
//
// Harper's diagnostics do not go to Doc.lsp.diag (which feeds the error and
// warning counts) but to the problems pipeline as source "harper": the ones
// with code SpellCheck as ProblemSpelling, the grammar and style ones as
// ProblemInfo. Neither is counted in the status line's errors and warnings.

// harperSpec is the table entry of Harper when it may run: enabled, LSP on.
func (ws *Workspace) harperSpec() *lsp.Spec {
	st := &ws.lsp
	if !st.on || st.closing || st.table == nil || !st.table.Enabled {
		return nil
	}
	sp := st.table.Spec("harper")
	if sp == nil || !sp.Enabled {
		return nil
	}
	return sp
}

// harperAvailable reports whether Harper can be used now: the command is on
// PATH and it has not been given up on after crashes.
func (ws *Workspace) harperAvailable() bool {
	sp := ws.harperSpec()
	if sp == nil {
		return false
	}
	if l := ws.lsp.langs[sp.Key]; l != nil && l.stopped {
		return false
	}
	_, ok := ws.lspFind(sp)
	return ok
}

// harperWanted works out where d's Harper attachment belongs.
func (ws *Workspace) harperWanted(d *Doc) (w lspWant, ok bool) {
	st := &ws.lsp
	sp := ws.harperSpec()
	if sp == nil || d.Buf.ReadOnly() || (d.lspX != nil && d.lspX.big) {
		return w, false
	}
	kind := ws.spellKindOf(d)
	if kind == spellNone {
		return w, false
	}
	var path string
	ext := docExt(d)
	if d.Kind == Scratch {
		if d.ID == "" {
			return w, false
		}
		path = st.mirrors.Path(d.ID, d.Ext) // only a name: Harper reads the text we send
	} else {
		if d.Path == "" || d.stamp.Size > LSPMaxDocBytes {
			return w, false
		}
		path = d.Path
	}
	lang := "plaintext"
	switch {
	case kind == spellCode:
		// Harper needs the language to find the comments; without a known
		// language it would read the code as prose.
		psp := st.table.ForExt(ext)
		if psp == nil {
			return w, false
		}
		lang = psp.LanguageIDFor(ext)
	case ext == ".md" || ext == ".markdown":
		lang = "markdown"
	}
	return lspWant{spec: sp, root: st.dir, uri: lsp.PathToURI(path), langID: lang, ext: ext}, true
}

// harperReconcile makes d's second attachment match what it should be.
func (ws *Workspace) harperReconcile(d *Doc) {
	var w lspWant
	ok := false
	if ws.spell.on && ws.spell.engine == SpellHarper {
		w, ok = ws.harperWanted(d)
	}
	ds := d.lspX
	if ds != nil && ds.ls != nil && (!ok || ds.uri != w.uri || ds.ls.root != w.root) {
		ws.lspDetachDS(d, ds)
	}
	if !ok {
		return
	}
	if ds == nil {
		ds = &lspDoc{extra: true}
		d.lspX = ds
	}
	if ds.ls == nil {
		if !ws.lspShown(d) {
			return
		}
		ls := ws.lspServerFor(w.spec, w.root)
		ls.docs[d] = true
		ls.byURI[w.uri] = d
		ls.idleSince = time.Time{}
		ds.ls, ds.uri = ls, w.uri
		ds.opened, ds.inst = false, nil
	}
	ls := ds.ls
	ls.spec = w.spec
	if ls.inst != nil && ds.inst != ls.inst {
		ws.lspSendOpen(d, ds, w.langID)
	}
}

// lspInitOptions are the options a server is started with: the settings'
// init_options, and for Harper the personal dictionary file as its user
// dictionary (userDictPath), unless the settings name one. Harper asks for
// its configuration with workspace/configuration, which the client answers
// from these options, so they have Harper's own shape: {"harper-ls": {...}}.
func (ws *Workspace) lspInitOptions(sp *lsp.Spec) map[string]any {
	if sp.Key != "harper" || ws.spell.dict == nil {
		return sp.InitOptions
	}
	out := make(map[string]any, len(sp.InitOptions)+1)
	for k, v := range sp.InitOptions {
		out[k] = v
	}
	cfg := map[string]any{}
	if m, ok := out["harper-ls"].(map[string]any); ok {
		for k, v := range m {
			cfg[k] = v
		}
	}
	if _, set := cfg["userDictPath"]; !set {
		cfg["userDictPath"] = ws.spell.dict.Path()
	}
	out["harper-ls"] = cfg
	return out
}

// harperDictionaryChanged makes a running Harper read the personal
// dictionary again: it reads the file when it starts, so it is restarted (its
// tabs are opened again on the new process). Rare: only when a word is added
// or the file is edited.
func (ws *Workspace) harperDictionaryChanged() {
	st := &ws.lsp
	if !st.on || st.closing {
		return
	}
	for _, ls := range st.servers {
		if ls.key == "harper" && (ls.inst != nil || ls.pending != nil) {
			ws.lspStopInstance(ls)
		}
	}
}

// harperDiagnostics stores an update from Harper as problems.
func (ws *Workspace) harperDiagnostics(d *Doc, u lsp.DiagnosticsUpdate) {
	items := make([]Problem, 0, len(u.Items))
	for _, it := range u.Items {
		sev := ProblemInfo
		if it.Code == "SpellCheck" {
			sev = ProblemSpelling
		}
		items = append(items, Problem{
			Start: bufPos(it.Range.Start.Line, it.Range.Start.Col), End: bufPos(it.Range.End.Line, it.Range.End.Col),
			Severity: sev, Message: it.Message, Source: HarperSource, Code: it.Code,
		})
	}
	ws.setProblems(d, HarperSource, u.Tag, items)
	ws.lspDiagChanged(d)
}

// harperSuggest asks Harper for the code actions of t's range and delivers
// the replacement texts of the ones that are plain edits; nil when Harper is
// not attached, does not answer or has none.
func (ws *Workspace) harperSuggest(d *Doc, t SpellTarget, cb func([]string)) {
	ds := d.lspX
	if ds == nil || !ds.opened || ds.inst == nil || ds.inst.srv == nil {
		cb(nil)
		return
	}
	enc := ds.inst.srv.Encoding()
	line := d.Buf.Line(t.Start.Line)
	from := lsp.Position{Line: t.Start.Line, Character: lsp.ToLSP(line, t.Start.Col, enc)}
	to := lsp.Position{Line: t.End.Line, Character: lsp.ToLSP(d.Buf.Line(t.End.Line), t.End.Col, enc)}
	ws.lspRequestOn(d, ds, LSPRequestTimeout, t.Start, false,
		func(ctx context.Context, c *lsp.Client, uri string, p lsp.Position) (any, error) {
			var raw json.RawMessage
			err := c.Call(ctx, "textDocument/codeAction", map[string]any{
				"textDocument": map[string]any{"uri": uri},
				"range":        lsp.Range{Start: from, End: to},
				"context":      map[string]any{"diagnostics": []any{}},
			}, &raw)
			return raw, err
		},
		func(answer any, enc lsp.Encoding, lines []string) any {
			raw, _ := answer.(json.RawMessage)
			return codeActionReplacements(raw)
		},
		func(res any, err error) {
			s, _ := res.([]string)
			cb(s)
		})
}

// codeActionReplacements picks the new texts out of a codeAction answer: the
// actions that carry one text edit. Duplicates are dropped.
func codeActionReplacements(raw json.RawMessage) []string {
	var acts []struct {
		Edit *struct {
			Changes map[string][]struct {
				NewText string `json:"newText"`
			} `json:"changes"`
		} `json:"edit"`
	}
	if json.Unmarshal(raw, &acts) != nil {
		return nil
	}
	var out []string
	seen := map[string]bool{}
	for _, a := range acts {
		if a.Edit == nil {
			continue
		}
		for _, edits := range a.Edit.Changes {
			if len(edits) != 1 {
				continue
			}
			s := edits[0].NewText
			if strings.TrimSpace(s) == "" || seen[s] {
				continue
			}
			seen[s] = true
			out = append(out, s)
		}
	}
	if len(out) > 8 {
		out = out[:8]
	}
	return out
}

func bufPos(line, col int) buffer.Pos { return buffer.Pos{Line: line, Col: col} }
