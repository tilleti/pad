package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/config"
)

// startWithSettings starts a workspace whose settings file is cfgPath. pool is
// the named pool this workspace claims to be.
func (e *env) startWithSettings(cfgPath, pool string) (*Workspace, *config.Loader) {
	e.t.Helper()
	l := config.NewLoader(cfgPath, "/home/me")
	l.Reload(true)
	e.dirs.Name = pool
	ws, err := Start(StartOptions{Dirs: e.dirs, Clock: e.clock, Settings: l})
	if err != nil {
		e.t.Fatal(err)
	}
	e.t.Cleanup(func() {
		ws.Drain()
		_ = ws.lock.Release()
	})
	return ws, l
}

func writeSettings(t *testing.T, path, text string, mtime time.Time) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mtime, mtime); err != nil {
		t.Fatal(err)
	}
}

func TestSettingsDefaultsWithoutLoader(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	if got := ws.Settings(); got.Spell.Engine != "auto" || !got.LSP.Enabled {
		t.Errorf("settings = %+v", got)
	}
	if _, err := ws.OpenSettingsFile(); err == nil {
		t.Error("OpenSettingsFile without a location should fail, not panic")
	}
	ws.ReloadSettings(false) // no-op
}

func TestOpenSettingsFileCreatesTemplate(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "cfg", "pad", "settings.toml") // folder does not exist
	ws, _ := e.startWithSettings(cfg, "")

	d, err := ws.OpenSettingsFile()
	if err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(cfg)
	if err != nil || string(got) != config.Template {
		t.Fatalf("file = %q, err %v", got, err)
	}
	if ws.ActiveDoc() != d || d.Path != cfg {
		t.Errorf("active tab is %q, want the settings file", d.Path)
	}
	if !strings.Contains(ws.Status, "Created") {
		t.Errorf("status = %q", ws.Status)
	}

	// An existing file is opened as it is, never replaced by the template.
	writeSettings(t, cfg, "# mine\n", time.Now())
	ws.CloseTab(d)
	d2, err := ws.OpenSettingsFile()
	if err != nil {
		t.Fatal(err)
	}
	if string(d2.Buf.Bytes()) != "# mine\n" {
		t.Errorf("content = %q", string(d2.Buf.Bytes()))
	}
}

func TestSettingsBrokenFileDoesNotBreakStart(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	writeSettings(t, cfg, "[spell]\nengine = \"warp\"\n", time.Now())
	ws, _ := e.startWithSettings(cfg, "")
	if !strings.HasPrefix(ws.Status, "settings.toml line 2: ") {
		t.Errorf("status = %q", ws.Status)
	}
	if ws.Settings().Spell.Engine != "auto" {
		t.Errorf("should run on defaults, got %+v", ws.Settings())
	}
}

func TestSettingsUnknownKeysNotice(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	writeSettings(t, cfg, "colour = 1\n", time.Now())
	ws, _ := e.startWithSettings(cfg, "")
	if !strings.Contains(ws.Status, "unknown settings ignored: colour") {
		t.Errorf("status = %q", ws.Status)
	}
}

func TestSettingsPoolOverrides(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	writeSettings(t, cfg, "[spell]\nengine = \"builtin\"\n[pool.work]\npath = \"/w\"\n[pool.work.spell]\nengine = \"off\"\n", time.Now())
	ws, _ := e.startWithSettings(cfg, "work")
	if ws.Settings().Spell.Engine != "off" {
		t.Errorf("work pool settings = %+v", ws.Settings())
	}
}

func TestSettingsReloadOnSave(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	writeSettings(t, cfg, "[spell]\nengine = \"off\"\n", time.Now().Add(-time.Hour))
	ws, _ := e.startWithSettings(cfg, "")
	var seen []config.Settings
	ws.OnSettingsChange(func(s config.Settings) { seen = append(seen, s) })
	if ws.Settings().Spell.Engine != "off" {
		t.Fatalf("initial = %+v", ws.Settings())
	}

	d, err := ws.OpenSettingsFile()
	if err != nil {
		t.Fatal(err)
	}
	d.Buf.Insert(buffer.Pos{Line: 2}, "check_code = false\n")
	ws.Save(d)
	ws.Settle()
	if got := ws.Settings(); got.Spell.CheckCode || got.Spell.Engine != "off" {
		t.Fatalf("after save = %+v", got)
	}
	if len(seen) != 1 {
		t.Errorf("subscriber called %d times, want 1", len(seen))
	}

	// A save that breaks the file keeps the previous settings and says why.
	d.Buf.Insert(buffer.Pos{Line: 0}, "[spell]\n")
	ws.Save(d)
	ws.Settle()
	if !strings.HasPrefix(ws.Status, "settings.toml line ") {
		t.Errorf("status = %q", ws.Status)
	}
	if got := ws.Settings(); got.Spell.CheckCode || got.Spell.Engine != "off" {
		t.Errorf("broken save changed the settings: %+v", got)
	}
	if len(seen) != 1 {
		t.Errorf("subscriber called for a broken file: %d", len(seen))
	}
}

func TestSettingsReloadOnFocusOnlyWhenChanged(t *testing.T) {
	e := newEnv(t)
	cfg := filepath.Join(t.TempDir(), "settings.toml")
	t0 := time.Date(2026, 3, 1, 0, 0, 0, 0, time.UTC)
	writeSettings(t, cfg, "[completion]\nauto = true\n", t0)
	ws, l := e.startWithSettings(cfg, "")
	calls := 0
	ws.OnSettingsChange(func(config.Settings) { calls++ })

	ws.ReloadSettings(false)
	if calls != 0 {
		t.Fatal("unchanged file reloaded")
	}
	writeSettings(t, cfg, "[completion]\nauto = false\n", t0.Add(time.Minute))
	ws.ReloadSettings(false)
	if ws.Settings().Completion.Auto || calls != 1 {
		t.Errorf("after edit: %+v calls=%d", ws.Settings(), calls)
	}
	// Removing the file returns to the defaults.
	os.Remove(cfg)
	ws.ReloadSettings(false)
	if !ws.Settings().Completion.Auto || calls != 2 {
		t.Errorf("after delete: %+v calls=%d", ws.Settings(), calls)
	}
	_ = l
}
