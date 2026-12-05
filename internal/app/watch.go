package app

import (
	"errors"
	"io/fs"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/fsnotify/fsnotify"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/store"
)

// Watching open files (P3-1, D-19, D-44).
//
// Every open file and scratch is compared with the Stamp we recorded when we
// last read or wrote it: on an fsnotify event for its folder, when the
// terminal regains focus, and (inside the write itself, store.SafeWrite and
// pool.Save) before every save. fsnotify is only a hint to "check now": the
// answer always comes from mtime + size, then the content hash (spike 2).
// Folders are watched, not files, because an atomic save replaces the inode
// and a file watch would be lost.
//
// What a check finds:
//   - unchanged: nothing (a touched file with the same bytes just gets its new
//     mtime recorded).
//   - changed, buffer clean: the buffer is reloaded in place as one undo step,
//     cursor line and scroll kept.
//   - changed, buffer dirty: Doc.ChangedOnDisk is set (the UI shows
//     [changed on disk]). Nothing is written; d.stamp stays the OLD stamp so
//     the next save still sees the mismatch and writes a conflict copy
//     (invariant 3).
//   - deleted: Doc.Missing, as when a save finds the file gone.
//
// Threading: the reads and hashing run on a worker goroutine started with
// launch; the outcome is applied on the UI goroutine through Results, and is
// thrown away if the doc was written or edited meanwhile.

// watchDelay lets a burst of events (temp file, rename, chmod) settle before
// one check runs.
const watchDelay = 30 * time.Millisecond

type watchState struct {
	mu   sync.Mutex // guards dirs (and the order of Add/Remove calls)
	w    *fsnotify.Watcher
	dirs map[string]bool
	done chan struct{}

	sig   string // what the watched folders were last computed from
	busy  bool   // a check is running (UI goroutine only)
	again bool   // a check was asked for while one was running
}

// StartWatching begins watching the folders of the open documents with
// fsnotify. It is optional: without it, changes are still found on focus gain
// (CheckExternal) and at save time. An error (no inotify instances left, ...)
// is returned and leaves PAD working without the hint.
func (ws *Workspace) StartWatching() error {
	if ws.watch.w != nil {
		return nil
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}
	ws.watch.w, ws.watch.dirs, ws.watch.done = w, map[string]bool{}, make(chan struct{})
	go ws.watchEvents(w, ws.watch.done)
	ws.syncWatches()
	return nil
}

// stopWatching ends the event goroutine and releases the OS watches.
func (ws *Workspace) stopWatching() {
	if ws.watch.w == nil {
		return
	}
	close(ws.watch.done)
	ws.watch.w.Close()
	ws.watch.w = nil
}

// watchEvents runs on its own goroutine. It never touches a Doc: it only asks
// the UI goroutine, through the results channel, to run CheckExternal.
func (ws *Workspace) watchEvents(w *fsnotify.Watcher, done chan struct{}) {
	for {
		select {
		case <-done:
			return
		case _, ok := <-w.Events:
			if !ok {
				return
			}
		case _, ok := <-w.Errors:
			if !ok {
				return
			}
			// An error (queue overflow) means events were lost: check anyway.
		}
		time.Sleep(watchDelay)
		for drained := false; !drained; { // collapse the burst into one check
			select {
			case <-w.Events:
			case <-w.Errors:
			default:
				drained = true
			}
		}
		select {
		case ws.results <- ws.CheckExternal:
		case <-done:
			return
		}
	}
}

// watchSignature is a cheap summary of where the open documents live, so
// syncWatches only touches the OS when that changes.
func (ws *Workspace) watchSignature() string {
	var sb strings.Builder
	for _, d := range ws.docs {
		if d.Kind == File {
			sb.WriteString(d.Path)
		} else {
			sb.WriteString(d.ID + "|" + d.watchPath + "|" + d.Label)
		}
		sb.WriteByte(0)
	}
	return sb.String()
}

// dirOf is the folder to watch for d, or "" if it has no file yet.
func (ws *Workspace) dirOf(d *Doc) string {
	switch {
	case d.Kind == File:
		return filepath.Dir(d.Path)
	case d.ID == "":
		return ""
	case d.watchPath != "":
		return filepath.Dir(d.watchPath)
	case d.Label != "":
		return filepath.Join(ws.pool.Root(), d.Label)
	}
	return ws.pool.Root()
}

// syncWatches makes the watched folders match the open documents.
func (ws *Workspace) syncWatches() {
	st := &ws.watch
	if st.w == nil {
		return
	}
	sig := ws.watchSignature()
	if sig == st.sig {
		return
	}
	st.sig = sig
	want := map[string]bool{}
	for _, d := range ws.docs {
		if dir := ws.dirOf(d); dir != "" {
			want[dir] = true
		}
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	for dir := range st.dirs {
		if !want[dir] {
			_ = st.w.Remove(dir) // already gone with the folder is fine
			delete(st.dirs, dir)
		}
	}
	for dir := range want {
		if !st.dirs[dir] && st.w.Add(dir) == nil {
			st.dirs[dir] = true
		}
	}
}

// WatchedDirs lists the folders currently watched (tests use it).
func (ws *Workspace) WatchedDirs() []string {
	st := &ws.watch
	st.mu.Lock()
	defer st.mu.Unlock()
	var out []string
	for d := range st.dirs {
		out = append(out, d)
	}
	sort.Strings(out)
	return out
}

// isDirty reports whether d holds text that is not on disk (or is about to be
// written): an unsaved real file, or a scratch whose autosave has not run.
func (ws *Workspace) isDirty(d *Doc) bool {
	if d.Kind == File {
		return d.Buf.Dirty()
	}
	return d.Buf.Version() != d.persisted || d.explicit
}

// watchSnap is what the worker needs to check one document.
type watchSnap struct {
	d     *Doc
	kind  Kind
	id    string
	path  string // the file's last known path ("" for a scratch not located yet)
	stamp store.Stamp
	ver   uint64
	clean bool // the buffer matched the disk, so the new text may be read
}

// watchRes is the worker's finding for one document.
type watchRes struct {
	watchSnap
	status store.Status
	cur    store.Stamp
	data   []byte
	where  string // path the file was found at
	err    error
}

// CheckExternal compares every open document with its file on disk, off the
// UI goroutine, and applies what it finds when the results arrive. Call it on
// terminal focus gain; the fsnotify goroutine calls it too. It is cheap when
// nothing changed (one stat per document).
func (ws *Workspace) CheckExternal() {
	st := &ws.watch
	if st.busy {
		st.again = true
		return
	}
	var snaps []watchSnap
	for _, d := range ws.docs {
		if d.inflight || d.missing || (d.Kind == Scratch && d.ID == "") || d.stamp.IsZero() {
			continue // being written, already known gone, or not on disk yet
		}
		snaps = append(snaps, watchSnap{
			d: d, kind: d.Kind, id: d.ID, path: pathOf(d), stamp: d.stamp,
			ver: d.Buf.Version(), clean: !ws.isDirty(d),
		})
	}
	if len(snaps) == 0 {
		return
	}
	p := ws.pool
	ws.launch(&st.busy, func() func() {
		res := make([]watchRes, len(snaps))
		for i, s := range snaps {
			res[i] = checkOne(p, s)
		}
		return func() {
			for _, r := range res {
				ws.applyCheck(r)
			}
			if st.again {
				st.again = false
				ws.CheckExternal()
			}
		}
	})
}

// pathOf is where d's file was last seen.
func pathOf(d *Doc) string {
	if d.Kind == File {
		return d.Path
	}
	return d.watchPath
}

// checkOne runs on the worker goroutine and touches no Doc.
func checkOne(p *pool.Pool, s watchSnap) watchRes {
	r := watchRes{watchSnap: s, where: s.path}
	locate := func() bool {
		sc, err := p.Get(s.id)
		if err != nil {
			r.status = store.Missing
			if !errors.Is(err, pool.ErrNotFound) {
				r.err = err
			}
			return false
		}
		r.where = sc.Path
		return true
	}
	if s.kind == Scratch && r.where == "" && !locate() {
		return r
	}
	r.status, r.cur, r.err = store.Check(r.where, s.stamp)
	if r.err == nil && r.status == store.Missing && s.kind == Scratch {
		// A label or pin change by another instance moves the file: look again.
		if locate() {
			r.status, r.cur, r.err = store.Check(r.where, s.stamp)
		}
	}
	if r.err == nil && r.status == store.Changed && s.clean {
		data, st, err := store.Read(r.where)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			r.status = store.Missing
		case err != nil:
			r.err = err
		default:
			r.data, r.cur = data, st
		}
	}
	return r
}

// applyCheck runs on the UI goroutine.
func (ws *Workspace) applyCheck(r watchRes) {
	d := r.d
	if ws.indexOf(d) < 0 || d.inflight || d.stamp != r.stamp || r.err != nil {
		return // closed, written or re-read meanwhile: this answer is stale
	}
	if r.where != "" && d.Kind == Scratch {
		d.watchPath = r.where
	}
	switch r.status {
	case store.Unchanged:
		d.stamp = r.cur // same bytes, maybe a new mtime: remember it
	case store.Missing:
		d.missing = true
	case store.Changed:
		if r.data != nil && d.Buf.Version() == r.ver && !ws.isDirty(d) && ws.replaceFromDisk(d, r.data, r.cur) {
			return
		}
		// Dirty (or cannot be reloaded): flag it and leave d.stamp alone so a
		// save still detects the conflict.
		d.changed = true
	}
}

// replaceFromDisk makes d's buffer show data (the file's new content, read as
// cur) as ONE undo step, keeping the cursor line (clamped), and marks it
// clean. Ctrl+Z brings the previous text back. It reports false, changing
// nothing, when the buffer is read-only or data is not valid UTF-8.
func (ws *Workspace) replaceFromDisk(d *Doc, data []byte, cur store.Stamp) bool {
	b := d.Buf
	if b.ReadOnly() || !utf8.Valid(data) {
		return false
	}
	if string(b.Bytes()) != string(data) {
		ws.Snapshot(d, history.BeforeReload) // local history keeps the text the reload replaces (P3-4)
		last := b.LineCount() - 1
		was := b.Cursor().Pos
		b.ReplaceRanges([]buffer.Replacement{{
			From: buffer.Pos{},
			To:   buffer.Pos{Line: last, Col: len(b.Line(last))},
			Text: string(data),
		}})
		b.SetCursor(b.CursorAt(was)) // CursorAt clamps line and column
	}
	b.MarkSaved()
	d.stamp, d.changed, d.missing = cur, false, false
	d.persisted, d.seen = b.Version(), b.Version()
	d.explicit, d.urgent = false, false
	return true
}

// ReloadFromDisk is File: Reload from Disk: d's unsaved edits are dropped for
// the version on disk. The replacement is one undo step, so Ctrl+Z gets the
// dropped text back (until local history exists, that is the safety net).
func (ws *Workspace) ReloadFromDisk(d *Doc) {
	if d.Buf.ReadOnly() {
		ws.setStatus("Read-only: cannot reload")
		return
	}
	if d.Kind == Scratch && d.ID == "" {
		ws.setStatus("Nothing on disk yet")
		return
	}
	ws.waitDoc(d) // never race a running write
	path := d.Path
	if d.Kind == Scratch {
		sc, err := ws.pool.Get(d.ID)
		if err != nil {
			d.missing = true
			ws.setStatus("Deleted on disk: nothing to reload")
			return
		}
		path = sc.Path
		d.watchPath = path
	}
	data, st, err := store.Read(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		d.missing = true
		ws.setStatus("Deleted on disk: nothing to reload")
		return
	case err != nil:
		ws.setStatus("Cannot reload: %v", err)
		return
	}
	if !ws.replaceFromDisk(d, data, st) {
		ws.setStatus("Not valid UTF-8: not reloaded")
		return
	}
	ws.setStatus("Reloaded from disk (Ctrl+Z undoes)")
}

// KeepMine is File: Keep Mine as Conflict Copy: it saves d now. If the file
// changed on disk, the save writes our text as a conflict copy and leaves the
// other version alone (invariant 3); otherwise it is an ordinary save.
func (ws *Workspace) KeepMine(d *Doc) {
	ws.Save(d)
}
