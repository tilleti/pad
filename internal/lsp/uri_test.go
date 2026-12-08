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

// On Windows, a short (8.3) name in a path is sent in its long form. The CI
// runner's temp folder is C:\Users\RUNNER~1\..., which shows it.
func TestPathToURILongName(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("short names are a Windows thing")
	}
	dir := t.TempDir()
	if !strings.Contains(dir, "~") {
		t.Skip("the temp folder has no short name here: " + dir)
	}
	for _, p := range []string{dir, filepath.Join(dir, "not-written-yet.go")} {
		if u := PathToURI(p); strings.Contains(u, "~") {
			t.Errorf("PathToURI(%s) = %s, still a short name", p, u)
		}
	}
}

// longPath expands the part of a path that exists and keeps the rest. On
// macOS the temp folder is behind a symbolic link (/var is /private/var),
// which EvalSymlinks resolves the same way it expands short names on Windows.
func TestLongPathMissingTail(t *testing.T) {
	dir := t.TempDir()
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		dir:                                  real,
		filepath.Join(dir, "a"):              filepath.Join(real, "a"),
		filepath.Join(dir, "a", "b", "c.go"): filepath.Join(real, "a", "b", "c.go"),
	}
	for in, want := range cases {
		if got := longPath(in); got != want {
			t.Errorf("longPath(%s) = %s, want %s", in, got, want)
		}
	}
}
