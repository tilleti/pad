package store

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestReplaceAndRemove(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f")
	if err := os.WriteFile(p, []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, st, _ := Read(p)
	// A different size: Check compares mtime and size first (D-44), and two
	// same-size writes within one filesystem clock tick look unchanged.
	if _, err := Replace(p, []byte("bb"), 0o644, st); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "bb" {
		t.Errorf("file = %q", got)
	}
	if _, err := Replace(p, []byte("c"), 0o644, st); !errors.Is(err, ErrChanged) {
		t.Errorf("stale stamp: err = %v", err)
	}
	if got, _ := os.ReadFile(p); string(got) != "bb" {
		t.Errorf("stale replace wrote: %q", got)
	}
	if err := Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := Remove(p); err != nil {
		t.Errorf("removing a missing file: %v", err)
	}
	if _, err := Replace(p, []byte("d"), 0o644, st); !errors.Is(err, ErrChanged) {
		t.Errorf("missing target: err = %v", err)
	}
}
