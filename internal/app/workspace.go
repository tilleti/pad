package app

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/store"
)

// Timing (D-37, D-41).
const (
	// AutosaveDelay is how long after the last edit a scratch is saved.
	AutosaveDelay = 750 * time.Millisecond
	// AutosaveMax caps the wait while the user keeps typing.
	AutosaveMax = 5 * time.Second
	// AutosaveFileMax is the largest real file that autosaves (P3-2); bigger
	// ones keep recovery copies and Ctrl+S.
	AutosaveFileMax = 10 << 20
	// SessionDelay debounces session.json writes for cursor and scroll moves.
	SessionDelay = time.Second
)

// StartOptions configures Start.
type StartOptions struct {
	Dirs state.Dirs // pool and machine-local state folders
	// Settings is the loaded settings.toml (P4-1); nil means none, as in most
	// tests. Dirs.Name picks the pool's overrides from it.
	Settings *config.Loader
	Files    []string // files named on the command line
	Clock    Clock    // nil means the wall clock
}

// task is a unit of background work. It runs on a worker goroutine and must
// only use data captured beforehand; it returns the function that applies its
// outcome, which the UI goroutine calls.
type task func() (apply func())

// Workspace is the set of open documents plus the machinery that keeps them
// safe on disk. All methods must be called from one goroutine (the UI's).
type Workspace struct {
	pool     *pool.Pool
	stateDir string
	lock     *state.Lock
	first    bool
	clock    Clock

	docs   []*Doc
	active int

	jumps jumpList // Go Back / Go Forward (jumplist.go); in memory only

	// Status is the message line shown to the user (autosave conflicts,
	// restore notes, errors). The UI clears it when the user next acts.
	Status string

	results  chan func()
	inflight int
	sess     sessionState

	layout         *PaneLayout   // pane layout to save in the session (set by the UI)
	restoredLayout *PaneLayout   // pane layout read from the last session
	prefs          prefsData     // local preferences, see prefs.go
	listing        listingState  // Ctrl+P lists, see listing.go
	searches       searchLife    // running file searches, see search.go
	set            settingsState // settings.toml, see settings.go
	watch          watchState    // fsnotify + external-change checks, see watch.go
	lsp            lspState      // language servers, see lsp.go
	spell          spellState    // spell checking, see spell.go

	hist    *history.Store // local history, see history.go
	histMu  sync.Mutex     // serializes this process's history writers
	pruneAt time.Time      // when the history caps are next applied
	pruning bool           // a prune is running
}

// Start opens the pool, takes the instance lock and builds the workspace: the
// first instance restores its session and recovery copies (D-24, D-40); later
// instances start with one blank scratch and never write the session.
func Start(opt StartOptions) (*Workspace, error) {
	p, err := pool.Open(opt.Dirs.Pool)
	if err != nil {
		return nil, err
	}
	sd, err := state.EnsurePoolState(opt.Dirs.State, opt.Dirs.Pool)
	if err != nil {
		return nil, err
	}
	lock, first, err := state.AcquireFirst(sd)
	if err != nil {
		return nil, err
	}
	clock := opt.Clock
	if clock == nil {
		clock = RealClock{}
	}
	ws := &Workspace{
		pool: p, stateDir: sd, lock: lock, first: first, clock: clock,
		results: make(chan func(), 64),
	}
	ws.hist = history.New(filepath.Join(sd, historyDirName), clock.Now)
	ws.historyPrune() // at startup, off the UI goroutine
	ws.loadPrefs()
	if first {
		ws.restoreSession()
		ws.restoreRecovery()
	} else {
		ws.NewScratch()
	}
	var opened *Doc
	for _, f := range opt.Files {
		if d, _, err := ws.openFile(f); err != nil {
			ws.setStatus("Cannot open %s: %v", f, err)
		} else {
			opened = d
		}
	}
	if len(ws.docs) == 0 {
		ws.NewScratch()
	}
	if opened != nil {
		ws.active = ws.indexOf(opened)
	}
	ws.initSettings(opt.Settings, opt.Dirs.Name)
	// Several tabs may have loaded; the notice is for the active one only, and
	// does not replace a more urgent message already showing.
	if ws.Status == "" {
		ws.noteLineEndings(ws.ActiveDoc())
	}
	return ws, nil
}

// First reports whether this is the first instance (it owns the session).
func (ws *Workspace) First() bool { return ws.first }

// Pool returns the scratch pool.
func (ws *Workspace) Pool() *pool.Pool { return ws.pool }

// StateDir returns the per-pool machine-local state folder.
func (ws *Workspace) StateDir() string { return ws.stateDir }

// Clock returns the workspace's time source.
func (ws *Workspace) Clock() Clock { return ws.clock }

// Docs returns the open documents in tab order. Do not modify the slice.
func (ws *Workspace) Docs() []*Doc { return ws.docs }

// Active returns the index of the active tab.
func (ws *Workspace) Active() int { return ws.active }

// ActiveDoc returns the active document.
func (ws *Workspace) ActiveDoc() *Doc { return ws.docs[ws.active] }

func (ws *Workspace) setStatus(format string, args ...any) {
	ws.Status = fmt.Sprintf(format, args...)
}

func (ws *Workspace) indexOf(d *Doc) int {
	for i, x := range ws.docs {
		if x == d {
			return i
		}
	}
	return -1
}

func (ws *Workspace) docByPath(path string) *Doc {
	for _, d := range ws.docs {
		if d.Kind == File && d.Path == path {
			return d
		}
	}
	return nil
}

func (ws *Workspace) newDoc(buf *buffer.Buffer, kind Kind) *Doc {
	v := buf.Version()
	d := &Doc{Buf: buf, Kind: kind, seen: v, persisted: v}
	if kind == Scratch {
		d.Ext = ".txt"
	}
	return d
}

// loadScratch reads a pool scratch into a Doc (not yet added to the tabs).
func (ws *Workspace) loadScratch(id string) (*Doc, error) {
	s, err := ws.pool.Get(id)
	if err != nil {
		return nil, err
	}
	data, st, err := store.Read(s.Path)
	if err != nil {
		return nil, err
	}
	buf, err := buffer.New(data)
	if err != nil && !errors.Is(err, buffer.ErrInvalidUTF8) {
		return nil, err
	}
	d := ws.newDoc(buf, Scratch)
	d.ID, d.Ext, d.stamp = s.ID, s.Ext, st
	d.Label, d.Pinned = s.Label, s.Pinned
	ws.snapshotOpened(d)
	return d, nil
}

// loadFile reads a real file into a Doc (not yet added to the tabs).
func (ws *Workspace) loadFile(path string) (*Doc, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	data, st, err := store.Read(abs)
	if err != nil {
		return nil, err
	}
	buf, err := buffer.New(data)
	if err != nil && !errors.Is(err, buffer.ErrInvalidUTF8) {
		return nil, err
	}
	d := ws.newDoc(buf, File)
	d.Path, d.stamp = abs, st
	ws.snapshotOpened(d)
	return d, nil
}

// --- tabs ---

// NewScratch opens an empty scratch in a new tab. Nothing is written until the
// user types something.
func (ws *Workspace) NewScratch() *Doc {
	buf, _ := buffer.New(nil)
	d := ws.newDoc(buf, Scratch)
	ws.add(d)
	return d
}

func (ws *Workspace) add(d *Doc) {
	if len(ws.docs) > 0 {
		ws.docs[ws.active].urgent = true // tab switch: save the one we leave
	}
	ws.docs = append(ws.docs, d)
	ws.active = len(ws.docs) - 1
}

// OpenFile opens a real file in a tab, or switches to its tab if it is
// already open. Invalid UTF-8 opens read-only.
func (ws *Workspace) OpenFile(path string) (*Doc, error) {
	d, loaded, err := ws.openFile(path)
	if loaded {
		ws.noteLineEndings(d)
	}
	if err == nil {
		ws.noteOpened(d.Path)
	}
	return d, err
}

// openFile is OpenFile without the line-ending notice; loaded is true when a
// new tab was created (not when an existing one was activated).
func (ws *Workspace) openFile(path string) (d *Doc, loaded bool, err error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, false, err
	}
	if d := ws.docByPath(abs); d != nil {
		ws.Activate(ws.indexOf(d))
		return d, false, nil
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return nil, false, err
	}
	if fi.IsDir() {
		return nil, false, errors.New("is a folder")
	}
	d, err = ws.loadFile(abs)
	if err != nil {
		return nil, false, err
	}
	ws.add(d)
	return d, true, nil
}

// noteLineEndings tells the user when d was loaded with mixed line endings,
// which are normalized to the first one on save.
func (ws *Workspace) noteLineEndings(d *Doc) {
	if !d.Buf.MixedEndings() {
		return
	}
	name := "LF"
	if d.Buf.LineEnding() == "\r\n" {
		name = "CRLF"
	}
	ws.setStatus("Mixed line endings: will save as %s", name)
}

// Activate switches to tab i (ignored if out of range). The tab left behind
// is saved straight away (D-37).
func (ws *Workspace) Activate(i int) {
	if i < 0 || i >= len(ws.docs) || i == ws.active {
		return
	}
	ws.docs[ws.active].urgent = true
	ws.active = i
}

// Next and Prev cycle through the tabs.
func (ws *Workspace) Next() { ws.Activate((ws.active + 1) % len(ws.docs)) }

// Prev activates the previous tab, wrapping around.
func (ws *Workspace) Prev() { ws.Activate((ws.active + len(ws.docs) - 1) % len(ws.docs)) }

// FocusLost asks for every document to be saved straight away (D-37).
func (ws *Workspace) FocusLost() {
	for _, d := range ws.docs {
		d.urgent = true
	}
}

// CloseTab closes d after a final save. A scratch closes without asking
// (D-42); an empty never-written one just disappears; a dirty real file keeps
// its recovery copy. Closing the last tab opens a fresh scratch.
func (ws *Workspace) CloseTab(d *Doc) {
	i := ws.indexOf(d)
	if i < 0 {
		return
	}
	ws.waitDoc(d)
	ws.finalSave(d)
	ws.removeTab(i)
}

// DeleteScratch moves scratch d to the pool's trash and closes its tab
// (D-47). Its latest text is written first, so the trash holds exactly what
// the tab showed; nothing is erased. A never-written empty scratch just
// closes. Real files are never deleted by PAD.
func (ws *Workspace) DeleteScratch(d *Doc) {
	i := ws.indexOf(d)
	if i < 0 {
		return
	}
	if d.Kind != Scratch {
		ws.setStatus("Delete works on scratches; PAD never deletes your files")
		return
	}
	ws.waitDoc(d)
	ws.Observe()
	ws.finalSave(d) // also re-creates a scratch whose file vanished
	title := d.Title()
	switch {
	case d.halted:
		// d.ID names the other version; ours is in a conflict copy.
		ws.setStatus("Cannot delete: this tab's text is in a conflict copy")
		return
	case d.ID == "" && d.isEmpty():
		// Never written and empty: nothing on disk.
	case d.ID == "" || d.missing || ws.pending(d):
		ws.setStatus("Cannot delete: the latest text is not saved yet")
		return
	default:
		err := ws.pool.Delete(d.ID)
		if errors.Is(err, pool.ErrNotFound) {
			// The file vanished behind our back: put the tab's text back
			// first, so the trash still gets it.
			d.missing = true
			ws.finalSave(d)
			if d.missing || ws.pending(d) {
				ws.setStatus("Cannot delete: the latest text is not saved yet")
				return
			}
			err = ws.pool.Delete(d.ID)
		}
		if err != nil {
			ws.setStatus("Cannot delete: %v", err)
			return
		}
	}
	ws.removeTab(i)
	ws.lspRemoveMirror(d.ID) // its language server copy goes with it
	ws.setStatus("Moved to trash: %s", title)
}

// removeTab drops tab i without saving. Removing the last tab opens a fresh
// scratch.
func (ws *Workspace) removeTab(i int) {
	ws.lspDocGone(ws.docs[i])
	ws.docs = append(ws.docs[:i], ws.docs[i+1:]...)
	switch {
	case len(ws.docs) == 0:
		ws.active = 0
		ws.NewScratch()
	case i < ws.active:
		ws.active--
	case ws.active >= len(ws.docs):
		ws.active = len(ws.docs) - 1
	}
}

// --- saving ---

// Save is the explicit save (Ctrl+S): a scratch is written at once, a real
// file goes through the conflict check. The result arrives asynchronously and
// is reported in Status.
func (ws *Workspace) Save(d *Doc) {
	switch {
	case d.ReadOnly():
		ws.setStatus("Read-only: nothing to save")
		return
	case d.isEmptyNew():
		ws.setStatus("Nothing to save yet")
		return
	case d.Kind == File && !d.Buf.Dirty() && !d.missing:
		ws.setStatus("No changes to save")
		return
	}
	d.explicit = true
	ws.Snapshot(d, history.Saved)
	ws.Tick()
}

// DestExistsError is SaveAs's answer when dest is an existing file: nothing
// was written. Stamp identifies the file as it is now, so the caller can ask
// the user whether to overwrite it and then pass the Stamp to SaveAsOverwrite,
// which refuses if the file changed in between (invariant 3).
type DestExistsError struct {
	Path  string
	Stamp store.Stamp
}

func (e *DestExistsError) Error() string { return e.Path + " exists" }

// errDestChanged is SaveAsOverwrite's refusal when dest is no longer the file
// the user was asked about.
var errDestChanged = errors.New("destination changed on disk since you were asked; not overwritten")

// SaveAs writes d to dest and makes dest the document's file (D-21). A scratch
// is promoted: dest is written and verified before the pool copy is removed,
// and the tab keeps its buffer, so undo still works. An existing dest is never
// overwritten here: SaveAs returns a *DestExistsError for the caller to ask
// the user, and SaveAsOverwrite finishes the job. A dest open in another tab
// is refused outright.
func (ws *Workspace) SaveAs(d *Doc, dest string) error {
	abs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	if o := ws.docByPath(abs); o != nil && o != d {
		return fmt.Errorf("%s is open in another tab; close it first", o.Title())
	}
	fi, err := os.Stat(abs)
	switch {
	case err == nil && fi.IsDir():
		return errors.New("that is a folder")
	case err == nil:
		if d.Kind == File && d.Path == abs {
			ws.Save(d) // "Save as" the tab's own file is a plain, conflict-checked save
			return nil
		}
		_, st, rerr := store.Read(abs)
		if rerr != nil {
			return rerr
		}
		return &DestExistsError{Path: abs, Stamp: st}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	return ws.saveAs(d, abs, nil)
}

// SaveAsOverwrite is SaveAs for a dest the user agreed to replace. asked is
// the Stamp from the DestExistsError: if dest changed or vanished since, it
// refuses and writes nothing. The write is atomic, and for a scratch the pool
// copy goes only after the new file verifies (D-21).
func (ws *Workspace) SaveAsOverwrite(d *Doc, dest string, asked store.Stamp) error {
	abs, err := filepath.Abs(dest)
	if err != nil {
		return err
	}
	if o := ws.docByPath(abs); o != nil && o != d {
		return fmt.Errorf("%s is open in another tab; close it first", o.Title())
	}
	if d.Kind == File && d.Path == abs {
		ws.Save(d)
		return nil
	}
	return ws.saveAs(d, abs, &asked)
}

// saveAs does the write: replace == nil requires that abs does not exist;
// otherwise abs is overwritten if it still matches *replace.
func (ws *Workspace) saveAs(d *Doc, abs string, replace *store.Stamp) error {
	ws.waitDoc(d)
	data := d.Buf.Bytes()
	oldID, wasScratch := d.ID, d.Kind == Scratch
	var (
		st  store.Stamp
		err error
	)
	switch d.Kind {
	case Scratch:
		if replace != nil {
			st, err = ws.pool.PromoteReplace(d.ID, abs, data, *replace)
		} else {
			st, err = ws.pool.Promote(d.ID, abs, data)
		}
		switch {
		case errors.Is(err, pool.ErrDestExists):
			return errors.New("file already exists")
		case errors.Is(err, pool.ErrChanged):
			return errDestChanged
		case err != nil:
			return err
		}
		d.Kind, d.ID, d.Ext = File, "", ""
	case File:
		if replace != nil {
			st, err = store.Replace(abs, data, 0o644, *replace)
			if errors.Is(err, store.ErrChanged) {
				return errDestChanged
			}
			if err != nil {
				return err
			}
		} else {
			var res store.Result
			res, err = store.SafeWrite(abs, data, 0o644, store.Stamp{})
			if err != nil {
				return err
			}
			if res.Conflict {
				return fmt.Errorf("file appeared meanwhile; your text is in %s", filepath.Base(res.ConflictPath))
			}
			st = res.Stamp
		}
		removeRecovery(ws.stateDir, d.Path)
	}
	d.Path, d.stamp = abs, st
	d.missing = false
	d.Buf.MarkSaved()
	d.seen = d.Buf.Version()
	d.persisted = d.seen
	d.hasRecovery = false
	removeRecovery(ws.stateDir, abs) // a stale copy for a file we just wrote
	if wasScratch {
		ws.promoteHistory(d, oldID, data, d.seen)
	} else {
		ws.snapshotData(d, data, d.seen, history.Saved)
	}
	ws.setStatus("Saved as %s", abs)
	return nil
}

// --- deleting a real file ---

// deletedDirName is the folder under the state directory that keeps the last
// text of every file deleted from PAD.
const deletedDirName = "deleted"

// PrepareDeleteFile checks that file tab d can be deleted, before the user is
// asked: it must be a file tab, and the file must not have changed on disk
// since PAD last read or wrote it. It reports the file's path; ok = false
// means it set Status to the reason and the command should stop. A file that
// is already gone passes (the kept copy and the closed tab are still wanted).
func (ws *Workspace) PrepareDeleteFile(d *Doc) (path string, ok bool) {
	if ws.indexOf(d) < 0 {
		return "", false
	}
	if d.Kind != File {
		ws.setStatus("Use Scratch: Delete for scratches")
		return "", false
	}
	ws.waitDoc(d)
	status, _, err := store.Check(d.Path, d.stamp)
	switch {
	case err != nil:
		ws.setStatus("Cannot delete: %v", err)
		return "", false
	case status == store.Changed:
		ws.setStatus("Changed on disk; not deleted")
		return "", false
	}
	return d.Path, true
}

// DeleteFile deletes the real file behind file tab d and closes the tab. Order
// matters: the tab's current text (what the user sees, with the file's line
// ending) is first written atomically to <state>/deleted/<time>-<name>; only
// after that succeeds is the file removed, then its recovery copy, then the
// tab closed. Nothing the user typed is ever lost this way. The file is
// checked again just before removal; if it changed meanwhile it is left alone
// (the kept copy stays). The outcome is reported in Status.
func (ws *Workspace) DeleteFile(d *Doc) {
	path, ok := ws.PrepareDeleteFile(d)
	if !ok {
		return
	}
	i := ws.indexOf(d)
	data := d.Buf.Bytes()
	keep, err := ws.keepDeletedCopy(path, data)
	if err != nil {
		ws.setStatus("Cannot delete: could not keep a copy: %v", err)
		return
	}
	status, _, err := store.Check(path, d.stamp)
	switch {
	case err != nil:
		ws.setStatus("Cannot delete: %v (copy kept in %s)", err, keep)
		return
	case status == store.Changed:
		ws.setStatus("Changed on disk; not deleted")
		return
	case status == store.Unchanged:
		if err := store.Remove(path); err != nil {
			ws.setStatus("Cannot delete: %v", err)
			return
		}
	}
	removeRecovery(ws.stateDir, path)
	title := d.Title()
	ws.removeTab(i)
	ws.setStatus("Deleted %s (copy kept in PAD state)", title)
}

// keepDeletedCopy writes data to <state>/deleted/<YYYYMMDD-HHMMSS>-<base>,
// choosing "<ts>-2-<base>", "<ts>-3-<base>"... if the name is taken so an
// earlier copy is never overwritten. It returns the path written.
func (ws *Workspace) keepDeletedCopy(path string, data []byte) (string, error) {
	dir := filepath.Join(ws.stateDir, deletedDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	ts := ws.clock.Now().Format("20060102-150405")
	base := filepath.Base(path)
	name := filepath.Join(dir, ts+"-"+base)
	for n := 2; ; n++ {
		_, err := os.Lstat(name)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return "", err
		}
		name = filepath.Join(dir, ts+"-"+strconv.Itoa(n)+"-"+base)
	}
	if _, err := store.Write(name, data, 0o600); err != nil {
		return "", err
	}
	return name, nil
}

// finalSave writes whatever d still needs, synchronously, for tab close and
// quit. A scratch whose file vanished is written again so no text is lost.
func (ws *Workspace) finalSave(d *Doc) {
	if d.Kind == Scratch && d.missing && !d.isEmpty() {
		d.explicit = true
	}
	if ws.pending(d) {
		ws.runSync(ws.taskFor(d))
	}
}

// --- scheduling ---

// Observe notes which buffers changed since the last call, starting their
// autosave debounce, and notes session changes. Call it after every event.
func (ws *Workspace) Observe() {
	now := ws.clock.Now()
	for _, d := range ws.docs {
		if v := d.Buf.Version(); v != d.seen {
			d.seen = v
			d.lastEdit = now
			if d.firstEdit.IsZero() {
				d.firstEdit = now
			}
		}
	}
	ws.observeSession(now)
}

// pending reports whether d has anything that should be written.
func (ws *Workspace) pending(d *Doc) bool {
	if d.Buf.ReadOnly() {
		return false
	}
	v := d.Buf.Version()
	switch d.Kind {
	case Scratch:
		if d.explicit {
			return true
		}
		if d.missing || d.halted || d.isEmptyNew() {
			return false
		}
		return v != d.persisted
	default:
		if d.explicit {
			return true
		}
		if d.Buf.Dirty() {
			// An autosaving file is pending until the file itself is
			// written; otherwise the recovery copy for this version is
			// enough.
			return ws.autosaves(d) || v != d.persisted
		}
		return d.hasRecovery // clean again: drop the recovery copy
	}
}

// autosaves reports whether real file d is written by autosave right now
// (P3-2). Not autosaved, so they keep recovery copies: read-only buffers,
// files over 10 MiB, a buffer marked [changed on disk] (the user decides with
// Reload or Keep Mine), and a file deleted behind our back. Scratches always
// autosave and never come here.
func (ws *Workspace) autosaves(d *Doc) bool {
	return d.Kind == File && ws.AutosaveFiles() && d.Path != "" &&
		!d.Buf.ReadOnly() && !d.changed && !d.missing && d.stamp.Size <= AutosaveFileMax
}

// deadline is when d's next background write is due.
func (ws *Workspace) deadline(d *Doc, now time.Time) (time.Time, bool) {
	if d.inflight || !ws.pending(d) {
		return time.Time{}, false
	}
	if d.urgent || d.explicit || d.lastEdit.IsZero() {
		return now, true
	}
	t := d.lastEdit.Add(AutosaveDelay)
	if !d.firstEdit.IsZero() {
		if c := d.firstEdit.Add(AutosaveMax); c.Before(t) {
			t = c
		}
	}
	return t, true
}

// NextDeadline is when Tick next has work to start; ok is false if nothing is
// scheduled. The event loop sleeps until then (or until an event or result).
func (ws *Workspace) NextDeadline() (t time.Time, ok bool) {
	now := ws.clock.Now()
	for _, d := range ws.docs {
		if dl, has := ws.deadline(d, now); has && (!ok || dl.Before(t)) {
			t, ok = dl, true
		}
	}
	for _, d := range ws.docs {
		if dl, has := ws.historyDeadline(d); has && (!ok || dl.Before(t)) {
			t, ok = dl, true
		}
	}
	if !ws.pruning && (!ok || ws.pruneAt.Before(t)) {
		t, ok = ws.pruneAt, true
	}
	if dl, has := ws.sessionDeadline(now); has && (!ok || dl.Before(t)) {
		t, ok = dl, true
	}
	if dl, has := ws.lspDeadline(); has && (!ok || dl.Before(t)) {
		t, ok = dl, true
	}
	if dl, has := ws.spellDeadline(); has && (!ok || dl.Before(t)) {
		t, ok = dl, true
	}
	return t, ok
}

// Tick starts every background write that is due. It never blocks on disk.
func (ws *Workspace) Tick() {
	ws.Observe()
	ws.syncWatches()
	now := ws.clock.Now()
	for _, d := range ws.docs {
		if dl, ok := ws.deadline(d, now); ok && !dl.After(now) {
			ws.launch(&d.inflight, ws.taskFor(d))
		}
	}
	for _, d := range ws.docs {
		if dl, ok := ws.historyDeadline(d); ok && !dl.After(now) {
			ws.Snapshot(d, history.Idle)
		}
	}
	if !ws.pruning && !ws.pruneAt.After(now) {
		ws.historyPrune()
	}
	if dl, ok := ws.sessionDeadline(now); ok && !dl.After(now) {
		ws.launch(&ws.sess.inflight, ws.sessionTask())
	}
	ws.lspTick(now)
	ws.spellTick(now)
}

// Results delivers the outcomes of background writes: the event loop receives
// a func and calls it on its own goroutine.
func (ws *Workspace) Results() <-chan func() { return ws.results }

// Post queues f to run on the event loop's goroutine, like the outcome of a
// background write (the loop redraws after it). Call it from other
// goroutines only (a timer, a worker): it blocks while the queue is full, so
// calling it from the loop itself could deadlock.
func (ws *Workspace) Post(f func()) { ws.results <- f }

// launch runs t on a new goroutine. busy is set until its outcome is applied.
func (ws *Workspace) launch(busy *bool, t task) {
	*busy = true
	ws.inflight++
	go func() {
		apply := t()
		ws.results <- func() {
			*busy = false
			ws.inflight--
			apply()
		}
	}()
}

// runSync runs t on this goroutine and applies its outcome (quit, tab close).
func (ws *Workspace) runSync(t task) { t()() }

// Drain waits for every running background write and applies its outcome.
func (ws *Workspace) Drain() {
	for ws.inflight > 0 {
		(<-ws.results)()
	}
}

func (ws *Workspace) waitDoc(d *Doc) {
	for d.inflight {
		(<-ws.results)()
	}
}

// Settle starts what is due and waits until it is applied, repeating until
// nothing more is due. It is for tests and for scripts without an event loop.
func (ws *Workspace) Settle() {
	for {
		ws.Tick()
		if ws.inflight == 0 {
			return
		}
		ws.Drain()
	}
}

// Flush writes everything that is unsaved, synchronously: the final save on
// quit (D-42). It does not release the instance lock; see Shutdown.
func (ws *Workspace) Flush() {
	ws.cancelSearches()
	ws.Observe()
	ws.Drain()
	for _, d := range ws.docs {
		ws.finalSave(d)
	}
	ws.Observe() // scratches may have received IDs
	if ws.sessionPending() {
		ws.runSync(ws.sessionTask())
	}
}

// Shutdown flushes and releases the instance lock.
func (ws *Workspace) Shutdown() error {
	ws.lspClosing()
	ws.stopWatching()
	ws.Flush() // everything is saved first (invariant 1) ...
	ws.spellShutdown()
	ws.lspShutdown() // ... then the language servers are asked to exit, within 500 ms in all
	return ws.lock.Release()
}

// --- tasks ---

// taskFor builds the background write for d and clears its request flags. The
// text is snapshotted here, on the calling goroutine.
func (ws *Workspace) taskFor(d *Doc) task {
	explicit, restore := d.explicit, d.explicit && d.missing
	d.explicit, d.urgent = false, false
	d.firstEdit = time.Time{}
	if d.Kind == Scratch {
		return ws.scratchTask(d, explicit, restore)
	}
	switch {
	case explicit:
		return ws.fileSaveTask(d, restore, true)
	case d.Buf.Dirty() && ws.autosaves(d):
		return ws.fileSaveTask(d, false, false)
	case d.Buf.Dirty():
		return ws.recoveryWriteTask(d)
	}
	return ws.recoveryDeleteTask(d)
}

// retryLater makes a failed write try again after the usual debounce.
func (ws *Workspace) retryLater(d *Doc) {
	now := ws.clock.Now()
	d.lastEdit, d.firstEdit = now, now
}

func (ws *Workspace) scratchTask(d *Doc, explicit, restore bool) task {
	data, ver := d.Buf.Bytes(), d.Buf.Version()
	id, ext, last := d.ID, d.Ext, d.stamp
	label, pinned := d.Label, d.Pinned
	p := ws.pool
	return func() func() {
		var (
			res store.Result
			st  store.Stamp
			sc  pool.Scratch
			err error
		)
		switch {
		case id == "":
			sc, st, err = p.CreateIn(label, ext, data)
		case restore:
			res, err = p.RestoreIn(id, label, pinned, ext, data)
		default:
			res, err = p.Save(id, data, last)
		}
		var moved pool.Scratch
		var movedStamp store.Stamp
		moveOK := false
		if err == nil && res.Conflict {
			// Our text is in the conflict copy. Continue it in a brand-new
			// scratch so the externally changed file is never written by us;
			// drop the conflict copy only once the new file reads back equal.
			if sc2, st2, cerr := p.CreateIn(label, ext, data); cerr == nil {
				if got, _, rerr := store.Read(sc2.Path); rerr == nil && bytes.Equal(got, data) {
					moved, movedStamp, moveOK = sc2, st2, true
					_ = os.Remove(res.ConflictPath)
				}
			}
		}
		return func() {
			switch {
			case err != nil:
				ws.setStatus("Save failed: %v", err)
				ws.retryLater(d)
			case id == "":
				d.ID, d.stamp, d.persisted = sc.ID, st, ver
				d.missing = false
				if explicit {
					ws.setStatus("Saved")
					ws.snapshotData(d, data, ver, history.Saved) // it had no ID when Save was pressed
				}
			case res.Missing:
				d.missing = true
				ws.setStatus("Scratch file was deleted elsewhere — Ctrl+S to re-save")
			case res.Conflict && moveOK:
				d.ID, d.Pinned, d.stamp, d.persisted, d.missing, d.halted = moved.ID, false, movedStamp, ver, false, false
				d.changed, d.watchPath = false, ""
				ws.setStatus("Changed elsewhere: your text continues in a new scratch; the other version is kept")
			case res.Conflict:
				d.halted, d.persisted = true, ver
				ws.setStatus("Changed elsewhere: your text is in %s; autosave stopped for this tab", filepath.Base(res.ConflictPath))
			default:
				d.stamp, d.persisted, d.missing, d.changed = res.Stamp, ver, false, false
				if explicit {
					ws.setStatus("Saved")
				}
				ws.lspSaved(d)
			}
		}
	}
}

// fileSaveTask writes real file d. explicit is Ctrl+S (it reports "Saved");
// otherwise it is an autosave, which is silent on success and takes no
// "saved" history snapshot (idle snapshots cover autosaves, P3-4).
func (ws *Workspace) fileSaveTask(d *Doc, restore, explicit bool) task {
	data, ver := d.Buf.Bytes(), d.Buf.Version()
	path, last, sd := d.Path, d.stamp, ws.stateDir
	return func() func() {
		var (
			res store.Result
			err error
		)
		if restore {
			res.Stamp, err = store.Write(path, data, 0o644)
		} else {
			res, err = store.SafeWrite(path, data, 0o644, last)
		}
		switch {
		case err != nil:
		case res.Conflict:
			removeRecovery(sd, path) // our text now lives in the conflict file
		case !res.Missing:
			removeRecovery(sd, path)
		}
		return func() {
			switch {
			case err != nil:
				ws.setStatus("Save failed: %v", err)
				if !explicit {
					ws.retryLater(d)
				}
			case res.Missing:
				d.missing = true
				ws.setStatus("File was deleted elsewhere — Ctrl+S to re-save")
			case res.Conflict:
				// The tab moves to the conflict copy; the original is never
				// written by us again.
				d.Path, d.stamp, d.missing, d.changed = res.ConflictPath, res.Stamp, false, false
				d.persisted, d.hasRecovery = ver, false
				if d.Buf.Version() == ver {
					d.Buf.MarkSaved()
				}
				ws.setStatus("Changed elsewhere: saved your version as %s; the original file is untouched", filepath.Base(res.ConflictPath))
			default:
				d.stamp, d.missing, d.changed = res.Stamp, false, false
				d.persisted, d.hasRecovery = ver, false
				if d.Buf.Version() == ver {
					d.Buf.MarkSaved()
				}
				if explicit {
					ws.setStatus("Saved %s", filepath.Base(path))
				}
				ws.lspSaved(d)
				ws.settingsSaved(path) // may replace the status with an error
			}
		}
	}
}

func (ws *Workspace) recoveryWriteTask(d *Doc) task {
	content, ver := string(d.Buf.Bytes()), d.Buf.Version()
	path, base, sd, now := d.Path, d.stamp, ws.stateDir, ws.clock.Now()
	return func() func() {
		err := writeRecovery(sd, path, content, base, now)
		return func() {
			if err != nil {
				ws.setStatus("Recovery copy failed: %v", err)
				ws.retryLater(d)
				return
			}
			d.persisted, d.hasRecovery = ver, true
		}
	}
}

func (ws *Workspace) recoveryDeleteTask(d *Doc) task {
	path, sd := d.Path, ws.stateDir
	return func() func() {
		removeRecovery(sd, path)
		return func() { d.hasRecovery = false }
	}
}

// --- language ---

// SetLanguage changes a scratch's extension (D-34); ext may omit its leading
// dot. A scratch that was never written just remembers it. Otherwise pending
// edits are saved first (synchronously, after any running write finished), so
// no text is lost, and then the pool file is renamed. The outcome is reported
// in Status.
func (ws *Workspace) SetLanguage(d *Doc, ext string) {
	if d.Kind != Scratch {
		ws.setStatus("Set Language works on scratches; use Save As to rename a file")
		return
	}
	ext = strings.TrimSpace(ext)
	if !strings.HasPrefix(ext, ".") {
		ext = "." + ext
	}
	if !pool.ValidExt(ext) {
		ws.setStatus("Not a valid extension: %s", ext)
		return
	}
	ws.waitDoc(d) // never race the worker
	if d.ID == "" {
		d.Ext = ext
		ws.setStatus("Language set: %s", ext)
		return
	}
	ws.Observe()
	if ws.pending(d) {
		ws.runSync(ws.taskFor(d))
	}
	sc, err := ws.pool.SetExt(d.ID, ext, d.stamp)
	switch {
	case errors.Is(err, pool.ErrChanged):
		ws.setStatus("Changed elsewhere; not renamed")
		return
	case err != nil:
		ws.setStatus("Cannot set language: %v", err)
		return
	}
	d.Ext = sc.Ext
	// The rename keeps content and mtime, so d.stamp still matches the file.
	ws.setStatus("Language set: %s", sc.Ext)
}
