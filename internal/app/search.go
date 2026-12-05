package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/store"
)

// Search across the pool and a folder (P2-3, P2-5). Everything here is
// terminal-free: SearchFiles scans a list of sources and hands the results to
// a callback in batches; Workspace.StartSearch runs it off the UI goroutine
// and delivers the batches through the workspace's results channel, the way
// the listing cache does.
//
// Which files are read:
//   - every scratch in the pool root and in the label folders, conflict
//     copies included (marked), the trash never;
//   - the files WalkFolder lists under the search folder (hidden and build
//     folders skipped, no file over 1 MiB), except files inside the pool.
//
// Skipped after listing: files over 1 MiB (they may have grown since the walk
// saw them), binary files (a NUL byte in the first 8 KiB) and files that are
// not valid UTF-8. Invalid UTF-8 is skipped rather than searched as bytes
// because the editor opens such a file read-only and replace-across-files
// could not change it; the summary counts what was skipped.
//
// Open tabs with changes that are not on disk yet are searched from their
// buffer text, not from the file (a never-saved new scratch is not in the
// pool yet and is not searched).

// Limits.
const (
	MaxSearchResults = 2000    // matches kept per search; then Truncated is set
	maxSearchFile    = 1 << 20 // larger files are not searched
	binarySniff      = 8 << 10 // a NUL in this many leading bytes means binary
	maxFolderSearch  = 200000  // files the folder walk may list for a search
	maxHitText       = 2048    // longest line text kept per hit
	hitContext       = 200     // bytes kept before the match when a line is cut
	batchEvery       = 25 * time.Millisecond
)

// SearchScope says where to look.
type SearchScope int

// Scopes. The zero value is both.
const (
	ScopeBoth SearchScope = iota
	ScopePool
	ScopeFolder
)

// SourceKind says how a source is stored.
type SourceKind int

// Kinds.
const (
	SourceScratch SourceKind = iota // a pool file
	SourceFile                      // a file under the search folder
)

// SearchSource is one thing to search.
type SearchSource struct {
	Kind     SourceKind
	Path     string // absolute
	Rel      string // files: relative to the search folder, with '/'
	ID       string // scratches: the pool ID
	Label    string // scratches: project label ("" = pool root)
	Conflict bool   // scratches: a conflict copy
	Pinned   bool
	// Text, when HasText, is searched instead of the file: the text of an
	// open tab with changes that are not on disk yet.
	Text    []byte
	HasText bool
}

// SearchHit is one match. Line is 0-based like the buffer; Start and End are
// byte offsets in the full line, which is what an edit plan needs. Text is
// the line without its terminator, or, for a very long line, a window of it
// that starts at byte Off and contains the match.
type SearchHit struct {
	Line       int
	Start, End int
	Off        int
	Text       string
}

// SearchFile is one file with matches. The next step (replace across files)
// plans from this: Stamp is the file as read by the scan (zero when
// FromBuffer: the text came from an open tab, not from disk).
type SearchFile struct {
	Source     SearchSource // without Text
	Title      string       // scratches: first line; files: base name
	Stamp      store.Stamp
	FromBuffer bool
	Hits       []SearchHit
}

// SearchSummary is how a search ended.
type SearchSummary struct {
	Matches    int
	Files      int  // files with matches
	Searched   int  // files read
	Truncated  bool // stopped at MaxSearchResults
	Cancelled  bool
	Binary     int // skipped: binary
	Large      int // skipped: over 1 MiB
	Invalid    int // skipped: not valid UTF-8
	Unreadable int
	Err        error // the pool could not be listed
}

func (s *SearchSummary) add(o SearchSummary) {
	s.Matches += o.Matches
	s.Files += o.Files
	s.Searched += o.Searched
	s.Truncated = s.Truncated || o.Truncated
	s.Cancelled = s.Cancelled || o.Cancelled
	s.Binary += o.Binary
	s.Large += o.Large
	s.Invalid += o.Invalid
	s.Unreadable += o.Unreadable
}

// SearchFiles scans sources with m and calls emit with batches of files that
// have matches, in source order, as they are found (the first batch as soon
// as there is anything; later ones at most every 25 ms). emit is called on
// the calling goroutine only. It stops early when ctx is cancelled or when
// MaxSearchResults matches were found.
func SearchFiles(ctx context.Context, m *search.Matcher, sources []SearchSource, emit func([]SearchFile)) SearchSummary {
	return searchFiles(ctx, m, sources, MaxSearchResults, emit)
}

type skipKind int

const (
	skipNone skipKind = iota
	skipBinary
	skipLarge
	skipInvalid
	skipUnreadable
)

type scanResult struct {
	idx  int
	file *SearchFile
	skip skipKind
	read bool
}

func searchFiles(parent context.Context, m *search.Matcher, sources []SearchSource, limit int, emit func([]SearchFile)) SearchSummary {
	var sum SearchSummary
	if m == nil || len(sources) == 0 || limit <= 0 {
		return sum
	}
	ctx, stop := context.WithCancel(parent)
	defer stop()

	// Workers read and scan files in parallel; the collector below puts their
	// results back in source order, so the output never depends on timing.
	jobs := make(chan int)
	results := make(chan scanResult, 64)
	workers := max(1, min(runtime.GOMAXPROCS(0), 8, len(sources)))
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				if ctx.Err() != nil {
					return
				}
				r := scanSource(m, &sources[i], limit)
				r.idx = i
				select {
				case results <- r:
				case <-ctx.Done():
					return
				}
			}
		}()
	}
	go func() {
		defer close(jobs)
		for i := range sources {
			select {
			case jobs <- i:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() { wg.Wait(); close(results) }()

	pending := map[int]scanResult{}
	next := 0
	var batch []SearchFile
	var last time.Time
	flush := func(force bool) {
		if len(batch) == 0 {
			return
		}
		if !force && !last.IsZero() && time.Since(last) < batchEvery {
			return
		}
		emit(batch)
		batch, last = nil, time.Now()
	}
	for r := range results {
		pending[r.idx] = r
		for {
			p, ok := pending[next]
			if !ok {
				break
			}
			delete(pending, next)
			next++
			if p.read {
				sum.Searched++
			}
			switch p.skip {
			case skipBinary:
				sum.Binary++
			case skipLarge:
				sum.Large++
			case skipInvalid:
				sum.Invalid++
			case skipUnreadable:
				sum.Unreadable++
			}
			if p.file == nil || sum.Truncated {
				continue
			}
			f := p.file
			if room := limit - sum.Matches; len(f.Hits) >= room {
				f.Hits = f.Hits[:room]
				sum.Truncated = true
				stop()
			}
			sum.Matches += len(f.Hits)
			sum.Files++
			batch = append(batch, *f)
		}
		flush(false)
		if sum.Truncated {
			break
		}
	}
	flush(true)
	// Let the workers finish (they stop at their next file once ctx is done).
	stop()
	for range results {
	}
	sum.Cancelled = !sum.Truncated && parent.Err() != nil
	return sum
}

// scanSource reads one source and finds its matches.
func scanSource(m *search.Matcher, src *SearchSource, limit int) scanResult {
	var data []byte
	var fi os.FileInfo
	if src.HasText {
		data = src.Text
	} else {
		var skip skipKind
		data, fi, skip = readForSearch(src.Path)
		if skip != skipNone {
			return scanResult{skip: skip, read: skip != skipUnreadable}
		}
	}
	if !utf8.Valid(data) {
		return scanResult{skip: skipInvalid, read: true}
	}
	tm := search.ScanText(m, data, limit)
	res := scanResult{read: true}
	if len(tm) == 0 {
		return res
	}
	f := &SearchFile{Source: *src, FromBuffer: src.HasText}
	f.Source.Text = nil
	if !src.HasText { // a buffer's text is not the file's: no stamp
		f.Stamp = store.Stamp{ModTime: fi.ModTime(), Size: int64(len(data)), Hash: sha256.Sum256(data)}
	}
	if src.Kind == SourceScratch {
		f.Title = pool.TitleOf(data)
	} else {
		f.Title = filepath.Base(src.Path)
	}
	f.Hits = make([]SearchHit, len(tm))
	for i, t := range tm {
		f.Hits[i] = makeHit(t)
	}
	res.file = f
	return res
}

// makeHit copies a match out of the file's text (a hit must not keep a whole
// 1 MiB file alive) and cuts a very long line down to a window.
func makeHit(t search.TextMatch) SearchHit {
	h := SearchHit{Line: t.Line, Start: t.Start, End: t.End}
	text := t.Text
	if len(text) > maxHitText {
		from := max(0, t.Start-hitContext)
		to := min(len(text), from+maxHitText)
		for from < len(text) && !utf8.RuneStart(text[from]) {
			from++
		}
		for to < len(text) && !utf8.RuneStart(text[to]) {
			to--
		}
		to = max(to, min(t.End, len(text))) // a match longer than the window stays whole
		h.Off, text = from, text[from:to]
	}
	h.Text = strings.Clone(text)
	return h
}

// readForSearch reads a file, refusing what is not searched.
func readForSearch(path string) ([]byte, os.FileInfo, skipKind) {
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, skipUnreadable
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		return nil, nil, skipUnreadable
	}
	if fi.Size() > maxSearchFile {
		return nil, nil, skipLarge
	}
	data, err := io.ReadAll(io.LimitReader(f, maxSearchFile+1))
	if err != nil {
		return nil, nil, skipUnreadable
	}
	if len(data) > maxSearchFile {
		return nil, nil, skipLarge
	}
	if bytes.IndexByte(data[:min(len(data), binarySniff)], 0) >= 0 {
		return nil, nil, skipBinary
	}
	return data, fi, skipNone
}

// --- listing the sources ---

// PoolSources lists the pool's scratches as sources: root first, then label
// folders, newest first (the pool's own order). Titles are not read here; the
// scan derives them from the text it reads anyway.
func PoolSources(p *pool.Pool) ([]SearchSource, error) {
	list, err := p.ListReuse(func(string, time.Time, int64) (string, bool) { return "", true })
	if err != nil {
		return nil, err
	}
	out := make([]SearchSource, 0, len(list))
	for _, s := range list {
		out = append(out, SearchSource{Kind: SourceScratch, Path: s.Path, ID: s.ID, Label: s.Label, Conflict: s.Conflict, Pinned: s.Pinned})
	}
	return out, nil
}

// FolderSources lists the files under folder as sources (see WalkFolder for
// what is skipped), leaving out anything inside the pool, which the scratch
// sources already cover.
func FolderSources(folder, poolRoot string) []SearchSource {
	files, _ := WalkFolder(folder, maxFolderSearch)
	skip, err := filepath.EvalSymlinks(poolRoot)
	if err != nil {
		skip = poolRoot
	}
	out := make([]SearchSource, 0, len(files))
	for _, f := range files {
		if inside(f.Path, skip) {
			continue
		}
		out = append(out, SearchSource{Kind: SourceFile, Path: f.Path, Rel: f.Rel})
	}
	return out
}

func inside(path, dir string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) && !filepath.IsAbs(rel)
}

// dirtyTexts snapshots the text of open tabs whose latest edits are not on
// disk yet, keyed by file path (scratches by their pool path). It runs on the
// UI goroutine; the search worker only reads the copies.
func (ws *Workspace) dirtyTexts() map[string][]byte {
	out := map[string][]byte{}
	for _, d := range ws.docs {
		if d.Buf.ReadOnly() {
			continue
		}
		switch {
		case d.Kind == File && d.Buf.Dirty():
			// The walk lists symlink-resolved paths, so key by the resolved one.
			path := d.Path
			if r, err := filepath.EvalSymlinks(path); err == nil {
				path = r
			}
			out[path] = d.Buf.Bytes()
		case d.Kind == Scratch && d.ID != "" && d.Buf.Version() != d.persisted:
			if s, err := ws.pool.Get(d.ID); err == nil {
				out[s.Path] = d.Buf.Bytes()
			}
		}
	}
	return out
}

// applyDirty marks the sources that have an unsaved tab with that tab's text.
func applyDirty(src []SearchSource, dirty map[string][]byte) {
	if len(dirty) == 0 {
		return
	}
	for i := range src {
		if t, ok := dirty[src[i].Path]; ok {
			src[i].Text, src[i].HasText = t, true
		}
	}
}

// StartSearch runs a search on a worker goroutine and delivers the results on
// the UI goroutine through Results(): onBatch gets each batch of files as it
// is found, onDone gets the summary last. Cancel ctx to stop it. onDone is
// still called (with Cancelled set) so the workspace's bookkeeping stays
// right, and batches that were already queued still arrive, so the callbacks
// must ignore a search that is no longer current (the UI uses a generation
// number).
//
// folder is only used for ScopeBoth and ScopeFolder.
func (ws *Workspace) StartSearch(ctx context.Context, m *search.Matcher, scope SearchScope, folder string,
	onBatch func([]SearchFile), onDone func(SearchSummary)) {
	dirty := ws.dirtyTexts() // taken here, on the UI goroutine
	p := ws.pool
	ctx, cancel := context.WithCancel(ctx)
	unhook := context.AfterFunc(ws.searches.base(), cancel) // quitting cancels it too
	ws.inflight++
	go func() {
		var sum SearchSummary
		emit := func(b []SearchFile) {
			if ctx.Err() == nil {
				ws.results <- func() { onBatch(b) }
			}
		}
		remaining := MaxSearchResults
		run := func(src []SearchSource) {
			applyDirty(src, dirty)
			s := searchFiles(ctx, m, src, remaining, emit)
			sum.add(s)
			remaining -= s.Matches
		}
		if scope != ScopeFolder {
			src, err := PoolSources(p)
			sum.Err = err
			run(src)
		}
		if scope != ScopePool && !sum.Truncated && ctx.Err() == nil {
			run(FolderSources(folder, p.Root()))
		}
		sum.Cancelled = ctx.Err() != nil
		unhook()
		cancel()
		ws.results <- func() {
			ws.inflight--
			onDone(sum)
		}
	}()
}

// searchLife lets Flush (quit) stop searches still running, so that waiting
// for background work never waits for a search.
type searchLife struct {
	ctx  context.Context
	stop context.CancelFunc
}

func (l *searchLife) base() context.Context {
	if l.ctx == nil {
		l.ctx, l.stop = context.WithCancel(context.Background())
	}
	return l.ctx
}

func (ws *Workspace) cancelSearches() {
	if ws.searches.stop != nil {
		ws.searches.stop()
		ws.searches = searchLife{} // searches started later (after a test's Flush) run normally
	}
}
