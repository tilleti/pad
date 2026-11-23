package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestNewEditorEmptyAndMissingFile(t *testing.T) {
	ed, err := newEditor("")
	if err != nil {
		t.Fatal(err)
	}
	if ed.Title != "Untitled" || ed.Buf.LineCount() != 1 {
		t.Errorf("empty editor: title %q, lines %d", ed.Title, ed.Buf.LineCount())
	}
	if _, err := newEditor(filepath.Join(t.TempDir(), "missing.txt")); err == nil {
		t.Error("missing file: want an error")
	}
}

func TestNewEditorReadsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("one\ntwo"), 0o644); err != nil {
		t.Fatal(err)
	}
	ed, err := newEditor(path)
	if err != nil {
		t.Fatal(err)
	}
	if ed.Title != "note.txt" || ed.Buf.LineCount() != 2 || ed.Buf.Dirty() {
		t.Errorf("title %q lines %d dirty %v", ed.Title, ed.Buf.LineCount(), ed.Buf.Dirty())
	}
}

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
