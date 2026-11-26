package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// runViaPalette opens the palette in command mode and runs the command that
// the query finds first.
func (e *appEnv) runViaPalette(query string) {
	e.t.Helper()
	e.send(ctrlKey("p"))
	e.typ(">" + query)
	e.send(key(api.KeyEnter, 0))
}

// savedScratch lets the autosave debounce pass so the scratch is on disk.
func (e *appEnv) savedScratch() {
	e.clock.Advance(app.AutosaveDelay)
	e.ws.Settle()
}

func TestSetLabelPromptCompletesAndMoves(t *testing.T) {
	e := newAppEnv(t)
	if err := os.MkdirAll(filepath.Join(e.poolDir(), "project-x"), 0o700); err != nil {
		t.Fatal(err)
	}
	e.typ("hello")
	e.savedScratch()
	e.runViaPalette("set label")
	if e.a.prompt == nil || string(e.a.prompt.text) != "" {
		t.Fatalf("prompt = %+v", e.a.prompt)
	}
	e.typ("proj")
	e.send(key(api.KeyTab, 0))
	if string(e.a.prompt.text) != "project-x" {
		t.Fatalf("completed to %q", string(e.a.prompt.text))
	}
	e.send(key(api.KeyEnter, 0))
	d := e.ws.ActiveDoc()
	if d.Label != "project-x" {
		t.Fatalf("label %q status %q", d.Label, e.ws.Status)
	}
	if _, err := os.Stat(filepath.Join(e.poolDir(), "project-x", d.ID+".txt")); err != nil {
		t.Error(err)
	}
	e.ws.Status = ""
	e.send()
	if !strings.Contains(e.rows()[7], "#project-x") {
		t.Errorf("status bar %q lacks #project-x", e.rows()[7])
	}
	// The prompt is prefilled with the current label; empty input removes it.
	e.runViaPalette("set label")
	if string(e.a.prompt.text) != "project-x" {
		t.Fatalf("prefill %q", string(e.a.prompt.text))
	}
	e.send(ctrlKey("u"))
	e.send(key(api.KeyEnter, 0))
	e.ws.Status = ""
	e.send()
	if d.Label != "" || strings.Contains(e.rows()[7], "#") {
		t.Errorf("label %q status bar %q", d.Label, e.rows()[7])
	}
}

func TestSetLabelInvalidShowsMessage(t *testing.T) {
	e := newAppEnv(t)
	e.typ("hello")
	e.savedScratch()
	e.runViaPalette("set label")
	e.typ("Bad Name")
	e.send(key(api.KeyEnter, 0))
	if e.ws.Status != "Labels use a-z, 0-9, - and _, up to 32 characters" || e.ws.ActiveDoc().Label != "" {
		t.Errorf("status %q", e.ws.Status)
	}
	if !strings.Contains(e.rows()[7], "Labels use a-z") {
		t.Errorf("status bar %q", e.rows()[7])
	}
}

func TestSetLabelOnFileTabViaCommand(t *testing.T) {
	e := newAppEnv(t)
	path := e.writeReal("f.txt", "x")
	if _, err := e.ws.OpenFile(path); err != nil {
		t.Fatal(err)
	}
	e.a.RunCommand("scratch.set-label")
	if e.a.prompt != nil || e.ws.Status != "Labels are for scratches" {
		t.Errorf("prompt %v status %q", e.a.prompt, e.ws.Status)
	}
}

func TestPinShowsMarkInTabBar(t *testing.T) {
	e := newAppEnv(t)
	e.typ("alpha")
	e.savedScratch()
	if strings.Contains(e.rows()[0], "▪") {
		t.Fatalf("mark before pinning: %q", e.rows()[0])
	}
	e.runViaPalette("toggle pin")
	if !e.ws.ActiveDoc().Pinned || !strings.Contains(e.rows()[0], "▪ alpha") {
		t.Fatalf("pinned %v tab bar %q", e.ws.ActiveDoc().Pinned, e.rows()[0])
	}
	e.a.RunCommand("scratch.pin")
	e.send()
	if e.ws.ActiveDoc().Pinned || strings.Contains(e.rows()[0], "▪") {
		t.Errorf("still pinned: %q", e.rows()[0])
	}
}

func TestLabelPinCommandsInScratchMenu(t *testing.T) {
	cats := buildMenu(Commands(), quietCommand, KeyHint)
	sc, ok := catByName(cats, "Scratch")
	if !ok {
		t.Fatal("no Scratch category")
	}
	var titles []string
	for _, it := range sc.Items {
		titles = append(titles, it.Title)
	}
	want := "Set Label… Toggle Pin Set Language… Delete (Move to Trash)"
	if got := strings.Join(titles, " "); got != want {
		t.Errorf("Scratch menu = %q, want %q", got, want)
	}
	for id, title := range map[string]string{
		"scratch.set-label": "Scratch: Set Label…",
		"scratch.pin":       "Scratch: Toggle Pin",
	} {
		if c, ok := CommandByID(id); !ok || c.Title != title {
			t.Errorf("%s: %+v", id, c)
		}
	}
}
