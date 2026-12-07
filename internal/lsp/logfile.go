package lsp

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// LogMax is the size at which a server's log is rotated (P4-7).
const LogMax = 1 << 20

// Log is a server's log file: stderr and window/logMessage go here. When the
// file would pass its cap it becomes <path>.1 (replacing the previous one)
// and a fresh file starts, so a log never takes more than twice the cap. It
// is safe for concurrent use and never fails the caller: a log that cannot be
// written is silently dropped, since logging must not hurt the editor.
type Log struct {
	path string
	max  int64

	mu     sync.Mutex
	f      *os.File
	size   int64
	closed bool // after Close, writes are dropped (a late stderr line must not reopen the file)
}

// NewLog returns a log at path (created, with its folder, on first write)
// capped at max bytes (LogMax if max <= 0).
func NewLog(path string, max int64) *Log {
	if max <= 0 {
		max = LogMax
	}
	return &Log{path: path, max: max}
}

// Path is the log file's path.
func (l *Log) Path() string { return l.path }

// Write implements io.Writer.
func (l *Log) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closed || l.f == nil && !l.open() {
		return len(p), nil
	}
	if l.size > 0 && l.size+int64(len(p)) > l.max {
		l.f.Close()
		l.f = nil
		os.Remove(l.path + ".1")
		os.Rename(l.path, l.path+".1")
		if !l.open() {
			return len(p), nil
		}
	}
	n, _ := l.f.Write(p)
	l.size += int64(n)
	return len(p), nil
}

func (l *Log) open() bool {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return false
	}
	f, err := os.OpenFile(l.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	fi, err := f.Stat()
	if err != nil {
		f.Close()
		return false
	}
	l.f, l.size = f, fi.Size()
	return true
}

// Printf writes a timestamped line (PAD's own notes: start, exit, errors).
func (l *Log) Printf(format string, args ...any) {
	fmt.Fprintf(l, "%s pad: %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// Close closes the file for good: later writes are dropped, so a server's
// last stderr line cannot reopen it (Windows cannot delete an open file).
func (l *Log) Close() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.closed = true
	if l.f != nil {
		l.f.Close()
		l.f = nil
	}
}
