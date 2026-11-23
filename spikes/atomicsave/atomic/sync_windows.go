package atomic

import (
	"errors"
	"os"
	"syscall"

	"golang.org/x/sys/windows"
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

// renameOnce renames src over dst. With posix it first tries a POSIX-semantics
// rename (see rename_windows.go) and falls back to os.Rename if unsupported.
func renameOnce(src, dst string, posix bool) error {
	if posix {
		err := posixRename(src, dst)
		if err == nil || !(errors.Is(err, windows.ERROR_INVALID_PARAMETER) || errors.Is(err, windows.ERROR_NOT_SUPPORTED)) {
			return err
		}
	}
	return os.Rename(src, dst)
}
