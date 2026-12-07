package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/store"
)

// Session (D-41): session.json in the pool's state folder records which tabs
// were open, with cursor and scroll. Only the first instance writes it (D-24).
// Scratches are listed by ID and real files by path; unsaved text is not in
// the session at all: scratches live in the pool and dirty files in recovery
// copies.

const (
	sessionName    = "session.json"
	sessionVersion = 1
)

type sessionFile struct {
	Version int          `json:"version"`
	Active  int          `json:"active"`
	Tabs    []sessionTab `json:"tabs"`
	// Layout is the split-pane tree (P3-8). Absent in older files and when
	// there is a single pane: the one pane then shows the active tab.
	Layout *PaneLayout `json:"layout,omitempty"`
}

// PaneLayout is the saved shape of the split panes: a node is either a split
// (Split "right" puts A left of B, "down" puts A above B) or a pane showing
// the tab Tab. Focus marks the focused pane. The UI builds and reads it; this
// package only stores it in session.json.
type PaneLayout struct {
	Split string      `json:"split,omitempty"`
	A     *PaneLayout `json:"a,omitempty"`
	B     *PaneLayout `json:"b,omitempty"`
	Tab   *TabRef     `json:"tab,omitempty"`
	Focus bool        `json:"focus,omitempty"`
}

// TabRef names a tab the way the session does: a scratch by ID, a file by path.
type TabRef struct {
	Kind string `json:"kind"` // "scratch" or "file"
	ID   string `json:"id,omitempty"`
	Path string `json:"path,omitempty"`
}

// TabRefOf names d for the session. ok is false for a scratch that was never
// written (it has no ID and is not in the session).
func TabRefOf(d *Doc) (TabRef, bool) {
	switch {
	case d.Kind == File:
		return TabRef{Kind: "file", Path: d.Path}, true
	case d.ID != "":
		return TabRef{Kind: "scratch", ID: d.ID}, true
	}
	return TabRef{}, false
}

// DocByRef returns the open tab a TabRef names, or nil.
func (ws *Workspace) DocByRef(r TabRef) *Doc {
	for _, d := range ws.docs {
		if x, ok := TabRefOf(d); ok && x == r {
			return d
		}
	}
	return nil
}

// SetPaneLayout hands the session the current pane layout (nil for a single
// pane). The UI calls it after every event; a change is written like a change
// of the tab set.
func (ws *Workspace) SetPaneLayout(l *PaneLayout) { ws.layout = l }

// RestoredPaneLayout is the layout read from the previous session (first
// instance only), or nil.
func (ws *Workspace) RestoredPaneLayout() *PaneLayout { return ws.restoredLayout }

type sessionTab struct {
	Kind    string `json:"kind"` // "scratch" or "file"
	ID      string `json:"id,omitempty"`
	Path    string `json:"path,omitempty"`
	Line    int    `json:"line"`
	Col     int    `json:"col"`
	ScrollY int    `json:"scroll_y"`
	ScrollX int    `json:"scroll_x"`
}

// sessionState is the debounce bookkeeping for session.json.
type sessionState struct {
	cur       []byte    // newest snapshot observed
	written   []byte    // snapshot most recently handed to a writer
	key       string    // identity of the tab set in cur (cursor and scroll excluded)
	due       time.Time // when a position-only change may be written
	structDue bool      // the tab set changed: write at once
	inflight  bool
}

func (ws *Workspace) sessionPath() string { return filepath.Join(ws.stateDir, sessionName) }

// snapshotSession renders the current tabs as session JSON plus a key that
// changes only when the tab set or the active tab changes. Scratches that were
// never written are left out: they hold no text.
func (ws *Workspace) snapshotSession() ([]byte, string) {
	sf := sessionFile{Version: sessionVersion}
	key := ""
	for i, d := range ws.docs {
		var t sessionTab
		switch {
		case d.Kind == File:
			t = sessionTab{Kind: "file", Path: d.Path}
		case d.ID != "":
			t = sessionTab{Kind: "scratch", ID: d.ID}
		default:
			continue
		}
		cur := d.Buf.Cursor().Pos
		t.Line, t.Col, t.ScrollY, t.ScrollX = cur.Line, cur.Col, d.ScrollY, d.ScrollX
		if i == ws.active {
			sf.Active = len(sf.Tabs)
		}
		key += t.Kind + "|" + t.ID + t.Path + "\n"
		sf.Tabs = append(sf.Tabs, t)
	}
	if sf.Tabs == nil {
		sf.Tabs = []sessionTab{}
	}
	key += fmt.Sprint(sf.Active)
	if ws.layout != nil {
		sf.Layout = ws.layout
		lj, _ := json.Marshal(ws.layout)
		key += "\n" + string(lj)
	}
	data, _ := json.Marshal(sf) // plain structs: cannot fail
	return data, key
}

// observeSession notes a changed session and schedules its write: at once if
// the tab set changed, otherwise SessionDelay after the last change.
func (ws *Workspace) observeSession(now time.Time) {
	if !ws.first {
		return
	}
	js, key := ws.snapshotSession()
	if bytes.Equal(js, ws.sess.cur) {
		return
	}
	if key != ws.sess.key {
		ws.sess.structDue = true
	}
	ws.sess.cur, ws.sess.key = js, key
	ws.sess.due = now.Add(SessionDelay)
}

func (ws *Workspace) sessionPending() bool {
	return ws.first && !ws.sess.inflight && !bytes.Equal(ws.sess.cur, ws.sess.written)
}

// sessionDeadline is when the pending session write is due.
func (ws *Workspace) sessionDeadline(now time.Time) (time.Time, bool) {
	if !ws.sessionPending() {
		return time.Time{}, false
	}
	if ws.sess.structDue {
		return now, true
	}
	return ws.sess.due, true
}

func (ws *Workspace) sessionTask() task {
	data := ws.sess.cur
	ws.sess.written = data
	ws.sess.structDue = false
	path := ws.sessionPath()
	return func() func() {
		_, err := store.Write(path, data, 0o600)
		return func() {
			if err != nil {
				ws.sess.written = nil // retry on the next change
				ws.setStatus("Could not save session: %v", err)
			}
		}
	}
}

// restoreSession reopens the tabs recorded by the previous run (first
// instance only). Missing scratches and files are skipped with a status note.
func (ws *Workspace) restoreSession() {
	data, err := os.ReadFile(ws.sessionPath())
	if err != nil {
		return
	}
	var sf sessionFile
	if json.Unmarshal(data, &sf) != nil || sf.Version != sessionVersion {
		return
	}
	ws.restoredLayout = sf.Layout
	var skipped []string
	activeDoc := (*Doc)(nil)
	for i, t := range sf.Tabs {
		var d *Doc
		var err error
		switch t.Kind {
		case "scratch":
			d, err = ws.loadScratch(t.ID)
		case "file":
			d, err = ws.loadFile(t.Path)
		default:
			continue
		}
		if err != nil {
			name := t.Path
			if t.Kind == "scratch" {
				name = "scratch " + t.ID
			}
			skipped = append(skipped, name)
			continue
		}
		d.Buf.SetCursor(d.Buf.CursorAt(buffer.Pos{Line: t.Line, Col: t.Col}))
		d.ScrollY, d.ScrollX = t.ScrollY, t.ScrollX
		ws.docs = append(ws.docs, d)
		if i == sf.Active {
			activeDoc = d
		}
	}
	if activeDoc != nil {
		ws.active = ws.indexOf(activeDoc)
	}
	if len(skipped) > 0 {
		ws.setStatus("Could not reopen %d tab(s): %s", len(skipped), skipped[0])
	}
}

// restoreRecovery reopens dirty real files from their recovery copies with
// the recovered text, marked dirty (D-40).
func (ws *Workspace) restoreRecovery() {
	n := 0
	for _, r := range listRecovery(ws.stateDir) {
		d := ws.docByPath(r.Path)
		if d == nil {
			var err error
			d, err = ws.loadFile(r.Path)
			if err != nil {
				// The file is gone or unreadable: keep the text anyway.
				buf, _ := buffer.New(nil)
				d = ws.newDoc(buf, File)
				d.Path = r.Path
				d.missing = errors.Is(err, os.ErrNotExist)
			}
			ws.docs = append(ws.docs, d)
		}
		if d.ReadOnly() {
			continue // cannot take edits; leave the copy where it is
		}
		// Replace the text with the recovered one as ordinary edits, so the
		// buffer is dirty and undo can return to what is on disk.
		end := d.Buf.DocEndPos()
		d.Buf.Delete(buffer.Pos{}, end)
		d.Buf.Insert(buffer.Pos{}, r.Content)
		d.Buf.SetCursor(d.Buf.CursorAt(buffer.Pos{}))
		if base := r.baseStamp(); !base.IsZero() {
			d.stamp = base // so Save still notices a file changed meanwhile
		}
		d.seen = d.Buf.Version()
		d.persisted = d.seen
		d.hasRecovery = true
		n++
	}
	if n > 0 {
		ws.setStatus("Recovered unsaved changes in %d file(s)", n)
	}
}
