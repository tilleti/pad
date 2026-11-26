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
	ErrBadLabel   = errors.New("pool: invalid label")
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
	pinMark    = ".pin" // <id>.pin.<ext> marks a pinned scratch (D-61)
	maxLabel   = 32
)

// Scratch describes one file in the pool.
type Scratch struct {
	ID       string
	Ext      string // with the leading dot, e.g. ".txt"
	Path     string // absolute path
	Title    string // first non-empty line, at most 80 runes (D-15)
	ModTime  time.Time
	Size     int64
	Conflict bool   // a conflict copy (<id>.conflict-<time><ext>), listed so the user can find it
	Label    string // project label (D-60): the subfolder the file lives in; "" = pool root
	Pinned   bool   // filename carries the pin marker (D-61): <id>.pin<ext>
}

// File names (D-60, D-61), all relative to the pool root:
//
//	<id><ext>                      unlabelled, unpinned
//	<label>/<id><ext>              labelled
//	[<label>/]<id>.pin<ext>        pinned
//	[<label>/]<id>.conflict-<time><ext>
//	                               conflict copy of an unpinned scratch
//	[<label>/]<id>.pin.conflict-<time><ext>
//	                               conflict copy of a pinned scratch
//
// A conflict copy is named by the store from the file it conflicts with, so a
// pinned scratch's copy keeps the ".pin" stem and is reported as Pinned. That
// is harmless: conflict copies are never returned by Get, so they cannot be
// pinned, unpinned or labelled by ID; the user deletes or renames them.
// Extensions never contain a dot, so "<id>.pin" is an unpinned scratch whose
// extension is ".pin", while "<id>.pin.<ext>" is a pinned one.

// ValidLabel reports whether name is a legal project label: 1 to 32 characters
// from a-z, 0-9, '-' and '_'. "trash" is reserved for the trash folder.
func ValidLabel(name string) bool {
	if len(name) < 1 || len(name) > maxLabel || name == trashDir {
		return false
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

// fileName builds "<id>[.pin]<ext>".
func fileName(id string, pinned bool, ext string) string {
	if pinned {
		return id + pinMark + ext
	}
	return id + ext
}

// pathFor is where a scratch lives: the root, or the label's subfolder.
func (p *Pool) pathFor(label, id string, pinned bool, ext string) string {
	if label == "" {
		return filepath.Join(p.root, fileName(id, pinned, ext))
	}
	return filepath.Join(p.root, label, fileName(id, pinned, ext))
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

// parseName splits a pool filename into ID, extension, pin and conflict flags.
func parseName(name string) (id, ext string, pinned, conflict, ok bool) {
	if len(name) <= idLen || !IsID(name[:idLen]) {
		return
	}
	id, rest := name[:idLen], name[idLen:]
	if strings.HasPrefix(rest, pinMark+".") {
		pinned, rest = true, rest[len(pinMark):]
	}
	if strings.HasPrefix(rest, conflictAt) {
		ext = filepath.Ext(rest)
		if !validExt(ext) {
			return "", "", false, false, false
		}
		return id, ext, pinned, true, true
	}
	if !validExt(rest) {
		return "", "", false, false, false
	}
	return id, rest, pinned, false, true
}

// describe builds a Scratch for file name in folder label ("" = root).
//
// reuse, when not nil, is asked for the title of a file already known at this
// path with this modification time and size; a true answer skips reading the
// file (the listing cache uses it so that only changed files are re-read).
func (p *Pool) describe(label, name string, fi fs.FileInfo, reuse TitleReuse) (Scratch, bool) {
	id, ext, pinned, conflict, ok := parseName(name)
	if !ok || !fi.Mode().IsRegular() {
		return Scratch{}, false
	}
	s := Scratch{ID: id, Ext: ext, Path: filepath.Join(p.root, label, name), ModTime: fi.ModTime(), Size: fi.Size(),
		Conflict: conflict, Label: label, Pinned: pinned}
	s.Title = emptyTitle
	if reuse != nil {
		if t, ok := reuse(s.Path, s.ModTime, s.Size); ok {
			s.Title = t
			return s, true
		}
	}
	if f, err := os.Open(s.Path); err == nil {
		buf := make([]byte, titleBytes)
		n, _ := io.ReadFull(f, buf)
		f.Close()
		s.Title = titleOf(buf[:n])
	}
	return s, true
}

// Labels returns the existing label folders (D-60), sorted. Folders whose
// names are not valid labels, dotfolders and the trash are not labels.
func (p *Pool) Labels() ([]string, error) {
	ents, err := os.ReadDir(p.root)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range ents {
		if e.IsDir() && ValidLabel(e.Name()) {
			out = append(out, e.Name())
		}
	}
	return out, nil // ReadDir already sorts by name
}

// scanDirs lists the folders that can hold scratches: the root ("") first,
// then every label folder in name order.
func (p *Pool) scanDirs() ([]string, error) {
	labels, err := p.Labels()
	if err != nil {
		return nil, err
	}
	return append([]string{""}, labels...), nil
}

// List returns the scratches in the pool root and in every label folder (one
// level deep, D-60), newest first by ID. Conflict copies are included with
// Conflict set; dotfiles, temp files, the trash, invalid folder names and
// files whose names are not <id>[.pin]<ext> are skipped. If the same ID
// exists in two places (a sync accident) both are listed, ordered root first,
// then by path.
func (p *Pool) List() ([]Scratch, error) { return p.ListReuse(nil) }

// TitleReuse returns a known title for the file at path, if its modification
// time and size are those the title was read at.
type TitleReuse func(path string, mod time.Time, size int64) (title string, ok bool)

// ListReuse is List, but a file whose title reuse already knows is not opened.
func (p *Pool) ListReuse(reuse TitleReuse) ([]Scratch, error) {
	dirs, err := p.scanDirs()
	if err != nil {
		return nil, err
	}
	var out []Scratch
	for _, label := range dirs {
		ents, err := os.ReadDir(filepath.Join(p.root, label))
		if err != nil {
			if label != "" && errors.Is(err, fs.ErrNotExist) {
				continue // label folder vanished meanwhile
			}
			return nil, err
		}
		for _, e := range ents {
			if e.IsDir() || strings.HasPrefix(e.Name(), ".") {
				continue
			}
			fi, err := e.Info()
			if err != nil {
				continue // vanished between ReadDir and Info
			}
			if s, ok := p.describe(label, e.Name(), fi, reuse); ok {
				out = append(out, s)
			}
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
		if (a.Label == "") != (b.Label == "") {
			return a.Label == ""
		}
		return a.Path < b.Path
	})
	return out, nil
}

// Get returns the (non-conflict) scratch with this ID, wherever it lives. If
// the ID exists more than once (a sync accident) the root wins, then labels in
// name order, then the first file name in the folder: always the same answer.
func (p *Pool) Get(id string) (Scratch, error) {
	if !IsID(id) {
		return Scratch{}, ErrNotFound
	}
	dirs, err := p.scanDirs()
	if err != nil {
		return Scratch{}, err
	}
	for _, label := range dirs {
		ents, err := os.ReadDir(filepath.Join(p.root, label))
		if err != nil {
			if label != "" && errors.Is(err, fs.ErrNotExist) {
				continue
			}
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
			if s, ok := p.describe(label, e.Name(), fi, nil); ok && !s.Conflict && s.ID == id {
				return s, nil
			}
		}
	}
	return Scratch{}, ErrNotFound
}

// Create writes a new unlabelled, unpinned scratch in the pool root. An empty
// ext means ".txt" (D-34).
func (p *Pool) Create(ext string, data []byte) (Scratch, store.Stamp, error) {
	return p.CreateIn("", ext, data)
}

// CreateIn is Create inside a label folder (made if needed, 0700). An empty
// label means the root; an invalid one is ErrBadLabel.
func (p *Pool) CreateIn(label, ext string, data []byte) (Scratch, store.Stamp, error) {
	if ext == "" {
		ext = defaultExt
	}
	if !validExt(ext) {
		return Scratch{}, store.Stamp{}, ErrBadExt
	}
	if label != "" && !ValidLabel(label) {
		return Scratch{}, store.Stamp{}, ErrBadLabel
	}
	id, err := p.newID()
	if err != nil {
		return Scratch{}, store.Stamp{}, err
	}
	if err := p.ensureLabelDir(label); err != nil {
		return Scratch{}, store.Stamp{}, err
	}
	path := p.pathFor(label, id, false, ext)
	st, err := store.Write(path, data, filePerm)
	if err != nil {
		return Scratch{}, st, err
	}
	return Scratch{ID: id, Ext: ext, Path: path, Title: titleOf(data), ModTime: st.ModTime, Size: st.Size, Label: label}, st, nil
}

// ensureLabelDir creates the label folder (0700); "" is the root, which exists.
func (p *Pool) ensureLabelDir(label string) error {
	if label == "" {
		return nil
	}
	return os.MkdirAll(filepath.Join(p.root, label), dirPerm)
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

// Replace overwrites a scratch's text only if the file still matches last
// (invariant 3). Unlike Save it never makes a conflict copy: a file that
// changed (or is gone) is left alone and store.ErrChanged (or ErrNotFound) is
// returned, so a bulk edit such as replace-across-files can skip the file and
// report it. The write is atomic (store.Write).
func (p *Pool) Replace(id string, data []byte, last store.Stamp) (store.Stamp, error) {
	s, err := p.Get(id)
	if err != nil {
		return store.Stamp{}, err
	}
	st, err := store.Replace(s.Path, data, filePerm, last)
	if errors.Is(err, fs.ErrNotExist) {
		err = ErrNotFound
	}
	return st, err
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
	return p.move(s, p.pathFor(s.Label, id, s.Pinned, newExt), s.Label, last)
}

// SetLabel moves a scratch into the label's folder ("Set Label", D-60); an
// empty label moves it back to the root. The folder is created (0700) if
// needed; an emptied folder is left in place. Same rules as SetExt: ErrChanged
// if the file differs from last, ErrDestExists if the target name is taken,
// ErrBadLabel for an invalid label. Setting the current label is a no-op.
func (p *Pool) SetLabel(id, label string, last store.Stamp) (Scratch, error) {
	if label != "" && !ValidLabel(label) {
		return Scratch{}, ErrBadLabel
	}
	s, err := p.Get(id)
	if err != nil {
		return Scratch{}, err
	}
	if s.Label == label {
		return s, nil
	}
	return p.move(s, p.pathFor(label, id, s.Pinned, s.Ext), label, last)
}

// SetPinned adds or removes the pin marker ("Pin"/"Unpin", D-61) by renaming
// <id><ext> to <id>.pin<ext> (or back), in the same folder. Same rules as
// SetExt. Setting the current state is a no-op.
func (p *Pool) SetPinned(id string, pinned bool, last store.Stamp) (Scratch, error) {
	s, err := p.Get(id)
	if err != nil {
		return Scratch{}, err
	}
	if s.Pinned == pinned {
		return s, nil
	}
	return p.move(s, p.pathFor(s.Label, id, pinned, s.Ext), s.Label, last)
}

// move is the shared body of the conflict-checked renames: verify s still
// matches last, refuse an existing dst, create the label folder, rename.
func (p *Pool) move(s Scratch, dst, dstLabel string, last store.Stamp) (Scratch, error) {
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
	if _, err := os.Lstat(dst); err == nil {
		return Scratch{}, ErrDestExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return Scratch{}, err
	}
	if err := p.ensureLabelDir(dstLabel); err != nil {
		return Scratch{}, err
	}
	if err := moveFile(s.Path, dst); err != nil {
		return Scratch{}, err
	}
	return p.Get(s.ID)
}

// Delete moves the scratch to <root>/trash (D-20). Nothing is erased. The
// trash is flat: the file is named <id>[.pin]<ext>, so a pinned scratch keeps
// its marker, but its label is lost (a later restore puts it in the root). A
// name clash gets ".dupN" after the ID: <id>.dup2[.pin]<ext>.
func (p *Pool) Delete(id string) error {
	s, err := p.Get(id)
	if err != nil {
		return err
	}
	dir := filepath.Join(p.root, trashDir)
	if err := os.MkdirAll(dir, dirPerm); err != nil {
		return err
	}
	dst := filepath.Join(dir, fileName(id, s.Pinned, s.Ext))
	for n := 2; ; n++ { // never overwrite something already in the trash
		if _, err := os.Lstat(dst); errors.Is(err, fs.ErrNotExist) {
			break
		} else if err != nil {
			return err
		}
		dst = filepath.Join(dir, id+".dup"+strconv.Itoa(n)+fileName("", s.Pinned, s.Ext))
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

// Restore re-creates a scratch's file in the pool root, unpinned, under its
// old ID; see RestoreIn.
func (p *Pool) Restore(id, ext string, data []byte) (store.Result, error) {
	return p.RestoreIn(id, "", false, ext, data)
}

// RestoreIn re-creates a scratch's file under its old ID, in its label folder
// and with its pin marker, after it was deleted or moved behind our back (the
// "re-save" offered by Save when it reports Missing). It never replaces an
// existing file: if the file is back, the text goes to a conflict copy
// (Result.Conflict).
func (p *Pool) RestoreIn(id, label string, pinned bool, ext string, data []byte) (store.Result, error) {
	if !IsID(id) {
		return store.Result{}, ErrNotFound
	}
	if !validExt(ext) {
		return store.Result{}, ErrBadExt
	}
	if label != "" && !ValidLabel(label) {
		return store.Result{}, ErrBadLabel
	}
	if err := p.ensureLabelDir(label); err != nil {
		return store.Result{}, err
	}
	return store.SafeWrite(p.pathFor(label, id, pinned, ext), data, filePerm, store.Stamp{})
}
