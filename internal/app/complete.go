package app

import (
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"unicode"
)

// Complete expands a path being typed in a prompt (Tab completion). It
// returns the new text and the candidate names that matched. One match
// completes fully (folders get a trailing separator); several complete to
// their longest common prefix. A leading "~" is expanded for reading only.
func Complete(input string) (string, []string) {
	dir, prefix := filepath.Split(input)
	read := dir
	if read == "" {
		read = "."
	}
	if strings.HasPrefix(read, "~") {
		if home, err := os.UserHomeDir(); err == nil {
			read = filepath.Join(home, read[1:])
		}
	}
	ents, err := os.ReadDir(read)
	if err != nil {
		return input, nil
	}
	var names []string
	for _, e := range ents {
		n := e.Name()
		if !strings.HasPrefix(n, prefix) || (strings.HasPrefix(n, ".") && !strings.HasPrefix(prefix, ".")) {
			continue
		}
		if e.IsDir() {
			n += string(filepath.Separator)
		} else if e.Type()&os.ModeSymlink != 0 {
			if fi, err := os.Stat(filepath.Join(read, n)); err == nil && fi.IsDir() {
				n += string(filepath.Separator)
			}
		}
		names = append(names, n)
	}
	sort.Strings(names)
	switch len(names) {
	case 0:
		return input, nil
	case 1:
		return dir + names[0], names
	}
	common := names[0]
	for _, n := range names[1:] {
		i := 0
		for i < len(common) && i < len(n) && common[i] == n[i] {
			i++
		}
		common = common[:i]
	}
	return dir + common, names
}

// SuggestPath is the Save As default (D-21, D-41): dir plus a file name made
// from the first line of text and the scratch's extension. A name that is
// already taken gets -2, -3, ... before the extension.
func SuggestPath(dir, firstLine, ext string) string {
	if ext == "" {
		ext = ".txt"
	}
	stem := sanitizeStem(firstLine)
	name := stem + ext
	for n := 2; ; n++ {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			break
		}
		name = stem + "-" + strconv.Itoa(n) + ext
	}
	return filepath.Join(dir, name)
}

// sanitizeStem turns a line of text into a safe, short file name stem.
func sanitizeStem(s string) string {
	var sb strings.Builder
	dash := true // swallow leading separators
	for _, r := range s {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			sb.WriteRune(r)
			dash = false
		case r == '.' || r == '_' || r == '-':
			if !dash {
				sb.WriteRune(r)
			}
			dash = r == '-'
		default:
			if !dash {
				sb.WriteByte('-')
				dash = true
			}
		}
		if sb.Len() >= 40 {
			break
		}
	}
	out := strings.Trim(sb.String(), "-._")
	if out == "" {
		return "untitled"
	}
	// Reserved Windows device names would make an unusable file.
	switch strings.ToUpper(out) {
	case "CON", "PRN", "AUX", "NUL", "COM1", "COM2", "COM3", "COM4", "LPT1", "LPT2", "LPT3":
		return out + "-file"
	}
	return out
}

// CompleteWord is Tab completion over a fixed list of words (label names):
// like Complete, one match completes fully and several complete to their
// longest common prefix.
func CompleteWord(input string, words []string) (string, []string) {
	var names []string
	for _, w := range words {
		if strings.HasPrefix(w, input) {
			names = append(names, w)
		}
	}
	sort.Strings(names)
	switch len(names) {
	case 0:
		return input, nil
	case 1:
		return names[0], names
	}
	common := names[0]
	for _, n := range names[1:] {
		i := 0
		for i < len(common) && i < len(n) && common[i] == n[i] {
			i++
		}
		common = common[:i]
	}
	return common, names
}
