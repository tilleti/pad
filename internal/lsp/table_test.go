package lsp

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tilleti/pad/internal/config"
)

func settingsFrom(t *testing.T, toml string) config.Settings {
	t.Helper()
	c, err := config.Parse([]byte(toml), "/home/me")
	if err != nil {
		t.Fatal(err)
	}
	return c.For("")
}

func TestBuiltinTableMatchesSpec(t *testing.T) {
	tab := BuildTable(config.Defaults())
	want := map[string]string{
		"go":         "gopls",
		"python":     "basedpyright-langserver --stdio",
		"typescript": "typescript-language-server --stdio",
		"html":       "vscode-html-language-server --stdio",
		"css":        "vscode-css-language-server --stdio",
		"json":       "vscode-json-language-server --stdio",
		"yaml":       "yaml-language-server --stdio",
		"bash":       "bash-language-server start",
		"markdown":   "marksman server",
		"cpp":        "clangd",
		"rust":       "rust-analyzer",
		"lua":        "lua-language-server",
		"toml":       "taplo lsp stdio",
		"java":       "jdtls",
		"csharp":     "csharp-ls",
		"harper":     "harper-ls --stdio",
	}
	for key, cmd := range want {
		sp := tab.Spec(key)
		if sp == nil {
			t.Errorf("no entry %q", key)
			continue
		}
		if got := strings.Join(sp.Commands[0], " "); got != cmd {
			t.Errorf("%s: first command %q, want %q", key, got, cmd)
		}
		for _, goos := range []string{"darwin", "linux", "windows"} {
			if sp.InstallHint(goos) == "" {
				t.Errorf("%s: no install hint for %s", key, goos)
			}
		}
		if len(sp.RootMarkers) == 0 {
			t.Errorf("%s: no root markers", key)
		}
	}
	py := tab.Spec("python")
	if len(py.Commands) != 3 || py.Commands[1][0] != "pyright-langserver" || py.Commands[2][0] != "pylsp" {
		t.Errorf("python candidates: %v", py.Commands)
	}
	if got := strings.Join(tab.Spec("go").RootMarkers, ","); got != "go.work,go.mod" {
		t.Errorf("go markers %q", got)
	}
	if !strings.Contains(tab.Spec("go").InstallHint("darwin"), "brew install gopls") {
		t.Errorf("go hint: %q", tab.Spec("go").InstallHint("darwin"))
	}
	if tab.Spec("java").Timeout() <= DefaultServerInit {
		t.Error("jdtls should get a longer initialize timeout")
	}
}

func TestForExt(t *testing.T) {
	tab := BuildTable(config.Defaults())
	for ext, key := range map[string]string{".go": "go", ".PY": "python", ".tsx": "typescript", ".yml": "yaml", ".h": "cpp", ".md": "markdown"} {
		if sp := tab.ForExt(ext); sp == nil || sp.Key != key {
			t.Errorf("ForExt(%q) = %v, want %s", ext, sp, key)
		}
	}
	if tab.ForExt(".txt") != nil || tab.ForExt("") != nil {
		t.Error("plain text has no server")
	}
	if sp := tab.Spec("harper"); sp == nil || len(sp.Extensions) != 0 {
		t.Error("harper has no extensions of its own")
	}
	if id := tab.ForExt(".tsx").LanguageIDFor(".tsx"); id != "typescriptreact" {
		t.Errorf("tsx id %q", id)
	}
	if id := tab.ForExt(".ts").LanguageIDFor(".ts"); id != "typescript" {
		t.Errorf("ts id %q", id)
	}
}

func TestSettingsOverrides(t *testing.T) {
	s := settingsFrom(t, `
[lsp]
enabled = true
[lsp.go]
command = ["/opt/gopls", "-v"]
root_markers = ["go.mod"]
init_options = { staticcheck = true }
env = { GOFLAGS = "-mod=mod" }
[lsp.python]
enabled = false
[lsp.c]
extensions = [".h", "inc"]
[lsp.nim]
command = ["nimlsp"]
extensions = [".nim"]
[lsp.broken]
command = ["x"]
`)
	// [lsp.c] is not a table language, so it is a new language that lacks a
	// command and is ignored; the broken one has no extensions.
	tab := BuildTable(s)
	if tab.Spec("c") != nil || tab.Spec("broken") != nil {
		t.Error("a new language needs a command and extensions")
	}
	g := tab.Spec("go")
	if !g.CommandSet || len(g.Commands) != 1 || g.Commands[0][0] != "/opt/gopls" || g.RootMarkers[0] != "go.mod" || len(g.RootMarkers) != 1 {
		t.Errorf("go: %+v", g)
	}
	if g.InitOptions["staticcheck"] != true || g.Env["GOFLAGS"] != "-mod=mod" {
		t.Errorf("go options: %v %v", g.InitOptions, g.Env)
	}
	if tab.ForExt(".py") != nil {
		t.Error("python is disabled")
	}
	nim := tab.ForExt(".nim")
	if nim == nil || !nim.Custom || nim.LanguageIDFor(".nim") != "nim" || nim.Commands[0][0] != "nimlsp" {
		t.Errorf("nim: %+v", nim)
	}
	if tab.Specs[len(tab.Specs)-1].Key != "nim" {
		t.Error("custom languages come after the table")
	}

	off := BuildTable(settingsFrom(t, "[lsp]\nenabled = false\n"))
	if off.ForExt(".go") != nil {
		t.Error("[lsp] enabled = false should switch everything off")
	}
}

func TestSettingsExtensionsWinAndHarper(t *testing.T) {
	tab := BuildTable(settingsFrom(t, `
[lsp.yaml]
extensions = [".h", "yaml"]
[lsp.harper]
extensions = [".txt"]
`))
	if sp := tab.ForExt(".h"); sp == nil || sp.Key != "yaml" {
		t.Errorf(".h should move to yaml: %v", sp)
	}
	if sp := tab.ForExt(".yaml"); sp == nil || sp.Key != "yaml" {
		t.Errorf("extension without a dot is normalized: %v", sp)
	}
	if sp := tab.ForExt(".txt"); sp == nil || sp.Key != "harper" {
		t.Errorf("a user may give harper extensions: %v", sp)
	}
}

func TestFindUsesPathOrder(t *testing.T) {
	dir := t.TempDir()
	mk := func(name string) {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".COM;.EXE;.BAT;.CMD")
	exe := func(n string) string {
		if filepath.Separator == '\\' {
			return n + ".exe"
		}
		return n
	}
	py := BuildTable(config.Defaults()).Spec("python")
	if _, ok := py.Find(nil); ok {
		t.Fatal("nothing on PATH yet")
	}
	mk(exe("pylsp"))
	cmd, ok := py.Find(nil)
	if !ok || filepath.Base(cmd[0]) != exe("pylsp") || len(cmd) != 1 {
		t.Fatalf("found %v", cmd)
	}
	mk(exe("pyright-langserver"))
	cmd, _ = py.Find(nil)
	if filepath.Base(cmd[0]) != exe("pyright-langserver") || len(cmd) != 2 || cmd[1] != "--stdio" {
		t.Errorf("pyright comes before pylsp: %v", cmd)
	}
	mk(exe("basedpyright-langserver"))
	cmd, _ = py.Find(nil)
	if filepath.Base(cmd[0]) != exe("basedpyright-langserver") {
		t.Errorf("basedpyright comes first: %v", cmd)
	}
	// An injected lookup.
	if _, ok := py.Find(func(string) (string, error) { return "", errors.New("no") }); ok {
		t.Error("lookup failure means not found")
	}
}

func TestFingerprint(t *testing.T) {
	a := BuildTable(config.Defaults()).Spec("go")
	b := BuildTable(settingsFrom(t, "[lsp.go]\nroot_markers = [\"x\"]\n")).Spec("go")
	if a.Fingerprint() != b.Fingerprint() {
		t.Error("root markers must not restart servers")
	}
	for _, toml := range []string{
		"[lsp.go]\ncommand = [\"other\"]\n",
		"[lsp.go]\nenv = { A = \"1\" }\n",
		"[lsp.go]\ninit_options = { a = 1 }\n",
		"[lsp.go]\nenabled = false\n",
	} {
		if BuildTable(settingsFrom(t, toml)).Spec("go").Fingerprint() == a.Fingerprint() {
			t.Errorf("%q should change the fingerprint", toml)
		}
	}
}

func TestFindRoot(t *testing.T) {
	top := t.TempDir()
	mkdir := func(p ...string) string {
		d := filepath.Join(append([]string{top}, p...)...)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		return d
	}
	touch := func(dir, name string) {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	deep := mkdir("proj", "pkg", "sub")
	proj := filepath.Join(top, "proj")
	touch(proj, "go.mod")
	if got := FindRoot(deep, []string{"go.work", "go.mod"}); got != proj {
		t.Errorf("root = %q, want %q", got, proj)
	}
	// The nearest folder with any marker wins.
	touch(filepath.Join(proj, "pkg"), "go.mod")
	if got := FindRoot(deep, []string{"go.work", "go.mod"}); got != filepath.Join(proj, "pkg") {
		t.Errorf("nearest marker: %q", got)
	}
	// No marker anywhere: the file's own folder.
	lone := mkdir("lone", "a")
	if got := FindRoot(lone, []string{"no-such-marker-xyz"}); got != lone {
		t.Errorf("no marker: %q", got)
	}
	if got := FindRoot(lone, nil); got != lone {
		t.Errorf("no markers: %q", got)
	}
	// Directory markers and globs.
	sol := mkdir("sol", "src")
	touch(filepath.Join(top, "sol"), "app.sln")
	if got := FindRoot(sol, []string{"*.sln", ".git"}); got != filepath.Join(top, "sol") {
		t.Errorf("glob marker: %q", got)
	}
	git := mkdir("g", ".git")
	inner := mkdir("g", "x", "y")
	_ = git
	if got := FindRoot(inner, []string{".git"}); got != filepath.Join(top, "g") {
		t.Errorf(".git folder marker: %q", got)
	}
}
