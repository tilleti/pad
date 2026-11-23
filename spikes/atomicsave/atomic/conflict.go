package atomic

import (
	"crypto/sha256"
	"errors"
	"io"
	"io/fs"
	"os"
	"time"
)

// Record is what we remembered about a file the last time we read or wrote it.
type Record struct {
	ModTime time.Time
	Size    int64
	Hash    [sha256.Size]byte
}

// Snapshot reads path and records its identity. Call it when loading a file.
func Snapshot(path string) (Record, []byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return Record{}, nil, err
	}
	defer f.Close()
	fi, err := f.Stat()
	if err != nil {
		return Record{}, nil, err
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return Record{}, nil, err
	}
	return Record{ModTime: fi.ModTime(), Size: fi.Size(), Hash: sha256.Sum256(data)}, data, nil
}

// Changed reports whether path differs from rec. A missing file counts as
// changed (returned with a nil error). Fast path: same modtime and size means
// unchanged without reading. Otherwise the content hash decides, so a mere
// touch (new mtime, same bytes) is not a conflict.
func Changed(path string, rec Record) (bool, error) {
	fi, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	if fi.Size() == rec.Size && fi.ModTime().Equal(rec.ModTime) {
		return false, nil
	}
	if fi.Size() != rec.Size {
		return true, nil
	}
	cur, _, err := Snapshot(path)
	if err != nil {
		return false, err
	}
	return cur.Hash != rec.Hash, nil
}
