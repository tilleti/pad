package state

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCanonicalSameBeforeAndAfterCreation(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	link := filepath.Join(root, "link")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	child := filepath.Join(link, "a", "pool")
	before, err := canonical(child)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(child, 0o755); err != nil {
		t.Fatal(err)
	}
	after, err := canonical(child)
	if err != nil {
		t.Fatal(err)
	}
	if before != after {
		t.Errorf("canonical changed once the folder existed: %q -> %q", before, after)
	}
}
