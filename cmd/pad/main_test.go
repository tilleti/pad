package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

func TestRunVersion(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := run([]string{"--version"}, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if got, want := stdout.String(), "pad dev\n"; got != want {
		t.Errorf("stdout = %q, want %q", got, want)
	}
}

// fakeTerminal makes run use an in-memory screen fed with typed text and a
// final Ctrl+Q.
func fakeTerminal(t *testing.T, typed string) {
	t.Helper()
	old := newScreen
	t.Cleanup(func() { newScreen = old })
	newScreen = func() (api.Screen, error) {
		f := api.NewFake(60, 10)
		f.Type(typed)
		f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "q", Mods: api.ModCtrl})
		return f, nil
	}
}

func TestRunTypesAndQuitSaves(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PAD_STATE", filepath.Join(root, "state"))
	pool := filepath.Join(root, "pool")
	fakeTerminal(t, "hello pad")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--pool", pool}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	ents, err := os.ReadDir(pool)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, e := range ents {
		files = append(files, e.Name())
	}
	if len(files) != 1 || !strings.HasSuffix(files[0], ".txt") {
		t.Fatalf("pool files = %v", files)
	}
	if got, _ := os.ReadFile(filepath.Join(pool, files[0])); string(got) != "hello pad" {
		t.Errorf("scratch = %q", got)
	}

	// A second run restores the tab: typing more appends to the same file.
	fakeTerminal(t, "!")
	if code := run([]string{"--pool", pool}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	ents, _ = os.ReadDir(pool)
	if len(ents) != 1 {
		t.Fatalf("second run created another file: %v", ents)
	}
	// The restored cursor was at the end, so "!" lands after "hello pad".
	if got, _ := os.ReadFile(filepath.Join(pool, files[0])); string(got) != "hello pad!" {
		t.Errorf("scratch after second run = %q", got)
	}
}

func TestRunOpensFileArgument(t *testing.T) {
	root := t.TempDir()
	t.Setenv("PAD_STATE", filepath.Join(root, "state"))
	file := filepath.Join(root, "note.txt")
	if err := os.WriteFile(file, []byte("one"), 0o644); err != nil {
		t.Fatal(err)
	}
	fakeTerminal(t, "")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--pool", filepath.Join(root, "pool"), file}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if got, _ := os.ReadFile(file); string(got) != "one" {
		t.Errorf("file changed: %q", got)
	}
}
