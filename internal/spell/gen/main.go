// Command gen builds internal/spell/data/words.bin.gz, the embedded English
// word list of the built-in spell checker.
//
// Run it with `go generate ./internal/spell` (see spell.go) after unpacking
// the SCOWL source archive somewhere outside the repository. It only reads
// the SCOWLv2 database file `data/scowl-pre.txt`, which is plain text, and
// never runs any script from the archive.
//
// Source: SCOWL (Spell Checker Oriented Word Lists), version 2026.02.25
// (git tag rel-2026.02.25), by Kevin Atkinson, from
// https://github.com/en-wl/wordlist/archive/refs/tags/rel-2026.02.25.tar.gz
// (sha256 74e7cc3e9e03e609c1c74bb7e8862fcd988cdd64768dcbee4611581b7e633852).
// Its licence is kept in internal/spell/data/LICENSE-SCOWL.
//
// Usage:
//
//	go run ./internal/spell/gen -scowl <dir containing data/scowl-pre.txt> -out internal/spell/data/words.bin.gz
//
// What is kept: lemmas and their listed word forms whose SCOWL size is 60 or
// smaller (35, 40, 50, 60), in American spelling (SCOWL spelling code A, or
// "other" _, or no spelling code) with a variant level of "common variant" (v)
// or better. Possessives ('s, s') are dropped (the checker strips them
// itself); contractions (don't) are kept. Prefixes, suffixes, non-words
// (roman numerals), multi-word parts, abbreviations, and words with spaces,
// dots, hyphens or digits are dropped (the tokenizer splits at hyphens).
// Archaic, "inapplicable" and "nearly non-existent" forms are dropped. A
// small hand-written list of technical words (technicalWords below) is added
// with rank 30.
//
// File format (before gzip): for each word in sorted byte order, one byte
// for the number of leading bytes shared with the previous word, one byte
// for the rank (the SCOWL size: 35, 40, 50, 60; 25 for the words SCOWL tags
// "[]" at size 35, its core list; 30 for hand-written words), the remaining bytes of the word, and a zero byte.
package main

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

const maxSize = 60

// technicalWords are words that appear in software prose and that SCOWL's
// size-60 list may lack. Lower-case entries match any capitalisation;
// entries with capitals need them.
const technicalWords = `
email emails online website websites webpage webpages internet intranet
username usernames login logins logout signup signin
json JSON yaml YAML toml TOML xml XML html HTML css CSS sql SQL url URL urls
uri api API apis cli CLI gui GUI ide IDE sdk SDK utf UTF ascii ASCII Unicode unicode
github GitHub GitLab Bitbucket git Git repo repos config configs configure configured
async sync syncs synced syncing runtime runtimes namespace namespaces
backend frontend fullstack middleware plugin plugins workflow workflows
metadata autocomplete autocompletion autosave autosaved checkbox checkboxes
dropdown dropdowns filename filenames pathname pathnames hostname hostnames
localhost stdin stdout stderr stdlib regex regexes regexp tokenizer tokenize
tokenized parser parsers lexer lexers linter linters linting refactor
refactoring refactored debug debugger debugging deploy deployed deployment
deployments dev devs devops codebase codebases boolean booleans int ints
uint enum enums struct structs func funcs param params args
arg mutex mutexes goroutine goroutines unmarshal marshal
unmarshalling marshalling serialize serialized serialization deserialize
deserialization encode encoded decode decoded codec codecs
macOS Linux Unix Windows Ubuntu Debian Homebrew npm pip pypi
Python Golang JavaScript TypeScript Rust Kotlin Swift Ruby Perl
Markdown Docker Kubernetes Terraform Postgres PostgreSQL MySQL SQLite Redis
Chroma tcell LSP lsp gopls Harper Scowl
hotkey hotkeys keybinding keybindings keystroke keystrokes
timestamp timestamps uuid UUID cron crontab
tooltip tooltips popup popups
scratchpad scratchpads
readme README changelog
sandbox sandboxed
bool str repr
dataset datasets
frontmatter
utils util
`

type entry struct {
	rank int
}

func main() {
	scowl := flag.String("scowl", "", "directory containing data/scowl-pre.txt")
	out := flag.String("out", "words.bin.gz", "output file")
	flag.Parse()
	if *scowl == "" {
		fmt.Fprintln(os.Stderr, "gen: -scowl is required")
		os.Exit(2)
	}
	words, err := readSCOWL(filepath.Join(*scowl, "data", "scowl-pre.txt"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	for _, w := range strings.Fields(technicalWords) {
		if _, ok := words[w]; !ok {
			words[w] = entry{rank: 30}
		}
	}
	data, err := encode(words)
	if err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "gen:", err)
		os.Exit(1)
	}
	fmt.Printf("gen: %d words, %d bytes\n", len(words), len(data))
}

func readSCOWL(path string) (map[string]entry, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	words := map[string]entry{}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		parseLine(sc.Text(), words)
	}
	return words, sc.Err()
}

// splitVariant removes a trailing "{n}" number from a variant info string.
func splitVariant(info string) string {
	if i := strings.Index(info, "{"); i >= 0 {
		info = info[:i]
	}
	return strings.TrimSpace(info)
}

// variantOK reports whether a SCOWL variant info string ("A", "AV B",
// "B C D", "+", "") allows American English at an acceptable variant level.
func variantOK(info string) bool {
	info = splitVariant(info)
	if info == "" || info == "+" {
		return true
	}
	for _, tok := range strings.Fields(info) {
		if tok[0] != 'A' && tok[0] != '_' {
			continue
		}
		switch tok[1:] {
		case "", ".", "=", "?", "v":
			return true
		}
	}
	return false
}

func isVariantInfo(s string) bool {
	s = splitVariant(s)
	if s == "+" {
		return true
	}
	if s == "" {
		return false
	}
	for _, tok := range strings.Fields(s) {
		if !strings.ContainsRune("ABZCD_", rune(tok[0])) {
			return false
		}
		for _, c := range tok[1:] {
			if !strings.ContainsRune(".=?vV~@x-", c) {
				return false
			}
		}
	}
	return true
}

func parseLine(line string, words map[string]entry) {
	if line == "" || line[0] == '#' {
		return
	}
	if i := strings.Index(line, " #"); i >= 0 {
		line = line[:i]
	}
	fields := strings.Split(line, ": ")
	if len(fields) < 2 {
		return
	}
	// SCOWL_INFO: the first number is the smallest size.
	first := strings.Fields(fields[0])
	if len(first) == 0 {
		return
	}
	size, err := strconv.Atoi(first[0])
	if err != nil || size > maxSize {
		return
	}
	if size == 35 && len(first) > 1 && first[1] == "[]" {
		size = 25 // SCOWL's core list: the words everyone knows
	}
	rest := fields[1:]
	if len(rest) >= 2 && isVariantInfo(rest[0]) {
		if !variantOK(rest[0]) {
			return
		}
		rest = rest[1:]
	}
	lemmaInfo := rest[0]
	var entries []string
	if len(rest) > 1 {
		entries = strings.Split(strings.Join(rest[1:], ": "), ", ")
	}
	// LEMMA [<POS[/CLASS]>] [{note}] [(usage)]
	lemma := lemmaInfo
	pos := ""
	if i := strings.Index(lemmaInfo, " <"); i >= 0 {
		lemma = lemmaInfo[:i]
		if j := strings.Index(lemmaInfo[i:], ">"); j > 0 {
			pos = lemmaInfo[i+2 : i+j]
			if k := strings.Index(pos, "/"); k >= 0 {
				pos = pos[:k]
			}
		}
	} else if i := strings.IndexAny(lemmaInfo, " {("); i >= 0 {
		lemma = lemmaInfo[:i]
	}
	switch pos {
	case "pre", "suf", "x", "wp", "we", "abbr":
		return
	}
	if lemma != "-" {
		// Group annotation: a leading '-' (uncommon) is fine, '@' and '!' are not.
		lemma = strings.TrimPrefix(lemma, "-")
		addWord(words, lemma, size)
	}
	for _, e := range entries {
		e = strings.TrimSpace(e)
		if strings.HasPrefix(e, "(") {
			e = strings.TrimSuffix(strings.TrimPrefix(e, "("), ")")
			for _, alt := range strings.Split(e, "|") {
				alt = strings.TrimSpace(alt)
				if i := strings.Index(alt, ": "); i >= 0 {
					info := strings.TrimSpace(alt[:i])
					if info == "-" || info == "~" || (isVariantInfo(info) && !variantOK(info)) {
						continue
					}
					alt = alt[i+2:]
				}
				addWord(words, alt, size)
			}
			continue
		}
		addWord(words, e, size)
	}
}

// addWord records a word, given with its SCOWL annotation characters. It
// skips archaic (@), inapplicable (~) and nearly non-existent (!) forms,
// possessives, and anything that is not letters and apostrophes.
func addWord(words map[string]entry, raw string, size int) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "-" || strings.ContainsAny(raw, "@~!") {
		return
	}
	w := strings.TrimRight(raw, "*-†")
	if w == "" || strings.HasSuffix(w, "'s") || strings.HasSuffix(w, "s'") || strings.HasPrefix(w, "'") {
		return
	}
	for _, r := range w {
		if r != '\'' && !unicode.IsLetter(r) {
			return
		}
	}
	if cur, ok := words[w]; ok && cur.rank <= size {
		return
	}
	words[w] = entry{rank: size}
}

func encode(words map[string]entry) ([]byte, error) {
	keys := make([]string, 0, len(words))
	for w := range words {
		keys = append(keys, w)
	}
	sort.Strings(keys)
	var raw bytes.Buffer
	prev := ""
	for _, w := range keys {
		n := 0
		for n < len(prev) && n < len(w) && n < 255 && prev[n] == w[n] {
			n++
		}
		raw.WriteByte(byte(n))
		raw.WriteByte(byte(words[w].rank))
		raw.WriteString(w[n:])
		raw.WriteByte(0)
		prev = w
	}
	var out bytes.Buffer
	zw, err := gzip.NewWriterLevel(&out, gzip.BestCompression)
	if err != nil {
		return nil, err
	}
	if _, err := zw.Write(raw.Bytes()); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
