package lsp

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestPathURI(t *testing.T) {
	cases := []struct {
		path    string
		windows bool
		uri     string
	}{
		{"/home/me/a.go", false, "file:///home/me/a.go"},
		{"/home/me/a b#c%d.go", false, "file:///home/me/a%20b%23c%25d.go"},
		{"/home/me/héllo/日本.go", false, "file:///home/me/h%C3%A9llo/%E6%97%A5%E6%9C%AC.go"},
		{`C:\src\a b.go`, true, "file:///C:/src/a%20b.go"},
		{`\\host\share\x.go`, true, "file://host/share/x.go"},
	}
	for _, c := range cases {
		got := pathToURI(c.path, c.windows)
		if got != c.uri {
			t.Errorf("pathToURI(%q) = %q, want %q", c.path, got, c.uri)
		}
		back, err := uriToPath(got, c.windows)
		if err != nil || back != c.path {
			t.Errorf("uriToPath(%q) = %q, %v; want %q", got, back, err, c.path)
		}
	}
}

func TestURIToPathWindowsVariants(t *testing.T) {
	for _, uri := range []string{"file:///c%3A/Users/me/a.go", "file:///C:/Users/me/a.go", "file://localhost/c:/Users/me/a.go"} {
		got, err := uriToPath(uri, true)
		if err != nil || got != `C:\Users\me\a.go` {
			t.Errorf("uriToPath(%q) = %q, %v", uri, got, err)
		}
	}
}

func TestURIToPathErrors(t *testing.T) {
	for _, uri := range []string{"http://x/y", "untitled:Untitled-1", "file://otherhost/x", "%zz"} {
		if _, err := uriToPath(uri, false); err == nil {
			t.Errorf("uriToPath(%q) should fail", uri)
		}
	}
}

func TestURIKeySameFile(t *testing.T) {
	dir := t.TempDir()
	f := filepath.Join(dir, "a b.go")
	if err := os.WriteFile(f, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	real := RealPath(f)
	if URIKey(PathToURI(f)) != URIKey(PathToURI(real)) {
		t.Errorf("%s and its real path %s have different keys", f, real)
	}
	if !SamePath(f, real) {
		t.Errorf("SamePath(%s, %s) is false", f, real)
	}
	if SamePath(f, filepath.Join(dir, "other.go")) {
		t.Error("two different files are the same path")
	}
	if runtime.GOOS == "windows" && len(real) > 2 && real[1] == ':' {
		// A server that lower-cases the drive and escapes the colon.
		alt := "file:///" + strings.ToLower(real[:1]) + "%3A" + strings.ReplaceAll(real[2:], `\`, "/")
		alt = strings.ReplaceAll(alt, " ", "%20")
		if URIKey(alt) != URIKey(PathToURI(f)) {
			t.Errorf("%s and %s have different keys", alt, PathToURI(f))
		}
	}
}
