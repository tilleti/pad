package pool

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/tilleti/pad/internal/store"
)

func TestPromoteReplace(t *testing.T) {
	p := newTestPool(t)
	s, _ := mustCreate(t, p, "", "draft")
	dest := filepath.Join(t.TempDir(), "final.txt")
	if err := os.WriteFile(dest, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, st, _ := store.Read(dest)
	if err := os.WriteFile(dest, []byte("changed!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.PromoteReplace(s.ID, dest, []byte("new"), st); !errors.Is(err, ErrChanged) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "changed!" {
		t.Error("dest overwritten")
	}
	if _, err := os.Stat(s.Path); err != nil {
		t.Error("pool copy lost")
	}
	_, st, _ = store.Read(dest)
	if _, err := p.PromoteReplace(s.ID, dest, []byte("new"), st); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(dest); string(got) != "new" {
		t.Errorf("dest = %q", got)
	}
	if _, err := os.Stat(s.Path); !errors.Is(err, os.ErrNotExist) {
		t.Error("pool copy not removed after verify")
	}
}
