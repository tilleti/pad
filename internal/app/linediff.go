package app

import "bytes"

// Line-based comparison of two texts, for Restore Previous Version (P3-6).
// Standard library only: lines are turned into small integers, the common
// start and end are cut off, and the middle is compared with the Myers
// algorithm, which is fast when the texts are alike (the usual case: a
// snapshot differs from the current text by a few edits).

// maxEditDistance caps the Myers search. Texts that differ by more lines than
// this get an estimate (see DiffCounts) instead of an exact count.
const maxEditDistance = 3000

// splitLines splits text at "\n" and drops a "\r" before it. "a\n" gives two
// lines ("a" and ""), like the buffer does.
func splitLines(text []byte) [][]byte {
	lines := bytes.Split(text, []byte("\n"))
	for i := 0; i < len(lines)-1; i++ {
		lines[i] = bytes.TrimSuffix(lines[i], []byte("\r"))
	}
	return lines
}

// internLines maps equal lines of a and b to equal integers.
func internLines(a, b [][]byte) (ia, ib []int) {
	ids := make(map[string]int, len(a)+len(b))
	conv := func(lines [][]byte) []int {
		out := make([]int, len(lines))
		for i, l := range lines {
			id, ok := ids[string(l)] // no allocation for a lookup
			if !ok {
				id = len(ids)
				ids[string(l)] = id
			}
			out[i] = id
		}
		return out
	}
	return conv(a), conv(b)
}

// trimCommon returns how many lines the two sequences share at the start (p)
// and, after that, at the end (s).
func trimCommon(a, b []int) (p, s int) {
	for p < len(a) && p < len(b) && a[p] == b[p] {
		p++
	}
	for s < len(a)-p && s < len(b)-p && a[len(a)-1-s] == b[len(b)-1-s] {
		s++
	}
	return p, s
}

// editDistance is the length of the shortest edit script (lines inserted plus
// lines deleted) turning a into b, or ok = false when it exceeds limit.
func editDistance(a, b []int, limit int) (d int, ok bool) {
	n, m := len(a), len(b)
	if n == 0 || m == 0 {
		return n + m, true
	}
	top := min(n+m, limit)
	off := top + 1
	v := make([]int, 2*top+3) // v[off+k]: furthest x reached on diagonal k
	for d := 0; d <= top; d++ {
		for k := -d; k <= d; k += 2 {
			var x int
			if k == -d || (k != d && v[off+k-1] < v[off+k+1]) {
				x = v[off+k+1] // step down: a line of b is inserted
			} else {
				x = v[off+k-1] + 1 // step right: a line of a is deleted
			}
			y := x - k
			for x < n && y < m && a[x] == b[y] {
				x++
				y++
			}
			v[off+k] = x
			if x >= n && y >= m {
				return d, true
			}
		}
	}
	return 0, false
}

// DiffCounts compares the current text with an older version and returns what
// restoring the version would do: added lines are in the version but not in
// the current text, removed lines are in the current text but not in the
// version. When the texts differ by more than maxEditDistance lines the
// result is an estimate (approx), taken by counting lines without order.
func DiffCounts(cur, ver []byte) (added, removed int, approx bool) {
	a, b := internLines(splitLines(cur), splitLines(ver))
	p, s := trimCommon(a, b)
	a, b = a[p:len(a)-s], b[p:len(b)-s]
	if d, ok := editDistance(a, b, maxEditDistance); ok {
		// added - removed = len(b) - len(a) and added + removed = d.
		return (d + len(b) - len(a)) / 2, (d - len(b) + len(a)) / 2, false
	}
	count := map[int]int{}
	for _, id := range a {
		count[id]++
	}
	for _, id := range b {
		if count[id] > 0 {
			count[id]--
		} else {
			added++
		}
	}
	for _, c := range count {
		removed += c
	}
	return added, removed, true
}

// Hunk is where a version first differs from the current text.
type Hunk struct {
	Line    int      // 0-based line of the first difference (same in both texts)
	Before  []string // up to ctx unchanged lines before it
	Removed []string // current-text lines the version does not have, from Line
	Added   []string // version lines the current text does not have, from Line
}

// FirstDiff finds the first difference between cur and ver. The Removed and
// Added lines are the whole differing stretch up to the next lines the two
// texts share at their ends, so they can be long: the caller shows a few.
// ok is false when the texts have the same lines.
func FirstDiff(cur, ver []byte, ctx int) (h Hunk, ok bool) {
	cl, vl := splitLines(cur), splitLines(ver)
	a, b := internLines(cl, vl)
	p, s := trimCommon(a, b)
	if p == len(a) && p == len(b) {
		return Hunk{}, false
	}
	h.Line = p
	for i := max(0, p-ctx); i < p; i++ {
		h.Before = append(h.Before, string(cl[i]))
	}
	for _, l := range cl[p : len(cl)-s] {
		h.Removed = append(h.Removed, string(l))
	}
	for _, l := range vl[p : len(vl)-s] {
		h.Added = append(h.Added, string(l))
	}
	return h, true
}
