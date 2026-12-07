package spell

import (
	"strings"
	"sync"
)

// Checker answers "is this word known?": the built-in list, the personal
// dictionary and the words ignored for this session. It is safe for use from
// any goroutine.
type Checker struct {
	list *List // nil: the built-in list, loaded on first use

	mu       sync.RWMutex
	personal wordSet
	session  wordSet
	gen      uint64 // bumped by every change to the personal or session words
}

// NewChecker returns a checker over the built-in list (loaded on first use).
func NewChecker() *Checker { return &Checker{} }

// NewCheckerWith returns a checker over an explicit list of words, for tests
// that need a small dictionary.
func NewCheckerWith(words ...string) *Checker {
	set := wordSet{}
	for _, w := range words {
		set[w] = 30
	}
	return &Checker{list: &List{set: set}}
}

func (c *Checker) base() *List {
	if c.list != nil {
		return c.list
	}
	return Builtin()
}

// SetPersonal replaces the personal dictionary.
func (c *Checker) SetPersonal(words []string) {
	set := make(wordSet, len(words))
	for _, w := range words {
		if w = strings.TrimSpace(w); w != "" {
			set[w] = 0
		}
	}
	c.mu.Lock()
	c.personal = set
	c.gen++
	c.mu.Unlock()
}

// Ignore accepts w for the rest of the session (case as typed: a lower-case
// word is accepted in any capitalisation).
func (c *Checker) Ignore(w string) {
	c.mu.Lock()
	if c.session == nil {
		c.session = wordSet{}
	}
	c.session[w] = 0
	c.gen++
	c.mu.Unlock()
}

// Gen changes whenever the personal dictionary or the ignored words change,
// so a cached check result can be told from a current one.
func (c *Checker) Gen() uint64 {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.gen
}

// Check reports whether word is spelled correctly. Possessives ("PAD's",
// "dogs'") are checked as the word they belong to; a typographic apostrophe
// counts as a plain one. Case rules: see wordSet.has.
func (c *Checker) Check(word string) bool {
	w := strings.ReplaceAll(word, "’", "'")
	if w == "" {
		return true
	}
	if c.known(w) {
		return true
	}
	// Possessive: take it off and look at the word itself.
	for _, suf := range []string{"'s", "'S"} {
		if b := strings.TrimSuffix(w, suf); b != w && b != "" {
			return c.known(b)
		}
	}
	if b := strings.TrimSuffix(w, "'"); b != w && b != "" {
		return c.known(b)
	}
	return false
}

func (c *Checker) known(w string) bool {
	if c.base().set.has(w) {
		return true
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.personal.has(w) || c.session.has(w)
}

// AddPersonal accepts w now, before the dictionary file has been written.
func (c *Checker) AddPersonal(w string) {
	c.mu.Lock()
	if c.personal == nil {
		c.personal = wordSet{}
	}
	c.personal[w] = 0
	c.gen++
	c.mu.Unlock()
}
