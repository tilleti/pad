package lsp

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/tilleti/pad/internal/store"
)

// Mirrors are the copies of scratches that language servers see (P4-9). All
// scratches live in one pool folder, so served in place a server would treat
// every .go scratch as one package; instead each scratch is a one-file
// project of its own:
//
//	<root>/<id>/<id><ext>
//
// The name carries the ID and the extension only, never the pin marker or the
// label, so renaming or pinning a scratch does not move its mirror. The folder
// is machine-local state (invariant 5), under <state>/lsp/scratch.
type Mirrors struct{ Root string }

// Dir is the folder of scratch id: also its project root.
func (m Mirrors) Dir(id string) string { return filepath.Join(m.Root, id) }

// Path is the mirror file of scratch id with extension ext (with the dot).
func (m Mirrors) Path(id, ext string) string { return filepath.Join(m.Dir(id), id+ext) }

// Write makes the mirror of scratch id hold data, atomically (a server may be
// reading it), and removes the scratch's other mirror files: after a
// language change the old extension's file would otherwise stay. It returns
// the mirror's path.
func (m Mirrors) Write(id, ext string, data []byte) (string, error) {
	dir := m.Dir(id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := m.Path(id, ext)
	if _, err := store.Write(path, data, 0o600); err != nil {
		return "", err
	}
	if ents, err := os.ReadDir(dir); err == nil {
		for _, e := range ents {
			n := e.Name()
			if n != filepath.Base(path) && !e.IsDir() && strings.HasPrefix(n, id+".") {
				os.Remove(filepath.Join(dir, n))
			}
		}
	}
	return path, nil
}

// Remove deletes the whole mirror folder of scratch id (a missing one is not
// an error). It removes whatever a server left inside, a cache for example.
func (m Mirrors) Remove(id string) error {
	if id == "" || id == "." || id == ".." || id != filepath.Base(id) {
		return errors.New("lsp: bad scratch id")
	}
	if err := os.RemoveAll(m.Dir(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// Owner reports which scratch a path inside the mirrors folder belongs to
// (the first folder below Root). Locations a server returns in a mirror map
// back to that scratch's tab.
func (m Mirrors) Owner(path string) (id string, ok bool) {
	if id, ok := m.owner(m.Root, path); ok {
		return id, true
	}
	// The server may write the path in another form (a short Windows name
	// expanded, a symbolic link resolved): compare the real paths.
	return m.owner(RealPath(m.Root), RealPath(path))
}

func (m Mirrors) owner(root, path string) (id string, ok bool) {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", false
	}
	id, _, _ = strings.Cut(rel, string(filepath.Separator))
	return id, id != ""
}

// Sweep removes the mirror folders of scratches for which keep(id) is false
// (they were deleted since): done at startup, off the UI goroutine. It
// returns how many it removed.
func (m Mirrors) Sweep(keep func(id string) bool) (removed int, err error) {
	ents, err := os.ReadDir(m.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	for _, e := range ents {
		if !e.IsDir() || keep(e.Name()) {
			continue
		}
		if rerr := m.Remove(e.Name()); rerr != nil {
			err = rerr
			continue
		}
		removed++
	}
	return removed, err
}
