package store

import (
	"crypto/sha256"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// RenameBudget is the total time Write keeps retrying a rename that fails
// because another process holds the target (Windows only). Tests lower it.
var RenameBudget = 2 * time.Second

// Write atomically replaces path with data: temp file in the same directory,
// write, fsync, close, rename over the target, then fsync the directory
// (non-Windows). Readers see the old or the new complete file, never a partial
// one. An existing target keeps its mode; otherwise perm is used. The temp
// file is removed on any failure.
//
// If only the final directory fsync fails, the data is in place: Write returns
// the valid Stamp together with the error.
func Write(path string, data []byte, perm fs.FileMode) (Stamp, error) {
	dir, base := filepath.Split(path)
	if dir == "" {
		dir = "."
	}
	f, err := os.CreateTemp(dir, "."+base+".tmp-*")
	if err != nil {
		return Stamp{}, err
	}
	tmp := f.Name()
	closed, renamed := false, false
	defer func() {
		if !renamed {
			if !closed {
				f.Close()
			}
			os.Remove(tmp)
		}
	}()

	if _, err = f.Write(data); err != nil {
		return Stamp{}, err
	}
	if err = f.Sync(); err != nil {
		return Stamp{}, err
	}
	mode := perm
	if fi, e := os.Stat(path); e == nil {
		mode = fi.Mode().Perm()
	}
	if err = f.Chmod(mode); err != nil && !errors.Is(err, errors.ErrUnsupported) {
		return Stamp{}, err
	}
	fi, err := f.Stat()
	if err != nil {
		return Stamp{}, err
	}
	err = f.Close()
	closed = true
	if err != nil {
		return Stamp{}, err
	}
	if err = renameRetry(tmp, path, RenameBudget); err != nil {
		return Stamp{}, err
	}
	renamed = true
	st := Stamp{ModTime: fi.ModTime(), Size: int64(len(data)), Hash: sha256.Sum256(data)}
	if err = syncDir(dir); err != nil {
		return st, err
	}
	return st, nil
}

// renameRetry renames, retrying with exponential backoff (5ms doubling to
// 250ms) while the error is one retryable accepts, until budget is spent.
func renameRetry(src, dst string, budget time.Duration) error {
	deadline := time.Now().Add(budget)
	delay := 5 * time.Millisecond
	for {
		err := renameOnce(src, dst)
		if err == nil || !retryable(err) || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}

// Result describes what SafeWrite did.
type Result struct {
	Stamp        Stamp  // stamp of the file written (target, or the conflict copy)
	Conflict     bool   // target changed on disk; our text is in ConflictPath
	ConflictPath string // set when Conflict
	Missing      bool   // target was deleted; nothing written, caller offers re-save
}

// SafeWrite is the D-19/D-21 write. last is the Stamp from our last Read or
// Write of path (zero for a file we never read).
//
//   - Target changed on disk, or exists while last is zero: data is written to
//     a conflict copy beside it and the target is left untouched.
//   - Target missing while last is non-zero: nothing is written (Missing); the
//     caller keeps the text and may call Write to re-save.
//   - Otherwise: Write.
func SafeWrite(path string, data []byte, perm fs.FileMode, last Stamp) (Result, error) {
	if last.IsZero() {
		_, err := os.Stat(path)
		if err == nil {
			return writeConflict(path, data, perm)
		}
		if !errors.Is(err, fs.ErrNotExist) {
			return Result{}, err
		}
	} else {
		status, _, err := Check(path, last)
		if err != nil {
			return Result{}, err
		}
		switch status {
		case Changed:
			return writeConflict(path, data, perm)
		case Missing:
			return Result{Missing: true}, nil
		}
	}
	st, err := Write(path, data, perm)
	return Result{Stamp: st}, err
}

func writeConflict(path string, data []byte, perm fs.FileMode) (Result, error) {
	cp, err := conflictPath(path, time.Now())
	if err != nil {
		return Result{}, err
	}
	st, err := Write(cp, data, perm)
	return Result{Stamp: st, Conflict: true, ConflictPath: cp}, err
}

// conflictPath returns <stem>.conflict-<YYYYMMDD-HHMMSS><ext> beside path,
// adding -2, -3, ... before the extension if the name is taken.
func conflictPath(path string, now time.Time) (string, error) {
	dir, base := filepath.Split(path)
	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	if stem == "" { // dotfile such as ".bashrc": no extension
		stem, ext = base, ""
	}
	ts := now.Format("20060102-150405")
	for n := 1; ; n++ {
		name := stem + ".conflict-" + ts
		if n > 1 {
			name += "-" + strconv.Itoa(n)
		}
		p := filepath.Join(dir, name+ext)
		_, err := os.Lstat(p)
		if errors.Is(err, fs.ErrNotExist) {
			return p, nil
		}
		if err != nil {
			return "", err
		}
	}
}

// SweepTemps removes stale temp files (".*.tmp-*", left by a crash between
// create and rename) in dir, non-recursively, that are older than olderThan.
func SweepTemps(dir string, olderThan time.Duration) (removed int, err error) {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return 0, err
	}
	cutoff := time.Now().Add(-olderThan)
	for _, e := range ents {
		if ok, _ := filepath.Match(".*.tmp-*", e.Name()); !ok || e.IsDir() {
			continue
		}
		fi, ierr := e.Info()
		if ierr != nil || !fi.Mode().IsRegular() || fi.ModTime().After(cutoff) {
			continue
		}
		if rerr := os.Remove(filepath.Join(dir, e.Name())); rerr != nil {
			if err == nil {
				err = rerr
			}
			continue
		}
		removed++
	}
	return removed, err
}

// ErrChanged is returned by Replace when the target is no longer the file we
// recorded: it was edited or deleted behind our back, so nothing is written.
var ErrChanged = errors.New("store: file changed on disk")

// Replace atomically overwrites an existing file the user agreed to replace
// (Save As over an existing file). last is the Stamp recorded when the user
// was asked: if the target no longer matches it (changed, or gone), nothing is
// written and ErrChanged is returned (invariant 3). Unlike SafeWrite it never
// makes a conflict copy; the caller reports the refusal.
func Replace(path string, data []byte, perm fs.FileMode, last Stamp) (Stamp, error) {
	status, _, err := Check(path, last)
	if err != nil {
		return Stamp{}, err
	}
	if status != Unchanged {
		return Stamp{}, ErrChanged
	}
	return Write(path, data, perm)
}

// Remove deletes path. On Windows another process may briefly hold the file,
// so it retries with the same backoff as Write's rename. A file that is
// already gone is not an error.
func Remove(path string) error {
	deadline := time.Now().Add(RenameBudget)
	delay := 5 * time.Millisecond
	for {
		err := os.Remove(path)
		if err == nil || errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if !retryable(err) || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}
