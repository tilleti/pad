//go:build !windows

package atomic

import (
	"errors"
	"os"
	"syscall"
)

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

func retryable(error) bool { return false }

// renameOnce: POSIX rename semantics are the default here, so posix is a no-op.
func renameOnce(src, dst string, _ bool) error { return os.Rename(src, dst) }
