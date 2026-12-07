// Package term is the only package that imports tcell. It implements
// api.Screen on a real terminal (New) or tcell's in-memory one (NewMock) and
// normalizes tcell's events into PAD's own (see api.KeyEvent).
package term

import (
	"sync"

	"github.com/gdamore/tcell/v3"
	"github.com/gdamore/tcell/v3/vt"

	"github.com/tilleti/pad/internal/term/api"
)

// screen adapts a tcell.Screen to api.Screen.
type screen struct {
	s      tcell.Screen
	events chan api.Event
	done   chan struct{}
	once   sync.Once
}

// New opens the real terminal with bracketed paste enabled.
func New() (api.Screen, error) {
	ts, err := tcell.NewScreen()
	if err != nil {
		return nil, err
	}
	return wrap(ts)
}

func wrap(ts tcell.Screen) (*screen, error) {
	if err := ts.Init(); err != nil {
		return nil, err
	}
	ts.EnablePaste()
	ts.EnableFocus()
	sc := &screen{s: ts, events: make(chan api.Event, 256), done: make(chan struct{})}
	go sc.pump()
	return sc, nil
}

// pump converts tcell events until tcell closes its queue (after Fini).
func (sc *screen) pump() {
	defer close(sc.events)
	var c converter
	for tev := range sc.s.EventQ() {
		ev := c.convert(tev)
		if ev == nil {
			continue
		}
		select {
		case sc.events <- ev:
		case <-sc.done:
			return
		}
	}
}

func (sc *screen) Size() (int, int) { return sc.s.Size() }

func (sc *screen) SetCell(x, y int, s string, st api.Style) {
	sc.s.PutStrStyled(x, y, s, toTcell(st))
}

func (sc *screen) ShowCursor(x, y int) { sc.s.ShowCursor(x, y) }
func (sc *screen) HideCursor()         { sc.s.HideCursor() }
func (sc *screen) Clear()              { sc.s.Clear() }
func (sc *screen) Show()               { sc.s.Show() }

// SetTitle sets the terminal window title (tcell sends the escape sequence).
func (sc *screen) SetTitle(title string) { sc.s.SetTitle(title) }

// SetClipboard asks the terminal to put text on its clipboard (OSC 52).
// Terminals may ignore it. ui and cmd/pad reach it through an optional
// interface check, so api.Screen stays small.
func (sc *screen) SetClipboard(text string) { sc.s.SetClipboard([]byte(text)) }

// SetMouse turns mouse reporting on (button presses and drags, not plain
// motion) or off. Off lets the terminal's own text selection work.
func (sc *screen) SetMouse(on bool) {
	if on {
		sc.s.EnableMouse(tcell.MouseDragEvents)
	} else {
		sc.s.DisableMouse()
	}
}

func (sc *screen) Events() <-chan api.Event { return sc.events }

func (sc *screen) Fini() {
	sc.once.Do(func() {
		close(sc.done)
		sc.s.Fini()
	})
}

// toTcell turns a PAD style into tcell's: the base look, then the underline.
func toTcell(st api.Style) tcell.Style {
	ts := baseStyle(st.Base())
	switch st.Under() {
	// Curly underlines (and a colour for them) are sent as the "4:3" and
	// "58" escape sequences; tcell sends a plain underline first, so a
	// terminal that does not know the curly kind still shows a straight one.
	// There is no reliable way to ask a terminal, so no detection is done.
	case api.UnderError:
		ts = ts.Underline(tcell.UnderlineStyleCurly, tcell.ColorRed)
	case api.UnderWarning:
		ts = ts.Underline(tcell.UnderlineStyleCurly, tcell.ColorYellow)
	case api.UnderInfo:
		ts = ts.Underline(tcell.UnderlineStyleCurly, tcell.ColorGray)
	case api.UnderSpell:
		ts = ts.Underline(tcell.UnderlineStyleSolid, tcell.ColorGray)
	}
	return ts
}

func baseStyle(st api.Style) tcell.Style {
	switch st {
	case api.StyleReverse:
		return tcell.StyleDefault.Reverse(true)
	case api.StyleDim:
		return tcell.StyleDefault.Dim(true)
	case api.StyleTab:
		// ANSI colour 8, so it follows the terminal's own palette.
		return tcell.StyleDefault.Background(tcell.ColorGray)
	case api.StyleTabActive:
		return tcell.StyleDefault.Bold(true)
	case api.StyleTabMark:
		return tcell.StyleDefault.Foreground(tcell.ColorBlue).Bold(true)
	case api.StyleMatch:
		// ANSI colours, so they follow the terminal's palette.
		return tcell.StyleDefault.Background(tcell.ColorOlive).Foreground(tcell.ColorWhite)
	case api.StyleMatchCurrent:
		return tcell.StyleDefault.Background(tcell.ColorYellow).Foreground(tcell.ColorBlack).Bold(true)
	// Syntax colours are the terminal's own 16 ANSI colours, so they follow
	// its light or dark scheme (no themes until Phase 5).
	case api.StyleKeyword:
		return tcell.StyleDefault.Foreground(tcell.ColorPurple)
	case api.StyleString:
		return tcell.StyleDefault.Foreground(tcell.ColorGreen)
	case api.StyleComment:
		return tcell.StyleDefault.Foreground(tcell.ColorGray)
	case api.StyleNumber:
		return tcell.StyleDefault.Foreground(tcell.ColorOlive)
	case api.StyleType:
		return tcell.StyleDefault.Foreground(tcell.ColorTeal)
	case api.StylePunct:
		return tcell.StyleDefault.Dim(true)
	}
	return tcell.StyleDefault
}

// Mock is a screen on tcell's in-memory terminal, for tests of this package
// that need to exercise the real tcell input parser. UI tests use api.Fake.
type Mock struct {
	*screen
	term vt.MockTerm
}

// NewMock returns a Mock of the given size.
func NewMock(w, h int) (*Mock, error) {
	mt := vt.NewMockTerm(vt.MockOptSize{X: vt.Col(w), Y: vt.Row(h)})
	ts, err := tcell.NewTerminfoScreenFromTty(mt)
	if err != nil {
		return nil, err
	}
	sc, err := wrap(ts)
	if err != nil {
		return nil, err
	}
	return &Mock{screen: sc, term: mt}, nil
}

// SendRaw feeds raw bytes to the terminal input, exactly as a terminal
// would: "\x01" is legacy Ctrl+A, "\x1b[97;5u" is kitty-protocol Ctrl+A.
func (m *Mock) SendRaw(b []byte) { m.term.SendRaw(b) }

// Lines reads the screen back as text, one string per row, trailing blanks
// trimmed.
func (m *Mock) Lines() []string {
	w, h := m.s.Size()
	out := make([]string, h)
	for y := 0; y < h; y++ {
		line := ""
		for x := 0; x < w; {
			str, _, width := m.s.Get(x, y)
			if str == "" {
				str = " "
			}
			line += str
			if width < 1 {
				width = 1
			}
			x += width
		}
		for len(line) > 0 && line[len(line)-1] == ' ' {
			line = line[:len(line)-1]
		}
		out[y] = line
	}
	return out
}
