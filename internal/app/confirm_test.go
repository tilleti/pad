package app

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// asked runs SaveAs and returns the overwrite question it must produce.
func asked(t *testing.T, ws *Workspace, d *Doc, dest string) *DestExistsError {
	t.Helper()
	var ee *DestExistsError
	if err := ws.SaveAs(d, dest); !errors.As(err, &ee) {
		t.Fatalf("SaveAs err = %v, want DestExistsError", err)
	}
	return ee
}

func TestSaveAsOverwriteScratch(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("new text")
	e.step(ws, time.Second)
	dest := e.writeFile("x.txt", "old")
	ee := asked(t, ws, d, dest)
	if readFile(t, dest) != "old" || len(e.scratches()) != 1 {
		t.Fatal("asking changed something")
	}
	if err := ws.SaveAsOverwrite(d, dest, ee.Stamp); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dest) != "new text" || len(e.scratches()) != 0 || d.Kind != File || d.Path != dest {
		t.Errorf("dest %q scratches %d kind %v", readFile(t, dest), len(e.scratches()), d.Kind)
	}
}

func TestSaveAsOverwriteRefusesChangedDest(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("mine")
	e.step(ws, time.Second)
	dest := e.writeFile("x.txt", "old")
	ee := asked(t, ws, d, dest)
	e.writeFile("x.txt", "edited elsewhere!")
	if err := ws.SaveAsOverwrite(d, dest, ee.Stamp); err == nil {
		t.Fatal("overwrote a file that changed after asking")
	}
	if readFile(t, dest) != "edited elsewhere!" || len(e.scratches()) != 1 || d.Kind != Scratch {
		t.Error("refusal changed dest or lost the scratch")
	}
	// A destination deleted after asking is refused too.
	if err := os.Remove(dest); err != nil {
		t.Fatal(err)
	}
	if err := ws.SaveAsOverwrite(d, dest, ee.Stamp); err == nil {
		t.Fatal("wrote after dest vanished")
	}
	if _, err := os.Stat(dest); err == nil {
		t.Error("dest re-created")
	}
}

func TestSaveAsOverwriteFileTab(t *testing.T) {
	e := newEnv(t)
	src := e.writeFile("a.txt", "AAA")
	dest := e.writeFile("b.txt", "BBB")
	ws := e.start(src)
	d := ws.ActiveDoc()
	d.Buf.Type("+")
	ee := asked(t, ws, d, dest)
	if err := ws.SaveAsOverwrite(d, dest, ee.Stamp); err != nil {
		t.Fatal(err)
	}
	if readFile(t, dest) != "+AAA" || readFile(t, src) != "AAA" || d.Path != dest || d.Unsaved() {
		t.Errorf("dest %q src %q path %q", readFile(t, dest), readFile(t, src), d.Path)
	}
}

func TestSaveAsRefusesDestOpenInAnotherTab(t *testing.T) {
	e := newEnv(t)
	other := e.writeFile("open.txt", "x")
	ws := e.start(other)
	ws.NewScratch()
	d := ws.ActiveDoc()
	d.Buf.Type("hi")
	err := ws.SaveAs(d, other)
	var ee *DestExistsError
	if err == nil || errors.As(err, &ee) || !strings.Contains(err.Error(), "open.txt is open in another tab; close it first") {
		t.Fatalf("err = %v", err)
	}
	if readFile(t, other) != "x" {
		t.Error("file touched")
	}
}

func TestSaveAsOwnPathIsPlainSave(t *testing.T) {
	e := newEnv(t)
	p := e.writeFile("a.txt", "A")
	ws := e.start(p)
	d := ws.ActiveDoc()
	d.Buf.Type("+")
	if err := ws.SaveAs(d, p); err != nil {
		t.Fatal(err)
	}
	ws.Settle()
	if readFile(t, p) != "+A" {
		t.Errorf("file = %q", readFile(t, p))
	}
}

func deletedCopies(t *testing.T, ws *Workspace) map[string]string {
	t.Helper()
	out := map[string]string{}
	ents, _ := os.ReadDir(filepath.Join(ws.StateDir(), "deleted"))
	for _, en := range ents {
		out[en.Name()] = readFile(t, filepath.Join(ws.StateDir(), "deleted", en.Name()))
	}
	return out
}

func TestDeleteFileKeepsCopyThenRemoves(t *testing.T) {
	e := newManualEnv(t)
	p := e.writeFile("n.txt", "a\r\nb")
	ws := e.start(p)
	d := ws.ActiveDoc()
	d.Buf.Type("X") // unsaved edit; a recovery copy appears
	e.step(ws, time.Second)
	if len(listRecovery(ws.StateDir())) != 1 {
		t.Fatal("no recovery copy to remove")
	}
	ws.DeleteFile(d)
	if _, err := os.Stat(p); err == nil {
		t.Error("file not removed")
	}
	got := deletedCopies(t, ws)
	if len(got) != 1 {
		t.Fatalf("copies = %v", got)
	}
	for name, content := range got {
		if !strings.HasSuffix(name, "-n.txt") || content != "Xa\r\nb" {
			t.Errorf("copy %q = %q", name, content)
		}
	}
	if len(listRecovery(ws.StateDir())) != 0 || len(ws.Docs()) != 1 || ws.ActiveDoc() == d {
		t.Error("recovery copy or tab remains")
	}
	if ws.Status != "Deleted n.txt (copy kept in PAD state)" {
		t.Errorf("status %q", ws.Status)
	}
}

func TestDeleteFileRefusesWhenChangedOnDisk(t *testing.T) {
	e := newEnv(t)
	p := e.writeFile("n.txt", "base")
	ws := e.start(p)
	d := ws.ActiveDoc()
	e.writeFile("n.txt", "changed behind our back")
	ws.DeleteFile(d)
	if ws.Status != "Changed on disk; not deleted" {
		t.Errorf("status %q", ws.Status)
	}
	if readFile(t, p) != "changed behind our back" || len(deletedCopies(t, ws)) != 0 || ws.ActiveDoc() != d {
		t.Error("something happened despite the refusal")
	}
	if _, ok := ws.PrepareDeleteFile(d); ok {
		t.Error("Prepare should refuse too (no confirmation)")
	}
}

func TestDeleteFileAlreadyGone(t *testing.T) {
	e := newEnv(t)
	p := e.writeFile("n.txt", "base")
	ws := e.start(p)
	d := ws.ActiveDoc()
	d.Buf.Type("!")
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	ws.DeleteFile(d)
	if c := deletedCopies(t, ws); len(c) != 1 {
		t.Fatalf("copies = %v", c)
	}
	if ws.ActiveDoc() == d || !strings.HasPrefix(ws.Status, "Deleted n.txt") {
		t.Errorf("tab not closed, status %q", ws.Status)
	}
}

func TestDeleteFileNeverOverwritesEarlierCopy(t *testing.T) {
	e := newEnv(t)
	p := e.writeFile("n.txt", "one")
	ws := e.start(p)
	ws.DeleteFile(ws.ActiveDoc())
	e.writeFile("n.txt", "two")
	d, err := ws.OpenFile(p)
	if err != nil {
		t.Fatal(err)
	}
	ws.DeleteFile(d) // same fake-clock second, same name
	c := deletedCopies(t, ws)
	seen := map[string]bool{}
	for _, v := range c {
		seen[v] = true
	}
	if len(c) != 2 || !seen["one"] || !seen["two"] {
		t.Errorf("copies = %v", c)
	}
}

func TestDeleteFileOnScratchRefused(t *testing.T) {
	e := newEnv(t)
	ws := e.start()
	d := ws.ActiveDoc()
	d.Buf.Type("keep")
	ws.DeleteFile(d)
	if ws.Status != "Use Scratch: Delete for scratches" || len(ws.Docs()) != 1 || ws.ActiveDoc() != d {
		t.Errorf("status %q", ws.Status)
	}
}
