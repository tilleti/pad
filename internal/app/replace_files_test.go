package app

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/search"
)

// rfSearch searches the work folder and the pool for q and plans replacing it
// by repl.
func rfSearch(t *testing.T, ws *Workspace, folder, q, repl string, o search.Options) (*ReplacePlan, []SearchFile) {
	t.Helper()
	m := mustMatcher(t, q, o)
	var files []SearchFile
	ws.StartSearch(context.Background(), m, ScopeBoth, folder,
		func(b []SearchFile) { files = append(files, b...) }, func(SearchSummary) {})
	ws.Drain()
	return PlanReplaceFiles(m, files, repl), files
}

// rfApply runs ApplyReplace to the end.
func rfApply(t *testing.T, ws *Workspace, plan *ReplacePlan) ReplaceSummary {
	t.Helper()
	return rfApplyCtx(t, ws, context.Background(), plan)
}

func rfApplyCtx(t *testing.T, ws *Workspace, ctx context.Context, plan *ReplacePlan) ReplaceSummary {
	t.Helper()
	var sum ReplaceSummary
	done := false
	ws.ApplyReplace(ctx, plan, func(int, int) {}, func(s ReplaceSummary) { sum, done = s, true })
	ws.Drain()
	if !done {
		t.Fatal("apply did not finish")
	}
	return sum
}

func (p *ReplacePlan) file(t *testing.T, name string) *ReplaceFile {
	t.Helper()
	for i := range p.Files {
		if p.Files[i].Name() == name {
			return &p.Files[i]
		}
	}
	t.Fatalf("no file %q in plan", name)
	return nil
}

func result(t *testing.T, s ReplaceSummary, name string) ReplaceFileResult {
	t.Helper()
	for _, r := range s.Results {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no result for %q in %+v", name, s.Results)
	return ReplaceFileResult{}
}

func scratchPath(t *testing.T, ws *Workspace, d *Doc) string {
	t.Helper()
	s, err := ws.pool.Get(d.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s.Path
}

func TestPlanReplaceFromResults(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	e.writeFile("a.txt", "one foo two foo\nbar\nfoo end\n")
	e.writeFile("b.txt", "nothing\nfoo\n")
	plan, _ := rfSearch(t, ws, e.work, "foo", "quux", search.Options{})
	if len(plan.Files) != 2 {
		t.Fatalf("files %d", len(plan.Files))
	}
	a := plan.file(t, "a.txt")
	if len(a.Items) != 2 {
		t.Fatalf("items %+v", a.Items)
	}
	it := a.Items[0]
	if it.Before != "one foo two foo" || it.After != "one quux two quux" || !it.Ticked || len(it.Edits) != 2 {
		t.Errorf("item %+v", it)
	}
	if it.BeforeSpans[1] != (Span{12, 15}) || it.AfterSpans[0] != (Span{4, 8}) || it.AfterSpans[1] != (Span{13, 17}) {
		t.Errorf("spans before %v after %v", it.BeforeSpans, it.AfterSpans)
	}
	if m, f := plan.Totals(); m != 4 || f != 2 {
		t.Errorf("totals %d %d", m, f)
	}
	// A replacement equal to the match changes nothing and is left out.
	same, _ := rfSearch(t, ws, e.work, "foo", "foo", search.Options{})
	if len(same.Files) != 0 {
		t.Errorf("no-op plan has %d files", len(same.Files))
	}
	// Planning reads nothing and writes nothing.
	if got := readFile(t, filepath.Join(e.work, "a.txt")); got != "one foo two foo\nbar\nfoo end\n" {
		t.Errorf("planning changed the file: %q", got)
	}
}

func TestReplaceFilesAppliesOnlyTickedAndNothingOnCancel(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	a := e.writeFile("a.txt", "foo 1\nfoo 2\nfoo 3\n")
	b := e.writeFile("b.txt", "foo b\n")
	c := e.writeFile("c.txt", "foo c\n")
	plan, _ := rfSearch(t, ws, e.work, "foo", "X", search.Options{})
	// Cancelling is simply not applying: nothing was written.
	for _, p := range []string{a, b, c} {
		if strings.Contains(readFile(t, p), "X") {
			t.Fatalf("%s written before apply", p)
		}
	}
	plan.file(t, "a.txt").Items[1].Ticked = false // one line
	plan.file(t, "b.txt").ToggleAll()             // a whole file
	if m, f := plan.Totals(); m != 3 || f != 2 {
		t.Fatalf("totals %d %d", m, f)
	}
	sum := rfApply(t, ws, plan)
	if sum.Changed != 2 || sum.Replacements != 3 || sum.Failed != 0 {
		t.Fatalf("summary %+v", sum)
	}
	if got := readFile(t, a); got != "X 1\nfoo 2\nX 3\n" {
		t.Errorf("a: %q", got)
	}
	if got := readFile(t, b); got != "foo b\n" {
		t.Errorf("b was unticked: %q", got)
	}
	if got := readFile(t, c); got != "X c\n" {
		t.Errorf("c: %q", got)
	}
	if want := "Changed 2 files (3 replacements). Failed 0."; sum.Text() != want {
		t.Errorf("text %q", sum.Text())
	}
}

func TestReplaceFilesSkipsFilesChangedSinceTheSearch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	same := e.writeFile("same.txt", "foo abc\n")
	grow := e.writeFile("grow.txt", "foo\n")
	gone := e.writeFile("gone.txt", "foo\n")
	ok := e.writeFile("ok.txt", "foo\n")
	sc, _, _ := ws.Pool().Create(".txt", []byte("scratch foo\n"))
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})

	// Same size, different content, and a different mtime.
	if err := os.WriteFile(same, []byte("foo xyz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Second)
	if err := os.Chtimes(same, later, later); err != nil {
		t.Fatal(err)
	}
	// An edit that puts the old mtime back would escape an mtime check
	// alone; the content hash catches it.
	fi, _ := os.Stat(grow)
	if err := os.WriteFile(grow, []byte("foo!\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(grow, fi.ModTime(), fi.ModTime())
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	// A scratch edited behind our back.
	if err := os.WriteFile(sc.Path, []byte("scratch foo, edited\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	sum := rfApply(t, ws, plan)
	if sum.Changed != 1 || len(sum.Results) != 5 {
		t.Fatalf("summary %+v", sum)
	}
	for _, n := range []string{"same.txt", "grow.txt", "gone.txt", "scratch foo"} {
		if r := result(t, sum, n); r.Status != ReplaceSkipped || r.Skip != SkipChangedSince {
			t.Errorf("%s: %+v", n, r)
		}
	}
	if got := readFile(t, same); got != "foo xyz\n" {
		t.Errorf("same-size edit overwritten: %q", got)
	}
	if got := readFile(t, grow); got != "foo!\n" {
		t.Errorf("edited file overwritten: %q", got)
	}
	if got := readFile(t, sc.Path); got != "scratch foo, edited\n" {
		t.Errorf("scratch overwritten: %q", got)
	}
	if got := readFile(t, ok); got != "bar\n" {
		t.Errorf("unchanged file not replaced: %q", got)
	}
	// Skipping never makes conflict copies.
	if len(e.conflicts()) != 0 {
		t.Errorf("conflict copies: %v", e.conflicts())
	}
	txt := sum.Text()
	for _, want := range []string{"Changed 1 file (1 replacement).", "Skipped 4 changed since the search:", "same.txt", "Failed 0."} {
		if !strings.Contains(txt, want) {
			t.Errorf("summary text %q lacks %q", txt, want)
		}
	}
}

func TestReplaceFilesWritesClosedScratchThroughThePool(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	sc, _, _ := ws.Pool().CreateIn("proj", ".md", []byte("title\nfoo here\n"))
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	sum := rfApply(t, ws, plan)
	if sum.Changed != 1 {
		t.Fatalf("%+v", sum)
	}
	if got := readFile(t, sc.Path); got != "title\nbar here\n" {
		t.Errorf("scratch %q", got)
	}
}

func TestReplaceFilesEditsOpenTabsAsOneUndoStep(t *testing.T) {
	e := newManualEnv(t)
	ws := e.start()
	path := e.writeFile("a.txt", "foo 1\nfoo 2\nfoo 3\n")
	d, err := ws.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// An unsaved edit: the search reads the tab's text, not the file.
	d.Buf.Insert(buffer.Pos{Line: 3, Col: 0}, "foo 4")
	sc := ws.NewScratch()
	sc.Buf.Insert(buffer.Pos{}, "first foo\nsecond foo")
	e.step(ws, time.Second) // the scratch gets its file
	plan, files := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	var fromBuf int
	for _, f := range files {
		if f.FromBuffer {
			fromBuf++
		}
	}
	if fromBuf != 1 {
		t.Fatalf("FromBuffer results: %d", fromBuf)
	}
	diskBefore := readFile(t, path)
	sum := rfApply(t, ws, plan)
	if sum.Changed != 2 || sum.Replacements != 6 {
		t.Fatalf("summary %+v", sum)
	}
	if r := result(t, sum, "a.txt"); !r.InTab {
		t.Errorf("a.txt not edited in its tab: %+v", r)
	}
	if got := text(d); got != "bar 1\nbar 2\nbar 3\nbar 4" {
		t.Errorf("tab text %q", got)
	}
	if got := readFile(t, path); got != diskBefore {
		t.Errorf("real file written before Ctrl+S: %q", got)
	}
	if got := text(sc); got != "first bar\nsecond bar" {
		t.Errorf("scratch tab %q", got)
	}
	// One undo step per tab.
	d.Buf.Undo()
	if got := text(d); got != "foo 1\nfoo 2\nfoo 3\nfoo 4" {
		t.Errorf("after one undo: %q", got)
	}
	d.Buf.Redo()
	// The normal rules take over: the scratch autosaves, the file saves on Ctrl+S.
	e.step(ws, 2*time.Second)
	if got := readFile(t, scratchPath(t, ws, sc)); got != "first bar\nsecond bar" {
		t.Errorf("scratch autosave %q", got)
	}
	ws.Save(d)
	ws.Settle()
	if got := readFile(t, path); got != "bar 1\nbar 2\nbar 3\nbar 4" {
		t.Errorf("saved file %q", got)
	}
}

func TestReplaceFilesReplansAgainstChangedTab(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	path := e.writeFile("a.txt", "head\nfoo 1\nfoo 2\ntail\n")
	d, _ := ws.OpenFile(path)
	d.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "x")
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})

	// An edit after the matches leaves them where they were: still applied.
	d.Buf.Insert(buffer.Pos{Line: 3, Col: 0}, "later ")
	if r := result(t, rfApply(t, ws, plan), "a.txt"); r.Status != ReplaceChanged {
		t.Fatalf("tail edit: %+v", r)
	}
	if got := text(d); got != "xhead\nbar 1\nbar 2\nlater tail\n" {
		t.Fatalf("tab %q", got)
	}

	// A new line above shifts them: skipped, buffer untouched.
	d2, _ := ws.OpenFile(e.writeFile("b.txt", "foo 1\nfoo 2\n"))
	d2.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "x")
	plan2, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	d2.Buf.Insert(buffer.Pos{Line: 0, Col: 0}, "new line\n")
	sum := rfApply(t, ws, plan2)
	if r := result(t, sum, "b.txt"); r.Status != ReplaceSkipped || r.Skip != SkipChangedSince {
		t.Fatalf("shifted: %+v", r)
	}
	if got := text(d2); got != "new line\nxfoo 1\nfoo 2\n" {
		t.Errorf("tab changed: %q", got)
	}
	// A line edited in place (match kept, rest of the line changed) is
	// skipped too, not silently replaced.
	d3, _ := ws.OpenFile(e.writeFile("c.txt", "foo 1\n"))
	d3.Buf.Insert(buffer.Pos{Line: 1, Col: 0}, "y")
	plan3, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	d3.Buf.Insert(buffer.Pos{Line: 0, Col: 5}, " edited")
	if r := result(t, rfApply(t, ws, plan3), "c.txt"); r.Status != ReplaceSkipped {
		t.Fatalf("edited line: %+v", r)
	}
}

func TestReplaceFilesSkipsCleanTabWhoseFileChanged(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	path := e.writeFile("a.txt", "foo abc\n")
	d, _ := ws.OpenFile(path) // clean: the search reads the disk
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	if err := os.WriteFile(path, []byte("foo xyz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(3 * time.Second)
	_ = os.Chtimes(path, later, later)
	if r := result(t, rfApply(t, ws, plan), "a.txt"); r.Status != ReplaceSkipped || r.Skip != SkipChangedSince {
		t.Fatalf("%+v", r)
	}
	if got := text(d); got != "foo abc\n" {
		t.Errorf("tab %q", got)
	}
}

func TestReplaceFilesKeepsLineEndingsAndModes(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	crlf := e.writeFile("crlf.txt", "foo a\r\nfoo b\r\n")
	mixed := e.writeFile("mixed.txt", "foo a\r\nfoo b\nfoo c\r")
	nofinal := e.writeFile("nofinal.txt", "x\r\nfoo")
	exe := e.writeFile("run.sh", "foo\n")
	if runtime.GOOS != "windows" {
		if err := os.Chmod(exe, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	sum := rfApply(t, ws, plan)
	if sum.Changed != 4 {
		t.Fatalf("%+v", sum)
	}
	for path, want := range map[string]string{
		crlf:    "bar a\r\nbar b\r\n",
		mixed:   "bar a\r\nbar b\nbar c\r",
		nofinal: "x\r\nbar",
		exe:     "bar\n",
	} {
		if got := readFile(t, path); got != want {
			t.Errorf("%s: %q, want %q", filepath.Base(path), got, want)
		}
	}
	if runtime.GOOS != "windows" {
		if fi, _ := os.Stat(exe); fi.Mode().Perm() != 0o755 {
			t.Errorf("mode %v", fi.Mode())
		}
	}
}

func TestReplaceFilesRegexGroups(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	p := e.writeFile("a.txt", "id: 42, id: 7\nnamed=foo\n")
	plan, _ := rfSearch(t, ws, e.work, `id: (\d+)`, "n${1}", search.Options{Regex: true})
	if got := plan.Files[0].Items[0].After; got != "n42, n7" {
		t.Errorf("preview %q", got)
	}
	rfApply(t, ws, plan)
	if got := readFile(t, p); got != "n42, n7\nnamed=foo\n" {
		t.Errorf("file %q", got)
	}
	plan, _ = rfSearch(t, ws, e.work, `(?P<k>named)=(\w+)`, "$2=${k}", search.Options{Regex: true})
	rfApply(t, ws, plan)
	if got := readFile(t, p); got != "n42, n7\nfoo=named\n" {
		t.Errorf("named groups %q", got)
	}
}

func TestReplaceFilesSkipsReadOnlyAndConflictCopies(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	sc, _, _ := ws.Pool().Create(".txt", []byte("foo\n"))
	cc := strings.TrimSuffix(sc.Path, ".txt") + ".conflict-20260101-000000.txt"
	if err := os.WriteFile(cc, []byte("foo conflicted\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A read-only tab (invalid UTF-8); the search would not list such a file,
	// so its result is built by hand.
	bad := e.writeFile("bad.txt", "foo \xff\n")
	d, err := ws.OpenFile(bad)
	if err != nil || !d.Buf.ReadOnly() {
		t.Fatalf("open: %v", err)
	}
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	m := mustMatcher(t, "foo", search.Options{})
	hand := PlanReplaceFiles(m, []SearchFile{{
		Source: SearchSource{Kind: SourceFile, Path: bad, Rel: "bad.txt"}, Title: "bad.txt",
		Hits: []SearchHit{{Line: 0, Start: 0, End: 3, Text: "foo \xff"}},
	}}, "bar")
	plan.Files = append(plan.Files, hand.Files...)

	sum := rfApply(t, ws, plan)
	if r := result(t, sum, "bad.txt"); r.Skip != SkipReadOnly {
		t.Errorf("read-only: %+v", r)
	}
	var sawConflict bool
	for _, r := range sum.Results {
		if r.Skip == SkipConflictCopy {
			sawConflict = true
		}
	}
	if !sawConflict {
		t.Errorf("conflict copy not skipped: %+v", sum.Results)
	}
	if got := readFile(t, cc); got != "foo conflicted\n" {
		t.Errorf("conflict copy changed: %q", got)
	}
	if got := readFile(t, sc.Path); got != "bar\n" {
		t.Errorf("scratch %q", got)
	}
	if got := readFile(t, bad); got != "foo \xff\n" {
		t.Errorf("read-only file changed: %q", got)
	}
	if !strings.Contains(sum.Text(), "Also skipped 2 (conflict copy; read-only (not valid UTF-8))") {
		t.Errorf("text %q", sum.Text())
	}
}

func TestReplaceFilesLongLineWindow(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	long := strings.Repeat("a", 5000) + " foo " + strings.Repeat("b", 5000)
	p := e.writeFile("long.txt", long+"\n")
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	if it := plan.Files[0].Items[0]; !it.Cut || !strings.Contains(it.After, "bar") {
		t.Errorf("window item %+v", it)
	}
	rfApply(t, ws, plan)
	if got := readFile(t, p); got != strings.Replace(long, "foo", "bar", 1)+"\n" {
		t.Errorf("long line not replaced")
	}
}

func TestReplaceFilesStopsBeforeTheNextFile(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	var paths []string
	for _, n := range []string{"a", "b", "c"} {
		paths = append(paths, e.writeFile(n+".txt", "foo\n"))
	}
	plan, _ := rfSearch(t, ws, e.work, "foo", "bar", search.Options{})
	ctx, cancel := context.WithCancel(context.Background())
	cancel() // stopped before the first file: nothing is touched
	sum := rfApplyCtx(t, ws, ctx, plan)
	if !sum.Stopped || sum.NotRun != 3 || sum.Changed != 0 {
		t.Fatalf("%+v", sum)
	}
	for _, p := range paths {
		if readFile(t, p) != "foo\n" {
			t.Errorf("%s changed", p)
		}
	}
	if !strings.Contains(sum.Text(), "Stopped: 3 files not processed.") {
		t.Errorf("text %q", sum.Text())
	}
}

func TestApplyEditsRaw(t *testing.T) {
	edits := []search.Edit{{Line: 0, Start: 0, End: 1, New: "XX"}, {Line: 2, Start: 1, End: 2, New: ""}}
	if got := string(applyEditsRaw([]byte("a\r\nb\nxyz"), edits)); got != "XX\r\nb\nxz" {
		t.Errorf("%q", got)
	}
	// An edit that does not fit its line is ignored.
	if got := string(applyEditsRaw([]byte("ab\r\n"), []search.Edit{{Line: 0, Start: 1, End: 3, New: "Q"}})); got != "ab\r\n" {
		t.Errorf("%q", got)
	}
}
