package lsp

// BytePos is a position in PAD's terms: a zero-based line and a UTF-8 byte
// column within it. It has the same shape as buffer.Pos.
type BytePos struct{ Line, Col int }

// ByteRange is a half-open span in PAD's terms.
type ByteRange struct{ Start, End BytePos }

// PosToBytes converts a server position to a byte position in the text given
// as lines (the text the server's position refers to). A line past the end
// clamps to the end of the last line; a column past the end of a line clamps
// to the end of that line.
func PosToBytes(lines []string, p Position, enc Encoding) BytePos {
	if len(lines) == 0 {
		return BytePos{}
	}
	if p.Line < 0 {
		return BytePos{}
	}
	if p.Line >= len(lines) {
		last := len(lines) - 1
		return BytePos{Line: last, Col: len(lines[last])}
	}
	return BytePos{Line: p.Line, Col: FromLSP(lines[p.Line], p.Character, enc)}
}

// RangeToBytes converts a server range; see PosToBytes.
func RangeToBytes(lines []string, r Range, enc Encoding) ByteRange {
	return ByteRange{Start: PosToBytes(lines, r.Start, enc), End: PosToBytes(lines, r.End, enc)}
}

// BytesToPos converts a byte position in lines to the server's unit.
func BytesToPos(lines []string, p BytePos, enc Encoding) Position {
	if p.Line < 0 || p.Line >= len(lines) {
		return Position{Line: max(p.Line, 0)}
	}
	return Position{Line: p.Line, Character: ToLSP(lines[p.Line], p.Col, enc)}
}
