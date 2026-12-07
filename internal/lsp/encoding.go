package lsp

import "unicode/utf8"

// Encoding is how a language server counts the characters of a line.
type Encoding int

const (
	// UTF16 counts UTF-16 code units: the LSP default.
	UTF16 Encoding = iota
	// UTF8 counts bytes.
	UTF8
)

// ParseEncoding maps a positionEncoding value from the server. Anything
// other than "utf-8" (including no answer) is UTF-16, the protocol default.
func ParseEncoding(s string) Encoding {
	if s == "utf-8" {
		return UTF8
	}
	return UTF16
}

func (e Encoding) String() string {
	if e == UTF8 {
		return "utf-8"
	}
	return "utf-16"
}

// PAD positions are a line and a UTF-8 byte column; the line text has no line
// ending (CR LF is never part of a line). The functions below convert the
// column of one line. Out-of-range input is clamped, never an error. Invalid
// UTF-8 bytes count as one UTF-16 unit each (like U+FFFD).

func units16(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

// ToLSP converts a byte column in line to the server's unit. A column inside
// a character snaps to that character's start; one past the end clamps to the
// line's end.
func ToLSP(line string, byteCol int, enc Encoding) int {
	if byteCol < 0 {
		byteCol = 0
	}
	if byteCol > len(line) {
		byteCol = len(line)
	}
	if enc == UTF8 {
		return byteCol
	}
	n := 0
	for i := 0; i < byteCol; {
		r, size := utf8.DecodeRuneInString(line[i:])
		if i+size > byteCol {
			break
		}
		n += units16(r)
		i += size
	}
	return n
}

// FromLSP converts a server column in line to a byte column. A column inside
// a surrogate pair snaps to the start of the character; one past the end
// clamps to len(line).
func FromLSP(line string, unit int, enc Encoding) int {
	if unit < 0 {
		unit = 0
	}
	if enc == UTF8 {
		if unit > len(line) {
			return len(line)
		}
		return unit
	}
	n := 0
	for i := 0; i < len(line); {
		r, size := utf8.DecodeRuneInString(line[i:])
		u := units16(r)
		if n+u > unit {
			return i
		}
		n += u
		i += size
	}
	return len(line)
}
