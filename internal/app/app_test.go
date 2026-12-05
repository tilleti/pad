package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/state"
)

// env is a pool, a state folder and a fake clock in temp directories.
type env struct {
	t     *testing.T
	dirs  state.Dirs
	clock *FakeClock
	work  string // a folder for real files
	// manual starts every workspace with real-file autosave off.
	manual bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	return &env{
		t:     t,
		dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		clock: NewFakeClock(),
		work:  filepath.Join(root, "work"),
	}
}

// newManualEnv is newEnv with real-file autosave off: the Phase 1/2 behaviour
// (Ctrl+S saves, dirty files get recovery copies).
func newManualEnv(t *testing.T) *env {
	e := newEnv(t)
	e.manual = true
	return e
}

func (e *env) start(files ...string) *Workspace {
	e.t.Helper()
	if err := os.MkdirAll(e.work, 0o755); err != nil {
		e.t.Fatal(err)
	}
	ws, err := Start(StartOptions{Dirs: e.dirs, Files: files, Clock: e.clock})
	if err != nil {
		e.t.Fatal(err)
	}
	if e.manual {
		if err := ws.SetAutosaveFiles(false); err != nil {
			e.t.Fatal(err)
		}
	}
	// Release the instance lock before t.TempDir's cleanup runs (cleanups run
	// last-in first-out): Windows cannot delete a file that is still open.
	// Release is idempotent, so tests that already shut down are unaffected.
	e.t.Cleanup(func() {
		ws.Drain()
		_ = ws.lock.Release()
	})
	return ws
}

// crash simulates a kill: background work finishes, nothing else is flushed,
// and the lock is dropped as the OS would on process exit.
func (e *env) crash(ws *Workspace) {
	e.t.Helper()
	ws.Drain()
	if err := ws.lock.Release(); err != nil {
		e.t.Fatal(err)
	}
}

// scratches lists non-conflict scratch files in the pool.
func (e *env) scratches() []pool.Scratch {
	e.t.Helper()
	p, err := pool.Open(e.dirs.Pool)
	if err != nil {
		e.t.Fatal(err)
	}
	all, err := p.List()
	if err != nil {
		e.t.Fatal(err)
	}
	var out []pool.Scratch
	for _, s := range all {
		if !s.Conflict {
			out = append(out, s)
		}
	}
	return out
}

func (e *env) conflicts() []pool.Scratch {
	e.t.Helper()
	p, _ := pool.Open(e.dirs.Pool)
	all, _ := p.List()
	var out []pool.Scratch
	for _, s := range all {
		if s.Conflict {
			out = append(out, s)
		}
	}
	return out
}

func (e *env) writeFile(name, content string) string {
	e.t.Helper()
	if err := os.MkdirAll(e.work, 0o755); err != nil {
		e.t.Fatal(err)
	}
	p := filepath.Join(e.work, name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// step moves the clock and lets due writes finish.
func (e *env) step(ws *Workspace, d time.Duration) {
	ws.Tick() // the event loop observes edits right after each event
	e.clock.Advance(d)
	ws.Settle()
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func text(d *Doc) string { return string(d.Buf.Bytes()) }

func TestNewScratchNotWrittenUntilTyped(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	if len(ws.Docs()) != 1 || !ws.First() {
		t.Fatalf("docs = %d, first = %v", len(ws.Docs()), ws.First())
	}
	e.step(ws, time.Minute)
	if n := len(e.scratches()); n != 0 {
		t.Fatalf("empty scratch wrote %d files", n)
	}
	d := ws.ActiveDoc()
	d.Buf.Type("hello")
	ws.Tick()
	e.step(ws, AutosaveDelay-time.Millisecond)
	if n := len(e.scratches()); n != 0 {
		t.Fatalf("saved before the debounce: %d files", n)
	}
	e.step(ws, time.Millisecond)
	sc := e.scratches()
	if len(sc) != 1 || d.ID != sc[0].ID {
		t.Fatalf("after debounce: scratches %v, doc ID %q", sc, d.ID)
	}
	if got := readFile(t, sc[0].Path); got != "hello" {
		t.Errorf("file = %q", got)
	}
	// Typing everything away again keeps the file, now empty.
	d.Buf.Backspace()
	e.step(ws, time.Second)
	if got := readFile(t, sc[0].Path); got != "hell" {
		t.Errorf("after edit file = %q", got)
	}
}

func TestContinuousTypingSavesAtFiveSeconds(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	typed := ""
	for i := 0; i < 60; i++ {
		d.Buf.Type("x")
		typed += "x"
		ws.Tick()
		e.step(ws, 100*time.Millisecond)
		elapsed := time.Duration(i+1) * 100 * time.Millisecond
		sc := e.scratches()
		if elapsed < AutosaveMax && len(sc) != 0 {
			t.Fatalf("saved at %v, before the %v cap", elapsed, AutosaveMax)
		}
		if elapsed == AutosaveMax {
			if len(sc) != 1 {
				t.Fatalf("no save at the %v cap", AutosaveMax)
			}
			if got := readFile(t, sc[0].Path); !strings.HasPrefix(typed, got) || got == "" {
				t.Fatalf("saved %q is not a prefix of %q", got, typed)
			}
		}
	}
}

func TestQuitFlushes(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.ActiveDoc().Buf.Type("unsaved so far")
	ws.Tick() // starts the debounce only
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	sc := e.scratches()
	if len(sc) != 1 || readFile(t, sc[0].Path) != "unsaved so far" {
		t.Fatalf("scratches after quit: %v", sc)
	}
	if _, err := os.Stat(filepath.Join(ws.StateDir(), sessionName)); err != nil {
		t.Errorf("no session.json: %v", err)
	}
}

func TestTabSwitchSavesAtOnce(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.ActiveDoc().Buf.Type("first")
	ws.NewScratch()
	ws.Settle() // no time has passed: only the tab switch can have triggered it
	if sc := e.scratches(); len(sc) != 1 || readFile(t, sc[0].Path) != "first" {
		t.Fatalf("scratches after tab switch: %v", sc)
	}
}

func TestSessionRoundTrip(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	a := ws.ActiveDoc()
	a.Buf.Type("alpha\nbeta gamma")
	a.Buf.SetCursor(a.Buf.CursorAt(buffer.Pos{Line: 1, Col: 4}))
	a.ScrollY = 1
	b := ws.NewScratch()
	b.Buf.Type("bravo")
	path := e.writeFile("note.txt", "one\ntwo\nthree")
	f, err := ws.OpenFile(path)
	if err != nil {
		t.Fatal(err)
	}
	f.Buf.SetCursor(f.Buf.CursorAt(buffer.Pos{Line: 2, Col: 2}))
	ws.Activate(1)
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}

	ws2 := e.start()
	docs := ws2.Docs()
	if len(docs) != 3 {
		t.Fatalf("restored %d tabs, want 3 (status %q)", len(docs), ws2.Status)
	}
	if text(docs[0]) != "alpha\nbeta gamma" || text(docs[1]) != "bravo" || docs[2].Path != path {
		t.Errorf("restored texts: %q %q %q", text(docs[0]), text(docs[1]), docs[2].Path)
	}
	if got := docs[0].Buf.Cursor().Pos; got != (buffer.Pos{Line: 1, Col: 4}) || docs[0].ScrollY != 1 {
		t.Errorf("tab 1 cursor %v scroll %d", got, docs[0].ScrollY)
	}
	if got := docs[2].Buf.Cursor().Pos; got != (buffer.Pos{Line: 2, Col: 2}) {
		t.Errorf("file tab cursor %v", got)
	}
	if ws2.Active() != 1 {
		t.Errorf("active = %d, want 1", ws2.Active())
	}
	if docs[0].ID != a.ID || docs[1].ID != b.ID || a.ID == "" {
		t.Errorf("IDs changed: %q %q vs %q %q", docs[0].ID, docs[1].ID, a.ID, b.ID)
	}
}

func TestSessionSkipsMissingTabs(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	ws.ActiveDoc().Buf.Type("keep")
	gone := ws.NewScratch()
	gone.Buf.Type("gone")
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(e.dirs.Pool, gone.ID+".txt")); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	if len(ws2.Docs()) != 1 || text(ws2.Docs()[0]) != "keep" {
		t.Fatalf("docs after skip: %d", len(ws2.Docs()))
	}
	if !strings.Contains(ws2.Status, "Could not reopen") {
		t.Errorf("status = %q", ws2.Status)
	}
}

func TestSecondInstanceStartsBlankAndLeavesSession(t *testing.T) {
	e := newEnv(t)
	ws1 := e.start()
	ws1.ActiveDoc().Buf.Type("first instance")
	e.step(ws1, time.Second)
	sessPath := filepath.Join(ws1.StateDir(), sessionName)
	before := readFile(t, sessPath)

	ws2 := e.start()
	if ws2.First() {
		t.Fatal("second instance thinks it is first")
	}
	if len(ws2.Docs()) != 1 || text(ws2.ActiveDoc()) != "" {
		t.Fatalf("second instance docs: %d, text %q", len(ws2.Docs()), text(ws2.ActiveDoc()))
	}
	ws2.ActiveDoc().Buf.Type("second")
	ws2.NewScratch().Buf.Type("more")
	e.step(ws2, time.Minute)
	if err := ws2.Shutdown(); err != nil {
		t.Fatal(err)
	}
	if after := readFile(t, sessPath); after != before {
		t.Errorf("second instance changed session.json:\n%s\n%s", before, after)
	}
	if n := len(e.scratches()); n != 3 {
		t.Errorf("pool has %d scratches, want 3", n)
	}
}

func TestConflictOnScratchMovesToNewScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("one")
	e.step(ws, time.Second)
	orig := e.scratches()[0]

	if err := os.WriteFile(orig.Path, []byte("external edit!!"), 0o600); err != nil {
		t.Fatal(err)
	}
	d.Buf.Type(" two")
	e.step(ws, time.Second)
	if !strings.Contains(ws.Status, "Changed elsewhere") || d.ID == orig.ID {
		t.Fatalf("status %q, doc ID %q (orig %q)", ws.Status, d.ID, orig.ID)
	}
	for i := 0; i < 2; i++ { // two more autosaves must not touch the original
		d.Buf.Type("+")
		e.step(ws, time.Second)
		if got := readFile(t, orig.Path); got != "external edit!!" {
			t.Fatalf("original overwritten after autosave %d: %q", i+1, got)
		}
	}
	if n := len(e.conflicts()); n != 0 {
		t.Errorf("%d conflict copies left", n)
	}
	sc := e.scratches()
	if len(sc) != 2 {
		t.Fatalf("scratches = %v", sc)
	}
	var mine string
	for _, s := range sc {
		if s.ID == d.ID {
			mine = readFile(t, s.Path)
		}
	}
	if mine != "one two++" {
		t.Errorf("new scratch holds %q", mine)
	}
}

func TestScratchDeletedElsewhere(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("precious")
	e.step(ws, time.Second)
	path := e.scratches()[0].Path
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	d.Buf.Type("!")
	e.step(ws, time.Second)
	if !d.Missing() || !strings.Contains(ws.Status, "deleted elsewhere") {
		t.Fatalf("missing = %v, status %q", d.Missing(), ws.Status)
	}
	if len(e.scratches()) != 0 {
		t.Fatal("autosave recreated a deleted scratch")
	}
	ws.Save(d)
	ws.Settle()
	if got := readFile(t, path); got != "precious!" || d.Missing() {
		t.Errorf("after re-save: %q, missing %v", got, d.Missing())
	}
}

func TestSaveAsPromotesScratch(t *testing.T) {
	e := newManualEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("Hello world")
	d.Buf.SetCursor(d.Buf.CursorAt(d.Buf.DocEndPos()))
	d.Buf.SetClock(func() time.Time { return e.clock.Now().Add(time.Hour) }) // new undo group
	d.Buf.Type("!")
	e.step(ws, time.Second)
	if len(e.scratches()) != 1 {
		t.Fatal("scratch not saved before Save As")
	}
	dest := filepath.Join(e.work, "hello.txt")
	e.writeFile("other.txt", "x")
	if err := ws.SaveAs(d, filepath.Join(e.work, "other.txt")); err == nil {
		t.Fatal("Save As over an existing file succeeded")
	}
	if len(e.scratches()) != 1 {
		t.Fatal("failed Save As removed the pool copy")
	}
	if err := ws.SaveAs(d, dest); err != nil {
		t.Fatal(err)
	}
	if got := readFile(t, dest); got != "Hello world!" {
		t.Errorf("dest = %q", got)
	}
	if n := len(e.scratches()); n != 0 {
		t.Errorf("pool still has %d scratches", n)
	}
	if d.Kind != File || d.Path != dest || d.Unsaved() || d.Title() != "hello.txt" {
		t.Errorf("doc after Save As: kind %v path %q unsaved %v title %q", d.Kind, d.Path, d.Unsaved(), d.Title())
	}
	before := text(d)
	if !d.Buf.Undo() || text(d) == before {
		t.Error("undo history lost after Save As")
	}
	if !d.Unsaved() {
		t.Error("undo should make the promoted file dirty")
	}
	// Edits now go to recovery copies, not the pool.
	e.step(ws, time.Second)
	if len(e.scratches()) != 0 || len(listRecovery(ws.StateDir())) != 1 {
		t.Errorf("scratches %d recovery %d", len(e.scratches()), len(listRecovery(ws.StateDir())))
	}
}

func TestSaveAsFileSwitchesPath(t *testing.T) {
	e := newManualEnv(t)
	src := e.writeFile("a.txt", "AAA")
	ws := e.start(src)
	d := ws.ActiveDoc()
	d.Buf.Type("+")
	e.step(ws, time.Second)
	dest := filepath.Join(e.work, "b.txt")
	if err := ws.SaveAs(d, dest); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dest) != "+AAA" || readFile(t, src) != "AAA" || d.Path != dest {
		t.Errorf("dest %q src %q path %q", readFile(t, dest), readFile(t, src), d.Path)
	}
	if n := len(listRecovery(ws.StateDir())); n != 0 {
		t.Errorf("%d recovery copies left", n)
	}
}

func TestSaveRealFile(t *testing.T) {
	e := newManualEnv(t)
	path := e.writeFile("f.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	if ws.Active() != 0 || d.Kind != File || d.Unsaved() {
		t.Fatalf("opened file doc: kind %v unsaved %v", d.Kind, d.Unsaved())
	}
	d.Buf.Type("new ")
	if !d.Unsaved() {
		t.Fatal("typing did not dirty the file")
	}
	e.step(ws, time.Second)
	if readFile(t, path) != "base" {
		t.Fatal("real file was autosaved (not in Phase 1)")
	}
	ws.Save(d)
	ws.Settle()
	if got := readFile(t, path); got != "new base" || d.Unsaved() {
		t.Errorf("after save: %q unsaved %v status %q", got, d.Unsaved(), ws.Status)
	}
	if n := len(listRecovery(ws.StateDir())); n != 0 {
		t.Errorf("recovery copy kept after save: %d", n)
	}
	// An external change makes the save go to a conflict copy, and the tab
	// follows it; the original is never written again.
	if err := os.WriteFile(path, []byte("changed behind our back"), 0o644); err != nil {
		t.Fatal(err)
	}
	d.Buf.Type("more ")
	ws.Save(d)
	ws.Settle()
	matches, _ := filepath.Glob(filepath.Join(e.work, "f.conflict-*"))
	if len(matches) != 1 || !strings.Contains(ws.Status, "Changed elsewhere") || d.Path != matches[0] {
		t.Fatalf("conflict copies %v, path %q, status %q", matches, d.Path, ws.Status)
	}
	for i := 0; i < 2; i++ {
		d.Buf.Type("!")
		ws.Save(d)
		ws.Settle()
		if got := readFile(t, path); got != "changed behind our back" {
			t.Fatalf("original overwritten on save %d: %q", i+2, got)
		}
	}
	if got := readFile(t, matches[0]); got != "new more !!base" {
		t.Errorf("conflict file = %q", got)
	}
}

func TestRecoveryAfterCrash(t *testing.T) {
	e := newManualEnv(t)
	path := e.writeFile("doc.txt", "base")
	ws := e.start(path)
	d := ws.ActiveDoc()
	d.Buf.Type("typed ")
	e.step(ws, time.Second)
	if n := len(listRecovery(ws.StateDir())); n != 1 {
		t.Fatalf("recovery copies = %d, want 1", n)
	}
	d.Buf.Type("later")
	// crash before the next debounce: only the first snapshot survives.
	e.crash(ws)

	ws2 := e.start()
	var rd *Doc
	for _, x := range ws2.Docs() {
		if x.Path == path {
			rd = x
		}
	}
	if rd == nil {
		t.Fatalf("recovered file not reopened; tabs %d, status %q", len(ws2.Docs()), ws2.Status)
	}
	if text(rd) != "typed base" || !rd.Unsaved() || !strings.Contains(ws2.Status, "Recovered") {
		t.Errorf("recovered %q unsaved %v status %q", text(rd), rd.Unsaved(), ws2.Status)
	}
	if got := readFile(t, path); got != "base" {
		t.Errorf("disk changed by recovery: %q", got)
	}
	ws2.Save(rd)
	ws2.Settle()
	if got := readFile(t, path); got != "typed base" || len(listRecovery(ws2.StateDir())) != 0 {
		t.Errorf("after save: %q, recovery %d", got, len(listRecovery(ws2.StateDir())))
	}
}

func TestRecoveryOfFileChangedMeanwhile(t *testing.T) {
	e := newManualEnv(t)
	path := e.writeFile("doc.txt", "base")
	ws := e.start(path)
	ws.ActiveDoc().Buf.Type("mine ")
	e.step(ws, time.Second)
	e.crash(ws)
	// The file changes while PAD is down.
	if err := os.WriteFile(path, []byte("someone else wrote this"), 0o644); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	var rd *Doc
	for _, x := range ws2.Docs() {
		if x.Path == path {
			rd = x
		}
	}
	if rd == nil || text(rd) != "mine base" {
		t.Fatalf("recovered doc: %v", rd)
	}
	ws2.Save(rd)
	ws2.Settle()
	if got := readFile(t, path); got != "someone else wrote this" {
		t.Errorf("recovered save overwrote a changed file: %q", got)
	}
	if m, _ := filepath.Glob(filepath.Join(e.work, "doc.conflict-*")); len(m) != 1 {
		t.Errorf("conflict copies: %v", m)
	}
}

func TestCloseTab(t *testing.T) {
	e := newManualEnv(t)
	ws := e.start()
	first := ws.ActiveDoc()
	// Empty never-saved scratch just disappears; the last tab is replaced.
	ws.CloseTab(first)
	if len(ws.Docs()) != 1 || ws.ActiveDoc() == first || len(e.scratches()) != 0 {
		t.Fatalf("closing the only tab: docs %d scratches %d", len(ws.Docs()), len(e.scratches()))
	}
	// A typed scratch is saved on close, with no time passing.
	d := ws.ActiveDoc()
	d.Buf.Type("closing words")
	other := ws.NewScratch()
	ws.CloseTab(d)
	sc := e.scratches()
	if len(sc) != 1 || readFile(t, sc[0].Path) != "closing words" {
		t.Fatalf("scratches after close: %v", sc)
	}
	if ws.ActiveDoc() != other || len(ws.Docs()) != 1 {
		t.Fatal("wrong tab active after close")
	}
	// A dirty real file keeps its recovery copy.
	path := e.writeFile("k.txt", "k")
	f, _ := ws.OpenFile(path)
	f.Buf.Type("dirty")
	ws.CloseTab(f)
	if n := len(listRecovery(ws.StateDir())); n != 1 || readFile(t, path) != "k" {
		t.Errorf("recovery copies %d", n)
	}
}

func TestReadOnlyInvalidUTF8(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("bin.dat", "ok\xff\xfe")
	ws := e.start(path)
	d := ws.ActiveDoc()
	if !d.ReadOnly() {
		t.Fatal("invalid UTF-8 file is editable")
	}
	d.Buf.Type("x")
	e.step(ws, time.Minute)
	if d.Unsaved() || readFile(t, path) != "ok\xff\xfe" || len(listRecovery(ws.StateDir())) != 0 {
		t.Error("read-only buffer changed or was saved")
	}
	ws.Save(d)
	if !strings.Contains(ws.Status, "Read-only") {
		t.Errorf("status = %q", ws.Status)
	}
}

func TestOpenFileTwiceSwitchesTab(t *testing.T) {
	e := newEnv(t)
	path := e.writeFile("x.txt", "x")
	ws := e.start(path)
	ws.NewScratch()
	d, err := ws.OpenFile(path)
	if err != nil || ws.ActiveDoc() != d || len(ws.Docs()) != 2 {
		t.Fatalf("reopen: %v docs %d", err, len(ws.Docs()))
	}
	if _, err := ws.OpenFile(e.work); err == nil {
		t.Error("opening a folder succeeded")
	}
	if _, err := ws.OpenFile(filepath.Join(e.work, "nope")); err == nil {
		t.Error("opening a missing file succeeded")
	}
}

func TestCompleteAndSuggest(t *testing.T) {
	dir := t.TempDir()
	for _, n := range []string{"alpha.txt", "alpine.md", "beta.txt", ".hidden"} {
		if err := os.WriteFile(filepath.Join(dir, n), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	if got, c := Complete(filepath.Join(dir, "be")); got != filepath.Join(dir, "beta.txt") || len(c) != 1 {
		t.Errorf("single: %q %v", got, c)
	}
	if got, c := Complete(filepath.Join(dir, "al")); got != filepath.Join(dir, "alp") || len(c) != 2 {
		t.Errorf("common prefix: %q %v", got, c)
	}
	if got, _ := Complete(filepath.Join(dir, "su")); got != filepath.Join(dir, "sub")+sep {
		t.Errorf("folder: %q", got)
	}
	if got, c := Complete(dir + sep); got != dir+sep || len(c) != 4 { // hidden file excluded
		t.Errorf("list: %q %v", got, c)
	}
	if got, c := Complete(filepath.Join(dir, "zzz")); got != filepath.Join(dir, "zzz") || c != nil {
		t.Errorf("no match: %q %v", got, c)
	}

	if got := SuggestPath(dir, "  Meeting notes: Q4 plan!  ", ".md"); got != filepath.Join(dir, "Meeting-notes-Q4-plan.md") {
		t.Errorf("suggest: %q", got)
	}
	if got := SuggestPath(dir, "", ""); got != filepath.Join(dir, "untitled.txt") {
		t.Errorf("empty: %q", got)
	}
	if got := SuggestPath(dir, "alpha", ".txt"); got != filepath.Join(dir, "alpha-2.txt") {
		t.Errorf("taken: %q", got)
	}
	if got := SuggestPath(dir, "CON", ".txt"); got != filepath.Join(dir, "CON-file.txt") {
		t.Errorf("reserved: %q", got)
	}
}

func TestMixedEndingsNotice(t *testing.T) {
	e := newEnv(t)
	ws := e.start(e.writeFile("mixed.txt", "a\nb\r\nc"))
	if want := "Mixed line endings: will save as LF"; ws.Status != want {
		t.Errorf("status = %q, want %q", ws.Status, want)
	}

	// Opened later through OpenFile: CRLF first, so CRLF.
	ws.Status = ""
	if _, err := ws.OpenFile(e.writeFile("mixed2.txt", "a\r\nb\nc")); err != nil {
		t.Fatal(err)
	}
	if want := "Mixed line endings: will save as CRLF"; ws.Status != want {
		t.Errorf("status = %q, want %q", ws.Status, want)
	}

	// Pure files say nothing, and switching tabs does not repeat the notice.
	ws.Status = ""
	for _, content := range []string{"a\nb\n", "a\r\nb\r\n"} {
		d, err := ws.OpenFile(e.writeFile("pure.txt", content))
		if err != nil {
			t.Fatal(err)
		}
		if ws.Status != "" {
			t.Errorf("pure file %q set status %q", content, ws.Status)
		}
		ws.Activate(0)
		ws.Activate(len(ws.Docs()) - 1)
		if ws.Status != "" {
			t.Errorf("tab switch set status %q", ws.Status)
		}
		ws.CloseTab(d)
	}
}

func TestMixedEndingsNoticeAtRestore(t *testing.T) {
	e := newEnv(t)
	ws := e.start(e.writeFile("mixed.txt", "a\r\nb\nc"))
	if err := ws.Shutdown(); err != nil {
		t.Fatal(err)
	}
	ws2 := e.start()
	if want := "Mixed line endings: will save as CRLF"; ws2.Status != want {
		t.Errorf("status after restore = %q, want %q", ws2.Status, want)
	}
}
