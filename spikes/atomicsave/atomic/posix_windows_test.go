//go:build windows

package atomic

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestPosixRenameWhileHeldOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// POSIX rename replaces a file whose other handles allow delete
	// (FILE_SHARE_DELETE). Go's os.Open does not, so open the holder directly.
	// Holders without it are covered by cmd/winlock.
	name, _ := syscall.UTF16PtrFromString(p)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)
	st, err := WriteFileOpts(p, []byte("new content"), 0o644, Options{Sync: true, RenameBudget: 2 * time.Second, PosixRename: true})
	if err != nil {
		t.Fatal(err)
	}
	if st.Retries != 0 {
		t.Fatalf("retries=%d, want 0", st.Retries)
	}
	got, _ := os.ReadFile(p)
	if string(got) != "new content" {
		t.Fatalf("got %q", got)
	}
	if n := tempsIn(t, filepath.Dir(p)); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}
