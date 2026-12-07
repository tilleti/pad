package lsp

import (
	"strings"
	"testing"
)

func newTestDoc(sync SyncKind, enc Encoding, lines ...string) *Document {
	d := &Document{URI: "file:///t.go", LanguageID: "go", enc: enc, caps: ServerCapabilities{Sync: sync, SyncSave: true}}
	d.Open(lines)
	return d
}

func rng(sl, sc, el, ec int) *Range {
	return &Range{Position{sl, sc}, Position{el, ec}}
}

func TestDocumentIncrementalChanges(t *testing.T) {
	tests := []struct {
		name      string
		enc       Encoding
		old, new  []string
		wantRange *Range
		wantText  string
		wantNone  bool
	}{
		{"identical", UTF16, []string{"a", "b"}, []string{"a", "b"}, nil, "", true},
		{"insert char", UTF16, []string{"abc"}, []string{"abXc"}, rng(0, 2, 0, 2), "X", false},
		{"delete char", UTF16, []string{"abc"}, []string{"ac"}, rng(0, 1, 0, 2), "", false},
		{"replace char", UTF16, []string{"abc"}, []string{"aZc"}, rng(0, 1, 0, 2), "Z", false},
		{"append to line", UTF16, []string{"abc"}, []string{"abcd"}, rng(0, 3, 0, 3), "d", false},
		{"split line", UTF16, []string{"abcd"}, []string{"ab", "cd"}, rng(0, 2, 0, 2), "\n", false},
		{"join lines", UTF16, []string{"ab", "cd"}, []string{"abcd"}, rng(0, 2, 1, 0), "", false},
		{"insert line between", UTF16, []string{"a", "c"}, []string{"a", "b", "c"}, rng(0, 1, 0, 1), "\nb", false},
		{"delete middle line", UTF16, []string{"a", "b", "c"}, []string{"a", "c"}, rng(0, 1, 1, 1), "", false},
		{"insert line at start", UTF16, []string{"b"}, []string{"a", "b"}, rng(0, 0, 0, 0), "a\n", false},
		{"delete first line", UTF16, []string{"a", "b"}, []string{"b"}, rng(0, 0, 1, 0), "", false},
		{"append line at end", UTF16, []string{"a"}, []string{"a", "b"}, rng(0, 1, 0, 1), "\nb", false},
		{"delete last line", UTF16, []string{"a", "b"}, []string{"a"}, rng(0, 1, 1, 1), "", false},
		{"clear everything", UTF16, []string{"a", "b"}, []string{""}, rng(0, 0, 1, 1), "", false},
		{"fill empty doc", UTF16, []string{""}, []string{"x", "y"}, rng(0, 0, 0, 0), "x\ny", false},
		{"multi-line replace", UTF16, []string{"a1", "b2", "c3", "d4"}, []string{"a1", "X", "d4"}, rng(1, 0, 2, 2), "X", false},
		{"two distant edits become one span", UTF16, []string{"a", "b", "c", "d"}, []string{"A", "b", "c", "D"}, rng(0, 0, 3, 1), "A\nb\nc\nD", false},
		{"utf-16 column after astral", UTF16, []string{"😀b"}, []string{"😀Xb"}, rng(0, 2, 0, 2), "X", false},
		{"utf-8 column after astral", UTF8, []string{"😀b"}, []string{"😀Xb"}, rng(0, 4, 0, 4), "X", false},
		{"never splits a character", UTF16, []string{"é"}, []string{"è"}, rng(0, 0, 0, 1), "è", false}, // é=c3a9, è=c3a8: shared lead byte
		{"never splits an astral character", UTF16, []string{"😀"}, []string{"😁"}, rng(0, 0, 0, 2), "😁", false},
		{"utf-8 never splits a character", UTF8, []string{"é"}, []string{"è"}, rng(0, 0, 0, 2), "è", false},
		{"repeated text picks leftmost start", UTF16, []string{"aaa"}, []string{"aaaa"}, rng(0, 3, 0, 3), "a", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			d := newTestDoc(SyncIncremental, tc.enc, tc.old...)
			p, ok := d.Change(tc.new)
			if ok == tc.wantNone {
				t.Fatalf("ok = %v", ok)
			}
			if tc.wantNone {
				if d.Version() != 1 {
					t.Fatalf("version changed to %d", d.Version())
				}
				return
			}
			if len(p.ContentChanges) != 1 {
				t.Fatalf("%d changes", len(p.ContentChanges))
			}
			ch := p.ContentChanges[0]
			if ch.Range == nil || *ch.Range != *tc.wantRange || ch.Text != tc.wantText {
				t.Fatalf("got %+v text %q, want %+v text %q", ch.Range, ch.Text, tc.wantRange, tc.wantText)
			}
			if p.TextDocument.Version != 2 || d.Version() != 2 {
				t.Fatalf("version %d", p.TextDocument.Version)
			}
		})
	}
}

func TestDocumentFullSync(t *testing.T) {
	d := newTestDoc(SyncFull, UTF16, "a", "b")
	if _, ok := d.Change([]string{"a", "b"}); ok {
		t.Fatal("unchanged text must not be sent")
	}
	p, ok := d.Change([]string{"a", "x", "b"})
	if !ok || len(p.ContentChanges) != 1 || p.ContentChanges[0].Range != nil || p.ContentChanges[0].Text != "a\nx\nb" {
		t.Fatalf("got %+v", p)
	}
}

func TestDocumentSyncNoneAndNotOpen(t *testing.T) {
	d := newTestDoc(SyncNone, UTF16, "a")
	if _, ok := d.Change([]string{"b"}); ok {
		t.Fatal("sync none must send nothing")
	}
	d2 := &Document{caps: ServerCapabilities{Sync: SyncFull}}
	if _, ok := d2.Change([]string{"b"}); ok {
		t.Fatal("not open must send nothing")
	}
	if _, ok := d2.Save(nil); ok {
		t.Fatal("not open: no save")
	}
}

func TestDocumentVersionsIncreaseAndCloseReopen(t *testing.T) {
	d := newTestDoc(SyncIncremental, UTF16, "a")
	last := d.Version()
	for _, s := range []string{"ab", "abc", "ab", "x"} {
		p, ok := d.Change([]string{s})
		if !ok || p.TextDocument.Version != last+1 {
			t.Fatalf("version %d after %d", p.TextDocument.Version, last)
		}
		last = p.TextDocument.Version
	}
	d.Close()
	if _, ok := d.Change([]string{"zzz"}); ok {
		t.Fatal("closed document must send nothing")
	}
	op := d.Open([]string{"fresh"})
	if op.TextDocument.Version != 1 || op.TextDocument.Text != "fresh" {
		t.Fatalf("reopen: %+v", op)
	}
}

func TestDocumentOpenText(t *testing.T) {
	d := &Document{URI: "u", LanguageID: "python"}
	p := d.Open([]string{"a", "", "b", ""}) // text "a\n\nb\n"
	if p.TextDocument.Text != "a\n\nb\n" || p.TextDocument.LanguageID != "python" || p.TextDocument.URI != "u" {
		t.Fatalf("%+v", p)
	}
}

func TestDocumentDoesNotAliasCallerSlice(t *testing.T) {
	lines := []string{"a", "b"}
	d := newTestDoc(SyncIncremental, UTF16, lines...)
	lines[0] = "CHANGED" // the caller reuses its slice
	p, ok := d.Change(lines)
	if !ok || p.ContentChanges[0].Text != "CHANGED" {
		t.Fatalf("%+v %v", p, ok)
	}
}

func TestDocumentSave(t *testing.T) {
	d := newTestDoc(SyncFull, UTF16, "a", "b")
	p, ok := d.Save([]string{"a", "b"})
	if !ok || p.Text != nil {
		t.Fatalf("%+v %v", p, ok)
	}
	d.caps.SaveIncludeText = true
	p, _ = d.Save([]string{"a", "b"})
	if p.Text == nil || *p.Text != "a\nb" {
		t.Fatalf("%+v", p)
	}
	d.caps.SyncSave = false
	if _, ok := d.Save(nil); ok {
		t.Fatal("server did not ask for save")
	}
}

func TestLongLinesDiffIsLinear(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	d := newTestDoc(SyncIncremental, UTF16, long, "tail")
	p, ok := d.Change([]string{long + "y", "tail"})
	if !ok || p.ContentChanges[0].Text != "y" {
		t.Fatalf("%v", ok)
	}
}
