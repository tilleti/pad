package buffer

import "testing"

func TestWordAt(t *testing.T) {
	tests := []struct {
		name     string
		line     string
		col      int
		from, to int
	}{
		{"inside a word", "foo bar_baz qux", 6, 4, 11},
		{"start of a word", "foo bar", 4, 4, 7},
		{"on a blank run", "a   b", 2, 1, 4},
		{"on punctuation", "a+=b", 1, 1, 3},
		{"end of line uses the run before", "foo bar", 7, 4, 7},
		{"empty line", "", 0, 0, 0},
		{"wide characters", "日本 x", 3, 0, 6},
		{"mid-cluster snaps down", "éx", 1, 0, 4},
	}
	for _, tc := range tests {
		b, err := New([]byte(tc.line))
		if err != nil {
			t.Fatal(err)
		}
		from, to := b.WordAt(Pos{Line: 0, Col: tc.col})
		if from.Col != tc.from || to.Col != tc.to {
			t.Errorf("%s: WordAt(%d) = %d..%d, want %d..%d", tc.name, tc.col, from.Col, to.Col, tc.from, tc.to)
		}
	}
}
