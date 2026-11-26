package palette

import (
	"strconv"
	"unicode"

	"github.com/clipperhouse/displaywidth"

	"github.com/tilleti/pad/internal/term/api"
)

const (
	maxBoxWidth = 80
	prompt      = "› "
	footerGo    = "Type > for commands"
	footerCmd   = "Enter runs · Esc closes"
	noMatches   = "No matches"
)

// cluster is a base rune plus any zero-width runes that follow it.
type cluster struct {
	s       string
	w       int
	matched bool
}

// clusters splits s for drawing. positions are rune indexes to mark matched.
func clusters(s string, positions []int) []cluster {
	hit := make(map[int]bool, len(positions))
	for _, p := range positions {
		hit[p] = true
	}
	var out []cluster
	for i, r := range []rune(s) {
		w := displaywidth.Rune(r)
		if w == 0 && len(out) > 0 {
			out[len(out)-1].s += string(r)
			out[len(out)-1].matched = out[len(out)-1].matched || hit[i]
			continue
		}
		if unicode.IsControl(r) {
			r, w = ' ', 1
		}
		out = append(out, cluster{s: string(r), w: w, matched: hit[i]})
	}
	return out
}

// Draw renders the palette over whatever is on s and places the cursor in
// the query line. It does not call Clear or Show.
//
// api.Style has no bold, so matched characters are shown by dimming the rest
// of the title (in unselected rows, once a query is typed); the selected row
// is Reverse throughout and shows no per-character highlight.
func (p *Palette) Draw(s api.Screen) {
	w, h := s.Size()
	if w < 6 || h < 5 {
		return
	}
	bw := min(maxBoxWidth, w-4)
	if bw < 6 {
		bw = w
	}
	x0 := (w - bw) / 2
	y0 := 0
	if h >= 12 {
		y0 = 1
	}
	tx := x0 + 2 // text start (one space of padding inside the border)
	tw := bw - 4 // text width

	// Rows: border, query, separator, results..., footer, border.
	rows := min(maxRows, max(len(p.results), 1))
	rows = min(rows, max(h-y0-5, 1))
	p.page = rows
	if p.sel < p.top {
		p.top = p.sel
	}
	if p.sel >= p.top+rows {
		p.top = p.sel - rows + 1
	}
	bh := rows + 5
	p.boxX, p.boxY, p.boxW, p.boxH, p.rowsY = x0, y0, bw, bh, y0+3

	fill := func(y int, st api.Style) {
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, " ", st)
		}
		s.SetCell(x0, y, "│", api.StyleDefault)
		s.SetCell(x0+bw-1, y, "│", api.StyleDefault)
	}
	horiz := func(y int, l, r string) {
		s.SetCell(x0, y, l, api.StyleDefault)
		for x := x0 + 1; x < x0+bw-1; x++ {
			s.SetCell(x, y, "─", api.StyleDefault)
		}
		s.SetCell(x0+bw-1, y, r, api.StyleDefault)
	}

	horiz(y0, "┌", "┐")
	horiz(y0+2, "├", "┤")
	horiz(y0+bh-1, "└", "┘")

	// Query line: show the tail if it does not fit.
	qy := y0 + 1
	fill(qy, api.StyleDefault)
	pw := displaywidth.String(prompt)
	putClusters(s, tx, qy, clusters(prompt, nil), tw, api.StyleDefault)
	qc := clusters(p.query, nil)
	avail := tw - pw - 1 // keep a cell for the cursor
	for widthOf(qc) > avail && len(qc) > 0 {
		qc = qc[1:]
	}
	putClusters(s, tx+pw, qy, qc, avail, api.StyleDefault)
	s.ShowCursor(min(tx+pw+widthOf(qc), x0+bw-2), qy)

	// Results.
	mt := p.matchText()
	if len(p.results) == 0 {
		for i := 0; i < rows; i++ {
			fill(y0+3+i, api.StyleDefault)
		}
		putClusters(s, tx, y0+3, clusters(noMatches, nil), tw, api.StyleDim)
	}
	for i := 0; i < rows && p.top+i < len(p.results); i++ {
		it := p.results[p.top+i]
		y := y0 + 3 + i
		selected := p.top+i == p.sel
		base := api.StyleDefault
		if selected {
			base = api.StyleReverse
		}
		fill(y, base)

		var pos []int
		if mt != "" {
			_, pos, _ = Match(mt, it.Title)
		}
		hw := displaywidth.String(it.Hint)
		titleW := tw
		if hw > 0 && hw+2 < tw-4 {
			titleW = tw - hw - 2
		} else {
			hw = 0 // no room for the hint
		}
		cx := tx
		for _, c := range truncate(clusters(it.Title, pos), titleW) {
			st := base
			if !selected && mt != "" && !c.matched {
				st = api.StyleDim
			}
			s.SetCell(cx, y, c.s, st)
			cx += c.w
		}
		if hw > 0 {
			hst := api.StyleDim
			if selected {
				hst = api.StyleReverse // Dim cannot combine with Reverse
			}
			putClusters(s, tx+tw-hw, y, clusters(it.Hint, nil), hw, hst)
		}
	}

	// Footer.
	fy := y0 + 3 + rows
	fill(fy, api.StyleDefault)
	foot := footerGo
	if p.CommandMode() {
		foot = footerCmd
	}
	if len(p.results) > rows {
		foot += "  " + strconv.Itoa(p.sel+1) + "/" + strconv.Itoa(len(p.results))
	}
	putClusters(s, tx, fy, truncate(clusters(foot, nil), tw), tw, api.StyleDim)
}

func widthOf(cs []cluster) int {
	t := 0
	for _, c := range cs {
		t += c.w
	}
	return t
}

// truncate shortens cs to at most limit cells, ending in "…" if it cut.
func truncate(cs []cluster, limit int) []cluster {
	if widthOf(cs) <= limit {
		return cs
	}
	if limit < 1 {
		return nil
	}
	var out []cluster
	used := 0
	for _, c := range cs {
		if used+c.w > limit-1 {
			break
		}
		out = append(out, c)
		used += c.w
	}
	return append(out, cluster{s: "…", w: 1})
}

func putClusters(s api.Screen, x, y int, cs []cluster, limit int, st api.Style) {
	used := 0
	for _, c := range cs {
		if used+c.w > limit {
			break
		}
		s.SetCell(x+used, y, c.s, st)
		used += c.w
	}
}
