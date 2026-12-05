package term

import (
	"testing"
	"time"

	"github.com/gdamore/tcell/v3"

	"github.com/tilleti/pad/internal/term/api"
)

func mev(x, y int, b tcell.ButtonMask, m tcell.ModMask) *tcell.EventMouse {
	return tcell.NewEventMouse(x, y, b, m)
}

// TestMouseDerivesPressDragRelease feeds the button-state reports tcell
// delivers and checks the press / drag / release PAD derives from them.
func TestMouseDerivesPressDragRelease(t *testing.T) {
	var c converter
	steps := []struct {
		name string
		in   *tcell.EventMouse
		want api.Event // nil: no event
	}{
		{"motion without a button", mev(1, 1, tcell.ButtonNone, 0), nil},
		{"press", mev(2, 3, tcell.Button1, 0), api.MouseEvent{X: 2, Y: 3, Button: api.MouseLeft, Kind: api.MousePress}},
		{"same cell again", mev(2, 3, tcell.Button1, 0), nil},
		{"drag", mev(5, 3, tcell.Button1, 0), api.MouseEvent{X: 5, Y: 3, Button: api.MouseLeft, Kind: api.MouseDrag}},
		{"release", mev(5, 4, tcell.ButtonNone, 0), api.MouseEvent{X: 5, Y: 4, Button: api.MouseLeft, Kind: api.MouseRelease}},
		{"motion after release", mev(6, 4, tcell.ButtonNone, 0), nil},
		{"middle press", mev(0, 0, tcell.Button3, 0), api.MouseEvent{Button: api.MouseMiddle, Kind: api.MousePress}},
		{"middle release", mev(0, 0, tcell.ButtonNone, 0), api.MouseEvent{Button: api.MouseMiddle, Kind: api.MouseRelease}},
		{"right press", mev(1, 0, tcell.Button2, 0), api.MouseEvent{X: 1, Button: api.MouseRight, Kind: api.MousePress}},
		{"another button replaces it", mev(1, 0, tcell.Button1, 0), api.MouseEvent{X: 1, Button: api.MouseLeft, Kind: api.MousePress}},
		{"release", mev(1, 0, tcell.ButtonNone, 0), api.MouseEvent{X: 1, Button: api.MouseLeft, Kind: api.MouseRelease}},
		{"wheel up", mev(4, 4, tcell.WheelUp, 0), api.MouseEvent{X: 4, Y: 4, Button: api.MouseWheelUp}},
		{"wheel down", mev(4, 4, tcell.WheelDown, 0), api.MouseEvent{X: 4, Y: 4, Button: api.MouseWheelDown}},
		{"wheel sideways is ignored", mev(4, 4, tcell.WheelLeft, 0), nil},
		{"shift press", mev(7, 7, tcell.Button1, tcell.ModShift), api.MouseEvent{X: 7, Y: 7, Button: api.MouseLeft, Kind: api.MousePress, Mods: api.ModShift}},
	}
	for _, st := range steps {
		got := c.convert(st.in)
		if got != st.want {
			t.Errorf("%s: got %#v, want %#v", st.name, got, st.want)
		}
	}
}

// TestMouseThroughTcellParser sends real SGR mouse reports through tcell's
// input parser once reporting is on.
func TestMouseThroughTcellParser(t *testing.T) {
	m, err := NewMock(40, 10)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Fini()
	m.SetMouse(true)
	if ev := <-m.Events(); ev != (api.ResizeEvent{W: 40, H: 10}) { // the initial size report
		t.Fatalf("first event = %#v", ev)
	}
	m.SendRaw([]byte("\x1b[<0;5;3M\x1b[<32;8;3M\x1b[<0;8;3m\x1b[<64;8;3M"))
	want := []api.MouseEvent{
		{X: 4, Y: 2, Button: api.MouseLeft, Kind: api.MousePress},
		{X: 7, Y: 2, Button: api.MouseLeft, Kind: api.MouseDrag},
		{X: 7, Y: 2, Button: api.MouseLeft, Kind: api.MouseRelease},
		{X: 7, Y: 2, Button: api.MouseWheelUp},
	}
	for _, w := range want {
		select {
		case ev := <-m.Events():
			for {
				// tcell may report the size again once mouse reporting is
				// on (seen on macOS CI); a repeated size is not a mouse event.
				if _, ok := ev.(api.ResizeEvent); !ok {
					break
				}
				ev = <-m.Events()
			}
			if ev != w {
				t.Fatalf("got %#v, want %#v", ev, w)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for %#v", w)
		}
	}
}
