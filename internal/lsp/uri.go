package lsp

import (
	"errors"
	"net/url"
	"runtime"
	"strings"
)

// PathToURI turns an absolute file path into a file: URI, the way language
// servers expect it: "/home/me/a b.go" is "file:///home/me/a%20b.go" and
// "C:\src\a.go" is "file:///C:/src/a.go". Anything outside the unreserved
// characters is percent-encoded (UTF-8 bytes included).
func PathToURI(path string) string { return pathToURI(path, runtime.GOOS == "windows") }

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
