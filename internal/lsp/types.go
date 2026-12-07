package lsp

import (
	"bytes"
	"encoding/json"
	"strings"
)

// Method names used by PAD.
const (
	MethodInitialize         = "initialize"
	MethodInitialized        = "initialized"
	MethodShutdown           = "shutdown"
	MethodExit               = "exit"
	MethodDidOpen            = "textDocument/didOpen"
	MethodDidChange          = "textDocument/didChange"
	MethodDidSave            = "textDocument/didSave"
	MethodDidClose           = "textDocument/didClose"
	MethodPublishDiagnostics = "textDocument/publishDiagnostics"
	MethodHover              = "textDocument/hover"
	MethodDefinition         = "textDocument/definition"
	MethodCompletion         = "textDocument/completion"
	MethodPullDiagnostics    = "textDocument/diagnostic"
	MethodConfiguration      = "workspace/configuration"
	MethodShowMessage        = "window/showMessage"
	MethodLogMessage         = "window/logMessage"
)

// Position is a zero-based line and a character offset counted in the
// negotiated Encoding.
type Position struct {
	Line      int `json:"line"`
	Character int `json:"character"`
}

// Range is a half-open span between two positions.
type Range struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Location is a range in a document.
type Location struct {
	URI   string `json:"uri"`
	Range Range  `json:"range"`
}

// LocationLink is the richer form of a definition answer.
type LocationLink struct {
	OriginSelectionRange *Range `json:"originSelectionRange,omitempty"`
	TargetURI            string `json:"targetUri"`
	TargetRange          Range  `json:"targetRange"`
	TargetSelectionRange Range  `json:"targetSelectionRange"`
}

// TextEdit replaces Range with NewText.
type TextEdit struct {
	Range   Range  `json:"range"`
	NewText string `json:"newText"`
}

type TextDocumentIdentifier struct {
	URI string `json:"uri"`
}

type VersionedTextDocumentIdentifier struct {
	URI     string `json:"uri"`
	Version int32  `json:"version"`
}

type TextDocumentItem struct {
	URI        string `json:"uri"`
	LanguageID string `json:"languageId"`
	Version    int32  `json:"version"`
	Text       string `json:"text"`
}

type TextDocumentPositionParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Position     Position               `json:"position"`
}

// ---- initialize ----

type WorkspaceFolder struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

type ClientInfo struct {
	Name    string `json:"name"`
	Version string `json:"version,omitempty"`
}

// InitializeParams is the wire form of the initialize request. ProcessID and
// RootURI are required by the protocol but may be null, hence pointers.
type InitializeParams struct {
	ProcessID             *int               `json:"processId"`
	ClientInfo            *ClientInfo        `json:"clientInfo,omitempty"`
	RootURI               *string            `json:"rootUri"`
	InitializationOptions json.RawMessage    `json:"initializationOptions,omitempty"`
	Capabilities          ClientCapabilities `json:"capabilities"`
	WorkspaceFolders      []WorkspaceFolder  `json:"workspaceFolders"`
}

// ClientCapabilities lists only what PAD supports.
type ClientCapabilities struct {
	General      GeneralCapabilities      `json:"general"`
	TextDocument TextDocumentCapabilities `json:"textDocument"`
	Workspace    WorkspaceCapabilities    `json:"workspace"`
}

type GeneralCapabilities struct {
	PositionEncodings []string `json:"positionEncodings"`
}

type WorkspaceCapabilities struct {
	Configuration    bool `json:"configuration"`
	WorkspaceFolders bool `json:"workspaceFolders"`
}

type TextDocumentCapabilities struct {
	Synchronization    SyncCapabilities        `json:"synchronization"`
	PublishDiagnostics PublishDiagCapabilities `json:"publishDiagnostics"`
	Hover              HoverCapabilities       `json:"hover"`
	Definition         DefinitionCapabilities  `json:"definition"`
	Completion         CompletionCapabilities  `json:"completion"`
	Diagnostic         DiagnosticCapabilities  `json:"diagnostic"`
}

type SyncCapabilities struct {
	DynamicRegistration bool `json:"dynamicRegistration"`
	WillSave            bool `json:"willSave"`
	WillSaveWaitUntil   bool `json:"willSaveWaitUntil"`
	DidSave             bool `json:"didSave"`
}

type PublishDiagCapabilities struct {
	RelatedInformation bool `json:"relatedInformation"`
	VersionSupport     bool `json:"versionSupport"`
}

type HoverCapabilities struct {
	ContentFormat []string `json:"contentFormat"`
}

type DefinitionCapabilities struct {
	LinkSupport bool `json:"linkSupport"`
}

type CompletionCapabilities struct {
	ContextSupport bool                   `json:"contextSupport"`
	CompletionItem CompletionItemCapsSupp `json:"completionItem"`
}

type CompletionItemCapsSupp struct {
	SnippetSupport      bool     `json:"snippetSupport"`
	DocumentationFormat []string `json:"documentationFormat"`
}

type DiagnosticCapabilities struct {
	DynamicRegistration    bool `json:"dynamicRegistration"`
	RelatedDocumentSupport bool `json:"relatedDocumentSupport"`
}

// DefaultClientCapabilities is what PAD announces: both position encodings
// (utf-8 preferred), full text sync with save, diagnostics (pushed and
// pulled), hover as markdown or plain text, definition links, completion
// without snippets, workspace configuration and folders.
func DefaultClientCapabilities() ClientCapabilities {
	return ClientCapabilities{
		General:   GeneralCapabilities{PositionEncodings: []string{"utf-8", "utf-16"}},
		Workspace: WorkspaceCapabilities{Configuration: true, WorkspaceFolders: true},
		TextDocument: TextDocumentCapabilities{
			Synchronization:    SyncCapabilities{DidSave: true},
			PublishDiagnostics: PublishDiagCapabilities{VersionSupport: true},
			Hover:              HoverCapabilities{ContentFormat: []string{"markdown", "plaintext"}},
			Definition:         DefinitionCapabilities{LinkSupport: true},
			Completion: CompletionCapabilities{CompletionItem: CompletionItemCapsSupp{
				SnippetSupport: false, DocumentationFormat: []string{"markdown", "plaintext"}}},
			Diagnostic: DiagnosticCapabilities{},
		},
	}
}

// InitializeResult is the server's answer to initialize.
type InitializeResult struct {
	Capabilities ServerCapabilities `json:"capabilities"`
	ServerInfo   *struct {
		Name    string `json:"name"`
		Version string `json:"version,omitempty"`
	} `json:"serverInfo,omitempty"`
}

// SyncKind is how the server wants document changes.
type SyncKind int

const (
	SyncNone        SyncKind = 0
	SyncFull        SyncKind = 1
	SyncIncremental SyncKind = 2
)

// ServerCapabilities is the part of the server's capabilities PAD uses,
// flattened from the several shapes the protocol allows (a number or an
// object for sync; a bool or an options object for providers).
type ServerCapabilities struct {
	PositionEncoding   string // "" when the server did not choose
	Sync               SyncKind
	SyncSave           bool // the server wants didSave
	SaveIncludeText    bool // ... with the full text
	CompletionProvider bool
	CompletionTriggers []string
	HoverProvider      bool
	DefinitionProvider bool
	DiagnosticProvider bool // pull diagnostics (textDocument/diagnostic)
}

// UnmarshalJSON accepts the server's capabilities object.
func (s *ServerCapabilities) UnmarshalJSON(b []byte) error {
	var raw struct {
		PositionEncoding   string          `json:"positionEncoding"`
		TextDocumentSync   json.RawMessage `json:"textDocumentSync"`
		CompletionProvider json.RawMessage `json:"completionProvider"`
		HoverProvider      json.RawMessage `json:"hoverProvider"`
		DefinitionProvider json.RawMessage `json:"definitionProvider"`
		DiagnosticProvider json.RawMessage `json:"diagnosticProvider"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return err
	}
	*s = ServerCapabilities{PositionEncoding: raw.PositionEncoding}
	s.HoverProvider = boolOrOptions(raw.HoverProvider)
	s.DefinitionProvider = boolOrOptions(raw.DefinitionProvider)
	s.DiagnosticProvider = boolOrOptions(raw.DiagnosticProvider)
	s.CompletionProvider = boolOrOptions(raw.CompletionProvider)
	if s.CompletionProvider && len(raw.CompletionProvider) > 0 && raw.CompletionProvider[0] == '{' {
		var cp struct {
			TriggerCharacters []string `json:"triggerCharacters"`
		}
		if err := json.Unmarshal(raw.CompletionProvider, &cp); err != nil {
			return err
		}
		s.CompletionTriggers = cp.TriggerCharacters
	}
	switch sync := bytes.TrimSpace(raw.TextDocumentSync); {
	case len(sync) == 0 || string(sync) == "null":
	case sync[0] == '{':
		var o struct {
			Change *int            `json:"change"`
			Save   json.RawMessage `json:"save"`
		}
		if err := json.Unmarshal(sync, &o); err != nil {
			return err
		}
		if o.Change != nil {
			s.Sync = clampSync(*o.Change)
		}
		s.SyncSave = boolOrOptions(o.Save)
		if s.SyncSave && len(o.Save) > 0 && o.Save[0] == '{' {
			var so struct {
				IncludeText bool `json:"includeText"`
			}
			if err := json.Unmarshal(o.Save, &so); err != nil {
				return err
			}
			s.SaveIncludeText = so.IncludeText
		}
	default:
		var n int
		if err := json.Unmarshal(sync, &n); err != nil {
			return err
		}
		s.Sync = clampSync(n)
	}
	return nil
}

func clampSync(n int) SyncKind {
	if n < 0 || n > int(SyncIncremental) {
		return SyncNone
	}
	return SyncKind(n)
}

// boolOrOptions reads a provider that is true, false, null, absent or an
// options object (which means on).
func boolOrOptions(raw json.RawMessage) bool {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return false
	}
	switch raw[0] {
	case 't', '{':
		return true
	}
	return false
}

// ---- document sync ----

type DidOpenParams struct {
	TextDocument TextDocumentItem `json:"textDocument"`
}

// ContentChange is one change: a Range and the text replacing it, or (with a
// nil Range) the whole new text.
type ContentChange struct {
	Range *Range `json:"range,omitempty"`
	Text  string `json:"text"`
}

type DidChangeParams struct {
	TextDocument   VersionedTextDocumentIdentifier `json:"textDocument"`
	ContentChanges []ContentChange                 `json:"contentChanges"`
}

type DidSaveParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
	Text         *string                `json:"text,omitempty"`
}

type DidCloseParams struct {
	TextDocument TextDocumentIdentifier `json:"textDocument"`
}

// ---- diagnostics ----

const (
	SeverityError       = 1
	SeverityWarning     = 2
	SeverityInformation = 3
	SeverityHint        = 4
)

type Diagnostic struct {
	Range    Range           `json:"range"`
	Severity int             `json:"severity,omitempty"` // 0 = not given
	Code     json.RawMessage `json:"code,omitempty"`     // number or string
	Source   string          `json:"source,omitempty"`
	Message  string          `json:"message"`
}

type PublishDiagnosticsParams struct {
	URI         string       `json:"uri"`
	Version     *int32       `json:"version,omitempty"`
	Diagnostics []Diagnostic `json:"diagnostics"`
}

type DocumentDiagnosticParams struct {
	TextDocument     TextDocumentIdentifier `json:"textDocument"`
	PreviousResultID string                 `json:"previousResultId,omitempty"`
}

// DocumentDiagnosticReport is the answer to a pull: Kind is "full" (Items
// holds the diagnostics) or "unchanged" (keep the previous ones).
type DocumentDiagnosticReport struct {
	Kind     string       `json:"kind"`
	ResultID string       `json:"resultId,omitempty"`
	Items    []Diagnostic `json:"items"`
}

// ---- window and workspace ----

type ShowMessageParams struct {
	Type    int    `json:"type"` // 1 error, 2 warning, 3 info, 4 log
	Message string `json:"message"`
}

type LogMessageParams = ShowMessageParams

type ConfigurationItem struct {
	ScopeURI string `json:"scopeUri,omitempty"`
	Section  string `json:"section,omitempty"`
}

type ConfigurationParams struct {
	Items []ConfigurationItem `json:"items"`
}

// ---- hover ----

// Hover is the answer to textDocument/hover (the call returns null when there
// is nothing: the *Hover is then nil).
type Hover struct {
	Contents json.RawMessage `json:"contents"`
	Range    *Range          `json:"range,omitempty"`
}

// Text flattens the hover contents (MarkupContent, MarkedString or an array
// of them) to text: markdown or plain, parts joined by a blank line.
func (h *Hover) Text() string {
	if h == nil {
		return ""
	}
	var parts []string
	var add func(raw json.RawMessage)
	add = func(raw json.RawMessage) {
		raw = bytes.TrimSpace(raw)
		if len(raw) == 0 {
			return
		}
		switch raw[0] {
		case '"':
			var s string
			if json.Unmarshal(raw, &s) == nil && s != "" {
				parts = append(parts, s)
			}
		case '[':
			var arr []json.RawMessage
			if json.Unmarshal(raw, &arr) == nil {
				for _, a := range arr {
					add(a)
				}
			}
		case '{':
			// MarkupContent {kind, value} or MarkedString {language, value}.
			var o struct {
				Language string `json:"language"`
				Value    string `json:"value"`
			}
			if json.Unmarshal(raw, &o) == nil && o.Value != "" {
				if o.Language != "" {
					o.Value = "```" + o.Language + "\n" + o.Value + "\n```"
				}
				parts = append(parts, o.Value)
			}
		}
	}
	add(h.Contents)
	return strings.Join(parts, "\n\n")
}

// ---- definition ----

// ParseLocations reads a definition answer: null, one Location, one
// LocationLink, or an array of either. LocationLinks are reduced to the
// target's selection range.
func ParseLocations(raw json.RawMessage) ([]Location, error) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	var items []json.RawMessage
	if raw[0] == '[' {
		if err := json.Unmarshal(raw, &items); err != nil {
			return nil, err
		}
	} else {
		items = []json.RawMessage{raw}
	}
	out := make([]Location, 0, len(items))
	for _, it := range items {
		var probe struct {
			TargetURI            string `json:"targetUri"`
			TargetSelectionRange *Range `json:"targetSelectionRange"`
			TargetRange          *Range `json:"targetRange"`
		}
		if err := json.Unmarshal(it, &probe); err != nil {
			return nil, err
		}
		if probe.TargetURI != "" {
			r := Range{}
			switch {
			case probe.TargetSelectionRange != nil:
				r = *probe.TargetSelectionRange
			case probe.TargetRange != nil:
				r = *probe.TargetRange
			}
			out = append(out, Location{URI: probe.TargetURI, Range: r})
			continue
		}
		var l Location
		if err := json.Unmarshal(it, &l); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// ---- completion ----

// CompletionItem kinds PAD may show (the numbers are the protocol's).
type CompletionItemKind int

type CompletionItem struct {
	Label               string             `json:"label"`
	Kind                CompletionItemKind `json:"kind,omitempty"`
	Detail              string             `json:"detail,omitempty"`
	Documentation       json.RawMessage    `json:"documentation,omitempty"` // string or MarkupContent
	SortText            string             `json:"sortText,omitempty"`
	FilterText          string             `json:"filterText,omitempty"`
	InsertText          string             `json:"insertText,omitempty"`
	InsertTextFormat    int                `json:"insertTextFormat,omitempty"` // 1 plain, 2 snippet
	TextEdit            *ItemTextEdit      `json:"textEdit,omitempty"`
	AdditionalTextEdits []TextEdit         `json:"additionalTextEdits,omitempty"`
}

// ItemTextEdit is a completion's textEdit: a TextEdit (Range) or an
// InsertReplaceEdit (Insert and Replace).
type ItemTextEdit struct {
	NewText string `json:"newText"`
	Range   *Range `json:"range,omitempty"`
	Insert  *Range `json:"insert,omitempty"`
	Replace *Range `json:"replace,omitempty"`
}

// EditRange is the range the item replaces (Replace for the insert/replace
// form), or nil when the edit has none.
func (e *ItemTextEdit) EditRange() *Range {
	switch {
	case e == nil:
		return nil
	case e.Range != nil:
		return e.Range
	case e.Replace != nil:
		return e.Replace
	}
	return e.Insert
}

// CompletionResult is a completion answer reduced to one shape.
type CompletionResult struct {
	IsIncomplete bool
	Items        []CompletionItem
}

// ParseCompletion reads null, a CompletionItem array or a CompletionList.
func ParseCompletion(raw json.RawMessage) (CompletionResult, error) {
	raw = bytes.TrimSpace(raw)
	var res CompletionResult
	if len(raw) == 0 || string(raw) == "null" {
		return res, nil
	}
	if raw[0] == '[' {
		return res, json.Unmarshal(raw, &res.Items)
	}
	var list struct {
		IsIncomplete bool             `json:"isIncomplete"`
		Items        []CompletionItem `json:"items"`
	}
	if err := json.Unmarshal(raw, &list); err != nil {
		return res, err
	}
	return CompletionResult{IsIncomplete: list.IsIncomplete, Items: list.Items}, nil
}
