package ui

import (
	"fmt"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
	"github.com/tilleti/pad/internal/ui/palette"
)

func TestFormatAge(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "now"}, {59 * time.Second, "now"},
		{time.Minute, "1m"}, {5 * time.Minute, "5m"}, {59 * time.Minute, "59m"},
		{time.Hour, "1h"}, {2*time.Hour + 30*time.Minute, "2h"}, {23 * time.Hour, "23h"},
		{24 * time.Hour, "1d"}, {3 * 24 * time.Hour, "3d"}, {6 * 24 * time.Hour, "6d"},
		{7 * 24 * time.Hour, "1w"}, {30 * 24 * time.Hour, "4w"}, {364 * 24 * time.Hour, "52w"},
		{365 * 24 * time.Hour, "1y"}, {800 * 24 * time.Hour, "2y"},
		{-time.Hour, "now"}, // a file dated in the future
	}
	for _, tt := range tests {
		if got := formatAge(tt.d); got != tt.want {
			t.Errorf("formatAge(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestParseQuery(t *testing.T) {
	tests := []struct {
		q        string
		label    string
		hasLabel bool
		rest     string
		line     string
		isLine   bool
	}{
		{"", "", false, "", "", false},
		{"abc", "", false, "abc", "", false},
		{"#work", "work", true, "", "", false},
		{"#work ", "work", true, "", "", false},
		{"#work  inv", "work", true, "inv", "", false},
		{"#", "", true, "", "", false},
		{":42", "", false, "", "42", true},
		{":", "", false, "", "", true},
		{"a#b", "", false, "a#b", "", false},
	}
	for _, tt := range tests {
		label, hasLabel, rest, line, isLine := parseQuery(tt.q)
		if label != tt.label || hasLabel != tt.hasLabel || rest != tt.rest || line != tt.line || isLine != tt.isLine {
			t.Errorf("parseQuery(%q) = %q %v %q %q %v", tt.q, label, hasLabel, rest, line, isLine)
		}
	}
}

func cand(bucket int, title, id string, mod time.Time, seq int) entry {
	e := newEntry(bucket, title, id, mod)
	e.seq = seq
	return e
}

func ids(es []entry) string {
	var out []string
	for _, e := range es {
		out = append(out, e.id)
	}
	return strings.Join(out, " ")
}

func TestRankEmptyQueryOrder(t *testing.T) {
	now := time.Now()
	cands := []entry{
		cand(bucketFile, "b.go", "f2", now, 1),
		cand(bucketScratch, "old", "s-old", now.Add(-48*time.Hour), 3),
		cand(bucketFile, "a.go", "f1", now, 0),
		cand(bucketLabel, "labelled", "s-lab", now.Add(-24*time.Hour), 2), // no label preference when empty
		cand(bucketPinned, "pinned old", "p-old", now.Add(-72*time.Hour), 4),
		cand(bucketTab, "tab two", "t2", time.Time{}, -1),
		cand(bucketScratch, "new", "s-new", now.Add(-time.Hour), 5),
		cand(bucketPinned, "pinned new", "p-new", now.Add(-2*time.Hour), 6),
		cand(bucketTab, "tab one", "t1", time.Time{}, -2),
	}
	got := ids(rank(cands, ""))
	want := "t1 t2 p-new p-old s-new s-lab s-old f1 f2"
	if got != want {
		t.Errorf("order\n got  %s\n want %s", got, want)
	}
}

func TestRankQueryScoreThenBucketThenRecency(t *testing.T) {
	now := time.Now()
	// Same title everywhere: equal score, so buckets decide, then recency.
	same := []entry{
		cand(bucketFile, "report", "file", now, 0),
		cand(bucketScratch, "report", "other-old", now.Add(-5*time.Hour), 1),
		cand(bucketScratch, "report", "other-new", now.Add(-1*time.Hour), 2),
		cand(bucketLabel, "report", "label", now.Add(-9*time.Hour), 3),
		cand(bucketPinned, "report", "pinned", now.Add(-30*time.Hour), 4),
		cand(bucketTab, "report", "tab", time.Time{}, -1),
	}
	if got, want := ids(rank(same, "rep")), "tab pinned label other-new other-old file"; got != want {
		t.Errorf("ties\n got  %s\n want %s", got, want)
	}
	// A better match beats a better bucket.
	mixed := []entry{
		cand(bucketTab, "unrelated rep", "weak-tab", time.Time{}, -1),
		cand(bucketFile, "report", "strong-file", now, 0),
	}
	if got := ids(rank(mixed, "rep")); got != "strong-file weak-tab" {
		t.Errorf("score first: %s", got)
	}
	// No match drops out.
	if got := rank(same, "zzz"); len(got) != 0 {
		t.Errorf("zzz matched %d", len(got))
	}
}

func TestRankCapsResults(t *testing.T) {
	var cands []entry
	for i := 0; i < 1000; i++ {
		cands = append(cands, cand(bucketScratch, fmt.Sprintf("note %d", i), fmt.Sprint(i), time.Now(), i))
	}
	if n := len(rank(cands, "")); n != maxAnywhere {
		t.Errorf("empty query returned %d", n)
	}
	if n := len(rank(cands, "note")); n != maxAnywhere {
		t.Errorf("query returned %d", n)
	}
}

// --- mock-terminal flows ---

func ctrlP() api.KeyEvent { return api.KeyEvent{Key: api.KeyRune, Text: "p", Mods: api.ModCtrl} }

// anyEnv is an appEnv with a tall screen and a pool folder to fill.
func anyEnv(t *testing.T) *appEnv {
	t.Helper()
	e := newAppEnv(t)
	e.sc.SetSize(100, 30)
	empty := filepath.Join(e.root, "empty") // the launch folder: nothing to list
	os.MkdirAll(empty, 0o755)
	e.a.cwd = empty
	return e
}

func (e *appEnv) poolDir() string { return filepath.Join(e.root, "pool") }

func (e *appEnv) screenHas(sub string) bool {
	for _, l := range e.rows() {
		if strings.Contains(l, sub) {
			return true
		}
	}
	return false
}

func (e *appEnv) refresh() {
	e.ws.RefreshPool()
	e.ws.Drain()
}

func titles(items []palette.Item) []string {
	var out []string
	for _, it := range items {
		out = append(out, it.Title)
	}
	return out
}

func TestCtrlPOpensScratchByTitle(t *testing.T) {
	e := anyEnv(t)
	gen := fillPool(t, e.poolDir(), 50, 200, 1)
	target := gen[17]
	e.send(ctrlP())
	e.typ(strings.ToLower(strings.Fields(target.Title)[0]))
	e.send(enter())
	if e.a.pal != nil {
		t.Fatal("palette still open")
	}
	d := e.ws.ActiveDoc()
	if len(e.ws.Docs()) != 2 || d.Kind != app.Scratch {
		t.Fatalf("docs=%d kind=%v", len(e.ws.Docs()), d.Kind)
	}
	if d.Buf.Line(0) == "" || d.ID == "" {
		t.Errorf("opened %q id %q", d.Buf.Line(0), d.ID)
	}
	// Choosing it again switches to the tab instead of opening a second one.
	e.ws.NewScratch()
	e.send(ctrlP())
	e.typ(strings.ToLower(strings.Fields(d.Buf.Line(0))[0]))
	rows := titles(e.a.pal.Results())
	if len(rows) == 0 || rows[0] != d.Buf.Line(0) {
		t.Fatalf("results %v", rows)
	}
	e.send(enter())
	if len(e.ws.Docs()) != 3 || e.ws.ActiveDoc() != d {
		t.Errorf("did not switch to the open tab: docs=%d", len(e.ws.Docs()))
	}
}

func TestCtrlPShowsTitleLabelAgeAndPin(t *testing.T) {
	e := anyEnv(t)
	dir := e.poolDir()
	if err := os.MkdirAll(filepath.Join(dir, "work"), 0o700); err != nil {
		t.Fatal(err)
	}
	now := e.clock.Now()
	write := func(rel, body string, age time.Duration) {
		p := filepath.Join(dir, rel)
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-age)
		os.Chtimes(p, mt, mt)
	}
	write("01j0000000000000000000000a.txt", "plain scratch", 5*time.Minute)
	write("work/01j0000000000000000000000b.txt", "labelled scratch", 3*time.Hour)
	write("01j0000000000000000000000c.pin.txt", "pinned scratch", 3*24*time.Hour)
	write("01j0000000000000000000000d.conflict-20260101T000000Z.txt", "conflicted scratch", 4*7*24*time.Hour)
	e.send(ctrlP())
	e.refresh()
	e.send(api.KeyEvent{Key: api.KeyBackspace}) // redraw only
	for _, want := range []string{"plain scratch", "5m", "labelled scratch", "work 3h", "pinned scratch", "▪ 3d", "conflicted scratch", "conflict 4w"} {
		if !e.screenHas(want) {
			t.Errorf("screen lacks %q\n%s", want, strings.Join(e.rows(), "\n"))
		}
	}
	// Order with an empty query: tab, pinned, then by recency.
	got := titles(e.a.pal.Results())
	want := []string{"(empty)", "pinned scratch", "plain scratch", "labelled scratch", "conflicted scratch"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("order %v, want %v", got, want)
	}
}

func TestCtrlPOpensConflictCopyAsFile(t *testing.T) {
	e := anyEnv(t)
	p := filepath.Join(e.poolDir(), "01j0000000000000000000000d.conflict-20260101T000000Z.txt")
	if err := os.WriteFile(p, []byte("lost edits"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.send(ctrlP())
	e.refresh()
	e.typ("lost")
	e.send(enter())
	d := e.ws.ActiveDoc()
	if d.Kind != app.File || d.Path != p {
		t.Errorf("conflict copy opened as kind=%v path=%q", d.Kind, d.Path)
	}
}

func TestCtrlPOpensFileFromSearchFolder(t *testing.T) {
	e := anyEnv(t)
	proj := filepath.Join(e.root, "proj")
	for _, f := range []string{"README.md", "src/server/handler.go", "node_modules/x/y.js", ".git/config"} {
		p := filepath.Join(proj, f)
		os.MkdirAll(filepath.Dir(p), 0o755)
		os.WriteFile(p, []byte("package x\n"), 0o644)
	}
	e.a.cwd = proj
	e.send(ctrlP())
	e.typ("handler")
	res := e.a.pal.Results()
	if len(res) == 0 || res[0].Title != "src/server/handler.go" {
		t.Fatalf("results %v", titles(res))
	}
	e.typ("\x7f") // not a key: stays in the query; reset below
	e.a.pal.Reset("handler")
	e.send(enter())
	d := e.ws.ActiveDoc()
	if d.Kind != app.File || filepath.Base(d.Path) != "handler.go" {
		t.Fatalf("active %v %q", d.Kind, d.Path)
	}
	// node_modules and dot-folders are not listed.
	e.send(ctrlP())
	e.typ("y.js")
	for _, it := range e.a.pal.Results() {
		if strings.Contains(it.Title, "node_modules") {
			t.Errorf("listed %q", it.Title)
		}
	}
}

func TestCtrlPLabelFilter(t *testing.T) {
	e := anyEnv(t)
	dir := e.poolDir()
	os.MkdirAll(filepath.Join(dir, "work"), 0o700)
	os.MkdirAll(filepath.Join(dir, "home"), 0o700)
	os.WriteFile(filepath.Join(dir, "01j0000000000000000000000a.txt"), []byte("invoice root"), 0o600)
	os.WriteFile(filepath.Join(dir, "work", "01j0000000000000000000000b.txt"), []byte("invoice work"), 0o600)
	os.WriteFile(filepath.Join(dir, "home", "01j0000000000000000000000c.txt"), []byte("invoice home"), 0o600)
	os.WriteFile(filepath.Join(e.a.cwd, "invoice-file.txt"), []byte("x"), 0o644)
	e.send(ctrlP())
	e.refresh()

	e.a.pal.Reset("#work invoice")
	if got := titles(e.a.pal.Results()); fmt.Sprint(got) != "[invoice work]" {
		t.Errorf("#work invoice: %v (files and other labels must be hidden)", got)
	}
	e.a.pal.Reset("#work ")
	if got := titles(e.a.pal.Results()); fmt.Sprint(got) != "[invoice work]" {
		t.Errorf("#work : %v", got)
	}
	e.a.pal.Reset("#ho")
	if got := titles(e.a.pal.Results()); fmt.Sprint(got) != "[invoice home]" {
		t.Errorf("#ho (label still being typed): %v", got)
	}
	e.a.pal.Reset("#nolabel ")
	if n := len(e.a.pal.Results()); n != 0 {
		t.Errorf("unknown label matched %d", n)
	}
	e.a.pal.Reset("invoice")
	if n := len(e.a.pal.Results()); n != 4 {
		t.Errorf("without a filter: %d rows, want 3 scratches + 1 file", n)
	}
	// Typed for real: Enter opens the filtered scratch.
	e.a.pal.Reset("")
	e.typ("#work inv")
	e.send(enter())
	if d := e.ws.ActiveDoc(); d.Label != "work" || d.Buf.Line(0) != "invoice work" {
		t.Errorf("opened %q label %q", d.Buf.Line(0), d.Label)
	}
}

func TestCtrlPLineJump(t *testing.T) {
	e := anyEnv(t)
	e.typ(strings.Repeat("line\n", 19) + "last")
	e.send(ctrlP())
	e.typ(":7")
	if got := titles(e.a.pal.Results()); fmt.Sprint(got) != "[Go to line 7]" {
		t.Fatalf("results %v", got)
	}
	e.send(enter())
	if e.a.pal != nil {
		t.Fatal("palette open")
	}
	if p := e.ws.ActiveDoc().Buf.Cursor().Pos; p.Line != 6 || p.Col != 0 {
		t.Errorf("cursor %+v, want line 6 (the 7th)", p)
	}
	// Past the end goes to the last line; junk jumps nowhere.
	e.send(ctrlP())
	e.typ(":999")
	e.send(enter())
	if p := e.ws.ActiveDoc().Buf.Cursor().Pos; p.Line != 19 {
		t.Errorf("cursor %+v, want the last line", p)
	}
	e.send(ctrlP())
	e.typ(":x")
	e.send(enter())
	if p := e.ws.ActiveDoc().Buf.Cursor().Pos; p.Line != 19 {
		t.Errorf("junk moved the cursor: %+v", p)
	}
	// ">" still means commands.
	e.send(ctrlP())
	e.typ(">save")
	if !e.a.pal.CommandMode() || len(e.a.pal.Results()) == 0 {
		t.Error("command mode broken")
	}
}

func TestSetFolderCommand(t *testing.T) {
	e := anyEnv(t)
	other := filepath.Join(e.root, "other")
	os.MkdirAll(other, 0o755)
	os.WriteFile(filepath.Join(other, "zebra.txt"), []byte("z"), 0o644)
	e.send(ctrlP())
	e.typ(">set folder")
	e.send(enter())
	if e.a.prompt == nil {
		t.Fatal("no prompt")
	}
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "u", Mods: api.ModCtrl}) // clear the prefilled folder
	e.typ(other + "\n")
	if e.ws.SearchFolder() != other {
		t.Fatalf("folder %q, want %q (status %q)", e.ws.SearchFolder(), other, e.ws.Status)
	}
	e.send(ctrlP())
	e.typ("zebra")
	if res := titles(e.a.pal.Results()); len(res) == 0 || res[0] != "zebra.txt" {
		t.Errorf("results %v", res)
	}
	// Not a folder: refused, previous folder kept.
	e.send(enter())
	e.send(ctrlP())
	e.typ(">set folder")
	e.send(enter())
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "u", Mods: api.ModCtrl})
	e.typ(filepath.Join(other, "zebra.txt") + "\n")
	if e.ws.SearchFolder() != other || !strings.Contains(e.ws.Status, "Cannot use folder") {
		t.Errorf("folder %q status %q", e.ws.SearchFolder(), e.ws.Status)
	}
}

func TestSetCurrentLabelCommandAndRanking(t *testing.T) {
	e := anyEnv(t)
	dir := e.poolDir()
	os.MkdirAll(filepath.Join(dir, "work"), 0o700)
	os.MkdirAll(filepath.Join(dir, "writing"), 0o700)
	now := e.clock.Now()
	mk := func(rel string, age time.Duration) {
		p := filepath.Join(dir, rel)
		os.WriteFile(p, []byte("report"), 0o600)
		os.Chtimes(p, now.Add(-age), now.Add(-age))
	}
	mk("01j0000000000000000000000a.txt", time.Hour)        // newest, no label
	mk("work/01j0000000000000000000000b.txt", 5*time.Hour) // older, work
	mk("writing/01j0000000000000000000000c.txt", 2*time.Hour)
	e.send(ctrlP())
	e.refresh()
	e.a.pal.Reset("report")
	if got := e.a.pal.Results(); len(got) != 3 || !strings.HasSuffix(got[0].Hint, "1h") {
		t.Fatalf("without a current label the newest wins: %+v", got)
	}

	// Set it through the palette, completing "wo" to "work" with Tab.
	e.a.pal.Reset(">current label")
	e.send(enter())
	if e.a.prompt == nil {
		t.Fatal("no prompt")
	}
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "u", Mods: api.ModCtrl})
	e.typ("wo")
	e.send(api.KeyEvent{Key: api.KeyTab})
	e.send(enter())
	if got := e.ws.CurrentLabel(e.a.cwd); got != "work" {
		t.Fatalf("label %q, status %q", got, e.ws.Status)
	}
	e.send(ctrlP())
	e.a.pal.Reset("report")
	if got := e.a.pal.Results(); len(got) != 3 || !strings.HasPrefix(got[0].Hint, "work") {
		t.Fatalf("current label should lead: %+v", got)
	}

	// Empty answer clears it.
	e.send(ctrlP())
	e.a.pal.Reset(">current label")
	e.send(enter())
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "u", Mods: api.ModCtrl})
	e.send(enter())
	if got := e.ws.CurrentLabel(e.a.cwd); got != "" {
		t.Errorf("label %q after clearing", got)
	}
	// An invalid one is refused.
	e.send(ctrlP())
	e.a.pal.Reset(">current label")
	e.send(enter())
	e.send(api.KeyEvent{Key: api.KeyRune, Text: "u", Mods: api.ModCtrl})
	e.typ("Bad Label\n")
	if !strings.Contains(e.ws.Status, "Not a valid label") {
		t.Errorf("status %q", e.ws.Status)
	}
}

func TestFocusGainRefreshesListings(t *testing.T) {
	e := anyEnv(t)
	e.send(ctrlP())
	e.refresh()
	e.send(api.KeyEvent{Key: api.KeyEsc})
	fillPool(t, e.poolDir(), 3, 10, 7)
	if n := len(e.ws.Scratches()); n != 0 {
		t.Fatalf("scratches %d before focus", n)
	}
	e.send(api.FocusEvent{Focused: true})
	if n := len(e.ws.Scratches()); n != 3 {
		t.Errorf("scratches %d after focus gain, want 3", n)
	}
}

func TestOpenTabsAreNotListedTwice(t *testing.T) {
	e := anyEnv(t)
	gen := fillPool(t, e.poolDir(), 5, 50, 3)
	e.send(ctrlP())
	e.refresh()
	first := gen[0]
	e.a.pal.Reset(first.Title)
	e.send(enter())
	e.send(ctrlP())
	e.a.pal.Reset(first.Title)
	n := 0
	for _, it := range e.a.pal.Results() {
		if it.Title == first.Title {
			n++
		}
	}
	if n != 1 {
		t.Errorf("%q listed %d times", first.Title, n)
	}
}

// --- acceptance criterion 1 ---

type criterionCase struct {
	target  genScratch
	word    string
	chars   int // typed characters needed to put the target first (0: not within 4)
	rank4   int // target's position after 4 characters (0: not listed)
	wordPop int // how many titles contain the word
}

func words(title string) []string {
	var out []string
	for _, w := range strings.Fields(strings.ToLower(title)) {
		w = strings.Trim(w, ":")
		if len(w) >= 4 && strings.IndexFunc(w, func(r rune) bool { return (r < 'a' || r > 'z') && (r < '0' || r > '9') }) < 0 {
			out = append(out, w)
		}
	}
	return out
}

// TestAcceptanceCriterion1 builds a pool of 3 000 scratches, picks scratches
// at random, "remembers" one word of each title and types its first
// characters (at most 4). It reports how many characters it took to put the
// scratch at the top, so that Enter opens it.
//
// Two title models, because the answer depends on how repetitive the notes are:
//   - "large vocabulary": 4 000 words, Zipf-distributed, so most words are
//     rare (how real notes look);
//   - "small vocabulary": 140 topic words in templates, so any word is shared
//     by dozens of titles (a stress case no ranking can fix: nothing can put
//     one of 45 "retro notes" first).
//
// Four characters cannot name one of thousands of words, so some titles stay
// out of first place even when their word is unique: another title has a word
// with the same first four letters. The test logs the numbers and guards
// against regressions; it does not pretend the criterion holds for every word.
//
// And two ways of remembering: the rarest word of the title (what people
// remember) or a random content word.
func TestAcceptanceCriterion1(t *testing.T) {
	if testing.Short() {
		t.Skip("builds two pools of 3 000 scratches")
	}
	models := []struct {
		name   string
		titler func() string
		// Regression guards for the rarest-word policy, set a little under what
		// the fixed seeds measure (see the log); 0 = report only.
		minRarest, minTop3, minUnique, minTwo, minTwoTop3 float64
	}{
		{"large vocabulary", zipfTitler(5), 0.58, 0.79, 0.90, 0.93, 0.97},
		{"small vocabulary", nil, 0, 0, 0, 0, 0},
	}
	for _, m := range models {
		t.Run(m.name, func(t *testing.T) {
			e := anyEnv(t)
			const n = 3000
			var gen []genScratch
			if m.titler != nil {
				gen = fillPoolWith(t, e.poolDir(), n, 100, 42, m.titler, "work", "home")
			} else {
				gen = fillPool(t, e.poolDir(), n, 100, 42, "work", "home")
			}
			e.send(ctrlP())
			e.refresh()
			criterion1(t, e, gen, m.minRarest, m.minTop3, m.minUnique, m.minTwo, m.minTwoTop3)
		})
	}
}

func criterion1(t *testing.T, e *appEnv, gen []genScratch, minFrac, minTop3, minUnique, minTwo, minTwoTop3 float64) {
	any := e.a.any
	n := len(gen)
	pop := map[string]int{}
	for _, g := range gen {
		seen := map[string]bool{}
		for _, w := range words(g.Title) {
			if !seen[w] {
				pop[w]++
				seen[w] = true
			}
		}
	}
	r := rand.New(rand.NewPCG(7, 8))
	var uniqFrac, top3Frac float64
	run := func(policy string, pick func([]string) string) float64 {
		var cases []criterionCase
		for len(cases) < 300 {
			g := gen[r.IntN(n)]
			ws := words(g.Title)
			if len(ws) == 0 {
				continue
			}
			c := criterionCase{target: g, word: pick(ws)}
			c.wordPop = pop[c.word]
			for k := 1; k <= min(4, len(c.word)); k++ {
				res := any.results(c.word[:k])
				for i, it := range res {
					if it.ID == idScratch+g.Path {
						if k == min(4, len(c.word)) {
							c.rank4 = i + 1
						}
						if i == 0 && c.chars == 0 {
							c.chars = k
						}
						break
					}
				}
			}
			cases = append(cases, c)
		}
		hist := map[int]int{}
		top1, top3, uniq, uniqOK := 0, 0, 0, 0
		for _, c := range cases {
			hist[c.chars]++
			if c.wordPop == 1 {
				uniq++
				if c.chars > 0 {
					uniqOK++
				}
			}
			if c.chars > 0 {
				top1++
			}
			if c.rank4 >= 1 && c.rank4 <= 3 {
				top3++
			}
		}
		frac := float64(top1) / float64(len(cases))
		top3Frac = float64(top3) / float64(len(cases))
		if uniq > 0 {
			t.Logf("  of which the remembered word is unique to the title: %d cases, %d reached (%.0f%%)", uniq, uniqOK, 100*float64(uniqOK)/float64(uniq))
			uniqFrac = float64(uniqOK) / float64(uniq)
		}
		t.Logf("%s: %d cases over %d scratches: first result within 4 chars %.0f%%, in the top 3 after 4 chars %.0f%%\n  chars needed (0 = never first within 4): 1:%d 2:%d 3:%d 4:%d 0:%d",
			policy, len(cases), n, 100*frac, 100*float64(top3)/float64(len(cases)), hist[1], hist[2], hist[3], hist[4], hist[0])
		var misses []string
		for _, c := range cases {
			if c.chars == 0 && len(misses) < 3 {
				misses = append(misses, fmt.Sprintf("%q (word %q in %d titles, rank %d)", c.target.Title, c.word, c.wordPop, c.rank4))
			}
		}
		if len(misses) > 0 {
			t.Logf("  sample misses: %s", strings.Join(misses, "; "))
		}
		return frac
	}
	rarest := func(ws []string) string {
		best := ws[0]
		for _, w := range ws {
			if pop[w] < pop[best] {
				best = w
			}
		}
		return best
	}
	frac := run("rarest word", rarest)
	rarestTop3 := top3Frac
	run("random content word", func(ws []string) string { return ws[r.IntN(len(ws))] })
	if rarestTop3 < minTop3 {
		t.Errorf("only %.0f%% of rarest-word cases in the top 3 after 4 characters, want %.0f%%", 100*rarestTop3, 100*minTop3)
	}

	// Two remembered words: up to 3 characters of each, a space between
	// (at most 7 keystrokes). "rarest two" takes the two least common words
	// of the title; "random two" any two distinct words.
	twoWords := func(policy string, pick func([]string) (string, string)) (float64, float64) {
		total, top1, top3, ks := 0, 0, 0, map[int]int{}
		var misses []string
		for total < 300 {
			g := gen[r.IntN(n)]
			ws := words(g.Title)
			if len(ws) < 2 {
				continue
			}
			total++
			a, b := pick(ws)
			a, b = a[:min(3, len(a))], b[:min(3, len(b))]
			first, rank := 0, 0
			for j := 1; j <= len(b); j++ {
				res := any.results(a + " " + b[:j])
				for i, it := range res {
					if it.ID == idScratch+g.Path {
						if i == 0 && first == 0 {
							first = len(a) + 1 + j
						}
						if j == len(b) {
							rank = i + 1
						}
						break
					}
				}
			}
			ks[first]++
			if first > 0 {
				top1++
			}
			if rank >= 1 && rank <= 3 {
				top3++
			}
			if first == 0 && len(misses) < 3 {
				misses = append(misses, fmt.Sprintf("%q (typed %q, rank %d)", g.Title, a+" "+b, rank))
			}
		}
		t.Logf("%s: %d cases: first result within %d keystrokes %.0f%%, in the top 3 at the end %.0f%%\n  keystrokes needed: 5:%d 6:%d 7:%d never:%d",
			policy, total, 7, 100*float64(top1)/float64(total), 100*float64(top3)/float64(total), ks[5], ks[6], ks[7], ks[0])
		if len(misses) > 0 {
			t.Logf("  sample misses: %s", strings.Join(misses, "; "))
		}
		return float64(top1) / float64(total), float64(top3) / float64(total)
	}
	rarest2, rarest2Top3 := twoWords("two rarest words", func(ws []string) (string, string) {
		a, b := ws[0], ws[1]
		if pop[b] < pop[a] {
			a, b = b, a
		}
		for _, w := range ws[2:] {
			if pop[w] < pop[a] {
				a, b = w, a
			} else if pop[w] < pop[b] {
				b = w
			}
		}
		return a, b
	})
	twoWords("two random words", func(ws []string) (string, string) {
		i := r.IntN(len(ws))
		j := r.IntN(len(ws) - 1)
		if j >= i {
			j++
		}
		return ws[i], ws[j]
	})
	if rarest2 < minTwo {
		t.Errorf("only %.0f%% of two-rarest-word cases reached within 7 keystrokes, want %.0f%%", 100*rarest2, 100*minTwo)
	}
	if rarest2Top3 < minTwoTop3 {
		t.Errorf("only %.0f%% of two-rarest-word cases in the top 3, want %.0f%%", 100*rarest2Top3, 100*minTwoTop3)
	}
	if uniqFrac < minUnique {
		t.Errorf("only %.0f%% of cases with a unique word were reached with <=4 characters, want %.0f%%", 100*uniqFrac, 100*minUnique)
	}
	if frac < minFrac {
		t.Errorf("only %.0f%% of rarest-word cases reached with <=4 characters, want %.0f%%", 100*frac, 100*minFrac)
	}

	// Recent scratches need 0 characters: after the tab, the empty list is
	// newest first.
	res := any.results("")
	newest := gen[0]
	for _, g := range gen {
		if g.Mod.After(newest.Mod) {
			newest = g
		}
	}
	if len(res) < 2 || res[1].ID != idScratch+newest.Path {
		t.Errorf("newest scratch not first after the tab: %v", titles(res[:min(3, len(res))]))
	}
}

// --- performance (P2-12, performance targets) ---

// perfFixture builds the performance fixture: 5 000 scratches of 10 KiB and
// 20 000 files under the search folder (the folder walk and pool listing are
// run by the caller).
func perfFixture(tb testing.TB) *App {
	tb.Helper()
	root := tb.TempDir()
	ws, err := app.Start(app.StartOptions{
		Dirs:  state.Dirs{Pool: filepath.Join(root, "pool"), State: filepath.Join(root, "state")},
		Clock: app.NewFakeClock(),
	})
	if err != nil {
		tb.Fatal(err)
	}
	tb.Cleanup(func() { ws.Shutdown() })
	fillPool(tb, filepath.Join(root, "pool"), 5000, 10*1024, 99)
	proj := filepath.Join(root, "proj")
	for i := 0; i < 20000; i++ {
		p := filepath.Join(proj, fmt.Sprintf("pkg%03d", i/100), fmt.Sprintf("module_%05d.go", i))
		if i%100 == 0 {
			os.MkdirAll(filepath.Dir(p), 0o755)
		}
		os.WriteFile(p, []byte("x"), 0o644)
	}
	a := NewApp(ws)
	a.cwd = proj
	return a
}

// warm opens Ctrl+P and waits for both listings, as the first use does.
func warm(a *App) time.Duration {
	start := time.Now()
	a.HandleEvent(ctrlP())
	for !a.WS.ScratchesLoaded() || !a.WS.FilesLoaded(a.searchFolder()) {
		a.WS.Drain()
	}
	d := time.Since(start)
	a.any.results("") // builds the ranking entries
	return d
}

var perfQueries = []string{"m", "me", "mee", "meet", "inv", "invo", "kube", "mod", "module_0", "pkg1", "ka", "zz", "todo f", "me inv", "mod 0 pkg", "#"}

func TestGoAnywhere5000Performance(t *testing.T) {
	perfOnly(t)
	a := perfFixture(t)
	cold := warm(a)
	files, _, trunc := a.WS.Files()
	t.Logf("cold cache (pool of 5000 + walk of %d files, truncated=%v): %v", len(files), trunc, cold)
	limit, coldLimit := perfLimit(50*time.Millisecond), perfLimit(2*time.Second)
	if raceEnabled {
		limit, coldLimit = 500*time.Millisecond, 20*time.Second
	}
	if cold > coldLimit {
		t.Errorf("cold build took %v, limit %v", cold, coldLimit)
	}
	var worst time.Duration
	var worstQ string
	// Each query is timed 5 times and its median counts: one sample on a
	// shared CI runner can be slowed by a neighbour (seen: 58 ms once, 19 ms
	// on the next run of the same commit).
	for _, q := range perfQueries {
		var ds [5]time.Duration
		for i := range ds {
			s := time.Now()
			a.any.results(q)
			ds[i] = time.Since(s)
		}
		slices.Sort(ds[:])
		if d := ds[len(ds)/2]; d > worst {
			worst, worstQ = d, q
		}
	}
	t.Logf("slowest keystroke (median of 5) over %d queries: %v (%q); limit %v", len(perfQueries), worst, worstQ, limit)
	if worst > limit {
		t.Errorf("keystroke took %v, want under %v", worst, limit)
	}
}

func BenchmarkGoAnywhere5000(b *testing.B) {
	a := perfFixture(b)
	warm(a)
	b.ResetTimer()
	for _, q := range []string{"m", "me", "meet", "invo", "module_0", "kube", "me inv"} {
		b.Run(q, func(b *testing.B) {
			for i := 0; i < b.N; i++ {
				a.any.results(q)
			}
		})
	}
}
