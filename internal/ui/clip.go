package ui

import (
	"errors"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/clipboard"
)

// Clipboard is what the editor needs from internal/clipboard; tests inject a
// fake.
type Clipboard interface {
	Copy(text string) (notice string, err error)
	Paste() (string, error)
}

// newInternalClipboard returns a clipboard that never touches the system:
// copy and paste stay inside PAD. It is the default until the entry point
// injects the real one.
func newInternalClipboard() Clipboard {
	return clipboard.New(clipboard.Options{
		Env:      func(string) string { return "" },
		LookPath: func(string) (string, error) { return "", errors.New("disabled") },
		GOOS:     "linux",
	})
}

func (e *Editor) clipboard() Clipboard {
	if e.app != nil && e.app.clip != nil {
		return e.app.clip
	}
	if e.clip == nil {
		e.clip = newInternalClipboard()
	}
	return e.clip
}

// say shows a one-line message in the status bar.
func (e *Editor) say(msg string) {
	if e.app != nil {
		e.app.WS.Status = msg
	} else {
		e.Notice = msg
	}
}

// copyRange is what Copy and Cut act on: the selection, or with no selection
// the current line including its line break (a common editor choice).
func (e *Editor) copyRange() (from, to buffer.Pos) {
	if f, t, ok := e.Buf.Cursor().Selection(); ok {
		return f, t
	}
	c := e.Buf.SelectLine(e.Buf.Cursor())
	f, t, _ := c.Selection()
	return f, t
}

func (e *Editor) copy() (from, to buffer.Pos, ok bool) {
	from, to = e.copyRange()
	text := e.Buf.Text(from, to)
	if text == "" {
		return from, to, false
	}
	if notice, _ := e.clipboard().Copy(text); notice != "" {
		e.say(notice)
	}
	return from, to, true
}

func (e *Editor) cut() {
	from, to, ok := e.copy()
	if ok {
		e.Buf.Delete(from, to) // one undo step; a no-op when read-only
	}
}

func (e *Editor) paste() {
	text, err := e.clipboard().Paste()
	if err != nil {
		e.say("Cannot paste: " + err.Error())
		return
	}
	e.HandlePaste(text)
}
