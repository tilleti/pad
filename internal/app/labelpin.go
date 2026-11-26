package app

import (
	"errors"
	"strings"

	"github.com/tilleti/pad/internal/pool"
)

// Scratch: Set Label and Scratch: Toggle Pin (D-60, D-61, P2-7, P2-9). Both
// rename the scratch's pool file, so they follow SetLanguage's recipe: finish
// any running write, save pending text synchronously, then a conflict-checked
// rename. The session records scratches by ID, so a moved file needs no
// session change, and autosave finds the file by ID too.

// LabelHelp is the message for a refused label name.
const LabelHelp = "Labels use a-z, 0-9, - and _, up to 32 characters"

// SetLabel moves scratch d into the label's folder; an empty label moves it
// back to the pool root. A scratch that was never written just remembers the
// label and is created in that folder on its first save. The outcome is
// reported in Status.
func (ws *Workspace) SetLabel(d *Doc, label string) {
	if d.Kind != Scratch {
		ws.setStatus("Labels are for scratches")
		return
	}
	label = strings.TrimSpace(label)
	if label != "" && !pool.ValidLabel(label) {
		ws.setStatus("%s", LabelHelp)
		return
	}
	ws.waitDoc(d) // never race the worker
	if d.ID == "" {
		d.Label = label
		ws.reportLabel(label)
		return
	}
	if !ws.saveBeforeMove(d) {
		return
	}
	sc, err := ws.pool.SetLabel(d.ID, label, d.stamp)
	if ws.moveFailed(err, "set the label") {
		return
	}
	d.Label = sc.Label // the rename keeps content and mtime, so d.stamp still matches
	ws.reportLabel(sc.Label)
}

// TogglePin pins an unpinned scratch and unpins a pinned one (the file gains
// or loses a ".pin" marker). A never-written scratch with text is saved first
// so there is a file to mark; an empty one has nothing to pin yet.
func (ws *Workspace) TogglePin(d *Doc) {
	if d.Kind != Scratch {
		ws.setStatus("Pins are for scratches")
		return
	}
	ws.waitDoc(d)
	if d.ID == "" && d.isEmpty() {
		ws.setStatus("Nothing to pin yet: type something first")
		return
	}
	if !ws.saveBeforeMove(d) {
		return
	}
	sc, err := ws.pool.SetPinned(d.ID, !d.Pinned, d.stamp)
	if ws.moveFailed(err, "change the pin") {
		return
	}
	d.Pinned = sc.Pinned
	if sc.Pinned {
		ws.setStatus("Pinned")
	} else {
		ws.setStatus("Unpinned")
	}
}

func (ws *Workspace) reportLabel(label string) {
	if label == "" {
		ws.setStatus("Label removed")
	} else {
		ws.setStatus("Label: %s", label)
	}
}

// saveBeforeMove writes d's pending text before its file is renamed, so no
// text is lost. It reports false (with a status message) when the tab cannot
// be moved: its text sits in a conflict copy, or is not safely on disk.
func (ws *Workspace) saveBeforeMove(d *Doc) bool {
	ws.Observe()
	ws.finalSave(d) // also creates a never-written scratch that has text
	switch {
	case d.halted:
		// d.ID names the other version; ours is in a conflict copy.
		ws.setStatus("Cannot change: this tab's text is in a conflict copy")
		return false
	case d.ID == "" || d.missing || ws.pending(d):
		ws.setStatus("Cannot change: the latest text is not saved yet")
		return false
	}
	return true
}

// moveFailed reports a pool rename error in Status and says whether there was
// one. what completes "Cannot …" for unexpected errors.
func (ws *Workspace) moveFailed(err error, what string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, pool.ErrChanged):
		ws.setStatus("Changed elsewhere; not moved")
	case errors.Is(err, pool.ErrDestExists):
		ws.setStatus("A scratch with that name already exists there; not moved")
	case errors.Is(err, pool.ErrNotFound):
		ws.setStatus("Scratch file was deleted elsewhere — Ctrl+S to re-save first")
	default:
		ws.setStatus("Cannot %s: %v", what, err)
	}
	return true
}
