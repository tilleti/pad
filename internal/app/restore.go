package app

import (
	"errors"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
)

// Restore Previous Version (P3-6): the terminal-free half. The overlay in
// internal/ui lists Versions and previews them; RestoreVersion and
// RevertToOpened change the buffer.

// Reasons a restore cannot be done, for the UI to show.
var (
	ErrNoHistory  = errors.New("this scratch has not been saved yet, so it has no history")
	ErrNoOpened   = errors.New("no opened version in the history")
	ErrSameAsText = errors.New("that version is the same as the current text")
	ErrReadOnly   = errors.New("the buffer is read-only")
)

// Versions returns the history key of d and its snapshots, newest first. A
// read-only buffer or a never-written scratch gives an error.
func (ws *Workspace) Versions(d *Doc) (key string, snaps []history.Snapshot, err error) {
	if d.Buf.ReadOnly() {
		return "", nil, ErrReadOnly
	}
	key, _, ok := HistoryKey(d)
	if !ok {
		return "", nil, ErrNoHistory
	}
	ws.Drain() // snapshots are written in the background: wait for the pending ones
	return key, ws.hist.List(key), nil
}

// VersionText reads the text of one snapshot of key.
func (ws *Workspace) VersionText(key string, snap history.Snapshot) ([]byte, error) {
	return ws.hist.Read(key, snap.Name)
}

// VersionDiff is the line counts of snapshot Index against the current text.
type VersionDiff struct {
	Index          int
	Added, Removed int
	Approx         bool
}

// CountVersionDiffs compares cur with each of snaps on worker goroutines (the
// snapshots are read from disk and compared, which for many large snapshots
// takes longer than a frame) and calls deliver on the UI goroutine, through
// the results channel, once per batch of snapshots. Index is the position in
// snaps.
func (ws *Workspace) CountVersionDiffs(key string, snaps []history.Snapshot, cur []byte, deliver func([]VersionDiff)) {
	const batch = 10
	h := ws.hist
	for lo := 0; lo < len(snaps); lo += batch {
		hi := min(lo+batch, len(snaps))
		ws.launch(new(bool), func() func() {
			out := make([]VersionDiff, 0, hi-lo)
			for i := lo; i < hi; i++ {
				data, err := h.Read(key, snaps[i].Name)
				if err != nil {
					continue
				}
				a, r, approx := DiffCounts(cur, data)
				out = append(out, VersionDiff{Index: i, Added: a, Removed: r, Approx: approx})
			}
			return func() { deliver(out) }
		})
	}
}

// RestoreVersion replaces d's text with the snapshot. The current text is
// first saved as a "before-restore" snapshot, so a restore can itself be
// undone from the history, and the replacement is ONE undo step in the
// buffer (Ctrl+Z puts the old text back). The normal save rules then apply:
// the buffer is just edited. If the text is already the same nothing changes
// and ErrSameAsText is returned.
func (ws *Workspace) RestoreVersion(d *Doc, key string, snap history.Snapshot) error {
	b := d.Buf
	if b.ReadOnly() {
		return ErrReadOnly
	}
	data, err := ws.hist.Read(key, snap.Name)
	if err != nil {
		return err
	}
	first, differs := FirstDiff(b.Bytes(), data, 0)
	if !differs {
		return ErrSameAsText
	}
	ws.Snapshot(d, history.BeforeRestore)
	last := b.LineCount() - 1
	end := buffer.Pos{Line: last, Col: len(b.Line(last))}
	b.ReplaceRanges([]buffer.Replacement{{From: buffer.Pos{}, To: end, Text: string(data)}})
	// Put the cursor where the text first changed, so the edit is in view.
	b.SetCursor(b.CursorAt(buffer.Pos{Line: first.Line}))
	return nil
}

// RevertToOpened restores the newest "opened" snapshot of d: the text the
// buffer had when it was opened (for a file, what was on disk then). It
// returns the snapshot used.
func (ws *Workspace) RevertToOpened(d *Doc) (history.Snapshot, error) {
	key, snaps, err := ws.Versions(d)
	if err != nil {
		return history.Snapshot{}, err
	}
	for _, sn := range snaps {
		if sn.Reason == history.Opened {
			return sn, ws.RestoreVersion(d, key, sn)
		}
	}
	return history.Snapshot{}, ErrNoOpened
}
