package lsp

import (
	"errors"
	"net/url"
	"path/filepath"
	"runtime"
	"strings"
)

// PathToURI turns an absolute file path into a file: URI, the way language
// servers expect it: "/home/me/a b.go" is "file:///home/me/a%20b.go" and
// "C:\src\a.go" is "file:///C:/src/a.go". Anything outside the unreserved
// characters is percent-encoded (UTF-8 bytes included).
//
// On Windows the path is first expanded to its long form (RUNNER~1 becomes
// runneradmin): gopls refuses a workspace folder written with a short name,
// and servers report files by their long names.
func PathToURI(path string) string {
	return pathToURI(LongPath(path), runtime.GOOS == "windows")
}

// LongPath expands short (8.3) names in p on Windows; elsewhere it returns p.
// EvalSymlinks does the expanding but needs the path to exist, so the
// longest existing ancestor is expanded and the rest joined back on (a
// mirror folder may not be written yet). A path that cannot be expanded is
// returned unchanged.
func LongPath(p string) string {
	if runtime.GOOS != "windows" {
		return p
	}
	return longPath(p)
}

func longPath(p string) string {
	rest := ""
	for dir := filepath.Clean(p); ; {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			if rest == "" {
				return r
			}
			return filepath.Join(r, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return p
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}

// URIToPath is the reverse: it decodes a file: URI to a native absolute path.
// Servers differ in how they write Windows paths (file:///c%3A/x or
// file:///C:/x): the drive letter is upper-cased and the separators become
// backslashes. A URI that is not a file: URI is an error.
func URIToPath(uri string) (string, error) { return uriToPath(uri, runtime.GOOS == "windows") }

func pathToURI(p string, windows bool) string {
	if windows {
		p = strings.ReplaceAll(p, `\`, "/")
		if strings.HasPrefix(p, "//") { // \\host\share\file
			host, rest, _ := strings.Cut(p[2:], "/")
			u := url.URL{Path: "/" + rest}
			return "file://" + host + u.EscapedPath()
		}
		if len(p) >= 2 && p[1] == ':' {
			p = "/" + p
		}
	}
	if !strings.HasPrefix(p, "/") {
		p = "/" + p
	}
	u := url.URL{Path: p}
	return "file://" + u.EscapedPath()
}

func uriToPath(uri string, windows bool) (string, error) {
	u, err := url.Parse(uri)
	if err != nil {
		return "", err
	}
	if u.Scheme != "file" {
		return "", errors.New("not a file: URI: " + uri)
	}
	p := u.Path
	if windows {
		if u.Host != "" && u.Host != "localhost" {
			return `\\` + u.Host + strings.ReplaceAll(p, "/", `\`), nil
		}
		if len(p) >= 3 && p[0] == '/' && p[2] == ':' {
			p = p[1:]
		}
		if len(p) >= 2 && p[1] == ':' {
			p = strings.ToUpper(p[:1]) + p[1:]
		}
		return strings.ReplaceAll(p, "/", `\`), nil
	}
	if u.Host != "" && u.Host != "localhost" {
		return "", errors.New("file: URI with a host: " + uri)
	}
	return p, nil
}

// RealPath resolves symbolic links in p and, on Windows, expands short (8.3)
// names such as RUNNER~1 to their long form. A path that cannot be resolved
// (it does not exist) comes back cleaned but otherwise unchanged.
func RealPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}

// URIKey turns a file: URI into a key that is equal for two URIs naming the
// same file, however each side wrote it. Servers differ: on Windows one may
// send file:///c%3A/x where PAD sent file:///C:/x, or a long path where PAD
// sent a short one; on macOS /private/var where PAD sent /var. The key is the
// real path, lower-cased on Windows (its file names ignore case). A URI that
// is not a file: URI is its own key.
func URIKey(uri string) string {
	p, err := URIToPath(uri)
	if err != nil {
		return uri
	}
	return pathKey(RealPath(p), runtime.GOOS == "windows")
}

// SamePath reports whether two native paths name the same file, by the
// same rules as URIKey.
func SamePath(a, b string) bool {
	if a == b {
		return true
	}
	w := runtime.GOOS == "windows"
	return pathKey(RealPath(a), w) == pathKey(RealPath(b), w)
}

func pathKey(p string, windows bool) string {
	if windows {
		return strings.ToLower(p)
	}
	return p
}
