package ui

import (
	"strings"
	"unicode"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// prompt is the one-line input shown at the bottom in place of the status
// line (Open, Save As). It edits at the end of the text only: type, Backspace,
// Tab to complete a path, Enter to accept, Esc to cancel.
type prompt struct {
	label    string
	text     []rune
	hint     string // candidate names after an ambiguous Tab
	complete bool   // Tab completes file names
	confirm  bool   // yes/no question: one key answers it
	submit   func(text string)
}

// newConfirm returns a yes/no prompt showing question (e.g. "Delete x? (y/N)").
// Only y or Y answers yes and runs yes; every other key, Esc and Enter
// included, answers no and closes it, so the default is always "no".
func newConfirm(question string, yes func()) *prompt {
	return &prompt{label: question, confirm: true, submit: func(string) { yes() }}
}

func newPrompt(label, text string, complete bool, submit func(string)) *prompt {
	return &prompt{label: label, text: []rune(text), complete: complete, submit: submit}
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
	switch {
	case ev.Key == api.KeyEsc:
		return true
	case ev.Key == api.KeyEnter:
		text := strings.TrimSpace(string(p.text))
		if text == "" {
			return true
		}
		p.submit(text)
		return true
	case ev.Key == api.KeyBackspace:
		if n := len(p.text); n > 0 {
			p.text = p.text[:n-1]
		}
		p.hint = ""
	case ev.Key == api.KeyTab && p.complete:
		done, names := app.Complete(string(p.text))
		p.text = []rune(done)
		p.hint = ""
		if len(names) > 1 {
			p.hint = strings.Join(names, "  ")
		}
	case ev.Key == api.KeyRune && ev.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0:
		p.insert(ev.Text)
	case ev.Key == api.KeyRune && ev.Mods == api.ModCtrl && ev.Text == "u":
		p.text, p.hint = nil, ""
	}
	return false
}

func (p *prompt) insert(s string) {
	if p.confirm {
		return
	}
	for _, r := range s {
		if !unicode.IsControl(r) {
			p.text = append(p.text, r)
		}
	}
	p.hint = ""
}

// draw renders the prompt on row y and returns the cursor column.
func (p *prompt) draw(s api.Screen, w, y int) int {
	for x := 0; x < w; x++ {
		s.SetCell(x, y, " ", api.StyleDim)
	}
	head := " " + p.label + " "
	x := putString(s, 0, y, head, w, api.StyleDim)
	body := string(p.text)
	// Show the end of a long path so the cursor stays visible.
	for displaywidth.String(body)+x+1 > w && len(body) > 0 {
		body = body[1:]
		for len(body) > 0 && body[0]&0xC0 == 0x80 { // do not split a UTF-8 sequence
			body = body[1:]
		}
	}
	bw := putString(s, x, y, body, w, api.StyleDefault)
	cur := x + bw
	if p.hint != "" && cur+3 < w {
		putString(s, cur+2, y, p.hint, w, api.StyleDim)
	}
	return cur
}
