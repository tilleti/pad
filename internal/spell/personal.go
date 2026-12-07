package spell

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/tilleti/pad/internal/store"
)

// FileName is the personal dictionary's name in the config folder (P4-18).
const FileName = "dictionary.txt"

// Personal is the personal dictionary file: one word per line, UTF-8, kept
// sorted when PAD writes it. It is hand-editable; Reload notices changes.
type Personal struct {
	path string

	mu    sync.Mutex
	words []string
	mtime time.Time
	size  int64
	seen  bool // a stat result is recorded (the file may be missing: size -1)
}

// OpenPersonal returns the dictionary stored at path (it need not exist yet).
// It reads nothing until Reload or Add.
func OpenPersonal(path string) *Personal { return &Personal{path: path} }

// Path is the file's path.
func (p *Personal) Path() string { return p.path }

// Words returns the current words, sorted.
func (p *Personal) Words() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]string(nil), p.words...)
}

// Reload re-reads the file when its modified time or size changed (or when
// force is set) and reports whether the words changed.
func (p *Personal) Reload(force bool) (bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reload(force)
}

func (p *Personal) reload(force bool) (bool, error) {
	fi, err := os.Stat(p.path)
	switch {
	case errors.Is(err, os.ErrNotExist):
		changed := len(p.words) > 0
		p.words, p.mtime, p.size, p.seen = nil, time.Time{}, -1, true
		return changed, nil
	case err != nil:
		return false, err
	}
	if !force && p.seen && fi.ModTime().Equal(p.mtime) && fi.Size() == p.size {
		return false, nil
	}
	data, err := os.ReadFile(p.path)
	if err != nil {
		return false, err
	}
	words := parseWords(string(data))
	changed := !equalStrings(words, p.words)
	p.words, p.mtime, p.size, p.seen = words, fi.ModTime(), fi.Size(), true
	return changed, nil
}

// parseWords reads a dictionary file: trims lines, drops empty lines and
// duplicates, sorts.
func parseWords(s string) []string {
	s = strings.TrimPrefix(s, "\xef\xbb\xbf") // a UTF-8 byte order mark
	seen := map[string]bool{}
	var out []string
	for _, ln := range strings.Split(s, "\n") {
		w := strings.TrimSpace(ln)
		if w == "" || seen[w] {
			continue
		}
		seen[w] = true
		out = append(out, w)
	}
	sort.Strings(out)
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Add puts word in the dictionary and writes the file: the newest file
// contents are read first (so a hand edit made meanwhile is kept), the list is
// sorted, and the write is atomic (invariant 2). It reports whether the word
// was new.
func (p *Personal) Add(word string) (bool, error) {
	word = strings.TrimSpace(word)
	if word == "" || strings.ContainsAny(word, "\r\n") {
		return false, errors.New("not a word")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if _, err := p.reload(true); err != nil {
		return false, err
	}
	for _, w := range p.words {
		if w == word {
			return false, nil
		}
	}
	words := append(append([]string(nil), p.words...), word)
	sort.Strings(words)
	if err := os.MkdirAll(filepath.Dir(p.path), 0o755); err != nil {
		return false, err
	}
	data := []byte(strings.Join(words, "\n") + "\n")
	if _, err := store.Write(p.path, data, 0o644); err != nil {
		return false, err
	}
	p.words = words
	if fi, err := os.Stat(p.path); err == nil {
		p.mtime, p.size, p.seen = fi.ModTime(), fi.Size(), true
	}
	return true, nil
}
