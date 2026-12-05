package app

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// The Ctrl+O folder picker's model (D-64). Everything here is terminal-free:
// the widget in internal/ui reads a folder with ReadFolder, shows the rows,
// and filters them (the fuzzy matcher lives with the palette in the UI layer).

// isWindows is a variable only so that tests can exercise the Windows path
// forms on any OS; production code never changes it.
var isWindows = runtime.GOOS == "windows"

// listDrives returns the roots of the existing Windows drives ("C:\"). It is
// a variable so tests can inject a fake; the default probes A: to Z: with one
// os.Stat each (cheap: a drive letter that does not exist fails at once).
var listDrives = func() []string {
	var out []string
	for c := 'A'; c <= 'Z'; c++ {
		root := string(c) + `:\`
		if _, err := os.Stat(root); err == nil {
			out = append(out, root)
		}
	}
	return out
}

// EntryKind says what a picker row is and so what Enter does with it.
type EntryKind int

// Entry kinds.
const (
	EntryRecentFile   EntryKind = iota // a recently opened file: Enter opens it
	EntryRecentFolder                  // a folder a file was recently opened from: Enter enters it
	EntryParent                        // ".." : Enter goes up
	EntryDir                           // a subfolder
	EntryFile                          // a file
	EntryDrive                         // a Windows drive root in the drive list
)

// Entry is one row of the picker.
type Entry struct {
	Kind   EntryKind
	Name   string // shown and matched; no trailing separator (drive roots keep theirs)
	Path   string // absolute target; "" for ".." when it leads to the drive list
	Hint   string // dim text at the row's right edge (a recent file's folder)
	Hidden bool   // dot entry: sorted last and dimmed
}

// IsFolder reports whether Enter on e enters a folder rather than opening a file.
func (e Entry) IsFolder() bool { return e.Kind != EntryFile && e.Kind != EntryRecentFile }

// Label is the row text: folders get a trailing path separator.
func (e Entry) Label() string {
	sep := string(filepath.Separator)
	switch e.Kind {
	case EntryDir:
		return e.Name + sep
	case EntryRecentFolder:
		if strings.HasSuffix(e.Name, sep) {
			return e.Name
		}
		return e.Name + sep
	}
	return e.Name
}

// Folder is a listing of one folder. Dir == "" is the Windows drive list.
type Folder struct {
	Dir     string
	Entries []Entry // ".." first (unless at a root), then folders, files, hidden ones last
	Err     error   // set when the folder could not be read; Entries still holds ".."
}

// ReadFolder lists dir with one os.ReadDir call. Order: "..", subfolders,
// files, then hidden (dot) folders and files; each group sorted
// case-insensitively. ReadDir returns entries without their sizes or times,
// so a folder of 10,000 files costs one directory read.
func ReadFolder(dir string) Folder {
	if dir == "" {
		f := Folder{}
		for _, d := range listDrives() {
			f.Entries = append(f.Entries, Entry{Kind: EntryDrive, Name: d, Path: d})
		}
		return f
	}
	f := Folder{Dir: dir}
	if parent, ok := ParentFolder(dir); ok {
		f.Entries = append(f.Entries, Entry{Kind: EntryParent, Name: "..", Path: parent})
	}
	ents, err := os.ReadDir(dir)
	if err != nil {
		f.Err = fmt.Errorf("Cannot read folder: %w", err)
		return f
	}
	var dirs, files, hdirs, hfiles []Entry
	for _, de := range ents {
		name := de.Name()
		isDir := de.IsDir()
		if de.Type()&os.ModeSymlink != 0 {
			// A link to a folder is a folder; a broken link counts as a file.
			if fi, err := os.Stat(filepath.Join(dir, name)); err == nil && fi.IsDir() {
				isDir = true
			}
		}
		hidden := strings.HasPrefix(name, ".")
		e := Entry{Kind: EntryFile, Name: name, Path: filepath.Join(dir, name), Hidden: hidden}
		if isDir {
			e.Kind = EntryDir
		}
		switch {
		case isDir && hidden:
			hdirs = append(hdirs, e)
		case isDir:
			dirs = append(dirs, e)
		case hidden:
			hfiles = append(hfiles, e)
		default:
			files = append(files, e)
		}
	}
	for _, g := range [][]Entry{dirs, files, hdirs, hfiles} {
		sortEntries(g)
		f.Entries = append(f.Entries, g...)
	}
	return f
}

func sortEntries(g []Entry) {
	sort.Slice(g, func(i, j int) bool {
		a, b := strings.ToLower(g[i].Name), strings.ToLower(g[j].Name)
		if a != b {
			return a < b
		}
		return g[i].Name < g[j].Name
	})
}

// ParentFolder returns the folder above dir. At a filesystem root it reports
// ok = false, except on Windows, where the parent of a drive root is the
// drive list (parent "", ok = true).
func ParentFolder(dir string) (parent string, ok bool) {
	if dir == "" {
		return "", false
	}
	p := filepath.Dir(dir)
	if p != dir {
		return p, true
	}
	if isWindows {
		return "", true
	}
	return "", false
}

// --- path jump ---

// IsPathInput reports whether text typed into the picker's filter is a path
// to jump to rather than a name to filter: it starts with "/", "~", ".." or
// "./", and on Windows also with a drive letter ("C:") or "\" (which covers
// "\\server\share").
func IsPathInput(s string) bool {
	switch {
	case strings.HasPrefix(s, "/"), strings.HasPrefix(s, "~"), strings.HasPrefix(s, ".."),
		strings.HasPrefix(s, "./"):
		return true
	}
	if !isWindows {
		return false
	}
	if strings.HasPrefix(s, `\`) || strings.HasPrefix(s, `.\`) {
		return true
	}
	return len(s) >= 2 && s[1] == ':' && (s[0] >= 'a' && s[0] <= 'z' || s[0] >= 'A' && s[0] <= 'Z')
}

// ResolvePath turns text typed as a path into an absolute, cleaned path:
// "~" is the home folder, other relative paths are taken from base, and a
// bare Windows drive ("C:") means that drive's root.
func ResolvePath(base, s string) string {
	s = strings.TrimSpace(s)
	if s == "~" || strings.HasPrefix(s, "~/") || strings.HasPrefix(s, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			s = filepath.Join(home, s[1:])
		}
	}
	if isWindows && len(s) == 2 && s[1] == ':' {
		s += `\`
	}
	if !filepath.IsAbs(s) {
		s = filepath.Join(base, s)
	}
	return filepath.Clean(s)
}

// CompletePath is Tab completion for a path typed in the picker. Relative
// forms ("..", "./x") complete against base. It reuses Complete, which is
// shared with the Save As prompt. A bare "~", ".." or "." gets a separator.
func CompletePath(base, s string) (string, []string) {
	sep := string(filepath.Separator)
	switch s {
	case "~", "..", ".":
		return s + sep, nil
	}
	if strings.HasPrefix(s, "~") || filepath.IsAbs(s) || (isWindows && len(s) >= 2 && s[1] == ':') {
		return Complete(s)
	}
	pre := base
	if !strings.HasSuffix(pre, sep) {
		pre += sep
	}
	done, names := Complete(pre + s)
	return strings.TrimPrefix(done, pre), names
}
