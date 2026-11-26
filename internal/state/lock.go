package state

import (
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const lockName = "instance.lock"

// Lock is a held instance lock. The OS drops it when the process exits, even
// on a crash, so it can never go stale.
type Lock struct {
	f *os.File
}

// AcquireFirst tries to take the per-pool instance lock without blocking.
// first is true (and lock non-nil) if this process is the first instance;
// false with a nil error means another process holds it.
func AcquireFirst(poolStateDir string) (lock *Lock, first bool, err error) {
	f, err := os.OpenFile(filepath.Join(poolStateDir, lockName), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return nil, false, fmt.Errorf("state: %w", err)
	}
	ok, err := tryLock(f)
	if err != nil {
		f.Close()
		return nil, false, fmt.Errorf("state: lock: %w", err)
	}
	if !ok {
		f.Close()
		return nil, false, nil
	}
	// Diagnostics only; failures here must not lose the lock.
	if f.Truncate(0) == nil {
		fmt.Fprintf(f, "pid %d\nstarted %s\n", os.Getpid(), time.Now().Format(time.RFC3339))
	}
	return &Lock{f: f}, true, nil
}

// Release drops the lock. Safe to call more than once.
func (l *Lock) Release() error {
	if l == nil || l.f == nil {
		return nil
	}
	f := l.f
	l.f = nil
	uerr := unlock(f)
	cerr := f.Close()
	if uerr != nil {
		return uerr
	}
	return cerr
}
