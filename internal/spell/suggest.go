package spell

import (
	"sort"
	"strings"
)

// MaxSuggestions is the most suggestions Suggest returns.
const MaxSuggestions = 8

// cand is one dictionary word prepared for the distance scan.
type cand struct {
	word  string // as in the list
	lower []rune
	rank  uint8
	mask  uint32 // which letters a-z it has: a cheap filter
}

// index holds the candidates by length in letters.
type index struct {
	byLen [][]cand
}

func letterMask(r []rune) uint32 {
	var m uint32
	for _, c := range r {
		if c >= 'a' && c <= 'z' {
			m |= 1 << (c - 'a')
		} else {
			m |= 1 << 27 // any other character
		}
	}
	return m
}

func (l *List) index() *index {
	l.idxOnce.Do(func() {
		ix := &index{byLen: make([][]cand, 40)}
		for w, rank := range l.set {
			lr := []rune(strings.ToLower(w))
			if len(lr) >= len(ix.byLen) {
				continue
			}
			ix.byLen[len(lr)] = append(ix.byLen[len(lr)], cand{word: w, lower: lr, rank: rank, mask: letterMask(lr)})
		}
		l.idx = ix
	})
	return l.idx
}

// osa is the optimal string alignment distance (insert, delete, replace and
// swap of two neighbours each cost 1) between a and b, or max+1 when it is
// larger than max. trans reports that the best alignment used a swap.
func osa(a, b []rune, max int) (d int, trans bool) {
	la, lb := len(a), len(b)
	if la-lb > max || lb-la > max {
		return max + 1, false
	}
	// Three rows of distances plus three rows of "a swap was used".
	type cell struct {
		d int
		t bool
	}
	prev2 := make([]cell, lb+1)
	prev := make([]cell, lb+1)
	cur := make([]cell, lb+1)
	for j := 0; j <= lb; j++ {
		prev[j] = cell{j, false}
	}
	for i := 1; i <= la; i++ {
		cur[0] = cell{i, false}
		best := cur[0].d
		for j := 1; j <= lb; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			c := cell{prev[j-1].d + cost, prev[j-1].t}
			if v := prev[j].d + 1; v < c.d || v == c.d && !prev[j].t && c.t {
				c = cell{v, prev[j].t}
			}
			if v := cur[j-1].d + 1; v < c.d || v == c.d && !cur[j-1].t && c.t {
				c = cell{v, cur[j-1].t}
			}
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				if v := prev2[j-2].d + 1; v < c.d || v == c.d && !c.t {
					c = cell{v, true}
				}
			}
			cur[j] = c
			if c.d < best {
				best = c.d
			}
		}
		if best > max {
			return max + 1, false
		}
		prev2, prev, cur = prev, cur, prev2
	}
	if prev[lb].d > max {
		return max + 1, false
	}
	return prev[lb].d, prev[lb].t
}

type scored struct {
	text   string
	dist   int
	trans  bool
	proper bool
	rank   uint8
	first  bool // first letter differs
	dlen   int
}

// Suggest returns up to MaxSuggestions corrections for word, nearest first
// (edit distance up to 2: delete, insert, replace, swap), then the more
// common, then alphabetical. Capitalisation follows the word as typed.
// Words of the personal dictionary are candidates too.
func (c *Checker) Suggest(word string) []string {
	word = strings.ReplaceAll(word, "’", "'")
	lw := []rune(strings.ToLower(word))
	if len(lw) == 0 || len(lw) > 30 {
		return nil
	}
	kind := classify(word)
	wmask := letterMask(lw)
	maxd := 2
	if len(lw) <= 3 {
		maxd = 1 // short words match too many things at distance 2
		if len(lw) == 3 {
			maxd = 2
		}
	}
	var out []scored
	consider := func(cd cand) {
		x := wmask ^ cd.mask
		if popcount(x) > 2*maxd {
			return
		}
		d, tr := osa(lw, cd.lower, maxd)
		if d > maxd {
			return
		}
		out = append(out, scored{
			text: cd.word, dist: d, trans: tr,
			proper: cd.word != string(cd.lower) && kind == caseLower,
			rank:   cd.rank, first: lw[0] != cd.lower[0], dlen: abs(len(lw) - len(cd.lower)),
		})
	}
	ix := c.base().index()
	for n := len(lw) - maxd; n <= len(lw)+maxd; n++ {
		if n < 1 || n >= len(ix.byLen) {
			continue
		}
		for _, cd := range ix.byLen[n] {
			consider(cd)
		}
	}
	c.mu.RLock()
	for w := range c.personal {
		lr := []rune(strings.ToLower(w))
		if len(lr) > 0 {
			consider(cand{word: w, lower: lr, rank: 20, mask: letterMask(lr)})
		}
	}
	c.mu.RUnlock()

	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		switch {
		case a.dist != b.dist:
			return a.dist < b.dist
		case a.trans != b.trans:
			return a.trans
		case a.proper != b.proper:
			return !a.proper
		case a.rank != b.rank:
			return a.rank < b.rank
		case a.first != b.first:
			return !a.first
		case a.dlen != b.dlen:
			return a.dlen < b.dlen
		}
		return a.text < b.text
	})
	var res []string
	seen := map[string]bool{}
	for _, s := range out {
		t := adaptCase(s.text, kind)
		if seen[t] || t == word {
			continue
		}
		seen[t] = true
		res = append(res, t)
		if len(res) == MaxSuggestions {
			break
		}
	}
	return res
}

func adaptCase(w string, kind caseKind) string {
	switch kind {
	case caseTitle:
		return titleCase(w)
	case caseUpper:
		return strings.ToUpper(w)
	}
	return w
}

func popcount(x uint32) int {
	n := 0
	for ; x != 0; x &= x - 1 {
		n++
	}
	return n
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
