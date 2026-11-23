package pool

import (
	"errors"
	"os"
	"testing"
)

func TestRestore(t *testing.T) {
	p := newTestPool(t)
	s, st := mustCreate(t, p, ".txt", "hello")
	if err := os.Remove(s.Path); err != nil {
		t.Fatal(err)
	}
	if res, err := p.Save(s.ID, []byte("x"), st); err != nil || !res.Missing {
		t.Fatalf("Save after delete = %+v, %v; want Missing", res, err)
	}
	res, err := p.Restore(s.ID, ".txt", []byte("back"))
	if err != nil || res.Conflict || res.Stamp.IsZero() {
		t.Fatalf("Restore = %+v, %v", res, err)
	}
	if got, _ := os.ReadFile(s.Path); string(got) != "back" {
		t.Errorf("restored file = %q", got)
	}
	// The file exists now: Restore must not overwrite it.
	res, err = p.Restore(s.ID, ".txt", []byte("again"))
	if err != nil || !res.Conflict {
		t.Fatalf("second Restore = %+v, %v; want conflict copy", res, err)
	}
	if got, _ := os.ReadFile(s.Path); string(got) != "back" {
		t.Errorf("existing file was touched: %q", got)
	}
	if _, err := p.Restore("nope", ".txt", nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("bad id: %v", err)
	}
	if _, err := p.Restore(s.ID, "txt", nil); !errors.Is(err, ErrBadExt) {
		t.Errorf("bad ext: %v", err)
	}
}
