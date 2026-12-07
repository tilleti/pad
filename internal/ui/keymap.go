package ui

import (
	"strconv"
	"strings"

	"github.com/tilleti/pad/internal/term/api"
)

// Chord is a key as the keymap sees it: the canonical form from
// api.KeyEvent, minus Text for non-rune keys.
type Chord struct {
	Key  api.Key
	Text string // lower-case letter or symbol, for KeyRune only
	Mods api.Mods
}

// Binding maps a chord to a command ID.
type Binding struct {
	Chord   Chord
	Command string
}

// DefaultKeymap is the key table (D-22, D-32, docs/keybindings.md). It is
// data, not code: the palette shows these next to command titles, and
// user remapping can later replace the slice. Keys that legacy terminals
// cannot send are deliberately absent; those actions are palette-only.
var DefaultKeymap = buildKeymap()

func buildKeymap() []Binding {
	const (
		shift = api.ModShift
		ctrl  = api.ModCtrl
		alt   = api.ModAlt
	)
	var b []Binding
	add := func(k api.Key, text string, mods api.Mods, cmd string) {
		b = append(b, Binding{Chord{k, text, mods}, cmd})
	}
	// Each movement gets a plain key (cursor.*) and a Shift variant (select.*).
	nav := func(k api.Key, text string, mods api.Mods, name string) {
		add(k, text, mods, "cursor."+name)
		add(k, text, mods|shift, "select."+name)
	}

	nav(api.KeyLeft, "", 0, "left")
	nav(api.KeyRight, "", 0, "right")
	nav(api.KeyUp, "", 0, "up")
	nav(api.KeyDown, "", 0, "down")
	nav(api.KeyLeft, "", ctrl, "word-left")
	nav(api.KeyRight, "", ctrl, "word-right")
	// macOS terminals send Option+Left/Right as Alt+b / Alt+f.
	add(api.KeyRune, "b", alt, "cursor.word-left")
	add(api.KeyRune, "f", alt, "cursor.word-right")
	nav(api.KeyHome, "", 0, "home")
	nav(api.KeyEnd, "", 0, "line-end")
	nav(api.KeyHome, "", ctrl, "doc-start")
	nav(api.KeyEnd, "", ctrl, "doc-end")
	nav(api.KeyPgUp, "", 0, "page-up")
	nav(api.KeyPgDn, "", 0, "page-down")

	add(api.KeyRune, "a", ctrl, "select.all")
	add(api.KeyRune, "z", ctrl, "edit.undo")
	add(api.KeyRune, "y", ctrl, "edit.redo")
	add(api.KeyRune, "q", ctrl, "app.quit")
	add(api.KeyRune, "c", ctrl, "edit.copy")
	add(api.KeyRune, "x", ctrl, "edit.cut")
	add(api.KeyRune, "v", ctrl, "edit.paste")
	add(api.KeyRune, "p", ctrl, "palette.go")
	add(api.KeyF1, "", 0, "palette.commands")
	add(api.KeyF10, "", 0, "menu.open")

	add(api.KeyRune, "n", ctrl, "tab.new")
	add(api.KeyRune, "w", ctrl, "tab.close")
	add(api.KeyRune, "o", ctrl, "file.open")
	add(api.KeyRune, "s", ctrl, "file.save")
	add(api.KeyRune, "f", ctrl, "search.find")
	add(api.KeyRune, "r", ctrl, "search.replace")
	// Alt+1..9 go to a tab; next and previous are palette-only (D-32).
	for n := 1; n <= 9; n++ {
		add(api.KeyRune, string(rune('0'+n)), alt, "tab.goto-"+string(rune('0'+n)))
	}

	// Split panes (P3-9, D-70): the only candidates that reach PAD in Ghostty,
	// VS Code and Terminal.app. Ctrl+\ is missing in Terminal.app; Alt+\ and
	// Alt+` arrive as other keys in VS Code.
	add(api.KeyRune, "]", ctrl, "view.split-right")
	add(api.KeyRune, "o", alt, "view.focus-next")

	// Language features (P4-19, D-76): the candidates that reached PAD in
	// Ghostty, VS Code and Terminal.app. Go Forward stays palette-only.
	// Ctrl+Space is missing in VS Code (completion is automatic anyway); Alt+-
	// arrives as Alt+en dash in VS Code and Shift+F8 as F16 in Terminal.app,
	// both folded in internal/term (normalizeKey).
	add(api.KeyRune, " ", ctrl, "code.complete")
	add(api.KeyF12, "", 0, "code.definition")
	add(api.KeyRune, "-", alt, "code.back")
	add(api.KeyRune, "k", alt, "code.hover")
	add(api.KeyF8, "", 0, "problems.next")
	add(api.KeyF8, "", shift, "problems.prev")

	add(api.KeyBackspace, "", 0, "edit.backspace")
	add(api.KeyDelete, "", 0, "edit.delete")
	add(api.KeyEnter, "", 0, "edit.newline")
	add(api.KeyTab, "", 0, "edit.tab")
	return b
}

// keyIndex is DefaultKeymap as a lookup table.
var keyIndex = func() map[Chord]string {
	m := make(map[Chord]string, len(DefaultKeymap))
	for _, b := range DefaultKeymap {
		m[b.Chord] = b.Command
	}
	return m
}()

// KeyHint formats a command's first binding for display, e.g. "Ctrl+N" or
// "Alt+1". It returns "" for palette-only commands.
func KeyHint(command string) string {
	for _, b := range DefaultKeymap {
		if b.Command == command {
			return chordString(b.Chord)
		}
	}
	return ""
}

var keyNames = map[api.Key]string{
	api.KeyEnter: "Enter", api.KeyBackspace: "Backspace", api.KeyTab: "Tab",
	api.KeyEsc: "Esc", api.KeyDelete: "Delete", api.KeyInsert: "Insert",
	api.KeyUp: "Up", api.KeyDown: "Down", api.KeyLeft: "Left", api.KeyRight: "Right",
	api.KeyHome: "Home", api.KeyEnd: "End", api.KeyPgUp: "PgUp", api.KeyPgDn: "PgDn",
}

func chordString(c Chord) string {
	s := ""
	if c.Mods&api.ModCtrl != 0 {
		s += "Ctrl+"
	}
	if c.Mods&api.ModAlt != 0 {
		s += "Alt+"
	}
	if c.Mods&api.ModMeta != 0 {
		s += "Meta+"
	}
	if c.Mods&api.ModShift != 0 {
		s += "Shift+"
	}
	switch {
	case c.Key == api.KeyRune && c.Text == " ":
		return s + "Space"
	case c.Key == api.KeyRune:
		return s + strings.ToUpper(c.Text)
	case c.Key >= api.KeyF1 && c.Key <= api.KeyF12:
		return s + "F" + strconv.Itoa(int(c.Key-api.KeyF1)+1)
	}
	return s + keyNames[c.Key]
}

// chordOf converts an event to its keymap chord.
func chordOf(ev api.KeyEvent) Chord {
	c := Chord{Key: ev.Key, Mods: ev.Mods}
	if ev.Key == api.KeyRune {
		c.Text = ev.Text
	}
	return c
}
