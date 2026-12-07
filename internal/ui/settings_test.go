package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// newSettingsEnv is newAppEnv with a settings file at cfg (which may be
// missing or broken).
func newSettingsEnv(t *testing.T, cfg string) *appEnv {
	t.Helper()
	root := t.TempDir()
	e := &appEnv{t: t, root: root, clock: app.NewFakeClock(), sc: api.NewFake(200, 8)}
	l := config.NewLoader(cfg, "")
	l.Reload(true)
	ws, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		Clock: e.clock, Settings: l,
	})
	if err != nil {
		t.Fatal(err)
	}
	e.ws = ws
	e.a = NewApp(ws)
	e.a.cwd = root
	t.Cleanup(func() { ws.Shutdown() })
	return e
}

func TestSettingsCommandInMenuAndPalette(t *testing.T) {
	found := false
	for _, cat := range buildMenu(Commands(), quietCommand, KeyHint) {
		for _, it := range cat.Items {
			if it.ID == "settings.open" {
				found = cat.Name == "File" && it.Title == "Open Settings File"
			}
		}
	}
	if !found {
		t.Error("Settings: Open Settings File should be in the File menu")
	}
	if KeyHint("settings.open") != "" {
		t.Error("the command is palette-only; it must not claim a key")
	}
}

func TestOpenSettingsFileCreatesAndOpens(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "newdir", "settings.toml")
	e := newSettingsEnv(t, cfg)
	e.send(api.ResizeEvent{})
	if _, err := os.Stat(cfg); err == nil {
		t.Fatal("PAD must not create the file until asked")
	}

	e.a.RunCommand("settings.open")
	e.send(api.ResizeEvent{})
	data, err := os.ReadFile(cfg)
	if err != nil || string(data) != config.Template {
		t.Fatalf("file: %v, matches template: %v", err, string(data) == config.Template)
	}
	if got := e.ws.ActiveDoc().Path; got != cfg {
		t.Errorf("active tab = %q, want %q", got, cfg)
	}
	screen := strings.Join(e.rows(), "\n")
	if !strings.Contains(screen, "PAD settings") {
		t.Errorf("template text not on screen:\n%s", screen)
	}
	if !strings.Contains(e.ws.Status, "Created") {
		t.Errorf("status = %q", e.ws.Status)
	}
}

func TestBrokenSettingsShowsStatusAndPadStillWorks(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	if err := os.WriteFile(cfg, []byte("[lsp]\nenabled = true\n[spell]\nengine = \"warp\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	e := newSettingsEnv(t, cfg)
	e.send(api.ResizeEvent{})
	if !strings.Contains(strings.Join(e.rows(), "\n"), "settings.toml line 4: ") {
		t.Errorf("status line missing the error:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.typ("still typing")
	if got := string(e.ws.ActiveDoc().Buf.Bytes()); got != "still typing" {
		t.Errorf("buffer = %q", got)
	}
}

func TestSettingsReloadOnFocusGain(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	write := func(s string, mt time.Time) {
		if err := os.WriteFile(cfg, []byte(s), 0o644); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(cfg, mt, mt)
	}
	write("[spell]\nengine = \"off\"\n", t0)
	e := newSettingsEnv(t, cfg)
	if e.ws.Settings().Spell.Engine != "off" {
		t.Fatalf("initial %+v", e.ws.Settings())
	}
	write("[spell]\nengine = \"builtin\"\n", t0.Add(time.Minute))
	e.send(api.FocusEvent{Focused: true})
	if e.ws.Settings().Spell.Engine != "builtin" {
		t.Errorf("not reloaded on focus gain: %+v", e.ws.Settings())
	}
}
