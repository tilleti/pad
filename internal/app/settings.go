package app

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/store"
)

// settings.toml (P4-1) is hand-edited global configuration, read through a
// config.Loader and never written by PAD, except that "Settings: Open
// Settings File" creates it from the template when it is missing. Settings
// PAD toggles itself stay in prefs.go. The effective settings for this pool
// (global values plus the pool's overrides) are kept here; the LSP manager,
// spell checker and completion read them through Settings and subscribe with
// OnSettingsChange.

// settingsState is the workspace's view of settings.toml.
type settingsState struct {
	loader *config.Loader // nil when no settings file is configured (tests)
	path   string         // absolute path of the file, "" if unknown
	pool   string         // the named pool this pool is, "" if none
	cur    config.Settings
	subs   []func(config.Settings)
}

// initSettings is called by Start. The loader has normally been loaded already
// (the named pools in it decide which pool opens); its first result is shown.
func (ws *Workspace) initSettings(l *config.Loader, pool string) {
	st := &ws.set
	st.pool = pool
	st.cur = config.Defaults()
	if l == nil {
		return
	}
	st.loader = l
	if p := l.Path(); p != "" {
		if abs, err := filepath.Abs(p); err == nil {
			st.path = abs
		}
	}
	st.cur = l.Config().For(pool)
	ws.reportSettings(l.Last())
}

// Settings returns the effective settings for this pool.
func (ws *Workspace) Settings() config.Settings { return ws.set.cur }

// SettingsPath is the settings file's absolute path, or "" if PAD could not
// work out where the OS config folder is.
func (ws *Workspace) SettingsPath() string { return ws.set.path }

// OnSettingsChange registers f to be called (on the UI goroutine) whenever a
// reload changes the effective settings.
func (ws *Workspace) OnSettingsChange(f func(config.Settings)) {
	ws.set.subs = append(ws.set.subs, f)
}

// ReloadSettings re-reads settings.toml. With force false it only does so
// when the file's modified time or size changed, so it is cheap enough for
// every terminal focus gain. Errors and unknown settings go to Status; a
// broken file keeps the previous settings.
func (ws *Workspace) ReloadSettings(force bool) {
	st := &ws.set
	if st.loader == nil {
		return
	}
	ws.reportSettings(st.loader.Reload(force))
}

func (ws *Workspace) reportSettings(res config.Result) {
	st := &ws.set
	switch {
	case res.Err != nil:
		// A *config.Error already reads "settings.toml line 4: ...".
		msg := res.Err.Error()
		var ce *config.Error
		if !errors.As(res.Err, &ce) {
			msg = "Cannot read " + config.FileName + ": " + msg
		}
		ws.Status = msg + " (keeping the previous settings)"
	case res.Notice != "":
		ws.Status = res.Notice
	}
	if st.loader == nil {
		return
	}
	next := st.loader.Config().For(st.pool)
	if reflect.DeepEqual(next, st.cur) {
		return
	}
	st.cur = next
	for _, f := range st.subs {
		f(next)
	}
}

// isSettingsFile reports whether path is the settings file.
func (ws *Workspace) isSettingsFile(path string) bool {
	return ws.set.path != "" && path == ws.set.path
}

// settingsSaved runs when a file save from PAD succeeds: saving the settings
// file applies it at once.
func (ws *Workspace) settingsSaved(path string) {
	if ws.isSettingsFile(path) {
		ws.ReloadSettings(true)
	}
}

// OpenSettingsFile is Settings: Open Settings File: it creates the folder and
// the file from the commented template when missing (an atomic write, so a
// crash never leaves half a file) and opens it in a tab.
func (ws *Workspace) OpenSettingsFile() (*Doc, error) {
	path := ws.set.path
	if path == "" {
		return nil, errors.New("cannot tell where the config folder is; set PAD_CONFIG_DIR")
	}
	created := false
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, err
		}
		if _, err := store.Write(path, []byte(config.Template), 0o644); err != nil {
			return nil, err
		}
		created = true
	} else if err != nil {
		return nil, err
	}
	d, err := ws.OpenFile(path)
	if err != nil {
		return nil, err
	}
	if created {
		ws.ReloadSettings(true)
		if !strings.HasPrefix(ws.Status, config.FileName) {
			ws.setStatus("Created %s from the template", path)
		}
	}
	return d, nil
}
