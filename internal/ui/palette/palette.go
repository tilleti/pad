// Package palette is the Ctrl+P overlay: a query box over a ranked list.
// It is a model plus a renderer and imports no terminal library; the editor
// feeds it key events and calls Draw on top of its own frame.
//
// Two modes (D-32): a query starting with ">" lists commands; anything else
// is "go anywhere". Phase 1 go-anywhere lists only the open tabs; Phase 2
// adds scratch and file results by registering more Providers.
package palette

import (
	"strings"

	"github.com/tilleti/pad/internal/term/api"
)

// Item is one row in the list.
type Item struct {
	ID    string // returned in Result when the item is run
	Title string // matched and shown
	Hint  string // right-aligned key binding text, "" for palette-only
	// Quiet items are left out of the full list (an empty query) to keep it
	// short, but still match when the user types: every action stays
	// reachable (invariant 6).
	Quiet bool
}

// Provider returns the go-anywhere items for a query, already filtered and
// ordered. It may use Filter for fuzzy matching.
type Provider func(query string) []Item

// ResultKind says what HandleKey wants the caller to do.
type ResultKind int

// Result kinds.
const (
	None  ResultKind = iota // nothing for the caller to do
	Close                   // dismiss the palette
	Run                     // run Result.ID, then dismiss
)

// Result is the outcome of one key press.
type Result struct {
	Kind    ResultKind
	ID      string // the selected item's ID when Kind == Run
	Command bool   // the item came from command mode (">")
}

const (
	maxRows     = 12
	commandMark = ">"
)

// Palette is the overlay state. The zero value is not usable; call New.
type Palette struct {
	commands  []Item
	tabs      []Item
	providers []Provider // go-anywhere providers, in display order

	query   string
	results []Item
	sel     int
	top     int // first visible result
	page    int // rows shown by the last Draw

	// Geometry of the last Draw, for mouse hit tests.
	boxX, boxY, boxW, boxH int
	rowsY                  int // screen row of the first result row
}

// New returns a palette listing commands in ">" mode.
func New(commands []Item) *Palette {
	p := &Palette{commands: commands, page: maxRows}
	p.providers = []Provider{func(q string) []Item { return Filter(p.tabs, q) }}
	p.refresh()
	return p
}

// SetTabs sets the open tabs shown in go-anywhere mode.
func (p *Palette) SetTabs(tabs []Item) {
	p.tabs = tabs
	p.refresh()
}

// AddProvider appends a go-anywhere result source (Phase 2: scratches, files).
func (p *Palette) AddProvider(f Provider) {
	p.providers = append(p.providers, f)
	p.refresh()
}

// SetProviders replaces every go-anywhere source, the built-in open-tabs list
// included, with fs. A caller that ranks tabs, scratches and files as one list
// (Phase 2) registers a single provider this way.
func (p *Palette) SetProviders(fs ...Provider) {
	p.providers = fs
	p.refresh()
}

// Update re-runs the current query after the data behind a provider changed
// (a background listing finished), keeping the selection where it was.
func (p *Palette) Update() {
	sel, top := p.sel, p.top
	p.refresh()
	if sel < len(p.results) {
		p.sel, p.top = sel, top
	}
}

// Reset sets the query ("" or ">" to open straight into commands) and
// selects the first result.
func (p *Palette) Reset(query string) {
	p.query = query
	p.refresh()
}

// Query returns the text in the input line.
func (p *Palette) Query() string { return p.query }

// CommandMode reports whether the query starts with ">".
func (p *Palette) CommandMode() bool { return strings.HasPrefix(p.query, commandMark) }

// Results returns the current list.
func (p *Palette) Results() []Item { return p.results }

// Selected returns the highlighted index.
func (p *Palette) Selected() int { return p.sel }

// matchText is the part of the query used for matching.
func (p *Palette) matchText() string {
	if p.CommandMode() {
		return strings.TrimLeft(p.query[len(commandMark):], " ")
	}
	return p.query
}

func (p *Palette) refresh() {
	q := p.matchText()
	if p.CommandMode() {
		p.results = Filter(p.commands, q)
		if q == "" {
			p.results = dropQuiet(p.results)
		}
	} else {
		p.results = nil
		for _, f := range p.providers {
			p.results = append(p.results, f(q)...)
		}
	}
	p.sel, p.top = 0, 0
}

// HandleKey applies one key press.
func (p *Palette) HandleKey(k api.KeyEvent) Result {
	switch k.Key {
	case api.KeyEsc:
		return Result{Kind: Close}
	case api.KeyEnter:
		if p.sel < len(p.results) {
			return Result{Kind: Run, ID: p.results[p.sel].ID, Command: p.CommandMode()}
		}
	case api.KeyUp:
		p.move(-1, true)
	case api.KeyDown:
		p.move(1, true)
	case api.KeyPgUp:
		p.move(-p.page, false)
	case api.KeyPgDn:
		p.move(p.page, false)
	case api.KeyBackspace:
		if r := []rune(p.query); len(r) > 0 {
			p.query = string(r[:len(r)-1])
			p.refresh()
		}
	case api.KeyRune:
		if k.Mods&(api.ModCtrl|api.ModAlt|api.ModMeta) == 0 && k.Text != "" {
			p.query += k.Text
			p.refresh()
		}
	}
	return Result{}
}

// HandlePaste appends the first line of text to the query.
func (p *Palette) HandlePaste(text string) {
	if i := strings.IndexAny(text, "\r\n"); i >= 0 {
		text = text[:i]
	}
	if text == "" {
		return
	}
	p.query += text
	p.refresh()
}

// move shifts the selection; wrap makes Up/Down cycle, paging clamps.
func (p *Palette) move(d int, wrap bool) {
	n := len(p.results)
	if n == 0 {
		return
	}
	s := p.sel + d
	switch {
	case wrap:
		s = ((s % n) + n) % n
	case s < 0:
		s = 0
	case s >= n:
		s = n - 1
	}
	p.sel = s
}

// dropQuiet returns items without the Quiet ones.
func dropQuiet(items []Item) []Item {
	out := items[:0]
	for _, it := range items {
		if !it.Quiet {
			out = append(out, it)
		}
	}
	return out
}

// HandleMouse applies a left click at screen cell (x, y), using the layout of
// the last Draw: a click on a result row selects it and runs it; a click
// outside the box closes the palette; a click elsewhere in the box (query
// line, footer, empty rows) does nothing.
func (p *Palette) HandleMouse(x, y int) Result {
	if x < p.boxX || x >= p.boxX+p.boxW || y < p.boxY || y >= p.boxY+p.boxH {
		return Result{Kind: Close}
	}
	i := p.top + y - p.rowsY
	if y >= p.rowsY && y-p.rowsY < p.page && i < len(p.results) {
		p.sel = i
		return Result{Kind: Run, ID: p.results[i].ID, Command: p.CommandMode()}
	}
	return Result{}
}

// HandleWheel moves the selection by d rows (the wheel), without wrapping.
func (p *Palette) HandleWheel(d int) { p.move(d, false) }
