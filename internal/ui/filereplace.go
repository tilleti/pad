package ui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clipperhouse/displaywidth"
	"github.com/clipperhouse/uax29/v2/graphemes"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/term/api"
)

// Replace across files (P2-6), on top of the search overlay. The overlay goes
// through these modes:
//
//	fsResults  the result list (the search overlay as before)
//	fsAsk      "Replace with:" line editor; Enter shows the preview
//	fsPreview  every changed line as "- before" / "+ after", each with a
//	           checkbox, all ticked; Space toggles, Enter applies, Esc cancels
//	           (nothing has been written until Enter)
//	fsApplying files are written one at a time (app.Workspace.ApplyReplace);
//	           Esc stops after the current file
//	fsSummary  what was changed, skipped and failed; Esc returns to the
//	           results, which are marked stale
//
// All the planning and writing is in internal/app; this file only shows it.

type fsMode int

const (
	fsResults fsMode = iota
	fsAsk
	fsPreview
	fsApplying
	fsSummary
)

// pvRow is one selectable row of the preview: a file header (item < 0) or one
// changed line (drawn as two screen rows).
type pvRow struct{ file, item int }

// replaceState is the part of the overlay that belongs to replace.
type replaceState struct {
	mode fsMode
	rq   *prompt // the replacement field
	repl string  // the last replacement typed, offered again next time

	plan     *app.ReplacePlan
	pv       []pvRow
	sel, top int  // selected preview row and first visible one
	pinned   bool // scrolled by hand: do not pull the view back to the selection

	done, total int // apply progress, in files
	cancel      context.CancelFunc
	sum         app.ReplaceSummary
	sumTop      int
}

// replaceInResults is Search: Replace in Results…: it brings the overlay back
// if it was closed and asks for the replacement.
func (a *App) replaceInResults() {
	fs := a.fsrch
	if fs == nil {
		fs = a.fsLast
		if fs == nil {
			a.WS.Status = "No search results to replace in"
			return
		}
		a.closeFind(true)
		fs.focusList = len(fs.rows) > 0
		a.fsrch = fs
	}
	fs.beginReplace()
}

// beginReplace asks for the replacement text for the current results.
func (fs *fileSearch) beginReplace() {
	a := fs.a
	switch {
	case fs.rp.mode != fsResults:
		return
	case fs.running:
		a.WS.Status = "Wait for the search to finish"
		return
	case fs.stale:
		a.WS.Status = "The results are from before the replace: search again first"
		return
	case !fs.ran || fs.err != nil || len(fs.files) == 0:
		a.WS.Status = "No search results to replace in"
		return
	}
	fs.rp.rq = newPrompt("Replace with:", fs.rp.repl, false, nil)
	fs.rp.mode = fsAsk
}

// makePreview plans the replacement from the results and shows it.
func (fs *fileSearch) makePreview() {
	m, err := search.Compile(fs.queryRun, fs.optsRun)
	if err != nil {
		fs.a.WS.Status = errText(err)
		return
	}
	fs.rp.repl = string(fs.rp.rq.text)
	plan := app.PlanReplaceFiles(m, fs.files, fs.rp.repl)
	if len(plan.Files) == 0 {
		fs.a.WS.Status = "Nothing would change"
		return
	}
	rp := &fs.rp
	rp.plan, rp.pv = plan, nil
	for fi := range plan.Files {
		rp.pv = append(rp.pv, pvRow{fi, -1})
		for ii := range plan.Files[fi].Items {
			rp.pv = append(rp.pv, pvRow{fi, ii})
		}
	}
	rp.sel, rp.top, rp.pinned = 0, 0, false
	rp.mode = fsPreview
}

// startApply writes the ticked changes.
func (fs *fileSearch) startApply() {
	rp := &fs.rp
	if m, _ := rp.plan.Totals(); m == 0 {
		return
	}
	_, rp.total = rp.plan.Totals()
	rp.done = 0
	rp.mode = fsApplying
	ctx, cancel := context.WithCancel(context.Background())
	rp.cancel = cancel
	fs.a.WS.ApplyReplace(ctx, rp.plan,
		func(done, total int) { rp.done, rp.total = done, total },
		func(sum app.ReplaceSummary) {
			cancel()
			rp.cancel = nil
			rp.sum, rp.sumTop = sum, 0
			rp.mode = fsSummary
			fs.stale = true
			fs.a.WS.Status = sum.Text()
		})
}

// --- keys ---

// fsModeKey handles a key in any mode other than the result list.
func (a *App) fsModeKey(ev api.KeyEvent) Action {
	fs := a.fsrch
	rp := &fs.rp
	mods := ev.Mods
	if id, ok := keyIndex[chordOf(ev)]; ok && fsForwards(id) {
		fs.close() // the palette (or quit) takes over; quit also stops an apply
		return runEditorCommand(a.active(), id)
	}
	switch rp.mode {
	case fsAsk:
		switch {
		case ev.Key == api.KeyEsc:
			rp.mode = fsResults
		case ev.Key == api.KeyEnter && mods == 0:
			fs.makePreview()
		case ev.Key == api.KeyTab:
		default:
			rp.rq.handleKey(ev)
		}
	case fsPreview:
		switch {
		case ev.Key == api.KeyEsc:
			rp.mode = fsResults // nothing was written
		case ev.Key == api.KeyEnter && mods == 0:
			fs.startApply()
		case ev.Key == api.KeyRune && ev.Text == " " && mods == 0:
			fs.toggle(rp.sel)
		case ev.Key == api.KeyDown && mods == 0:
			fs.pvMove(1)
		case ev.Key == api.KeyUp && mods == 0:
			fs.pvMove(-1)
		case ev.Key == api.KeyPgDn && mods == 0:
			fs.pvMove(max(fs.page/2, 1))
		case ev.Key == api.KeyPgUp && mods == 0:
			fs.pvMove(-max(fs.page/2, 1))
		case ev.Key == api.KeyHome && mods == 0:
			fs.pvMove(-len(rp.pv))
		case ev.Key == api.KeyEnd && mods == 0:
			fs.pvMove(len(rp.pv))
		}
	case fsApplying:
		if ev.Key == api.KeyEsc && rp.cancel != nil {
			rp.cancel() // stops after the current file
		}
	case fsSummary:
		switch {
		case ev.Key == api.KeyEsc || ev.Key == api.KeyEnter && mods == 0:
			rp.mode = fsResults
			fs.focusList = false // Enter in the query field searches again
		case ev.Key == api.KeyDown && mods == 0:
			rp.sumTop = min(rp.sumTop+1, max(len(rp.sum.Results)-1, 0))
		case ev.Key == api.KeyUp && mods == 0:
			rp.sumTop = max(rp.sumTop-1, 0)
		case ev.Key == api.KeyPgDn && mods == 0:
			rp.sumTop = min(rp.sumTop+max(fs.page, 1), max(len(rp.sum.Results)-1, 0))
		case ev.Key == api.KeyPgUp && mods == 0:
			rp.sumTop = max(rp.sumTop-max(fs.page, 1), 0)
		}
	}
	return ActionNone
}

// paste inserts pasted text into the replacement field (newlines dropped).
func (fs *fileSearch) pasteReplace(text string) {
	if fs.rp.mode == fsAsk {
		fs.rp.rq.insert(strings.NewReplacer("\r", "", "\n", "").Replace(text))
	}
}

// pvMove moves the preview selection by n rows.
func (fs *fileSearch) pvMove(n int) {
	rp := &fs.rp
	rp.sel = max(0, min(rp.sel+n, len(rp.pv)-1))
	rp.pinned = false
}

// toggle flips the checkbox of preview row i: a line, or a whole file when i
// is a header.
func (fs *fileSearch) toggle(i int) {
	rp := &fs.rp
	if i < 0 || i >= len(rp.pv) {
		return
	}
	r := rp.pv[i]
	f := &rp.plan.Files[r.file]
	if r.item < 0 {
		f.ToggleAll()
	} else {
		f.Items[r.item].Ticked = !f.Items[r.item].Ticked
	}
}

// --- mouse ---

func (a *App) fsModeMouse(ev api.MouseEvent) Action {
	fs := a.fsrch
	rp := &fs.rp
	switch {
	case ev.Button == api.MouseWheelUp || ev.Button == api.MouseWheelDown:
		d := wheelStep
		if ev.Button == api.MouseWheelUp {
			d = -wheelStep
		}
		switch rp.mode {
		case fsPreview:
			rp.top = max(0, min(rp.top+d, len(rp.pv)-1))
			rp.pinned = true
		case fsSummary:
			rp.sumTop = max(0, min(rp.sumTop+d, max(len(rp.sum.Results)-1, 0)))
		}
	case ev.Button == api.MouseLeft && ev.Kind == api.MousePress:
		for _, h := range fs.hits {
			if ev.Y == h.y && ev.X >= h.x0 && ev.X < h.x1 {
				h.act()
				return ActionNone
			}
		}
	}
	return ActionNone
}

// --- drawing ---

// drawBar fills row y with the dim bar style and writes text at x.
func drawBar(s api.Screen, w, y int, text string) int {
	for x := 0; x < w; x++ {
		s.SetCell(x, y, " ", api.StyleDim)
	}
	return putString(s, 0, y, fit(text, w, false), w, api.StyleDim)
}

// drawMode draws the overlay in every mode except the result list.
func (fs *fileSearch) drawMode(s api.Screen, w, top, bottom int) {
	rp := &fs.rp
	switch rp.mode {
	case fsAsk:
		for x := 0; x < w; x++ {
			s.SetCell(x, top, " ", api.StyleDim)
		}
		label := " " + rp.rq.label + " "
		if fs.optsRun.Regex {
			label = " Replace with ($1, ${name}): "
		}
		x0 := putString(s, 0, top, label, w, api.StyleDim)
		cx := rp.rq.drawText(s, x0, top, w, api.StyleDefault)
		s.ShowCursor(cx, top)
		n := 0
		for _, f := range fs.files {
			n += len(f.Hits)
		}
		drawBar(s, w, top+1, fmt.Sprintf(" %d %s of %q in %d %s: Enter shows a preview, Esc goes back",
			n, plural(n, "match", "matches"), fs.queryRun, len(fs.files), plural(len(fs.files), "file", "files")))
		fs.drawList(s, w, top, bottom)
	case fsPreview:
		s.HideCursor()
		fs.drawPreview(s, w, top, bottom)
	case fsApplying:
		s.HideCursor()
		drawBar(s, w, top, fmt.Sprintf(" Replacing… %d of %d files — Esc stops after the current file", rp.done, rp.total))
		drawBar(s, w, top+1, "")
	case fsSummary:
		s.HideCursor()
		fs.drawSummary(s, w, top, bottom)
	}
}

// checkbox is "[x]", "[ ]" or "[-]" (some ticked).
func checkbox(ticked, total int) string {
	switch {
	case ticked == 0:
		return "[ ]"
	case ticked == total:
		return "[x]"
	}
	return "[-]"
}

// pvHeight is how many screen rows preview row r takes.
func (fs *fileSearch) pvHeight(r pvRow) int {
	if r.item < 0 {
		return 1
	}
	return 2
}

func (fs *fileSearch) drawPreview(s api.Screen, w, top, bottom int) {
	rp := &fs.rp
	matches, files := rp.plan.Totals()
	head := fmt.Sprintf(" Replace %d %s in %d %s — Enter apply, Esc cancel",
		matches, plural(matches, "match", "matches"), files, plural(files, "file", "files"))
	if matches == 0 {
		head = " Nothing ticked — Space ticks, Esc cancel"
	}
	drawBar(s, w, top, head)
	drawBar(s, w, top+1, fmt.Sprintf(" %q → %q   Space ticks, Up/Down move", fs.queryRun, rp.repl))

	listY := top + 2
	fs.listY, fs.page = listY, bottom-listY
	rp.sel = max(0, min(rp.sel, len(rp.pv)-1))
	rp.top = max(0, min(rp.top, len(rp.pv)-1))
	if !rp.pinned {
		if rp.sel < rp.top {
			rp.top = rp.sel
		}
		for rp.top < rp.sel {
			h := 0
			for i := rp.top; i <= rp.sel; i++ {
				h += fs.pvHeight(rp.pv[i])
			}
			if h <= fs.page {
				break
			}
			rp.top++
		}
	}
	gw := 3
	for _, f := range rp.plan.Files {
		for _, it := range f.Items {
			gw = max(gw, len(strconv.Itoa(it.Line+1)))
		}
	}
	y := listY
	for i := rp.top; i < len(rp.pv) && y < bottom; i++ {
		r := rp.pv[i]
		f := &rp.plan.Files[r.file]
		sel := i == rp.sel
		row := i
		toggle := func() { rp.sel, rp.pinned = row, false; fs.toggle(row) }
		if r.item < 0 {
			if sel {
				for x := 0; x < w; x++ {
					s.SetCell(x, y, " ", api.StyleReverse)
				}
			}
			ticked, m := f.Counts()
			total := 0
			for _, it := range f.Items {
				total += len(it.Edits)
			}
			st := api.StyleTabActive
			if sel {
				st = api.StyleReverse
			}
			cb := checkbox(ticked, len(f.Items))
			putString(s, 1, y, cb, w, st)
			count := fmt.Sprintf("%d %s", total, plural(total, "match", "matches"))
			if m != total {
				count = fmt.Sprintf("%d of %d matches", m, total)
			}
			putString(s, 5, y, fit(f.Name()+"  ("+count+")", w-6, false), w, st)
			fs.hits = append(fs.hits, fsHit{1, 4, y, toggle})
			fs.hits = append(fs.hits, fsHit{5, w, y, func() { rp.sel, rp.pinned = row, false }})
			y++
			continue
		}
		it := &f.Items[r.item]
		base, hl := api.StyleDefault, api.StyleMatch
		if sel {
			base, hl = api.StyleReverse, api.StyleMatchCurrent
			for k := 0; k < 2 && y+k < bottom; k++ {
				for x := 0; x < w; x++ {
					s.SetCell(x, y+k, " ", base)
				}
			}
		}
		dim := api.StyleDim
		if sel {
			dim = api.StyleReverse
		}
		cb := "[ ]"
		if it.Ticked {
			cb = "[x]"
		}
		room := w - (3 + 1 + gw + 1 + 2) - 2
		from, lead := 0, len(it.Before)-len(strings.TrimLeft(it.Before, " \t"))
		if len(it.BeforeSpans) > 0 {
			from = previewFrom(it.Before, it.BeforeSpans[0], room)
		}
		for k, line := range []struct {
			mark  string
			text  string
			spans []app.Span
		}{{"- ", it.Before, it.BeforeSpans}, {"+ ", it.After, it.AfterSpans}} {
			if y+k >= bottom {
				break
			}
			putString(s, 2, y+k, cb, w, base)
			x := 6
			if k == 0 {
				x += putString(s, x, y+k, fmt.Sprintf("%*d ", gw, it.Line+1), w, dim)
			} else {
				x += gw + 1
			}
			x += putString(s, x, y+k, line.mark, w, base)
			drawSpanText(s, x, y+k, w, line.text, from, it.Cut || from > lead, line.spans, base, hl)
			fs.hits = append(fs.hits, fsHit{2, 5, y + k, toggle})
			fs.hits = append(fs.hits, fsHit{5, w, y + k, func() { rp.sel, rp.pinned = row, false }})
		}
		y += 2
	}
	if len(rp.pv) > 0 {
		pos := fmt.Sprintf(" %d/%d ", rp.sel+1, len(rp.pv))
		putString(s, w-displaywidth.String(pos), bottom-1, pos, w, api.StyleDim)
	}
}

// previewFrom picks the byte offset where a preview line starts to show:
// after its indentation, moved right if the first changed span would not
// fit in room cells (about 10 cells of context are kept before it).
func previewFrom(text string, sp app.Span, room int) int {
	lead := len(text) - len(strings.TrimLeft(text, " \t"))
	from := min(lead, sp.Start)
	if sp.End > len(text) || sp.Start > sp.End || room < 8 {
		return from
	}
	if displaywidth.String(text[from:sp.End]) > room-1 {
		from = sp.Start
		for ctx := 0; from > lead && ctx < 10; {
			_, n := utf8.DecodeLastRuneInString(text[:from])
			ctx += displaywidth.String(text[from-n : from])
			from -= n
		}
	}
	return from
}

// drawSpanText draws text from byte offset from, with the spans highlighted.
// Control characters show as one space. cut puts "…" in front.
func drawSpanText(s api.Screen, x, y, w int, text string, from int, cut bool, spans []app.Span, base, hl api.Style) {
	text = strings.Map(func(r rune) rune {
		if r < ' ' || r == 0x7f {
			return ' '
		}
		return r
	}, text)
	from = min(from, len(text))
	if cut {
		x += putString(s, x, y, "…", w, base)
	}
	it := graphemes.FromString(text[from:])
	off := from
	for it.Next() {
		g := it.Value()
		cw := displaywidth.String(g)
		if x+cw > w-1 {
			break
		}
		st := base
		for _, sp := range spans {
			if off >= sp.Start && off < sp.End {
				st = hl
				break
			}
		}
		if cw > 0 {
			s.SetCell(x, y, g, st)
		}
		x += cw
		off += len(g)
	}
}

func (fs *fileSearch) drawSummary(s api.Screen, w, top, bottom int) {
	rp := &fs.rp
	drawBar(s, w, top, " "+rp.sum.Text())
	drawBar(s, w, top+1, " Esc closes the summary; the results are then out of date")
	listY := top + 2
	fs.listY, fs.page = listY, bottom-listY
	rp.sumTop = max(0, min(rp.sumTop, max(len(rp.sum.Results)-1, 0)))
	for i := 0; i < fs.page && rp.sumTop+i < len(rp.sum.Results); i++ {
		r := rp.sum.Results[rp.sumTop+i]
		var tag string
		switch r.Status {
		case app.ReplaceChanged:
			tag = fmt.Sprintf("changed  %d %s", r.Count, plural(r.Count, "replacement", "replacements"))
			if r.InTab {
				tag += " (open tab, not saved to a real file until Ctrl+S)"
			}
		case app.ReplaceSkipped:
			tag = "skipped  " + r.Detail
		case app.ReplaceFailed:
			tag = "FAILED   " + r.Detail
		case app.ReplaceNotRun:
			tag = "not processed (stopped)"
		}
		line := fit(r.Name+"  —  "+tag, w-2, false)
		putString(s, 1, listY+i, line, w, api.StyleDefault)
	}
}
