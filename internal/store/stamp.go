package store

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// Stamp is the identity of a file as last read or written by us.
// The zero Stamp means "never read": a new file.
type Stamp struct {
	ModTime time.Time
	Size    int64
	Hash    [sha256.Size]byte
}

// IsZero reports whether s is the zero Stamp.
func (s Stamp) IsZero() bool { return s == Stamp{} }

// Status is the result of comparing a file on disk with a Stamp.
type Status int

const (
	Unchanged Status = iota // same bytes as when we last read or wrote it
	Changed                 // different bytes
	Missing                 // no such file
)

func (s Status) String() string {
	switch s {
	case Unchanged:
		return "unchanged"
	case Changed:
		return "changed"
	case Missing:
		return "missing"
	}
	return "unknown"
}

// Read returns the whole file and its Stamp. The file is closed before
// returning.
func Read(path string) ([]byte, Stamp, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, Stamp{}, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return nil, Stamp{}, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return nil, Stamp{}, err
	}
	return data, Stamp{ModTime: fi.ModTime(), Size: int64(len(data)), Hash: sha256.Sum256(data)}, nil
}

// Check compares path with last. Same mtime and size is Unchanged without
// reading. Otherwise the content hash decides: identical bytes are Unchanged
// (a touch is not a change) and the returned Stamp carries the new mtime so
// the caller can update its record. Changed returns the current stamp too.
// A missing file returns Missing with a zero Stamp and a nil error.
func Check(path string, last Stamp) (Status, Stamp, error) {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Missing, Stamp{}, nil
		}
		return Unchanged, Stamp{}, err
	}
	if fi.Size() == last.Size && fi.ModTime().Equal(last.ModTime) {
		return Unchanged, last, nil
	}
	_, cur, err := Read(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Missing, Stamp{}, nil
		}
		return Unchanged, Stamp{}, err
	}
	if cur.Hash == last.Hash && cur.Size == last.Size {
		return Unchanged, cur, nil
	}
	return Changed, cur, nil
}
