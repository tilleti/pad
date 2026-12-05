package ui

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/term/api"
)

// waitUntil applies results from the watcher goroutine, as Run does, and
// redraws until cond holds.
func (e *appEnv) waitUntil(cond func() bool) {
	e.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		e.a.Draw(e.sc)
		if cond() {
			return
		}
		if time.Now().After(deadline) {
			e.t.Fatalf("condition not met; screen:\n%s", strings.Join(e.rows(), "\n"))
		}
		select {
		case apply := <-e.ws.Results():
			apply()
			e.a.HandleEvent(api.ResizeEvent{})
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func (e *appEnv) openReal(content string) string {
	e.t.Helper()
	p := e.writeReal("note.txt", content)
	if _, err := e.ws.OpenFile(p); err != nil {
		e.t.Fatal(err)
	}
	return p
}

func TestExternalChangeReloadsCleanTab(t *testing.T) {
	e := newAppEnv(t)
	p := e.openReal("original text\n")
	if err := e.ws.StartWatching(); err != nil {
		t.Skipf("fsnotify unavailable: %v", err)
	}
	e.send(api.ResizeEvent{}) // Tick: watch the tab's folder

	if err := os.WriteFile(p, []byte("rewritten by another program\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.waitUntil(func() bool { return e.screenHas("rewritten by another program") })
	if e.screenHas("[changed on disk]") {
		t.Error("a clean tab reloads silently")
	}
	e.send(ctrlKey("z")) // Ctrl+Z brings the old text back
	if !e.screenHas("original text") {
		t.Errorf("undo did not restore the old text:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestExternalChangeFlagsDirtyTabAndReloadResolves(t *testing.T) {
	e := newAppEnv(t)
	p := e.openReal("original text\n")
	if err := e.ws.StartWatching(); err != nil {
		t.Skipf("fsnotify unavailable: %v", err)
	}
	e.typ("mine ")
	if err := os.WriteFile(p, []byte("theirs and a bit longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.waitUntil(func() bool { return e.screenHas("[changed on disk]") })
	if read(t, p) != "theirs and a bit longer\n" {
		t.Error("the file was written over")
	}

	e.runViaPalette("reload from disk")
	if e.screenHas("[changed on disk]") || !e.screenHas("theirs and a bit longer") {
		t.Errorf("reload did not take the disk version:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.send(ctrlKey("z"))
	if !e.screenHas("mine original text") {
		t.Errorf("Ctrl+Z should bring our text back:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestKeepMineCommandWritesConflictCopy(t *testing.T) {
	e := newAppEnv(t)
	p := e.openReal("original text\n")
	e.typ("mine ")
	if err := os.WriteFile(p, []byte("theirs and a bit longer\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.send(api.FocusEvent{Focused: true}) // focus gain checks too, no watcher needed
	e.waitUntil(func() bool { return e.screenHas("[changed on disk]") })

	e.runViaPalette("keep mine")
	e.ws.Drain()
	e.a.Draw(e.sc)
	if read(t, p) != "theirs and a bit longer\n" {
		t.Error("original was written over")
	}
	if !e.screenHas("conflict") {
		t.Errorf("expected the conflict copy to be named:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestReloadCommandsAreInFileMenu(t *testing.T) {
	for _, id := range []string{"file.reload", "file.keep-mine"} {
		inMenu := false
		for _, cat := range buildMenu(Commands(), quietCommand, KeyHint) {
			for _, it := range cat.Items {
				inMenu = inMenu || (cat.Name == "File" && it.ID == id)
			}
		}
		if !inMenu {
			t.Errorf("%s missing from the File menu", id)
		}
	}
}
