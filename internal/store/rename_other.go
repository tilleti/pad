//go:build !windows

package store

import (
	"errors"
	"os"
	"syscall"
)

// renameOnce: rename(2) already has POSIX semantics (replaces atomically even
// if the target is open elsewhere).
func renameOnce(src, dst string) error { return os.Rename(src, dst) }

func retryable(error) bool { return false }

// syncDir fsyncs a directory so the rename's directory entry is durable.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) {
		return err // EINVAL: filesystem does not support directory fsync
	}
	return nil
}
