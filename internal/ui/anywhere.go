package ui

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/ui/palette"
)

// Go anywhere (Ctrl+P, P2-1): one ranked list of the open tabs, the pool's
// scratches and the files under the search folder, matching titles only
// (P2-2). The data comes from the workspace's cached listings (app/listing.go);
// this file only filters and orders it.

// Item ID prefixes: the palette hands the ID back when a row is chosen.
const (
	idTab     = "t:" // t:<tab index>
	idScratch = "s:" // s:<pool path>
	idFile    = "f:" // f:<absolute path>
	idLine    = "l:" // l:<line number>
	idNote    = "n:" // an informational row: choosing it does nothing
)

// maxAnywhere caps the rows handed to the palette: it draws about a dozen and
// scrolls, so more than a couple of hundred is never reached by arrowing.
const maxAnywhere = 200

// Buckets break ties between equal matches (lower is better).
const (
	bucketTab = iota
	bucketPinned
	bucketLabel // scratch in the current project label
	bucketScratch
	bucketFile
)

// entry is one candidate row with what ranking needs precomputed.
type entry struct {
	bucket   int // bucketTab .. bucketFile; the label bucket is decided per query
	title    string
	lower    []rune // lowercase title, cut to the matcher's window
	id       string
	label    string
	pinned   bool
	conflict bool
	mod      time.Time
	hint     string // tabs only: the key hint
	key      string // scratch ID or file path, to hide what is open as a tab
	seq      int    // original order, the last tie-break
}

// matchWindow mirrors the matcher's limit: it looks at 256 runes only.
const matchWindow = 256

func newEntry(bucket int, title, id string, mod time.Time) entry {
	r := []rune(title)
	if len(r) > matchWindow {
		r = r[:matchWindow]
	}
	for i, c := range r {
		r[i] = unicode.ToLower(c)
	}
	return entry{bucket: bucket, title: title, lower: r, id: id, mod: mod}
}

// anywhere builds the go-anywhere results for the App's workspace.
type anywhere struct {
	a *App

	gen    uint64 // listing generation the entries below were built from
	built  bool
	pool   []entry // scratches, in cache order (newest ID first)
	files  []entry
	folder string // the folder files were built for
	trunc  bool
}

func (a *App) searchFolder() string {
	if f := a.WS.SearchFolder(); f != "" {
		return f
	}
	return a.cwd
}

// sync rebuilds the pool and file entries when the listings changed.
func (w *anywhere) sync() {
	ws := w.a.WS
	files, root, trunc := ws.Files()
	if w.built && w.gen == ws.ListingGen() {
		return
	}
	w.gen, w.built, w.folder, w.trunc = ws.ListingGen(), true, root, trunc
	sc := ws.Scratches()
	w.pool = make([]entry, 0, len(sc))
	for i, s := range sc {
		e := newEntry(bucketScratch, s.Title, idScratch+s.Path, s.ModTime)
		e.label, e.pinned, e.conflict, e.seq, e.key = s.Label, s.Pinned, s.Conflict, i, s.ID
		if s.Pinned {
			e.bucket = bucketPinned
		}
		w.pool = append(w.pool, e)
	}
	w.files = make([]entry, 0, len(files))
	for i, f := range files {
		e := newEntry(bucketFile, f.Rel, idFile+f.Path, f.ModTime)
		e.key, e.seq = f.Path, i
		w.files = append(w.files, e)
	}
}

// parseQuery splits a go-anywhere query into its parts. "#label rest" filters
// scratches to a label (until the space is typed, any label that starts with
// the text counts, so the list narrows while typing the label). ":N" asks
// for a line jump.
func parseQuery(q string) (label string, hasLabel bool, rest string, line string, isLine bool) {
	switch {
	case strings.HasPrefix(q, ":"):
		return "", false, "", q[1:], true
	case strings.HasPrefix(q, "#"):
		name, tail, spaced := strings.Cut(q[1:], " ")
		if spaced {
			return name, true, strings.TrimLeft(tail, " "), "", false
		}
		return name, true, "", "", false // still typing the label
	}
	return "", false, q, "", false
}

// results is the palette provider.
func (w *anywhere) results(query string) []palette.Item {
	w.sync()
	label, hasLabel, rest, lineText, isLine := parseQuery(query)
	if isLine {
		return w.lineItems(lineText)
	}
	spaced := strings.HasPrefix(query, "#") && strings.Contains(query, " ")
	ws := w.a.WS
	cur := ws.CurrentLabel(w.a.cwd)
	now := ws.Clock().Now()

	// Candidates: the open tabs first, then the pool and the files.
	open := map[string]bool{} // scratch IDs and file paths already shown as tabs
	var cands []entry
	for i, d := range ws.Docs() {
		if d.Kind == app.Scratch && d.ID != "" {
			open[d.ID] = true
		}
		if d.Kind == app.File {
			open[d.Path] = true
		}
		if hasLabel && (d.Kind != app.Scratch || !labelMatches(d.Label, label, spaced)) {
			continue
		}
		e := newEntry(bucketTab, d.Title(), idTab+strconv.Itoa(i), time.Time{})
		e.hint = KeyHint("tab.goto-" + strconv.Itoa(i+1))
		e.seq = -len(ws.Docs()) + i // tabs keep their order and come before everything
		cands = append(cands, e)
	}
	for _, e := range w.pool {
		if hasLabel && !labelMatches(e.label, label, spaced) {
			continue
		}
		if !e.conflict && open[e.key] {
			continue
		}
		if e.bucket == bucketScratch && cur != "" && e.label == cur {
			e.bucket = bucketLabel
		}
		cands = append(cands, e)
	}
	if !hasLabel {
		for _, e := range w.files {
			if !open[e.key] {
				cands = append(cands, e)
			}
		}
	}

	ranked := rank(cands, rest)
	items := make([]palette.Item, 0, len(ranked)+1)
	for _, e := range ranked {
		hint := e.hint
		if e.bucket != bucketTab && e.bucket != bucketFile {
			hint = scratchHint(e, now)
		} else if e.bucket == bucketFile {
			hint = ""
		}
		items = append(items, palette.Item{ID: e.id, Title: e.title, Hint: hint})
	}
	if w.trunc && !hasLabel {
		items = append(items, palette.Item{ID: idNote, Title: fmt.Sprintf("(file list truncated at %d files)", app.MaxFolderFiles)})
	}
	return items
}

// labelMatches reports whether a scratch's label passes the #label filter:
// equal once the space was typed, a prefix while the label is still typed.
func labelMatches(have, want string, spaced bool) bool {
	if spaced {
		return have == want
	}
	return strings.HasPrefix(have, want) && have != ""
}

// lineItems is the single row shown for ":N".
func (w *anywhere) lineItems(text string) []palette.Item {
	n, err := strconv.Atoi(text)
	if text == "" || err != nil || n < 1 {
		return []palette.Item{{ID: idNote, Title: "Type a line number"}}
	}
	return []palette.Item{{ID: idLine + strconv.Itoa(n), Title: "Go to line " + strconv.Itoa(n)}}
}

// scratchHint is the right-hand text of a scratch row: pin mark, label, age.
func scratchHint(e entry, now time.Time) string {
	var parts []string
	if e.conflict {
		parts = append(parts, "conflict")
	}
	if e.pinned {
		parts = append(parts, "▪")
	}
	if e.label != "" {
		parts = append(parts, e.label)
	}
	parts = append(parts, formatAge(now.Sub(e.mod)))
	return strings.Join(parts, " ")
}

// formatAge shows how long ago something changed: 5m, 2h, 3d, 4w, 1y.
func formatAge(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "now"
	case d < time.Hour:
		return strconv.Itoa(int(d/time.Minute)) + "m"
	case d < 24*time.Hour:
		return strconv.Itoa(int(d/time.Hour)) + "h"
	case d < 7*24*time.Hour:
		return strconv.Itoa(int(d/(24*time.Hour))) + "d"
	case d < 365*24*time.Hour:
		return strconv.Itoa(int(d/(7*24*time.Hour))) + "w"
	}
	return strconv.Itoa(int(d/(365*24*time.Hour))) + "y"
}

// hit is a match: the candidate's index and its score (small, so sorting is cheap).
type hit struct {
	i, score int
}

// parallelMin is the least number of candidates worth a goroutine.
const parallelMin = 2000

// rank orders cands for query and returns at most maxAnywhere of them.
//
// Empty query: tabs, pinned scratches, other scratches (each newest first),
// then files in path order. With a query: the fuzzy score first; equal scores
// fall back to the bucket order (tab, pinned, current label, other scratch,
// file), then the newer modification time, then the original order.
func rank(cands []entry, query string) []entry {
	if query == "" {
		out := append([]entry(nil), cands...)
		sort.SliceStable(out, func(i, j int) bool {
			a, b := out[i], out[j]
			ab, bb := emptyBucket(a), emptyBucket(b)
			if ab != bb {
				return ab < bb
			}
			if ab == bucketTab || ab == bucketFile {
				return a.seq < b.seq
			}
			return a.mod.After(b.mod)
		})
		return cut(out)
	}
	q := palette.ParseQuery(query)
	// The matcher allocates per call, so a big list is scored in parallel
	// chunks; each worker keeps its own hits and they are joined afterwards.
	scoreChunk := func(base int, part []entry) []hit {
		var out []hit
		for k := range part {
			e := &part[k]
			if !subsequences(e.lower, q.Tokens) {
				continue // cheap pre-check: most candidates fail here
			}
			if s, _, ok := q.Match(e.title); ok {
				out = append(out, hit{base + k, s})
			}
		}
		return out
	}
	var hits []hit
	if workers := min(runtime.GOMAXPROCS(0), len(cands)/parallelMin); workers > 1 {
		parts := make([][]hit, workers)
		var wg sync.WaitGroup
		size := (len(cands) + workers - 1) / workers
		for w := 0; w < workers; w++ {
			lo, hi := min(w*size, len(cands)), min((w+1)*size, len(cands))
			wg.Add(1)
			go func() {
				defer wg.Done()
				parts[w] = scoreChunk(lo, cands[lo:hi])
			}()
		}
		wg.Wait()
		for _, p := range parts {
			hits = append(hits, p...)
		}
	} else {
		hits = scoreChunk(0, cands)
	}
	sort.Slice(hits, func(x, y int) bool {
		a, b := hits[x], hits[y]
		ea, eb := &cands[a.i], &cands[b.i]
		switch {
		case a.score != b.score:
			return a.score > b.score
		case ea.bucket != eb.bucket:
			return ea.bucket < eb.bucket
		case !ea.mod.Equal(eb.mod):
			return ea.mod.After(eb.mod)
		}
		return ea.seq < eb.seq
	})
	if len(hits) > maxAnywhere {
		hits = hits[:maxAnywhere]
	}
	out := make([]entry, len(hits))
	for i, h := range hits {
		out[i] = cands[h.i]
	}
	return out
}

// emptyBucket folds the current-label bucket into "other scratch": with no
// query the order is by recency only.
func emptyBucket(e entry) int {
	if e.bucket == bucketLabel {
		return bucketScratch
	}
	return e.bucket
}

func cut(items []entry) []entry {
	if len(items) > maxAnywhere {
		return items[:maxAnywhere]
	}
	return items
}

// subsequences reports whether every token occurs in order in t.
func subsequences(t []rune, tokens [][]rune) bool {
	for _, q := range tokens {
		if !subsequence(t, q) {
			return false
		}
	}
	return true
}

// subsequence reports whether q's runes occur in order in t.
func subsequence(t, q []rune) bool {
	i := 0
	for _, r := range t {
		if r == q[i] {
			i++
			if i == len(q) {
				return true
			}
		}
	}
	return false
}

// --- App wiring ---

// openAnywhere points the palette at the ranked list and starts the listings
// it needs: the pool list on every open (cheap, only changed files are read),
// the folder list the first time or when the folder changed.
func (a *App) openAnywhere(p *palette.Palette) {
	if a.any == nil {
		a.any = &anywhere{a: a}
	}
	p.SetProviders(a.any.results)
	a.WS.RefreshPool()
	if root := a.searchFolder(); !a.WS.FilesLoaded(root) {
		a.WS.RefreshFolder(root)
	}
}

// listingChanged runs when a background listing finished: an open palette
// shows the new data.
func (a *App) listingChanged() {
	if a.pal != nil {
		a.pal.Update()
	}
}

// refreshListings is the focus-gain refresh. Nothing is listed until Ctrl+P
// was used once, so an editor that never opens it never walks the folder.
func (a *App) refreshListings() {
	if a.WS.ScratchesLoaded() {
		a.WS.RefreshPool()
		a.WS.RefreshFolder(a.searchFolder())
	}
}

// chooseAnywhere acts on a chosen go-anywhere row.
func (a *App) chooseAnywhere(id string) {
	kind, arg := id[:min(2, len(id))], strings.TrimPrefix(id, id[:min(2, len(id))])
	switch kind {
	case idTab:
		if i, err := strconv.Atoi(arg); err == nil {
			a.WS.Activate(i)
		}
	case idScratch:
		a.openScratchPath(arg)
	case idFile:
		if _, err := a.WS.OpenFile(arg); err != nil {
			a.WS.Status = "Cannot open: " + err.Error()
		}
	case idLine:
		if n, err := strconv.Atoi(arg); err == nil {
			a.gotoLine(n)
		}
	}
}

// openScratchPath opens the pool file at path in a tab. A normal scratch is
// opened by ID, as every other scratch is. A conflict copy shares its ID with
// the scratch it conflicted with, so opening it as a scratch would save over
// that original; it opens as a plain file instead, saved in place.
func (a *App) openScratchPath(path string) {
	for _, s := range a.WS.Scratches() {
		if s.Path != path {
			continue
		}
		var err error
		if s.Conflict {
			_, err = a.WS.OpenFile(path)
		} else {
			_, err = a.WS.OpenScratch(s.ID)
		}
		if err != nil {
			a.WS.Status = "Cannot open: " + err.Error()
		}
		return
	}
	a.WS.Status = "That scratch is gone"
}

// gotoLine moves the active tab's cursor to the start of line n (1-based,
// clamped to the last line).
func (a *App) gotoLine(n int) {
	e := a.active()
	b := e.Buf
	line := min(max(n, 1), b.LineCount()) - 1
	b.SetCursor(b.CursorAt(buffer.Pos{Line: line}))
	e.ensureVisible()
}

// promptSearchFolder is Search: Set Folder…: a path prompt with Tab
// completion, starting at the current search folder.
func (a *App) promptSearchFolder() {
	start := a.searchFolder()
	if !strings.HasSuffix(start, string(filepath.Separator)) {
		start += string(filepath.Separator)
	}
	a.prompt = newPrompt("Search folder:", start, true, func(dir string) {
		if err := a.WS.SetSearchFolder(dir); err != nil {
			a.WS.Status = "Cannot use folder: " + err.Error()
			return
		}
		a.WS.Status = "Search folder: " + a.searchFolder()
	})
}

// promptCurrentLabel is Project: Set Current Label…: Tab completes from the
// pool's labels, and an empty answer clears the choice (no current label).
func (a *App) promptCurrentLabel() {
	labels, _ := a.WS.Pool().Labels()
	p := newPrompt("Current label (empty = none):", a.WS.CurrentLabel(a.cwd), false, func(label string) {
		if err := a.WS.SetCurrentLabel(label); err != nil {
			a.WS.Status = "Not a valid label (a-z, 0-9, - and _, up to 32)"
			return
		}
		if label == "" {
			a.WS.Status = "No current label"
		} else {
			a.WS.Status = "Current label: " + label
		}
	})
	p.allowEmpty = true
	p.completer = func(text string) (string, []string) { return app.CompleteWord(text, labels) }
	a.prompt = p
}
