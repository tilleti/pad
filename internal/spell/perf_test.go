package spell

import (
	"strings"
	"testing"
	"time"
)

// proseLines builds about n bytes of prose lines with a misspelling in each
// twentieth line.
func proseLines(n int) []string {
	base := "The quick brown fox jumps over the lazy dog while `code span` and https://example.com/a/b stay quiet, don't they? "
	var lines []string
	size, i := 0, 0
	for size < n {
		l := strings.Repeat(base, 1)
		if i%20 == 0 {
			l += "wrold"
		}
		lines = append(lines, l)
		size += len(l) + 1
		i++
	}
	return lines
}

func checkAll(c *Checker, lines []string) int {
	return len(c.Misspelled(ProseTokens(lines)))
}

func TestSpellCheckPerformance(t *testing.T) {
	c := NewChecker()
	t.Logf("first load of the word list: %v", LoadTime())
	big := proseLines(1 << 20)
	small := proseLines(10 << 10)
	checkAll(c, small) // warm up

	start := time.Now()
	n := checkAll(c, big)
	d := time.Since(start)
	t.Logf("1 MiB markdown: %d misspellings in %v", n, d)
	if d > 300*time.Millisecond*raceFactor {
		t.Errorf("1 MiB took %v (limit 300ms)", d)
	}
	best := time.Hour
	for i := 0; i < 5; i++ {
		start = time.Now()
		checkAll(c, small)
		if e := time.Since(start); e < best {
			best = e
		}
	}
	t.Logf("10 KB: %v", best)
	if best > 10*time.Millisecond*raceFactor {
		t.Errorf("10 KB took %v (limit 10ms)", best)
	}
	start = time.Now()
	c.Suggest("recieve")
	t.Logf("first suggestion (builds the index): %v", time.Since(start))
	start = time.Now()
	c.Suggest("wrold")
	t.Logf("next suggestion: %v", time.Since(start))
}
