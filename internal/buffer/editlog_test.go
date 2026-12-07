package buffer

import (
	"math/rand"
	"testing"
)

func TestEditsSinceBasics(t *testing.T) {
	b, _ := New([]byte("hello\nworld"))
	v0 := b.Version()
	b.Insert(Pos{0, 5}, "!")
	v1 := b.Version()
	b.Delete(Pos{1, 0}, Pos{1, 2})
	es, ok := b.EditsSince(v0)
	if !ok || len(es) != 2 {
		t.Fatalf("got %v %v", es, ok)
	}
	if es[0].From != (Pos{0, 5}) || es[0].NewEnd != (Pos{0, 6}) || es[0].Version != v1 {
		t.Errorf("insert edit %+v", es[0])
	}
	if es[1].From != (Pos{1, 0}) || es[1].OldEnd != (Pos{1, 2}) || es[1].NewEnd != (Pos{1, 0}) {
		t.Errorf("delete edit %+v", es[1])
	}
	if es, ok := b.EditsSince(b.Version()); !ok || len(es) != 0 {
		t.Errorf("no edits since now: %v %v", es, ok)
	}
	if _, ok := b.EditsSince(b.Version() + 1); ok {
		t.Error("a future version must not be answerable")
	}
}

func TestEditsSinceUndoRedoShareVersion(t *testing.T) {
	b, _ := New([]byte("abc"))
	b.beginTx()
	b.Insert(Pos{0, 0}, "x")
	b.Insert(Pos{0, 1}, "y")
	b.endTx()
	v := b.Version()
	b.Undo()
	es, ok := b.EditsSince(v)
	if !ok || len(es) != 2 || es[0].Version != es[1].Version || es[0].Version != b.Version() {
		t.Fatalf("undo edits %+v ok=%v ver=%d", es, ok, b.Version())
	}
}

func TestEditsLogIsBounded(t *testing.T) {
	b, _ := New(nil)
	old := b.Version()
	for i := 0; i < maxEditLog*3; i++ {
		b.Insert(Pos{0, 0}, "a")
	}
	if len(b.edits) > maxEditLog {
		t.Fatalf("log grew to %d", len(b.edits))
	}
	if _, ok := b.EditsSince(old); ok {
		t.Error("a version older than the log must not be answerable")
	}
	recent := b.Version() - 10
	es, ok := b.EditsSince(recent)
	if !ok || len(es) != 10 {
		t.Errorf("recent: %d %v", len(es), ok)
	}
}

func TestMapPos(t *testing.T) {
	ins := Edit{From: Pos{1, 3}, OldEnd: Pos{1, 3}, NewEnd: Pos{1, 5}}   // "ab" typed at 1:3
	nl := Edit{From: Pos{1, 3}, OldEnd: Pos{1, 3}, NewEnd: Pos{2, 0}}    // newline typed
	del := Edit{From: Pos{1, 2}, OldEnd: Pos{1, 6}, NewEnd: Pos{1, 2}}   // 1:2..1:6 removed
	delML := Edit{From: Pos{1, 2}, OldEnd: Pos{3, 1}, NewEnd: Pos{1, 2}} // multi-line delete
	cases := []struct {
		name  string
		e     Edit
		p     Pos
		stick bool
		want  Pos
	}{
		{"insert before on line", ins, Pos{1, 1}, false, Pos{1, 1}},
		{"insert after on line", ins, Pos{1, 7}, false, Pos{1, 9}},
		{"insert other line before", ins, Pos{0, 9}, false, Pos{0, 9}},
		{"insert later line", ins, Pos{2, 4}, false, Pos{2, 4}},
		{"insert at start moves", ins, Pos{1, 3}, false, Pos{1, 5}},
		{"insert at end sticks", ins, Pos{1, 3}, true, Pos{1, 3}},
		{"newline splits line", nl, Pos{1, 7}, false, Pos{2, 4}},
		{"newline pushes later lines", nl, Pos{4, 2}, false, Pos{5, 2}},
		{"delete before", del, Pos{1, 1}, false, Pos{1, 1}},
		{"delete start edge", del, Pos{1, 2}, false, Pos{1, 2}},
		{"delete inside", del, Pos{1, 4}, true, Pos{1, 2}},
		{"delete end edge", del, Pos{1, 6}, false, Pos{1, 2}},
		{"delete after", del, Pos{1, 9}, false, Pos{1, 5}},
		{"multi-line delete: later line", delML, Pos{3, 4}, false, Pos{1, 5}},
		{"multi-line delete: line after", delML, Pos{5, 4}, false, Pos{3, 4}},
		{"multi-line delete: inside", delML, Pos{2, 9}, false, Pos{1, 2}},
	}
	for _, c := range cases {
		if got := c.e.MapPos(c.p, c.stick); got != c.want {
			t.Errorf("%s: MapPos(%v) = %v, want %v", c.name, c.p, got, c.want)
		}
	}
}

// Marker characters survive random edits: every mapped position must still
// point at the same marker.
func TestMapPosRandomEdits(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	b, _ := New([]byte("a\nbb\n\nccc ddd\neeee\n"))
	b.Insert(Pos{3, 4}, "Q")
	b.Insert(Pos{1, 1}, "Q")
	b.Insert(Pos{4, 2}, "Q")
	var tracked []Pos
	for l := 0; l < b.LineCount(); l++ {
		for c, r := range b.Line(l) {
			if r == 'Q' {
				tracked = append(tracked, Pos{l, c})
			}
		}
	}
	v := b.Version()
	for i := 0; i < 300; i++ {
		l := rng.Intn(b.LineCount())
		c := rng.Intn(len(b.Line(l)) + 1)
		if rng.Intn(3) == 0 {
			b.Insert(Pos{l, c}, []string{"x", "yy\n", "\nz"}[rng.Intn(3)])
			continue
		}
		l2, c2 := l, min(c+rng.Intn(3), len(b.Line(l)))
		if rng.Intn(4) == 0 && l+1 < b.LineCount() {
			l2, c2 = l+1, 0
		}
		text := b.Text(Pos{l, c}, Pos{l2, c2})
		hasQ := false
		for _, r := range text {
			hasQ = hasQ || r == 'Q'
		}
		if !hasQ { // a deleted marker would have nothing to point at
			b.Delete(Pos{l, c}, Pos{l2, c2})
		}
	}
	es, ok := b.EditsSince(v)
	if !ok {
		t.Fatal("edits lost")
	}
	for i, p := range tracked {
		for _, e := range es {
			p = e.MapPos(p, false)
		}
		if got := b.Text(p, Pos{p.Line, p.Col + 1}); got != "Q" {
			t.Errorf("marker %d mapped to %v which holds %q", i, p, got)
		}
	}
}
