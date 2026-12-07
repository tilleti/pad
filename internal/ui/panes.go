package ui

import (
	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// Split panes (P3-8). The panes form a binary tree: a leaf is a pane showing
// one document, an inner node splits its rectangle between two children.
// Tabs stay one global list in app.Workspace; the Workspace's "active" tab is
// the focused pane's document, and App.syncPanes keeps the two in step after
// every event, so every way of choosing a tab (click, Alt+1..9, the palette,
// opening a file) shows it in the focused pane without knowing about panes.

// Pane size limits for a split (P3-8): a pane counts its status line.
const (
	minPaneW = 20
	minPaneH = 5
)

type splitDir int

const (
	splitRight splitDir = iota // A on the left, B on the right, a divider column between
	splitDown                  // A on top, B below; the status line separates them
)

// pane is a tree node. A leaf (kids[0] == nil) shows doc through the editor
// eds[doc]; it keeps one Editor per document it has shown, so going back to a
// tab in this pane finds the scroll position and find state as it was.
type pane struct {
	parent *pane
	dir    splitDir
	kids   [2]*pane // both nil for a leaf

	doc  *app.Doc
	eds  map[*app.Doc]*Editor
	rect rect // screen cells at the last layout; includes the status line
}

func (p *pane) leaf() bool { return p.kids[0] == nil }

func newPane(d *app.Doc) *pane { return &pane{doc: d, eds: map[*app.Doc]*Editor{}} }

// weight is how many equal shares the subtree needs along direction d: a leaf
// one, a split in the same direction the sum, a split across it the larger
// child. Three panes side by side so get a third of the width each.
func (p *pane) weight(d splitDir) int {
	if p.leaf() {
		return 1
	}
	a, b := p.kids[0].weight(d), p.kids[1].weight(d)
	if p.dir == d {
		return a + b
	}
	return max(a, b)
}

// paneTree is the pane tree plus the focused pane. dividers are the rects of
// the one-cell vertical lines, as of the last place.
type paneTree struct {
	root, focus *pane
	dividers    []rect
}

func newPaneTree(d *app.Doc) *paneTree {
	p := newPane(d)
	return &paneTree{root: p, focus: p}
}

// leaves lists the panes in order: left to right, top to bottom.
func (t *paneTree) leaves() []*pane {
	var out []*pane
	var walk func(p *pane)
	walk = func(p *pane) {
		if p.leaf() {
			out = append(out, p)
			return
		}
		walk(p.kids[0])
		walk(p.kids[1])
	}
	walk(t.root)
	return out
}

func (t *paneTree) single() bool { return t.root.leaf() }

// place gives every pane its rectangle inside r and records the dividers.
// Sizes are shares by weight; when r is too small they shrink to nothing (a
// pane of zero size is skipped when drawing) rather than going negative.
func (t *paneTree) place(r rect) {
	t.dividers = t.dividers[:0]
	t.placeNode(t.root, r)
}

func (t *paneTree) placeNode(p *pane, r rect) {
	p.rect = r
	if p.leaf() {
		return
	}
	wa, wb := p.kids[0].weight(p.dir), p.kids[1].weight(p.dir)
	switch p.dir {
	case splitRight:
		span := max(r.w-1, 0) // one cell is the divider
		aw := span * wa / (wa + wb)
		t.placeNode(p.kids[0], rect{r.x, r.y, aw, r.h})
		t.placeNode(p.kids[1], rect{r.x + aw + 1, r.y, span - aw, r.h})
		if r.w >= 1 {
			t.dividers = append(t.dividers, rect{r.x + aw, r.y, 1, r.h})
		}
	case splitDown:
		ah := r.h * wa / (wa + wb)
		t.placeNode(p.kids[0], rect{r.x, r.y, r.w, ah})
		t.placeNode(p.kids[1], rect{r.x, r.y + ah, r.w, r.h - ah})
	}
}

// replace puts n where old hangs in the tree.
func (t *paneTree) replace(old, n *pane) {
	n.parent = old.parent
	switch par := old.parent; {
	case par == nil:
		t.root = n
	case par.kids[0] == old:
		par.kids[0] = n
	default:
		par.kids[1] = n
	}
}

// split divides leaf p; the new pane (returned) is the second child and shows
// the same document. Focus is not moved here.
func (t *paneTree) split(p *pane, dir splitDir) *pane {
	np := newPane(p.doc)
	n := &pane{dir: dir, kids: [2]*pane{p, np}}
	t.replace(p, n)
	p.parent, np.parent = n, n
	return np
}

// remove takes leaf p out; its sibling takes the parent's place. When p had
// focus, focus goes to the first pane of the sibling's subtree. It reports
// false for the last pane, which stays.
func (t *paneTree) remove(p *pane) bool {
	par := p.parent
	if par == nil {
		return false
	}
	sib := par.kids[0]
	if sib == p {
		sib = par.kids[1]
	}
	t.replace(par, sib)
	if t.focus == p {
		t.focus = firstLeaf(sib)
	}
	return true
}

func firstLeaf(p *pane) *pane {
	for !p.leaf() {
		p = p.kids[0]
	}
	return p
}

// step is the pane n places after the focused one (n = -1: before), wrapping.
func (t *paneTree) step(n int) *pane {
	ls := t.leaves()
	for i, l := range ls {
		if l == t.focus {
			return ls[((i+n)%len(ls)+len(ls))%len(ls)]
		}
	}
	return t.focus
}

// at is the pane whose rect holds screen cell (x, y), or nil.
func (t *paneTree) at(x, y int) *pane {
	for _, l := range t.leaves() {
		if l.rect.contains(x, y) {
			return l
		}
	}
	return nil
}

// tooSmall reports whether some pane is under the minimum size.
func (t *paneTree) tooSmall() bool {
	for _, l := range t.leaves() {
		if l.rect.w < minPaneW || l.rect.h < minPaneH {
			return true
		}
	}
	return false
}

// --- layout in the session ---

func (a *App) paneLayout(p *pane) *app.PaneLayout {
	if p.leaf() {
		l := &app.PaneLayout{Focus: p == a.panes.focus}
		if r, ok := app.TabRefOf(p.doc); ok {
			l.Tab = &r
		}
		return l
	}
	split := "right"
	if p.dir == splitDown {
		split = "down"
	}
	return &app.PaneLayout{Split: split, A: a.paneLayout(p.kids[0]), B: a.paneLayout(p.kids[1])}
}

// treeFromLayout rebuilds the tree from a saved layout. A tab that no longer
// exists shows the active tab. With no (or a broken) layout there is one pane.
func (a *App) treeFromLayout(l *app.PaneLayout) *paneTree {
	t := &paneTree{}
	var build func(l *app.PaneLayout, parent *pane) *pane
	build = func(l *app.PaneLayout, parent *pane) *pane {
		var p *pane
		if l != nil && (l.Split == "right" || l.Split == "down") && l.A != nil && l.B != nil {
			p = &pane{parent: parent, dir: splitRight}
			if l.Split == "down" {
				p.dir = splitDown
			}
			p.kids[0], p.kids[1] = build(l.A, p), build(l.B, p)
			return p
		}
		p = newPane(a.WS.ActiveDoc())
		p.parent = parent
		if l != nil {
			if l.Tab != nil {
				if d := a.WS.DocByRef(*l.Tab); d != nil {
					p.doc = d
				}
			}
			if l.Focus && t.focus == nil {
				t.focus = p
			}
		}
		return p
	}
	t.root = build(l, nil)
	if t.focus == nil {
		t.focus = firstLeaf(t.root)
	}
	return t
}

// --- the App's side ---

// paneEditor returns the focused-or-not pane p's Editor for document d,
// creating it on first use.
func (a *App) paneEditor(p *pane, d *app.Doc) *Editor {
	if e, ok := p.eds[d]; ok {
		return e
	}
	e := NewEditor(d.Buf)
	e.app = a
	e.scrollY, e.scrollX = d.ScrollY, d.ScrollX
	p.eds[d] = e
	return e
}

// editor returns the focused pane's Editor for d, creating it on first use.
func (a *App) editor(d *app.Doc) *Editor {
	a.syncPanes()
	return a.paneEditor(a.panes.focus, d)
}

func (a *App) active() *Editor {
	a.syncPanes()
	return a.paneEditor(a.panes.focus, a.panes.focus.doc)
}

// forEachEditor calls f for every Editor of every pane.
func (a *App) forEachEditor(f func(*Editor)) {
	for _, p := range a.panes.leaves() {
		for _, e := range p.eds {
			f(e)
		}
	}
}

// syncPanes brings the panes in line with the Workspace, which is the
// authority for tabs: the focused pane shows the active tab, and a pane whose
// tab was closed shows the active tab too. It also hands the buffer's cursor
// over when focus moves to another pane (see Editor.cur) and forgets Editors
// of closed tabs. It is cheap and safe to call at any time.
func (a *App) syncPanes() {
	t := a.panes
	live := map[*app.Doc]bool{}
	for _, d := range a.WS.Docs() {
		live[d] = true
	}
	act := a.WS.ActiveDoc()
	for _, p := range t.leaves() {
		if !live[p.doc] {
			p.doc = act
		}
		for d := range p.eds {
			if !live[d] {
				delete(p.eds, d)
			}
		}
	}
	t.focus.doc = act
	cur := a.paneEditor(t.focus, act)
	if cur != a.curEd {
		if a.curEd != nil {
			a.curEd.park()
		}
		if cur.curValid {
			cur.Buf.SetCursor(cur.cur)
		}
		a.curEd = cur
	}
	var shown []*app.Doc
	for _, p := range t.leaves() {
		shown = append(shown, p.doc)
	}
	a.WS.SetShownDocs(shown)
	a.WS.SetPaneLayout(a.currentLayout())
}

// currentLayout is the layout for the session: nil for a single pane.
func (a *App) currentLayout() *app.PaneLayout {
	if a.panes.single() {
		return nil
	}
	return a.paneLayout(a.panes.root)
}

// park remembers the buffer's cursor as this editor's own. Two panes showing
// one buffer share its text and undo, but each keeps its own cursor: the
// buffer holds the focused pane's, and a pane that loses focus parks it here.
func (e *Editor) park() {
	e.cur, e.curValid = e.Buf.Cursor(), true
}

// focusPane moves focus to pane p and makes its tab the active one.
func (a *App) focusPane(p *pane) {
	if p == nil || p == a.panes.focus {
		return
	}
	a.syncPanes()
	a.panes.focus = p
	for i, d := range a.WS.Docs() {
		if d == p.doc {
			a.WS.Activate(i)
		}
	}
	a.syncPanes()
}

// refreshPanes recomputes the rects from the screen size of the last Draw
// (before the first Draw there is nothing to measure, and it reports false).
func (a *App) refreshPanes() bool {
	if a.scrW <= 0 || a.scrH <= headerRows {
		return false
	}
	a.lay = a.computeLayout(a.scrW, a.scrH)
	a.panes.place(a.lay.text)
	return true
}

// splitPane is View: Split Right / Split Down.
func (a *App) splitPane(dir splitDir) {
	a.syncPanes()
	t := a.panes
	src := t.focus
	srcEd := a.paneEditor(src, src.doc)
	srcEd.park()
	np := t.split(src, dir)
	if a.refreshPanes() {
		if t.tooSmall() {
			t.remove(np)
			t.place(a.lay.text)
			a.WS.Status = "Not enough room to split"
			return
		}
	}
	// The new pane starts as a copy of the view it came from.
	e := NewEditor(src.doc.Buf)
	e.app = a
	e.scrollY, e.scrollSub, e.scrollX = srcEd.scrollY, srcEd.scrollSub, srcEd.scrollX
	e.Wrap, e.wrapToggled = srcEd.Wrap, srcEd.wrapToggled
	e.cur, e.curValid = srcEd.cur, true
	np.eds[np.doc] = e
	t.focus = np
	a.syncPanes()
}

// closePane is View: Close Pane. The buffer stays open as a tab.
func (a *App) closePane() {
	a.syncPanes()
	t := a.panes
	if !t.remove(t.focus) {
		a.WS.Status = "Only one pane"
		return
	}
	a.refreshPanes()
	for i, d := range a.WS.Docs() {
		if d == t.focus.doc {
			a.WS.Activate(i)
		}
	}
	a.syncPanes()
}

// focusStep is View: Focus Next/Previous Pane.
func (a *App) focusStep(n int) {
	a.syncPanes()
	a.focusPane(a.panes.step(n))
}

func paneCommands() []Command {
	on := func(f func(*App)) func(*Editor) {
		return func(e *Editor) {
			if e.app != nil {
				f(e.app)
			}
		}
	}
	return []Command{
		{"view.split-right", "View: Split Right", on(func(a *App) { a.splitPane(splitRight) })},
		{"view.split-down", "View: Split Down", on(func(a *App) { a.splitPane(splitDown) })},
		{"view.close-pane", "View: Close Pane", on((*App).closePane)},
		{"view.focus-next", "View: Focus Next Pane", on(func(a *App) { a.focusStep(1) })},
		{"view.focus-prev", "View: Focus Previous Pane", on(func(a *App) { a.focusStep(-1) })},
	}
}

// preparePane sets an editor up for a frame: the status line's text and look,
// wrap, and the per-editor hooks that need the editor's rect. Anything that
// must run once per visible editor before it draws (the find highlights, and
// later syntax highlighting) is called from here, so it works in every pane.
func (a *App) preparePane(p *pane, e *Editor) {
	d := p.doc
	focused := p == a.panes.focus
	e.Title = d.Title()
	e.Tag = ""
	if d.Kind == app.Scratch && d.Label != "" {
		e.Tag = "#" + d.Label
	}
	e.NoDirty = d.Kind == app.Scratch
	e.Notice = a.notice(d, focused)
	e.probs, e.diagMsg = a.WS.Problems(d), ""
	if focused && a.WS.Status == "" { // a transient message takes the place of the problem's
		if p, ok := e.probs.At(e.Buf.Cursor().Pos); ok {
			e.diagMsg = firstLine(p.Message)
		}
	}
	e.statusSt = api.StyleDim
	if focused && !a.panes.single() {
		e.statusSt = api.StyleTab // the focused pane's status line stands out
	}
	if !e.wrapToggled {
		e.Wrap = wrapByDefault(d)
	}
	a.findPrepare(e, p.rect.h)
	a.synPrepare(e, d)
}

// drawPanes draws every pane and the dividers. The focused pane goes last, so
// the terminal cursor it shows is the one that stays.
func (a *App) drawPanes(s api.Screen) {
	t := a.panes
	t.place(a.lay.text)
	a.syncPanes()
	for _, p := range t.leaves() {
		if p != t.focus {
			a.drawPane(s, p)
		}
	}
	a.drawPane(s, t.focus)
	for _, dv := range t.dividers {
		for y := 0; y < dv.h; y++ {
			s.SetCell(dv.x, dv.y+y, "│", api.StyleDim)
		}
	}
}

func (a *App) drawPane(s api.Screen, p *pane) {
	e := a.paneEditor(p, p.doc)
	e.rect = p.rect
	if p.rect.w <= 0 || p.rect.h <= 0 {
		return
	}
	a.preparePane(p, e)
	if p == a.panes.focus {
		e.drawIn(s, p.rect)
		return
	}
	// An unfocused pane draws with its own cursor: put it in the shared
	// buffer for the duration of the draw, then put the focused one back.
	if !e.curValid {
		e.park()
	}
	saved := e.Buf.SwapCursor(e.cur)
	e.drawIn(s, p.rect)
	e.cur = e.Buf.SwapCursor(saved)
}

// focusRect is the rect of the focused pane: where the find bar and the
// search overlays go.
func (a *App) focusRect() rect { return a.panes.focus.rect }
