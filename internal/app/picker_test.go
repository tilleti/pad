package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func mkfiles(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, n := range names {
		p := filepath.Join(dir, n)
		if strings.HasSuffix(n, "/") {
			if err := os.MkdirAll(p, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func names(es []Entry) []string {
	out := make([]string, len(es))
	for i, e := range es {
		out[i] = e.Name
	}
	return out
}

func TestReadFolderOrderAndHiddenLast(t *testing.T) {
	dir := t.TempDir()
	mkfiles(t, dir, "banana.txt", "Apple.txt", "zeta/", "Alpha/", ".hidden", ".git/", "cherry.go")
	f := ReadFolder(dir)
	if f.Err != nil {
		t.Fatal(f.Err)
	}
	want := []string{"..", "Alpha", "zeta", "Apple.txt", "banana.txt", "cherry.go", ".git", ".hidden"}
	if got := names(f.Entries); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
	if f.Entries[0].Kind != EntryParent || f.Entries[0].Path != filepath.Dir(dir) {
		t.Errorf("parent entry = %+v", f.Entries[0])
	}
	if f.Entries[1].Kind != EntryDir || f.Entries[3].Kind != EntryFile || !f.Entries[6].Hidden || f.Entries[5].Hidden {
		t.Errorf("kinds/hidden wrong: %+v", f.Entries)
	}
	if got := f.Entries[1].Label(); got != "Alpha"+string(filepath.Separator) {
		t.Errorf("folder label = %q", got)
	}
}

func TestReadFolderAtRootHasNoParent(t *testing.T) {
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = filepath.VolumeName(os.TempDir()) + `\`
	}
	f := ReadFolder(root)
	for _, e := range f.Entries {
		if e.Kind == EntryParent && !isWindows {
			t.Fatal("root has a .. entry")
		}
	}
}

func TestReadFolderUnreadable(t *testing.T) {
	f := ReadFolder(filepath.Join(t.TempDir(), "nope"))
	if f.Err == nil || !strings.HasPrefix(f.Err.Error(), "Cannot read folder: ") {
		t.Fatalf("err = %v", f.Err)
	}
	if len(f.Entries) != 1 || f.Entries[0].Kind != EntryParent {
		t.Errorf("want only .., got %+v", f.Entries)
	}
}

func TestReadFolderLargeFolder(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 10000; i++ {
		if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("f%05d.txt", i)), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if f := ReadFolder(dir); len(f.Entries) != 10001 {
		t.Fatalf("entries = %d", len(f.Entries))
	}
}

func TestDriveListAndParent(t *testing.T) {
	oldW, oldD := isWindows, listDrives
	defer func() { isWindows, listDrives = oldW, oldD }()
	listDrives = func() []string { return []string{`C:\`, `D:\`} }
	f := ReadFolder("")
	if f.Dir != "" || fmt.Sprint(names(f.Entries)) != `[C:\ D:\]` || f.Entries[0].Kind != EntryDrive {
		t.Fatalf("drives = %+v", f)
	}
	if !f.Entries[0].IsFolder() {
		t.Errorf("drive entry is not a folder: %+v", f.Entries[0])
	}
	// From a filesystem root, Windows goes to the drive list; others stop.
	root := string(filepath.Separator)
	if runtime.GOOS == "windows" {
		root = `C:\`
	}
	isWindows = true
	if p, ok := ParentFolder(root); !ok || p != "" {
		t.Errorf("windows: ParentFolder(root) = %q, %v", p, ok)
	}
	if _, ok := ParentFolder(""); ok {
		t.Error("drive list has a parent")
	}
	isWindows = false
	if _, ok := ParentFolder(root); ok {
		t.Error("non-windows root has a parent")
	}
}

func TestIsPathInput(t *testing.T) {
	oldW := isWindows
	defer func() { isWindows = oldW }()
	for _, s := range []string{"/usr", "~", "~/x", "..", "../x", "./x"} {
		for _, w := range []bool{false, true} {
			isWindows = w
			if !IsPathInput(s) {
				t.Errorf("IsPathInput(%q) windows=%v = false", s, w)
			}
		}
	}
	isWindows = true
	for _, s := range []string{"", "notes", "a/b", ".git", "x.txt", "c"} {
		if IsPathInput(s) {
			t.Errorf("IsPathInput(%q) = true", s)
		}
	}
	for _, s := range []string{`C:`, `c:\x`, `D:/y`, `\\server\share`, `\x`} {
		if !IsPathInput(s) {
			t.Errorf("windows: IsPathInput(%q) = false", s)
		}
	}
	isWindows = false
	for _, s := range []string{`C:`, `c:\x`, `\\server\share`} {
		if IsPathInput(s) {
			t.Errorf("non-windows: IsPathInput(%q) = true", s)
		}
	}
}

func TestResolvePath(t *testing.T) {
	base := t.TempDir()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home folder")
	}
	if got := ResolvePath(base, "~"); got != filepath.Clean(home) {
		t.Errorf("~ = %q, want %q", got, home)
	}
	if got := ResolvePath(base, "~/docs"); got != filepath.Join(home, "docs") {
		t.Errorf("~/docs = %q", got)
	}
	if got := ResolvePath(base, "../x"); got != filepath.Join(filepath.Dir(base), "x") {
		t.Errorf("../x = %q", got)
	}
	if got := ResolvePath(base, ".."); got != filepath.Dir(base) {
		t.Errorf(".. = %q", got)
	}
	abs := filepath.Join(base, "a", "..", "b")
	if got := ResolvePath(filepath.Join(base, "elsewhere"), abs); got != filepath.Join(base, "b") {
		t.Errorf("abs = %q", got)
	}
	if runtime.GOOS == "windows" {
		if got := ResolvePath(base, "c:"); got != `c:\` {
			t.Errorf("c: = %q", got)
		}
	}
}

func TestCompletePathRelative(t *testing.T) {
	root := t.TempDir()
	base := filepath.Join(root, "sub")
	mkfiles(t, root, "sub/", "sibling.txt", "side/")
	sep := string(filepath.Separator)
	got, cands := CompletePath(base, ".."+sep+"sibl")
	if got != ".."+sep+"sibling.txt" || len(cands) != 1 {
		t.Errorf("complete = %q %v", got, cands)
	}
	got, cands = CompletePath(base, ".."+sep+"si")
	if got != ".."+sep+"si" || len(cands) != 2 {
		t.Errorf("ambiguous = %q %v", got, cands)
	}
	if got, _ := CompletePath(base, ".."); got != ".."+sep {
		t.Errorf(".. = %q", got)
	}
	if got, _ := CompletePath(base, "~"); got != "~"+sep {
		t.Errorf("~ = %q", got)
	}
	if got, _ := CompletePath(base, root+sep+"si"); got != root+sep+"si" {
		t.Errorf("abs ambiguous = %q", got)
	}
}

// --- recents ---

func TestRecentsPersistTrimAndSkipMissing(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	var files []string
	for i := 0; i < 12; i++ {
		d := filepath.Join(e.work, fmt.Sprintf("d%02d", i))
		mkfiles(t, e.work, fmt.Sprintf("d%02d/", i))
		f := filepath.Join(d, "f.txt")
		mkfiles(t, d, "f.txt")
		files = append(files, f)
		if _, err := ws.OpenFile(f); err != nil {
			t.Fatal(err)
		}
	}
	rec := ws.RecentEntries()
	nf, nd := 0, 0
	for _, r := range rec {
		switch r.Kind {
		case EntryRecentFile:
			nf++
		case EntryRecentFolder:
			nd++
		}
	}
	if nf != 10 || nd != 10 {
		t.Fatalf("recents: %d files, %d folders, want 10 each", nf, nd)
	}
	if rec[0].Path != files[11] || rec[0].Name != "f.txt" || rec[0].Hint != filepath.Dir(files[11]) {
		t.Errorf("newest first: %+v", rec[0])
	}
	// The 2 oldest were trimmed.
	for _, r := range rec {
		if r.Path == files[0] || r.Path == files[1] {
			t.Errorf("old entry kept: %+v", r)
		}
	}

	// A missing file or folder is skipped when the list is read.
	if err := os.Remove(files[11]); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Dir(files[10])); err != nil {
		t.Fatal(err)
	}
	rec = ws.RecentEntries()
	if rec[0].Path != files[9] {
		t.Errorf("missing file not skipped: %+v", rec[0])
	}
	for _, r := range rec {
		if r.Path == files[11] || r.Path == files[10] || r.Path == filepath.Dir(files[10]) {
			t.Errorf("missing entry listed: %+v", r)
		}
	}

	// Reopening a file moves it to the front without duplicating it.
	if _, err := ws.OpenFile(files[5]); err != nil {
		t.Fatal(err)
	}
	rec = ws.RecentEntries()
	if rec[0].Path != files[5] {
		t.Errorf("reopened file not first: %+v", rec[0])
	}
	count := 0
	for _, r := range rec {
		if r.Path == files[5] {
			count++
		}
	}
	if count != 1 {
		t.Errorf("file listed %d times", count)
	}
}

func TestRecentsUnreadableFileStartsOver(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	if err := os.WriteFile(ws.recentPath(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ws.RecentEntries(); len(got) != 0 {
		t.Errorf("got %v", got)
	}
	f := filepath.Join(e.work, "a.txt")
	mkfiles(t, e.work, "a.txt")
	if _, err := ws.OpenFile(f); err != nil {
		t.Fatal(err)
	}
	if got := ws.RecentEntries(); len(got) != 2 {
		t.Errorf("after open: %v", got)
	}
}
