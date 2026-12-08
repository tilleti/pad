package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/tilleti/pad/internal/lsp/lsptest"
	"github.com/tilleti/pad/internal/term/api"
)

// TestMain points every test (and the child processes the crash tests start,
// which inherit the environment) at an empty config folder, so a developer's
// real settings.toml never leaks into a test.
func TestMain(m *testing.M) {
	// When a language server is configured to be this test binary
	// (PAD_FAKE_LSP=1), act as the fake server and exit.
	lsptest.MaybeRunServer()
	dir, err := os.MkdirTemp("", "pad-config-test")
	if err != nil {
		panic(err)
	}
	os.Setenv("PAD_CONFIG_DIR", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

// writeSettings puts a settings.toml in the config folder the test run uses
// and removes it afterwards.
func writeSettings(t *testing.T, text string) {
	t.Helper()
	p := filepath.Join(os.Getenv("PAD_CONFIG_DIR"), "settings.toml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(p) })
}

// --pool <name> and PAD_POOL=<name> open the named pool's folder, and the
// pool indicator shows the name (P4-2).
func TestRunNamedPool(t *testing.T) {
	for _, useEnv := range []bool{false, true} {
		root := t.TempDir()
		t.Setenv("PAD_STATE", filepath.Join(root, "state"))
		t.Setenv("PAD_POOL", "")
		folder := filepath.Join(root, "some-folder")
		writeSettings(t, "[pool.work]\npath = '"+folder+"'\n")
		args := []string{"--pool", "work"}
		if useEnv {
			t.Setenv("PAD_POOL", "work")
			args = nil
		}
		var sc *api.Fake
		old := newScreen
		newScreen = func() (api.Screen, error) {
			f := api.NewFake(60, 10)
			f.Type("note")
			f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "q", Mods: api.ModCtrl})
			sc = f
			return f, nil
		}
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		newScreen = old
		if code != 0 {
			t.Fatalf("env=%v: exit %d: %s", useEnv, code, stderr.String())
		}
		if ents, _ := os.ReadDir(folder); len(ents) != 1 {
			t.Errorf("env=%v: named pool folder has %v", useEnv, ents)
		}
		if title, _ := sc.Title(); title != "PAD — note · work" {
			t.Errorf("env=%v: title = %q, want the pool name", useEnv, title)
		}
	}
}

// A settings file that does not parse never stops PAD from starting.
func TestRunBrokenSettingsStillStarts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PAD_STATE", filepath.Join(root, "state"))
	t.Setenv("PAD_POOL", "")
	writeSettings(t, "[spell\nengine = \n")
	pool := filepath.Join(root, "pool")
	fakeTerminal(t, "ok")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--pool", pool}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if ents, _ := os.ReadDir(pool); len(ents) != 1 {
		t.Errorf("pool = %v", ents)
	}
}
