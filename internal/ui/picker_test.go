package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

// pickerEnv is an appEnv with a work folder as the launch folder and a screen
// tall enough for the picker:
//
//	work/docs/a.md   work/notes-todo.txt   work/notes-more.txt   work/.hidden   work/src/main.go
type pickerEnv struct {
	*appEnv
	work string
}

func newPickerEnv(t *testing.T) *pickerEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(100, 30)
	w := filepath.Join(e.root, "work")
	for name, body := range map[string]string{
		"docs/a.md":        "alpha doc",
		"src/main.go":      "package main",
		"notes-todo.txt":   "buy milk",
		"notes-more.txt":   "more",
		".hidden":          "secret",
		"docs/.dotfile":    "x",
		"docs/zeta.txt":    "zeta",
		"docs/Beta/in.txt": "beta in",
	} {
		p := filepath.Join(w, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	e.a.cwd = w
	return &pickerEnv{appEnv: e, work: w}
}

// listRows returns the picker's list rows (between the separator and the footer).
func (e *pickerEnv) listRows() []string {
	var out []string
	rows := e.rows()
	for i, r := range rows {
		if strings.HasPrefix(strings.TrimSpace(r), "├") {
			for _, l := range rows[i+1:] {
				l = strings.TrimSpace(l)
				if strings.HasPrefix(l, "└") {
					break
				}
				l = strings.TrimSpace(strings.Trim(l, "│"))
				if l != "" {
					out = append(out, l)
				}
			}
			out = out[:len(out)-1] // the footer
			break
		}
	}
	return out
}

// inDir reports whether the picker's header ends with the work folder plus
// rel (the header keeps the end of a long path).
func (e *pickerEnv) inDir(rel ...string) bool {
	h := strings.TrimSpace(strings.Trim(strings.TrimSpace(e.rows()[2]), "│"))
	return strings.HasSuffix(h, filepath.Join(append([]string{"work"}, rel...)...))
}

func (e *pickerEnv) hasRow(sub string) bool {
	for _, r := range e.rows() {
		if strings.Contains(r, sub) {
			return true
		}
	}
	return false
}

// rowOf returns the screen row of the list line starting with name.
func (e *pickerEnv) rowOf(name string) int {
	for y, r := range e.rows() {
		if strings.HasPrefix(strings.TrimSpace(strings.Trim(strings.TrimSpace(r), "│")), name) && y > 4 {
			return y
		}
	}
	e.t.Fatalf("no list row %q in %q", name, e.rows())
	return -1
}

func enter() api.KeyEvent { return key(api.KeyEnter, 0) }

func click(x, y int) api.MouseEvent {
	return api.MouseEvent{X: x, Y: y, Button: api.MouseLeft, Kind: api.MousePress}
}

func sepStr() string { return string(filepath.Separator) }

func TestPickerShowsLaunchFolderInOrder(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	if !e.inDir() {
		t.Fatalf("header does not show %q:\n%s", e.work, strings.Join(e.rows(), "\n"))
	}
	got := e.listRows()
	want := []string{"..", "docs" + sepStr(), "src" + sepStr(), "notes-more.txt", "notes-todo.txt", ".hidden"}
	if len(got) < len(want) {
		t.Fatalf("rows = %q", got)
	}
	for i, w := range want {
		if got[i] != w {
			t.Fatalf("row %d = %q, want %q (all: %q)", i, got[i], w, got)
		}
	}
	// The old path prompt is gone.
	for _, r := range e.rows() {
		if strings.HasPrefix(r, " Open:") {
			t.Fatalf("path prompt still shown: %q", r)
		}
	}
	// The hidden file is dim.
	y := e.rowOf(".hidden")
	if e.sc.StyleAt(e.strings(y, ".hidden"), y) != api.StyleDim {
		t.Error(".hidden not dimmed")
	}
	e.send(key(api.KeyEsc, 0))
	if e.hasRow("Backspace goes up") {
		t.Error("Esc did not close the picker")
	}
}

// strings returns the column of sub on row y (the fake screen's lines hold one
// rune per cell for these ASCII/box rows, so a rune index is a column).
func (e *pickerEnv) strings(y int, sub string) int {
	r := e.rows()[y]
	i := strings.Index(r, sub)
	if i < 0 {
		e.t.Fatalf("%q not in row %d %q", sub, y, r)
	}
	return len([]rune(r[:i]))
}

func TestPickerFilterEnterFolderBackspaceUpAndOpen(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ("do")
	if got := e.listRows(); len(got) == 0 || got[0] != "docs"+sepStr() {
		t.Fatalf("filter 'do': %q", got)
	}
	e.send(enter()) // enter docs
	if !e.inDir("docs") {
		t.Fatalf("not in docs:\n%s", strings.Join(e.rows(), "\n"))
	}
	got := e.listRows()
	want := []string{"..", "Beta" + sepStr(), "a.md", "zeta.txt", ".dotfile"}
	for i, w := range want {
		if i >= len(got) || got[i] != w {
			t.Fatalf("docs rows = %q, want %q", got, want)
		}
	}
	// Backspace on the empty filter goes up and selects the folder we left.
	e.send(key(api.KeyBackspace, 0))
	if !e.inDir() || e.inDir("docs") {
		t.Fatalf("did not go up:\n%s", strings.Join(e.rows(), "\n"))
	}
	if y := e.rowOf("docs"); e.sc.StyleAt(e.strings(y, "docs"), y) != api.StyleReverse {
		t.Error("docs not selected after going up")
	}
	// Open a file: filter, Enter.
	e.typ("todo")
	e.send(enter())
	d := e.ws.ActiveDoc()
	if d.Path != filepath.Join(e.work, "notes-todo.txt") || e.rows()[2] != "buy milk" {
		t.Fatalf("after open: path %q rows %q", d.Path, e.rows()[:3])
	}
	if e.hasRow("Backspace goes up") {
		t.Error("picker still open")
	}
}

func TestPickerTypedSeparatorEntersFolder(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ("src/")
	if !e.inDir("src") {
		t.Fatalf("src/ did not enter:\n%s", strings.Join(e.rows(), "\n"))
	}
	if r := e.rows()[3]; strings.Contains(r, "src") {
		t.Errorf("filter not cleared: %q", r)
	}
	if got := e.listRows(); len(got) < 2 || got[1] != "main.go" {
		t.Errorf("rows = %q", got)
	}
	// A name that is not a folder keeps the separator in the filter.
	e.send(ctrlKey("u"))
	e.typ("nope/")
	if !strings.Contains(e.rows()[3], "nope/") {
		t.Errorf("filter = %q", e.rows()[3])
	}
}

func TestPickerPathJumpWithTabCompletion(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ(filepath.Join(e.work, "notes-t"))
	e.send(key(api.KeyTab, 0))
	if !strings.Contains(e.rows()[3], "notes-todo.txt") {
		t.Fatalf("after Tab: %q", e.rows()[3])
	}
	e.send(enter())
	if got := e.ws.ActiveDoc().Path; got != filepath.Join(e.work, "notes-todo.txt") {
		t.Fatalf("opened %q", got)
	}

	// An ambiguous Tab lists the candidates; a folder path is entered.
	e.send(ctrlKey("o"))
	e.typ(filepath.Join(e.work, "no"))
	e.send(key(api.KeyTab, 0))
	if got := e.listRows(); len(got) < 2 || got[0] != "notes-more.txt" || got[1] != "notes-todo.txt" {
		t.Fatalf("candidates = %q", got)
	}
	e.send(ctrlKey("u"))
	e.typ(filepath.Join(e.work, "docs"))
	e.send(enter())
	if !e.inDir("docs") {
		t.Fatalf("folder path not entered:\n%s", strings.Join(e.rows(), "\n"))
	}
	// A relative jump from there.
	e.typ(".." + sepStr() + "src")
	e.send(enter())
	if !e.inDir("src") {
		t.Fatalf("relative jump failed:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestPickerPathJumpHomeExpansion(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ("~")
	e.send(enter())
	if !e.hasRow(filepath.Clean(home)) && !e.hasRow("…") {
		t.Fatalf("~ did not go home:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestPickerMissingPathShowsErrorAndStaysOpen(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ(filepath.Join(e.work, "nope.txt"))
	e.send(enter())
	if !strings.Contains(e.rows()[2], "Not found:") {
		t.Fatalf("header = %q", e.rows()[2])
	}
	if !e.hasRow("Enter opens") {
		t.Error("picker closed")
	}
	if len(e.ws.Docs()) != 1 {
		t.Errorf("opened something: %d tabs", len(e.ws.Docs()))
	}
	// Editing the text clears the error.
	e.send(key(api.KeyBackspace, 0))
	if strings.Contains(e.rows()[2], "Not found:") {
		t.Errorf("error not cleared: %q", e.rows()[2])
	}
}

func TestPickerFilterCursorEditing(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ("ntes")
	e.send(key(api.KeyLeft, 0), key(api.KeyLeft, 0), key(api.KeyLeft, 0), key(api.KeyLeft, 0))
	e.typ("o") // "ontes" -> matches nothing useful
	if !strings.Contains(e.rows()[3], "ontes") {
		t.Fatalf("filter = %q", e.rows()[3])
	}
	e.send(key(api.KeyDelete, 0)) // deletes the "n" after the cursor
	if !strings.Contains(e.rows()[3], "otes") || strings.Contains(e.rows()[3], "ontes") {
		t.Fatalf("after Delete: %q", e.rows()[3])
	}
}

func TestPickerRecentsFirstThenFolderStartInFileFolder(t *testing.T) {
	e := newPickerEnv(t)
	// Open a file through the picker so it becomes a recent file.
	e.send(ctrlKey("o"))
	e.typ(filepath.Join(e.work, "docs", "a.md"))
	e.send(enter())
	if e.ws.ActiveDoc().Path != filepath.Join(e.work, "docs", "a.md") {
		t.Fatal("a.md not opened")
	}
	// From a file tab the picker starts in that file's folder (docs).
	e.send(ctrlKey("o"))
	if !e.inDir("docs") {
		t.Fatalf("not in the file's folder:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.send(key(api.KeyEsc, 0))

	// From a scratch tab it starts in the launch folder, recents first.
	e.send(ctrlKey("n"), ctrlKey("o"))
	if !e.inDir() {
		t.Fatalf("not in the launch folder:\n%s", strings.Join(e.rows(), "\n"))
	}
	got := e.listRows()
	if len(got) < 4 || !strings.HasPrefix(got[0], "a.md") || !strings.HasSuffix(got[1], filepath.Join("work", "docs")+sepStr()) || got[2] != ".." {
		t.Fatalf("rows = %q", got)
	}
	// Recent files are matched while filtering too.
	e.typ("a.md")
	if got := e.listRows(); len(got) == 0 || !strings.HasPrefix(got[0], "a.md") {
		t.Fatalf("filter a.md: %q", got)
	}
	e.send(enter())
	if e.ws.ActiveDoc().Path != filepath.Join(e.work, "docs", "a.md") || len(e.ws.Docs()) != 3 {
		t.Fatalf("recent file did not switch to its tab: %q (%d tabs)", e.ws.ActiveDoc().Path, len(e.ws.Docs()))
	}
}

func TestPickerMouse(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	// Click a folder row: enters it.
	y := e.rowOf("docs")
	e.send(click(e.strings(y, "docs"), y))
	if !e.inDir("docs") {
		t.Fatalf("click did not enter docs:\n%s", strings.Join(e.rows(), "\n"))
	}
	// Click a file row: opens it.
	y = e.rowOf("a.md")
	e.send(click(e.strings(y, "a.md"), y))
	if e.ws.ActiveDoc().Path != filepath.Join(e.work, "docs", "a.md") || e.rows()[2] != "alpha doc" {
		t.Fatalf("click did not open a.md: %q rows %q", e.ws.ActiveDoc().Path, e.rows()[:3])
	}
	// The wheel moves the selection; a click outside closes.
	e.send(ctrlKey("o"))
	e.send(api.MouseEvent{X: 50, Y: 10, Button: api.MouseWheelDown, Kind: api.MousePress})
	if !e.hasRow("Backspace goes up") {
		t.Fatal("wheel closed the picker")
	}
	e.send(click(0, 29))
	if e.hasRow("Backspace goes up") {
		t.Fatal("click outside did not close the picker")
	}
}

func TestPickerUnreadableFolderStaysNavigable(t *testing.T) {
	e := newPickerEnv(t)
	gone := filepath.Join(e.work, "gone")
	e.a.cwd = gone
	e.send(ctrlKey("o"))
	if !e.hasRow("Cannot read folder:") {
		t.Fatalf("no error shown:\n%s", strings.Join(e.rows(), "\n"))
	}
	if got := e.listRows(); len(got) != 1 || got[0] != ".." {
		t.Fatalf("rows = %q", got)
	}
	e.send(key(api.KeyBackspace, 0)) // up still works
	if !e.hasRow("notes-todo.txt") || e.hasRow("Cannot read folder:") {
		t.Fatalf("did not go up:\n%s", strings.Join(e.rows(), "\n"))
	}
}

func TestPickerFilterMatchesFuzzyAndNoMatches(t *testing.T) {
	e := newPickerEnv(t)
	e.send(ctrlKey("o"))
	e.typ("ntd")
	got := e.listRows()
	if len(got) != 1 || got[0] != "notes-todo.txt" {
		t.Fatalf("fuzzy ntd: %q", got)
	}
	e.send(ctrlKey("u"))
	e.typ("zzzz")
	if got := e.listRows(); len(got) != 1 || got[0] != "No matches" {
		t.Fatalf("no matches: %q", got)
	}
	e.send(enter()) // nothing selected: nothing happens, picker stays
	if !e.hasRow("Backspace goes up") {
		t.Error("picker closed on empty result")
	}
}

func TestPickerOpensInvalidUTF8ReadOnlyAndSwitchesToOpenTab(t *testing.T) {
	e := newPickerEnv(t)
	bad := filepath.Join(e.work, "bad.bin")
	if err := os.WriteFile(bad, []byte{0xff, 0xfe, 'x'}, 0o644); err != nil {
		t.Fatal(err)
	}
	e.send(ctrlKey("o"))
	e.typ("bad.bin")
	e.send(enter())
	if d := e.ws.ActiveDoc(); d.Path != bad || !d.ReadOnly() {
		t.Fatalf("bad.bin: path %q readonly %v", d.Path, d.ReadOnly())
	}
	// Opening an already-open file switches to its tab instead of a second one.
	e.send(ctrlKey("n"))
	n := len(e.ws.Docs())
	e.send(ctrlKey("o"))
	e.typ("bad.bin")
	e.send(enter())
	if len(e.ws.Docs()) != n || e.ws.ActiveDoc().Path != bad {
		t.Fatalf("second open: %d tabs (was %d), active %q", len(e.ws.Docs()), n, e.ws.ActiveDoc().Path)
	}
}

func TestPickerOpenCommandIsInPalette(t *testing.T) {
	e := newPickerEnv(t)
	c, ok := CommandByID("file.open")
	if !ok || c.Title != "File: Open…" {
		t.Fatalf("file.open = %+v, %v", c, ok)
	}
	e.send(key(api.KeyF1, 0))
	e.typ("File: Open")
	e.send(enter())
	if !e.hasRow("Backspace goes up") {
		t.Fatalf("palette command did not open the picker:\n%s", strings.Join(e.rows(), "\n"))
	}
}
