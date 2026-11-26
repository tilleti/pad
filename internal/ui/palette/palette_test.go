package palette

import (
	"reflect"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/term/api"
)

func score(t *testing.T, q, text string) int {
	t.Helper()
	s, _, ok := Match(q, text)
	if !ok {
		t.Fatalf("Match(%q, %q) did not match", q, text)
	}
	return s
}

func TestMatchRanking(t *testing.T) {
	// Each row: better must outscore worse for the same query.
	tests := []struct{ q, better, worse string }{
		{"sa", "Save As", "Select All"},               // prefix run beats prefix + late word start
		{"sa", "Save", "Close Tab Aside"},             // prefix beats mid-word
		{"ab", "Alpha Beta", "Cabin"},                 // word starts beat mid-word
		{"sav", "Save", "Seaview"},                    // consecutive beats scattered
		{"nt", "New Tab", "Antenna"},                  // word starts beat mid-word scatter
		{"ca", "Cat", "Xcat"},                         // prefix beats mid-word run
		{"ts", "toggleSoftWrap", "tasks"},             // camelCase hump counts as a word start
		{"sr", "Select Rest", "Select All Remaining"}, // less gap wins
	}
	for _, tc := range tests {
		b, w := score(t, tc.q, tc.better), score(t, tc.q, tc.worse)
		if b <= w {
			t.Errorf("%q: %q (%d) should beat %q (%d)", tc.q, tc.better, b, tc.worse, w)
		}
	}
}

func TestMatchPositions(t *testing.T) {
	tests := []struct {
		q, text string
		want    []int
	}{
		{"sa", "Save As", []int{0, 1}},
		{"sa", "Select All", []int{0, 7}},
		{"ab", "xa b ab", []int{5, 6}}, // best alignment, not the first
		{"", "anything", nil},
	}
	for _, tc := range tests {
		_, pos, ok := Match(tc.q, tc.text)
		if !ok || !reflect.DeepEqual(pos, tc.want) {
			t.Errorf("Match(%q,%q) = %v, %v; want %v", tc.q, tc.text, pos, ok, tc.want)
		}
	}
}

func TestMatchNoMatch(t *testing.T) {
	for _, tc := range [][2]string{{"z", "abc"}, {"ba", "ab"}, {"abcd", "abc"}, {"aa", "a"}} {
		if _, _, ok := Match(tc[0], tc[1]); ok {
			t.Errorf("Match(%q,%q) should not match", tc[0], tc[1])
		}
	}
}

func TestMatchCaseInsensitive(t *testing.T) {
	a := score(t, "SAVE", "save as")
	b := score(t, "save", "SAVE AS")
	if a != b {
		t.Errorf("scores differ by case: %d vs %d", a, b)
	}
}

func TestMatchUnicode(t *testing.T) {
	_, pos, ok := Match("éa", "Été à")
	if ok && !reflect.DeepEqual(pos, []int{0, 3}) && !reflect.DeepEqual(pos, []int{0, 1}) {
		t.Errorf("unexpected positions %v", pos)
	}
	// Positions are rune indexes, not byte offsets.
	_, pos, ok = Match("c", "日本c")
	if !ok || !reflect.DeepEqual(pos, []int{2}) {
		t.Errorf("rune index: got %v, %v", pos, ok)
	}
	// Case folding beyond ASCII.
	if _, _, ok := Match("ÉTÉ", "été"); !ok {
		t.Error("non-ASCII case-insensitive match failed")
	}
	if _, _, ok := Match("日c", "日本c"); !ok {
		t.Error("CJK subsequence failed")
	}
}

func TestMatchLongText(t *testing.T) {
	long := strings.Repeat("x", 10000) + "a"
	if _, _, ok := Match("a", long); ok {
		t.Error("match beyond the rune cap should not be found")
	}
	if _, _, ok := Match("x", long); !ok {
		t.Error("match inside the cap should be found")
	}
}

func TestFilterOrder(t *testing.T) {
	items := []Item{
		{ID: "all", Title: "Select All"},
		{ID: "as", Title: "Save As"},
		{ID: "save", Title: "Save"},
		{ID: "x", Title: "Other"},
	}
	got := ids(Filter(items, "sa"))
	// "Save" and "Save As" tie on prefix run at 'sa'; shorter title first.
	if want := []string{"save", "as", "all"}; !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
	// Empty query keeps order and returns a copy.
	if got := ids(Filter(items, "")); !reflect.DeepEqual(got, []string{"all", "as", "save", "x"}) {
		t.Errorf("empty query: %v", got)
	}
	// Stable on full ties.
	tie := []Item{{ID: "1", Title: "ab"}, {ID: "2", Title: "ab"}}
	if got := ids(Filter(tie, "ab")); !reflect.DeepEqual(got, []string{"1", "2"}) {
		t.Errorf("stability: %v", got)
	}
}

func ids(items []Item) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.ID
	}
	return out
}

func newTest() *Palette {
	p := New([]Item{
		{ID: "file.new", Title: "New Scratch", Hint: "Ctrl+N"},
		{ID: "file.save", Title: "Save", Hint: "Ctrl+S"},
		{ID: "file.saveas", Title: "Save As"},
		{ID: "edit.selectall", Title: "Select All", Hint: "Ctrl+A"},
	})
	p.SetTabs([]Item{{ID: "t1", Title: "notes"}, {ID: "t2", Title: "todo list"}})
	return p
}

func typ(p *Palette, s string) {
	for _, r := range s {
		p.HandleKey(api.KeyEvent{Key: api.KeyRune, Text: string(r)})
	}
}

func key(k api.Key) api.KeyEvent { return api.KeyEvent{Key: k} }

func TestModes(t *testing.T) {
	p := newTest()
	if p.CommandMode() || !reflect.DeepEqual(ids(p.Results()), []string{"t1", "t2"}) {
		t.Fatalf("initial: cmd=%v results=%v", p.CommandMode(), ids(p.Results()))
	}
	typ(p, "to")
	if got := ids(p.Results()); !reflect.DeepEqual(got, []string{"t2", "t1"}) && !reflect.DeepEqual(got, []string{"t2"}) {
		// "notes" also contains t then o? n-o-t-e-s has o before t: no match.
		t.Errorf("tab filter: %v", got)
	}
	p.Reset(">")
	if !p.CommandMode() || len(p.Results()) != 4 {
		t.Fatalf("command mode: %v", ids(p.Results()))
	}
	typ(p, " sa")
	if got := ids(p.Results()); !reflect.DeepEqual(got, []string{"file.save", "file.saveas", "edit.selectall", "file.new"}) {
		t.Errorf("command filter: %v", got)
	}
	// Backspace out of the ">" returns to go-anywhere.
	p.Reset(">")
	p.HandleKey(key(api.KeyBackspace))
	if p.CommandMode() || p.Query() != "" {
		t.Errorf("after backspace: %q", p.Query())
	}
	p.HandleKey(key(api.KeyBackspace)) // no-op on empty
}

func TestProviders(t *testing.T) {
	p := newTest()
	p.AddProvider(func(q string) []Item { return []Item{{ID: "f1", Title: "main.go"}} })
	if got := ids(p.Results()); !reflect.DeepEqual(got, []string{"t1", "t2", "f1"}) {
		t.Errorf("providers: %v", got)
	}
}

func TestSelectionWrapAndPaging(t *testing.T) {
	p := newTest()
	p.Reset(">")
	if p.Selected() != 0 {
		t.Fatal("start at 0")
	}
	p.HandleKey(key(api.KeyUp))
	if p.Selected() != 3 {
		t.Errorf("Up wraps to last, got %d", p.Selected())
	}
	p.HandleKey(key(api.KeyDown))
	if p.Selected() != 0 {
		t.Errorf("Down wraps to first, got %d", p.Selected())
	}
	p.HandleKey(key(api.KeyPgDn))
	if p.Selected() != 3 {
		t.Errorf("PgDn clamps at end, got %d", p.Selected())
	}
	p.HandleKey(key(api.KeyPgUp))
	if p.Selected() != 0 {
		t.Errorf("PgUp clamps at start, got %d", p.Selected())
	}
	typ(p, "sa")
	if p.Selected() != 0 {
		t.Error("typing resets selection")
	}
}

func TestEnterEscAndEmpty(t *testing.T) {
	p := newTest()
	p.Reset(">")
	typ(p, "sav")
	p.HandleKey(key(api.KeyDown))
	if r := p.HandleKey(key(api.KeyEnter)); r != (Result{Kind: Run, ID: "file.saveas", Command: true}) {
		t.Errorf("Enter: %+v", r)
	}
	p.Reset("")
	if r := p.HandleKey(key(api.KeyEnter)); r != (Result{Kind: Run, ID: "t1"}) {
		t.Errorf("Enter on tab: %+v", r)
	}
	if r := p.HandleKey(key(api.KeyEsc)); r.Kind != Close {
		t.Errorf("Esc: %+v", r)
	}
	typ(p, "zzzz")
	if r := p.HandleKey(key(api.KeyEnter)); r.Kind != None {
		t.Errorf("Enter with no results: %+v", r)
	}
	p.HandleKey(key(api.KeyDown)) // must not panic
	// Ctrl/Alt runes are not typed.
	q := p.Query()
	p.HandleKey(api.KeyEvent{Key: api.KeyRune, Text: "x", Mods: api.ModCtrl})
	if p.Query() != q {
		t.Error("Ctrl+x must not be typed")
	}
}

func TestPaste(t *testing.T) {
	p := newTest()
	p.HandlePaste("to\nignored")
	if p.Query() != "to" {
		t.Errorf("paste: %q", p.Query())
	}
	p.HandlePaste("\n")
	if p.Query() != "to" {
		t.Errorf("empty first line: %q", p.Query())
	}
}

func screenText(f *api.Fake) string { return strings.Join(f.Lines(), "\n") }

func rowOf(f *api.Fake, sub string) int {
	for y, l := range f.Lines() {
		if strings.Contains(l, sub) {
			return y
		}
	}
	return -1
}

func TestDrawWide(t *testing.T) {
	f := api.NewFake(100, 30)
	p := newTest()
	p.Reset(">")
	typ(p, "save")
	p.Draw(f)
	txt := screenText(f)
	for _, want := range []string{"› >save", "Save As", "Ctrl+S", "Enter runs"} {
		if !strings.Contains(txt, want) {
			t.Errorf("screen missing %q:\n%s", want, txt)
		}
	}
	y := rowOf(f, "Ctrl+S")
	if y < 0 {
		t.Fatal("hint row not found")
	}
	line := []rune(f.Lines()[y])
	// Selected row (first) is reversed across the text.
	hx := strings.Index(string(line), "Save")
	if st := f.StyleAt(len([]rune(string(line)[:hx])), y); st != api.StyleReverse {
		t.Errorf("selected row style = %v", st)
	}
	// An unselected row is not reversed.
	y2 := rowOf(f, "Save As")
	if f.StyleAt(20, y2) == api.StyleReverse && y2 != y {
		t.Error("unselected row reversed")
	}
	cx, cy, shown := f.Cursor()
	if !shown || cy != rowOf(f, "› >save") || cx != 12+2+5 {
		t.Errorf("cursor at %d,%d shown=%v", cx, cy, shown)
	}
	// Box is centred horizontally and 80 wide.
	if x := len([]rune(f.Lines()[1][:strings.Index(f.Lines()[1], "┌")])); x != 10 {
		t.Errorf("box x = %d", x)
	}
}

func TestDrawGoAnywhereFooter(t *testing.T) {
	f := api.NewFake(100, 30)
	p := newTest()
	p.Draw(f)
	txt := screenText(f)
	for _, want := range []string{"notes", "todo list", "Type > for commands"} {
		if !strings.Contains(txt, want) {
			t.Errorf("missing %q:\n%s", want, txt)
		}
	}
}

func TestDrawNoMatches(t *testing.T) {
	f := api.NewFake(100, 30)
	p := newTest()
	typ(p, "qqqq")
	p.Draw(f)
	if !strings.Contains(screenText(f), "No matches") {
		t.Errorf("no 'No matches':\n%s", screenText(f))
	}
}

func TestDrawNarrow(t *testing.T) {
	f := api.NewFake(25, 10)
	p := newTest()
	p.Reset(">")
	typ(p, "s")
	p.Draw(f)
	txt := screenText(f)
	if !strings.Contains(txt, "› >s") {
		t.Errorf("query not visible:\n%s", txt)
	}
	if rowOf(f, "Save") < 0 {
		t.Errorf("results not visible:\n%s", txt)
	}
	// Selected row reversed.
	y := rowOf(f, "New Scratch")
	if y >= 0 && f.StyleAt(5, y) != api.StyleReverse {
		t.Errorf("selected row not reversed")
	}
}

func TestDrawTinyAndLongQuery(t *testing.T) {
	for _, sz := range [][2]int{{0, 0}, {1, 1}, {5, 4}, {6, 5}, {10, 6}, {29, 7}, {30, 30}} {
		f := api.NewFake(sz[0], sz[1])
		p := newTest()
		p.Reset(">")
		p.Draw(f)
		typ(p, strings.Repeat("日本語", 40))
		p.Draw(f)
		p.Reset("")
		p.Draw(f)
	}
	// A long query shows its tail with the cursor inside the box.
	f := api.NewFake(40, 20)
	p := newTest()
	typ(p, strings.Repeat("a", 100)+"Z")
	p.Draw(f)
	if !strings.Contains(screenText(f), "aZ") {
		t.Errorf("query tail not shown:\n%s", screenText(f))
	}
	if cx, _, _ := f.Cursor(); cx > 37 {
		t.Errorf("cursor outside box: %d", cx)
	}
}

func TestDrawScrollsToSelection(t *testing.T) {
	var cmds []Item
	for i := 0; i < 40; i++ {
		cmds = append(cmds, Item{ID: "c" + string(rune('A'+i%26)) + string(rune('a'+i/26)), Title: "Command " + string(rune('A'+i%26)) + string(rune('a'+i/26))})
	}
	p := New(cmds)
	p.Reset(">")
	f := api.NewFake(100, 30)
	p.Draw(f)
	p.HandleKey(key(api.KeyUp)) // wraps to the last item
	f = api.NewFake(100, 30)
	p.Draw(f)
	last := cmds[39].Title
	if rowOf(f, last) < 0 {
		t.Errorf("selected last item %q not scrolled into view:\n%s", last, screenText(f))
	}
	if rowOf(f, "40/40") < 0 {
		t.Errorf("count missing:\n%s", screenText(f))
	}
}

func TestDrawHighlightDimsUnmatched(t *testing.T) {
	f := api.NewFake(100, 30)
	p := newTest()
	p.Reset(">")
	typ(p, "sa")
	p.Draw(f) // row 0 selected: "Save"; row 1 "Save As"
	y := rowOf(f, "Save As")
	x := strings.Index(f.Lines()[y], "Save As")
	x = len([]rune(f.Lines()[y][:x]))
	if f.StyleAt(x, y) != api.StyleDefault { // 'S' matched
		t.Errorf("matched rune style = %v", f.StyleAt(x, y))
	}
	if f.StyleAt(x+2, y) != api.StyleDim { // 'v' unmatched
		t.Errorf("unmatched rune style = %v", f.StyleAt(x+2, y))
	}
}

func TestWholePrefixWins(t *testing.T) {
	items := []Item{{ID: "end", Title: "Select: Line End"}, {ID: "line", Title: "Select: Line"}}
	if got := ids(Filter(items, "select: line")); got[0] != "line" {
		t.Errorf("order %v", got)
	}
}

func TestMultiTokenAND(t *testing.T) {
	const title = "Meeting notes: kubernetes upgrade"
	for _, q := range []string{"kub meet", "meet kub", "  kub   meet ", "upg notes", "kub"} {
		if _, _, ok := Match(q, title); !ok {
			t.Errorf("Match(%q) should match %q", q, title)
		}
	}
	for _, q := range []string{"kub zzz", "meet docker", "kub zz meet"} {
		if _, _, ok := Match(q, title); ok {
			t.Errorf("Match(%q) should not match %q (every token must match)", q, title)
		}
	}
}

func TestMultiTokenOrderIndependent(t *testing.T) {
	const title = "Meeting notes: kubernetes upgrade"
	s1, p1, _ := Match("kub meet", title)
	s2, p2, _ := Match("meet kub", title)
	if s1 != s2 || !reflect.DeepEqual(p1, p2) {
		t.Errorf("order changed the result: %d %v vs %d %v", s1, p1, s2, p2)
	}
	// Positions are sorted, unique and point at the right runes.
	want := []int{0, 1, 2, 3, 15, 16, 17}
	if !reflect.DeepEqual(p1, want) {
		t.Errorf("positions = %v, want %v", p1, want)
	}
}

func TestMultiTokenSumsScores(t *testing.T) {
	one, _, _ := Match("kub", "x kubernetes upgrade")
	both, _, _ := Match("kub upg", "x kubernetes upgrade")
	if both <= one {
		t.Errorf("two tokens should score more than one: %d vs %d", both, one)
	}
}

func TestWholeWordBeatsLongerWord(t *testing.T) {
	whole, _, _ := Match("auth", "auth flow")
	long, _, _ := Match("auth", "authentication")
	if whole <= long {
		t.Errorf("whole word %d should beat longer word %d", whole, long)
	}
	// A whole word later in the title still beats a mid-word hit.
	later, _, _ := Match("auth", "my auth notes")
	mid, _, _ := Match("auth", "my oauth notes")
	if later <= mid {
		t.Errorf("whole word %d should beat mid-word %d", later, mid)
	}
}

func TestWordStartBeatsMidWordAndScattered(t *testing.T) {
	start, _, _ := Match("kub", "my kubernetes notes")
	mid, _, _ := Match("kub", "my skubernetes notes")
	scattered, _, _ := Match("kub", "kind of useful bits")
	if start <= mid {
		t.Errorf("word start %d should beat mid-word %d", start, mid)
	}
	if start <= scattered {
		t.Errorf("word start %d should beat scattered %d", start, scattered)
	}
	_, pos, _ := Match("ab", "a bold ab")
	if !reflect.DeepEqual(pos, []int{7, 8}) {
		t.Errorf("positions = %v, want the contiguous word-start run [7 8]", pos)
	}
}

func TestQuietItemsOnlyWhenTyped(t *testing.T) {
	p := New([]Item{{ID: "a", Title: "Edit: Copy"}, {ID: "q", Title: "Edit: Backspace", Quiet: true}})
	p.Reset(">")
	if got := ids(p.Results()); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("full list %v", got)
	}
	p.Reset(">backsp")
	if got := ids(p.Results()); !reflect.DeepEqual(got, []string{"q"}) {
		t.Errorf("typed %v", got)
	}
}
