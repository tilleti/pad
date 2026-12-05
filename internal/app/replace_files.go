package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/store"
)

// Replace across files (P2-6). Everything here is terminal-free.
//
//   - PlanReplaceFiles turns search results into a ReplacePlan: per file, one
//     ReplaceItem per changed line, with the before and after text for the
//     preview and a Ticked flag (all ticked). It uses the hit text stored by
//     the search and reads no file, so it is only good for showing a preview.
//   - Workspace.ApplyReplace applies the ticked items. It never trusts the
//     stored text: for every file it re-reads the current text, verifies the
//     file is still what the search saw, re-runs the matcher and applies only
//     the ticked edits that still line up. See ApplyReplace for the rules.

// Span is a byte range inside a preview line.
type Span struct{ Start, End int }

// hitWindow is the part of a line the search stored for one edit; apply
// checks the line still holds the same text there.
type hitWindow struct {
	off  int
	text string
	full bool // text is the whole line, not a window of a long one
}

// ReplaceItem is one changed line of a file in the preview.
type ReplaceItem struct {
	Line  int           // 0-based
	Edits []search.Edit // in full-line byte offsets, for this line only
	wins  []hitWindow   // parallel to Edits

	// Before and After are the line as shown in the preview (the search's
	// window of the line when it is very long, then Cut is set), and the
	// spans that differ: the matches before, their replacements after.
	Before, After           string
	BeforeSpans, AfterSpans []Span
	Cut                     bool // the text is a window that starts mid-line

	Ticked bool
}

// ReplaceFile is one file of the plan.
type ReplaceFile struct {
	File  SearchFile
	Items []ReplaceItem
}

// Name is what lists and summaries call the file.
func (f *ReplaceFile) Name() string {
	if f.File.Source.Kind == SourceFile {
		return f.File.Source.Rel
	}
	n := f.File.Title
	if f.File.Source.Label != "" {
		n += " #" + f.File.Source.Label
	}
	return n
}

// Counts returns how many of the file's items and matches are ticked.
func (f *ReplaceFile) Counts() (items, matches int) {
	for _, it := range f.Items {
		if it.Ticked {
			items++
			matches += len(it.Edits)
		}
	}
	return
}

// ToggleAll ticks every item, or unticks them all when all were ticked.
func (f *ReplaceFile) ToggleAll() {
	ticked, _ := f.Counts()
	for i := range f.Items {
		f.Items[i].Ticked = ticked != len(f.Items)
	}
}

// ReplacePlan is what the preview shows and ApplyReplace applies.
type ReplacePlan struct {
	Matcher *search.Matcher // the one the results were found with
	Repl    string
	Files   []ReplaceFile // only files with at least one changed line
}

// Totals returns the ticked matches and the files that have a ticked line.
func (p *ReplacePlan) Totals() (matches, files int) {
	for i := range p.Files {
		if it, m := p.Files[i].Counts(); it > 0 {
			matches += m
			files++
		}
	}
	return
}

// PlanReplaceFiles plans replacing every match in files (search results found
// with m) by repl. A match whose replacement equals the text is left out. All
// items start ticked.
func PlanReplaceFiles(m *search.Matcher, files []SearchFile, repl string) *ReplacePlan {
	plan := &ReplacePlan{Matcher: m, Repl: repl}
	for _, f := range files {
		pf := ReplaceFile{File: f}
		for i := 0; i < len(f.Hits); {
			j := i + 1
			for j < len(f.Hits) && f.Hits[j].Line == f.Hits[i].Line {
				j++
			}
			if it, ok := planItem(m, f.Hits[i:j], repl); ok {
				pf.Items = append(pf.Items, it)
			}
			i = j
		}
		if len(pf.Items) > 0 {
			plan.Files = append(plan.Files, pf)
		}
	}
	return plan
}

// planItem plans the hits of one line. Each hit carries the line text (or a
// window of a very long line), so the replacement is expanded against that.
func planItem(m *search.Matcher, hits []SearchHit, repl string) (ReplaceItem, bool) {
	it := ReplaceItem{Line: hits[0].Line, Ticked: true}
	for _, h := range hits {
		lo := min(max(h.Start-h.Off, 0), len(h.Text))
		hi := min(max(h.End-h.Off, lo), len(h.Text))
		old := h.Text[lo:hi]
		nw := m.Replace(h.Text, search.Match{Line: h.Line, Start: lo, End: hi}, repl)
		windowed := h.Off > 0 || len(h.Text) >= maxHitText
		if nw == old && !windowed {
			continue // nothing would change
		}
		it.Edits = append(it.Edits, search.Edit{Line: h.Line, Start: h.Start, End: h.End, Old: old, New: nw})
		it.wins = append(it.wins, hitWindow{off: h.Off, text: h.Text, full: !windowed})
	}
	if len(it.Edits) == 0 {
		return it, false
	}
	first := hits[0]
	it.Cut = first.Off > 0
	var local []search.Edit
	for _, e := range it.Edits {
		if e.Start >= first.Off && e.End <= first.Off+len(first.Text) {
			e.Start -= first.Off
			e.End -= first.Off
			local = append(local, e)
		}
	}
	it.Before, it.After = search.PreviewLine(first.Text, local)
	delta := 0
	for _, e := range local {
		it.BeforeSpans = append(it.BeforeSpans, Span{e.Start, e.End})
		it.AfterSpans = append(it.AfterSpans, Span{e.Start + delta, e.Start + delta + len(e.New)})
		delta += len(e.New) - (e.End - e.Start)
	}
	return it, true
}

// --- results ---

// ReplaceStatus is what happened to one file.
type ReplaceStatus int

// Statuses.
const (
	ReplaceChanged ReplaceStatus = iota
	ReplaceSkipped
	ReplaceFailed
	ReplaceNotRun // apply was stopped before this file
)

// SkipReason says why a file was not changed.
type SkipReason int

// Reasons. ChangedSince covers everything that means "the text is not what
// the search saw": edited, deleted, or no longer lining up.
const (
	SkipNone SkipReason = iota
	SkipChangedSince
	SkipReadOnly
	SkipConflictCopy
	SkipNoChange
)

// ReplaceFileResult is the outcome for one file.
type ReplaceFileResult struct {
	Name   string
	Status ReplaceStatus
	Skip   SkipReason
	Detail string // a short reason or error text
	Count  int    // replacements made
	InTab  bool   // edited in an open tab (saved by the normal rules)
}

// ReplaceSummary is how an apply ended.
type ReplaceSummary struct {
	Results      []ReplaceFileResult
	Changed      int // files changed
	Replacements int
	Failed       int
	NotRun       int
	Stopped      bool
}

func (s *ReplaceSummary) add(r ReplaceFileResult) {
	s.Results = append(s.Results, r)
	switch r.Status {
	case ReplaceChanged:
		s.Changed++
		s.Replacements += r.Count
	case ReplaceFailed:
		s.Failed++
	case ReplaceNotRun:
		s.NotRun++
	}
}

// Text is the summary sentence, for example "Changed 7 files (31
// replacements). Skipped 2 changed since the search: a.md, b.txt. Failed 0."
func (s ReplaceSummary) Text() string {
	var changedSince []string
	other := map[string]bool{}
	nOther := 0
	for _, r := range s.Results {
		if r.Status != ReplaceSkipped {
			continue
		}
		if r.Skip == SkipChangedSince {
			changedSince = append(changedSince, r.Name)
		} else {
			nOther++
			other[r.Detail] = true
		}
	}
	var sb strings.Builder
	fmt.Fprintf(&sb, "Changed %d %s (%d %s).", s.Changed, plural(s.Changed, "file", "files"),
		s.Replacements, plural(s.Replacements, "replacement", "replacements"))
	if n := len(changedSince); n > 0 {
		fmt.Fprintf(&sb, " Skipped %d changed since the search: %s.", n, strings.Join(changedSince, ", "))
	}
	if nOther > 0 {
		var why []string
		for w := range other {
			why = append(why, w)
		}
		slices.Sort(why)
		fmt.Fprintf(&sb, " Also skipped %d (%s).", nOther, strings.Join(why, "; "))
	}
	fmt.Fprintf(&sb, " Failed %d.", s.Failed)
	if s.Stopped {
		fmt.Fprintf(&sb, " Stopped: %d %s not processed.", s.NotRun, plural(s.NotRun, "file", "files"))
	}
	return sb.String()
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func skipped(name string, why SkipReason, detail string) ReplaceFileResult {
	return ReplaceFileResult{Name: name, Status: ReplaceSkipped, Skip: why, Detail: detail}
}

// --- applying ---

// ApplyReplace applies the ticked items of plan. Every file is independent:
// one that cannot be changed is skipped (or failed) and listed in the
// summary, the rest still go ahead.
//
// For each file with a ticked item the current text is read again and the
// stored hit text is only used to know which edits the user ticked:
//
//   - A file open in a tab is edited in the tab's buffer (ReplaceRanges: one
//     undo step); the normal autosave or Ctrl+S rules write it. This runs
//     here, on the calling (UI) goroutine, before this function returns.
//   - Any other file is handled on a worker goroutine, one file at a time:
//     read it, compare it with the Stamp the search took (content hash; a
//     same-size edit with a new mtime is caught), re-plan against the current
//     lines, and write atomically with store.Replace, which checks the Stamp
//     again right before the rename (invariant 3) and never makes a conflict
//     copy. Scratches go through Pool.Replace, which does the same.
//   - Edits are matched by line, byte range and matched text; if a ticked
//     edit is not found in a fresh run of the matcher, or the line no longer
//     holds the text the search stored, the whole file is skipped.
//
// ctx stops the worker after the current file (the rest are reported as not
// processed); quitting stops it too. progress(done, total) is called on the
// UI goroutine, as is onDone, via Results().
func (ws *Workspace) ApplyReplace(ctx context.Context, plan *ReplacePlan, progress func(done, total int), onDone func(ReplaceSummary)) {
	type job struct {
		f     *ReplaceFile
		items []ReplaceItem
		slot  *ReplaceFileResult
	}
	var jobs []job
	slots := []*ReplaceFileResult{}
	for i := range plan.Files {
		f := &plan.Files[i]
		var items []ReplaceItem
		for _, it := range f.Items {
			if it.Ticked {
				items = append(items, it)
			}
		}
		if len(items) == 0 {
			continue
		}
		slot := &ReplaceFileResult{}
		slots = append(slots, slot)
		if d := ws.tabFor(f.File.Source); d != nil {
			*slot = ws.replaceInTab(d, f, items, plan.Matcher, plan.Repl)
			continue
		}
		jobs = append(jobs, job{f, items, slot})
	}
	total := len(slots)
	done := total - len(jobs)

	finish := func(stopped bool) ReplaceSummary {
		var sum ReplaceSummary
		for _, s := range slots {
			sum.add(*s)
		}
		sum.Stopped = stopped && sum.NotRun > 0
		return sum
	}
	if len(jobs) == 0 {
		onDone(finish(false))
		return
	}

	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(ws.searches.base(), cancel) // quitting stops it too
	ws.inflight++
	p := ws.pool
	m, repl := plan.Matcher, plan.Repl
	go func() {
		for _, j := range jobs {
			if ctx.Err() != nil {
				*j.slot = ReplaceFileResult{Name: j.f.Name(), Status: ReplaceNotRun}
				continue
			}
			*j.slot = replaceClosed(p, m, repl, j.f, j.items)
			done++
			n := done
			ws.results <- func() { progress(n, total) }
		}
		stopped := ctx.Err() != nil
		unhook()
		cancel()
		ws.results <- func() {
			ws.inflight--
			onDone(finish(stopped))
		}
	}()
}

// tabFor finds the open tab showing a search result's file, or nil. A scratch
// is matched by ID, a file by its (symlink-resolved) path. A conflict copy
// never matches: it is not replaced at all.
func (ws *Workspace) tabFor(src SearchSource) *Doc {
	if src.Conflict {
		return nil
	}
	if src.Kind == SourceScratch {
		for _, d := range ws.docs {
			if d.Kind == Scratch && d.ID != "" && d.ID == src.ID {
				return d
			}
		}
		return nil
	}
	want := resolvedPath(src.Path)
	for _, d := range ws.docs {
		if d.Kind == File && resolvedPath(d.Path) == want {
			return d
		}
	}
	return nil
}

func resolvedPath(path string) string {
	if r, err := filepath.EvalSymlinks(path); err == nil {
		return r
	}
	return path
}

// resolveEdits re-runs the matcher on the current lines and returns the fresh
// edits for the ticked items, or false if any of them no longer lines up.
func resolveEdits(lines []string, m *search.Matcher, repl string, items []ReplaceItem) ([]search.Edit, bool) {
	type key struct{ line, start, end int }
	fresh := map[key]search.Edit{}
	for _, e := range search.PlanReplace(m, lines, repl) {
		fresh[key{e.Line, e.Start, e.End}] = e
	}
	var out []search.Edit
	for _, it := range items {
		for i, e := range it.Edits {
			if e.Line < 0 || e.Line >= len(lines) {
				return nil, false
			}
			w := it.wins[i]
			line := lines[e.Line]
			if w.off < 0 || w.off+len(w.text) > len(line) || line[w.off:w.off+len(w.text)] != w.text || (w.full && len(line) != len(w.text)) {
				return nil, false // the line is not what the search saw
			}
			fe, ok := fresh[key{e.Line, e.Start, e.End}]
			if !ok || fe.Old != e.Old {
				return nil, false
			}
			out = append(out, fe)
		}
	}
	slices.SortStableFunc(out, func(a, b search.Edit) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		return a.Start - b.Start
	})
	return out, true
}

// replaceInTab edits an open tab's buffer.
func (ws *Workspace) replaceInTab(d *Doc, f *ReplaceFile, items []ReplaceItem, m *search.Matcher, repl string) ReplaceFileResult {
	name := f.Name()
	b := d.Buf
	if b.ReadOnly() {
		return skipped(name, SkipReadOnly, "read-only (not valid UTF-8)")
	}
	if !f.File.FromBuffer {
		// The tab showed the file as it was on disk when searched; if the file
		// has changed since, the tab is out of date and so is the search.
		path := f.File.Source.Path
		if d.Kind == Scratch {
			s, err := ws.pool.Get(d.ID)
			if err != nil {
				return skipped(name, SkipChangedSince, "gone since the search")
			}
			path = s.Path
		}
		if st, _, err := store.Check(path, f.File.Stamp); err != nil {
			return ReplaceFileResult{Name: name, Status: ReplaceFailed, Detail: err.Error(), InTab: true}
		} else if st != store.Unchanged {
			return skipped(name, SkipChangedSince, "changed on disk since the search")
		}
	}
	lines := make([]string, b.LineCount())
	for i := range lines {
		lines[i] = b.Line(i)
	}
	edits, ok := resolveEdits(lines, m, repl, items)
	if !ok {
		return skipped(name, SkipChangedSince, "text no longer matches the search")
	}
	rs := make([]buffer.Replacement, 0, len(edits))
	for _, e := range edits {
		rs = append(rs, buffer.Replacement{
			From: buffer.Pos{Line: e.Line, Col: e.Start},
			To:   buffer.Pos{Line: e.Line, Col: e.End},
			Text: e.New,
		})
	}
	ws.Snapshot(d, history.BeforeReplace) // local history keeps the text the edit replaces
	n := b.ReplaceRanges(rs)
	if n == 0 {
		return skipped(name, SkipNoChange, "nothing to change")
	}
	return ReplaceFileResult{Name: name, Status: ReplaceChanged, Count: n, InTab: true}
}

// replaceClosed changes a file that is not open in a tab. It runs on a worker
// goroutine and touches no Doc.
func replaceClosed(p *pool.Pool, m *search.Matcher, repl string, f *ReplaceFile, items []ReplaceItem) ReplaceFileResult {
	name := f.Name()
	src := f.File.Source
	switch {
	case src.Conflict:
		return skipped(name, SkipConflictCopy, "conflict copy")
	case f.File.FromBuffer:
		// Searched from an open tab's unsaved text, and the tab is gone: the
		// disk text is not what the search saw.
		return skipped(name, SkipChangedSince, "its tab was closed after the search")
	}
	var (
		data []byte
		st   store.Stamp
		err  error
	)
	if src.Kind == SourceScratch {
		data, st, err = p.Read(src.ID)
	} else {
		data, st, err = store.Read(src.Path)
	}
	switch {
	case errors.Is(err, pool.ErrNotFound), errors.Is(err, fs.ErrNotExist):
		return skipped(name, SkipChangedSince, "gone since the search")
	case err != nil:
		return ReplaceFileResult{Name: name, Status: ReplaceFailed, Detail: err.Error()}
	}
	if st.Size != f.File.Stamp.Size || st.Hash != f.File.Stamp.Hash {
		return skipped(name, SkipChangedSince, "changed on disk since the search")
	}
	if !utf8.Valid(data) {
		return skipped(name, SkipReadOnly, "read-only (not valid UTF-8)")
	}
	edits, ok := resolveEdits(search.SplitLines(data), m, repl, items)
	if !ok {
		return skipped(name, SkipChangedSince, "text no longer matches the search")
	}
	out := applyEditsRaw(data, edits)
	if bytes.Equal(out, data) {
		return skipped(name, SkipNoChange, "nothing to change")
	}
	// Written against the search's Stamp, not the one just read: the check
	// inside Replace is then a second, independent comparison with what the
	// search saw, made right before the rename.
	if src.Kind == SourceScratch {
		_, err = p.Replace(src.ID, out, f.File.Stamp)
	} else {
		_, err = store.Replace(src.Path, out, 0o644, f.File.Stamp)
	}
	switch {
	case errors.Is(err, store.ErrChanged), errors.Is(err, pool.ErrNotFound):
		return skipped(name, SkipChangedSince, "changed on disk since the search")
	case err != nil:
		// A failure after the rename (the directory sync) still means the new
		// text is in place; Write reports it with the valid stamp, but
		// Replace's caller cannot tell, so report it as failed with its reason.
		return ReplaceFileResult{Name: name, Status: ReplaceFailed, Detail: err.Error()}
	}
	return ReplaceFileResult{Name: name, Status: ReplaceChanged, Count: len(edits)}
}

// applyEditsRaw applies edits (sorted by line and start, within their lines,
// not overlapping) to the file bytes and keeps everything else exactly as it
// is: CRLF, mixed or missing line endings and a final newline. Lines are
// split the way SplitLines and the buffer do.
func applyEditsRaw(data []byte, edits []search.Edit) []byte {
	out := make([]byte, 0, len(data)+64)
	pos, ei := 0, 0
	for line, ls := 0, 0; ls <= len(data) && ei < len(edits); line++ {
		contentEnd, next := len(data), len(data)+1
		if nl := bytes.IndexByte(data[ls:], '\n'); nl >= 0 {
			contentEnd, next = ls+nl, ls+nl+1
			if contentEnd > ls && data[contentEnd-1] == '\r' {
				contentEnd--
			}
		}
		for ei < len(edits) && edits[ei].Line <= line {
			e := edits[ei]
			ei++
			if e.Line == line && e.Start <= e.End && ls+e.Start >= pos && ls+e.End <= contentEnd {
				out = append(out, data[pos:ls+e.Start]...)
				out = append(out, e.New...)
				pos = ls + e.End
			}
		}
		ls = next
	}
	return append(out, data[pos:]...)
}
