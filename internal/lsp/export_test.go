package lsp

// NewTestDocument returns an open incremental-sync Document holding lines,
// for tests in package lsp_test that need no server.
func NewTestDocument(enc Encoding, lines []string) *Document {
	d := &Document{URI: "file:///fuzz", LanguageID: "text", enc: enc, caps: ServerCapabilities{Sync: SyncIncremental}}
	d.Open(lines)
	return d
}
