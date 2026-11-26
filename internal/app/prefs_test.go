package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/tilleti/pad/internal/state"
)

func TestMouseChoiceKeptPerPool(t *testing.T) {
	root := t.TempDir()
	dirs := state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")}
	ws, err := Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	if !ws.MouseEnabled() {
		t.Fatal("mouse should default to on")
	}
	if err := ws.SetMouseEnabled(false); err != nil {
		t.Fatal(err)
	}
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(ws.StateDir(), prefsName)); err != nil {
		t.Fatalf("prefs file: %v", err)
	}
	// The choice lives in the state folder, not in the pool.
	if _, err := os.Stat(filepath.Join(dirs.Pool, prefsName)); err == nil {
		t.Error("prefs written into the pool")
	}

	ws, err = Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	if ws.MouseEnabled() {
		t.Error("the choice was not restored")
	}
	if err := ws.SetMouseEnabled(true); err != nil {
		t.Fatal(err)
	}
	ws.Shutdown()

	ws, err = Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Shutdown()
	if !ws.MouseEnabled() {
		t.Error("turning it back on was not kept")
	}
}

func TestCorruptPrefsFallBackToDefaults(t *testing.T) {
	root := t.TempDir()
	dirs := state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")}
	sd, err := state.EnsurePoolState(dirs.State, dirs.Pool)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sd, prefsName), []byte("{nope"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws, err := Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	defer ws.Shutdown()
	if !ws.MouseEnabled() {
		t.Error("corrupt prefs should leave the default")
	}
}
