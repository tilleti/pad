package ui

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

// serversEnv puts one fake "gopls" on PATH (the only language server that can
// be found) and starts the manager.
func serversEnv(t *testing.T) *appEnv {
	t.Helper()
	e := anyEnv(t)
	bin := t.TempDir()
	name := "gopls"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	e.ws.StartLSP()
	return e
}

func TestServersOverlayShowsFoundAndMissing(t *testing.T) {
	e := serversEnv(t)
	e.runViaPalette("show servers")
	if e.a.sv == nil {
		t.Fatal("overlay not open")
	}
	e.mustHave("Language servers", "Go", "ready", "Python", "not found")
	// The selected row (Go) is spelled out below the list; Python's row
	// carries its install hint.
	e.mustHave("Command:", "Log:")
	e.send(key(api.KeyDown, 0)) // Python
	if !e.screenHas("Not found on PATH. Install:") {
		t.Errorf("no install hint for the missing server:\n%s", strings.Join(e.rows(), "\n"))
	}
	// Enter on a language that never ran says so and keeps the overlay.
	e.send(key(api.KeyEnter, 0))
	if e.a.sv == nil || !strings.HasPrefix(e.ws.Status, "No log yet") {
		t.Errorf("Enter: overlay %v, status %q", e.a.sv != nil, e.ws.Status)
	}
	e.send(key(api.KeyEsc, 0))
	if e.a.sv != nil {
		t.Error("Esc did not close the overlay")
	}
}

func TestServersOverlayOpensLog(t *testing.T) {
	e := serversEnv(t)
	log := e.ws.LSPServers()[0].LogPath
	if err := os.MkdirAll(filepath.Dir(log), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(log, []byte("pad: hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e.runViaPalette("show servers")
	e.send(key(api.KeyEnter, 0))
	if e.a.sv != nil {
		t.Fatal("overlay still open")
	}
	if d := e.ws.ActiveDoc(); d.Path != log {
		t.Errorf("active tab = %q, want the log %q", d.Path, log)
	}
}

func TestServersToggleAndRestartCommands(t *testing.T) {
	e := serversEnv(t)
	e.runViaPalette("lsp: toggle")
	if !strings.Contains(e.ws.Status, "off for this tab") {
		t.Errorf("status %q", e.ws.Status)
	}
	e.runViaPalette("lsp: toggle")
	if !strings.Contains(e.ws.Status, "on for this tab") {
		t.Errorf("status %q", e.ws.Status)
	}
	e.runViaPalette("lsp: restart")
}
