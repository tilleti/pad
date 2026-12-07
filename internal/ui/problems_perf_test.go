package ui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/term/api"
)

// Drawing a 10 000 line file with 1 000 problems stays inside the frame
// budget (D-67: 16 ms here, twice on CI): only the visible lines look their
// problems up, and typing maps the problems through the edit incrementally.
func TestProblemsDrawPerformance(t *testing.T) {
	perfOnly(t)
	e := newAppEnv(t)
	e.sc = api.NewFake(120, 40)
	var sb strings.Builder
	for i := 0; i < 10000; i++ {
		fmt.Fprintf(&sb, "line %d has some words in it\n", i)
	}
	b := e.buf()
	b.Insert(bp(0, 0), sb.String())
	var ps []app.Problem
	for i := 0; i < 1000; i++ {
		l := i * 10
		ps = append(ps, app.Problem{Start: bp(l, 5), End: bp(l, 9), Severity: 1 + i%4, Message: "problem"})
	}
	d := e.ws.ActiveDoc()
	e.ws.SetProblems(d, "test", b.Version(), ps)
	b.SetCursor(b.CursorAt(bp(5000, 3)))
	e.a.Draw(e.sc)

	limit := perfLimit(16 * time.Millisecond)
	if raceEnabled {
		limit = 160 * time.Millisecond
	}
	var ds []time.Duration
	for i := 0; i < 15; i++ {
		s := time.Now()
		b.Insert(b.Cursor().Pos, "x") // a keystroke: the problems are mapped through it
		e.a.Draw(e.sc)
		ds = append(ds, time.Since(s))
	}
	slices.Sort(ds)
	med := ds[len(ds)/2]
	t.Logf("keystroke + frame with 1000 problems in 10000 lines: median %v, worst %v; limit %v", med, ds[len(ds)-1], limit)
	if med > limit {
		t.Errorf("frame took %v, want under %v", med, limit)
	}
}
