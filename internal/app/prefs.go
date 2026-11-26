package app

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/tilleti/pad/internal/store"
)

// prefs.json in the pool's state folder holds small per-pool, machine-local
// choices (D-48: the mouse toggle). It is written whole, atomically, and only
// when the user changes a choice, so a plain synchronous write is enough.
// Fields are negated ("off") so that a missing file or field means the default.
const prefsName = "prefs.json"

type prefsFile struct {
	Version  int  `json:"version"`
	MouseOff bool `json:"mouse_off"`
}

func (ws *Workspace) prefsPath() string { return filepath.Join(ws.stateDir, prefsName) }

func (ws *Workspace) loadPrefs() {
	data, err := os.ReadFile(ws.prefsPath())
	if err != nil {
		return
	}
	var pf prefsFile
	if json.Unmarshal(data, &pf) != nil {
		return // unreadable: keep the defaults
	}
	ws.mouseOff = pf.MouseOff
}

// MouseEnabled reports whether mouse capture is on for this pool (default on).
func (ws *Workspace) MouseEnabled() bool { return !ws.mouseOff }

// SetMouseEnabled changes the mouse choice and records it in local state. The
// choice applies even if the write fails; the error is for the caller to show.
func (ws *Workspace) SetMouseEnabled(on bool) error {
	ws.mouseOff = !on
	data, _ := json.Marshal(prefsFile{Version: 1, MouseOff: ws.mouseOff}) // plain struct: cannot fail
	_, err := store.Write(ws.prefsPath(), data, 0o600)
	return err
}
