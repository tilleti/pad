package ui

import (
	"strings"
	"testing"
)

func TestAutosaveToggleCommandAndNotice(t *testing.T) {
	inMenu := false
	for _, cat := range buildMenu(Commands(), quietCommand, KeyHint) {
		for _, it := range cat.Items {
			inMenu = inMenu || (cat.Name == "File" && it.ID == "file.autosave")
		}
	}
	if !inMenu {
		t.Error("file.autosave missing from the File menu")
	}

	e := newAppEnv(t)
	e.openReal("text\n")
	e.a.Draw(e.sc)
	if e.screenHas("autosave off") {
		t.Fatal("autosave is on by default; no marker expected")
	}
	e.a.RunCommand("file.autosave")
	e.a.Draw(e.sc)
	if e.ws.AutosaveFiles() || !e.screenHas("autosave off") {
		t.Fatalf("after toggling off:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.a.RunCommand("file.autosave")
	if !e.ws.AutosaveFiles() {
		t.Error("second toggle did not turn it back on")
	}
}
