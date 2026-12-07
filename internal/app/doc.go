// Package app is PAD's orchestration layer: the open documents (tabs), the
// autosave scheduler, session restore and recovery copies. It sits between the
// editing core (buffer, pool, store, state) and the UI, and has no terminal
// dependency, so everything here is testable without a screen.
//
// Threading model: a Workspace belongs to the UI goroutine. Disk writes run on
// short-lived worker goroutines but never touch a Doc: the UI goroutine
// snapshots the text first, the worker writes the snapshot, and the outcome
// comes back through Workspace.Results as a func that the UI goroutine calls.
package app

import (
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/store"
)

// Kind says what a Doc is stored as.
type Kind int

// Kinds.
const (
	Scratch Kind = iota // a file in the pool, identified by ID
	File                // a real file at Path
)

// Doc is one open document: a buffer plus where it lives on disk.
type Doc struct {
	Buf  *buffer.Buffer
	Kind Kind

	ID  string // scratch: pool ID; "" until the first save creates the file
	Ext string // scratch: extension with the dot
	// Label and Pinned mirror where the scratch lives in the pool (D-60, D-61);
	// the pool owns the truth, these let a re-save recreate the same file.
	Label  string
	Pinned bool
	// Path is the absolute file path (File docs).
	Path string

	// ScrollY and ScrollX are the view's scroll position, kept here so the
	// session can record them. The UI owns them.
	ScrollY, ScrollX int

	stamp store.Stamp // identity of our file as last read or written

	seen       uint64    // buffer version observed by the last Observe
	persisted  uint64    // buffer version safely on disk (pool file, file or recovery copy)
	histVer    uint64    // buffer version last handed to local history
	histIdleAt time.Time // when the last idle snapshot was taken
	lastEdit   time.Time
	firstEdit  time.Time // first edit since the last save started; caps the debounce

	inflight    bool // a background write for this doc is running
	urgent      bool // write as soon as possible (tab switch, focus loss, Ctrl+S)
	explicit    bool // the user asked (Ctrl+S): report the result, allow re-save
	halted      bool // conflict copy could not be moved to a new scratch: autosave stopped
	missing     bool // our file was deleted behind our back
	hasRecovery bool // a recovery copy exists for this file doc
	changed     bool // the file changed on disk while we hold unsaved edits (watch.go)

	watchPath string // scratch: where its file was last found (watch.go)

	lsp  *lspDoc // language server state (lsp_doc.go); nil until StartLSP reaches it
	lspX *lspDoc // the second attachment: Harper, next to the language's own server (spell_harper.go)

	spell *spellDoc // built-in spell check state (spell.go)

	probs *docProblems // merged problems of all sources (problems.go); nil until asked for
}

// Title is what the tab shows: the file's base name, or a scratch's first
// non-empty line.
func (d *Doc) Title() string {
	if d.Kind == File {
		return filepath.Base(d.Path)
	}
	for i := 0; i < d.Buf.LineCount() && i < 50; i++ {
		if s := strings.TrimSpace(d.Buf.Line(i)); s != "" {
			if utf8.RuneCountInString(s) > 40 {
				r := []rune(s)
				s = string(r[:40])
			}
			return s
		}
	}
	return "(empty)"
}

// Unsaved reports whether a real file has changes not yet saved to it. It is
// always false for scratches, which are saved automatically.
func (d *Doc) Unsaved() bool { return d.Kind == File && d.Buf.Dirty() }

// ReadOnly reports whether the buffer refuses edits (invalid UTF-8 file).
func (d *Doc) ReadOnly() bool { return d.Buf.ReadOnly() }

// Missing reports whether the doc's file was deleted behind our back; the
// next explicit save re-creates it.
func (d *Doc) Missing() bool { return d.missing }

// ChangedOnDisk reports whether the file was changed behind our back while
// this doc holds unsaved edits: nothing was written, and the next save makes
// a conflict copy. Reload from Disk or Keep Mine as Conflict Copy resolve it.
func (d *Doc) ChangedOnDisk() bool { return d.changed }

// isEmptyNew reports whether d is a scratch that was never written and holds
// no text: such a tab leaves nothing behind.
func (d *Doc) isEmptyNew() bool {
	return d.Kind == Scratch && d.ID == "" && d.isEmpty()
}

func (d *Doc) isEmpty() bool { return d.Buf.LineCount() == 1 && d.Buf.Line(0) == "" }
