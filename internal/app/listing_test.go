package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/state"
)

func startWS(t *testing.T) (*Workspace, state.Dirs) {
	t.Helper()
	root := t.TempDir()
	dirs := state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")}
	ws, err := Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ws.Shutdown() })
	return ws, dirs
}

func refreshPool(ws *Workspace) {
	ws.RefreshPool()
	ws.Drain()
}

func TestPoolListingReadsOnlyChangedTitles(t *testing.T) {
	ws, _ := startWS(t)
	var paths []string
	for i := 0; i < 5; i++ {
		s, _, err := ws.Pool().Create(".txt", []byte(fmt.Sprintf("title %d\nbody", i)))
		if err != nil {
			t.Fatal(err)
		}
		paths = append(paths, s.Path)
	}
	if ws.ScratchesLoaded() {
		t.Fatal("loaded before the first refresh")
	}
	refreshPool(ws)
	if !ws.ScratchesLoaded() || len(ws.Scratches()) != 5 {
		t.Fatalf("loaded=%v n=%d", ws.ScratchesLoaded(), len(ws.Scratches()))
	}
	if ws.LastTitleReads() != 5 {
		t.Errorf("cold refresh read %d titles, want 5", ws.LastTitleReads())
	}
	refreshPool(ws)
	if ws.LastTitleReads() != 0 {
		t.Errorf("unchanged refresh read %d titles, want 0", ws.LastTitleReads())
	}

	// One file changes (new size and time): only it is re-read, and its new
	// title shows.
	if err := os.WriteFile(paths[2], []byte("changed title\nmore body"), 0o600); err != nil {
		t.Fatal(err)
	}
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(paths[2], later, later); err != nil {
		t.Fatal(err)
	}
	refreshPool(ws)
	if ws.LastTitleReads() != 1 {
		t.Errorf("one change read %d titles, want 1", ws.LastTitleReads())
	}
	var titles []string
	for _, s := range ws.Scratches() {
		titles = append(titles, s.Title)
	}
	sort.Strings(titles)
	if titles[0] != "changed title" {
		t.Errorf("titles %v", titles)
	}

	// A new and a deleted file.
	if err := os.Remove(paths[0]); err != nil {
		t.Fatal(err)
	}
	if _, _, err := ws.Pool().Create(".md", []byte("fresh")); err != nil {
		t.Fatal(err)
	}
	refreshPool(ws)
	if len(ws.Scratches()) != 5 || ws.LastTitleReads() != 1 {
		t.Errorf("n=%d reads=%d, want 5 and 1", len(ws.Scratches()), ws.LastTitleReads())
	}
}

func TestPoolRefreshWhileBusyRunsAgain(t *testing.T) {
	ws, _ := startWS(t)
	ws.Pool().Create(".txt", []byte("one"))
	ws.RefreshPool()
	ws.RefreshPool() // asked for while the first runs
	ws.Pool().Create(".txt", []byte("two"))
	ws.Drain()
	ws.Drain()
	if n := len(ws.Scratches()); n < 1 {
		t.Fatalf("scratches %d", n)
	}
}

func TestListingChangedCallback(t *testing.T) {
	ws, _ := startWS(t)
	calls := 0
	ws.SetListingChanged(func() { calls++ })
	ws.RefreshPool()
	ws.Drain()
	if calls != 1 {
		t.Errorf("callback ran %d times, want 1", calls)
	}
}

func mkfile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func rels(files []FolderFile) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Rel)
	}
	return out
}

func TestWalkFolderFilters(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{
		"a.txt", "src/main.go", "src/deep/x.go",
		".hidden", ".git/config", "src/.env",
		"node_modules/p/i.js", "vendor/v.go", "target/t", "dist/d.js", "build/b.js", "src/build/nested.go",
	} {
		mkfile(t, filepath.Join(root, f), 3)
	}
	mkfile(t, filepath.Join(root, "big.bin"), maxFileSize+1)
	mkfile(t, filepath.Join(root, "exactly.bin"), maxFileSize)
	files, trunc := WalkFolder(root, 100)
	if trunc {
		t.Error("truncated")
	}
	want := []string{"a.txt", "exactly.bin", "src/deep/x.go", "src/main.go"}
	got := rels(files)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("got %v, want %v", got, want)
	}
	for _, f := range files {
		if !filepath.IsAbs(f.Path) || f.ModTime.IsZero() {
			t.Errorf("bad entry %+v", f)
		}
	}
}

func TestWalkFolderCap(t *testing.T) {
	root := t.TempDir()
	for i := 0; i < 10; i++ {
		mkfile(t, filepath.Join(root, fmt.Sprintf("f%02d.txt", i)), 1)
	}
	files, trunc := WalkFolder(root, 4)
	if len(files) != 4 || !trunc {
		t.Errorf("len=%d truncated=%v, want 4 and true", len(files), trunc)
	}
	files, trunc = WalkFolder(root, 10) // exactly the cap is not truncated
	if len(files) != 10 || trunc {
		t.Errorf("len=%d truncated=%v, want 10 and false", len(files), trunc)
	}
}

func TestWalkFolderSymlinks(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinks need privileges on Windows")
	}
	root := t.TempDir()
	mkfile(t, filepath.Join(root, "real/a.txt"), 1)
	// A link back to the root would loop forever if followed.
	if err := os.Symlink(root, filepath.Join(root, "real", "loop")); err != nil {
		t.Fatal(err)
	}
	// A link to another folder is not entered either.
	other := t.TempDir()
	mkfile(t, filepath.Join(other, "elsewhere.txt"), 1)
	if err := os.Symlink(other, filepath.Join(root, "linked")); err != nil {
		t.Fatal(err)
	}
	// A link to a file is listed; a broken link is not.
	if err := os.Symlink(filepath.Join(root, "real", "a.txt"), filepath.Join(root, "alias.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, "missing"), filepath.Join(root, "broken")); err != nil {
		t.Fatal(err)
	}
	done := make(chan []string, 1)
	go func() {
		files, _ := WalkFolder(root, 100)
		done <- rels(files)
	}()
	select {
	case got := <-done:
		if fmt.Sprint(got) != fmt.Sprint([]string{"alias.txt", "real/a.txt"}) {
			t.Errorf("got %v", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("walk did not finish: symlink loop followed")
	}

	// The root itself may be a link.
	files, _ := WalkFolder(filepath.Join(root, "linked"), 10)
	if len(files) != 1 || files[0].Rel != "elsewhere.txt" {
		t.Errorf("link as root: %v", rels(files))
	}
}

func TestFolderRefreshAndTruncationNote(t *testing.T) {
	ws, _ := startWS(t)
	root := t.TempDir()
	for i := 0; i < 6; i++ {
		mkfile(t, filepath.Join(root, fmt.Sprintf("f%d.txt", i)), 1)
	}
	ws.listing.walkLimit = 4
	ws.RefreshFolder(root)
	ws.Drain()
	files, got, trunc := ws.Files()
	if len(files) != 4 || !trunc || !ws.FilesLoaded(got) {
		t.Errorf("files=%d truncated=%v loaded=%v", len(files), trunc, ws.FilesLoaded(got))
	}
	// A second folder replaces the first; the stale walk is never shown.
	other := t.TempDir()
	mkfile(t, filepath.Join(other, "only.txt"), 1)
	ws.RefreshFolder(root)
	ws.RefreshFolder(other)
	ws.Drain()
	ws.Drain()
	files, got, trunc = ws.Files()
	if len(files) != 1 || files[0].Rel != "only.txt" || trunc {
		t.Errorf("after switching: %v", rels(files))
	}
	if got != resolved(t, other) && got != other {
		t.Errorf("root %q", got)
	}
}

func resolved(t *testing.T, p string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(p)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestSearchFolderAndLabelRememberedPerPool(t *testing.T) {
	ws, dirs := startWS(t)
	if ws.SearchFolder() != "" {
		t.Error("search folder should default to unset")
	}
	dir := t.TempDir()
	if err := ws.SetSearchFolder(dir); err != nil {
		t.Fatal(err)
	}
	ws.Drain()
	if err := ws.SetSearchFolder(filepath.Join(dir, "missing")); err == nil {
		t.Error("a missing folder was accepted")
	}
	f := filepath.Join(dir, "file.txt")
	mkfile(t, f, 1)
	if err := ws.SetSearchFolder(f); err == nil {
		t.Error("a file was accepted as a folder")
	}
	if err := ws.SetCurrentLabel("Bad Label"); err == nil {
		t.Error("an invalid label was accepted")
	}
	if err := ws.SetCurrentLabel("work"); err != nil {
		t.Fatal(err)
	}
	ws.Shutdown()

	ws2, err := Start(StartOptions{Dirs: dirs, Clock: NewFakeClock()})
	if err != nil {
		t.Fatal(err)
	}
	defer ws2.Shutdown()
	if ws2.SearchFolder() != dir || ws2.CurrentLabel("/x/other") != "work" {
		t.Errorf("not restored: %q %q", ws2.SearchFolder(), ws2.CurrentLabel("/x/other"))
	}
	if !ws2.MouseEnabled() {
		t.Error("mouse choice damaged")
	}
	// An explicit empty choice means "none", not "guess".
	if err := ws2.SetCurrentLabel(""); err != nil {
		t.Fatal(err)
	}
	if ws2.CurrentLabel("/x/work") != "" {
		t.Error("empty label should stay empty")
	}
}

func TestCurrentLabelGuessedFromLaunchFolder(t *testing.T) {
	ws, _ := startWS(t)
	s, _, err := ws.Pool().CreateIn("proj-x", ".txt", []byte("hello"))
	if err != nil || s.Label != "proj-x" {
		t.Fatalf("create: %v %+v", err, s)
	}
	if got := ws.CurrentLabel("/home/me/Proj-X"); got != "proj-x" {
		t.Errorf("guess = %q, want proj-x (folder name lowercased)", got)
	}
	if got := ws.CurrentLabel("/home/me/other"); got != "" {
		t.Errorf("no such label: got %q", got)
	}
}

func TestOpenScratchSwitchesToOpenTab(t *testing.T) {
	ws, _ := startWS(t)
	s, _, _ := ws.Pool().Create(".txt", []byte("abc"))
	d, err := ws.OpenScratch(s.ID)
	if err != nil || len(ws.Docs()) != 2 {
		t.Fatalf("open: %v docs=%d", err, len(ws.Docs()))
	}
	ws.NewScratch()
	d2, err := ws.OpenScratch(s.ID)
	if err != nil || d2 != d || len(ws.Docs()) != 3 || ws.ActiveDoc() != d {
		t.Errorf("did not switch to the open tab")
	}
}

func TestCompleteWord(t *testing.T) {
	words := []string{"work", "writing", "home"}
	if got, names := CompleteWord("ho", words); got != "home" || len(names) != 1 {
		t.Errorf("%q %v", got, names)
	}
	if got, names := CompleteWord("w", words); got != "w" || len(names) != 2 {
		t.Errorf("%q %v", got, names)
	}
	if got, _ := CompleteWord("zz", words); got != "zz" {
		t.Errorf("%q", got)
	}
}
