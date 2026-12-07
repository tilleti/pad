package ui

import (
	"errors"
	"os"
	"sort"
	"strings"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
	"github.com/tilleti/pad/internal/ui/palette"
)

// App is the tabbed editor: a tab bar on top, the active document's Editor
// below, and a one-line prompt that replaces the status line when open. The
// documents themselves, and their saving, live in app.Workspace.
type App struct {
	// AfterFirstDraw, if set, runs once after the first frame is on screen
	// (the language servers start then, so startup is never delayed by them).
	AfterFirstDraw func()

	WS *app.Workspace

	panes  *paneTree // the split panes; one leaf until the first split (panes.go)
	curEd  *Editor   // the Editor whose cursor the shared buffer holds (see syncPanes)
	prompt *prompt
	find   findState        // the find bar and its remembered options (find.go)
	pal    *palette.Palette // non-nil while the palette is open
	menu   *menu            // non-nil while the ≡ menu is open (menu.go)
	scrW   int              // screen size at the last Draw (0 before the first)
	scrH   int
	pick   *picker // non-nil while the Ctrl+O folder picker is open
	clip   Clipboard
	cwd    string        // folder Save As and Open start from
	recent []string      // command IDs last run from the palette, newest first
	any    *anywhere     // go-anywhere results (anywhere.go)
	fsrch  *fileSearch   // the search-in-files overlay while open (filesearch.go)
	rv     *restoreView  // the Restore Previous Version overlay while open (restore.go)
	sv     *serversView  // the LSP: Show Servers overlay while open (servers.go)
	pv     *problemsView // the Problems: Show overlay while open (problems.go)
	fsLast *fileSearch   // the last search, for Search: Show Last Results

	hov    *hoverView   // the hover box while open (hover.go)
	dp     *defPicker   // the Go to Definition list while open (definition.go)
	spk    *spellPicker // the Spelling: Suggestions list while open (spell.go)
	spkReq int          // number of the newest suggestions request
	hovReq int          // number of the newest hover request; older answers are dropped
	defReq int          // the same for definition requests
	cmp    *cmpState    // the completion popup while open (completion.go)
	cmpq   cmpQueue     // completion requests: scheduled, in flight

	poolName string // non-default pool's folder name, "" for the default (poolmark.go)
	title    string // the window title last sent to the screen (poolmark.go)

	// Mouse state (mouse.go). tabHits and menuX0 are the tab bar's layout as
	// of the last Draw; menuX0 is 0 when the ≡ button is not drawn.
	tabHits      []tabHit
	menuX0       int  // screen column of the ≡ button (0 when not drawn); the same as menuBtn.x
	menuBtn      rect // the ≡ button's cells (zero size when not drawn)
	lay          layout
	sideTabs     sideState             // scroll position of the side tab list (tabside.go)
	layoutHook   func(w, h int) layout // tests only: replaces computeLayout
	click        lastClick
	mouseApplied bool // whether the screen's mouse reporting is on (it starts off)

	// RevealFolder shows a folder in the OS file manager (a field so tests
	// do not open Finder).
	RevealFolder func(dir string)
}

// NewApp returns an App over ws.
func NewApp(ws *app.Workspace) *App {
	cwd, _ := os.Getwd()
	a := &App{WS: ws, sideTabs: sideState{active: -1}, cwd: cwd, clip: newInternalClipboard(), RevealFolder: openFolder}
	a.panes = a.treeFromLayout(ws.RestoredPaneLayout())
	ws.SetListingChanged(a.listingChanged)
	return a
}

// SetClipboard replaces the clipboard (the entry point injects the real one).
func (a *App) SetClipboard(c Clipboard) { a.clip = c }

// HandleEvent processes one terminal event and reports whether to quit.
func (a *App) HandleEvent(ev api.Event) Action {
	act := ActionNone
	typed := false // a character was typed into the text (completion may start)
	switch ev := ev.(type) {
	case api.KeyEvent:
		a.WS.Status = ""
		if a.hov != nil && a.hoverKey(ev) {
			break // scrolled or closed the hover box
		}
		if a.menu != nil {
			act = a.menuKey(ev)
		} else if a.pal != nil {
			act = a.paletteKey(ev)
		} else if a.pick != nil {
			a.pickerKey(ev)
		} else if a.prompt != nil {
			// The submit callback may open a follow-up prompt (a confirm),
			// which must stay open: only close the prompt that got the key.
			p := a.prompt
			if p.handleKey(ev) && a.prompt == p {
				a.prompt = nil
			}
		} else if a.dp != nil {
			act = a.defPickKey(ev)
		} else if a.spk != nil {
			act = a.spkKey(ev)
		} else if a.sv != nil {
			act = a.serversKey(ev)
		} else if a.pv != nil {
			act = a.problemsKey(ev)
		} else if a.rv != nil {
			act = a.restoreKey(ev)
		} else if a.fsrch != nil {
			act = a.fsKey(ev)
		} else if a.find.bar != nil {
			act = a.findKey(ev)
		} else if a.cmp != nil && a.cmpKey(ev) {
			// the completion popup used the key
		} else {
			e := a.active()
			act = e.HandleKey(ev)
			typed = isTyped(ev)
		}
	case api.MouseEvent:
		act = a.handleMouse(ev)
	case api.PasteEvent:
		if a.menu != nil {
			// The menu takes no text.
		} else if a.pal != nil {
			a.pal.HandlePaste(ev.Text)
		} else if a.pick != nil {
			a.pick.handlePaste(ev.Text)
		} else if a.prompt != nil {
			a.prompt.insert(strings.NewReplacer("\r", "", "\n", "").Replace(ev.Text))
		} else if a.sv != nil || a.pv != nil || a.dp != nil || a.spk != nil {
			// The list takes no text.
		} else if a.rv != nil {
			a.restorePaste(ev.Text)
		} else if a.fsrch != nil {
			a.fsrch.paste(ev.Text)
		} else if a.find.bar != nil {
			a.find.bar.paste(ev.Text)
		} else {
			a.active().HandlePaste(ev.Text)
		}
	case api.FocusEvent:
		if !ev.Focused {
			a.WS.FocusLost()
		} else {
			a.refreshListings()
			a.WS.CheckExternal() // files may have changed while we were away
			a.WS.ReloadSettings(false)
			a.WS.SpellReloadDictionary(false)
		}
	case api.ResizeEvent:
		// Draw reads the size from the screen.
	}
	a.Tick()
	a.syncPanes()
	a.findSync()
	a.cmpAfter(typed)
	return act
}

// RunCommand runs a command by ID against the active tab (the palette's entry
// point).
func (a *App) RunCommand(id string) Action {
	e := a.active()
	act := e.RunCommand(id)
	a.WS.Tick()
	a.syncPanes()
	return act
}

// syncViews copies each tab's scroll position to its Doc so the session
// records it. The focused pane's view wins when several panes show a tab.
func (a *App) syncViews() {
	t := a.panes
	put := func(p *pane) {
		for d, e := range p.eds {
			d.ScrollY, d.ScrollX = e.scrollY, e.scrollX
		}
	}
	for _, p := range t.leaves() {
		if p != t.focus {
			put(p)
		}
	}
	put(t.focus)
}

// headerRows is the height of the tab bar: the tabs, then a rule that opens
// under the active tab (D-45).
const headerRows = 2

// Draw renders the whole screen. The caller flushes with s.Show.
func (a *App) Draw(s api.Screen) {
	w, h := s.Size()
	s.Clear()
	a.scrW, a.scrH = w, h
	a.setTitle(s)
	if w <= 0 || h <= headerRows {
		return
	}
	a.lay = a.computeLayout(w, h)
	if a.sideActive() {
		a.drawSideTabs(s, a.lay.tabs)
	} else {
		a.drawTabs(s, a.lay.tabs)
	}
	a.drawPanes(s)
	a.syncViews()
	// The find bar and the search overlay belong to the focused pane: they
	// draw in its rect's own coordinates.
	fr := a.focusRect()
	ts := view(s, fr)
	a.findDraw(ts, fr.w, fr.h)
	a.fsDraw(ts, fr.w, fr.h)
	a.rvDraw(ts, fr.w, fr.h)
	a.svDraw(ts, fr.w, fr.h)
	a.pvDraw(ts, fr.w, fr.h)
	a.dpDraw(ts, fr.w, fr.h)
	a.spkDraw(ts, fr.w, fr.h)
	a.cmpDraw(ts, fr)
	a.hoverDraw(s)
	if a.menu != nil {
		a.drawMenu(s)
	} else if a.pal != nil {
		a.pal.Draw(s)
	} else if a.pick != nil {
		a.pick.draw(s)
	} else if a.prompt != nil {
		ps, pw := s, w
		if a.sideActive() {
			// Keep the side list whole: the prompt replaces the status line
			// of the text area only.
			ps, pw = view(s, a.lay.text), a.lay.text.w
		}
		x := a.prompt.draw(ps, pw, h-1)
		ps.ShowCursor(x, h-1)
	}
}

// wrapByDefault reports whether d wraps unless toggled (D-46): prose
// extensions do. It is checked on every draw, so Set Language and Save As
// change it too.
func wrapByDefault(d *app.Doc) bool {
	if d.Kind == app.Scratch {
		return WrapByDefault(d.Ext)
	}
	return wrapByDefaultPath(d.Path)
}

// notice is the status-line text for d: lasting flags, then the last message
// (only in the focused pane's status line).
func (a *App) notice(d *app.Doc, focused bool) string {
	var parts []string
	if d.ReadOnly() {
		parts = append(parts, "[read-only]")
	}
	if d.Missing() {
		parts = append(parts, "[deleted on disk]")
	}
	if d.ChangedOnDisk() && !d.Missing() {
		parts = append(parts, "[changed on disk]")
	}
	if d.Kind == app.File && !a.WS.AutosaveFiles() {
		parts = append(parts, "[autosave off]") // Ctrl+S saves (P3-2)
	}
	if f := problemFlag(a.WS.Problems(d)); f != "" {
		parts = append(parts, f) // ✖2 ⚠5 (P4-12)
	}
	if focused && a.poolName != "" {
		parts = append(parts, "["+a.poolName+"]") // pool indicator (P3-12)
	}
	if focused && a.WS.Status != "" {
		parts = append(parts, a.WS.Status)
	}
	return strings.Join(parts, " ")
}

const maxTabCells = 28

// drawTabs renders the tab bar into r (its first row holds the tabs, the second
// the rule), scrolled so the active tab
// shows. Inactive tabs are grey blocks; the active tab is drawn as an open
// box whose bottom joins the text area:
//
//	  alpha │ beta │ gamma
//	────────┘      └────────
func (a *App) drawTabs(s api.Screen, r rect) {
	s = view(s, r) // draw in the bar's own coordinates
	w := r.w
	// The rightmost cells hold the ≡ button (D-62) when there is room; tabs
	// use the rest.
	full := w
	a.tabHits, a.menuX0, a.menuBtn = a.tabHits[:0], 0, rect{}
	if w >= 12 {
		w -= menuWidth
		a.menuX0, a.menuBtn = r.x+w, rect{r.x + w, r.y, menuWidth, 1}
		s.SetCell(w, 0, " ", api.StyleTab)
		s.SetCell(w+1, 0, "≡", api.StyleTab)
		s.SetCell(w+2, 0, " ", api.StyleTab)
	}
	docs := a.WS.Docs()
	active := a.WS.Active()
	labels := make([]string, len(docs))
	widths := make([]int, len(docs))
	for i, d := range docs {
		l := " "
		if d.Pinned {
			l += "▪ " // a pinned scratch (D-61); labels show in the status bar
		}
		l += d.Title()
		if d.Unsaved() {
			l += " •"
		}
		l += " "
		labels[i] = l
		widths[i] = min(displaywidth.String(l), maxTabCells) + 1 // +1: gap or edge
	}
	widths[active]++ // the active tab has an edge on both sides
	// Drop tabs from the left until the active one fits.
	start := 0
	for start < active {
		total := 0
		for i := start; i <= active; i++ {
			total += widths[i]
		}
		if total <= w-1 {
			break
		}
		start++
	}
	openFrom, openTo := -1, -1 // columns of the active tab's edges
	x := 1                     // a leading rule cell, so the active tab's corner always has a line to join
	for i := start; i < len(docs) && x < w; i++ {
		if i == active {
			openFrom = x
			x += putString(s, x, 0, "│", w, api.StyleDim)
			x += putString(s, x, 0, labels[i], min(w, x+maxTabCells), api.StyleTabActive)
			openTo = x
			x += putString(s, x, 0, "│", w, api.StyleDim)
			a.tabHits = append(a.tabHits, tabHit{r.x + openFrom, r.x + x, r.y, i})
			continue
		}
		if i > start && i != active+1 {
			x++ // gap between grey blocks
		}
		x0 := x
		x += putString(s, x, 0, labels[i], min(w, x+maxTabCells), api.StyleTab)
		a.tabHits = append(a.tabHits, tabHit{r.x + x0, r.x + x, r.y, i})
	}
	for x := 0; x < full; x++ {
		switch {
		case x == openFrom:
			s.SetCell(x, 1, "┘", api.StyleDim)
		case x == openTo:
			s.SetCell(x, 1, "└", api.StyleDim)
		case x > openFrom && x < openTo:
			// open under the active tab
		default:
			s.SetCell(x, 1, "─", api.StyleDim)
		}
	}
}

// --- palette ---

// listCommands is Commands, reached through a variable to break the
// initialization cycle registry -> appCommands -> openPalette -> registry.
var listCommands func() []Command

func init() { listCommands = Commands }

// maxRecent is how many recently run commands the palette lists first.
const maxRecent = 5

// paletteCommands lists the commands for the palette: the recently run ones
// first (newest first), then the rest by title, so categories group together
// ("Edit: …", "File: …"). Commands whose key every supported terminal sends
// are Quiet: hidden from the full list, found by typing (D-48).
func (a *App) paletteCommands() []palette.Item {
	cmds := listCommands()
	byID := make(map[string]Command, len(cmds))
	for _, c := range cmds {
		byID[c.ID] = c
	}
	item := func(c Command) palette.Item {
		return palette.Item{ID: c.ID, Title: c.Title, Hint: KeyHint(c.ID), Quiet: quietCommand(c.ID)}
	}
	var items []palette.Item
	seen := map[string]bool{}
	for _, id := range a.recent {
		if c, ok := byID[id]; ok {
			it := item(c)
			it.Quiet = false // you ran it from here: keep it in reach
			items = append(items, it)
			seen[id] = true
		}
	}
	rest := make([]palette.Item, 0, len(cmds))
	for _, c := range cmds {
		if !seen[c.ID] {
			rest = append(rest, item(c))
		}
	}
	sort.SliceStable(rest, func(i, j int) bool { return rest[i].Title < rest[j].Title })
	return append(items, rest...)
}

// quietCommand reports whether a command is left out of the palette's full
// list: plain cursor moves, the typing keys, and Go to Tab N (go-anywhere
// lists the tabs). Selection commands stay, since Terminal.app cannot send
// some Shift keys (D-32).
func quietCommand(id string) bool {
	switch {
	case strings.HasPrefix(id, "cursor."), strings.HasPrefix(id, "tab.goto-"):
		return true
	}
	switch id {
	case "edit.backspace", "edit.delete", "edit.newline", "edit.tab", "palette.commands":
		return true
	}
	return false
}

// noteRecent records a command run from the palette, newest first.
func (a *App) noteRecent(id string) {
	out := []string{id}
	for _, r := range a.recent {
		if r != id && len(out) < maxRecent {
			out = append(out, r)
		}
	}
	a.recent = out
}

// openPalette shows the palette over the editor, starting with query ("" for
// go-anywhere, ">" for commands).
func (a *App) openPalette(query string) {
	p := palette.New(a.paletteCommands())
	a.openAnywhere(p)
	p.Reset(query)
	a.pal = p
}

// paletteKey feeds a key to the open palette and acts on its result. The
// palette closes before a command runs, so a command may open another overlay.
func (a *App) paletteKey(ev api.KeyEvent) Action {
	return a.paletteResult(a.pal.HandleKey(ev))
}

// paletteResult acts on what the palette asked for (from a key or a click).
func (a *App) paletteResult(r palette.Result) Action {
	switch r.Kind {
	case palette.Close:
		a.pal = nil
	case palette.Run:
		a.pal = nil
		if r.Command {
			a.noteRecent(r.ID)
			return a.RunCommand(r.ID)
		}
		a.chooseAnywhere(r.ID)
	}
	return ActionNone
}

// --- prompts ---

func (a *App) promptSaveAs() {
	d := a.WS.ActiveDoc()
	first := ""
	if d.Kind == app.Scratch {
		first = d.Title()
		if first == "(empty)" {
			first = ""
		}
	}
	var def string
	if d.Kind == app.File {
		def = d.Path
	} else {
		def = app.SuggestPath(a.cwd, first, d.Ext)
	}
	a.prompt = newPrompt("Save as:", def, true, func(path string) {
		a.finishSaveAs(d, a.WS.SaveAs(d, path), path)
	})
}

// finishSaveAs reports the outcome of a Save As. An existing destination
// opens an overwrite question instead; answering y overwrites, but only if
// the file is still the one that was asked about.
func (a *App) finishSaveAs(d *app.Doc, err error, path string) {
	var exists *app.DestExistsError
	switch {
	case err == nil:
	case errors.As(err, &exists):
		a.prompt = newConfirm(exists.Path+" exists. Overwrite? (y/N)", func() {
			if err := a.WS.SaveAsOverwrite(d, path, exists.Stamp); err != nil {
				a.WS.Status = "Cannot save as: " + err.Error()
			}
		})
	default:
		a.WS.Status = "Cannot save as: " + err.Error()
	}
}

// saveActive is File: Save. A scratch whose file was deleted on disk asks
// first; the status line shows it as [deleted on disk].
func (a *App) saveActive() {
	d := a.WS.ActiveDoc()
	if d.Kind == app.Scratch && d.Missing() {
		a.prompt = newConfirm("Deleted on disk. Save it again? (y/N)", func() { a.WS.Save(d) })
		return
	}
	a.WS.Save(d)
}

// deleteActiveFile is File: Delete…: it asks, then deletes the real file.
func (a *App) deleteActiveFile() {
	d := a.WS.ActiveDoc()
	path, ok := a.WS.PrepareDeleteFile(d)
	if !ok {
		return
	}
	a.prompt = newConfirm("Delete "+path+"? (y/N)", func() { a.WS.DeleteFile(d) })
}

func (a *App) promptSetLanguage() {
	d := a.WS.ActiveDoc()
	if d.Kind != app.Scratch {
		a.WS.SetLanguage(d, "") // reports the file-tab message
		return
	}
	a.prompt = newPrompt("Language (extension):", strings.TrimPrefix(d.Ext, "."), false, func(ext string) {
		a.WS.SetLanguage(d, ext)
	})
}

// promptSetLabel is Scratch: Set Label…: prefilled with the current label,
// Tab completes from the pool's labels, empty removes the label, and an
// invalid name is refused with a message.
func (a *App) promptSetLabel() {
	d := a.WS.ActiveDoc()
	if d.Kind != app.Scratch {
		a.WS.SetLabel(d, "") // reports the file-tab message
		return
	}
	labels, _ := a.WS.Pool().Labels()
	p := newPrompt("Label (empty = none):", d.Label, false, func(label string) {
		a.WS.SetLabel(d, label)
	})
	p.allowEmpty = true
	p.completer = func(text string) (string, []string) { return app.CompleteWord(text, labels) }
	a.prompt = p
}

// toggleFileAutosave is File: Toggle Autosave for Files (P3-2).
func (a *App) toggleFileAutosave() {
	on := !a.WS.AutosaveFiles()
	if err := a.WS.SetAutosaveFiles(on); err != nil {
		a.WS.Status = "Could not save the autosave setting: " + err.Error()
		return
	}
	if on {
		a.WS.Status = "Autosave for files on"
	} else {
		a.WS.Status = "Autosave for files off: Ctrl+S saves; unsaved changes keep recovery copies"
	}
}

// openSettingsFile is Settings: Open Settings File (P4-1).
func (a *App) openSettingsFile() {
	if _, err := a.WS.OpenSettingsFile(); err != nil {
		a.WS.Status = "Cannot open the settings file: " + err.Error()
	}
}

func (a *App) revealPool() {
	root := a.WS.Pool().Root()
	a.WS.Status = "Pool: " + root
	if a.RevealFolder != nil {
		a.RevealFolder(root)
	}
}

// --- commands ---

func appCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	cmds := append(append(paneCommands(), tabCommands()...), []Command{
		{"palette.go", "Palette: Go to Anywhere", on(func(a *App) { a.openPalette("") })},
		{"palette.commands", "Palette: Show All Commands", on(func(a *App) { a.openPalette(">") })},
		{"menu.open", "Menu: Open", on((*App).openMenu)},
		{"view.mouse", "View: Toggle Mouse", on((*App).toggleMouse)},
		{"tab.new", "Tab: New Scratch", on(func(a *App) { a.WS.NewScratch() })},
		{"tab.close", "Tab: Close", on(func(a *App) { a.WS.CloseTab(a.WS.ActiveDoc()) })},
		{"tab.next", "Tab: Next", on(func(a *App) { a.WS.Next() })},
		{"tab.prev", "Tab: Previous", on(func(a *App) { a.WS.Prev() })},
		{"search.folder", "Search: Set Folder…", on((*App).promptSearchFolder)},
		{"project.label", "Project: Set Current Label…", on((*App).promptCurrentLabel)},
		{"file.open", "File: Open…", on((*App).openPicker)},
		{"file.save", "File: Save", on((*App).saveActive)},
		{"file.save-as", "File: Save As…", on((*App).promptSaveAs)},
		{"file.delete", "File: Delete…", on((*App).deleteActiveFile)},
		{"file.reload", "File: Reload from Disk", on(func(a *App) { a.WS.ReloadFromDisk(a.WS.ActiveDoc()) })},
		{"file.keep-mine", "File: Keep Mine as Conflict Copy", on(func(a *App) { a.WS.KeepMine(a.WS.ActiveDoc()) })},
		{"file.autosave", "File: Toggle Autosave for Files", on((*App).toggleFileAutosave)},
		{"scratch.delete", "Scratch: Delete (Move to Trash)", on(func(a *App) { a.WS.DeleteScratch(a.WS.ActiveDoc()) })},
		{"scratch.set-label", "Scratch: Set Label…", on((*App).promptSetLabel)},
		{"scratch.pin", "Scratch: Toggle Pin", on(func(a *App) { a.WS.TogglePin(a.WS.ActiveDoc()) })},
		{"scratch.set-language", "Scratch: Set Language…", on((*App).promptSetLanguage)},
		{"app.reveal-pool", "PAD: Reveal Pool Folder", on((*App).revealPool)},
		{"settings.open", "Settings: Open Settings File", on((*App).openSettingsFile)},
	}...)
	for n := 1; n <= 9; n++ {
		i := n - 1
		cmds = append(cmds, Command{
			"tab.goto-" + string(rune('0'+n)), "Tab: Go to Tab " + string(rune('0'+n)),
			on(func(a *App) { a.WS.Activate(i) }),
		})
	}
	return cmds
}
