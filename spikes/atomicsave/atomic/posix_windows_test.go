//go:build windows

package atomic

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPosixRenameWhileHeldOpen(t *testing.T) {
	p := filepath.Join(t.TempDir(), "held.txt")
	if err := os.WriteFile(p, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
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
