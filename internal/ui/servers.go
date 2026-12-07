package ui

import (
	"fmt"
	"os"
	"strings"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// LSP: Show Servers, LSP: Restart Servers and LSP: Toggle for This Tab (P4-11).
//
// The overlay is the one place to answer "why is there no completion?": one
// row per language with the command found (or "not found" and the install
// hint for this OS), whether it runs and for which roots, and its last error.
// It draws over the text area like the restore overlay; Up/Down/PgUp/PgDn
// move, Enter opens the selected language's log file in a tab, Esc closes.
// Below the list the selected row is spelled out in full (the row itself is
// cut to the width).
//
// Choices (recorded in docs/assumptions-and-open-questions.md): the list is a
// snapshot taken when the overlay opens (it does not refresh while open); the
// log opens as an ordinary file tab, not a locked one.

type serversView struct {
	a        *App
	rows     []app.LSPServerInfo
	sel, top int
	listY    int // first list row, in text-rect coordinates, of the last draw
	page     int
	click    lastClick
	clickRow int
}

// openServers is LSP: Show Servers.
func (a *App) openServers() {
	if !a.WS.LSPStarted() {
		a.WS.Status = "Language servers start after the first screen is drawn; try again"
		return
	}
	a.closeFind(true)
	a.sv = &serversView{a: a, rows: a.WS.LSPServers(), clickRow: -1}
}

func (sv *serversView) close() {
	if sv.a.sv == sv {
		sv.a.sv = nil
	}
}

func (sv *serversView) move(n int) {
	sv.sel = max(0, min(sv.sel+n, len(sv.rows)-1))
}

// openLog opens the selected language's log file.
func (sv *serversView) openLog() {
	if sv.sel < 0 || sv.sel >= len(sv.rows) {
		return
	}
	r := sv.rows[sv.sel]
	a := sv.a
	if _, err := os.Stat(r.LogPath); err != nil {
		a.WS.Status = "No log yet for " + r.Name + ": its server has not run in this pool"
		return
	}
	sv.close()
	if _, err := a.WS.OpenFile(r.LogPath); err != nil {
		a.WS.Status = "Cannot open the log: " + err.Error()
	}
}

// serversKey handles one key while the overlay is open.
func (a *App) serversKey(ev api.KeyEvent) Action {
	sv := a.sv
	switch ev.Key {
	case api.KeyEsc:
		sv.close()
	case api.KeyEnter:
		sv.openLog()
	case api.KeyUp:
		sv.move(-1)
	case api.KeyDown:
		sv.move(1)
	case api.KeyPgUp:
		sv.move(-max(sv.page, 1))
	case api.KeyPgDn:
		sv.move(max(sv.page, 1))
	case api.KeyHome:
		sv.sel = 0
	case api.KeyEnd:
		sv.sel = len(sv.rows) - 1
	default:
		if id, ok := keyIndex[chordOf(ev)]; ok && fsForwards(id) {
			sv.close() // the palette (or quit) takes over
			return runEditorCommand(a.active(), id)
		}
	}
	return ActionNone
}

// serversMouse: a click selects a row, a second click opens its log, the
// wheel moves the selection.
func (a *App) serversMouse(ev api.MouseEvent) Action {
	sv := a.sv
	ev.X -= a.focusRect().x
	ev.Y -= a.focusRect().y
	switch {
	case ev.Button == api.MouseWheelUp:
		sv.move(-wheelStep)
	case ev.Button == api.MouseWheelDown:
		sv.move(wheelStep)
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		i := sv.top + ev.Y - sv.listY
		if ev.Y < sv.listY || ev.Y >= sv.listY+sv.page || i >= len(sv.rows) {
			sv.click.ok = false
			return ActionNone
		}
		now := a.WS.Clock().Now()
		double := sv.click.ok && sv.clickRow == i && now.Sub(sv.click.at) <= doubleClick
		sv.sel = i
		sv.click = lastClick{at: now, ok: !double}
		sv.clickRow = i
		if double {
			sv.openLog()
		}
	}
	return ActionNone
}

// state is the row's one-word state and the mark drawn before it.
func serverState(r app.LSPServerInfo) (mark, word string) {
	switch {
	case !r.Enabled:
		return "–", "off"
	case r.Stopped:
		return "✖", "stopped"
	case r.Starting:
		return "…", "starting"
	case len(r.Roots) > 0:
		return "●", "running"
	case r.Found:
		return "○", "ready"
	}
	return "–", "not found"
}

// serverLine is the one-line summary of a row.
func serverLine(r app.LSPServerInfo) string {
	mark, word := serverState(r)
	var detail string
	switch {
	case !r.Enabled:
		detail = "switched off in settings.toml"
	case r.Stopped:
		detail = "crashed too often; LSP: Restart Servers tries again"
	case r.Found:
		detail = strings.Join(r.Command, " ")
		if n := len(r.Roots); n > 0 {
			detail += fmt.Sprintf("   (%d root", n)
			if n > 1 {
				detail += "s"
			}
			detail += ")"
		}
	default:
		detail = r.Hint
	}
	if r.LastError != "" && r.Enabled && !r.Stopped {
		detail += "   error: " + r.LastError
	}
	return fmt.Sprintf(" %s %-24s %-10s %s", mark, fit(r.Name, 24, false), word, detail)
}

// serverDetail is the selected row spelled out, one string per line.
func serverDetail(r app.LSPServerInfo) []string {
	var out []string
	out = append(out, r.Name+": "+map[bool]string{true: "enabled", false: "off in settings.toml"}[r.Enabled])
	if r.Found {
		out = append(out, "Command: "+strings.Join(r.Command, " "))
	} else {
		out = append(out, "Not found on PATH. Install: "+r.Hint)
	}
	if len(r.Roots) == 0 {
		out = append(out, "Running: no")
	} else {
		out = append(out, "Running for: "+strings.Join(r.Roots, ", "))
	}
	if r.ByExtension {
		out = append(out, "Files: "+strings.Join(r.Extensions, " "))
	} else {
		out = append(out, "Started for spelling and grammar, not by file extension")
	}
	if r.LastError != "" {
		out = append(out, "Last error: "+r.LastError)
	}
	out = append(out, "Log: "+r.LogPath)
	return out
}

// svDraw draws the overlay over the text area (s is a view of that rect).
func (a *App) svDraw(s api.Screen, w, h int) {
	sv := a.sv
	top, bottom := 0, h-1
	avail := bottom - top - 2
	if sv == nil || avail < 3 || w < 20 {
		return
	}
	for y := top; y < bottom; y++ {
		for x := 0; x < w; x++ {
			s.SetCell(x, y, " ", api.StyleDefault)
		}
	}
	for x := 0; x < w; x++ {
		s.SetCell(x, top, " ", api.StyleDim)
	}
	putString(s, 0, top, fit(" Language servers   Enter opens the log, Esc closes", w, false), w, api.StyleDim)

	detailH := min(7, max(avail/3, 0))
	listH := avail - 1 - detailH
	if listH < 1 {
		listH, detailH = avail, 0
	}
	sv.listY, sv.page = top+1, listH
	sv.sel = max(0, min(sv.sel, len(sv.rows)-1))
	if sv.sel < sv.top {
		sv.top = sv.sel
	}
	if sv.sel >= sv.top+listH {
		sv.top = sv.sel - listH + 1
	}
	if len(sv.rows) == 0 {
		putString(s, 0, sv.listY, " No languages", w, api.StyleDim)
	}
	for i := 0; i < listH && sv.top+i < len(sv.rows); i++ {
		y := sv.listY + i
		st := api.StyleDefault
		if sv.top+i == sv.sel {
			st = api.StyleReverse
			for x := 0; x < w; x++ {
				s.SetCell(x, y, " ", st)
			}
		}
		putString(s, 0, y, fit(serverLine(sv.rows[sv.top+i]), w, false), w, st)
	}
	if detailH == 0 || len(sv.rows) == 0 {
		return
	}
	sepY := sv.listY + listH
	for x := 0; x < w; x++ {
		s.SetCell(x, sepY, "─", api.StyleDim)
	}
	for i, l := range serverDetail(sv.rows[sv.sel]) {
		if i >= detailH {
			break
		}
		putString(s, 0, sepY+1+i, fit(" "+l, w, false), w, api.StyleDim)
	}
}

// --- commands ---

func (a *App) restartServers() { a.WS.LSPRestart() }

// toggleServer is LSP: Toggle for This Tab.
func (a *App) toggleServer() {
	d := a.WS.ActiveDoc()
	if a.WS.LSPToggle(d) {
		a.WS.Status = "Language servers on for this tab"
	} else {
		a.WS.Status = "Language servers off for this tab until it is closed (run this again to turn them on)"
	}
}

func lspCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"lsp.servers", "LSP: Show Servers", on((*App).openServers)},
		{"lsp.restart", "LSP: Restart Servers", on((*App).restartServers)},
		{"lsp.toggle", "LSP: Toggle for This Tab", on((*App).toggleServer)},
	}
}
