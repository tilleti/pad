package app

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/store"
)

// prefs.json in the pool's state folder holds small per-pool, machine-local
// choices: the mouse toggle (D-48), the search folder and the current project
// label (D-63, D-26). It is written whole, atomically, and only when the user
// changes a choice, so a plain synchronous write is enough. Fields are
// negated or optional so that a missing file or field means the default.
const prefsName = "prefs.json"

type prefsFile struct {
	Version      int     `json:"version"`
	MouseOff     bool    `json:"mouse_off"`
	NoFileSave   bool    `json:"files_autosave_off,omitempty"` // P3-2: true = real files do not autosave
	SearchFolder string  `json:"search_folder,omitempty"`      // "" = the launch folder
	CurrentLabel *string `json:"current_label,omitempty"`      // nil = guess from the launch folder; "" = none
	TabsPos      string  `json:"tabs_pos,omitempty"`           // P3-10: "" or "top", "left", "right"
}

// prefsData is the in-memory copy of prefsFile.
type prefsData struct {
	mouseOff     bool
	filesManual  bool // real files do not autosave (P3-2); the default is that they do
	searchFolder string
	curLabel     *string
	tabsPos      string // "" = top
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
	ws.prefs = prefsData{mouseOff: pf.MouseOff, filesManual: pf.NoFileSave, searchFolder: pf.SearchFolder, curLabel: pf.CurrentLabel, tabsPos: validTabsPos(pf.TabsPos)}
}

// savePrefs writes every preference. The new values apply even if the write
// fails; the error is for the caller to show.
func (ws *Workspace) savePrefs() error {
	pf := prefsFile{Version: 1, MouseOff: ws.prefs.mouseOff, NoFileSave: ws.prefs.filesManual, SearchFolder: ws.prefs.searchFolder, CurrentLabel: ws.prefs.curLabel, TabsPos: ws.prefs.tabsPos}
	data, _ := json.Marshal(pf) // plain struct: cannot fail
	_, err := store.Write(ws.prefsPath(), data, 0o600)
	return err
}

// MouseEnabled reports whether mouse capture is on for this pool (default on).
func (ws *Workspace) MouseEnabled() bool { return !ws.prefs.mouseOff }

// SetMouseEnabled changes the mouse choice and records it in local state.
func (ws *Workspace) SetMouseEnabled(on bool) error {
	ws.prefs.mouseOff = !on
	return ws.savePrefs()
}

// AutosaveFiles reports whether real files autosave in this pool (P3-2;
// default on). It is read from local state at startup, so a change made by
// another instance applies at this one's next start.
func (ws *Workspace) AutosaveFiles() bool { return !ws.prefs.filesManual }

// SetAutosaveFiles turns real-file autosave on or off for this pool on this
// machine. Turning it off needs nothing more: dirty files fall back to
// recovery copies at the next Tick. Turning it on lets dirty files autosave
// (their recovery copies are removed once the file is written).
func (ws *Workspace) SetAutosaveFiles(on bool) error {
	ws.prefs.filesManual = !on
	return ws.savePrefs()
}

// Tab bar positions (P3-10, D-66).
const (
	TabsTop   = "top"
	TabsLeft  = "left"
	TabsRight = "right"
)

// validTabsPos maps anything unknown (a hand-edited file) to the default.
func validTabsPos(p string) string {
	if p == TabsLeft || p == TabsRight {
		return p
	}
	return ""
}

// TabsPosition reports where this pool's tabs go: TabsTop (the default),
// TabsLeft or TabsRight. It is read from local state at startup.
func (ws *Workspace) TabsPosition() string {
	if p := ws.prefs.tabsPos; p != "" {
		return p
	}
	return TabsTop
}

// SetTabsPosition records the choice for this pool on this machine.
func (ws *Workspace) SetTabsPosition(pos string) error {
	ws.prefs.tabsPos = validTabsPos(pos)
	return ws.savePrefs()
}

// SearchFolder returns the remembered search folder, or "" when the user has
// not chosen one (the caller then uses the launch folder).
func (ws *Workspace) SearchFolder() string { return ws.prefs.searchFolder }

// SetSearchFolder remembers dir (made absolute) as this pool's search folder
// and re-lists it in the background. dir must be an existing folder.
func (ws *Workspace) SetSearchFolder(dir string) error {
	if strings.HasPrefix(dir, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			dir = filepath.Join(home, dir[1:])
		}
	}
	abs, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return err
	}
	if !fi.IsDir() {
		return &os.PathError{Op: "set folder", Path: abs, Err: os.ErrInvalid}
	}
	ws.prefs.searchFolder = abs
	err = ws.savePrefs()
	ws.RefreshFolder(abs)
	return err
}

// CurrentLabel returns the project label Ctrl+P ranks first (D-26): the one
// the user chose, or, if they never did, the label that matches the base name
// of launchDir when the pool has one. "" means none.
func (ws *Workspace) CurrentLabel(launchDir string) string {
	if ws.prefs.curLabel != nil {
		return *ws.prefs.curLabel
	}
	name := strings.ToLower(filepath.Base(launchDir))
	if !pool.ValidLabel(name) {
		return ""
	}
	labels, err := ws.pool.Labels()
	if err != nil {
		return ""
	}
	for _, l := range labels {
		if l == name {
			return l
		}
	}
	return ""
}

// SetCurrentLabel records the user's choice; "" means no current label.
func (ws *Workspace) SetCurrentLabel(label string) error {
	if label != "" && !pool.ValidLabel(label) {
		return pool.ErrBadLabel
	}
	ws.prefs.curLabel = &label
	return ws.savePrefs()
}
