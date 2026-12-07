package lsp

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestServerCapabilitiesParsing(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want ServerCapabilities
	}{
		{"empty", `{}`, ServerCapabilities{}},
		{"sync number full", `{"textDocumentSync":1}`, ServerCapabilities{Sync: SyncFull}},
		{"sync number incremental", `{"textDocumentSync":2}`, ServerCapabilities{Sync: SyncIncremental}},
		{"sync number none", `{"textDocumentSync":0}`, ServerCapabilities{}},
		{"sync number out of range", `{"textDocumentSync":9}`, ServerCapabilities{}},
		{"sync object", `{"textDocumentSync":{"openClose":true,"change":2,"save":true}}`,
			ServerCapabilities{Sync: SyncIncremental, SyncSave: true}},
		{"sync object save options", `{"textDocumentSync":{"change":1,"save":{"includeText":true}}}`,
			ServerCapabilities{Sync: SyncFull, SyncSave: true, SaveIncludeText: true}},
		{"sync object without save", `{"textDocumentSync":{"openClose":true,"change":2}}`,
			ServerCapabilities{Sync: SyncIncremental}},
		{"sync null", `{"textDocumentSync":null}`, ServerCapabilities{}},
		{"providers as bool", `{"hoverProvider":true,"definitionProvider":true,"diagnosticProvider":false}`,
			ServerCapabilities{HoverProvider: true, DefinitionProvider: true}},
		{"providers as objects", `{"hoverProvider":{"workDoneProgress":true},"definitionProvider":{},"diagnosticProvider":{"interFileDependencies":true,"workspaceDiagnostics":false}}`,
			ServerCapabilities{HoverProvider: true, DefinitionProvider: true, DiagnosticProvider: true}},
		{"completion object", `{"completionProvider":{"triggerCharacters":[".",":"],"resolveProvider":true}}`,
			ServerCapabilities{CompletionProvider: true, CompletionTriggers: []string{".", ":"}}},
		{"completion without triggers", `{"completionProvider":{}}`, ServerCapabilities{CompletionProvider: true}},
		{"completion null", `{"completionProvider":null}`, ServerCapabilities{}},
		{"position encoding", `{"positionEncoding":"utf-8"}`, ServerCapabilities{PositionEncoding: "utf-8"}},
		{"unknown fields ignored", `{"semanticTokensProvider":{"legend":{}},"experimental":1}`, ServerCapabilities{}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var got ServerCapabilities
			if err := json.Unmarshal([]byte(tc.in), &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v\nwant %+v", got, tc.want)
			}
		})
	}
	var bad ServerCapabilities
	if err := json.Unmarshal([]byte(`{"textDocumentSync":"x"}`), &bad); err == nil {
		t.Error("a string sync kind should be an error")
	}
}

func TestDefaultClientCapabilities(t *testing.T) {
	b, err := json.Marshal(DefaultClientCapabilities())
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	json.Unmarshal(b, &m)
	enc := m["general"].(map[string]any)["positionEncodings"].([]any)
	if len(enc) != 2 || enc[0] != "utf-8" || enc[1] != "utf-16" {
		t.Errorf("positionEncodings = %v", enc)
	}
	td := m["textDocument"].(map[string]any)
	item := td["completion"].(map[string]any)["completionItem"].(map[string]any)
	if v, ok := item["snippetSupport"]; !ok || v != false {
		t.Errorf("snippetSupport must be sent as false, got %v", v)
	}
	if got := td["hover"].(map[string]any)["contentFormat"]; !reflect.DeepEqual(got, []any{"markdown", "plaintext"}) {
		t.Errorf("hover contentFormat = %v", got)
	}
}

func TestHoverText(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"markup markdown", `{"contents":{"kind":"markdown","value":"**bold**"}}`, "**bold**"},
		{"markup plaintext", `{"contents":{"kind":"plaintext","value":"plain"}}`, "plain"},
		{"marked string", `{"contents":"text"}`, "text"},
		{"marked string with language", `{"contents":{"language":"go","value":"func f()"}}`, "```go\nfunc f()\n```"},
		{"array", `{"contents":["one",{"language":"go","value":"x"},{"kind":"markdown","value":"two"}]}`, "one\n\n```go\nx\n```\n\ntwo"},
		{"empty array", `{"contents":[]}`, ""},
		{"range ignored", `{"contents":"a","range":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}}}`, "a"},
	}
	for _, tc := range tests {
		var h Hover
		if err := json.Unmarshal([]byte(tc.in), &h); err != nil {
			t.Fatal(tc.name, err)
		}
		if got := h.Text(); got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	var nilHover *Hover
	if nilHover.Text() != "" {
		t.Error("nil hover")
	}
}

func TestParseLocations(t *testing.T) {
	loc := `{"uri":"file:///a.go","range":{"start":{"line":1,"character":2},"end":{"line":1,"character":5}}}`
	link := `{"originSelectionRange":{"start":{"line":0,"character":0},"end":{"line":0,"character":1}},"targetUri":"file:///b.go","targetRange":{"start":{"line":9,"character":0},"end":{"line":20,"character":0}},"targetSelectionRange":{"start":{"line":9,"character":5},"end":{"line":9,"character":8}}}`
	linkNoSel := `{"targetUri":"file:///c.go","targetRange":{"start":{"line":3,"character":0},"end":{"line":4,"character":0}}}`
	a := Location{URI: "file:///a.go", Range: Range{Position{1, 2}, Position{1, 5}}}
	b := Location{URI: "file:///b.go", Range: Range{Position{9, 5}, Position{9, 8}}}
	c := Location{URI: "file:///c.go", Range: Range{Position{3, 0}, Position{4, 0}}}
	tests := []struct {
		name, in string
		want     []Location
	}{
		{"null", `null`, nil},
		{"absent", ``, nil},
		{"empty array", `[]`, []Location{}},
		{"single location", loc, []Location{a}},
		{"single link", link, []Location{b}},
		{"link without selection range", linkNoSel, []Location{c}},
		{"array of locations", `[` + loc + `,` + loc + `]`, []Location{a, a}},
		{"array of links", `[` + link + `]`, []Location{b}},
		{"mixed array", `[` + loc + `,` + link + `,` + linkNoSel + `]`, []Location{a, b, c}},
	}
	for _, tc := range tests {
		got, err := ParseLocations(json.RawMessage(tc.in))
		if err != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %+v, %v; want %+v", tc.name, got, err, tc.want)
		}
	}
	if _, err := ParseLocations(json.RawMessage(`"nope"`)); err == nil {
		t.Error("a string is not a location")
	}
}

func TestParseCompletion(t *testing.T) {
	t.Run("null", func(t *testing.T) {
		r, err := ParseCompletion(json.RawMessage(`null`))
		if err != nil || len(r.Items) != 0 || r.IsIncomplete {
			t.Fatal(r, err)
		}
	})
	t.Run("array", func(t *testing.T) {
		r, err := ParseCompletion(json.RawMessage(`[{"label":"a","kind":3},{"label":"b","insertText":"bb"}]`))
		if err != nil || len(r.Items) != 2 || r.Items[0].Kind != 3 || r.Items[1].InsertText != "bb" || r.IsIncomplete {
			t.Fatal(r, err)
		}
	})
	t.Run("list incomplete", func(t *testing.T) {
		r, err := ParseCompletion(json.RawMessage(`{"isIncomplete":true,"items":[{"label":"x"}]}`))
		if err != nil || !r.IsIncomplete || len(r.Items) != 1 {
			t.Fatal(r, err)
		}
	})
	t.Run("textEdit and additional edits", func(t *testing.T) {
		r, err := ParseCompletion(json.RawMessage(`{"items":[{"label":"Println","textEdit":{"range":{"start":{"line":2,"character":4},"end":{"line":2,"character":6}},"newText":"Println"},"additionalTextEdits":[{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"newText":"import \"fmt\"\n"}],"insertTextFormat":1,"documentation":{"kind":"markdown","value":"doc"}}]}`))
		if err != nil {
			t.Fatal(err)
		}
		it := r.Items[0]
		if rg := it.TextEdit.EditRange(); rg == nil || rg.Start.Character != 4 || it.TextEdit.NewText != "Println" {
			t.Errorf("textEdit: %+v", it.TextEdit)
		}
		if len(it.AdditionalTextEdits) != 1 || it.AdditionalTextEdits[0].NewText != "import \"fmt\"\n" {
			t.Errorf("additional: %+v", it.AdditionalTextEdits)
		}
	})
	t.Run("insert replace edit", func(t *testing.T) {
		r, err := ParseCompletion(json.RawMessage(`[{"label":"x","textEdit":{"newText":"x","insert":{"start":{"line":0,"character":1},"end":{"line":0,"character":2}},"replace":{"start":{"line":0,"character":1},"end":{"line":0,"character":4}}}}]`))
		if err != nil {
			t.Fatal(err)
		}
		if rg := r.Items[0].TextEdit.EditRange(); rg == nil || rg.End.Character != 4 {
			t.Errorf("want the replace range, got %+v", rg)
		}
	})
	if _, err := ParseCompletion(json.RawMessage(`"x"`)); err == nil {
		t.Error("a string is not a completion answer")
	}
	var none *ItemTextEdit
	if none.EditRange() != nil {
		t.Error("nil edit has no range")
	}
}

func TestWireShapes(t *testing.T) {
	// initialize with unknown root: processId and rootUri are sent as null,
	// workspaceFolders as null.
	b, _ := json.Marshal(InitializeParams{Capabilities: DefaultClientCapabilities()})
	var m map[string]json.RawMessage
	json.Unmarshal(b, &m)
	for _, k := range []string{"processId", "rootUri", "workspaceFolders"} {
		if string(m[k]) != "null" {
			t.Errorf("%s = %s, want null", k, m[k])
		}
	}
	// didChange: a full-text change has no range key.
	b, _ = json.Marshal(ContentChange{Text: "x"})
	if string(b) != `{"text":"x"}` {
		t.Errorf("full change: %s", b)
	}
	// A range change keeps zero positions (omitempty must not drop them).
	b, _ = json.Marshal(ContentChange{Range: &Range{}, Text: ""})
	if string(b) != `{"range":{"start":{"line":0,"character":0},"end":{"line":0,"character":0}},"text":""}` {
		t.Errorf("range change: %s", b)
	}
}
