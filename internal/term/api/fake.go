package api

import (
	"strings"
	"sync"

	"github.com/clipperhouse/displaywidth"
)

type fakeCell struct {
	s     string // "" is a blank cell
	style Style
	cont  bool // second cell of a double-width cluster
}

// Fake is an in-memory Screen for tests. It needs no terminal: tests Inject
// events and read the result back with Lines and Cursor.
type Fake struct {
	mu      sync.Mutex
	w, h    int
	cells   [][]fakeCell
	curX    int
	curY    int
	curShow bool
	events  chan Event
	closed  bool
	mouse   bool

	title     string
	titleSets int
}

// NewFake returns a Fake screen of the given size.
func NewFake(w, h int) *Fake {
	f := &Fake{events: make(chan Event, 4096)}
	f.resize(w, h)
	return f
}

func (f *Fake) resize(w, h int) {
	f.w, f.h = w, h
	f.cells = make([][]fakeCell, h)
	for y := range f.cells {
		f.cells[y] = make([]fakeCell, w)
	}
}

// Size implements Screen.
func (f *Fake) Size() (int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.w, f.h
}

// SetSize changes the size, blanks the screen and queues a ResizeEvent.
func (f *Fake) SetSize(w, h int) {
	f.mu.Lock()
	f.resize(w, h)
	f.mu.Unlock()
	f.Inject(ResizeEvent{W: w, H: h})
}

// SetCell implements Screen.
func (f *Fake) SetCell(x, y int, s string, style Style) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if y < 0 || y >= f.h || x < 0 || x >= f.w {
		return
	}
	w := displaywidth.String(s)
	if w > 1 && x+1 >= f.w {
		return // does not fit
	}
	f.cells[y][x] = fakeCell{s: s, style: style}
	if w > 1 {
		f.cells[y][x+1] = fakeCell{cont: true, style: style}
	}
}

// ShowCursor implements Screen.
func (f *Fake) ShowCursor(x, y int) {
	f.mu.Lock()
	f.curX, f.curY, f.curShow = x, y, true
	f.mu.Unlock()
}

// HideCursor implements Screen.
func (f *Fake) HideCursor() {
	f.mu.Lock()
	f.curShow = false
	f.mu.Unlock()
}

// Clear implements Screen. It also hides the cursor, as a redraw starts over.
func (f *Fake) Clear() {
	f.mu.Lock()
	f.resize(f.w, f.h)
	f.curShow = false
	f.mu.Unlock()
}

// Show implements Screen; the Fake has nothing to flush.
func (f *Fake) Show() {}

// SetTitle implements Screen: it records the title and counts the calls, so
// tests can check both the text and that it is not set on every frame.
func (f *Fake) SetTitle(title string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.title = title
	f.titleSets++
}

// Title returns the last title set and how many times SetTitle was called.
func (f *Fake) Title() (string, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.title, f.titleSets
}

// Events implements Screen.
func (f *Fake) Events() <-chan Event { return f.events }

// Fini implements Screen: it closes the event channel.
func (f *Fake) Fini() {
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.closed {
		f.closed = true
		close(f.events)
	}
}

// SetMouse implements MouseSwitch: it records whether reporting is on.
func (f *Fake) SetMouse(on bool) {
	f.mu.Lock()
	f.mouse = on
	f.mu.Unlock()
}

// MouseOn reports whether mouse reporting was last switched on.
func (f *Fake) MouseOn() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.mouse
}

// Inject queues an event, as if the terminal had delivered it.
func (f *Fake) Inject(ev Event) { f.events <- ev }

// Type queues a printable KeyEvent for each rune in s; "\n" is sent as Enter
// and "\t" as Tab.
func (f *Fake) Type(s string) {
	for _, r := range s {
		switch r {
		case '\n':
			f.Inject(KeyEvent{Key: KeyEnter})
		case '\t':
			f.Inject(KeyEvent{Key: KeyTab})
		default:
			f.Inject(KeyEvent{Key: KeyRune, Text: string(r)})
		}
	}
}

// Lines returns the screen contents, one string per row, with trailing blanks
// trimmed. Double-width clusters appear once.
func (f *Fake) Lines() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make([]string, f.h)
	for y, row := range f.cells {
		var sb strings.Builder
		for _, c := range row {
			switch {
			case c.cont:
			case c.s == "":
				sb.WriteByte(' ')
			default:
				sb.WriteString(c.s)
			}
		}
		out[y] = strings.TrimRight(sb.String(), " ")
	}
	return out
}

// Cursor returns the cursor position and whether it is shown.
func (f *Fake) Cursor() (x, y int, shown bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.curX, f.curY, f.curShow
}

// StyleAt returns the style of the cell at (x, y).
func (f *Fake) StyleAt(x, y int) Style {
	f.mu.Lock()
	defer f.mu.Unlock()
	if y < 0 || y >= f.h || x < 0 || x >= f.w {
		return StyleDefault
	}
	return f.cells[y][x].style
}
