package ui

import (
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// prompt is the one-line input shown at the bottom in place of the status
// line (Open, Save As, Set Language). It has a cursor (pos, a rune index into
// text) and edits like a shell line: arrows and Home/End move, word keys move
// and delete by word, Backspace and Delete remove around the cursor, Tab
// completes a path when the cursor is at the end, Enter accepts, Esc cancels.
type prompt struct {
	label    string
	text     []rune
	pos      int    // cursor: 0..len(text)
	hint     string // candidate names after an ambiguous Tab
	complete bool   // Tab completes file names
	confirm  bool   // yes/no question: one key answers it
	// completer, when set, replaces path completion for Tab: it returns the
	// completed text and the candidates that matched.
	completer  func(text string) (string, []string)
	allowEmpty bool // Enter on empty text submits "" instead of cancelling
	submit     func(text string)
}

// newConfirm returns a yes/no prompt showing question (e.g. "Delete x? (y/N)").
// Only y or Y answers yes and runs yes; every other key, Esc and Enter
// included, answers no and closes it, so the default is always "no".
func newConfirm(question string, yes func()) *prompt {
	return &prompt{label: question, confirm: true, submit: func(string) { yes() }}
}

// newPrompt returns a text prompt with the cursor at the end of text.
func newPrompt(label, text string, complete bool, submit func(string)) *prompt {
	t := []rune(text)
	return &prompt{label: label, text: t, pos: len(t), complete: complete, submit: submit}
}

// isWordRune reports whether r is part of a word. Everything else (space,
// '/', '\', '.', '-', ...) separates words, so each path segment is a word.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

// wordLeft returns the start of the word before the cursor: separators are
// skipped first, then the word itself.
func (p *prompt) wordLeft() int {
	i := p.pos
	for i > 0 && !isWordRune(p.text[i-1]) {
		i--
	}
	for i > 0 && isWordRune(p.text[i-1]) {
		i--
	}
	return i
}

// wordRight returns the end of the word after the cursor.
func (p *prompt) wordRight() int {
	i, n := p.pos, len(p.text)
	for i < n && !isWordRune(p.text[i]) {
		i++
	}
	for i < n && isWordRune(p.text[i]) {
		i++
	}
	return i
}

// clampPos keeps the cursor inside the text (the text may be replaced directly).
func (p *prompt) clampPos() { p.pos = max(0, min(p.pos, len(p.text))) }

// deleteRange removes text[from:to] (clamped to the text) and leaves the
// cursor at from.
func (p *prompt) deleteRange(from, to int) {
	from, to = max(from, 0), min(to, len(p.text))
	if from >= to {
		return
	}
	p.text = append(p.text[:from], p.text[to:]...)
	p.pos = from
	p.hint = ""
}

// handleKey returns done = true when the prompt should close (accepted or
// cancelled).
func (p *prompt) handleKey(ev api.KeyEvent) (done bool) {
	if p.confirm {
		if ev.Key == api.KeyRune && ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0 && (ev.Text == "y" || ev.Text == "Y") {
			p.submit("y")
		}
		return true
	}
	p.clampPos()
	mods := ev.Mods
	plain := mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0
	switch {
	case ev.Key == api.KeyEsc:
		return true
	case ev.Key == api.KeyEnter:
		text := strings.TrimSpace(string(p.text))
		if text == "" && !p.allowEmpty {
			return true
		}
		p.submit(text)
		return true
	case ev.Key == api.KeyLeft && mods&api.ModCtrl != 0:
		p.pos = p.wordLeft()
	case ev.Key == api.KeyLeft && mods&(api.ModAlt|api.ModMeta) == 0:
		p.pos = max(p.pos-1, 0)
	case ev.Key == api.KeyRight && mods&api.ModCtrl != 0:
		p.pos = p.wordRight()
	case ev.Key == api.KeyRight && mods&(api.ModAlt|api.ModMeta) == 0:
		p.pos = min(p.pos+1, len(p.text))
	case ev.Key == api.KeyHome, ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "a":
		p.pos = 0
	case ev.Key == api.KeyEnd, ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "e":
		p.pos = len(p.text)
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "b":
		p.pos = p.wordLeft()
	case ev.Key == api.KeyRune && mods == api.ModAlt && ev.Text == "f":
		p.pos = p.wordRight()
	case ev.Key == api.KeyBackspace && mods&(api.ModCtrl|api.ModAlt) != 0,
		ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "w":
		p.deleteRange(p.wordLeft(), p.pos)
	case ev.Key == api.KeyBackspace:
		p.deleteRange(p.pos-1, p.pos)
	case ev.Key == api.KeyDelete:
		p.deleteRange(p.pos, p.pos+1)
	case ev.Key == api.KeyTab && (p.complete || p.completer != nil):
		// Completion works on the whole text, so it only runs at the end.
		if p.pos != len(p.text) {
			break
		}
		complete := app.Complete
		if p.completer != nil {
			complete = p.completer
		}
		done, names := complete(string(p.text))
		p.text = []rune(done)
		p.pos = len(p.text)
		p.hint = ""
		if len(names) > 1 {
			p.hint = strings.Join(names, "  ")
		}
	case ev.Key == api.KeyRune && plain:
		p.insert(ev.Text)
	case ev.Key == api.KeyRune && mods == api.ModCtrl && ev.Text == "u":
		p.text, p.pos, p.hint = nil, 0, ""
	}
	return false
}

// insert adds s at the cursor, dropping control characters, and moves the
// cursor after it. Paste goes through here too.
func (p *prompt) insert(s string) {
	if p.confirm {
		return
	}
	p.clampPos()
	var add []rune
	for _, r := range s {
		if !unicode.IsControl(r) {
			add = append(add, r)
		}
	}
	if len(add) > 0 {
		tail := append([]rune(nil), p.text[p.pos:]...)
		p.text = append(append(p.text[:p.pos], add...), tail...)
		p.pos += len(add)
	}
	p.hint = ""
}

// draw renders the prompt on row y and returns the cursor column. A long text
// scrolls horizontally so that the cursor stays on screen.
func (p *prompt) draw(s api.Screen, w, y int) int {
	p.clampPos()
	for x := 0; x < w; x++ {
		s.SetCell(x, y, " ", api.StyleDim)
	}
	head := " " + p.label + " "
	x := putString(s, 0, y, head, w, api.StyleDim)
	return p.drawText(s, x, y, w, api.StyleDefault)
}

// drawText draws the text from column x on row y, clipped to column maxW, and
// returns the cursor column. A long text scrolls so the cursor stays visible.
// (The find bar draws its two fields with this too.)
func (p *prompt) drawText(s api.Screen, x, y, maxW int, style api.Style) int {
	// Pick the first rune to show: the widest run ending before the cursor
	// that fits, leaving one column free for the cursor itself.
	room := maxW - x - 1
	start, used := p.pos, 0
	for start > 0 {
		rw := displaywidth.String(string(p.text[start-1]))
		if used+rw > room {
			break
		}
		used += rw
		start--
	}
	putString(s, x, y, string(p.text[start:]), maxW, style)
	cur := x + used
	if p.hint != "" && p.pos == len(p.text) && cur+3 < maxW {
		putString(s, cur+2, y, p.hint, maxW, api.StyleDim)
	}
	return cur
}
