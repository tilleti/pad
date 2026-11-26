package pool

// TitleOf returns the title of a scratch whose text is data: its first
// non-empty line, trimmed, at most 80 runes (D-15), or "(empty)". Only the
// start of data is looked at, so it can be given a whole file.
func TitleOf(data []byte) string {
	return titleOf(data[:min(len(data), titleBytes)])
}
