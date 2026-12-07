package app

import (
	"testing"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// End to end through the fake language server: diagnostics arrive as
// Problems, stay on their words while the text is edited, and are replaced
// when the server reports again.
func TestProblemsFromFakeServer(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "x := 1\nfoo bar\n")
	uri := lsp.PathToURI(f)
	cfg := lsptest.Config{Diagnostics: map[string][]lsp.Diagnostic{uri: {
		{Range: lsp.Range{Start: lsp.Position{Line: 1}, End: lsp.Position{Line: 1, Character: 3}}, Severity: 1, Source: "fake", Message: "bad foo"},
		{Range: lsp.Range{Start: lsp.Position{Line: 1, Character: 4}, End: lsp.Position{Line: 1, Character: 7}}, Severity: 2, Message: "odd bar"},
	}}}
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": cfg}, "")
	d, _ := ws.OpenFile(f)
	e.pump(ws, "problems", func() bool { return ws.Problems(d).Len() == 2 })

	pl := ws.Problems(d)
	if pl.Errors != 1 || pl.Warnings != 1 || pl.Items[0].Message != "bad foo" || pl.Items[0].Source != "fake" {
		t.Fatalf("problems %+v", pl)
	}
	covered := func() []string {
		var out []string
		for _, p := range ws.Problems(d).Items {
			out = append(out, d.Buf.Text(p.Start, p.End))
		}
		return out
	}

	// Edit before the server has seen it: the problems follow their text.
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "// new\n")
	d.Buf.Insert(buffer.Pos{Line: 2, Col: 0}, ">> ")
	if got := covered(); len(got) != 2 || got[0] != "foo" || got[1] != "bar" {
		t.Fatalf("after edits the problems cover %q", got)
	}

	// The change is sent; the server publishes again (the fake always
	// reports the scripted positions): the new report replaces the mapped one.
	gen := ws.Diagnostics(d).Gen
	ws.Tick() // notices the edits
	e.clock.Advance(LSPFlushDelay)
	e.pump(ws, "a new report", func() bool { return ws.Diagnostics(d).Gen != gen })
	if ws.Diagnostics(d).Version != d.Buf.Version() {
		t.Errorf("the new report is for version %d, buffer is at %d", ws.Diagnostics(d).Version, d.Buf.Version())
	}
	if pl := ws.Problems(d); pl.Len() != 2 || pl.Items[0].Start != (buffer.Pos{Line: 1}) {
		t.Errorf("after the new report: %+v", pl.Items)
	}

	// Closing the tab empties them.
	ws.CloseTab(d)
	if ws.Problems(d).Len() != 0 {
		t.Error("problems stay after the tab closed")
	}
}
