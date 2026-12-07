package lsp

import (
	"strings"
	"unicode/utf8"
)

// Document tracks what the server has been told about one document, so each
// flush can send only the difference. Text is given as the buffer's lines
// (no line endings). The server always sees the lines joined with "\n",
// whatever line ending the file has on disk, so positions never involve CR.
//
// Coalescing is the caller's: edits are cheap to batch, so call Change (or
// Client.Change) at most every 50 ms while typing, and once before any
// request that depends on the text. Document does no timing and is not safe
// for concurrent use.
type Document struct {
	URI        string
	LanguageID string

	version int32
	open    bool
	sent    []string // the lines the server has
	enc     Encoding
	caps    ServerCapabilities
}

// Version is the version of the last text sent (0 before Open).
func (d *Document) Version() int32 { return d.version }

// Open returns the didOpen parameters and records lines as sent. Versions
// start at 1.
func (d *Document) Open(lines []string) DidOpenParams {
	d.open = true
	d.version = 1
	d.sent = append(d.sent[:0], lines...)
	return DidOpenParams{TextDocument: TextDocumentItem{
		URI: d.URI, LanguageID: d.LanguageID, Version: d.version, Text: strings.Join(lines, "\n")}}
}

// Change returns the didChange parameters that bring the server from the last
// text sent to lines, and records lines as sent. ok is false (nothing to
// send, version unchanged) if the text is identical, the document is not
// open, or the server's sync kind is None.
//
// With incremental sync it is one ContentChange: the smallest single range
// that covers the difference between the common leading and trailing text.
// With full sync it is the whole text.
func (d *Document) Change(lines []string) (DidChangeParams, bool) {
	if !d.open || d.caps.Sync == SyncNone {
		return DidChangeParams{}, false
	}
	var ch ContentChange
	if d.caps.Sync == SyncFull {
		if equalLines(d.sent, lines) {
			return DidChangeParams{}, false
		}
		ch = ContentChange{Text: strings.Join(lines, "\n")}
	} else {
		var ok bool
		if ch, ok = diffLines(d.sent, lines, d.enc); !ok {
			return DidChangeParams{}, false
		}
	}
	d.version++
	d.sent = append(d.sent[:0], lines...)
	return DidChangeParams{
		TextDocument:   VersionedTextDocumentIdentifier{URI: d.URI, Version: d.version},
		ContentChanges: []ContentChange{ch},
	}, true
}

// Save returns the didSave parameters; ok is false if the server did not ask
// for save notifications or the document is not open. The text is included
// only when the server wants it.
func (d *Document) Save(lines []string) (DidSaveParams, bool) {
	if !d.open || !d.caps.SyncSave {
		return DidSaveParams{}, false
	}
	p := DidSaveParams{TextDocument: TextDocumentIdentifier{URI: d.URI}}
	if d.caps.SaveIncludeText {
		t := strings.Join(lines, "\n")
		p.Text = &t
	}
	return p, true
}

// Close returns the didClose parameters and marks the document closed.
func (d *Document) Close() DidCloseParams {
	d.open = false
	d.sent = nil
	return DidCloseParams{TextDocument: TextDocumentIdentifier{URI: d.URI}}
}

func equalLines(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] { // unchanged lines share their data: pointer check first
			return false
		}
	}
	return true
}

// diffLines builds the one incremental change that turns old into new.
// Both are never empty (a document has at least one, possibly empty, line).
func diffLines(old, new []string, enc Encoding) (ContentChange, bool) {
	if len(old) == 0 || len(new) == 0 {
		// Not a document shape PAD produces; send everything.
		return ContentChange{Text: strings.Join(new, "\n")}, true
	}
	// Common leading and trailing whole lines.
	p := 0
	for p < len(old) && p < len(new) && old[p] == new[p] {
		p++
	}
	if p == len(old) && p == len(new) {
		return ContentChange{}, false
	}
	s := 0
	for s < len(old)-p && s < len(new)-p && old[len(old)-1-s] == new[len(new)-1-s] {
		s++
	}
	// The changed region is old[p:len(old)-s] and new[p:len(new)-s]. A pure
	// insertion or deletion of lines leaves one side empty: widen both by a
	// neighbouring line so each side has text to anchor the range on.
	if p+s == len(old) || p+s == len(new) {
		if p > 0 {
			p--
		} else {
			s--
		}
	}
	oldText := strings.Join(old[p:len(old)-s], "\n")
	newText := strings.Join(new[p:len(new)-s], "\n")

	// Common bytes at the start and end of the region, kept on character
	// boundaries (a shared leading byte of two different characters is not
	// a shared character).
	cp := 0
	for cp < len(oldText) && cp < len(newText) && oldText[cp] == newText[cp] {
		cp++
	}
	for cp > 0 && (cp < len(oldText) && !utf8.RuneStart(oldText[cp]) || cp < len(newText) && !utf8.RuneStart(newText[cp])) {
		cp--
	}
	cs := 0
	for cs < len(oldText)-cp && cs < len(newText)-cp && oldText[len(oldText)-1-cs] == newText[len(newText)-1-cs] {
		cs++
	}
	for cs > 0 && (!utf8.RuneStart(oldText[len(oldText)-cs]) || !utf8.RuneStart(newText[len(newText)-cs])) {
		cs--
	}

	startLine, startCol := locate(oldText[:cp], p)
	endLine, endCol := locate(oldText[:len(oldText)-cs], p)
	return ContentChange{
		Range: &Range{
			Start: Position{Line: startLine, Character: ToLSP(old[startLine], startCol, enc)},
			End:   Position{Line: endLine, Character: ToLSP(old[endLine], endCol, enc)},
		},
		Text: newText[cp : len(newText)-cs],
	}, true
}

// locate returns the document line and byte column where text, which starts
// at the start of document line first, ends.
func locate(text string, first int) (line, col int) {
	n := strings.Count(text, "\n")
	return first + n, len(text) - (strings.LastIndexByte(text, '\n') + 1)
}
