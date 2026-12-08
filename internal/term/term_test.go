package term

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/tilleti/pad/internal/term/api"
)

var ctrlA = api.KeyEvent{Key: api.KeyRune, Text: "a", Mods: api.ModCtrl}

func conv(t *testing.T, ev tcell.Event) api.Event {
	t.Helper()
	var c converter
	return c.convert(ev)
}

func TestCtrlLetterLegacyAndKittyAgree(t *testing.T) {
	legacy := tcell.NewEventKey(tcell.KeyCtrlA, "", tcell.ModCtrl)
	kitty := tcell.NewEventKeyEx(tcell.KeyRune, "a", tcell.ModCtrl, true, 0, 1)
	kittyShift := tcell.NewEventKeyEx(tcell.KeyRune, "A", tcell.ModCtrl, true, 0, 1)
	if got := conv(t, legacy); got != ctrlA {
		t.Errorf("legacy = %#v, want %#v", got, ctrlA)
	}
	if got := conv(t, kitty); got != ctrlA {
		t.Errorf("kitty = %#v, want %#v", got, ctrlA)
	}
	if got := conv(t, kittyShift); got != ctrlA {
		t.Errorf("kitty Ctrl+A with upper-case text = %#v, want %#v", got, ctrlA)
	}
}

func TestShiftTabLegacyAndKittyAgree(t *testing.T) {
	want := api.KeyEvent{Key: api.KeyTab, Mods: api.ModShift}
	legacy := tcell.NewEventKey(tcell.KeyBacktab, "", tcell.ModNone)
	kitty := tcell.NewEventKeyEx(tcell.KeyTab, "", tcell.ModShift, true, 0, 1)
	for name, ev := range map[string]*tcell.EventKey{"legacy": legacy, "kitty": kitty} {
		if got := conv(t, ev); got != want {
			t.Errorf("%s = %#v, want %#v", name, got, want)
		}
	}
}

func TestReleaseEventsDropped(t *testing.T) {
	rel := tcell.NewEventKeyEx(tcell.KeyRune, "a", tcell.ModCtrl, false, 0, 1)
	if got := conv(t, rel); got != nil {
		t.Errorf("release produced %#v", got)
	}
	relEnter := tcell.NewEventKeyEx(tcell.KeyEnter, "", tcell.ModNone, false, 0, 1)
	if got := conv(t, relEnter); got != nil {
		t.Errorf("Enter release produced %#v", got)
	}
}

func TestNamedKeysStayNamed(t *testing.T) {
	tests := []struct {
		ev   *tcell.EventKey
		want api.KeyEvent
	}{
		{tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone), api.KeyEvent{Key: api.KeyEnter}},
		{tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone), api.KeyEvent{Key: api.KeyTab}},
		{tcell.NewEventKey(tcell.KeyBackspace2, "", tcell.ModNone), api.KeyEvent{Key: api.KeyBackspace}},
		{tcell.NewEventKey(tcell.KeyLeft, "", tcell.ModShift), api.KeyEvent{Key: api.KeyLeft, Mods: api.ModShift}},
		{tcell.NewEventKey(tcell.KeyRune, "é", tcell.ModNone), api.KeyEvent{Key: api.KeyRune, Text: "é"}},
		{tcell.NewEventKey(tcell.KeyRune, "b", tcell.ModAlt), api.KeyEvent{Key: api.KeyRune, Text: "b", Mods: api.ModAlt}},
		{tcell.NewEventKey(tcell.KeyF1, "", tcell.ModNone), api.KeyEvent{Key: api.KeyF1}},
	}
	for _, tt := range tests {
		if got := conv(t, tt.ev); got != tt.want {
			t.Errorf("%s: got %#v, want %#v", tt.ev.Name(), got, tt.want)
		}
	}
}

func TestPasteAssembly(t *testing.T) {
	var c converter
	feed := func(ev tcell.Event) api.Event { return c.convert(ev) }
	if feed(tcell.NewEventPaste(true)) != nil {
		t.Fatal("paste start produced an event")
	}
	for _, ev := range []tcell.Event{
		tcell.NewEventKey(tcell.KeyRune, "a", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyEnter, "", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyCtrlJ, "", tcell.ModCtrl), // CRLF: swallowed
		tcell.NewEventKey(tcell.KeyTab, "", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyRune, "b", tcell.ModNone),
		tcell.NewEventKey(tcell.KeyCtrlJ, "", tcell.ModCtrl), // bare LF
		tcell.NewEventKey(tcell.KeyRune, "é", tcell.ModNone),
	} {
		if got := feed(ev); got != nil {
			t.Fatalf("mid-paste produced %#v", got)
		}
	}
	got := feed(tcell.NewEventPaste(false))
	if want := (api.PasteEvent{Text: "a\n\tb\né"}); got != want {
		t.Errorf("paste = %#v, want %#v", got, want)
	}
	// Outside a paste, keys flow normally again.
	if got := feed(tcell.NewEventKey(tcell.KeyRune, "x", tcell.ModNone)); got != (api.KeyEvent{Key: api.KeyRune, Text: "x"}) {
		t.Errorf("after paste: %#v", got)
	}
}

func TestResize(t *testing.T) {
	if got := conv(t, tcell.NewEventResize(80, 24)); got != (api.ResizeEvent{W: 80, H: 24}) {
		t.Errorf("resize = %#v", got)
	}
}

func next(t *testing.T, m *Mock) api.Event {
	t.Helper()
	select {
	case ev, ok := <-m.Events():
		if !ok {
			t.Fatal("events closed")
		}
		if _, isResize := ev.(api.ResizeEvent); isResize {
			return next(t, m) // tcell announces the initial size; not interesting here
		}
		return ev
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for event")
	}
	return nil
}

// TestMockRawInput pushes raw bytes through tcell's real input parser on its
// in-memory terminal: the legacy and kitty encodings of Ctrl+A, then a paste.
func TestMockRawInput(t *testing.T) {
	m, err := NewMock(40, 5)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Fini()

	m.SendRaw([]byte("\x01"))
	if got := next(t, m); got != ctrlA {
		t.Errorf("legacy bytes: %#v", got)
	}
	m.SendRaw([]byte("\x1b[97;5u"))
	if got := next(t, m); got != ctrlA {
		t.Errorf("kitty bytes: %#v", got)
	}
	m.SendRaw([]byte("\x1b[200~one\ntwo\x1b[201~"))
	if got, want := next(t, m), (api.PasteEvent{Text: "one\ntwo"}); got != want {
		t.Errorf("paste: %#v, want %#v", got, want)
	}
}

func TestMockDraw(t *testing.T) {
	m, err := NewMock(20, 3)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Fini()
	m.Clear()
	m.SetCell(0, 0, "h", api.StyleDefault)
	m.SetCell(1, 0, "i", api.StyleReverse)
	m.SetCell(3, 0, "日", api.StyleDefault)
	m.SetCell(5, 0, "!", api.StyleDim)
	m.Show()
	if got, want := m.Lines()[0], "hi 日!"; got != want {
		t.Errorf("line 0 = %q, want %q", got, want)
	}
}

// TestCtrlRightBracketForms: Ctrl+] (Split Right, D-70) arrives as the rune
// form in every tested terminal; a legacy 0x1d (KeyGS) maps to the same.
func TestCtrlRightBracketForms(t *testing.T) {
	want := api.KeyEvent{Key: api.KeyRune, Text: "]", Mods: api.ModCtrl}
	for _, ev := range []*tcell.EventKey{
		tcell.NewEventKey(tcell.KeyGS, "", tcell.ModCtrl),
		tcell.NewEventKey(tcell.KeyRune, "]", tcell.ModCtrl),
		tcell.NewEventKeyEx(tcell.KeyRune, "]", tcell.ModCtrl, true, 0, 1),
	} {
		if got := conv(t, ev); got != want {
			t.Errorf("%v = %#v, want %#v", ev.Key(), got, want)
		}
	}
}

// TestLanguageKeyAliases: D-76. Terminal.app's Shift+F8 arrives as F16,
// VS Code's Alt+- as Alt+en dash, legacy Ctrl+Space as NUL.
func TestLanguageKeyAliases(t *testing.T) {
	for _, w := range []struct {
		name string
		ev   tcell.Event
		want api.KeyEvent
	}{
		{"F16", tcell.NewEventKey(tcell.KeyF16, "", 0), api.KeyEvent{Key: api.KeyF8, Mods: api.ModShift}},
		{"F8", tcell.NewEventKey(tcell.KeyF8, "", 0), api.KeyEvent{Key: api.KeyF8}},
		{"Shift+F8", tcell.NewEventKey(tcell.KeyF8, "", tcell.ModShift), api.KeyEvent{Key: api.KeyF8, Mods: api.ModShift}},
		{"Alt+en dash", tcell.NewEventKey(tcell.KeyRune, "–", tcell.ModAlt), api.KeyEvent{Key: api.KeyRune, Text: "-", Mods: api.ModAlt}},
		{"Alt+-", tcell.NewEventKey(tcell.KeyRune, "-", tcell.ModAlt), api.KeyEvent{Key: api.KeyRune, Text: "-", Mods: api.ModAlt}},
		{"en dash typed", tcell.NewEventKey(tcell.KeyRune, "–", 0), api.KeyEvent{Key: api.KeyRune, Text: "–"}},
		{"NUL", tcell.NewEventKey(tcell.KeyNUL, "", tcell.ModCtrl), api.KeyEvent{Key: api.KeyRune, Text: " ", Mods: api.ModCtrl}},
		{"Ctrl+Space kitty", tcell.NewEventKeyEx(tcell.KeyRune, " ", tcell.ModCtrl, true, 0, 1), api.KeyEvent{Key: api.KeyRune, Text: " ", Mods: api.ModCtrl}},
	} {
		if got := conv(t, w.ev); got != w.want {
			t.Errorf("%s = %#v, want %#v", w.name, got, w.want)
		}
	}
}
