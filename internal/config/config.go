// Package config reads PAD's hand-edited settings file, settings.toml (D-75,
// P4-1). PAD only ever reads it; the one exception is that "Settings: Open
// Settings File" creates it from a template when it is missing. The package
// has no terminal imports and does no I/O except in Loader.
package config

import (
	"fmt"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
)

// FileName is the settings file's name inside the config folder.
const FileName = "settings.toml"

// Settings are the effective settings for one running pool: the global values
// with that pool's overrides applied.
type Settings struct {
	LSP        LSP
	Spell      Spell
	Completion Completion
}

// LSP is the [lsp] section.
type LSP struct {
	Enabled   bool
	Languages map[string]Language // by language name; never nil
}

// Language is one [lsp.<language>] table. A nil field was not set (so false,
// empty and unset stay distinct, which the merge needs).
type Language struct {
	Enabled     *bool
	Command     []string // program and arguments
	Extensions  []string
	RootMarkers []string
	InitOptions map[string]any
	Env         map[string]string
}

// IsEnabled reports whether the language is enabled (the default is yes).
func (l Language) IsEnabled() bool { return l.Enabled == nil || *l.Enabled }

// Spell is the [spell] section.
type Spell struct {
	Engine    string // "auto", "builtin", "harper" or "off"
	CheckCode bool   // comments and strings in code
}

// Completion is the [completion] section.
type Completion struct {
	Auto bool
}

// Defaults returns the settings used when nothing is configured.
func Defaults() Settings {
	return Settings{
		LSP:        LSP{Enabled: true, Languages: map[string]Language{}},
		Spell:      Spell{Engine: "auto", CheckCode: true},
		Completion: Completion{Auto: true},
	}
}

// layer is a set of values where nil means "not set". The global part of the
// file is one layer and each [pool.<name>] is another.
type layer struct {
	lspEnabled *bool
	langs      map[string]Language
	engine     *string
	checkCode  *bool
	auto       *bool
}

// Config is a parsed settings file.
type Config struct {
	global layer
	pools  map[string]poolDef
	// Unknown lists settings PAD does not know (dotted, sorted); they are
	// ignored.
	Unknown []string
}

type poolDef struct {
	path string
	layer
}

// Error is a problem in the settings file. Line is 0 when it is not known.
type Error struct {
	Line int
	Msg  string
}

func (e *Error) Error() string {
	if e.Line > 0 {
		return fmt.Sprintf("%s line %d: %s", FileName, e.Line, e.Msg)
	}
	return FileName + ": " + e.Msg
}

func emptyConfig() *Config { return &Config{pools: map[string]poolDef{}} }

// Parse reads settings.toml text. home is used to expand "~" in pool paths.
// An empty src gives the defaults.
func Parse(src []byte, home string) (*Config, error) {
	var raw map[string]any
	if _, err := toml.Decode(string(src), &raw); err != nil {
		if pe, ok := err.(toml.ParseError); ok {
			return nil, &Error{Line: pe.Position.Line, Msg: pe.Message}
		}
		return nil, &Error{Msg: err.Error()}
	}
	p := &parser{src: string(src), home: home}
	cfg := emptyConfig()
	if err := p.walk(cfg, raw); err != nil {
		return nil, err
	}
	sort.Strings(p.unknown)
	cfg.Unknown = p.unknown
	return cfg, nil
}

// PoolPaths returns each named pool's folder (with "~" expanded), by name.
func (c *Config) PoolPaths() map[string]string {
	out := make(map[string]string, len(c.pools))
	for n, p := range c.pools {
		out[n] = p.path
	}
	return out
}

// For returns the effective settings for the named pool; "" (or a name that is
// not defined) gives the global settings. A pool's values replace the global
// ones key by key: a pool's command list replaces the global list, while
// init_options and env merge key by key.
func (c *Config) For(pool string) Settings {
	s := apply(Defaults(), c.global)
	if p, ok := c.pools[pool]; ok && pool != "" {
		s = apply(s, p.layer)
	}
	return s
}

func apply(s Settings, l layer) Settings {
	if l.lspEnabled != nil {
		s.LSP.Enabled = *l.lspEnabled
	}
	langs := make(map[string]Language, len(s.LSP.Languages)+len(l.langs))
	for k, v := range s.LSP.Languages {
		langs[k] = v
	}
	for k, o := range l.langs {
		langs[k] = mergeLang(langs[k], o)
	}
	s.LSP.Languages = langs
	if l.engine != nil {
		s.Spell.Engine = *l.engine
	}
	if l.checkCode != nil {
		s.Spell.CheckCode = *l.checkCode
	}
	if l.auto != nil {
		s.Completion.Auto = *l.auto
	}
	return s
}

func mergeLang(base, o Language) Language {
	if o.Enabled != nil {
		base.Enabled = o.Enabled
	}
	if o.Command != nil {
		base.Command = o.Command
	}
	if o.Extensions != nil {
		base.Extensions = o.Extensions
	}
	if o.RootMarkers != nil {
		base.RootMarkers = o.RootMarkers
	}
	if o.InitOptions != nil {
		m := make(map[string]any, len(base.InitOptions)+len(o.InitOptions))
		for k, v := range base.InitOptions {
			m[k] = v
		}
		for k, v := range o.InitOptions {
			m[k] = v
		}
		base.InitOptions = m
	}
	if o.Env != nil {
		m := make(map[string]string, len(base.Env)+len(o.Env))
		for k, v := range base.Env {
			m[k] = v
		}
		for k, v := range o.Env {
			m[k] = v
		}
		base.Env = m
	}
	return base
}

// parser walks the decoded TOML. It works on plain maps rather than structs
// so that unset values, unknown keys and error lines are all under its control.
type parser struct {
	src     string
	home    string
	unknown []string
}

func (p *parser) errAt(path []string, format string, args ...any) error {
	return &Error{Line: findLine(p.src, path), Msg: fmt.Sprintf(format, args...)}
}

func (p *parser) walk(cfg *Config, raw map[string]any) error {
	if v, ok := raw["pool"]; ok {
		pools, ok := v.(map[string]any)
		if !ok {
			return p.errAt([]string{"pool"}, "pool must be a table of named pools")
		}
		for _, name := range sortedKeys(pools) {
			m, ok := pools[name].(map[string]any)
			if !ok {
				return p.errAt([]string{"pool", name}, "pool.%s must be a table", name)
			}
			path, ok := m["path"].(string)
			if !ok || path == "" {
				return p.errAt([]string{"pool", name}, "pool.%s needs path = \"...\"", name)
			}
			rest := map[string]any{}
			for k, v := range m {
				if k != "path" {
					rest[k] = v
				}
			}
			l, err := p.layer(rest, []string{"pool", name})
			if err != nil {
				return err
			}
			cfg.pools[name] = poolDef{path: expandHome(path, p.home), layer: l}
		}
	}
	top := map[string]any{}
	for k, v := range raw {
		if k != "pool" {
			top[k] = v
		}
	}
	l, err := p.layer(top, nil)
	cfg.global = l
	return err
}

// extend returns path plus one more key, in a fresh slice.
func extend(path []string, key string) []string {
	return append(append([]string{}, path...), key)
}

// layer reads the lsp, spell and completion sections found under prefix.
func (p *parser) layer(m map[string]any, prefix []string) (layer, error) {
	var l layer
	for _, k := range sortedKeys(m) {
		path := extend(prefix, k)
		if k != "lsp" && k != "spell" && k != "completion" {
			p.unknown = append(p.unknown, dotted(path))
			continue
		}
		t, ok := m[k].(map[string]any)
		if !ok {
			return l, p.errAt(path, "%s must be a table", dotted(path))
		}
		var err error
		switch k {
		case "lsp":
			err = p.lsp(&l, t, path)
		case "spell":
			err = p.spell(&l, t, path)
		case "completion":
			err = p.completion(&l, t, path)
		}
		if err != nil {
			return l, err
		}
	}
	return l, nil
}

func (p *parser) spell(l *layer, t map[string]any, path []string) error {
	for _, k := range sortedKeys(t) {
		kp := extend(path, k)
		switch k {
		case "engine":
			s, ok := t[k].(string)
			if !ok {
				return p.errAt(kp, "%s must be a string", dotted(kp))
			}
			switch s {
			case "auto", "builtin", "harper", "off":
			default:
				return p.errAt(kp, "%s must be \"auto\", \"builtin\", \"harper\" or \"off\", not %q", dotted(kp), s)
			}
			l.engine = &s
		case "check_code":
			b, ok := t[k].(bool)
			if !ok {
				return p.errAt(kp, "%s must be true or false", dotted(kp))
			}
			l.checkCode = &b
		default:
			p.unknown = append(p.unknown, dotted(kp))
		}
	}
	return nil
}

func (p *parser) completion(l *layer, t map[string]any, path []string) error {
	for _, k := range sortedKeys(t) {
		kp := extend(path, k)
		if k != "auto" {
			p.unknown = append(p.unknown, dotted(kp))
			continue
		}
		b, ok := t[k].(bool)
		if !ok {
			return p.errAt(kp, "%s must be true or false", dotted(kp))
		}
		l.auto = &b
	}
	return nil
}

func (p *parser) lsp(l *layer, t map[string]any, path []string) error {
	for _, k := range sortedKeys(t) {
		kp := extend(path, k)
		if k == "enabled" {
			b, ok := t[k].(bool)
			if !ok {
				return p.errAt(kp, "%s must be true or false", dotted(kp))
			}
			l.lspEnabled = &b
			continue
		}
		lt, ok := t[k].(map[string]any)
		if !ok {
			return p.errAt(kp, "%s must be a table (a language), or lsp.enabled", dotted(kp))
		}
		lang, err := p.language(lt, kp)
		if err != nil {
			return err
		}
		if l.langs == nil {
			l.langs = map[string]Language{}
		}
		l.langs[k] = lang
	}
	return nil
}

func (p *parser) language(t map[string]any, path []string) (Language, error) {
	var lang Language
	for _, k := range sortedKeys(t) {
		kp := extend(path, k)
		v := t[k]
		var ok bool
		switch k {
		case "enabled":
			var b bool
			if b, ok = v.(bool); ok {
				lang.Enabled = &b
			}
		case "command":
			lang.Command, ok = stringList(v)
		case "extensions":
			lang.Extensions, ok = stringList(v)
		case "root_markers":
			lang.RootMarkers, ok = stringList(v)
		case "init_options":
			lang.InitOptions, ok = v.(map[string]any)
		case "env":
			lang.Env, ok = stringMap(v)
		default:
			p.unknown = append(p.unknown, dotted(kp))
			continue
		}
		if !ok {
			return lang, p.errAt(kp, "%s must be %s", dotted(kp), langKeyType[k])
		}
	}
	return lang, nil
}

var langKeyType = map[string]string{
	"enabled": "true or false", "command": "a list of strings", "extensions": "a list of strings",
	"root_markers": "a list of strings", "init_options": "a table", "env": "a table of strings",
}

func stringList(v any) ([]string, bool) {
	a, ok := v.([]any)
	if !ok {
		return nil, false
	}
	out := make([]string, 0, len(a))
	for _, x := range a {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

func stringMap(v any) (map[string]string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, false
	}
	out := make(map[string]string, len(m))
	for k, x := range m {
		s, ok := x.(string)
		if !ok {
			return nil, false
		}
		out[k] = s
	}
	return out, true
}

func sortedKeys(m map[string]any) []string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func dotted(path []string) string { return strings.Join(path, ".") }

// expandHome replaces a leading "~" with the home folder.
func expandHome(p, home string) string {
	if home == "" || (p != "~" && !strings.HasPrefix(p, "~/") && !strings.HasPrefix(p, `~\`)) {
		return p
	}
	return filepath.Join(home, p[1:])
}

// findLine returns the line (1-based) where the setting at path is written, or
// 0. The decoder gives no positions, so this scans the text: it follows [table]
// headers and matches "key =" lines.
func findLine(src string, path []string) int {
	lines := strings.Split(src, "\n")
	var cur []string
	for i, line := range lines {
		t := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(t, "[["):
			continue
		case strings.HasPrefix(t, "["):
			end := strings.Index(t, "]")
			if end < 0 {
				continue
			}
			cur = splitKey(t[1:end])
			if equal(cur, path) {
				return i + 1
			}
		default:
			eq := strings.Index(t, "=")
			if eq < 0 || strings.HasPrefix(t, "#") {
				continue
			}
			if equal(append(append([]string{}, cur...), splitKey(t[:eq])...), path) {
				return i + 1
			}
		}
	}
	// A table only implied by deeper headers (such as [pool.work.lsp.x] for
	// "pool.work"): point at the first header that starts with it.
	for i, line := range lines {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "[") && !strings.HasPrefix(t, "[[") {
			if end := strings.Index(t, "]"); end > 0 {
				if k := splitKey(t[1:end]); len(k) >= len(path) && equal(k[:len(path)], path) {
					return i + 1
				}
			}
		}
	}
	return 0
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// splitKey splits a dotted TOML key, honouring simple quotes.
func splitKey(s string) []string {
	var parts []string
	var b strings.Builder
	var quote rune
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				b.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
		case r == '.':
			parts = append(parts, b.String())
			b.Reset()
		case r == ' ' || r == '\t':
		default:
			b.WriteRune(r)
		}
	}
	return append(parts, b.String())
}

// sameConfig reports whether two configurations have identical settings.
func sameConfig(a, b *Config) bool {
	return reflect.DeepEqual(a.global, b.global) && reflect.DeepEqual(a.pools, b.pools)
}
