//go:build !windows && !darwin && !linux && !freebsd && !netbsd && !openbsd && !dragonfly

package state

import (
	"errors"
	"os"
)

func tryLock(*os.File) (bool, error) {
	return false, errors.New("instance locking is not supported on this OS")
}

func unlock(*os.File) error { return nil }
