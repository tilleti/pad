package app

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/pool"
)

// This file is the data behind Ctrl+P (P2-12): an in-memory list of the
// pool's scratches and a list of the files under the search folder. Both are
// built on a worker goroutine, never on the UI's, and applied through the
// same results channel as autosaves, so the UI never waits for the disk.
//
// When they refresh: the pool list when Ctrl+P opens and when the terminal
// regains focus; the folder list on first Ctrl+P use, on focus gain and when
// the search folder changes. Everything the workspace itself does to the pool
// (create, save, rename, delete) shows up at the next Ctrl+P because opening
// it always refreshes. There is deliberately no fsnotify watcher on the pool:
// a watcher on thousands of files and label folders would be a second code
// path to keep correct, and the two triggers above already cover what a
// person can notice (D-44 treats fsnotify only as a "re-check now" hint).

// Limits for the folder list (P2-5).
const (
	MaxFolderFiles = 20000   // files listed for go-anywhere
	maxFileSize    = 1 << 20 // larger files are not listed
)

// skippedDirs are never entered (P2-5).
var skippedDirs = map[string]bool{"node_modules": true, "vendor": true, "target": true, "dist": true, "build": true}

// FolderFile is one file under the search folder.
type FolderFile struct {
	Path    string // absolute
	Rel     string // relative to the search folder, always with '/'
	ModTime time.Time
}

// listingState is the Workspace's cache of both lists.
type listingState struct {
	// pool list
	scratches []pool.Scratch
	loaded    bool
	busy      bool
	again     bool // a refresh was asked for while one was running
	reads     int  // files whose titles the last pool refresh had to read

	// folder list
	folderRoot   string // the folder the files belong to (or are being listed for)
	files        []FolderFile
	truncated    bool
	folderLoaded bool
	folderBusy   bool
	folderWant   string // the folder most recently asked for
	walkLimit    int    // 0 means MaxFolderFiles (tests lower it)

	gen      uint64 // bumped whenever either list was replaced
	onChange func() // called on the UI goroutine after either list changes
}

// SetListingChanged registers f to run (on the UI goroutine) whenever a list
// finished refreshing, so an open Ctrl+P can redraw its results.
func (ws *Workspace) SetListingChanged(f func()) { ws.listing.onChange = f }

func (ws *Workspace) listingChanged() {
	if ws.listing.onChange != nil {
		ws.listing.onChange()
	}
}

// ListingGen changes whenever either cached list was replaced, so a consumer
// can rebuild what it derived from them only when needed.
func (ws *Workspace) ListingGen() uint64 { return ws.listing.gen }

// OpenScratch opens the pool scratch with this ID in a tab, or switches to
// its tab if it is already open.
func (ws *Workspace) OpenScratch(id string) (*Doc, error) {
	for i, d := range ws.docs {
		if d.Kind == Scratch && d.ID == id {
			ws.Activate(i)
			return d, nil
		}
	}
	d, err := ws.loadScratch(id)
	if err != nil {
		return nil, err
	}
	ws.add(d)
	return d, nil
}

// Scratches returns the cached pool list, newest first. It is empty until the
// first refresh finishes; callers must not modify it.
func (ws *Workspace) Scratches() []pool.Scratch { return ws.listing.scratches }

// ScratchesLoaded reports whether the pool list has been built at least once.
func (ws *Workspace) ScratchesLoaded() bool { return ws.listing.loaded }

// LastTitleReads reports how many files the last pool refresh opened to read
// a title; unchanged files are not opened (tests use it).
func (ws *Workspace) LastTitleReads() int { return ws.listing.reads }

// RefreshPool rebuilds the pool list in the background. Only files whose
// modification time or size changed since the last refresh are opened to read
// their titles. Asking again while one is running schedules one more run.
func (ws *Workspace) RefreshPool() {
	l := &ws.listing
	if l.busy {
		l.again = true
		return
	}
	type known struct {
		mod   time.Time
		size  int64
		title string
	}
	// Copied here, on the UI goroutine: the worker only reads its own copy.
	prev := make(map[string]known, len(l.scratches))
	for _, s := range l.scratches {
		prev[s.Path] = known{s.ModTime, s.Size, s.Title}
	}
	p := ws.pool
	ws.launch(&l.busy, func() func() {
		reads := 0
		items, err := p.ListReuse(func(path string, mod time.Time, size int64) (string, bool) {
			if k, ok := prev[path]; ok && k.mod.Equal(mod) && k.size == size {
				return k.title, true
			}
			reads++
			return "", false
		})
		return func() {
			if err == nil {
				l.scratches, l.loaded, l.reads = items, true, reads
				l.gen++
			}
			if l.again {
				l.again = false
				ws.RefreshPool()
				return
			}
			ws.listingChanged()
		}
	})
}

// Files returns the cached folder list, the folder it was built for and
// whether it was cut at the limit. It is empty until the walk finishes.
func (ws *Workspace) Files() (files []FolderFile, root string, truncated bool) {
	l := &ws.listing
	return l.files, l.folderRoot, l.truncated
}

// FilesLoaded reports whether the folder list has been built for root.
func (ws *Workspace) FilesLoaded(root string) bool {
	return ws.listing.folderLoaded && ws.listing.folderRoot == root
}

// RefreshFolder lists the files under root in the background. A different
// root drops the old list at once, so results never mix two folders.
func (ws *Workspace) RefreshFolder(root string) {
	l := &ws.listing
	l.folderWant = root
	if l.folderRoot != root {
		l.files, l.truncated, l.folderLoaded, l.folderRoot = nil, false, false, root
		l.gen++
	}
	if l.folderBusy {
		return // its apply notices folderWant changed and walks again
	}
	limit := l.walkLimit
	if limit == 0 {
		limit = MaxFolderFiles
	}
	ws.launch(&l.folderBusy, func() func() {
		files, trunc := WalkFolder(root, limit)
		return func() {
			if l.folderWant != root {
				ws.RefreshFolder(l.folderWant) // asked for another folder meanwhile
				return
			}
			l.files, l.truncated, l.folderLoaded = files, trunc, true
			l.gen++
			ws.listingChanged()
		}
	})
}

// WalkFolder lists the regular files under root for go-anywhere, at most max
// of them, in path order. truncated is true when there were more.
//
// Skipped: names starting with "." (files and folders), folders named
// node_modules, vendor, target, dist or build, and files over 1 MiB. Binary
// files are not detected here: a NUL-byte check would mean opening every file,
// which listing does not need (it is for content search, a later work item);
// a binary file that is listed opens read-only. Symlinked folders are never
// followed, so a link back to a parent cannot loop; a symlink to a file is
// listed as that file.
func WalkFolder(root string, max int) (files []FolderFile, truncated bool) {
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // unreadable folder: carry on with the rest
			}
			return nil
		}
		name := d.Name()
		if path != root && strings.HasPrefix(name, ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() {
			if path != root && skippedDirs[name] {
				return fs.SkipDir
			}
			return nil
		}
		var fi fs.FileInfo
		if d.Type()&fs.ModeSymlink != 0 {
			fi, err = os.Stat(path) // follows the link: skip folders and broken links
			if err != nil || !fi.Mode().IsRegular() {
				return nil
			}
		} else if d.Type().IsRegular() {
			if fi, err = d.Info(); err != nil {
				return nil
			}
		} else {
			return nil // sockets, devices, ...
		}
		if fi.Size() > maxFileSize {
			return nil
		}
		if len(files) >= max {
			truncated = true
			return fs.SkipAll
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return nil
		}
		files = append(files, FolderFile{Path: path, Rel: filepath.ToSlash(rel), ModTime: fi.ModTime()})
		return nil
	})
	return files, truncated
}
