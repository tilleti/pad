package lsp

import (
	"os"
	"path/filepath"
	"strings"
)

// FindRoot is the project root for a file in dir (P4-8): the first folder,
// walking up from dir, that contains one of the markers; with no match, dir
// itself. A marker with a glob character ("*.sln") matches any entry of that
// pattern. dir should be absolute.
func FindRoot(dir string, markers []string) string {
	if len(markers) == 0 {
		return dir
	}
	for cur := dir; ; {
		for _, m := range markers {
			if hasMarker(cur, m) {
				return cur
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return dir
		}
		cur = parent
	}
}

func hasMarker(dir, marker string) bool {
	if strings.ContainsAny(marker, "*?[") {
		m, err := filepath.Glob(filepath.Join(dir, marker))
		return err == nil && len(m) > 0
	}
	_, err := os.Lstat(filepath.Join(dir, marker))
	return err == nil
}
