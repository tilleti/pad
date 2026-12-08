package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A server may write the URI of a document PAD sent in another form; the
// document is still found, under PAD's URI.
func TestServerDocByOtherURI(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "m.py")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	ours := PathToURI(f)
	e := &docEntry{}
	s := &Server{docs: map[string]*docEntry{ours: e}}

	// The other form: the unresolved path on macOS (/var for /private/var),
	// a lower-case drive with an escaped colon on Windows.
	theirs := "file://" + filepath.ToSlash(f)
	if runtime.GOOS == "windows" {
		long := LongPath(f)
		theirs = "file:///" + strings.ToLower(long[:1]) + "%3A" + filepath.ToSlash(long[2:])
	}
	if u, got := s.docLocked(theirs); got != e || u != ours {
		t.Errorf("docLocked(%s) = %s, %v; want %s", theirs, u, got, ours)
	}
	if u, got := s.docLocked(ours); got != e || u != ours {
		t.Errorf("docLocked(own URI) = %s, %v", u, got)
	}
	if _, got := s.docLocked(PathToURI(filepath.Join(dir, "other.py"))); got != nil {
		t.Error("another file matched")
	}
}
