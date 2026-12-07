package app

import (
	"time"

	"github.com/tilleti/pad/internal/history"
)

// Local history triggers (P3-4). The store itself is internal/history; this
// file decides when a snapshot is taken. Everything is best effort: a failed
// snapshot never blocks or reports to the user, because the text it would
// copy is still in the buffer and on disk.

const (
	historyDirName = "history"

	// HistoryIdleDelay is how long after the last edit an idle snapshot is
	// taken, and HistoryIdleEvery the minimum gap between idle snapshots of
	// one tab while the user keeps editing.
	HistoryIdleDelay = 30 * time.Second
	HistoryIdleEvery = 2 * time.Minute
	// HistoryPruneEvery is how often the retention caps are applied (they are
	// also applied once at startup).
	HistoryPruneEvery = time.Hour
)

// History returns the local history store of this pool (machine-local, under
// the state folder). The "Restore Previous Version" UI reads from it.
func (ws *Workspace) History() *history.Store { return ws.hist }

// HistoryKey returns the history key and display info of d, or ok = false for
// a scratch that was never written (it has no ID yet, so no history).
func HistoryKey(d *Doc) (key string, meta history.Meta, ok bool) {
	switch {
	case d.Kind == File && d.Path != "":
		return history.FileKey(d.Path), history.Meta{Path: d.Path, Title: d.Title()}, true
	case d.Kind == Scratch && d.ID != "":
		return d.ID, history.Meta{ID: d.ID, Title: d.Title()}, true
	}
	return "", history.Meta{}, false
}

// Snapshot stores d's current text in its local history, with the given
// reason, without blocking: the text is copied here and written on a worker
// goroutine, whose outcome is applied through Results like every other write.
// Call it BEFORE replacing the buffer's text (reload from disk, Restore
// Previous Version). Nothing is stored for a read-only buffer, a scratch that
// has no ID yet, or text identical to the newest snapshot.
func (ws *Workspace) Snapshot(d *Doc, reason history.Reason) {
	ws.snapshotData(d, d.Buf.Bytes(), d.Buf.Version(), reason)
}

// snapshotData is Snapshot for text the caller already holds (data is the text
// of buffer version ver).
func (ws *Workspace) snapshotData(d *Doc, data []byte, ver uint64, reason history.Reason) {
	if d.Buf.ReadOnly() {
		return
	}
	key, meta, ok := HistoryKey(d)
	if !ok {
		return
	}
	now := ws.clock.Now()
	d.histVer = ver
	if reason == history.Idle {
		d.histIdleAt = now
	}
	ws.writeHistory(func(h *history.Store) {
		_, _, _ = h.AddAt(now, key, meta, data, reason)
	})
}

// snapshotOpened records the version of d that is on disk, right after it was
// loaded. Empty text is not worth keeping.
func (ws *Workspace) snapshotOpened(d *Doc) {
	if d.isEmpty() {
		return
	}
	ws.Snapshot(d, history.Opened)
}

// promoteHistory moves the history of scratch oldID to the file it became and
// records the promoted text there, in one background task so the order holds.
func (ws *Workspace) promoteHistory(d *Doc, oldID string, data []byte, ver uint64) {
	if d.Buf.ReadOnly() {
		return
	}
	key, meta, ok := HistoryKey(d)
	if !ok {
		return
	}
	now := ws.clock.Now()
	d.histVer = ver
	ws.writeHistory(func(h *history.Store) {
		if oldID != "" {
			_ = h.Promote(oldID, key, meta)
		}
		_, _, _ = h.AddAt(now, key, meta, data, history.Promoted)
	})
}

// writeHistory runs f on a worker goroutine. historyMu keeps two history
// tasks of this process from interleaving (the dedupe compares with the newest
// snapshot); other instances need no such lock.
func (ws *Workspace) writeHistory(f func(*history.Store)) {
	h := ws.hist
	ws.launch(new(bool), func() func() {
		ws.histMu.Lock()
		defer ws.histMu.Unlock()
		f(h)
		return func() {}
	})
}

// historyDeadline is when d's next idle snapshot is due: 30 s after the last
// edit, and not sooner than 2 min after the previous idle snapshot.
func (ws *Workspace) historyDeadline(d *Doc) (time.Time, bool) {
	if d.Buf.ReadOnly() || d.lastEdit.IsZero() || d.Buf.Version() == d.histVer {
		return time.Time{}, false
	}
	if _, _, ok := HistoryKey(d); !ok {
		return time.Time{}, false
	}
	t := d.lastEdit.Add(HistoryIdleDelay)
	if !d.histIdleAt.IsZero() {
		if g := d.histIdleAt.Add(HistoryIdleEvery); g.After(t) {
			t = g
		}
	}
	return t, true
}

// historyPrune applies the retention caps in the background and schedules the
// next run.
func (ws *Workspace) historyPrune() {
	h := ws.hist
	ws.pruning = true
	ws.pruneAt = ws.clock.Now().Add(HistoryPruneEvery)
	ws.launch(&ws.pruning, func() func() {
		// Same lock as the writers: Prune removes a key folder it sees with
		// no snapshot, which a writer may have just created.
		ws.histMu.Lock()
		defer ws.histMu.Unlock()
		_ = h.Prune()
		return func() {}
	})
}
