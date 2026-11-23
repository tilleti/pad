package main

import (
	"bytes"
	"strings"
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"
)

func TestClassify(t *testing.T) {
	ctrlN := ctrl('n')
	tests := []struct {
		name string
		exp  expect
		ev   *tcell.EventKey
		want Status
	}{
		{"legacy Ctrl+N", ctrlN, tcell.NewEventKey(tcell.KeyCtrlN, "", tcell.ModCtrl), StatusOK},
		{"legacy Ctrl+N via rune", ctrlN, tcell.NewEventKey(tcell.KeyRune, "n", tcell.ModCtrl), StatusOK},
		{"advanced Ctrl+N", ctrlN, tcell.NewEventKeyEx(tcell.KeyRune, "n", tcell.ModCtrl, true, tcell.KeyN, 1), StatusOK},
		{"plain n is not Ctrl+N", ctrlN, tcell.NewEventKey(tcell.KeyRune, "n", 0), StatusMerged},
		{"Ctrl+H as Backspace", ctrl('h'), tcell.NewEventKey(tcell.KeyBackspace, "", 0), StatusMerged},
		{"Ctrl+H distinct", ctrl('h'), tcell.NewEventKeyEx(tcell.KeyRune, "h", tcell.ModCtrl, true, tcell.KeyH, 1), StatusOK},
		{"Ctrl+I as Tab", ctrl('i'), tcell.NewEventKey(tcell.KeyTab, "", 0), StatusMerged},
		{"Ctrl+M as Enter", ctrl('m'), tcell.NewEventKey(tcell.KeyEnter, "", 0), StatusMerged},
		{"Ctrl+[ as Esc", expect{Key: tcell.KeyRune, Str: "[", Mod: tcell.ModCtrl}, tcell.NewEventKey(tcell.KeyEscape, "", 0), StatusMerged},
		{"Shift+Tab legacy Backtab", named("Shift+Tab", "", tcell.KeyTab, tcell.ModShift), tcell.NewEventKey(tcell.KeyBacktab, "", 0), StatusOK},
		{"Shift+Tab advanced", named("Shift+Tab", "", tcell.KeyTab, tcell.ModShift), tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModShift, true, tcell.KeyTab, 1), StatusOK},
		{"Ctrl+Tab as Tab", named("Ctrl+Tab", "", tcell.KeyTab, tcell.ModCtrl), tcell.NewEventKey(tcell.KeyTab, "", 0), StatusMerged},
		{"Ctrl+Shift+Tab legacy", named("x", "", tcell.KeyTab, tcell.ModCtrl|tcell.ModShift), tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModCtrl), StatusOK},
		{"Ctrl+Shift+F as Ctrl+F", expect{Key: tcell.KeyRune, Str: "f", Mod: tcell.ModCtrl | tcell.ModShift}, tcell.NewEventKey(tcell.KeyCtrlF, "", tcell.ModCtrl), StatusMerged},
		{"Ctrl+Shift+F advanced", expect{Key: tcell.KeyRune, Str: "f", Mod: tcell.ModCtrl | tcell.ModShift}, tcell.NewEventKeyEx(tcell.KeyRune, "F", tcell.ModCtrl|tcell.ModShift, true, tcell.KeyF, 1), StatusOK},
		{"Alt+Left as Alt+b", named("Alt+Left", "", tcell.KeyLeft, tcell.ModAlt), tcell.NewEventKey(tcell.KeyRune, "b", tcell.ModAlt), StatusMerged},
		{"Alt+Left", named("Alt+Left", "", tcell.KeyLeft, tcell.ModAlt), tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModAlt), StatusOK},
		{"Alt+a", altRune('a'), tcell.NewEventKey(tcell.KeyRune, "a", tcell.ModAlt), StatusOK},
		{"Home as Home", named("Home", "", tcell.KeyHome, 0), tcell.NewEventKey(tcell.KeyHome, "", 0), StatusOK},
		{"Shift+Home as Home", named("Shift+Home", "", tcell.KeyHome, tcell.ModShift), tcell.NewEventKey(tcell.KeyHome, "", 0), StatusMerged},
		{"F5", named("F5", "", tcell.KeyF5, 0), tcell.NewEventKey(tcell.KeyF5, "", 0), StatusOK},
		{"side bits ignored", ctrlN, tcell.NewEventKeyEx(tcell.KeyRune, "n", tcell.ModLCtrl, true, tcell.KeyN, 1), StatusOK},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := classify(tc.exp, tc.ev); got != tc.want {
				t.Errorf("classify = %s, want %s (arrived %s)", got, tc.want, describe(tc.ev))
			}
		})
	}
}

func TestGuidedStepsCount(t *testing.T) {
	// 13 Ctrl letters + 4 ambiguity + 5 tab/shift combos + 4 Alt arrows + 3 Alt runes
	// + 4 Shift arrows + 2 Ctrl arrows + 6 nav + 2 Ctrl+Pg + 2 Shift+Home/End + 12 F-keys
	if got := len(guidedSteps()); got != 57 {
		t.Errorf("steps = %d, want 57", got)
	}
}

// TestGuidedSmoke drives runGuided on tcell's in-memory terminal: one key that
// is delivered, one that is delivered as something else, one that never comes.
func TestGuidedSmoke(t *testing.T) {
	term := vt.NewMockTerm(vt.MockOptSize{X: 100, Y: 20})
	screen, err := tcell.NewTerminfoScreenFromTty(term)
	if err != nil {
		t.Fatal(err)
	}
	if err := screen.Init(); err != nil {
		t.Fatal(err)
	}
	defer screen.Fini()

	cfg := guidedConfig{
		Steps:   []expect{named("Home", "", tcell.KeyHome, 0), named("End", "", tcell.KeyEnd, 0), named("Insert", "", tcell.KeyInsert, 0)},
		Capture: 600 * time.Millisecond,
		Drain:   150 * time.Millisecond,
		Header:  "test",
	}
	go func() {
		time.Sleep(100 * time.Millisecond)
		term.KeyTap(vt.KeyHome)
		time.Sleep(300 * time.Millisecond) // step 1 drained at ~250ms
		term.KeyTap(vt.KeyPgDn)            // arrives during step 2 capture: End expected
	}()
	res := runGuided(screen, cfg)
	if len(res) != 3 {
		t.Fatalf("got %d results", len(res))
	}
	want := []Status{StatusOK, StatusMerged, StatusMissing}
	for i, w := range want {
		if res[i].Status != w {
			t.Errorf("step %d (%s): %s, want %s (%s)", i, res[i].Exp.Label, res[i].Status, w, res[i].Arrive)
		}
	}

	var buf bytes.Buffer
	writeReport(&buf, "xterm", "test", screen.KeyboardProtocol(), res)
	out := buf.String()
	for _, s := range []string{"| Key | Result | Arrived as |", "| Home | OK |", "| Insert | MISSING | - |"} {
		if !strings.Contains(out, s) {
			t.Errorf("report missing %q:\n%s", s, out)
		}
	}
}
