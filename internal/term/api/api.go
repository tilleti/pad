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
// ResizeEvent, FocusEvent or MouseEvent.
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

// MouseButton is the button a MouseEvent is about.
type MouseButton uint8

// Mouse buttons. Wheel impulses arrive as presses of MouseWheelUp or
// MouseWheelDown and have no release or drag.
const (
	MouseNone MouseButton = iota
	MouseLeft
	MouseMiddle
	MouseRight
	MouseWheelUp
	MouseWheelDown
)

// MouseKind says what happened to the button. Terminals report button
// states, not transitions; internal/term derives these from the changes.
type MouseKind uint8

// Mouse event kinds.
const (
	MousePress   MouseKind = iota // a button went down (or one wheel impulse)
	MouseDrag                     // the pointer moved with the button held
	MouseRelease                  // the button went up; Button is the one released
)

// MouseEvent is one mouse action at a screen cell (0, 0 is the top left).
type MouseEvent struct {
	X, Y   int
	Button MouseButton
	Kind   MouseKind
	Mods   Mods
}

// MouseSwitch is implemented by screens that can turn mouse reporting on and
// off. The UI reaches it through an optional interface check, so Screen stays
// small. Reporting starts off.
type MouseSwitch interface{ SetMouse(on bool) }

func (MouseEvent) isEvent()  {}
func (FocusEvent) isEvent()  {}
func (KeyEvent) isEvent()    {}
func (PasteEvent) isEvent()  {}
func (ResizeEvent) isEvent() {}

// Style is the small set of looks the UI uses: one of the base styles below
// in the low five bits, plus an optional underline kind in the top three
// (WithUnder). The underline is drawn on top of the base look, so a keyword
// stays purple with a red wave under it.
type Style uint8

// Underline is a kind of underline (diagnostics, P4-12). The terminal layer
// decides how each is drawn.
type Underline uint8

// Underline kinds.
const (
	UnderNone    Underline = iota
	UnderError             // curly, red
	UnderWarning           // curly, yellow
	UnderInfo              // curly, dim (information and hints)
	UnderSpell             // straight, dim (spelling, P4-17)
)

const (
	styleBaseMask  Style = 1<<5 - 1
	styleUnderBits       = 5
)

// Base returns s without its underline.
func (s Style) Base() Style { return s & styleBaseMask }

// Under returns s's underline kind.
func (s Style) Under() Underline { return Underline(s >> styleUnderBits) }

// WithUnder returns s with underline kind u (UnderNone removes it).
func (s Style) WithUnder(u Underline) Style { return s.Base() | Style(u)<<styleUnderBits }

// Styles.
const (
	StyleDefault      Style = iota
	StyleReverse            // selection
	StyleDim                // status bar
	StyleTab                // inactive tab: grey background
	StyleTabActive          // active tab: bold, editor background
	StyleMatch              // a find match
	StyleMatchCurrent       // the current find match
	StyleKeyword            // syntax highlighting: keyword
	StyleString             // string
	StyleComment            // comment
	StyleNumber             // number
	StyleType               // type or builtin
	StylePunct              // punctuation and operators (dim)
	StyleTabMark            // the side tab list's ▌ beside the active tab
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
	// SetTitle sets the window or tab title. The UI calls it only when the
	// title changes.
	SetTitle(title string)
	// Events delivers input until Fini closes the channel.
	Events() <-chan Event
	// Fini restores the terminal. Call it exactly once.
	Fini()
}
