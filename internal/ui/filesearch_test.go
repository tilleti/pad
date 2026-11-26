package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// fsEnv is an App with a pool of three scratches and a search folder holding
// two files (one of them with two matches), all containing "needle".
func fsEnv(t *testing.T) *appEnv {
	t.Helper()
	e := anyEnv(t)
	p := e.ws.Pool()
	p.Create(".txt", []byte("first scratch\nhas a needle here\nnothing"))
	p.CreateIn("work", ".txt", []byte("work notes\nNeedle in a label folder"))
	p.Create(".txt", []byte("third\nno match at all"))
	proj := filepath.Join(e.root, "proj")
	fswrite(t, filepath.Join(proj, "a.go"), "package a\n\n\tneedle := 1\n")
	fswrite(t, filepath.Join(proj, "sub", "b.txt"), "needle one, needle two\nlast\n")
	fswrite(t, filepath.Join(proj, "bin.dat"), "needle\x00binary")
	e.a.cwd = proj
	return e
}

func fswrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// search opens the overlay from the command and runs query.
func (e *appEnv) search(query string) {
	e.t.Helper()
	e.command("search.files")
	e.typ(query + "\n")
}

func (e *appEnv) rowIndex(sub string) int {
	for i, l := range e.rows() {
		if strings.Contains(l, sub) {
			return i
		}
	}
	return -1
}

func (e *appEnv) mustHave(subs ...string) {
	e.t.Helper()
	for _, s := range subs {
		if !e.screenHas(s) {
			e.t.Errorf("screen lacks %q:\n%s", s, strings.Join(e.rows(), "\n"))
		}
	}
}

func TestFileSearchViaPaletteGroupsResultsByFile(t *testing.T) {
	e := fsEnv(t)
	// Reachable from the palette by name (invariant 6).
	e.send(ctrlP())
	e.typ(">in pool and f")
	e.send(api.KeyEvent{Key: api.KeyEnter})
	if e.a.fsrch == nil {
		t.Fatal("overlay not open")
	}
	e.typ("needle\n")
	e.mustHave("Find in files:", "needle", "Scope: pool + folder", "5 matches in 4 files")
	// Grouped: a header row per file, then the lines.
	rows := e.rows()
	iFirst := e.rowIndex("first scratch")
	iWork := e.rowIndex("work notes  #work")
	iA := e.rowIndex("a.go")
	iB := e.rowIndex("sub/b.txt")
	if iFirst < 0 || iWork < 0 || iA < 0 || iB < 0 {
		t.Fatalf("headers missing:\n%s", strings.Join(rows, "\n"))
	}
	if !(iFirst < iWork || iWork < iFirst) || iA >= iB || max(iFirst, iWork) >= iA {
		t.Errorf("order: pool before folder, folder in path order:\n%s", strings.Join(rows, "\n"))
	}
	if !strings.Contains(rows[iFirst+1], "has a needle here") || !strings.Contains(rows[iFirst+1], "  2 ") {
		t.Errorf("line row %q", rows[iFirst+1])
	}
	if !strings.Contains(rows[iA+1], "needle := 1") || strings.Contains(rows[iA+1], "\t") {
		t.Errorf("indentation not trimmed: %q", rows[iA+1])
	}
	if e.screenHas("bin.dat") {
		t.Error("binary file listed")
	}
	// One row per matching line: b.txt's two matches share a row, both highlighted.
	row := rows[iB+1]
	if strings.Count(row, "needle") != 2 {
		t.Fatalf("row %q", row)
	}
	n := 0
	for x := 0; x < len([]rune(row)); x++ {
		if st := e.sc.StyleAt(x, iB+1); st == api.StyleMatch || st == api.StyleMatchCurrent {
			n++
		}
	}
	if n != 12 {
		t.Errorf("%d highlighted cells in %q, want 12", n, row)
	}
}

func TestFileSearchNavigationAndOpenAtLine(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	if e.a.fsrch.sel < 0 || e.a.fsrch.rows[e.a.fsrch.sel].hit < 0 {
		t.Fatal("first line row not selected")
	}
	down := func() { e.send(api.KeyEvent{Key: api.KeyDown}) }
	// Four line rows then no more: Down never lands on a header.
	seen := map[string]bool{}
	for i := 0; i < 8; i++ {
		down()
		r := e.a.fsrch.rows[e.a.fsrch.sel]
		if r.hit < 0 {
			t.Fatal("selection on a header")
		}
		seen[e.a.fsrch.files[r.file].Title] = true
	}
	if len(seen) < 3 {
		t.Errorf("only reached %v", seen)
	}
	e.send(api.KeyEvent{Key: api.KeyPgUp})
	if e.a.fsrch.sel != e.a.fsrch.firstLine(0, 1) {
		t.Errorf("PgUp did not reach the top: sel %d", e.a.fsrch.sel)
	}

	// Enter on the first folder result opens the file with the match selected.
	e.send(api.KeyEvent{Key: api.KeyUp}) // stays on the first row
	for e.a.fsrch.files[e.a.fsrch.rows[e.a.fsrch.sel].file].Source.Rel != "a.go" {
		down()
	}
	e.send(api.KeyEvent{Key: api.KeyEnter}) // Down already moved focus to the list
	if e.a.fsrch != nil {
		t.Fatal("overlay still open after Enter on a result")
	}
	d := e.ws.ActiveDoc()
	if d.Kind != app.File || filepath.Base(d.Path) != "a.go" {
		t.Fatalf("active %v %q", d.Kind, d.Path)
	}
	c := d.Buf.Cursor()
	from, to, ok := c.Selection()
	if !ok || from != (buffer.Pos{Line: 2, Col: 1}) || d.Buf.Text(from, to) != "needle" {
		t.Errorf("cursor %+v selection %q", c, d.Buf.Text(from, to))
	}
	e.mustHave("a.go")
}

func TestFileSearchEnterOpensScratchAtMatch(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	for e.a.fsrch.files[e.a.fsrch.rows[e.a.fsrch.sel].file].Title != "work notes" {
		e.send(api.KeyEvent{Key: api.KeyDown})
	}
	e.send(api.KeyEvent{Key: api.KeyDown}, api.KeyEvent{Key: api.KeyUp}) // moves focus to the list
	e.send(api.KeyEvent{Key: api.KeyEnter})
	d := e.ws.ActiveDoc()
	if d.Kind != app.Scratch || d.Label != "work" {
		t.Fatalf("opened %v label %q", d.Kind, d.Label)
	}
	from, to, ok := d.Buf.Cursor().Selection()
	if !ok || d.Buf.Text(from, to) != "Needle" || from.Line != 1 {
		t.Errorf("selection %q at %v", d.Buf.Text(from, to), from)
	}
}

func TestFileSearchScopeToggle(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	e.send(altKey("s"))
	e.mustHave("Scope: pool (Alt+S)", "2 matches in 2 files")
	if e.screenHas("a.go") {
		t.Error("folder file in pool scope")
	}
	e.send(altKey("s"))
	e.mustHave("Scope: folder (Alt+S)", "3 matches in 2 files", "a.go")
	if e.screenHas("first scratch") {
		t.Error("scratch in folder scope")
	}
	e.send(altKey("s"))
	e.mustHave("Scope: pool + folder", "5 matches in 4 files")
}

func TestFileSearchOptionToggles(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	e.mustHave("5 matches")
	e.send(altKey("c")) // case sensitive: "Needle" no longer matches
	e.mustHave("4 matches in 3 files")
	e.send(altKey("c"))
	e.send(altKey("r")) // regex: "needle" still the same
	e.typ("")           // no change
	e.mustHave("5 matches")
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "x", Mods: api.ModCtrl}) // ignored, no crash
	// A regex that does not compile shows its error instead of results.
	e.typ("(")
	e.send(api.KeyEvent{Key: api.KeyEnter})
	e.mustHave("invalid regex")
	e.send(altKey("r")) // regex off again: "needle(" matches nothing
	e.send(api.KeyEvent{Key: api.KeyEnter})
	e.mustHave("No matches")
	e.send(altKey("w"))
	if !e.a.fsrch.opts.WholeWord {
		t.Error("Alt+W did not toggle whole word")
	}
}

func TestFileSearchPrefillsFromFindBarAndSelection(t *testing.T) {
	e := fsEnv(t)
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "f", Mods: api.ModCtrl})
	e.typ("needle")
	e.send(altKey("c"), api.KeyEvent{Key: api.KeyEsc})
	e.command("search.files")
	if got := string(e.a.fsrch.q.text); got != "needle" {
		t.Errorf("query = %q", got)
	}
	if e.a.fsrch.opts.Case != 1 { // search.Sensitive
		t.Errorf("options %+v", e.a.fsrch.opts)
	}
	e.send(api.KeyEvent{Key: api.KeyEsc})
	// A selection inside one line wins.
	e.typ("hello world")
	e.ws.ActiveDoc().Buf.SelectAll(e.ws.ActiveDoc().Buf.Cursor())
	b := e.ws.ActiveDoc().Buf
	b.SetCursor(b.SelectAll(b.Cursor()))
	e.command("search.files")
	if got := string(e.a.fsrch.q.text); got != "hello world" {
		t.Errorf("query from selection = %q", got)
	}
	// Typing replaces the prefilled (selected) text.
	e.typ("zz")
	if got := string(e.a.fsrch.q.text); got != "zz" {
		t.Errorf("query after typing = %q", got)
	}
}

func TestFileSearchEscClosesAndShowLastResultsRestores(t *testing.T) {
	e := fsEnv(t)
	e.command("search.last")
	if e.a.fsrch != nil || !strings.Contains(e.ws.Status, "No previous search") {
		t.Errorf("without a search: overlay %v status %q", e.a.fsrch != nil, e.ws.Status)
	}
	e.search("needle")
	e.send(altKey("s")) // scope: pool
	e.send(api.KeyEvent{Key: api.KeyEsc})
	if e.a.fsrch != nil || e.screenHas("Find in files:") {
		t.Fatal("Esc did not close the overlay")
	}
	// The files change on disk: the last results are shown as they were, not re-run.
	os.Remove(filepath.Join(e.root, "proj", "a.go"))
	e.command("search.last")
	e.mustHave("Find in files:", "Scope: pool (Alt+S)", "2 matches in 2 files", "first scratch")
	if !e.a.fsrch.focusList {
		t.Error("focus should be on the list")
	}
	// Re-running with Enter (query field) searches again.
	e.send(api.KeyEvent{Key: api.KeyTab})
	e.send(api.KeyEvent{Key: api.KeyEnter})
	e.mustHave("2 matches in 2 files")
	e.send(altKey("s"), altKey("s")) // pool + folder
	e.mustHave("4 matches in 3 files")
	if e.screenHas("a.go") {
		t.Error("deleted file still listed after re-run")
	}
}

func TestFileSearchMouseClickOpensRowAndWheelScrolls(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	i := e.rowIndex("Needle in a label folder")
	if i < 0 {
		t.Fatal("row missing")
	}
	e.click(10, i)
	d := e.ws.ActiveDoc()
	if e.a.fsrch != nil || d.Label != "work" {
		t.Fatalf("click did not open the scratch: overlay %v label %q", e.a.fsrch != nil, d.Label)
	}
	from, to, _ := d.Buf.Cursor().Selection()
	if d.Buf.Text(from, to) != "Needle" {
		t.Errorf("selection %q", d.Buf.Text(from, to))
	}

	// A header click opens the file at its first match.
	e.search("needle")
	e.click(5, e.rowIndex("sub/b.txt"))
	if got := filepath.Base(e.ws.ActiveDoc().Path); got != "b.txt" {
		t.Errorf("header click opened %q", got)
	}

	// The wheel scrolls a long list without moving the selection or opening anything.
	big := filepath.Join(e.root, "proj", "big.txt")
	fswrite(t, big, strings.Repeat("a needle line\n", 100))
	e.search("a needle line")
	fs := e.a.fsrch
	sel, top := fs.sel, fs.top
	e.wheel(api.MouseWheelDown, 10, 10)
	e.wheel(api.MouseWheelDown, 10, 10)
	if fs.top != top+2*wheelStep || fs.sel != sel || e.a.fsrch == nil {
		t.Errorf("top %d->%d sel %d->%d", top, fs.top, sel, fs.sel)
	}
	e.wheel(api.MouseWheelUp, 10, 10)
	if fs.top != top+wheelStep {
		t.Errorf("wheel up: top %d", fs.top)
	}
	// Clicking a toggle flips it.
	y := headerRows
	x := strings.Index(e.rows()[y], " W ") + 1
	e.click(x, y)
	if !fs.opts.WholeWord {
		t.Errorf("click on W: %+v", fs.opts)
	}
}

func TestFileSearchTruncatedNotice(t *testing.T) {
	e := fsEnv(t)
	fswrite(t, filepath.Join(e.root, "proj", "big.txt"), strings.Repeat("zebra\n", 2100))
	e.search("zebra")
	e.mustHave("2000 matches in 1 file", "results truncated")
}

func TestFileSearchLongLineShowsTheMatch(t *testing.T) {
	e := fsEnv(t)
	fswrite(t, filepath.Join(e.root, "proj", "long.txt"), strings.Repeat("word ", 80)+"unicorn tail")
	e.search("unicorn")
	e.mustHave("…", "unicorn tail")
	i := e.rowIndex("unicorn tail") // the result row; the query row has no "tail"
	if st := e.sc.StyleAt(len([]rune(e.rows()[i][:strings.Index(e.rows()[i], "unicorn")])), i); st != api.StyleMatch && st != api.StyleMatchCurrent {
		t.Errorf("match not highlighted: style %v row %q i=%d", st, e.rows()[i], i)
	}
}

func TestFileSearchSeesUnsavedBufferText(t *testing.T) {
	e := fsEnv(t)
	e.command("file.open") // not used: open the file directly
	e.send(api.KeyEvent{Key: api.KeyEsc})
	if _, err := e.ws.OpenFile(filepath.Join(e.root, "proj", "a.go")); err != nil {
		t.Fatal(err)
	}
	e.typ("unsavedword ")
	e.search("unsavedword")
	e.mustHave("1 match in 1 file", "a.go")
	e.send(api.KeyEvent{Key: api.KeyEsc})
	// The saved text is on disk only after a save: a search for the old text
	// that the buffer no longer has finds nothing.
	d := e.ws.ActiveDoc()
	d.Buf.Delete(buffer.Pos{}, d.Buf.DocEndPos())
	e.search("package a")
	e.mustHave("No matches")
}

func TestFileSearchTypingDoesNotWaitForTheSearch(t *testing.T) {
	e := fsEnv(t)
	e.command("search.files")
	e.typ("needle")
	// Enter starts the search without waiting: HandleEvent returns while it is
	// still running, and the batches arrive through the results channel.
	e.a.HandleEvent(api.KeyEvent{Key: api.KeyEnter})
	if !e.a.fsrch.running {
		t.Fatal("search finished synchronously inside HandleEvent")
	}
	e.a.HandleEvent(api.KeyEvent{Key: api.KeyRune, Text: "s"}) // typing still works
	if got := string(e.a.fsrch.q.text); got != "needles" {
		t.Errorf("query %q", got)
	}
	e.ws.Drain()
	if e.a.fsrch.running || e.a.fsrch.matches != 5 {
		t.Errorf("running=%v matches=%d", e.a.fsrch.running, e.a.fsrch.matches)
	}
	e.a.Draw(e.sc)
	e.mustHave("query changed")
}

func TestFileSearchNewSearchIgnoresLateBatches(t *testing.T) {
	e := fsEnv(t)
	e.command("search.files")
	e.typ("needle")
	e.a.HandleEvent(api.KeyEvent{Key: api.KeyEnter})
	e.a.fsrch.q.text, e.a.fsrch.q.pos = []rune("last"), 4
	e.a.HandleEvent(api.KeyEvent{Key: api.KeyEnter}) // supersedes the first
	e.ws.Drain()
	if fs := e.a.fsrch; fs.matches != 1 || fs.queryRun != "last" {
		t.Errorf("matches %d for %q", fs.matches, fs.queryRun)
	}
}

func TestFileSearchPaletteKeyClosesOverlay(t *testing.T) {
	e := fsEnv(t)
	e.search("needle")
	e.send(ctrlP())
	if e.a.fsrch != nil || e.a.pal == nil {
		t.Errorf("overlay %v palette %v", e.a.fsrch != nil, e.a.pal != nil)
	}
	if e.a.fsLast == nil || len(e.a.fsLast.files) == 0 {
		t.Error("results lost")
	}
}

// --- performance (phase-2 targets) ---

func perfSearchApp(tb testing.TB) *App {
	tb.Helper()
	root := tb.TempDir()
	ws, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		Clock: app.NewFakeClock(),
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { ws.Shutdown() })
	fillPool(tb, filepath.Join(root, "pool"), 5000, 10*1024, 99, "alpha", "beta")
	a := NewApp(ws)
	a.cwd = filepath.Join(root, "empty")
	os.MkdirAll(a.cwd, 0o755)
	return a
}

// timeSearch runs query through the overlay the way the event loop does and
// returns when the first result row appeared, when the search finished, and
// the number of matches.
func timeSearch(a *App, query string) (first, total time.Duration, matches int) {
	a.RunCommand("search.files")
	for _, r := range query {
		a.HandleEvent(api.KeyEvent{Key: api.KeyRune, Text: string(r)})
	}
	fs := a.fsrch
	start := time.Now()
	a.HandleEvent(api.KeyEvent{Key: api.KeyEnter})
	for fs.running {
		(<-a.WS.Results())()
		if first == 0 && len(fs.rows) > 0 {
			first = time.Since(start)
		}
	}
	total = time.Since(start)
	matches = fs.matches
	fs.close()
	return
}

func TestSearchFiles5000Performance(t *testing.T) {
	if testing.Short() {
		t.Skip("builds 5 000 files")
	}
	a := perfSearchApp(t)
	firstLimit, totalLimit := 200*time.Millisecond, 2*time.Second
	if raceEnabled {
		// The race detector slows regexp scanning ~40x and CI runners vary;
		// the real targets are checked by the normal (non-race) test run.
		firstLimit, totalLimit = 30*time.Second, 2*time.Minute
	}
	// The first pass over 5 000 freshly written files is cold: on Windows CI
	// the virus scanner inspects each file on first open (~280 ms to the first
	// result there). Log it, then measure warm, which is the everyday case.
	coldFirst, coldTotal, _ := timeSearch(a, "kubernetes")
	t.Logf("cold pass: first result %v, finished %v (not checked)", coldFirst, coldTotal)
	for _, q := range []string{"kubernetes", "ipsum dolor sit", "zzqqxx"} {
		first, total, n := timeSearch(a, q)
		t.Logf("%-16q %6d matches: first result %v, finished %v", q, n, first, total)
		if n > 0 && first > firstLimit {
			t.Errorf("%q: first results after %v, limit %v", q, first, firstLimit)
		}
		if total > totalLimit {
			t.Errorf("%q: finished after %v, limit %v", q, total, totalLimit)
		}
	}
	// A regex over the whole pool, the slowest matcher.
	a.fsLast = nil
	a.RunCommand("search.files")
	a.HandleEvent(altKey("r"))
	for _, r := range `kube\w+s` {
		a.HandleEvent(api.KeyEvent{Key: api.KeyRune, Text: string(r)})
	}
	fs := a.fsrch
	start := time.Now()
	a.HandleEvent(api.KeyEvent{Key: api.KeyEnter})
	for fs.running {
		(<-a.WS.Results())()
	}
	d := time.Since(start)
	t.Logf("regex %-10q %6d matches: finished %v", `kube\w+s`, fs.matches, d)
	if d > totalLimit {
		t.Errorf("regex search finished after %v, limit %v", d, totalLimit)
	}
	fs.close()
}

func BenchmarkSearchFiles5000(b *testing.B) {
	a := perfSearchApp(b)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		timeSearch(a, "zzqqxx")
	}
}
