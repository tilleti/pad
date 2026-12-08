// Package spell is PAD's built-in spell checker (P4-16): an embedded English
// (en_US) word list, a tokenizer that finds the words worth checking in prose
// and in code comments and strings, suggestions by edit distance, and the
// personal dictionary file. It has no terminal imports and no dependencies
// outside the standard library and internal/store.
package spell

import (
	"bytes"
	"compress/gzip"
	_ "embed" // go:embed
	"io"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// words.bin.gz is the word list, produced by gen/main.go from SCOWL. go:embed
// makes the compiler copy the file's bytes into the binary and hand them to
// this variable, so there is nothing to ship next to the executable.
//
//go:embed data/words.bin.gz
var wordData []byte

// Regenerate the word list after unpacking a SCOWL source archive somewhere
// outside the repository: SCOWL_DIR=/path/to/wordlist-rel-2026.02.25 go generate ./internal/spell
//
//go:generate go run ./gen -scowl $SCOWL_DIR -out data/words.bin.gz

// MinWordLen is the shortest word that is checked (in letters).
const MinWordLen = 3

// wordSet is a set of words with the case rules of a dictionary. The value is
// the frequency rank (the SCOWL size: smaller is more common; 0 outside the
// built-in list).
type wordSet map[string]uint8

// Case classes of a word as typed.
type caseKind int

const (
	caseLower caseKind = iota // "word"
	caseTitle                 // "Word"
	caseUpper                 // "WORD" (two or more letters)
	caseMixed                 // "wOrd", "iPhone", "McDonald"
)

func classify(w string) caseKind {
	upper, lower, n := 0, 0, 0
	first := false
	for i, r := range w {
		if !unicode.IsLetter(r) {
			continue
		}
		n++
		if unicode.IsUpper(r) {
			upper++
			if i == 0 {
				first = true
			}
		} else {
			lower++
		}
	}
	switch {
	case upper == 0:
		return caseLower
	case lower == 0 && n >= 2:
		return caseUpper
	case first && upper == 1:
		return caseTitle
	}
	return caseMixed
}

// has applies the case rules: an entry in lower case matches any
// capitalisation; an entry with capitals needs them (so "Paris" is accepted
// but "paris" is not); a word in all capitals is accepted when the word
// exists in any case; other mixed case ("iPhone") must match exactly.
func (s wordSet) has(w string) bool {
	if _, ok := s[w]; ok {
		return true
	}
	switch classify(w) {
	case caseTitle:
		_, ok := s[strings.ToLower(w)]
		return ok
	case caseUpper:
		lw := strings.ToLower(w)
		if _, ok := s[lw]; ok {
			return true
		}
		_, ok := s[titleCase(lw)]
		return ok
	}
	return false
}

func titleCase(w string) string {
	r, n := utf8.DecodeRuneInString(w)
	if n == 0 {
		return w
	}
	return string(unicode.ToUpper(r)) + w[n:]
}

// --- the built-in list ---

// List is the loaded built-in word list.
type List struct {
	set wordSet

	idxOnce sync.Once
	idx     *index // built on the first suggestion
}

var (
	listOnce sync.Once
	theList  *List
	loadTime time.Duration
)

// Builtin returns the built-in word list, loading it on first use (about
// 10 ms; callers run it off the UI goroutine). It is safe to call from any
// goroutine.
func Builtin() *List {
	listOnce.Do(func() {
		t := time.Now()
		theList = &List{set: decode(wordData)}
		loadTime = time.Since(t)
	})
	return theList
}

// LoadTime is how long loading the list took; zero before the first use.
func LoadTime() time.Duration {
	Builtin()
	return loadTime
}

// Len is the number of words in the list.
func (l *List) Len() int { return len(l.set) }

// decode reads the format written by gen: gzip of (shared-prefix length byte,
// rank byte, suffix bytes, 0) records in sorted order.
func decode(data []byte) wordSet {
	zr, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return wordSet{}
	}
	raw, err := io.ReadAll(zr)
	if err != nil {
		return wordSet{}
	}
	set := make(wordSet, 90000)
	prev := make([]byte, 0, 64)
	for i := 0; i+2 <= len(raw); {
		n, rank := int(raw[i]), raw[i+1]
		end := bytes.IndexByte(raw[i+2:], 0)
		if end < 0 || n > len(prev) {
			break
		}
		prev = append(prev[:n], raw[i+2:i+2+end]...)
		set[string(prev)] = rank
		i += 2 + end + 1
	}
	return set
}

// Has reports whether w is in the list, with the case rules (no apostrophe
// handling: see Checker.Check).
func (l *List) Has(w string) bool { return l.set.has(w) }
