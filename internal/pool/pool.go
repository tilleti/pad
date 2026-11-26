package pool

import (
	"bytes"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/tilleti/pad/internal/store"
)

var (
	ErrNotFound   = errors.New("pool: scratch not found")
	ErrChanged    = errors.New("pool: file changed on disk")
	ErrDestExists = errors.New("pool: destination already exists")
	ErrBadExt     = errors.New("pool: invalid extension")
	ErrVerify     = errors.New("pool: promoted file does not match; pool copy kept")
)

const (
	defaultExt = ".txt"
	trashDir   = "trash"
	filePerm   = 0o600
	dirPerm    = 0o700
	titleBytes = 4096
	titleRunes = 80
	emptyTitle = "(empty)"
	conflictAt = ".conflict-"
)

// Scratch describes one file in the pool.
type Scratch struct {
	ID       string
	Ext      string // with the leading dot, e.g. ".txt"
	Path     string // absolute path
	Title    string // first non-empty line, at most 80 runes (D-15)
	ModTime  time.Time
	Size     int64
	Conflict bool // a conflict copy (<id>.conflict-<time><ext>), listed so the user can find it
}

// Pool is the scratch pool rooted at one folder.
type Pool struct {
	root string
	now  func() time.Time // injectable for tests
	rnd  io.Reader        // injectable for tests

	mu       sync.Mutex // guards the monotonic ID state
	started  bool
	lastMS   uint64
	lastRand [10]byte
}

// Open creates the root folder if needed (0700) and sweeps stale temp files
// left by a crash (D-44). Sweep errors are ignored: they must not block start.
func Open(root string) (*Pool, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(abs, dirPerm); err != nil {
		return nil, err
	}
	_, _ = store.SweepTemps(abs, time.Minute)
	return &Pool{root: abs, now: time.Now, rnd: rand.Reader}, nil
}

// Root returns the absolute pool folder.
func (p *Pool) Root() string { return p.root }

// ValidExt reports whether ext (with its dot) is acceptable for a scratch.
func ValidExt(ext string) bool { return validExt(ext) }

func validExt(ext string) bool {
	if len(ext) < 2 || len(ext) > 16 || ext[0] != '.' {
		return false
	}
	for i := 1; i < len(ext); i++ {
		c := ext[i]
		ok := c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '+'
		if !ok {
			return false
		}
	}
	return true
}

// titleOf returns the first non-empty line, trimmed, cut to 80 runes.
func titleOf(b []byte) string {
	if len(b) >= titleBytes { // may end mid-rune: drop the broken tail
		for i := 0; i < utf8.UTFMax && len(b) > 0 && !utf8.Valid(b); i++ {
			b = b[:len(b)-1]
		}
	}
	for len(b) > 0 {
		line := b
		if i := bytes.IndexByte(b, '\n'); i >= 0 {
			line, b = b[:i], b[i+1:]
		} else {
			b = nil
		}
		s := strings.TrimSpace(string(line)) // also strips a trailing \r
		if s == "" {
			continue
		}
		if utf8.RuneCountInString(s) > titleRunes {
			n := 0
			for i := range s {
				if n == titleRunes {
					s = s[:i]
					break
				}
				n++
			}
		}
		return s
	}
	return emptyTitle
}

// parseName splits a pool filename into ID, extension and conflict flag.
func parseName(name string) (id, ext string, conflict, ok bool) {
	if len(name) <= idLen || !IsID(name[:idLen]) {
		return
	}
	id, rest := name[:idLen], name[idLen:]
	if strings.HasPrefix(rest, conflictAt) {
		ext = filepath.Ext(rest)
		if !validExt(ext) {
			return "", "", false, false
		}
		return id, ext, true, true
	}
	if !validExt(rest) {
		return "", "", false, false
	}
	return id, rest, false, true
}

func (p *Pool) describe(name string, fi fs.FileInfo) (Scratch, bool) {
	id, ext, conflict, ok := parseName(name)
	if !ok || !fi.Mode().IsRegular() {
		return Scratch{}, false
	}
	s := Scratch{ID: id, Ext: ext, Path: filepath.Join(p.root, name), ModTime: fi.ModTime(), Size: fi.Size(), Conflict: conflict}
	s.Title = emptyTitle
	if f, err := os.Open(s.Path); err == nil {
		buf := make([]byte, titleBytes)
		n, _ := io.ReadFull(f, buf)
		f.Close()
		s.Title = titleOf(buf[:n])
	}
	return s, true
}

// List returns the scratches in the pool root (non-recursive), newest first by
// ID. Conflict copies are included with Conflict set; dotfiles, temp files,
// subfolders and files whose names are not <id><ext> are skipped.
func (p *Pool) List() ([]Scratch, error) {
	ents, err := os.ReadDir(p.root)
	if err != nil {
		return nil, err
	}
	var out []Scratch
	for _, e := range ents {
		if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue // vanished between ReadDir and Info
		}
		if s, ok := p.describe(e.Name(), fi); ok {
			out = append(out, s)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.ID != b.ID {
			return a.ID > b.ID
		}
		if a.Conflict != b.Conflict {
			return !a.Conflict
		}
		return a.Path < b.Path
	})
	return out, nil
}

// Get returns the (non-conflict) scratch with this ID.
func (p *Pool) Get(id string) (Scratch, error) {
	if !IsID(id) {
		return Scratch{}, ErrNotFound
	}
	ents, err := os.ReadDir(p.root)
	if err != nil {
		return Scratch{}, err
	}
	for _, e := range ents {
		if !strings.HasPrefix(e.Name(), id) {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		if s, ok := p.describe(e.Name(), fi); ok && !s.Conflict && s.ID == id {
			return s, nil
		}
	}
	return Scratch{}, ErrNotFound
}

// Create writes a new scratch. An empty ext means ".txt" (D-34).
func (p *Pool) Create(ext string, data []byte) (Scratch, store.Stamp, error) {
	if ext == "" {
		ext = defaultExt
	}
	if !validExt(ext) {
		return Scratch{}, store.Stamp{}, ErrBadExt
	}
	id, err := p.newID()
	if err != nil {
		return Scratch{}, store.Stamp{}, err
	}
	path := filepath.Join(p.root, id+ext)
	st, err := store.Write(path, data, filePerm)
	if err != nil {
		return Scratch{}, st, err
	}
	return Scratch{ID: id, Ext: ext, Path: path, Title: titleOf(data), ModTime: st.ModTime, Size: st.Size}, st, nil
}

// Read returns a scratch's text and the Stamp to pass to the next Save.
func (p *Pool) Read(id string) ([]byte, store.Stamp, error) {
	s, err := p.Get(id)
	if err != nil {
		return nil, store.Stamp{}, err
	}
	data, st, err := store.Read(s.Path)
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrNotFound
	}
	return data, st, err
}

// Save writes data with store.SafeWrite (D-19). If the file changed on disk
// the text goes to a conflict copy (Result.Conflict). If the file is gone
// (deleted or moved behind our back) nothing is written and Result.Missing is
// set so the caller keeps the text and offers a re-save.
func (p *Pool) Save(id string, data []byte, last store.Stamp) (store.Result, error) {
	s, err := p.Get(id)
	if errors.Is(err, ErrNotFound) {
		return store.Result{Missing: true}, nil
	}
	if err != nil {
		return store.Result{}, err
	}
	return store.SafeWrite(s.Path, data, filePerm, last)
}

// SetExt renames <id><old> to <id><new> ("Set language", D-34). It returns
// ErrChanged if the file differs from last, ErrDestExists if the target name
// is taken, and ErrBadExt for an invalid extension.
func (p *Pool) SetExt(id, newExt string, last store.Stamp) (Scratch, error) {
	if !validExt(newExt) {
		return Scratch{}, ErrBadExt
	}
	s, err := p.Get(id)
	if err != nil {
		return Scratch{}, err
	}
	if s.Ext == newExt {
		return s, nil
	}
	status, _, err := store.Check(s.Path, last)
	if err != nil {
		return Scratch{}, err
	}
	switch status {
	case store.Changed:
		return Scratch{}, ErrChanged
	case store.Missing:
		return Scratch{}, ErrNotFound
	}
	dst := filepath.Join(p.root, id+newExt)
	if _, err := os.Lstat(dst); err == nil {
		return Scratch{}, ErrDestExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Scratch{}, err
	}
	if err := moveFile(s.Path, dst); err != nil {
		return Scratch{}, err
	}
	return p.Get(id)
}

// Delete moves the scratch to <root>/trash (D-20). Nothing is erased.
func (p *Pool) Delete(id string) error {
	s, err := p.Get(id)
	if err != nil {
		return err
	}
	dir := filepath.Join(p.root, trashDir)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	dst := filepath.Join(dir, id+s.Ext)
	for n := 2; ; n++ { // never overwrite something already in the trash
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		dst = filepath.Join(dir, id+".dup"+strconv.Itoa(n)+s.Ext)
	}
	return moveFile(s.Path, dst)
}

// Promote is Save As (D-21): write data to dest, read it back and compare, and
// only then remove the pool copy. An existing dest is never touched: the
// result is ErrDestExists and the pool copy stays. If verification fails the
// pool copy stays and ErrVerify is returned. The returned Stamp is dest's.
func (p *Pool) Promote(id, dest string, data []byte) (store.Stamp, error) {
	return p.promote(id, dest, data, nil)
}

// PromoteReplace is Promote for a destination the user agreed to overwrite.
// last is dest's Stamp recorded when the user was asked: if dest changed or
// vanished since, nothing is written and ErrChanged is returned. The pool
// copy is still removed only after the new file reads back equal (D-21).
func (p *Pool) PromoteReplace(id, dest string, data []byte, last store.Stamp) (store.Stamp, error) {
	return p.promote(id, dest, data, &last)
}

// promote is the shared body: replace == nil refuses an existing dest;
// otherwise dest is overwritten if it still matches *replace.
func (p *Pool) promote(id, dest string, data []byte, replace *store.Stamp) (store.Stamp, error) {
	s, err := p.Get(id)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return store.Stamp{}, err
	}
	if replace == nil {
		if _, err := os.Lstat(dest); err == nil {
			return store.Stamp{}, ErrDestExists
		} else if !errors.Is(err, fs.ErrNotExist) {
			return store.Stamp{}, err
		}
		// Zero stamp: if dest appears meanwhile, SafeWrite makes a conflict
		// copy instead of overwriting it.
		res, err := store.SafeWrite(dest, data, filePerm, store.Stamp{})
		if err != nil {
			return store.Stamp{}, err
		}
		if res.Conflict {
			return store.Stamp{}, ErrDestExists
		}
	} else if _, err := store.Replace(dest, data, filePerm, *replace); errors.Is(err, store.ErrChanged) {
		return store.Stamp{}, ErrChanged
	} else if err != nil {
		return store.Stamp{}, err
	}
	got, st, err := store.Read(dest)
	if err != nil {
		return store.Stamp{}, fmt.Errorf("%w: %v", ErrVerify, err)
	}
	if !bytes.Equal(got, data) {
		return store.Stamp{}, ErrVerify
	}
	if s.Path != "" {
		if err := os.Remove(s.Path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return st, err // dest is good; the stale pool copy remains
		}
	}
	return st, nil
}

// moveFile renames src to dst. On Windows another process may briefly hold a
// file, so it retries with backoff for up to 2 s (D-44). It deliberately does not
// use store's rename, which replaces an existing target; callers check first.
func moveFile(src, dst string) error {
	deadline := time.Now().Add(2 * time.Second)
	delay := 5 * time.Millisecond
	for {
		err := os.Rename(src, dst)
		if err == nil || runtime.GOOS != "windows" || errors.Is(err, fs.ErrNotExist) || !time.Now().Add(delay).Before(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < 250*time.Millisecond {
			delay *= 2
		}
	}
}

// Restore re-creates a scratch's file under its old ID after it was deleted
// or moved behind our back (the "re-save" offered by Save when it reports
// Missing). It never replaces an existing file: if <id><ext> is back, the text
// goes to a conflict copy (Result.Conflict).
func (p *Pool) Restore(id, ext string, data []byte) (store.Result, error) {
	if !IsID(id) {
		return store.Result{}, ErrNotFound
	}
	if !validExt(ext) {
		return store.Result{}, ErrBadExt
	}
	return store.SafeWrite(filepath.Join(p.root, id+ext), data, filePerm, store.Stamp{})
}
