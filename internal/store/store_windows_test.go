//go:build windows

package store

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestWindowsPosixRenameWhileHeldOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// POSIX rename replaces a file whose other handles allow delete
	// (FILE_SHARE_DELETE). Go's os.Open does not, so open the holder directly.
	name, _ := syscall.UTF16PtrFromString(p)
	h, err := syscall.CreateFile(name, syscall.GENERIC_READ,
		syscall.FILE_SHARE_READ|syscall.FILE_SHARE_WRITE|syscall.FILE_SHARE_DELETE,
		nil, syscall.OPEN_EXISTING, syscall.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer syscall.CloseHandle(h)

	start := time.Now()
	if _, err := Write(p, []byte("new content"), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > time.Second {
		t.Fatalf("took %v; expected no retries", d)
	}
	if got := mustRead(t, p); got != "new content" {
		t.Fatalf("got %q", got)
	}
	if n := tempsIn(t, filepath.Dir(p)); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}

func TestWindowsRetryWhileHeldWithoutShareDelete(t *testing.T) {
	p := filepath.Join(t.TempDir(), "locked.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	// os.Open on Windows does not set FILE_SHARE_DELETE, so renaming over the
	// target fails with a sharing/access error until we close it.
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		time.Sleep(300 * time.Millisecond)
		f.Close()
	}()
	if _, err := Write(p, []byte("after retries"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, p); got != "after retries" {
		t.Fatalf("got %q", got)
	}
	if n := tempsIn(t, filepath.Dir(p)); len(n) != 0 {
		t.Fatalf("leftover temps: %v", n)
	}
}
