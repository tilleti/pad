package ui

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/history"
	"github.com/tilleti/pad/internal/term/api"
)

const rvOpened = "alpha\nbeta\ngamma\ndelta\n"

func ctrlZ() api.KeyEvent { return api.KeyEvent{Key: api.KeyRune, Text: "z", Mods: api.ModCtrl} }

// restoreEnv opens a file whose history has three snapshots, newest first:
// saved 5m ago, saved 2h ago, opened 5h ago. The current text is the newest
// saved one.
func restoreEnv(t *testing.T) (*appEnv, *app.Doc) {
	t.Helper()
	e := anyEnv(t)
	d, err := e.ws.OpenFile(e.writeReal("notes.txt", rvOpened))
	if err != nil {
		t.Fatal(err)
	}
	e.clock.Advance(3 * time.Hour)
	d.Buf.Insert(buffer.Pos{Line: 1, Col: 4}, " two")
	e.ws.Save(d)
	e.ws.Settle()
	e.clock.Advance(2 * time.Hour)
	d.Buf.Insert(buffer.Pos{Line: 2, Col: 5}, " three")
	e.ws.Save(d)
	e.ws.Settle()
	e.clock.Advance(5 * time.Minute)
	e.send()
	return e, d
}

func TestRestoreOverlayListsVersions(t *testing.T) {
	e, _ := restoreEnv(t)
	e.runViaPalette("restore previous")
	if e.a.rv == nil {
		t.Fatal("overlay not open")
	}
	e.mustHave("Restore previous version of notes.txt", "(3 of 3)")
	rows := e.rows()
	// Newest first, with the reason in words, and line counts filled in.
	i5, i2, i5h := e.rowIndex("5m "), e.rowIndex("2h "), e.rowIndex("5h ")
	if !(i5 > 0 && i5 < i2 && i2 < i5h) {
		t.Fatalf("order 5m=%d 2h=%d 5h=%d:\n%s", i5, i2, i5h, strings.Join(rows, "\n"))
	}
	for _, want := range []string{"saved", "opened", "same", "+1 −1", "+2 −2"} {
		if !e.screenHas(want) {
			t.Errorf("screen lacks %q:\n%s", want, strings.Join(rows, "\n"))
		}
	}
	// The overlay is also in the ≡ File menu (invariant 6 needs only the palette).
	if _, ok := CommandByID("file.restore-version"); !ok {
		t.Error("command not registered")
	}
}

func TestRestoreInFileMenu(t *testing.T) {
	cats := buildMenu(Commands(), func(string) bool { return false }, func(string) string { return "" })
	file, _ := catByName(cats, "File")
	var got []string
	for _, it := range file.Items {
		got = append(got, it.Title)
	}
	for _, want := range []string{"Restore Previous Version…", "Revert to Opened Version"} {
		if !strings.Contains(strings.Join(got, "|"), want) {
			t.Errorf("File menu lacks %q: %q", want, got)
		}
	}
}

func TestRestorePreviewEnterAndUndo(t *testing.T) {
	e, d := restoreEnv(t)
	cur := string(d.Buf.Bytes())
	e.command("file.restore-version")
	e.send(key(api.KeyDown, 0)) // the 2h-old version
	// The preview shows the first differing line: the current text has
	// "gamma three", that version has "gamma".
	e.mustHave("First difference at line 3", "gamma three", "- ")
	if !e.screenHas("+ gamma") && !e.screenHas("+ gamma ") {
		t.Errorf("preview lacks the version's line:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.send(key(api.KeyEnter, 0))
	if e.a.rv != nil {
		t.Fatal("overlay still open after Enter")
	}
	if got := string(d.Buf.Bytes()); got != "alpha\nbeta two\ngamma\ndelta\n" {
		t.Fatalf("restored text %q", got)
	}
	e.mustHave("Restored version from 2h ago (Ctrl+Z to undo)")
	e.send(ctrlZ())
	if got := string(d.Buf.Bytes()); got != cur {
		t.Fatalf("Ctrl+Z gave %q, want %q", got, cur)
	}
	// The text that was replaced is in history as before-restore... unless it
	// equals the newest snapshot (it does here), which is not stored twice.
	e.ws.Drain()
}

func TestRestoreStoresBeforeRestoreOfUnsavedText(t *testing.T) {
	e, d := restoreEnv(t)
	d.Buf.Type("typed ")
	typed := string(d.Buf.Bytes())
	e.command("file.restore-version")
	e.send(key(api.KeyEnter, 0)) // the newest snapshot: differs from the typed text
	key, vs, _ := e.ws.Versions(d)
	data, _ := e.ws.VersionText(key, vs[0])
	if vs[0].Reason != history.BeforeRestore || string(data) != typed {
		t.Errorf("newest snapshot: %q %q, want before-restore of %q", vs[0].Reason, data, typed)
	}
}

func TestRestoreEscClosesAndKeepsText(t *testing.T) {
	e, d := restoreEnv(t)
	cur := string(d.Buf.Bytes())
	e.command("file.restore-version")
	e.send(key(api.KeyDown, 0), key(api.KeyEsc, 0))
	if e.a.rv != nil || string(d.Buf.Bytes()) != cur {
		t.Error("Esc must close without changing the text")
	}
	if e.screenHas("Restore previous version") {
		t.Error("overlay still drawn")
	}
}

func TestRestoreFilterByAge(t *testing.T) {
	e, _ := restoreEnv(t)
	e.command("file.restore-version")
	e.typ("2h")
	e.mustHave("(1 of 3)", "2h ")
	if e.screenHas("5h ") || e.screenHas(" 5m ") {
		t.Errorf("filter left other rows:\n%s", strings.Join(e.rows(), "\n"))
	}
	e.typ("x")
	e.mustHave("No versions match", "(0 of 3)")
	e.send(key(api.KeyEnter, 0)) // nothing selected: stays open
	if e.a.rv == nil {
		t.Error("Enter with no match closed the overlay")
	}
	e.send(key(api.KeyBackspace, 0), key(api.KeyBackspace, 0), key(api.KeyBackspace, 0))
	e.mustHave("(3 of 3)")
}

func TestRestoreMouseClickSelectsDoubleClickRestores(t *testing.T) {
	e, d := restoreEnv(t)
	e.command("file.restore-version")
	y := e.a.lay.text.y + e.a.rv.listY + 2 // the third row: opened
	e.click(5, y)
	if e.a.rv == nil || e.a.rv.sel != 2 {
		t.Fatal("a click must select the row and keep the overlay open")
	}
	e.mustHave("First difference")
	e.wheel(api.MouseWheelUp, 5, y)
	if e.a.rv.sel != 0 {
		t.Errorf("wheel up left sel = %d", e.a.rv.sel)
	}
	y1 := e.a.lay.text.y + e.a.rv.listY + 1
	e.click(5, y1)
	e.click(5, y1)
	if e.a.rv != nil {
		t.Fatal("double-click did not restore")
	}
	if got := string(d.Buf.Bytes()); got != "alpha\nbeta two\ngamma\ndelta\n" {
		t.Errorf("text %q", got)
	}
}

func TestRevertToOpenedCommand(t *testing.T) {
	e, d := restoreEnv(t)
	e.command("file.revert-opened")
	if got := string(d.Buf.Bytes()); got != rvOpened {
		t.Fatalf("text %q", got)
	}
	e.mustHave("Restored version from 5h ago (Ctrl+Z to undo)")
	e.command("file.revert-opened")
	e.mustHave("Already the same as the opened version")
}

func TestRestoreNoHistoryAndReadOnly(t *testing.T) {
	e := anyEnv(t)
	e.typ("fresh scratch") // never written: no ID, no history
	e.command("file.restore-version")
	if e.a.rv != nil {
		t.Fatal("overlay opened for an unwritten scratch")
	}
	e.mustHave("has not been saved yet")
	e.command("file.revert-opened")
	e.mustHave("has not been saved yet")

	if _, err := e.ws.OpenFile(e.writeReal("bin.dat", "bad \xff utf8")); err != nil {
		t.Fatal(err)
	}
	e.command("file.restore-version")
	if e.a.rv != nil {
		t.Fatal("overlay opened for a read-only buffer")
	}
	e.mustHave("read-only")
}

func TestRestoreOpenIsFastWith100Snapshots(t *testing.T) {
	perfOnly(t)
	e := anyEnv(t)
	d, err := e.ws.OpenFile(e.writeReal("big.txt", "x\n"))
	if err != nil {
		t.Fatal(err)
	}
	key, meta, _ := app.HistoryKey(d)
	var sb strings.Builder
	for i := 0; i < 1500; i++ {
		fmt.Fprintf(&sb, "line %04d of a fairly ordinary text file, about seventy bytes wide....\n", i)
	}
	base := sb.String()
	t0 := e.clock.Now()
	for i := 0; i < 100; i++ {
		text := strings.Replace(base, "line 0700", fmt.Sprintf("edit %04d", i), 1)
		if _, _, err := e.ws.History().AddAt(t0.Add(time.Duration(i)*time.Minute), key, meta, []byte(text), history.Saved); err != nil {
			t.Fatal(err)
		}
	}
	d.Buf.Insert(buffer.Pos{}, base) // the current text: 100 KiB
	e.clock.Advance(3 * time.Hour)
	e.a.Draw(e.sc) // warm up

	start := time.Now()
	e.a.RunCommand("file.restore-version")
	e.a.Draw(e.sc)
	took := time.Since(start)
	if e.a.rv == nil || len(e.a.rv.rows) < 100 {
		t.Fatal("overlay not open with 100 rows")
	}
	if limit := perfLimit(100 * time.Millisecond); took > limit {
		t.Errorf("opening the list took %v, limit %v", took, limit)
	}
	t.Logf("opened the list of %d snapshots in %v", len(e.a.rv.rows), took)
	e.ws.Drain() // the counts arrive after the list is shown
	if !e.a.rv.rows[0].counted || !e.a.rv.rows[99].counted {
		t.Error("diff counts never arrived")
	}
}
