package syntax

import (
	"os"
	"testing"
	"time"
)

// GoSource returns about n bytes of varied Go source, as lines.
func GoSource(n int) []string {
	blk := []string{
		"// Package demo is a demo: a few lines of prose, as real files have,",
		"// explaining what the code below does and why it does it that way.",
		"package demo",
		"",
		"import \"fmt\"",
		"",
		"type T struct{ a, b int }",
		"",
		"func (t *T) Sum(xs []int) (s int) {",
		"\tfor _, x := range xs {",
		"\t\tif x > 0x10 && t.a != 3 {",
		"\t\t\ts += x * 2 // add",
		"\t\t}",
		"\t}",
		"\tfmt.Println(\"sum:\", s, 1.5)",
		"\treturn s",
		"}",
		"",
	}
	var out []string
	size := 0
	for size < n {
		for _, l := range blk {
			out = append(out, l)
			size += len(l) + 1
		}
	}
	return out
}

// TestHighlightMiBTiming: highlighting 1 MiB takes under 1 s (D-67: twice
// that on CI). The UI runs it off its own goroutine.
func TestHighlightMiBTiming(t *testing.T) {
	if testing.Short() || raceEnabled || (os.Getenv("CI") != "" && os.Getenv("PAD_PERF") == "") {
		t.Skip("timing test")
	}
	limit := time.Second // D-69; twice that on CI
	if os.Getenv("CI") != "" {
		limit *= 2
	}
	lines := GoSource(1 << 20)
	lx := LexerFor(".go")
	lx.Highlight(1, GoSource(10000)) // warm up: compiles the lexer's regexps
	// Best of three: other packages' tests run alongside this one.
	var r *Result
	d := time.Hour
	for i := 0; i < 3; i++ {
		start := time.Now()
		r = lx.Highlight(1, lines)
		d = min(d, time.Since(start))
	}
	t.Logf("1 MiB (%d lines): %v", len(lines), d)
	if r.Skipped || r.At(8, 0) != Keyword {
		t.Fatal("not highlighted")
	}
	if d > limit {
		t.Errorf("took %v, limit %v", d, limit)
	}
}
