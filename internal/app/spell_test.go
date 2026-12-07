package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// startSpell starts a workspace with the given settings text and spell
// checking on (no language servers).
func (e *env) startSpell(settings string) (*Workspace, string) {
	e.t.Helper()
	cfg := filepath.Join(e.t.TempDir(), "settings.toml")
	if err := os.WriteFile(cfg, []byte(settings), 0o644); err != nil {
		e.t.Fatal(err)
	}
	ws, _ := e.startWithSettings(cfg, "")
	ws.StartSpell()
	e.t.Cleanup(ws.spellShutdown)
	return ws, cfg
}

// spellSettle runs ticks and results, advancing the fake clock past the
// debounce, until cond holds.
func (e *env) spellSettle(ws *Workspace, what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		e.clock.Advance(SpellDelay)
		ws.Tick()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case f := <-ws.Results():
			f()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func spellWords(ws *Workspace, d *Doc) []string {
	var out []string
	for _, p := range ws.Problems(d).Items {
		if p.Severity == ProblemSpelling {
			out = append(out, d.Buf.Text(p.Start, p.End))
		}
	}
	return out
}

func sameStrings(a, b []string) bool { return strings.Join(a, "|") == strings.Join(b, "|") }

func TestSpellBuiltinProblems(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startSpell("[spell]\nengine = 'builtin'\n")
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "Teh quick brown wrold.\nSee `inlineCodee` and https://x.example/foo too.\n")
	e.spellSettle(ws, "spell problems", func() bool { return ws.Problems(d).Spelling == 2 })
	if got := spellWords(ws, d); !sameStrings(got, []string{"Teh", "wrold"}) {
		t.Fatalf("misspelled %v", got)
	}
	p := ws.Problems(d).Items[1]
	if p.Message != `Unknown word "wrold"` || p.Source != SpellSource || p.Start != (buffer.Pos{Line: 0, Col: 16}) || p.End != (buffer.Pos{Line: 0, Col: 21}) {
		t.Errorf("problem %+v", p)
	}
	if pl := ws.Problems(d); pl.Errors != 0 || pl.Warnings != 0 {
		t.Errorf("spelling counted as errors/warnings: %+v", pl)
	}

	// Typing again re-checks after the debounce.
	d.Buf.Insert(buffer.Pos{Line: 1}, "one two three zzzyx ")
	e.spellSettle(ws, "recheck", func() bool { return ws.Problems(d).Spelling == 3 })
}

func TestSpellDebounce(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startSpell("[spell]\nengine = 'builtin'\n")
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "hello\n")
	e.spellSettle(ws, "first check", func() bool { return d.spell != nil && d.spell.have })
	ws.Drain()
	d.Buf.Insert(buffer.Pos{}, "wrold ")
	ws.Tick()
	if d.spell.running {
		t.Error("a check started before the text stood still")
	}
	if dl, ok := ws.spellDeadline(); !ok || dl.Sub(e.clock.Now()) <= 0 {
		t.Errorf("deadline %v %v", dl, ok)
	}
}

func TestSpellAddToDictionaryAndIgnore(t *testing.T) {
	e := newEnv(t)
	ws, cfg := e.startSpell("[spell]\nengine = 'builtin'\n")
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "padly zorbo padly\n")
	e.spellSettle(ws, "problems", func() bool { return ws.Problems(d).Spelling == 3 })

	tg, ok := ws.SpellTargetAt(d, buffer.Pos{Line: 0, Col: 3})
	if !ok || tg.Word != "padly" {
		t.Fatalf("target %+v %v", tg, ok)
	}
	ws.SpellAddWord(tg.Word)
	e.spellSettle(ws, "rechecked", func() bool { return ws.Problems(d).Spelling == 1 })
	if got := spellWords(ws, d); !sameStrings(got, []string{"zorbo"}) {
		t.Errorf("after add: %v", got)
	}
	dictPath := filepath.Join(filepath.Dir(cfg), "dictionary.txt")
	e.spellSettle(ws, "dictionary file", func() bool {
		b, _ := os.ReadFile(dictPath)
		return string(b) == "padly\n"
	})

	// Ignore: this session only; nothing is written.
	tg, _ = ws.SpellTargetAt(d, buffer.Pos{Line: 0, Col: 7})
	ws.SpellIgnore(tg.Word)
	e.spellSettle(ws, "ignored", func() bool { return ws.Problems(d).Spelling == 0 })
	if b, _ := os.ReadFile(dictPath); string(b) != "padly\n" {
		t.Errorf("ignore wrote to the dictionary: %q", b)
	}

	// A hand edit of the file is noticed on focus gain.
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(dictPath, []byte("padly\nqwerty\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Buf.Insert(buffer.Pos{Line: 1}, "qwerty\n")
	ws.SpellReloadDictionary(false)
	e.spellSettle(ws, "reload", func() bool { return len(spellWords(ws, d)) == 0 && ws.spell.chk.Check("qwerty") })
}

func TestSpellSuggestBuiltin(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startSpell("[spell]\nengine = 'builtin'\n")
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "I recieve it\n")
	e.spellSettle(ws, "problem", func() bool { return ws.Problems(d).Spelling == 1 })
	tg, _ := ws.SpellTargetAt(d, buffer.Pos{Col: 4})
	var got []string
	done := false
	ws.SpellSuggest(d, tg, func(s []string) { got, done = s, true })
	e.pump(ws, "suggestions", func() bool { return done })
	if len(got) == 0 || got[0] != "receive" {
		t.Errorf("suggestions %v", got)
	}
}

func TestSpellCodeCommentsAndStrings(t *testing.T) {
	e := newEnv(t)
	ws, _ := e.startSpell("[spell]\nengine = 'builtin'\n")
	e.project("p")
	f := e.writeFile("p/a.go", "package p\n\n// A comentt here.\nvar identifierr = \"hello wrold\"\nvar key = \"singleKeyy\"\n")
	d, _ := ws.OpenFile(f)
	e.spellSettle(ws, "code problems", func() bool { return ws.Problems(d).Spelling >= 2 })
	if got := spellWords(ws, d); !sameStrings(got, []string{"comentt", "wrold"}) {
		t.Errorf("code: %v", got)
	}
}

func TestSpellSettingsSwitchEngine(t *testing.T) {
	e := newEnv(t)
	ws, cfg := e.startSpell("[spell]\nengine = 'builtin'\n")
	d := ws.ActiveDoc()
	d.Buf.Insert(buffer.Pos{}, "wrold\n")
	e.spellSettle(ws, "problem", func() bool { return ws.Problems(d).Spelling == 1 })
	writeSettings(t, cfg, "[spell]\nengine = 'off'\n", e.clock.Now().Add(time.Hour))
	ws.ReloadSettings(true)
	e.spellSettle(ws, "off", func() bool { return ws.Problems(d).Spelling == 0 && ws.SpellEngine() == SpellOff })
	writeSettings(t, cfg, "[spell]\nengine = 'builtin'\n", e.clock.Now().Add(2*time.Hour))
	ws.ReloadSettings(true)
	e.spellSettle(ws, "back on", func() bool { return ws.Problems(d).Spelling == 1 })
}

func TestSpellEngineSelection(t *testing.T) {
	e := newEnv(t)
	fakeBin := os.Args[0]
	cases := []struct {
		engine string
		found  bool
		want   string
	}{
		{"off", true, SpellOff},
		{"builtin", true, SpellBuiltin},
		{"harper", true, SpellHarper},
		{"harper", false, SpellOff},
		{"auto", true, SpellHarper},
		{"auto", false, SpellBuiltin},
	}
	for _, c := range cases {
		cfg := filepath.Join(t.TempDir(), "settings.toml")
		settings := "[spell]\nengine = '" + c.engine + "'\n[lsp.harper]\ncommand = ['" + fakeBin + "']\nenv = { PAD_FAKE_LSP = '1' }\n"
		if err := os.WriteFile(cfg, []byte(settings), 0o644); err != nil {
			t.Fatal(err)
		}
		ws, _ := e.startWithSettings(cfg, "")
		found := c.found
		ws.lsp.look = func(file string) (string, error) {
			if found {
				return file, nil
			}
			return "", errors.New("not found")
		}
		ws.StartLSP()
		ws.StartSpell()
		if got := ws.SpellEngine(); got != c.want {
			t.Errorf("engine=%s found=%v: got %s want %s", c.engine, c.found, got, c.want)
		}
		if c.engine == "harper" && !c.found && !strings.Contains(ws.Status, "harper-ls not found") {
			t.Errorf("no hint: %q", ws.Status)
		}
		ws.spellShutdown()
		ws.Shutdown()
		e.dirs.State = filepath.Join(t.TempDir(), "state") // next case gets its own state
		e.dirs.Pool = filepath.Join(t.TempDir(), "pool")
	}
}

// --- Harper through the fake server ---

func harperRange(l, a, b int) lsp.Range {
	return lsp.Range{Start: lsp.Position{Line: l, Character: a}, End: lsp.Position{Line: l, Character: b}}
}

func TestHarperSecondAttachment(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package p\n\n// A coment about teh code.\nvar x = 1\n")
	md := e.writeFile("p/notes.md", "This is a tset of grammer.\n")
	goCfg := lsptest.Config{Diagnostics: map[string][]lsp.Diagnostic{lsp.PathToURI(f): {
		{Range: harperRange(3, 4, 5), Severity: 1, Source: "gopls", Message: "bad x"},
	}}}
	harper := lsptest.Config{Diagnostics: map[string][]lsp.Diagnostic{
		lsp.PathToURI(f): {
			{Range: harperRange(2, 5, 11), Severity: 4, Source: "Harper", Code: json.RawMessage(`"SpellCheck"`), Message: "Did you mean to spell `coment` this way?"},
			{Range: harperRange(2, 18, 21), Severity: 4, Source: "Harper", Code: json.RawMessage(`"The"`), Message: "Did you mean the definite article?"},
		},
		lsp.PathToURI(md): {
			{Range: harperRange(0, 10, 14), Severity: 4, Source: "Harper", Code: json.RawMessage(`"SpellCheck"`), Message: "Did you mean to spell `tset` this way?"},
		},
	}}
	ws, _ := e.startLSP(map[string]lsptest.Config{"go": goCfg, "harper": harper}, "[spell]\nengine = 'harper'\n")
	ws.StartSpell()
	t.Cleanup(ws.spellShutdown)
	d, _ := ws.OpenFile(f)
	m, _ := ws.OpenFile(md)
	ws.SetShownDocs([]*Doc{d, m})
	if ws.SpellEngine() != SpellHarper {
		t.Fatalf("engine %s", ws.SpellEngine())
	}
	e.pump(ws, "both servers' problems", func() bool {
		pl := ws.Problems(d)
		return pl.Errors == 1 && pl.Spelling == 1 && pl.Infos == 1
	})
	if d.lsp == nil || d.lsp.ls == nil || d.lsp.ls.key != "go" || d.lspX == nil || d.lspX.ls == nil || d.lspX.ls.key != "harper" {
		t.Fatalf("attachments: %+v / %+v", d.lsp, d.lspX)
	}
	pl := ws.Problems(d)
	if pl.Warnings != 0 || ws.Diagnostics(d).Errors != 1 || len(ws.Diagnostics(d).Items) != 1 {
		t.Errorf("harper leaked into the server's diagnostics: %+v", ws.Diagnostics(d))
	}
	for _, p := range pl.Items {
		if p.Source == HarperSource && p.Code == "SpellCheck" && (p.Severity != ProblemSpelling || d.Buf.Text(p.Start, p.End) != "coment") {
			t.Errorf("harper spelling problem %+v", p)
		}
	}

	// The prose file has only Harper (no server for .md in this test).
	e.pump(ws, "markdown problems", func() bool { return ws.Problems(m).Spelling == 1 })

	// Both servers see the edits.
	d.Buf.Insert(buffer.Pos{Line: 3}, "// more\n")
	e.clock.Advance(LSPFlushDelay)
	e.pump(ws, "both synced", func() bool {
		return stateOf(t, serverOf(t, d)).Docs[lsp.PathToURI(f)].Version > 1 &&
			stateOf(t, d.lspX.inst.srv).Docs[lsp.PathToURI(f)].Version > 1
	})

	// The built-in checker is off while Harper runs.
	if n := len(ws.Problems(d).Items); n == 0 || ws.Problems(d).Items[0].Source == SpellSource {
		t.Errorf("builtin results mixed in: %+v", ws.Problems(d).Items)
	}

	// The tab closing detaches both and clears the problems.
	ws.CloseTab(d)
	if ws.Problems(d).Len() != 0 || d.lspX.ls != nil {
		t.Error("harper stays attached after close")
	}
}

func TestSpellCheckCodeOff(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	f := e.writeFile("p/a.go", "package p\n\n// A comentt here.\n")
	ws, _ := e.startSpell("[spell]\nengine = 'builtin'\ncheck_code = false\n")
	d, _ := ws.OpenFile(f)
	notes := e.writeFile("p/n.md", "wrold\n")
	n, _ := ws.OpenFile(notes)
	e.spellSettle(ws, "prose only", func() bool { return ws.Problems(n).Spelling == 1 })
	if got := ws.Problems(d).Spelling; got != 0 {
		t.Errorf("code was checked: %d", got)
	}
}

func TestHarperGetsUserDictionary(t *testing.T) {
	e := newEnv(t)
	ws, cfg := e.startLSP(map[string]lsptest.Config{"harper": {}}, "[spell]\nengine = 'harper'\n")
	ws.StartSpell()
	t.Cleanup(ws.spellShutdown)
	sp := ws.lsp.table.Spec("harper")
	opts := ws.lspInitOptions(sp)
	hl, _ := opts["harper-ls"].(map[string]any)
	if hl["userDictPath"] != filepath.Join(filepath.Dir(cfg), "dictionary.txt") {
		t.Errorf("options %+v", opts)
	}
}

func TestHarperSuggestions(t *testing.T) {
	e := newEnv(t)
	e.project("p")
	md := e.writeFile("p/notes.md", "This is a tset.\n")
	resp := `[{"title":"Replace with: test","kind":"quickfix","edit":{"changes":{"` + lsp.PathToURI(md) + `":[{"range":{"start":{"line":0,"character":10},"end":{"line":0,"character":14}},"newText":"test"}]}}},
		{"title":"Add to dictionary","command":{"command":"HarperAddToUserDict","title":"x"}},
		{"title":"Replace with: set","edit":{"changes":{"` + lsp.PathToURI(md) + `":[{"range":{"start":{"line":0,"character":10},"end":{"line":0,"character":14}},"newText":"set"}]}}}]`
	harper := lsptest.Config{
		Responses: map[string]json.RawMessage{"textDocument/codeAction": json.RawMessage(resp)},
		Diagnostics: map[string][]lsp.Diagnostic{lsp.PathToURI(md): {
			{Range: harperRange(0, 10, 14), Severity: 4, Code: json.RawMessage(`"SpellCheck"`), Message: "spell tset"},
		}},
		Capabilities: map[string]json.RawMessage{"codeActionProvider": json.RawMessage("true")},
	}
	ws, _ := e.startLSP(map[string]lsptest.Config{"harper": harper}, "[spell]\nengine = 'harper'\n")
	ws.StartSpell()
	t.Cleanup(ws.spellShutdown)
	m, _ := ws.OpenFile(md)
	e.pump(ws, "problem", func() bool { return ws.Problems(m).Spelling == 1 })
	tg, ok := ws.SpellTargetAt(m, buffer.Pos{Col: 11})
	if !ok || tg.Source != HarperSource || tg.Word != "tset" {
		t.Fatalf("target %+v %v", tg, ok)
	}
	var got []string
	done := false
	ws.SpellSuggest(m, tg, func(s []string) { got, done = s, true })
	e.pump(ws, "suggestions", func() bool { return done })
	if !sameStrings(got, []string{"test", "set"}) {
		t.Errorf("harper suggestions %v", got)
	}
}

// TestHarperReal runs the real harper-ls when PAD_REAL_HARPER=1 (and it is
// on PATH): spelling problems arrive as ProblemSpelling, its code actions
// give replacements, and a word added to the dictionary is accepted after
// Harper restarts.
func TestHarperReal(t *testing.T) {
	if os.Getenv("PAD_REAL_HARPER") != "1" {
		t.Skip("set PAD_REAL_HARPER=1 to run against the real harper-ls")
	}
	e := newEnv(t)
	e.project("p")
	md := e.writeFile("p/notes.md", "This is a tset of spellng. Padly is ok. This sentence have an error.\n")
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(cfg, []byte("[spell]\nengine = 'harper'\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, _ := e.startWithSettings(cfg, "")
	ws.StartLSP()
	ws.StartSpell()
	t.Cleanup(func() { ws.spellShutdown(); ws.Shutdown() })
	if ws.SpellEngine() != SpellHarper {
		t.Fatalf("engine %s", ws.SpellEngine())
	}
	d, _ := ws.OpenFile(md)
	e.pump(ws, "harper problems", func() bool { return ws.Problems(d).Spelling >= 3 })
	for _, p := range ws.Problems(d).Items {
		t.Logf("%d %q %s %s", p.Severity, d.Buf.Text(p.Start, p.End), p.Code, p.Message)
	}
	tg, _ := ws.SpellTargetAt(d, buffer.Pos{Col: 11})
	var got []string
	done := false
	ws.SpellSuggest(d, tg, func(s []string) { got, done = s, true })
	e.pump(ws, "suggestions", func() bool { return done })
	t.Logf("suggestions for %q: %v", tg.Word, got)
	if len(got) == 0 {
		t.Error("no suggestions")
	}
	ws.SpellAddWord("Padly")
	e.pump(ws, "padly accepted", func() bool {
		for _, p := range ws.Problems(d).Items {
			if d.Buf.Text(p.Start, p.End) == "Padly" {
				return false
			}
		}
		return ws.Problems(d).Spelling >= 2 && d.lspX.opened && d.lspX.ls.inst != nil
	})
}
