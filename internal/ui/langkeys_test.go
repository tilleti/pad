package ui

import (
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp/lsptest"
	"github.com/tilleti/pad/internal/term/api"
)

// TestLanguageKeyTable: the chords chosen in D-76 and the hints shown for
// them. Go Forward has no key.
func TestLanguageKeyTable(t *testing.T) {
	for _, w := range []struct {
		id, hint string
		ev       api.KeyEvent
	}{
		{"code.complete", "Ctrl+Space", api.KeyEvent{Key: api.KeyRune, Text: " ", Mods: api.ModCtrl}},
		{"code.definition", "F12", key(api.KeyF12, 0)},
		{"code.back", "Alt+-", altKey("-")},
		{"code.hover", "Alt+K", altKey("k")},
		{"problems.next", "F8", key(api.KeyF8, 0)},
		{"problems.prev", "Shift+F8", key(api.KeyF8, api.ModShift)},
	} {
		if got := keyIndex[chordOf(w.ev)]; got != w.id {
			t.Errorf("%s: key maps to %q", w.hint, got)
		}
		if got := KeyHint(w.id); got != w.hint {
			t.Errorf("%s: hint %q, want %q", w.id, got, w.hint)
		}
	}
	if h := KeyHint("code.forward"); h != "" {
		t.Errorf("Go Forward has hint %q, want none", h)
	}
}

func TestProblemKeysF8(t *testing.T) {
	e := probEnv(t, "aa\nbb\ncc")
	e.setProblems(
		app.Problem{Start: bp(0, 0), End: bp(0, 2), Severity: app.ProblemError, Message: "first"},
		app.Problem{Start: bp(2, 0), End: bp(2, 2), Severity: app.ProblemWarning, Message: "second"},
	)
	e.buf().SetCursor(e.buf().CursorAt(bp(1, 0)))
	e.send(key(api.KeyF8, 0))
	if got := e.buf().SelectedText(); got != "cc" {
		t.Errorf("F8: selected %q, want cc", got)
	}
	e.send(key(api.KeyF8, api.ModShift))
	if got := e.buf().SelectedText(); got != "aa" {
		t.Errorf("Shift+F8: selected %q, want aa", got)
	}
}

// TestMetaCDoesNothing: Ghostty sends a stray Meta+c before F8 (D-76); the
// editor must neither type it nor run a command.
func TestMetaCDoesNothing(t *testing.T) {
	e := probEnv(t, "abc")
	before := string(e.buf().Bytes())
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "c", Mods: api.ModMeta})
	if got := string(e.buf().Bytes()); got != before || e.ws.Status != "" {
		t.Errorf("text %q status %q after Meta+c", got, e.ws.Status)
	}
	// The same pair as Ghostty sends it: Meta+c, then F8.
	e.setProblems(app.Problem{Start: bp(0, 1), End: bp(0, 2), Severity: app.ProblemError, Message: "p"})
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 0)))
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "c", Mods: api.ModMeta}, key(api.KeyF8, 0))
	if got := string(e.buf().Bytes()); got != before || e.buf().SelectedText() != "b" {
		t.Errorf("text %q selected %q", got, e.buf().SelectedText())
	}
}

func TestHoverDefinitionBackKeys(t *testing.T) {
	var other string
	e := newHDEnv(t, func(e *hdEnv) { other = e.write("proj/other.go", "package main\n\nfunc target() {}\n") },
		func(e *hdEnv) lsptest.Config {
			c := defCfg(loc(other, 2, 5, 11))
			c.Responses["textDocument/hover"] = raw(`{"contents":{"kind":"plaintext","value":"hover text"}}`)
			return c
		})
	mainPath := e.write("proj/main.go", mainSrc)
	d := e.open(mainPath, 2, 14)

	e.send(altKey("k"))
	e.until("hover", func() bool { return e.a.hov != nil })
	// F12 closes the box (any other key does) and jumps.
	e.send(key(api.KeyF12, 0))
	e.until("jump", func() bool { return e.ws.ActiveDoc() != d })
	if e.a.hov != nil {
		t.Error("the hover box stayed open")
	}
	e.send(altKey("-"))
	if e.ws.ActiveDoc() != d || e.cursor() != (buffer.Pos{Line: 2, Col: 14}) {
		t.Errorf("Alt+-: tab %q cursor %v", e.ws.ActiveDoc().Path, e.cursor())
	}
}

func TestCtrlSpaceCompletesAndOtherKeysClosePopup(t *testing.T) {
	c := newCmpEnv(t, goCfg(false), "", goBase)
	c.typ("x ")
	c.send(api.KeyEvent{Key: api.KeyRune, Text: " ", Mods: api.ModCtrl})
	c.until("the popup", func() bool { return c.a.cmp != nil })
	before := c.docText()
	c.send(altKey("k"))
	if c.a.cmp != nil {
		t.Error("popup still open after Alt+K")
	}
	if got := c.docText(); got != before || strings.Contains(got, "\x00") {
		t.Errorf("document changed: %q", got)
	}
}
