package config

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func mustParse(t *testing.T, src string) *Config {
	t.Helper()
	c, err := Parse([]byte(src), "/home/me")
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return c
}

func boolp(b bool) *bool { return &b }

func TestDefaultsAndEmpty(t *testing.T) {
	d := Defaults()
	if !d.LSP.Enabled || d.Spell.Engine != "auto" || !d.Spell.CheckCode || !d.Completion.Auto {
		t.Fatalf("defaults = %+v", d)
	}
	if got := mustParse(t, "").For(""); !reflect.DeepEqual(got, d) {
		t.Errorf("empty file = %+v, want defaults", got)
	}
}

func TestTemplateIsDefaults(t *testing.T) {
	c := mustParse(t, Template)
	if got := c.For(""); !reflect.DeepEqual(got, Defaults()) {
		t.Errorf("template parses to %+v, want defaults %+v", got, Defaults())
	}
	if len(c.Unknown) != 0 || len(c.PoolPaths()) != 0 {
		t.Errorf("template has unknown=%v pools=%v", c.Unknown, c.PoolPaths())
	}
}

// The commented examples in the template must be valid when uncommented.
func TestTemplateExamplesParse(t *testing.T) {
	var b strings.Builder
	for _, line := range strings.Split(Template, "\n") {
		if strings.HasPrefix(line, "# [") || strings.HasPrefix(line, "# path") ||
			strings.HasPrefix(line, "# enabled") || strings.HasPrefix(line, "# command") ||
			strings.HasPrefix(line, "# extensions") || strings.HasPrefix(line, "# root_markers") ||
			strings.HasPrefix(line, "# init_options") || strings.HasPrefix(line, "# env") ||
			strings.HasPrefix(line, "# engine") {
			line = strings.TrimPrefix(line, "# ")
		}
		b.WriteString(line + "\n")
	}
	// The [lsp.python] example is at the top level; the pool ones need the
	// pool, which is present. Duplicate [lsp] tables are not an issue.
	c, err := Parse([]byte(b.String()), "/h")
	if err != nil {
		t.Fatalf("uncommented template: %v", err)
	}
	if c.For("work").Spell.Engine != "builtin" {
		t.Errorf("pool example not applied: %+v", c.For("work").Spell)
	}
}

const full = `
[lsp]
enabled = false

[lsp.python]
enabled = true
command = ["pyright-langserver", "--stdio"]
extensions = [".py", ".pyi"]
root_markers = ["pyproject.toml"]
init_options = { a = 1, nested = { b = "x" } }
env = { VIRTUAL_ENV = "/v" }

[spell]
engine = "harper"
check_code = false

[completion]
auto = false
`

func TestFullSchema(t *testing.T) {
	s := mustParse(t, full).For("")
	if s.LSP.Enabled || s.Spell.Engine != "harper" || s.Spell.CheckCode || s.Completion.Auto {
		t.Fatalf("settings = %+v", s)
	}
	py := s.LSP.Languages["python"]
	want := Language{
		Enabled:     boolp(true),
		Command:     []string{"pyright-langserver", "--stdio"},
		Extensions:  []string{".py", ".pyi"},
		RootMarkers: []string{"pyproject.toml"},
		InitOptions: map[string]any{"a": int64(1), "nested": map[string]any{"b": "x"}},
		Env:         map[string]string{"VIRTUAL_ENV": "/v"},
	}
	if !reflect.DeepEqual(py, want) {
		t.Errorf("python = %+v\nwant     %+v", py, want)
	}
}

const pools = `
[spell]
engine = "builtin"
check_code = true

[lsp.python]
command = ["a", "b"]
init_options = { x = 1, y = 2 }
env = { A = "1", B = "2" }
root_markers = [".git"]

[pool.work]
path = "~/work-pool"

[pool.work.spell]
check_code = false

[pool.work.lsp.python]
command = ["c"]
init_options = { y = 3, z = 4 }
env = { B = "9" }
enabled = false

[pool.work.lsp.go]
command = ["gopls"]
extensions = [".go"]

[pool.home]
path = "/abs/home"
`

func TestPoolMerge(t *testing.T) {
	c := mustParse(t, pools)
	g := c.For("")
	if g.Spell.CheckCode != true || g.Spell.Engine != "builtin" {
		t.Errorf("global = %+v", g.Spell)
	}
	w := c.For("work")
	if w.Spell.Engine != "builtin" || w.Spell.CheckCode {
		t.Errorf("work spell = %+v (engine inherited, check_code overridden to false)", w.Spell)
	}
	py := w.LSP.Languages["python"]
	if !reflect.DeepEqual(py.Command, []string{"c"}) {
		t.Errorf("command should be replaced, got %v", py.Command)
	}
	if !reflect.DeepEqual(py.InitOptions, map[string]any{"x": int64(1), "y": int64(3), "z": int64(4)}) {
		t.Errorf("init_options = %v", py.InitOptions)
	}
	if !reflect.DeepEqual(py.Env, map[string]string{"A": "1", "B": "9"}) {
		t.Errorf("env = %v", py.Env)
	}
	if !reflect.DeepEqual(py.RootMarkers, []string{".git"}) {
		t.Errorf("root_markers should be inherited, got %v", py.RootMarkers)
	}
	if py.IsEnabled() {
		t.Error("python should be disabled in work")
	}
	if _, ok := w.LSP.Languages["go"]; !ok {
		t.Error("pool-only language missing")
	}
	// The global settings are untouched by the pool.
	if gp := g.LSP.Languages["python"]; !reflect.DeepEqual(gp.Command, []string{"a", "b"}) || !gp.IsEnabled() {
		t.Errorf("global python changed: %+v", gp)
	}
	if _, ok := g.LSP.Languages["go"]; ok {
		t.Error("pool language leaked into global")
	}
	// Another pool, and an unknown one, get the global values.
	if !reflect.DeepEqual(c.For("home"), g) || !reflect.DeepEqual(c.For("nope"), g) {
		t.Error("pools without overrides should equal global")
	}
	paths := c.PoolPaths()
	if paths["work"] != filepath.Join("/home/me", "work-pool") || paths["home"] != "/abs/home" {
		t.Errorf("paths = %v", paths)
	}
}

func TestUnsetVersusFalse(t *testing.T) {
	// The pool sets nothing for spell, so global false must survive; a pool
	// that sets true must win over a global false, and one that sets false
	// over a global true.
	c := mustParse(t, `
[spell]
check_code = false
[completion]
auto = true
[lsp]
enabled = true
[pool.a]
path = "/a"
[pool.b]
path = "/b"
[pool.b.spell]
check_code = true
[pool.b.completion]
auto = false
[pool.b.lsp]
enabled = false
`)
	if a := c.For("a"); a.Spell.CheckCode || !a.Completion.Auto || !a.LSP.Enabled {
		t.Errorf("a = %+v", a)
	}
	if b := c.For("b"); !b.Spell.CheckCode || b.Completion.Auto || b.LSP.Enabled {
		t.Errorf("b = %+v", b)
	}
	// An explicit empty list replaces; an absent one inherits.
	c = mustParse(t, `
[lsp.x]
command = ["x"]
extensions = [".x"]
[pool.p]
path = "/p"
[pool.p.lsp.x]
command = []
`)
	x := c.For("p").LSP.Languages["x"]
	if x.Command == nil || len(x.Command) != 0 || !reflect.DeepEqual(x.Extensions, []string{".x"}) {
		t.Errorf("x = %+v", x)
	}
}

func TestUnknownKeys(t *testing.T) {
	c := mustParse(t, `
colour = "red"
[spell]
engine = "off"
dictionary = "x"
[lsp.python]
foo = 1
[pool.w]
path = "/w"
[pool.w.bar]
a = 1
`)
	want := []string{"colour", "lsp.python.foo", "pool.w.bar", "spell.dictionary"}
	if !reflect.DeepEqual(c.Unknown, want) {
		t.Errorf("unknown = %v, want %v", c.Unknown, want)
	}
	if c.For("").Spell.Engine != "off" {
		t.Error("known keys next to unknown ones must still apply")
	}
}

func TestErrorsHaveLineNumbers(t *testing.T) {
	cases := []struct {
		name, src, want string
	}{
		{"syntax", "[spell]\nengine = \"auto\"\nx = = 1\n", "settings.toml line 3: "},
		{"bad engine", "# c\n[spell]\nengine = \"magic\"\n", "settings.toml line 3: spell.engine must be"},
		{"wrong type", "[completion]\n\nauto = \"yes\"\n", "settings.toml line 3: completion.auto must be true or false"},
		{"bad command", "[lsp.go]\nenabled = true\ncommand = \"gopls\"\n", "settings.toml line 3: lsp.go.command must be a list of strings"},
		{"pool without path", "[spell]\nengine=\"off\"\n\n[pool.w.spell]\nengine = \"off\"\n", "settings.toml line 4: pool.w needs path"},
		{"pool engine", "[pool.w]\npath = \"/w\"\n[pool.w.spell]\nengine = 3\n", "settings.toml line 4: pool.w.spell.engine must be a string"},
		{"lsp scalar", "[lsp]\nfoo = 1\n", "settings.toml line 2: lsp.foo must be a table"},
		{"dotted key", "spell.engine = \"zzz\"\n", "settings.toml line 1: spell.engine must be"},
	}
	for _, tc := range cases {
		_, err := Parse([]byte(tc.src), "")
		if err == nil || !strings.HasPrefix(err.Error(), tc.want) {
			t.Errorf("%s: err = %v, want prefix %q", tc.name, err, tc.want)
		}
	}
}

func TestConfigDir(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		name string
		env  map[string]string
		goos string
		home string
		want string
		err  bool
	}{
		{"mac", nil, "darwin", "/Users/me", filepath.Join("/Users/me", "Library", "Application Support", "pad"), false},
		{"linux home", nil, "linux", "/home/me", filepath.Join("/home/me", ".config", "pad"), false},
		{"linux xdg", map[string]string{"XDG_CONFIG_HOME": "/x"}, "linux", "/home/me", filepath.Join("/x", "pad"), false},
		{"windows", map[string]string{"APPDATA": `C:\Users\me\AppData\Roaming`}, "windows", `C:\Users\me`, filepath.Join(`C:\Users\me\AppData\Roaming`, "pad"), false},
		{"windows no appdata", nil, "windows", `C:\Users\me`, "", true},
		{"no home", nil, "linux", "", "", true},
		{"mac no home", nil, "darwin", "", "", true},
		{"override", map[string]string{"PAD_CONFIG_DIR": "/over", "APPDATA": "x"}, "windows", "", filepath.FromSlash("/over"), false},
	}
	for _, tc := range cases {
		got, err := Dir(env(tc.env), tc.goos, tc.home)
		if tc.err {
			if err == nil {
				t.Errorf("%s: want error, got %q", tc.name, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s: %v", tc.name, err)
			continue
		}
		if tc.name == "override" {
			if !strings.HasSuffix(got, "over") {
				t.Errorf("%s: got %q", tc.name, got)
			}
			continue
		}
		if got != tc.want {
			t.Errorf("%s: got %q, want %q", tc.name, got, tc.want)
		}
	}
	p, _ := Path(env(map[string]string{"PAD_CONFIG_DIR": "/c"}), "linux", "")
	if filepath.Base(p) != FileName {
		t.Errorf("Path = %q", p)
	}
}

func TestLoader(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "settings.toml")
	l := NewLoader(path, "/h")

	// Missing file: defaults, no error.
	if r := l.Reload(false); r.Err != nil || r.Changed {
		t.Fatalf("missing: %+v", r)
	}
	if !reflect.DeepEqual(l.Config().For(""), Defaults()) {
		t.Error("missing file should give defaults")
	}

	write := func(s string, mtime time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	write("[spell]\nengine = \"off\"\nbogus = 1\n", t0)
	r := l.Reload(false)
	if !r.Changed || r.Err != nil || !strings.Contains(r.Notice, "spell.bogus") {
		t.Fatalf("first read: %+v", r)
	}
	if l.Config().For("").Spell.Engine != "off" {
		t.Error("not applied")
	}

	// Unchanged stat: nothing happens, even forced content is not re-reported.
	if r := l.Reload(false); r.Changed || r.Err != nil || r.Notice != "" {
		t.Errorf("unchanged: %+v", r)
	}
	if r := l.Reload(true); r.Changed || r.Notice != "" {
		t.Errorf("forced, same content: %+v", r)
	}

	// A broken file keeps the previous settings, and is reported once.
	write("[spell]\nengine = \"nope\"\n", t0.Add(time.Second))
	r = l.Reload(false)
	var ce *Error
	if !errors.As(r.Err, &ce) || ce.Line != 2 {
		t.Fatalf("broken: %+v", r)
	}
	if l.Config().For("").Spell.Engine != "off" {
		t.Error("broken file must keep the previous settings")
	}
	if r := l.Reload(false); r.Err != nil {
		t.Errorf("same broken file reported twice: %+v", r)
	}

	// Fixed: applies.
	write("[spell]\nengine = \"builtin\"\n", t0.Add(2*time.Second))
	if r := l.Reload(false); !r.Changed || r.Err != nil {
		t.Fatalf("fixed: %+v", r)
	}

	// Deleted: back to defaults.
	os.Remove(path)
	if r := l.Reload(false); !r.Changed {
		t.Errorf("deleted: %+v", r)
	}
	if !reflect.DeepEqual(l.Config().For(""), Defaults()) {
		t.Error("deleted file should give defaults")
	}
}

func TestLoaderEmptyPath(t *testing.T) {
	l := NewLoader("", "")
	if r := l.Reload(true); r.Err != nil || r.Changed {
		t.Errorf("%+v", r)
	}
}
