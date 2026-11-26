package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

func runeKey(s string, mods api.Mods) api.KeyEvent {
	return api.KeyEvent{Key: api.KeyRune, Text: s, Mods: mods}
}

func plainRune(s string) api.KeyEvent { return runeKey(s, 0) }

func ctrlArrow(k api.Key) api.KeyEvent { return api.KeyEvent{Key: k, Mods: api.ModCtrl} }

// TestPromptLineEditing drives a prompt with key events and checks the text
// and the cursor (pos) after each sequence. start is the cursor position
// before the keys; -1 means the end of the text.
func TestPromptLineEditing(t *testing.T) {
	path := "/Users/me/notes.md" // indexes: "/"0 "Users"1-5 "/"6 "me"7-8 "/"9 "notes"10-14 "."15 "md"16-17, len 18
	left := api.KeyEvent{Key: api.KeyLeft}
	right := api.KeyEvent{Key: api.KeyRight}
	backspace := api.KeyEvent{Key: api.KeyBackspace}
	del := api.KeyEvent{Key: api.KeyDelete}
	home := api.KeyEvent{Key: api.KeyHome}
	end := api.KeyEvent{Key: api.KeyEnd}
	altBackspace := api.KeyEvent{Key: api.KeyBackspace, Mods: api.ModAlt}

	for _, tc := range []struct {
		name     string
		text     string
		start    int
		keys     []api.KeyEvent
		wantText string
		wantPos  int
	}{
		// Plain insert and cursor moves.
		{"type at end", "ab", -1, []api.KeyEvent{plainRune("c")}, "abc", 3},
		{"insert in middle", "ab", -1, []api.KeyEvent{left, plainRune("X")}, "aXb", 2},
		{"left stops at start", "ab", 0, []api.KeyEvent{left, left}, "ab", 0},
		{"right stops at end", "ab", -1, []api.KeyEvent{right}, "ab", 2},
		{"left then right", "abc", -1, []api.KeyEvent{left, left, right}, "abc", 2},
		{"home moves to start", "abc", -1, []api.KeyEvent{home}, "abc", 0},
		{"end moves to end", "abc", 0, []api.KeyEvent{end}, "abc", 3},
		{"ctrl+a moves to start", "abc", -1, []api.KeyEvent{ctrlKey("a")}, "abc", 0},
		{"ctrl+e moves to end", "abc", 0, []api.KeyEvent{ctrlKey("e")}, "abc", 3},
		{"ctrl+a then type", "bc", -1, []api.KeyEvent{ctrlKey("a"), plainRune("a")}, "abc", 1},

		// Backspace and Delete at the edges and in the middle.
		{"backspace at start does nothing", "ab", 0, []api.KeyEvent{backspace}, "ab", 0},
		{"backspace at end", "ab", -1, []api.KeyEvent{backspace}, "a", 1},
		{"backspace in middle", "abc", 2, []api.KeyEvent{backspace}, "ac", 1},
		{"delete at end does nothing", "ab", -1, []api.KeyEvent{del}, "ab", 2},
		{"delete at start", "ab", 0, []api.KeyEvent{del}, "b", 0},
		{"delete in middle", "abc", 1, []api.KeyEvent{del}, "ac", 1},

		// Word moves over a path: separators are skipped, path segments are words.
		{"ctrl+left over path", path, -1,
			[]api.KeyEvent{ctrlArrow(api.KeyLeft), ctrlArrow(api.KeyLeft), ctrlArrow(api.KeyLeft), ctrlArrow(api.KeyLeft), ctrlArrow(api.KeyLeft)},
			path, 0},
		{"ctrl+left first step", path, -1, []api.KeyEvent{ctrlArrow(api.KeyLeft)}, path, 16},
		{"ctrl+right over path", path, 0,
			[]api.KeyEvent{ctrlArrow(api.KeyRight), ctrlArrow(api.KeyRight), ctrlArrow(api.KeyRight), ctrlArrow(api.KeyRight)},
			path, 18},
		{"ctrl+right first step", path, 0, []api.KeyEvent{ctrlArrow(api.KeyRight)}, path, 6},
		{"alt+b over path", path, -1, []api.KeyEvent{runeKey("b", api.ModAlt)}, path, 16},
		{"alt+b repeated", path, -1,
			[]api.KeyEvent{runeKey("b", api.ModAlt), runeKey("b", api.ModAlt), runeKey("b", api.ModAlt)},
			path, 7},
		{"alt+f repeated", path, 0,
			[]api.KeyEvent{runeKey("f", api.ModAlt), runeKey("f", api.ModAlt), runeKey("f", api.ModAlt)},
			path, 15},

		// Word deletes.
		{"ctrl+w deletes segment", "/Users/me/", -1, []api.KeyEvent{ctrlKey("w")}, "/Users/", 7},
		{"ctrl+w deletes extension", "/Users/me/notes.md", -1, []api.KeyEvent{ctrlKey("w")}, "/Users/me/notes.", 16},
		{"ctrl+w in middle", "/Users/me/notes.md", 7, []api.KeyEvent{ctrlKey("w")}, "/me/notes.md", 1},
		{"ctrl+w at start does nothing", "abc", 0, []api.KeyEvent{ctrlKey("w")}, "abc", 0},
		{"alt+backspace deletes word", "/Users/me/", -1, []api.KeyEvent{altBackspace}, "/Users/", 7},
		{"ctrl+u clears all", "/Users/me", 3, []api.KeyEvent{ctrlKey("u")}, "", 0},
		{"ctrl+u then type", "abc", -1, []api.KeyEvent{ctrlKey("u"), plainRune("z")}, "z", 1},

		// Home and End keys still work after edits.
		{"home then delete", "abc", -1, []api.KeyEvent{home, del, end, backspace}, "b", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPrompt("Open:", tc.text, false, func(string) {})
			if tc.start >= 0 {
				p.pos = tc.start
			}
			for _, k := range tc.keys {
				if p.handleKey(k) {
					t.Fatalf("key %+v closed the prompt", k)
				}
			}
			if got := string(p.text); got != tc.wantText || p.pos != tc.wantPos {
				t.Errorf("text %q pos %d, want %q pos %d", got, p.pos, tc.wantText, tc.wantPos)
			}
		})
	}
}

func TestPromptNewPromptStartsAtEnd(t *testing.T) {
	p := newPrompt("Save as:", "héllo", false, func(string) {})
	if p.pos != 5 {
		t.Errorf("pos %d, want 5", p.pos)
	}
}

func TestPromptInsertPasteAtCursor(t *testing.T) {
	p := newPrompt("Open:", "ad", false, func(string) {})
	p.handleKey(api.KeyEvent{Key: api.KeyLeft})
	p.insert("bc\r\n")
	if string(p.text) != "abcd" || p.pos != 3 {
		t.Errorf("after paste: text %q pos %d", string(p.text), p.pos)
	}
}

func TestPromptEnterSubmitsWholeText(t *testing.T) {
	var got string
	p := newPrompt("Open:", "  a/b  ", false, func(s string) { got = s })
	p.handleKey(api.KeyEvent{Key: api.KeyHome})
	if !p.handleKey(api.KeyEvent{Key: api.KeyEnter}) || got != "a/b" {
		t.Errorf("submitted %q", got)
	}
}

func TestPromptTabCompletesOnlyAtEnd(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "notes-todo.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	typed := root + string(filepath.Separator) + "notes-t"
	tab := api.KeyEvent{Key: api.KeyTab}

	// At the end, Tab completes the name.
	p := newPrompt("Open:", typed, true, func(string) {})
	p.handleKey(tab)
	if !strings.HasSuffix(string(p.text), "notes-todo.txt") || p.pos != len(p.text) {
		t.Errorf("at end: text %q pos %d", string(p.text), p.pos)
	}

	// Not at the end, Tab does nothing.
	for _, moves := range [][]api.KeyEvent{
		{{Key: api.KeyHome}},
		{{Key: api.KeyLeft}},
	} {
		p := newPrompt("Open:", typed, true, func(string) {})
		for _, m := range moves {
			p.handleKey(m)
		}
		before, beforePos := string(p.text), p.pos
		p.handleKey(tab)
		if string(p.text) != before || p.pos != beforePos {
			t.Errorf("Tab off the end changed text to %q (pos %d)", string(p.text), p.pos)
		}
	}

	// Set Language has no completion: Tab is ignored everywhere.
	p = newPrompt("Language:", "go", false, func(string) {})
	p.handleKey(tab)
	if string(p.text) != "go" {
		t.Errorf("Tab changed a non-completing prompt: %q", string(p.text))
	}
}

func TestConfirmPromptIgnoresEditKeys(t *testing.T) {
	yes := 0
	p := newConfirm("Delete x? (y/N)", func() { yes++ })
	for _, k := range []api.KeyEvent{
		{Key: api.KeyLeft}, {Key: api.KeyHome}, {Key: api.KeyBackspace}, plainRune("x"),
		ctrlKey("a"), ctrlKey("w"), ctrlArrow(api.KeyLeft),
	} {
		if !p.handleKey(k) {
			t.Errorf("key %+v did not close the confirm prompt", k)
		}
	}
	if yes != 0 {
		t.Errorf("yes ran %d times for non-y keys", yes)
	}
	if !newConfirm("q", func() { yes++ }).handleKey(plainRune("y")) || yes != 1 {
		t.Errorf("y did not answer yes (count %d)", yes)
	}
}

// drawPrompt renders p on a one-row screen of width w and returns the row and
// the cursor column.
func drawPrompt(t *testing.T, p *prompt, w int) (string, int) {
	t.Helper()
	sc := api.NewFake(w, 1)
	cur := p.draw(sc, w, 0)
	return sc.Lines()[0], cur
}

func TestPromptDrawCursorColumn(t *testing.T) {
	// " Save as: " is 10 columns wide.
	for _, tc := range []struct {
		name    string
		text    string
		pos     int
		wantCur int
	}{
		{"ascii at end", "abc", 3, 13},
		{"ascii at start", "abc", 0, 10},
		{"ascii middle", "abc", 1, 11},
		{"wide at end", "日本", 2, 14},
		{"wide after first", "日本", 1, 12},
		{"wide at start", "日本", 0, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newPrompt("Save as:", tc.text, false, func(string) {})
			p.pos = tc.pos
			row, cur := drawPrompt(t, p, 40)
			if cur != tc.wantCur {
				t.Errorf("cursor column %d, want %d", cur, tc.wantCur)
			}
			if !strings.Contains(row, tc.text) {
				t.Errorf("row %q does not show %q", row, tc.text)
			}
		})
	}
}

func TestPromptDrawScrollsLongText(t *testing.T) {
	const w = 30
	long := strings.Repeat("a", 50) + "END"

	// At the end the cursor sits in the last column and the tail is shown.
	p := newPrompt("Open:", long, false, func(string) {})
	row, cur := drawPrompt(t, p, w)
	if cur != w-1 || !strings.HasSuffix(strings.TrimRight(row, " "), "END") {
		t.Errorf("at end: cursor %d row %q", cur, row)
	}

	// Walking the cursor through the whole text keeps it on screen, and the
	// row shows the text next to the cursor.
	for pos := 0; pos <= len(long); pos++ {
		p := newPrompt("Open:", long, false, func(string) {})
		p.pos = pos
		row, cur := drawPrompt(t, p, w)
		if cur < 0 || cur >= w {
			t.Fatalf("pos %d: cursor column %d outside 0..%d", pos, cur, w-1)
		}
		if pos == 0 && !strings.HasPrefix(row, " Open: aaa") {
			t.Errorf("pos 0: row %q", row)
		}
	}

	// A long text with wide characters scrolls too.
	wide := strings.Repeat("日", 30)
	p = newPrompt("Open:", wide, false, func(string) {})
	if _, cur := drawPrompt(t, p, w); cur < 0 || cur >= w {
		t.Errorf("wide at end: cursor column %d", cur)
	}
}

func TestPromptDrawHintOnlyAtEnd(t *testing.T) {
	p := newPrompt("Open:", "abc", false, func(string) {})
	p.hint = "one  two"
	row, _ := drawPrompt(t, p, 60)
	if !strings.Contains(row, "one  two") {
		t.Fatalf("hint not drawn at end: %q", row)
	}
	p.pos = 0
	row, _ = drawPrompt(t, p, 60)
	if strings.Contains(row, "one  two") {
		t.Errorf("hint drawn away from the end: %q", row)
	}
}
