// Package api holds the terminal types PAD's UI is written against: the
// Screen interface, the PAD-owned event types and a styling enum. It has no
// terminal-library dependency, so internal/ui can import it without pulling
// in tcell. internal/term implements Screen on top of tcell; Fake is an
// in-memory implementation for tests.
package api

// Key identifies a non-text key. Printable keys are KeyRune with the typed
// text in KeyEvent.Text.
type Key int

// Keys. F1..F12 are consecutive, so KeyF1+n is F(n+1).
const (
	KeyRune Key = iota
	KeyEnter
	KeyBackspace
	KeyTab
	KeyEsc
	KeyDelete
	KeyInsert
	KeyUp
	KeyDown
	KeyLeft
	KeyRight
	KeyHome
	KeyEnd
	KeyPgUp
	KeyPgDn
	KeyF1
	KeyF2
	KeyF3
	KeyF4
	KeyF5
	KeyF6
	KeyF7
	KeyF8
	KeyF9
	KeyF10
	KeyF11
	KeyF12
	KeyOther // a key PAD has no name for; ignored by the UI
)

// Mods is a set of modifier keys. Left/right side information is dropped.
type Mods uint8

// Modifier bits.
const (
	ModShift Mods = 1 << iota
	ModCtrl
	ModAlt
	ModMeta
)

// Event is anything delivered on Screen.Events: KeyEvent, PasteEvent,
// ResizeEvent or FocusEvent.
type Event interface{ isEvent() }

// KeyEvent is one key press in PAD's single canonical form, whatever the
// terminal's keyboard protocol: Ctrl+A is always {KeyRune, "a", ModCtrl} and
// Shift+Tab is always {KeyTab, "", ModShift}. Release events never appear.
type KeyEvent struct {
	Key  Key
	Text string // typed text (a grapheme cluster) when Key == KeyRune
	Mods Mods
}

// PasteEvent is a whole bracketed paste, delivered as one event.
type PasteEvent struct{ Text string }

// ResizeEvent reports the new screen size in cells.
type ResizeEvent struct{ W, H int }

// FocusEvent reports that the terminal window gained or lost focus. Only
// terminals that support focus reporting send it.
type FocusEvent struct{ Focused bool }

func (FocusEvent) isEvent()  {}
func (KeyEvent) isEvent()    {}
func (PasteEvent) isEvent()  {}
func (ResizeEvent) isEvent() {}

// Style is the small set of looks the UI uses.
type Style uint8

// Styles.
const (
	StyleDefault   Style = iota
	StyleReverse         // selection
	StyleDim             // status bar
	StyleTab             // inactive tab: grey background
	StyleTabActive       // active tab: bold, editor background
)

// Screen is the surface the UI draws on and reads events from.
type Screen interface {
	// Size returns the width and height in cells.
	Size() (w, h int)
	// SetCell writes one grapheme cluster with its top-left cell at (x, y). A
	// double-width cluster covers (x, y) and (x+1, y); the caller does not
	// write x+1. Writes outside the screen are ignored.
	SetCell(x, y int, s string, style Style)
	// ShowCursor places the cursor; HideCursor removes it.
	ShowCursor(x, y int)
	HideCursor()
	// Clear blanks the drawing surface; Show flushes it to the terminal.
	Clear()
	Show()
	// Events delivers input until Fini closes the channel.
	Events() <-chan Event
	// Fini restores the terminal. Call it exactly once.
	Fini()
}
