package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/term/api"
)

func rkey(k api.Key) api.KeyEvent { return api.KeyEvent{Key: k} }

// rpEnv is fsEnv on a taller screen, with the search already run for "needle".
func rpEnv(t *testing.T) *appEnv {
	t.Helper()
	e := fsEnv(t)
	e.sc = api.NewFake(120, 30)
	e.search("needle")
	e.mustHave("5 matches in 4 files")
	return e
}

func rdFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestReplaceInResultsPreviewUntickAndApply(t *testing.T) {
	e := rpEnv(t)
	proj := filepath.Join(e.root, "proj")
	e.send(altKey("p"))
	e.mustHave("Replace with:")
	e.typ("pin\n")
	e.mustHave("Replace 5 matches in 4 files — Enter apply, Esc cancel", "[x]", "- ", "+ ", "has a pin here")
	// Each changed line is two rows, before and after.
	i := e.rowIndex("- ")
	if i < 0 || !strings.Contains(e.rows()[i+1], "+ ") {
		t.Fatalf("before/after rows:\n%s", e.screenText())
	}
	// Changed spans are highlighted: "needle" before, "pin" after.
	ri := e.rowIndex("- has a needle here")
	row := e.rows()[ri]
	if st := e.sc.StyleAt(len([]rune(row[:strings.Index(row, "needle")])), ri); st != api.StyleMatch && st != api.StyleMatchCurrent {
		t.Errorf("span not highlighted, style %v", st)
	}
	// Untick the first line (Down, Space), then the second file (Down, Space on its header).
	e.send(rkey(api.KeyDown), api.KeyEvent{Key: api.KeyRune, Text: " "})
	e.mustHave("Replace 4 matches in 3 files")
	e.send(rkey(api.KeyDown), api.KeyEvent{Key: api.KeyRune, Text: " "})
	e.mustHave("Replace 3 matches in 2 files")
	// Nothing is written before Enter.
	if got := rdFile(t, filepath.Join(proj, "a.go")); strings.Contains(got, "pin") {
		t.Fatalf("written before apply: %q", got)
	}
	e.send(rkey(api.KeyEnter))
	e.mustHave("Changed 2 files (3 replacements). Failed 0.")
	if got := rdFile(t, filepath.Join(proj, "a.go")); got != "package a\n\n\tpin := 1\n" {
		t.Errorf("a.go %q", got)
	}
	if got := rdFile(t, filepath.Join(proj, "sub", "b.txt")); got != "pin one, pin two\nlast\n" {
		t.Errorf("b.txt %q", got)
	}
	// The unticked line and file are untouched.
	for _, s := range e.scratchFilesAll() {
		if strings.Contains(rdFile(t, s), "pin") {
			t.Errorf("unticked scratch changed: %s", s)
		}
	}
	// Esc closes the summary; the results are marked stale and Enter searches again.
	e.send(rkey(api.KeyEsc))
	e.mustHave("results are from before the replace; Enter to search again")
	if e.a.fsrch == nil {
		t.Fatal("overlay closed with the summary")
	}
	e.send(rkey(api.KeyEnter))
	e.mustHave("2 matches in 2 files") // the two scratches left
	if e.screenHas("before the replace") {
		t.Error("stale marker stayed after searching again")
	}
}

func (e *appEnv) scratchFilesAll() []string {
	var out []string
	filepath.Walk(e.poolDir(), func(p string, fi os.FileInfo, err error) error {
		if err == nil && fi.Mode().IsRegular() && !strings.HasPrefix(fi.Name(), ".") {
			out = append(out, p)
		}
		return nil
	})
	return out
}

func TestReplaceInResultsEscapeWritesNothing(t *testing.T) {
	e := rpEnv(t)
	proj := filepath.Join(e.root, "proj")
	snap := func() string {
		var sb strings.Builder
		for _, p := range append(e.scratchFilesAll(), filepath.Join(proj, "a.go"), filepath.Join(proj, "sub", "b.txt")) {
			sb.WriteString(p + "=" + rdFile(t, p) + "|")
		}
		return sb.String()
	}
	before := snap()
	e.send(altKey("p"))
	e.typ("zzz")
	e.send(rkey(api.KeyEsc)) // out of the question
	if e.a.fsrch.rp.mode != fsResults {
		t.Fatalf("mode %v", e.a.fsrch.rp.mode)
	}
	e.send(altKey("p"))
	e.typ("zzz\n")
	e.mustHave("Replace 5 matches in 4 files")
	e.send(rkey(api.KeyEsc)) // out of the preview
	e.ws.Settle()
	if e.a.fsrch == nil || e.a.fsrch.rp.mode != fsResults {
		t.Fatal("not back at the results")
	}
	if snap() != before {
		t.Error("files changed although the replace was cancelled")
	}
}

func TestReplaceInResultsSkipsFileChangedAfterPreview(t *testing.T) {
	e := rpEnv(t)
	proj := filepath.Join(e.root, "proj")
	e.send(altKey("p"))
	e.typ("pin\n")
	// Same size, different text, different mtime, between the search and Enter.
	a := filepath.Join(proj, "a.go")
	if err := os.WriteFile(a, []byte("package a\n\n\tneedle := 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(5 * time.Second)
	if err := os.Chtimes(a, later, later); err != nil {
		t.Fatal(err)
	}
	e.send(rkey(api.KeyEnter))
	e.mustHave("Changed 3 files (4 replacements).", "Skipped 1 changed since the search: a.go.")
	if got := rdFile(t, a); got != "package a\n\n\tneedle := 2\n" {
		t.Errorf("changed file overwritten: %q", got)
	}
	e.mustHave("a.go  —  skipped  changed on disk since the search")
}

func TestReplaceInResultsClickCheckboxes(t *testing.T) {
	e := rpEnv(t)
	e.send(altKey("p"))
	e.typ("pin\n")
	y := e.rowIndex("a.go  (")
	if y < 0 {
		t.Fatalf("no header:\n%s", e.screenText())
	}
	e.click(2, y) // the file's checkbox
	e.mustHave("Replace 4 matches in 3 files")
	if !strings.Contains(e.rows()[y], "[ ]") {
		t.Errorf("header row %q", e.rows()[y])
	}
	e.click(3, y+1) // its line, on the "-" row: ticks the file's one line again
	e.mustHave("Replace 5 matches in 4 files")
	e.click(3, y+2) // the "+" row's checkbox is the same line's
	e.mustHave("Replace 4 matches in 3 files")
}

func TestReplaceInResultsFromPaletteAfterClosing(t *testing.T) {
	e := rpEnv(t)
	e.send(rkey(api.KeyEsc)) // overlay closed, results kept
	if e.a.fsrch != nil {
		t.Fatal("overlay still open")
	}
	e.runViaPalette("replace in res")
	if e.a.fsrch == nil || e.a.fsrch.rp.mode != fsAsk {
		t.Fatalf("not asking: overlay %v", e.a.fsrch != nil)
	}
	e.mustHave("Replace with:")
}

func TestReplaceInResultsNeedsResults(t *testing.T) {
	e := fsEnv(t)
	e.command("search.replace-files")
	if e.a.fsrch != nil || !strings.Contains(e.ws.Status, "No search results") {
		t.Errorf("overlay %v status %q", e.a.fsrch != nil, e.ws.Status)
	}
}

func TestReplaceInResultsRegexGroup(t *testing.T) {
	e := fsEnv(t)
	e.sc = api.NewFake(120, 30)
	e.command("search.files")
	e.send(altKey("r"))
	e.typ(`(\w+) := 1` + "\n")
	e.mustHave("1 match in 1 file")
	e.send(altKey("p"))
	e.mustHave("Replace with ($1, ${name}):")
	e.typ("var ${1}2 = 1\n")
	e.mustHave("var needle2 = 1")
	e.send(rkey(api.KeyEnter))
	if got := rdFile(t, filepath.Join(e.root, "proj", "a.go")); got != "package a\n\n\tvar needle2 = 1\n" {
		t.Errorf("a.go %q", got)
	}
}
