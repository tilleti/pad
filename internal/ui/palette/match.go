package palette

import (
	"slices"
	"sort"
	"strings"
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
	bonusWordPrefix  = 30 // the whole token appears contiguously at the start of a word
	bonusWholeWord   = 15 // ... and that word ends right after the token ("auth" in "auth flow")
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
	return ParseQuery(query).Match(text)
}

// Query is a parsed search query: space-separated tokens, all of which must
// match (see Match). Parse once with ParseQuery and reuse it for every
// candidate; the zero Query matches everything.
type Query struct {
	Tokens [][]rune // lower-cased tokens
	joined []rune   // the tokens joined by single spaces
}

// ParseQuery splits s on white space and lower-cases the tokens.
func ParseQuery(s string) Query {
	var q Query
	for _, f := range strings.Fields(s) {
		q.Tokens = append(q.Tokens, lowerRunes(f))
	}
	for i, tok := range q.Tokens {
		if i > 0 {
			q.joined = append(q.joined, ' ')
		}
		q.joined = append(q.joined, tok...)
	}
	return q
}

// Match scores text against every token. Each token is matched on its own
// (any order, any place in the text) and the scores add up; one token that
// does not match rejects the text. positions are the merged, sorted,
// de-duplicated rune indexes of all tokens' matches.
func (q Query) Match(text string) (score int, positions []int, ok bool) {
	if len(q.Tokens) == 0 {
		return 0, nil, true
	}
	t := []rune(text)
	if len(t) > maxMatchRunes {
		t = t[:maxMatchRunes]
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
	for _, tok := range q.Tokens {
		s, pos, ok := matchToken(tok, t, lt, bonus)
		if !ok {
			return 0, nil, false
		}
		score += s
		positions = append(positions, pos...)
	}
	if len(q.Tokens) > 1 {
		// Typing a multi-word title from its start ("select: line") still
		// beats the same words found elsewhere in the text.
		if len(lt) >= len(q.joined) && string(lt[:len(q.joined)]) == string(q.joined) {
			score += bonusWholePrefix
		}
		sort.Ints(positions)
		positions = slices.Compact(positions)
	}
	return score, positions, true
}

// matchToken is the matcher for one token q (lower-case) against a text given
// as runes t, lower-cased lt, with the per-rune position bonuses.
func matchToken(q, t, lt []rune, bonus []int) (score int, positions []int, ok bool) {
	if len(q) > len(t) {
		return 0, nil, false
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
	// A token that appears whole at the start of a word beats any scattered
	// or mid-word alignment: "auth" in "auth flow" or "my auth notes" beats
	// "a...u...th" and "oauth". Ending at the word's end beats a longer word
	// ("auth flow" above "authentication"). Starting at the very first rune is
	// typing a title from its start, so the command palette finds
	// "Select: Line" before "Select: Line End" (same bonus as before).
	bestJ, bestWhole := -1, false
	for j := 0; j+m <= n; j++ {
		if j > 0 && bonus[j] == 0 || string(lt[j:j+m]) != string(q) {
			continue
		}
		whole := j+m == n || !isAlnum(t[j+m])
		if bestJ < 0 || whole && !bestWhole {
			bestJ, bestWhole = j, whole
		}
		if whole {
			break
		}
	}
	if bestJ >= 0 {
		ps := bonusWordPrefix
		if bestWhole {
			ps += bonusWholeWord
		}
		if bestJ == 0 {
			ps += bonusWholePrefix
		}
		for i := 0; i < m; i++ {
			ps += scoreMatch + bonus[bestJ+i]
			if i > 0 {
				ps += bonusConsecutive
			}
		}
		if ps >= best {
			best = ps
			for i := range positions {
				positions[i] = bestJ + i
			}
		}
	}
	return best, positions, true
}

func isAlnum(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func lowerRunes(s string) []rune {
	r := []rune(s)
	for i := range r {
		r[i] = unicode.ToLower(r[i])
	}
	return r
}

func isWordStart(prev, cur rune) bool {
	if !isAlnum(prev) {
		return isAlnum(cur)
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
