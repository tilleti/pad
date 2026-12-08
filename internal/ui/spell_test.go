package ui

import (
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// spellPump runs the event loop's work (clock, ticks, results) until cond.
func (e *appEnv) spellPump(what string, cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		e.clock.Advance(app.SpellDelay)
		e.ws.Tick()
		e.send()
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("timed out waiting for %s", what)
		}
		select {
		case f := <-e.ws.Results():
			f()
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func spellEnv(t *testing.T, text string) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc = api.NewFake(80, 20)
	e.typ(text)
	e.ws.StartSpell()
	e.spellPump("spelling problems", func() bool { return e.ws.Problems(e.ws.ActiveDoc()).Spelling > 0 })
	return e
}

func TestSpellingUnderlineIsDimStraight(t *testing.T) {
	e := spellEnv(t, "teh cat")
	// "teh" carries the spelling underline, " cat" does not.
	if got := e.underRun(0, 0, 7); got != "4440000" {
		t.Errorf("underline kinds %s", got)
	}
}

func TestSpellSuggestionsReplaceIsOneUndoStep(t *testing.T) {
	e := spellEnv(t, "teh cat")
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 1)))
	e.a.RunCommand("spell.suggest")
	e.spellPump("the picker", func() bool { return e.a.spk != nil })
	rows := strings.Join(e.rows(), "\n")
	for _, want := range []string{`Spelling: "teh"`, "the", "Add to Dictionary", "Ignore in This Session"} {
		if !strings.Contains(rows, want) {
			t.Errorf("picker lacks %q:\n%s", want, rows)
		}
	}
	if e.a.spk.rows[0].text != "the" {
		t.Errorf("first suggestion %q", e.a.spk.rows[0].text)
	}
	e.send(api.KeyEvent{Key: api.KeyEnter})
	if got := e.buf().Line(0); got != "the cat" {
		t.Fatalf("line = %q", got)
	}
	if e.a.spk != nil {
		t.Error("picker still open")
	}
	e.buf().Undo()
	if got := e.buf().Line(0); got != "teh cat" {
		t.Errorf("after one undo: %q", got)
	}
}

func TestSpellAddAndIgnoreRows(t *testing.T) {
	e := spellEnv(t, "padly zorbo")
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 2)))
	e.a.RunCommand("spell.add")
	e.spellPump("padly accepted", func() bool { return e.ws.Problems(e.ws.ActiveDoc()).Spelling == 1 })
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 8)))
	e.a.RunCommand("spell.suggest")
	e.spellPump("the picker", func() bool { return e.a.spk != nil })
	e.send(api.KeyEvent{Key: api.KeyEnd}, api.KeyEvent{Key: api.KeyEnter}) // last row: Ignore in This Session
	e.spellPump("zorbo ignored", func() bool { return e.ws.Problems(e.ws.ActiveDoc()).Spelling == 0 })
}

func TestSpellNoProblemHere(t *testing.T) {
	e := spellEnv(t, "teh cat")
	e.buf().SetCursor(e.buf().CursorAt(bp(0, 6)))
	e.a.RunCommand("spell.suggest")
	if e.ws.Status != "No spelling problem here" || e.a.spk != nil {
		t.Errorf("status %q", e.ws.Status)
	}
}
