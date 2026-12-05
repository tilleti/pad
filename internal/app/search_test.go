package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/search"
)

func mustMatcher(t testing.TB, q string, o search.Options) *search.Matcher {
	t.Helper()
	m, err := search.Compile(q, o)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// collect runs a search to the end and returns every file in arrival order.
func collect(t *testing.T, ws *Workspace, q string, scope SearchScope, folder string) ([]SearchFile, SearchSummary) {
	t.Helper()
	var files []SearchFile
	var sum SearchSummary
	done := false
	ws.StartSearch(context.Background(), mustMatcher(t, q, search.Options{}), scope, folder,
		func(b []SearchFile) { files = append(files, b...) },
		func(s SearchSummary) { sum, done = s, true })
	ws.Drain()
	if !done {
		t.Fatal("search did not finish")
	}
	return files, sum
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func sRels(files []SearchFile) []string {
	var out []string
	for _, f := range files {
		if f.Source.Kind == SourceFile {
			out = append(out, f.Source.Rel)
		} else {
			out = append(out, f.Title)
		}
	}
	return out
}

func TestSearchPoolLabelsTrashAndConflicts(t *testing.T) {
	ws, dirs := startWS(t)
	p := ws.Pool()
	a, _, _ := p.Create(".txt", []byte("alpha needle\nsecond"))
	if _, _, err := p.CreateIn("work", ".md", []byte("beta\nthe Needle here\nand needle again needle")); err != nil {
		t.Fatal(err)
	}
	c, _, _ := p.Create(".txt", []byte("gamma has no match"))
	_ = c
	// A conflict copy of a scratch is searched and marked.
	write(t, strings.TrimSuffix(a.Path, ".txt")+".conflict-20260101T000000.txt", "conflicted needle")
	// The trash is not searched.
	write(t, filepath.Join(dirs.Pool, "trash", "x.txt"), "needle in the trash")

	files, sum := collect(t, ws, "needle", ScopePool, "")
	if sum.Matches != 5 || sum.Files != 3 || sum.Truncated {
		t.Fatalf("summary %+v", sum)
	}
	var conflicts, labelled int
	for _, f := range files {
		if f.Source.Conflict {
			conflicts++
		}
		if f.Source.Label == "work" {
			labelled++
			if f.Title != "beta" || len(f.Hits) != 3 {
				t.Errorf("labelled file %q with %d hits", f.Title, len(f.Hits))
			}
			h := f.Hits[0]
			if h.Line != 1 || h.Text != "the Needle here" || h.Text[h.Start:h.End] != "Needle" {
				t.Errorf("first hit %+v", h)
			}
		}
		if f.Stamp.IsZero() || f.FromBuffer {
			t.Errorf("%s: stamp %v fromBuffer %v", f.Title, f.Stamp, f.FromBuffer)
		}
		if strings.Contains(f.Source.Path, "trash") {
			t.Error("searched the trash")
		}
	}
	if conflicts != 1 || labelled != 1 {
		t.Errorf("conflicts %d labelled %d", conflicts, labelled)
	}
}

func TestSearchFolderSkipsBinaryLargeInvalidHiddenAndBuildDirs(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "find me\n")
	write(t, filepath.Join(dir, "sub", "b.go"), "x\nfind me too\n")
	write(t, filepath.Join(dir, "bin.dat"), "find\x00me")                        // NUL: binary
	write(t, filepath.Join(dir, "big.txt"), strings.Repeat("find me\n", 200000)) // > 1 MiB
	write(t, filepath.Join(dir, "bad.txt"), "find me \xff\xfe")                  // invalid UTF-8
	write(t, filepath.Join(dir, ".hidden", "h.txt"), "find me")
	write(t, filepath.Join(dir, "node_modules", "n.txt"), "find me")
	write(t, filepath.Join(dir, "build", "o.txt"), "find me")
	files, sum := collect(t, ws, "find me", ScopeFolder, dir)
	if got, want := strings.Join(sRels(files), " "), "a.txt sub/b.go"; got != want {
		t.Errorf("files %q, want %q", got, want)
	}
	if sum.Matches != 2 || sum.Files != 2 {
		t.Errorf("summary %+v", sum)
	}
}

func TestSearchBinarySniffIsFirst8KiB(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "bin.dat"), "find\x00me")
	write(t, filepath.Join(dir, "late.dat"), strings.Repeat("a", 9000)+"\x00 find")
	files, sum := collect(t, ws, "find", ScopeFolder, dir)
	if got := strings.Join(sRels(files), " "); got != "late.dat" {
		t.Errorf("files %q", got)
	}
	if sum.Binary != 1 {
		t.Errorf("binary skipped = %d, want 1", sum.Binary)
	}
}

func TestSearchCountsSkips(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "bad.txt"), "find \xff\xfe")
	write(t, filepath.Join(dir, "ok.txt"), "find")
	// The walk lists only files up to 1 MiB, so a large file the walk saw is
	// simulated with explicit sources.
	big := filepath.Join(dir, "big.txt")
	write(t, big, strings.Repeat("find\n", 300000))
	src := []SearchSource{
		{Kind: SourceFile, Path: filepath.Join(dir, "bad.txt"), Rel: "bad.txt"},
		{Kind: SourceFile, Path: big, Rel: "big.txt"},
		{Kind: SourceFile, Path: filepath.Join(dir, "gone.txt"), Rel: "gone.txt"},
		{Kind: SourceFile, Path: filepath.Join(dir, "ok.txt"), Rel: "ok.txt"},
	}
	var got []SearchFile
	sum := SearchFiles(context.Background(), mustMatcher(t, "find", search.Options{}), src, func(b []SearchFile) { got = append(got, b...) })
	if sum.Invalid != 1 || sum.Large != 1 || sum.Unreadable != 1 || sum.Files != 1 || len(got) != 1 || got[0].Source.Rel != "ok.txt" {
		t.Errorf("summary %+v files %v", sum, sRels(got))
	}
}

func TestSearchOrderIsPoolThenFolderInSourceOrder(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	for i := 0; i < 60; i++ {
		write(t, filepath.Join(dir, fmt.Sprintf("d%02d", i%7), fmt.Sprintf("f%03d.txt", i)), "x\nneedle\n")
	}
	for i := 0; i < 20; i++ {
		ws.Pool().Create(".txt", []byte(fmt.Sprintf("scratch %02d\nneedle", i)))
	}
	files, sum := collect(t, ws, "needle", ScopeBoth, dir)
	if sum.Files != 80 {
		t.Fatalf("files = %d", sum.Files)
	}
	for i, f := range files {
		if (i < 20) != (f.Source.Kind == SourceScratch) {
			t.Fatalf("file %d (%s) is out of order: pool must come first", i, f.Source.Path)
		}
	}
	// Scratches: pool order (newest ID first); folder: path order.
	pl, _ := PoolSources(ws.Pool())
	for i := 0; i < 20; i++ {
		if files[i].Source.Path != pl[i].Path {
			t.Fatalf("scratch %d out of order", i)
		}
	}
	for i := 21; i < 80; i++ {
		if files[i-1].Source.Path >= files[i].Source.Path && files[i-1].Source.Kind == SourceFile {
			t.Fatalf("folder files not in path order: %s then %s", files[i-1].Source.Path, files[i].Source.Path)
		}
	}
}

func TestSearchDirtyBufferTextWinsOverDisk(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "f.txt")
	write(t, path, "disk text only\n")
	d, err := ws.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	d.Buf.Type("buffer-only-word ") // unsaved: the file on disk does not have it
	s := ws.NewScratch()
	s.Buf.Type("scratch-buffer-word")
	ws.Observe() // note the edit; the autosave itself waits for the pause
	if !d.Unsaved() {
		t.Fatal("file doc should be unsaved")
	}

	files, _ := collect(t, ws, "buffer-only-word", ScopeFolder, dir)
	if len(files) != 1 || !files[0].FromBuffer || !files[0].Stamp.IsZero() || files[0].Hits[0].Text != "buffer-only-word disk text only" {
		t.Fatalf("unsaved text not searched: %+v", files)
	}
	// Text that is on disk but was deleted in the buffer is not found.
	d.Buf.Delete(d.Buf.Cursor().Pos, d.Buf.DocEndPos())
	if files, _ := collect(t, ws, "disk text", ScopeFolder, dir); len(files) != 0 {
		t.Errorf("disk text found although the buffer no longer has it: %+v", files)
	}
	// A scratch tab whose last edit is not saved yet.
	ws.Flush() // the new scratch gets its file
	s.Buf.Type(" tail-word")
	files, _ = collect(t, ws, "tail-word", ScopePool, "")
	if len(files) != 1 || !files[0].FromBuffer {
		t.Errorf("unsaved scratch text not searched: %+v", files)
	}
}

func TestSearchCancel(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	for i := 0; i < 3000; i++ {
		write(t, filepath.Join(dir, fmt.Sprintf("d%02d", i%30), fmt.Sprintf("f%04d.txt", i)), strings.Repeat("needle\n", 20))
	}
	ctx, cancel := context.WithCancel(context.Background())
	var sum SearchSummary
	batches := 0
	ws.StartSearch(ctx, mustMatcher(t, "needle", search.Options{}), ScopeFolder, dir,
		func([]SearchFile) {
			batches++
			cancel()
		},
		func(s SearchSummary) { sum = s })
	ws.Drain() // returns: a cancelled search still reports done
	if !sum.Cancelled {
		t.Errorf("summary %+v, want Cancelled", sum)
	}
	if sum.Files >= 3000 {
		t.Errorf("searched everything (%d files) although cancelled", sum.Files)
	}
}

func TestSearchCancelledBeforeStartDoesNothing(t *testing.T) {
	ws, _ := startWS(t)
	ws.Pool().Create(".txt", []byte("needle"))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var files []SearchFile
	var sum SearchSummary
	ws.StartSearch(ctx, mustMatcher(t, "needle", search.Options{}), ScopePool, "",
		func(b []SearchFile) { files = append(files, b...) }, func(s SearchSummary) { sum = s })
	ws.Drain()
	if len(files) != 0 || !sum.Cancelled {
		t.Errorf("files %d summary %+v", len(files), sum)
	}
}

func TestSearchTruncatesAtLimit(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	for i := 0; i < 30; i++ { // 30 files x 100 matches = 3000 > 2000
		write(t, filepath.Join(dir, fmt.Sprintf("f%02d.txt", i)), strings.Repeat("needle\n", 100))
	}
	files, sum := collect(t, ws, "needle", ScopeFolder, dir)
	if !sum.Truncated || sum.Matches != MaxSearchResults {
		t.Fatalf("summary %+v", sum)
	}
	n := 0
	for _, f := range files {
		n += len(f.Hits)
	}
	if n != MaxSearchResults {
		t.Errorf("hits delivered = %d", n)
	}
	if len(files) != 20 || files[19].Source.Rel != "f19.txt" {
		t.Errorf("%d files, last %v", len(files), sRels(files[len(files)-1:]))
	}
}

func TestSearchTruncationSpansPoolAndFolder(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "f.txt"), strings.Repeat("needle\n", 50))
	ws.Pool().Create(".txt", []byte(strings.Repeat("needle\n", 1999)))
	files, sum := collect(t, ws, "needle", ScopeBoth, dir)
	if !sum.Truncated || sum.Matches != MaxSearchResults || len(files) != 2 || len(files[1].Hits) != 1 {
		t.Errorf("summary %+v, %d files", sum, len(files))
	}
}

func TestSearchPoolInsideFolderIsNotSearchedTwice(t *testing.T) {
	ws, dirs := startWS(t)
	ws.Pool().Create(".txt", []byte("needle"))
	// The search folder is the directory that contains the pool.
	files, sum := collect(t, ws, "needle", ScopeBoth, filepath.Dir(dirs.Pool))
	if sum.Files != 1 || files[0].Source.Kind != SourceScratch {
		t.Errorf("summary %+v files %v", sum, sRels(files))
	}
}

func TestSearchHitDataForReplace(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "r.txt")
	write(t, path, "one\r\nfoo bar foo\r\nthree")
	files, _ := collect(t, ws, "foo", ScopeFolder, dir)
	if len(files) != 1 || len(files[0].Hits) != 2 {
		t.Fatalf("%+v", files)
	}
	f := files[0]
	if f.Source.Path != mustReal(t, path) || f.Stamp.Size != int64(len("one\r\nfoo bar foo\r\nthree")) || f.Stamp.Hash == ([32]byte{}) {
		t.Errorf("file data %+v", f)
	}
	h := f.Hits[1]
	if h.Line != 1 || h.Start != 8 || h.End != 11 || h.Text != "foo bar foo" || h.Off != 0 {
		t.Errorf("hit %+v", h)
	}
}

func mustReal(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSearchLongLineIsWindowed(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	long := strings.Repeat("é", 4000) + "NEEDLE" + strings.Repeat("ü", 4000)
	write(t, filepath.Join(dir, "min.txt"), long)
	files, _ := collect(t, ws, "needle", ScopeFolder, dir)
	if len(files) != 1 {
		t.Fatal("no hit")
	}
	h := files[0].Hits[0]
	if len(h.Text) > maxHitText+8 || h.Start != 8000 || h.Text[h.Start-h.Off:h.End-h.Off] != "NEEDLE" {
		t.Errorf("hit off=%d len=%d start=%d", h.Off, len(h.Text), h.Start)
	}
}

func TestSearchRegexAndOptions(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	write(t, filepath.Join(dir, "a.txt"), "Foo foo FOO food\n")
	run := func(q string, o search.Options) int {
		var n int
		ws.StartSearch(context.Background(), mustMatcher(t, q, o), ScopeFolder, dir,
			func(b []SearchFile) {
				for _, f := range b {
					n += len(f.Hits)
				}
			}, func(SearchSummary) {})
		ws.Drain()
		return n
	}
	if n := run("foo", search.Options{}); n != 4 {
		t.Errorf("smart case lower: %d", n)
	}
	if n := run("foo", search.Options{Case: search.Sensitive}); n != 2 {
		t.Errorf("case: %d", n)
	}
	if n := run("foo", search.Options{WholeWord: true}); n != 3 {
		t.Errorf("whole word: %d", n)
	}
	if n := run(`fo+\b`, search.Options{Regex: true}); n != 3 {
		t.Errorf("regex: %d", n)
	}
}

func TestFlushCancelsRunningSearch(t *testing.T) {
	ws, _ := startWS(t)
	dir := t.TempDir()
	for i := 0; i < 2000; i++ {
		write(t, filepath.Join(dir, fmt.Sprintf("d%d", i%20), fmt.Sprintf("f%04d.txt", i)), "needle\n")
	}
	ws.StartSearch(context.Background(), mustMatcher(t, "needle", search.Options{}), ScopeFolder, dir,
		func([]SearchFile) {}, func(SearchSummary) {})
	start := time.Now()
	ws.Flush() // must not wait for the whole search
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("flush took %v", d)
	}
}
