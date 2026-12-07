package app

import (
	"fmt"
	"path/filepath"
	"sync"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/spell"
	"github.com/tilleti/pad/internal/syntax"
)

// Spell checking (P4-16 to P4-18). Two engines feed the same Problems
// pipeline with Severity ProblemSpelling:
//
//   - the built-in checker (internal/spell), run here: a debounced worker per
//     tab, off the UI goroutine, on a snapshot of the text, source "spell";
//   - Harper (harper-ls), run by the language server manager as a second
//     attachment of the tab (spell_harper.go), source "harper".
//
// Which one runs is decided from [spell] engine and from whether harper-ls
// is on PATH (spellResolve); every Tick looks again, so installing Harper
// and choosing "LSP: Restart Servers" switches over without a restart.
//
// Everything here belongs to the UI goroutine; workers touch only the
// snapshot they were given and hand results back through the results channel.

// Spell timing and limits.
const (
	// SpellDelay is how long the text must stand still before it is checked.
	SpellDelay = 300 * time.Millisecond
	// SpellMaxBytes is the largest buffer that is spell checked.
	SpellMaxBytes = 4 << 20
	// SpellSource is the problem source name of the built-in checker.
	SpellSource = "spell"
	// HarperSource is the problem source name of Harper.
	HarperSource = "harper"
)

// Engine names (the effective engine, after "auto" is resolved).
const (
	SpellOff     = "off"
	SpellBuiltin = "builtin"
	SpellHarper  = "harper"
)

type spellState struct {
	on     bool
	chk    *spell.Checker
	dict   *spell.Personal // nil when the config folder is unknown
	engine string          // effective engine
	epoch  uint64          // bumped when everything must be checked again
	quit   chan struct{}
	bg     sync.WaitGroup
	hinted bool // the "harper-ls not found" hint was shown
	adds   int  // words added so far: a reload that began before one must not undo it
}

// spellDoc is a tab's built-in spell check state (Doc.spell).
type spellDoc struct {
	have    bool      // a result for ver exists
	ver     uint64    // buffer version the last result is for
	epoch   uint64    // epoch the last result is for
	seenVer uint64    // buffer version last seen (to restart the debounce)
	dirtyAt time.Time // when the text last changed
	dirty   bool
	running bool
	kind    spellKind
}

type spellKind int

const (
	spellNone spellKind = iota
	spellProse
	spellCode
)

// StartSpell switches spell checking on. cmd/pad calls it after the first
// frame (with StartLSP); a workspace in a test that never calls it checks
// nothing. Calling it again does nothing.
func (ws *Workspace) StartSpell() {
	st := &ws.spell
	if st.on {
		return
	}
	st.on = true
	st.chk = spell.NewChecker()
	st.quit = make(chan struct{})
	if p := ws.set.path; p != "" {
		st.dict = spell.OpenPersonal(filepath.Join(filepath.Dir(p), spell.FileName))
		ws.SpellReloadDictionary(true)
	}
	ws.OnSettingsChange(func(config.Settings) { ws.spellSync() })
	ws.spellSync()
}

// SpellEngine is the engine in use: SpellOff, SpellBuiltin or SpellHarper.
func (ws *Workspace) SpellEngine() string { return ws.spell.engine }

// SpellDictionaryPath is the personal dictionary file ("" when unknown).
func (ws *Workspace) SpellDictionaryPath() string {
	if ws.spell.dict == nil {
		return ""
	}
	return ws.spell.dict.Path()
}

// spellResolve works out the effective engine from the settings and from
// what is installed.
func (ws *Workspace) spellResolve() string {
	switch ws.Settings().Spell.Engine {
	case "off":
		return SpellOff
	case "builtin":
		return SpellBuiltin
	case "harper":
		if ws.harperAvailable() {
			return SpellHarper
		}
		if !ws.spell.hinted && ws.Status == "" {
			ws.spell.hinted = true
			ws.setStatus("Spelling: harper-ls not found (LSP: Show Servers)")
		}
		return SpellOff
	}
	if ws.harperAvailable() {
		return SpellHarper
	}
	return SpellBuiltin
}

// spellSync re-resolves the engine; when it changed, results of the old one
// are dropped and every tab is checked again by the new one.
func (ws *Workspace) spellSync() {
	st := &ws.spell
	if !st.on {
		return
	}
	eng := ws.spellResolve()
	if eng == st.engine {
		return
	}
	st.engine = eng
	st.epoch++
	for _, d := range ws.docs {
		ws.setProblems(d, SpellSource, 0, nil)
		if d.spell != nil {
			d.spell.have, d.spell.dirty = false, false
		}
		if eng != SpellHarper {
			ws.setProblems(d, HarperSource, 0, nil)
		}
	}
	ws.lspReconcileAll() // Harper attaches or detaches
}

// spellKindOf says how d is spell checked: as prose (everything), as code
// (comments and strings) or not at all.
func (ws *Workspace) spellKindOf(d *Doc) spellKind {
	ext := docExt(d)
	switch {
	case spell.ProseExt(ext):
		return spellProse
	case ws.Settings().Spell.CheckCode && !spell.DataExt(ext) && syntax.LexerFor(ext) != nil:
		return spellCode
	}
	return spellNone
}

func docExt(d *Doc) string {
	if d.Kind == Scratch {
		return d.Ext
	}
	return filepath.Ext(d.Path)
}

// spellTick starts the checks that are due. Called from Tick.
func (ws *Workspace) spellTick(now time.Time) {
	st := &ws.spell
	if !st.on {
		return
	}
	ws.spellSync()
	for _, d := range ws.docs {
		ws.spellTickDoc(d, now)
	}
}

func (ws *Workspace) spellDocOf(d *Doc) *spellDoc {
	if d.spell == nil {
		d.spell = &spellDoc{}
	}
	return d.spell
}

func (ws *Workspace) spellTickDoc(d *Doc, now time.Time) {
	st := &ws.spell
	sd := ws.spellDocOf(d)
	kind := ws.spellKindOf(d)
	if st.engine != SpellBuiltin || kind == spellNone {
		if sd.have || sd.dirty {
			ws.setProblems(d, SpellSource, 0, nil)
			sd.have, sd.dirty = false, false
		}
		return
	}
	v := d.Buf.Version()
	if sd.have && sd.ver == v && sd.epoch == st.epoch && sd.kind == kind {
		sd.dirty = false
		return
	}
	if !sd.dirty || sd.seenVer != v {
		if !sd.dirty && !sd.have {
			sd.dirtyAt = now.Add(-SpellDelay) // a first look needs no waiting
		} else {
			sd.dirtyAt = now
		}
		sd.dirty, sd.seenVer = true, v
	}
	if sd.running || now.Before(sd.dirtyAt.Add(SpellDelay)) {
		return
	}
	ws.spellStart(d, sd, kind)
}

// spellDeadline is the next time spellTick has something to start.
func (ws *Workspace) spellDeadline() (t time.Time, ok bool) {
	st := &ws.spell
	if !st.on || st.engine != SpellBuiltin {
		return
	}
	for _, d := range ws.docs {
		if sd := d.spell; sd != nil && sd.dirty && !sd.running {
			if x := sd.dirtyAt.Add(SpellDelay); !ok || x.Before(t) {
				t, ok = x, true
			}
		}
	}
	return
}

// spellStart snapshots d's text and checks it on a worker goroutine.
func (ws *Workspace) spellStart(d *Doc, sd *spellDoc, kind spellKind) {
	st := &ws.spell
	n := d.Buf.LineCount()
	lines := make([]string, n) // strings are immutable: sharing them with the worker is safe
	total := 0
	for i := range lines {
		lines[i] = d.Buf.Line(i)
		total += len(lines[i]) + 1
	}
	if total > SpellMaxBytes { // too big: never checked (until it shrinks)
		sd.have, sd.ver, sd.epoch, sd.kind = true, d.Buf.Version(), st.epoch, kind
		ws.setProblems(d, SpellSource, 0, nil)
		return
	}
	ver, epoch, chk := d.Buf.Version(), st.epoch, st.chk
	var lex *syntax.Lexer
	if kind == spellCode {
		lex = syntax.LexerFor(docExt(d))
	}
	sd.running = true
	ws.spellBackground(func() func() {
		items := spellCheckLines(chk, lines, kind, lex, ver)
		return func() {
			sd.running = false
			if ws.indexOf(d) < 0 || ws.spell.engine != SpellBuiltin || ws.spell.epoch != epoch {
				return // the world moved on; the next tick starts again if needed
			}
			sd.have, sd.ver, sd.epoch, sd.kind = true, ver, epoch, kind
			ws.SetProblems(d, SpellSource, ver, items)
		}
	})
}

// spellCheckLines is the worker's job: tokenize, check, and turn misspelled
// words into problems.
func spellCheckLines(chk *spell.Checker, lines []string, kind spellKind, lex *syntax.Lexer, ver uint64) []Problem {
	var toks []spell.Token
	if kind == spellCode {
		r := lex.Highlight(ver, lines)
		if r.Skipped {
			return nil
		}
		ranges := make([][]spell.Range, len(lines))
		for i, spans := range r.Spans {
			for _, sp := range spans {
				if sp.Class == syntax.Comment || sp.Class == syntax.String {
					ranges[i] = append(ranges[i], spell.Range{Start: sp.Start, End: sp.End, String: sp.Class == syntax.String})
				}
			}
		}
		toks = spell.CodeTokens(lines, ranges)
	} else {
		toks = spell.ProseTokens(lines)
	}
	bad := chk.Misspelled(toks)
	items := make([]Problem, len(bad))
	for i, t := range bad {
		items[i] = Problem{
			Start:    buffer.Pos{Line: t.Line, Col: t.Start},
			End:      buffer.Pos{Line: t.Line, Col: t.End},
			Severity: ProblemSpelling,
			Message:  fmt.Sprintf("Unknown word %q", t.Text),
			Source:   SpellSource,
		}
	}
	return items
}

// spellBackground runs t on a goroutine and applies the func it returns on
// the UI goroutine. Quitting does not wait for it.
func (ws *Workspace) spellBackground(t task) {
	st := &ws.spell
	st.bg.Add(1)
	go func() {
		defer st.bg.Done()
		apply := t()
		select {
		case ws.results <- apply:
		case <-st.quit:
		}
	}()
}

// spellShutdown stops posting results.
func (ws *Workspace) spellShutdown() {
	if st := &ws.spell; st.on && st.quit != nil {
		select {
		case <-st.quit:
		default:
			close(st.quit)
		}
	}
}

// --- the personal dictionary and ignored words ---

// SpellReloadDictionary re-reads dictionary.txt when it changed (a stat on
// focus gain); force reads it regardless. The read runs off the UI goroutine
// and every tab is checked again when the words changed.
func (ws *Workspace) SpellReloadDictionary(force bool) {
	st := &ws.spell
	if !st.on || st.dict == nil {
		return
	}
	dict, chk, adds := st.dict, st.chk, st.adds
	ws.spellBackground(func() func() {
		changed, err := dict.Reload(force)
		words := dict.Words()
		return func() {
			if err != nil {
				ws.setStatus("Cannot read %s: %v", dict.Path(), err)
				return
			}
			if (changed || force) && ws.spell.adds == adds {
				chk.SetPersonal(words)
				ws.spell.epoch++
				ws.harperDictionaryChanged()
			}
		}
	})
}

// SpellAddWord is "Spelling: Add to Dictionary": the word is accepted at
// once and written to dictionary.txt (sorted, atomically) in the background.
// The case is kept as typed: a lower-case word is accepted in any
// capitalisation, a capitalised one only with its capital.
func (ws *Workspace) SpellAddWord(word string) {
	st := &ws.spell
	if !st.on || word == "" {
		return
	}
	st.chk.AddPersonal(word)
	st.adds++
	st.epoch++
	ws.setStatus("Added %q to the dictionary", word)
	dict, chk := st.dict, st.chk
	if dict == nil {
		ws.setStatus("Added %q for this session (the config folder is unknown)", word)
		return
	}
	ws.spellBackground(func() func() {
		_, err := dict.Add(word)
		words := dict.Words()
		return func() {
			if err != nil {
				ws.setStatus("Cannot save %s: %v", dict.Path(), err)
				return
			}
			chk.SetPersonal(words)
			ws.harperDictionaryChanged()
		}
	})
}

// SpellIgnore is "Spelling: Ignore in This Session".
func (ws *Workspace) SpellIgnore(word string) {
	st := &ws.spell
	if !st.on || word == "" {
		return
	}
	st.chk.Ignore(word)
	st.epoch++
	ws.setStatus("Ignoring %q in this session", word)
}

// --- suggestions ---

// SpellTarget is the misspelled word the cursor is on.
type SpellTarget struct {
	Word       string
	Start, End buffer.Pos
	Source     string // "spell" or "harper"
	Problem    Problem
}

// SpellTargetAt finds the spelling problem at pos (the cursor), if any.
func (ws *Workspace) SpellTargetAt(d *Doc, pos buffer.Pos) (SpellTarget, bool) {
	for _, p := range ws.Problems(d).ForLine(pos.Line, nil) {
		if p.Severity != ProblemSpelling || p.Start.Line != p.End.Line {
			continue
		}
		if p.Covers(pos) || p.End == pos {
			return SpellTarget{Word: d.Buf.Text(p.Start, p.End), Start: p.Start, End: p.End, Source: p.Source, Problem: p}, true
		}
	}
	return SpellTarget{}, false
}

// SpellSuggest delivers the replacements for t (on the UI goroutine): Harper's
// code actions when the problem came from Harper and it has any, otherwise
// the built-in suggestions (computed off the UI goroutine).
func (ws *Workspace) SpellSuggest(d *Doc, t SpellTarget, cb func([]string)) {
	st := &ws.spell
	if !st.on {
		cb(nil)
		return
	}
	builtin := func() {
		chk, word := st.chk, t.Word
		ws.spellBackground(func() func() {
			s := chk.Suggest(word)
			return func() { cb(s) }
		})
	}
	if t.Source != HarperSource {
		builtin()
		return
	}
	ws.harperSuggest(d, t, func(s []string) {
		if len(s) == 0 {
			builtin()
			return
		}
		cb(s)
	})
}
