package app

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/tilleti/pad/internal/store"
)

// recent.json in the pool's state folder remembers what the Ctrl+O picker
// lists first (D-64): the last files opened through the picker and the
// folders they came from, newest first, at most maxRecentItems of each.
//
// Every running instance may update it. Each update re-reads the file, adds
// the new path and writes the whole file atomically, so the last writer wins
// and nothing is held in memory; two instances opening files at the same
// instant could lose one entry, which is harmless. Missing files and folders
// are skipped when the list is read, not removed from the file.
const (
	recentName     = "recent.json"
	maxRecentItems = 10
)

type recentFile struct {
	Version int      `json:"version"`
	Files   []string `json:"files"`
	Folders []string `json:"folders"`
}

func (ws *Workspace) recentPath() string { return filepath.Join(ws.stateDir, recentName) }

func (ws *Workspace) loadRecent() recentFile {
	var rf recentFile
	if data, err := os.ReadFile(ws.recentPath()); err == nil {
		if json.Unmarshal(data, &rf) != nil {
			rf = recentFile{} // unreadable: start over
		}
	}
	return rf
}

// pushFront puts p first, drops any older copy and keeps at most max items.
func pushFront(list []string, p string, max int) []string {
	out := []string{p}
	for _, x := range list {
		if x != p && len(out) < max {
			out = append(out, x)
		}
	}
	return out
}

// noteOpened records a file opened by the user (a failed write is ignored:
// recents are a convenience).
func (ws *Workspace) noteOpened(path string) {
	rf := ws.loadRecent()
	rf.Version = 1
	rf.Files = pushFront(rf.Files, path, maxRecentItems)
	rf.Folders = pushFront(rf.Folders, filepath.Dir(path), maxRecentItems)
	data, _ := json.Marshal(rf) // plain struct: cannot fail
	_, _ = store.Write(ws.recentPath(), data, 0o600)
}

// RecentEntries returns the recent files, then the recent folders, newest
// first, leaving out any that no longer exist.
func (ws *Workspace) RecentEntries() []Entry {
	rf := ws.loadRecent()
	var out []Entry
	for _, p := range rf.Files {
		if fi, err := os.Stat(p); err == nil && !fi.IsDir() {
			out = append(out, Entry{Kind: EntryRecentFile, Name: filepath.Base(p), Path: p, Hint: filepath.Dir(p)})
		}
	}
	for _, p := range rf.Folders {
		if fi, err := os.Stat(p); err == nil && fi.IsDir() {
			out = append(out, Entry{Kind: EntryRecentFolder, Name: p, Path: p})
		}
	}
	return out
}
