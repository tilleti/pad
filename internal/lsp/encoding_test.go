package lsp

import (
	"testing"
	"unicode/utf8"
)

func TestEncodingConversion(t *testing.T) {
	// "a😀é中b": bytes a=1, 😀=4, é=2, 中=3, b=1 (11 bytes);
	// utf-16 units 1, 2, 1, 1, 1 (6 units).
	const line = "a😀é中b"
	tests := []struct {
		name    string
		line    string
		byteCol int
		utf16   int
		utf8    int
	}{
		{"empty line", "", 0, 0, 0},
		{"start", line, 0, 0, 0},
		{"after a", line, 1, 1, 1},
		{"after astral", line, 5, 3, 5},
		{"after e acute", line, 7, 4, 7},
		{"after cjk", line, 10, 5, 10},
		{"end", line, 11, 6, 11},
		{"past end clamps", line, 99, 6, 11},
		{"negative clamps", line, -3, 0, 0},
		{"inside astral snaps to its start", line, 3, 1, 3},
		{"inside e acute snaps to its start", line, 6, 3, 6},
		{"tab and spaces", "\t  x", 3, 3, 3},
		{"invalid byte counts as one unit", "a\xffb", 2, 2, 2},
		{"invalid lone continuation", "\x80\x80", 2, 2, 2},
		{"truncated sequence", "a\xf0\x9f", 3, 3, 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ToLSP(tc.line, tc.byteCol, UTF16); got != tc.utf16 {
				t.Errorf("ToLSP utf-16 = %d, want %d", got, tc.utf16)
			}
			if got := ToLSP(tc.line, tc.byteCol, UTF8); got != tc.utf8 {
				t.Errorf("ToLSP utf-8 = %d, want %d", got, tc.utf8)
			}
		})
	}
}

func TestFromLSP(t *testing.T) {
	const line = "a😀é中b"
	tests := []struct {
		name  string
		line  string
		unit  int
		enc   Encoding
		wants int
	}{
		{"utf16 start", line, 0, UTF16, 0},
		{"utf16 after a", line, 1, UTF16, 1},
		{"utf16 inside surrogate pair snaps back", line, 2, UTF16, 1},
		{"utf16 after astral", line, 3, UTF16, 5},
		{"utf16 after e acute", line, 4, UTF16, 7},
		{"utf16 after cjk", line, 5, UTF16, 10},
		{"utf16 end", line, 6, UTF16, 11},
		{"utf16 past end clamps", line, 60, UTF16, 11},
		{"utf16 negative", line, -1, UTF16, 0},
		{"utf16 empty", "", 5, UTF16, 0},
		{"utf8 mid line", line, 5, UTF8, 5},
		{"utf8 past end clamps", line, 60, UTF8, 11},
		{"utf8 negative", line, -1, UTF8, 0},
		{"utf16 invalid byte", "a\xffb", 2, UTF16, 2},
	}
	for _, tc := range tests {
		if got := FromLSP(tc.line, tc.unit, tc.enc); got != tc.wants {
			t.Errorf("%s: FromLSP(%q, %d, %v) = %d, want %d", tc.name, tc.line, tc.unit, tc.enc, got, tc.wants)
		}
	}
}

func TestCRIsNotSpecial(t *testing.T) {
	// PAD lines never contain the line ending, so a CR here would be real
	// text; a column past the end of the line (where a CRLF would have been)
	// clamps to the line end instead of pointing into the ending.
	if got := FromLSP("abc", 4, UTF16); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
	if got := ToLSP("abc", 4, UTF16); got != 3 {
		t.Errorf("got %d, want 3", got)
	}
}

func TestParseEncoding(t *testing.T) {
	for in, want := range map[string]Encoding{"utf-8": UTF8, "utf-16": UTF16, "": UTF16, "utf-32": UTF16} {
		if got := ParseEncoding(in); got != want {
			t.Errorf("ParseEncoding(%q) = %v, want %v", in, got, want)
		}
	}
	if UTF8.String() != "utf-8" || UTF16.String() != "utf-16" {
		t.Error("String")
	}
}

// For any line and column, both directions stay in range, land on character
// starts, never move forward past the input, and agree with each other.
func checkConversion(t *testing.T, line string, col int) {
	t.Helper()
	for _, enc := range []Encoding{UTF16, UTF8} {
		u := ToLSP(line, col, enc)
		if u < 0 {
			t.Fatalf("negative result")
		}
		b := FromLSP(line, u, enc)
		clamped := min(max(col, 0), len(line))
		if b < 0 || b > clamped {
			t.Fatalf("%v: FromLSP(ToLSP(%d)) = %d out of [0,%d] for %q", enc, col, b, clamped, line)
		}
		// A column on a character boundary round trips exactly.
		if enc == UTF16 && (clamped == len(line) || clamped == 0 || utf8.RuneStart(line[clamped])) {
			if b != clamped {
				t.Fatalf("utf-16 round trip of boundary %d gave %d for %q", clamped, b, line)
			}
		}
		if enc == UTF8 && b != clamped {
			t.Fatalf("utf-8 round trip %d gave %d", clamped, b)
		}
		// Idempotent: converting again changes nothing.
		if ToLSP(line, b, enc) != u {
			t.Fatalf("%v: not idempotent for %q col %d", enc, line, col)
		}
		// Monotonic in the server unit.
		if FromLSP(line, u+1, enc) < b {
			t.Fatalf("%v: FromLSP not monotonic", enc)
		}
	}
}

func FuzzEncodingConversion(f *testing.F) {
	f.Add("a😀é中b", 5)
	f.Add("", 0)
	f.Add("a\xffb\xf0\x9f", 3)
	f.Add("\x80\xc0\xaf", 2)
	f.Add("tab\there", -1)
	f.Fuzz(func(t *testing.T, line string, col int) {
		checkConversion(t, line, col)
	})
}

func TestEncodingConversionExhaustive(t *testing.T) {
	for _, line := range []string{"", "abc", "a😀é中b", "😀😀", "a\xffb", "\xf0\x9f\x98", "é\xcc\x81"} {
		for col := -2; col <= len(line)+2; col++ {
			checkConversion(t, line, col)
		}
	}
}
