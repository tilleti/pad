package atomic

import (
	"errors"
	"syscall"
)

// Windows cannot fsync a directory; NTFS journals metadata, so skip it.
func syncDir(string) error { return nil }

// retryable: another process holds the target open without FILE_SHARE_DELETE
// (editors, antivirus, indexers, backup agents, cloud sync clients).
func retryable(err error) bool {
	return errors.Is(err, syscall.Errno(32)) || // ERROR_SHARING_VIOLATION
		errors.Is(err, syscall.ERROR_ACCESS_DENIED) ||
		errors.Is(err, syscall.Errno(33)) // ERROR_LOCK_VIOLATION
}
