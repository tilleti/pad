package lsp

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/tilleti/pad/internal/config"
)

// Def is one built-in language server (P4-10).
type Def struct {
	Key        string   // settings key, [lsp.<Key>], and the log file's name
	Name       string   // what the user reads: "Python"
	Extensions []string // with the dot, lower case
	LanguageID string   // the LSP language id (the default for the extensions)
	IDByExt    map[string]string
	// Commands are the candidates in order: the first whose program is found
	// on PATH wins.
	Commands    [][]string
	RootMarkers []string
	// Hint maps GOOS ("darwin", "linux", "windows") to an install hint.
	Hint map[string]string
	// InitTimeout is how long initialize may take; 0 means DefaultServerInit.
	InitTimeout time.Duration
	// NoExtStart marks a server that is never started because a file has one
	// of its extensions: something else decides when it runs (Harper, P4-17,
	// work item 7).
	NoExtStart bool
}

// DefaultServerInit bounds initialize when a table entry has no own limit.
// Slow starters (jdtls) have longer ones.
const DefaultServerInit = 10 * time.Second

// Builtin is the server table, in display order. Callers must not modify it;
// BuildTable copies what it needs.
var Builtin = []Def{
	{
		Key: "go", Name: "Go", Extensions: []string{".go"}, LanguageID: "go",
		Commands:    [][]string{{"gopls"}},
		RootMarkers: []string{"go.work", "go.mod"},
		Hint: map[string]string{
			"darwin":  "brew install gopls   (or: go install golang.org/x/tools/gopls@latest)",
			"linux":   "go install golang.org/x/tools/gopls@latest",
			"windows": "go install golang.org/x/tools/gopls@latest",
		},
	},
	{
		Key: "python", Name: "Python", Extensions: []string{".py", ".pyi"}, LanguageID: "python",
		Commands:    [][]string{{"basedpyright-langserver", "--stdio"}, {"pyright-langserver", "--stdio"}, {"pylsp"}},
		RootMarkers: []string{"pyproject.toml", "setup.py", "setup.cfg", "requirements.txt", ".git"},
		Hint: map[string]string{
			"darwin":  "brew install basedpyright",
			"linux":   "pip install basedpyright   (or: npm install -g pyright)",
			"windows": "pip install basedpyright   (or: npm install -g pyright)",
		},
	},
	{
		Key: "typescript", Name: "TypeScript/JavaScript",
		Extensions: []string{".ts", ".tsx", ".mts", ".cts", ".js", ".jsx", ".mjs", ".cjs"},
		LanguageID: "typescript",
		IDByExt: map[string]string{".tsx": "typescriptreact", ".js": "javascript", ".jsx": "javascriptreact",
			".mjs": "javascript", ".cjs": "javascript"},
		Commands:    [][]string{{"typescript-language-server", "--stdio"}},
		RootMarkers: []string{"tsconfig.json", "jsconfig.json", "package.json"},
		Hint: map[string]string{
			"darwin":  "brew install typescript-language-server typescript",
			"linux":   "npm install -g typescript typescript-language-server",
			"windows": "npm install -g typescript typescript-language-server",
		},
	},
	{
		Key: "html", Name: "HTML", Extensions: []string{".html", ".htm"}, LanguageID: "html",
		Commands:    [][]string{{"vscode-html-language-server", "--stdio"}},
		RootMarkers: []string{"package.json", ".git"},
		Hint:        vscodeHint,
	},
	{
		Key: "css", Name: "CSS", Extensions: []string{".css", ".scss", ".less"}, LanguageID: "css",
		IDByExt:     map[string]string{".scss": "scss", ".less": "less"},
		Commands:    [][]string{{"vscode-css-language-server", "--stdio"}},
		RootMarkers: []string{"package.json", ".git"},
		Hint:        vscodeHint,
	},
	{
		Key: "json", Name: "JSON", Extensions: []string{".json", ".jsonc"}, LanguageID: "json",
		IDByExt:     map[string]string{".jsonc": "jsonc"},
		Commands:    [][]string{{"vscode-json-language-server", "--stdio"}},
		RootMarkers: []string{"package.json", ".git"},
		Hint:        vscodeHint,
	},
	{
		Key: "yaml", Name: "YAML", Extensions: []string{".yaml", ".yml"}, LanguageID: "yaml",
		Commands:    [][]string{{"yaml-language-server", "--stdio"}},
		RootMarkers: []string{".git"},
		Hint: map[string]string{
			"darwin":  "brew install yaml-language-server",
			"linux":   "npm install -g yaml-language-server",
			"windows": "npm install -g yaml-language-server",
		},
	},
	{
		Key: "bash", Name: "Bash", Extensions: []string{".sh", ".bash"}, LanguageID: "shellscript",
		Commands:    [][]string{{"bash-language-server", "start"}},
		RootMarkers: []string{".git"},
		Hint: map[string]string{
			"darwin":  "brew install bash-language-server",
			"linux":   "npm install -g bash-language-server",
			"windows": "npm install -g bash-language-server",
		},
	},
	{
		Key: "markdown", Name: "Markdown", Extensions: []string{".md", ".markdown"}, LanguageID: "markdown",
		Commands:    [][]string{{"marksman", "server"}},
		RootMarkers: []string{".marksman.toml", ".git"},
		Hint: map[string]string{
			"darwin":  "brew install marksman",
			"linux":   "snap install marksman   (or download it from github.com/artempyanykh/marksman)",
			"windows": "winget install marksman   (or: scoop install marksman)",
		},
	},
	{
		Key: "cpp", Name: "C/C++",
		Extensions: []string{".c", ".h", ".cc", ".cpp", ".cxx", ".hh", ".hpp", ".hxx"}, LanguageID: "cpp",
		IDByExt:     map[string]string{".c": "c", ".h": "c"},
		Commands:    [][]string{{"clangd"}},
		RootMarkers: []string{"compile_commands.json", "compile_flags.txt", ".clangd", ".git"},
		Hint: map[string]string{
			"darwin":  "brew install llvm   (clangd also ships with the Xcode command line tools)",
			"linux":   "apt install clangd   (or your package manager's llvm/clang-tools package)",
			"windows": "winget install LLVM.LLVM   (or: scoop install llvm)",
		},
	},
	{
		Key: "rust", Name: "Rust", Extensions: []string{".rs"}, LanguageID: "rust",
		Commands:    [][]string{{"rust-analyzer"}},
		RootMarkers: []string{"Cargo.toml", "rust-project.json"},
		Hint: map[string]string{
			"darwin":  "brew install rust-analyzer",
			"linux":   "rustup component add rust-analyzer",
			"windows": "rustup component add rust-analyzer",
		},
	},
	{
		Key: "lua", Name: "Lua", Extensions: []string{".lua"}, LanguageID: "lua",
		Commands:    [][]string{{"lua-language-server"}},
		RootMarkers: []string{".luarc.json", ".luarc.jsonc", ".luacheckrc", ".stylua.toml", "stylua.toml", ".git"},
		Hint: map[string]string{
			"darwin":  "brew install lua-language-server",
			"linux":   "install lua-language-server with your package manager (or from github.com/LuaLS)",
			"windows": "winget install LuaLS.lua-language-server   (or: scoop install lua-language-server)",
		},
	},
	{
		Key: "toml", Name: "TOML", Extensions: []string{".toml"}, LanguageID: "toml",
		Commands:    [][]string{{"taplo", "lsp", "stdio"}},
		RootMarkers: []string{".taplo.toml", "taplo.toml", ".git"},
		Hint: map[string]string{
			"darwin":  "brew install taplo",
			"linux":   "cargo install --locked taplo-cli",
			"windows": "cargo install --locked taplo-cli   (or: scoop install taplo)",
		},
	},
	{
		Key: "java", Name: "Java", Extensions: []string{".java"}, LanguageID: "java",
		Commands:    [][]string{{"jdtls"}},
		RootMarkers: []string{"pom.xml", "build.gradle", "build.gradle.kts", "settings.gradle", "settings.gradle.kts", ".git"},
		InitTimeout: 60 * time.Second,
		Hint: map[string]string{
			"darwin":  "brew install jdtls",
			"linux":   "install jdtls with your package manager (needs a JDK 17 or newer)",
			"windows": "scoop install jdtls   (needs a JDK 17 or newer)",
		},
	},
	{
		Key: "csharp", Name: "C#", Extensions: []string{".cs"}, LanguageID: "csharp",
		Commands:    [][]string{{"csharp-ls"}},
		RootMarkers: []string{"*.sln", "*.csproj", ".git"},
		InitTimeout: 30 * time.Second,
		Hint: map[string]string{
			"darwin":  "dotnet tool install -g csharp-ls",
			"linux":   "dotnet tool install -g csharp-ls",
			"windows": "dotnet tool install -g csharp-ls",
		},
	},
	{
		// Harper (P4-17): started for prose and spelling by work item 7, not
		// by extension. It is in the table so it is found, listed in "Show
		// Servers" and configurable like the others.
		Key: "harper", Name: "Harper (spelling and grammar)", LanguageID: "markdown",
		Commands:    [][]string{{"harper-ls", "--stdio"}},
		RootMarkers: []string{".git"},
		NoExtStart:  true,
		Hint: map[string]string{
			"darwin":  "brew install harper",
			"linux":   "cargo install harper-ls   (or your package manager)",
			"windows": "cargo install harper-ls   (or: scoop install harper)",
		},
	},
}

var vscodeHint = map[string]string{
	"darwin":  "brew install vscode-langservers-extracted",
	"linux":   "npm install -g vscode-langservers-extracted",
	"windows": "npm install -g vscode-langservers-extracted",
}

// Spec is one language server as configured: a table entry with the user's
// settings applied.
type Spec struct {
	Def
	Custom      bool // defined only in settings.toml
	Enabled     bool
	CommandSet  bool // the command comes from settings: it is the only candidate
	ExtsSet     bool // the extensions come from settings
	InitOptions map[string]any
	Env         map[string]string
}

// Table is the effective server table for one settings state.
type Table struct {
	Enabled bool // [lsp] enabled
	Specs   []*Spec
}

// BuildTable applies settings to the built-in table (P4-3): [lsp] enabled,
// and per language enabled, command, extensions, root_markers, init_options
// and env. A language not in the table is added when it has both a command
// and extensions; one without is ignored (it cannot work).
func BuildTable(s config.Settings) *Table {
	t := &Table{Enabled: s.LSP.Enabled}
	known := map[string]bool{}
	for _, d := range Builtin {
		known[d.Key] = true
		sp := &Spec{Def: d, Enabled: true}
		sp.Extensions = append([]string(nil), d.Extensions...)
		if l, ok := s.LSP.Languages[d.Key]; ok {
			sp.apply(l)
		}
		t.Specs = append(t.Specs, sp)
	}
	var custom []string
	for k := range s.LSP.Languages {
		if !known[k] {
			custom = append(custom, k)
		}
	}
	sort.Strings(custom)
	for _, k := range custom {
		l := s.LSP.Languages[k]
		if len(l.Command) == 0 || len(l.Extensions) == 0 {
			continue
		}
		sp := &Spec{Def: Def{Key: k, Name: k, LanguageID: k}, Custom: true, Enabled: true}
		sp.apply(l)
		sp.Hint = map[string]string{"": "set command in [lsp." + k + "] of settings.toml"}
		t.Specs = append(t.Specs, sp)
	}
	return t
}

func (sp *Spec) apply(l config.Language) {
	sp.Enabled = l.IsEnabled()
	if len(l.Command) > 0 {
		sp.Commands = [][]string{append([]string(nil), l.Command...)}
		sp.CommandSet = true
	}
	if l.Extensions != nil {
		sp.Extensions = normalizeExts(l.Extensions)
		sp.ExtsSet = true
		sp.NoExtStart = false // the user asked for these extensions
	}
	if l.RootMarkers != nil {
		sp.RootMarkers = append([]string(nil), l.RootMarkers...)
	}
	sp.InitOptions = l.InitOptions
	sp.Env = l.Env
}

func normalizeExts(in []string) []string {
	out := make([]string, 0, len(in))
	for _, e := range in {
		e = strings.ToLower(strings.TrimSpace(e))
		if e == "" {
			continue
		}
		if !strings.HasPrefix(e, ".") {
			e = "." + e
		}
		out = append(out, e)
	}
	return out
}

// Spec returns the entry with the given key, or nil.
func (t *Table) Spec(key string) *Spec {
	for _, sp := range t.Specs {
		if sp.Key == key {
			return sp
		}
	}
	return nil
}

// ForExt returns the server for a file extension (with the dot, any case), or
// nil: LSP is off, the language is disabled, nothing handles it, or the entry
// is not started by extension. Extensions set in settings.toml win over the
// table's, so a user can move .h to another server.
func (t *Table) ForExt(ext string) *Spec {
	if !t.Enabled {
		return nil
	}
	ext = strings.ToLower(ext)
	for _, set := range []bool{true, false} {
		for _, sp := range t.Specs {
			if sp.ExtsSet != set || sp.NoExtStart || !sp.Enabled {
				continue
			}
			for _, e := range sp.Extensions {
				if e == ext {
					return sp
				}
			}
		}
	}
	return nil
}

// LanguageIDFor returns the language id to send for a file with extension ext.
func (sp *Spec) LanguageIDFor(ext string) string {
	if id, ok := sp.IDByExt[strings.ToLower(ext)]; ok && !sp.ExtsSet {
		return id
	}
	if sp.LanguageID != "" {
		return sp.LanguageID
	}
	return sp.Key
}

// InstallHint is the install hint for this OS ("" when there is none).
func (sp *Spec) InstallHint(goos string) string {
	if h, ok := sp.Hint[goos]; ok {
		return h
	}
	return sp.Hint[""]
}

// Timeout is the initialize limit for this server.
func (sp *Spec) Timeout() time.Duration {
	if sp.InitTimeout > 0 {
		return sp.InitTimeout
	}
	return DefaultServerInit
}

// LookPath is exec.LookPath, or a stand-in in tests.
type LookPath func(file string) (string, error)

// Find returns the command to run: the first candidate whose program is on
// PATH (a path with a separator is checked as it is). The program is
// replaced by the full path found, so what runs is what was looked up.
func (sp *Spec) Find(look LookPath) (cmd []string, ok bool) {
	if look == nil {
		look = exec.LookPath
	}
	for _, c := range sp.Commands {
		if len(c) == 0 {
			continue
		}
		if p, err := look(c[0]); err == nil {
			return append([]string{p}, c[1:]...), true
		}
	}
	return nil, false
}

// Fingerprint changes when anything that needs a server restart changes: the
// command candidates, environment, init options, init timeout, or the enabled
// flag. Extensions and root markers are not part of it: they only move
// documents between servers.
func (sp *Spec) Fingerprint() string {
	opts, _ := json.Marshal(sp.InitOptions)
	env, _ := json.Marshal(sp.Env)
	return fmt.Sprintf("%v|%q|%s|%s|%v", sp.Enabled, sp.Commands, opts, env, sp.Timeout())
}
