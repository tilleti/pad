package term

import (
	"strings"

	"github.com/gdamore/tcell/v3"

	"github.com/tilleti/pad/internal/term/api"
)

// converter turns tcell events into PAD events. It is stateful only because a
// bracketed paste arrives as a start marker, a run of key events and an end
// marker, which we fold into one api.PasteEvent.
type converter struct {
	inPaste bool
	paste   strings.Builder
	skipLF  bool // the previous pasted key was Enter; swallow a following Ctrl+J (CRLF)
}

// convert returns the PAD event for ev, or nil if there is none (release
// events, unsupported events, and the middle of a paste).
func (c *converter) convert(ev tcell.Event) api.Event {
	switch ev := ev.(type) {
	case *tcell.EventPaste:
		if ev.Start() {
			c.inPaste = true
			c.paste.Reset()
			c.skipLF = false
			return nil
		}
		if !c.inPaste {
			return nil
		}
		c.inPaste = false
		return api.PasteEvent{Text: c.paste.String()}
	case *tcell.EventFocus:
		return api.FocusEvent{Focused: ev.Focused}
	case *tcell.EventResize:
		w, h := ev.Size()
		return api.ResizeEvent{W: w, H: h}
	case *tcell.EventKey:
		if !ev.Pressed() {
			return nil // key release (kitty / Win32 keyboard protocols)
		}
		if c.inPaste {
			c.pasteKey(ev)
			return nil
		}
		if k, ok := normalizeKey(ev.Key(), ev.Str(), ev.Modifiers()); ok {
			return k
		}
	}
	return nil
}

// pasteKey appends the text a key event stands for inside a paste.
func (c *converter) pasteKey(ev *tcell.EventKey) {
	switch k := ev.Key(); {
	case k == tcell.KeyRune:
		c.paste.WriteString(ev.Str())
		c.skipLF = false
	case k == tcell.KeyEnter:
		c.paste.WriteByte('\n')
		c.skipLF = true
	case k == tcell.KeyCtrlJ:
		if !c.skipLF {
			c.paste.WriteByte('\n')
		}
		c.skipLF = false
	case k == tcell.KeyTab:
		c.paste.WriteByte('\t')
		c.skipLF = false
	}
}

const modMask = tcell.ModShift | tcell.ModCtrl | tcell.ModAlt | tcell.ModMeta

func convertMods(m tcell.ModMask) api.Mods {
	var out api.Mods
	if m&tcell.ModShift != 0 {
		out |= api.ModShift
	}
	if m&tcell.ModCtrl != 0 {
		out |= api.ModCtrl
	}
	if m&tcell.ModAlt != 0 {
		out |= api.ModAlt
	}
	if m&tcell.ModMeta != 0 {
		out |= api.ModMeta
	}
	return out
}

// normalizeKey folds the ways tcell v3 reports one physical key into PAD's
// single canonical form (see api.KeyEvent):
//   - legacy terminals send Ctrl+letter as KeyCtrlA..KeyCtrlZ, kitty-protocol
//     terminals as KeyRune plus ModCtrl; both become {KeyRune, "a", Ctrl}.
//     Enter, Tab and Backspace share numbers with Ctrl+M/I/H, so the named
//     keys are matched first and stay named.
//   - legacy Shift+Tab is KeyBacktab, advanced protocols send KeyTab+ModShift;
//     both become {KeyTab, "", Shift}.
//   - letters typed with Ctrl are lower-cased (Ctrl+Shift+F may carry "F").
//
// ok is false for keys PAD does not name.
func normalizeKey(k tcell.Key, str string, mod tcell.ModMask) (api.KeyEvent, bool) {
	mods := convertMods(mod & modMask)
	if named, ok := namedKeys[k]; ok {
		return api.KeyEvent{Key: named, Mods: mods}, true
	}
	if k == tcell.KeyBacktab {
		return api.KeyEvent{Key: api.KeyTab, Mods: mods | api.ModShift}, true
	}
	if k >= tcell.KeyF1 && k <= tcell.KeyF12 {
		return api.KeyEvent{Key: api.KeyF1 + api.Key(k-tcell.KeyF1), Mods: mods}, true
	}
	if k >= tcell.KeyCtrlA && k <= tcell.KeyCtrlZ {
		return api.KeyEvent{Key: api.KeyRune, Text: string(rune('a' + (k - tcell.KeyCtrlA))), Mods: mods | api.ModCtrl}, true
	}
	if k == tcell.KeyRune {
		if str == "" {
			return api.KeyEvent{}, false
		}
		if mods&api.ModCtrl != 0 {
			str = strings.ToLower(str)
		}
		return api.KeyEvent{Key: api.KeyRune, Text: str, Mods: mods}, true
	}
	return api.KeyEvent{}, false
}

var namedKeys = map[tcell.Key]api.Key{
	tcell.KeyEnter:      api.KeyEnter,
	tcell.KeyBackspace:  api.KeyBackspace,
	tcell.KeyBackspace2: api.KeyBackspace,
	tcell.KeyTab:        api.KeyTab,
	tcell.KeyEsc:        api.KeyEsc,
	tcell.KeyDelete:     api.KeyDelete,
	tcell.KeyInsert:     api.KeyInsert,
	tcell.KeyUp:         api.KeyUp,
	tcell.KeyDown:       api.KeyDown,
	tcell.KeyLeft:       api.KeyLeft,
	tcell.KeyRight:      api.KeyRight,
	tcell.KeyHome:       api.KeyHome,
	tcell.KeyEnd:        api.KeyEnd,
	tcell.KeyPgUp:       api.KeyPgUp,
	tcell.KeyPgDn:       api.KeyPgDn,
}
