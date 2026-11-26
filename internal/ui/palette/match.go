package palette

import (
	"sort"
	"unicode"
)

// Scoring constants. Every matched rune scores scoreMatch; the bonuses below
// reward the matches people mean when they type a short query.
const (
	scoreMatch       = 1
	bonusConsecutive = 5  // matched rune directly follows the previous match
	bonusWordStart   = 8  // matched rune starts a word (after a non-alphanumeric, or a camelCase hump)
	bonusPrefix      = 12 // matched rune is the first rune of the text (beats word start)
	penaltyGap       = 1  // per unmatched rune skipped between two matches
	bonusWholePrefix = 20 // the text starts with the whole query (typing a title from the start)
	maxMatchRunes    = 256
)

const negInf = -1 << 30

// Match reports whether query is a case-insensitive subsequence of text and
// how well it matches. positions are the rune indexes in text of the best
// alignment, in increasing order. An empty query matches everything with
// score 0 and no positions.
//
// Ranking rules, in order of effect:
//  1. a first-rune match beats a word-start match, which beats a mid-word match;
//  2. consecutive runs beat scattered matches;
//  3. each skipped rune between matches costs a little.
//
// The score is the best over all alignments (dynamic programming), so
// "sa" matches "Save As" at S-a (prefix plus run) rather than S...A.
// Callers break ties on shorter text (see Filter). Only the first 256 runes
// of text are considered.
func Match(query, text string) (score int, positions []int, ok bool) {
	q := lowerRunes(query)
	if len(q) == 0 {
		return 0, nil, true
	}
	t := []rune(text)
	if len(t) > maxMatchRunes {
		t = t[:maxMatchRunes]
	}
	if len(q) > len(t) {
		return 0, nil, false
	}
	lt := make([]rune, len(t))
	for i, r := range t {
		lt[i] = unicode.ToLower(r)
	}
	bonus := make([]int, len(t))
	for j := range t {
		switch {
		case j == 0:
			bonus[j] = bonusPrefix
		case isWordStart(t[j-1], t[j]):
			bonus[j] = bonusWordStart
		}
	}

	// dp[i][j]: best score with q[i] matched at t[j]; from[i][j]: the t index
	// of q[i-1]'s match in that alignment.
	n, m := len(t), len(q)
	dp := make([][]int, m)
	from := make([][]int, m)
	for i := range dp {
		dp[i] = make([]int, n)
		from[i] = make([]int, n)
		for j := range dp[i] {
			dp[i][j] = negInf
			from[i][j] = -1
		}
	}
	for j := 0; j < n; j++ {
		if lt[j] == q[0] {
			dp[0][j] = scoreMatch + bonus[j]
		}
	}
	for i := 1; i < m; i++ {
		for j := i; j < n; j++ {
			if lt[j] != q[i] {
				continue
			}
			for k := i - 1; k < j; k++ {
				if dp[i-1][k] == negInf {
					continue
				}
				s := dp[i-1][k] + scoreMatch + bonus[j] - penaltyGap*(j-k-1)
				if k == j-1 {
					s += bonusConsecutive
				}
				if s > dp[i][j] {
					dp[i][j], from[i][j] = s, k
				}
			}
		}
	}
	best, bj := negInf, -1
	for j := 0; j < n; j++ {
		if dp[m-1][j] > best {
			best, bj = dp[m-1][j], j
		}
	}
	if bj < 0 {
		return 0, nil, false
	}
	positions = make([]int, m)
	for i, j := m-1, bj; i >= 0; i-- {
		positions[i] = j
		j = from[i][j]
	}
	// Typing a title from its start must find it, even when a later word
	// start scores a little higher for the last rune ("Select: Line" vs
	// "Select: Line End"): score the plain prefix alignment and prefer it.
	if string(lt[:m]) == string(q) {
		ps := bonusWholePrefix
		for j := 0; j < m; j++ {
			ps += scoreMatch + bonus[j]
			if j > 0 {
				ps += bonusConsecutive
			}
		}
		if ps >= best {
			best = ps
			for i := range positions {
				positions[i] = i
			}
		}
	}
	return best, positions, true
}

func lowerRunes(s string) []rune {
	r := []rune(s)
	for i := range r {
		r[i] = unicode.ToLower(r[i])
	}
	return r
}

func isWordStart(prev, cur rune) bool {
	if !unicode.IsLetter(prev) && !unicode.IsDigit(prev) {
		return unicode.IsLetter(cur) || unicode.IsDigit(cur)
	}
	return unicode.IsLower(prev) && unicode.IsUpper(cur)
}

// Filter returns the items whose Title matches query, best first. Ties go to
// the shorter title, then to the original order. An empty query returns the
// items unchanged.
func Filter(items []Item, query string) []Item {
	if query == "" {
		return append([]Item(nil), items...)
	}
	type scored struct {
		it    Item
		score int
		n     int
	}
	var hits []scored
	for _, it := range items {
		if s, _, ok := Match(query, it.Title); ok {
			hits = append(hits, scored{it, s, len([]rune(it.Title))})
		}
	}
	// SliceStable keeps the original order among equal elements.
	sort.SliceStable(hits, func(a, b int) bool {
		if hits[a].score != hits[b].score {
			return hits[a].score > hits[b].score
		}
		return hits[a].n < hits[b].n
	})
	out := make([]Item, len(hits))
	for i, h := range hits {
		out[i] = h.it
	}
	return out
}
