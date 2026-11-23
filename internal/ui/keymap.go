package ui

import "github.com/tilleti/pad/internal/term/api"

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
// data, not code: the palette PR will show these next to command titles, and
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

	add(api.KeyRune, "n", ctrl, "tab.new")
	add(api.KeyRune, "w", ctrl, "tab.close")
	add(api.KeyRune, "o", ctrl, "file.open")
	add(api.KeyRune, "s", ctrl, "file.save")
	// Alt+1..9 go to a tab; next and previous are palette-only (D-32).
	for n := 1; n <= 9; n++ {
		add(api.KeyRune, string(rune('0'+n)), alt, "tab.goto-"+string(rune('0'+n)))
	}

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

// chordOf converts an event to its keymap chord.
func chordOf(ev api.KeyEvent) Chord {
	c := Chord{Key: ev.Key, Mods: ev.Mods}
	if ev.Key == api.KeyRune {
		c.Text = ev.Text
	}
	return c
}
