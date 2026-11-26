package pool

import (
	"errors"
	"os"
	"testing"

	"github.com/tilleti/pad/internal/store"
)

func TestReplaceNeverMakesConflictCopies(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, "", "old text")
	if err := os.WriteFile(s.Path, []byte("edited!!"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Replace(s.ID, []byte("new text"), st); !errors.Is(err, store.ErrChanged) {
		t.Fatalf("err = %v", err)
	}
	if got, _ := os.ReadFile(s.Path); string(got) != "edited!!" {
		t.Errorf("changed scratch overwritten: %q", got)
	}
	all, _ := p.List()
	if len(all) != 1 {
		t.Errorf("a conflict copy was made: %d files", len(all))
	}
	_, st, _ = p.Read(s.ID)
	if _, err := p.Replace(s.ID, []byte("new text"), st); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(s.Path); string(got) != "new text" {
		t.Errorf("got %q", got)
	}
	if _, err := p.Replace("nosuchid", nil, st); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing scratch: %v", err)
	}
}
