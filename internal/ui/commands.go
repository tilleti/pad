package ui

import (
	"github.com/tilleti/pad/internal/buffer"
)

// Command is a named action. Every user-visible action is a Command
// (invariant 6): keys reach them through the keymap, and the command palette
// will list this registry.
type Command struct {
	ID    string // stable identifier, used by the keymap
	Title string // palette label
	Run   func(*Editor)
}

// Commands returns every registered command in palette order.
func Commands() []Command {
	out := make([]Command, len(registry))
	copy(out, registry)
	return out
}

// CommandByID looks a command up by its ID.
func CommandByID(id string) (Command, bool) {
	c, ok := byID[id]
	return c, ok
}

var (
	registry = buildRegistry()
	byID     = indexRegistry(registry)
)

func indexRegistry(cmds []Command) map[string]Command {
	m := make(map[string]Command, len(cmds))
	for _, c := range cmds {
		if _, dup := m[c.ID]; dup {
			panic("ui: duplicate command ID " + c.ID)
		}
		m[c.ID] = c
	}
	return m
}

// move describes a cursor movement; extend keeps the anchor (selecting).
type move struct {
	id, title string
	fn        func(e *Editor, c buffer.Cursor, extend bool) buffer.Cursor
}

// plain adapts a movement that takes only (cursor, extend).
func plain(f func(*buffer.Buffer, buffer.Cursor, bool) buffer.Cursor) func(*Editor, buffer.Cursor, bool) buffer.Cursor {
	return func(e *Editor, c buffer.Cursor, extend bool) buffer.Cursor { return f(e.Buf, c, extend) }
}

func buildRegistry() []Command {
	var cmds []Command

	// Each move yields two commands: "cursor.x" and "select.x" (extending).
	moves := []move{
		{"left", "Left", plain((*buffer.Buffer).Left)},
		{"right", "Right", plain((*buffer.Buffer).Right)},
		{"up", "Up", func(e *Editor, c buffer.Cursor, x bool) buffer.Cursor {
			if e.Wrap {
				return e.verticalWrapped(c, -1, x)
			}
			return e.Buf.Up(c, x)
		}},
		{"down", "Down", func(e *Editor, c buffer.Cursor, x bool) buffer.Cursor {
			if e.Wrap {
				return e.verticalWrapped(c, 1, x)
			}
			return e.Buf.Down(c, x)
		}},
		{"word-left", "Word Left", plain((*buffer.Buffer).WordLeft)},
		{"word-right", "Word Right", plain((*buffer.Buffer).WordRight)},
		{"home", "Smart Home", plain((*buffer.Buffer).Home)},
		{"line-end", "Line End", plain((*buffer.Buffer).LineEnd)},
		{"doc-start", "Document Start", plain((*buffer.Buffer).DocStart)},
		{"doc-end", "Document End", plain((*buffer.Buffer).DocEnd)},
		{"page-up", "Page Up", func(e *Editor, c buffer.Cursor, x bool) buffer.Cursor {
			if e.Wrap {
				return e.verticalWrapped(c, -e.pageSize(), x)
			}
			return e.Buf.PageUp(c, e.pageSize(), x)
		}},
		{"page-down", "Page Down", func(e *Editor, c buffer.Cursor, x bool) buffer.Cursor {
			if e.Wrap {
				return e.verticalWrapped(c, e.pageSize(), x)
			}
			return e.Buf.PageDown(c, e.pageSize(), x)
		}},
	}
	for _, m := range moves {
		m := m
		cmds = append(cmds,
			Command{"cursor." + m.id, "Cursor: " + m.title, func(e *Editor) {
				e.Buf.SetCursor(m.fn(e, e.Buf.Cursor(), false))
			}},
			Command{"select." + m.id, "Select: " + m.title, func(e *Editor) {
				e.Buf.SetCursor(m.fn(e, e.Buf.Cursor(), true))
			}},
		)
	}

	cmds = append(cmds,
		// Selection commands that have no key (palette-only, D-32).
		Command{"select.all", "Select: All", func(e *Editor) {
			e.Buf.SetCursor(e.Buf.SelectAll(e.Buf.Cursor()))
		}},
		Command{"select.line", "Select: Line", func(e *Editor) {
			e.Buf.SetCursor(e.Buf.SelectLine(e.Buf.Cursor()))
		}},
		Command{"select.to-line-start", "Select: To Line Start", func(e *Editor) {
			e.Buf.SetCursor(e.Buf.LineStart(e.Buf.Cursor(), true))
		}},
		Command{"select.to-line-end", "Select: To Line End", func(e *Editor) {
			e.Buf.SetCursor(e.Buf.LineEnd(e.Buf.Cursor(), true))
		}},

		Command{"edit.undo", "Edit: Undo", func(e *Editor) { e.Buf.Undo() }},
		Command{"edit.redo", "Edit: Redo", func(e *Editor) { e.Buf.Redo() }},
		Command{"edit.copy", "Edit: Copy", func(e *Editor) { e.copy() }},
		Command{"edit.cut", "Edit: Cut", func(e *Editor) { e.cut() }},
		Command{"edit.paste", "Edit: Paste", func(e *Editor) { e.paste() }},
		Command{"edit.backspace", "Edit: Backspace", func(e *Editor) { e.Buf.Backspace() }},
		Command{"edit.delete", "Edit: Delete", func(e *Editor) { e.Buf.DeleteForward() }},
		Command{"edit.newline", "Edit: Insert Newline", func(e *Editor) { e.Buf.Type("\n") }},
		Command{"edit.tab", "Edit: Insert Tab", func(e *Editor) { e.Buf.Type("\t") }},

		Command{"view.wrap", "View: Toggle Word Wrap", func(e *Editor) {
			e.Wrap, e.wrapToggled = !e.Wrap, true
		}},

		Command{"view.syntax", "View: Toggle Syntax Highlighting", func(e *Editor) { e.synOff = !e.synOff }},

		Command{"app.quit", "PAD: Quit", func(e *Editor) { e.quit = true }},
	)
	cmds = append(cmds, appCommands()...)
	cmds = append(cmds, findCommands()...)
	cmds = append(cmds, fileSearchCommands()...)
	cmds = append(cmds, restoreCommands()...)
	cmds = append(cmds, lspCommands()...)
	cmds = append(cmds, problemCommands()...)
	cmds = append(cmds, codeCommands()...)
	cmds = append(cmds, spellCommands()...)
	cmds = append(cmds, completionCommands()...)
	return cmds
}
