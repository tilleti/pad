// Package atomic is the throwaway spike for PAD's atomic-save approach
// (AGENTS.md invariants 2 and 3). It writes via temp file + fsync + rename and
// provides a changed-on-disk check.
package atomic

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Options tunes WriteFileOpts.
type Options struct {
	// Sync fsyncs the temp file before rename and the parent directory after
	// (non-Windows). Turn off only to measure its cost.
	Sync bool
	// RenameBudget is the total time to keep retrying a rename that fails with
	// a sharing/access-denied error (Windows only). Zero means no retry.
	RenameBudget time.Duration
	// PosixRename (Windows only, no-op elsewhere) renames with POSIX
	// semantics so the target can be replaced while other processes have it
	// open. Falls back to os.Rename where the OS or filesystem lacks support.
	PosixRename bool
}

// DefaultOptions is what WriteFile uses.
var DefaultOptions = Options{Sync: true, RenameBudget: 2 * time.Second}

// Stats describes one write.
type Stats struct {
	Retries int           // rename attempts beyond the first
	Elapsed time.Duration // wall time of the whole write
	Record  Record        // identity of the file as written, for later Changed checks
}

// WriteFile atomically replaces path with data. Readers see either the old or
// the new complete file, never a partial one. If the target exists its mode is
// kept; otherwise perm is used.
func WriteFile(path string, data []byte, perm fs.FileMode) error {
	_, err := WriteFileOpts(path, data, perm, DefaultOptions)
	return err
}

// WriteFileOpts is WriteFile with options and statistics.
func WriteFileOpts(path string, data []byte, perm fs.FileMode, o Options) (st Stats, err error) {
	start := time.Now()
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return st, err
	}
	tmp := f.Name()
	closed := false
	defer func() {
		if err != nil {
			if !closed {
				f.Close()
			}
			os.Remove(tmp) // best effort; never leave a stray temp behind on failure
		}
	}()

	if _, err = f.Write(data); err != nil {
		return st, err
	}
	if o.Sync {
		if err = f.Sync(); err != nil {
			return st, err
		}
	}
	mode := perm
	if fi, e := os.Stat(path); e == nil {
		mode = fi.Mode().Perm()
	}
	if err = f.Chmod(mode); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return st, err
	}
	fi, err := f.Stat()
	if err != nil {
		return st, err
	}
	err = f.Close()
	closed = true
	if err != nil {
		return st, err
	}

	st.Retries, err = renameRetry(tmp, path, o.RenameBudget, o.PosixRename)
	if err != nil {
		return st, err
	}
	if o.Sync {
		if err = syncDir(dir); err != nil {
			// The rename happened; the data is in place but durability of the
			// directory entry is unconfirmed. Report it, do not remove tmp (gone).
			st.Elapsed = time.Since(start)
			return st, err
		}
	}
	st.Elapsed = time.Since(start)
	st.Record = Record{ModTime: fi.ModTime(), Size: fi.Size(), Hash: sha256.Sum256(data)}
	return st, nil
}

// renameRetry renames, retrying with exponential backoff while the error is
// one retryable() accepts (platform specific), until budget is spent.
func renameRetry(src, dst string, budget time.Duration, posix bool) (retries int, err error) {
	deadline := time.Now().Add(budget)
	delay := 5 * time.Millisecond
	for {
		err = renameOnce(src, dst, posix)
		if err == nil || !retryable(err) || !time.Now().Add(delay).Before(deadline) {
			return retries, err
		}
		time.Sleep(delay)
		retries++
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}
