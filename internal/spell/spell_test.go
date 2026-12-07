package spell

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestCheckCaseRules(t *testing.T) {
	c := NewChecker()
	ok := []string{"hello", "Hello", "HELLO", "Paris", "PARIS", "don't", "Don't", "it's", "PAD's", "dogs'", "email", "Email", "JSON", "GitHub", "macOS", "receive", "the"}
	for _, w := range ok {
		if !c.Check(w) {
			t.Errorf("Check(%q) = false, want true", w)
		}
	}
	bad := []string{"teh", "recieve", "paris", "helo", "hEllo", "wrold", "Hellp"}
	for _, w := range bad {
		if c.Check(w) {
			t.Errorf("Check(%q) = true, want false", w)
		}
	}
}

func TestCheckTechnicalWords(t *testing.T) {
	c := NewChecker()
	for _, w := range []string{"email", "internet", "online", "website", "config", "async", "URL", "API", "CLI", "UTF", "GitHub", "YAML", "json", "username", "plugin"} {
		if !c.Check(w) {
			t.Errorf("technical word %q not accepted", w)
		}
	}
}

func TestSuggest(t *testing.T) {
	c := NewChecker()
	cases := map[string]string{"teh": "the", "recieve": "receive", "wrold": "world", "definately": "definitely", "occured": "occurred", "Teh": "The"}
	for in, want := range cases {
		got := c.Suggest(in)
		if len(got) == 0 || got[0] != want {
			t.Errorf("Suggest(%q) = %v, want first %q", in, got, want)
		}
		if len(got) > MaxSuggestions {
			t.Errorf("Suggest(%q): %d results", in, len(got))
		}
	}
	if got := c.Suggest("xqzvwkj"); len(got) != 0 {
		t.Errorf("nonsense got %v", got)
	}
}

func TestPersonalAndIgnore(t *testing.T) {
	c := NewChecker()
	if c.Check("padly") {
		t.Fatal("padly should be unknown")
	}
	g := c.Gen()
	c.SetPersonal([]string{"padly", "Zorbo"})
	if !c.Check("padly") || !c.Check("Padly") || !c.Check("Zorbo") || c.Check("zorbo") {
		t.Error("personal dictionary case rules wrong")
	}
	if c.Gen() == g {
		t.Error("Gen did not change")
	}
	c.Ignore("florp")
	if !c.Check("florp") {
		t.Error("ignored word not accepted")
	}
	if s := c.Suggest("padlyy"); len(s) == 0 || s[0] != "padly" {
		t.Errorf("personal words should be suggested: %v", s)
	}
}

func words(toks []Token) []string {
	var out []string
	for _, t := range toks {
		out = append(out, t.Text)
	}
	return out
}

func TestProseTokens(t *testing.T) {
	lines := []string{
		"# Title with wrold",
		"See `inlineCode here` and https://example.com/foo_bar plus ./some/path.txt now.",
		"Mail bob@example.com about [the link](http://x.y/zzzz) <b>bold</b> text",
		"```go",
		"fenced wrongg code",
		"```",
		"after fence badword",
		"don't worry about PAD's size or the 3rd item x86 HTTP",
	}
	got := words(ProseTokens(lines))
	want := []string{"Title", "with", "wrold", "See", "and", "plus", "now", "Mail", "about", "the", "link", "bold", "text", "after", "fence", "badword", "don't", "worry", "about", "size", "the", "item"}
	// "or" is two letters: skipped. "3rd" and "x86" have digits. HTTP is all caps.
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tokens\n got %v\nwant %v", got, want)
	}
}

func TestTokenPositions(t *testing.T) {
	toks := ProseTokens([]string{"héllo wrold"})
	if len(toks) != 2 || toks[1].Start != 7 || toks[1].End != 12 || toks[1].Line != 0 {
		t.Fatalf("positions: %+v", toks)
	}
	if line := "héllo wrold"; line[toks[1].Start:toks[1].End] != "wrold" {
		t.Error("byte columns do not index the line")
	}
}

func TestCamelSnakeKebab(t *testing.T) {
	c := NewCheckerWith("camel", "case", "snake", "kebab", "http", "server", "HTTP", "Server")
	lines := []string{"camelCase snake_case kebab-case HTTPServer camelCasee"}
	toks := ProseTokens(lines)
	bad := words(c.Misspelled(toks))
	if !reflect.DeepEqual(bad, []string{"Casee"}) {
		t.Errorf("misspelled = %v", bad)
	}
	var tok Token
	for _, x := range toks {
		if x.Text == "camelCasee" {
			tok = x
		}
	}
	if len(tok.Parts) != 2 || tok.Parts[0].Text != "camel" || tok.Parts[1].Text != "Casee" {
		t.Errorf("parts %+v", tok.Parts)
	}
	if got := lines[0][tok.Parts[1].Start:tok.Parts[1].End]; got != "Casee" {
		t.Errorf("part columns give %q", got)
	}
}

func TestWholeWordBeforeParts(t *testing.T) {
	c := NewChecker()
	if bad := c.Misspelled(ProseTokens([]string{"macOS GitHub JavaScript iPhone"})); len(bad) != 0 {
		t.Errorf("flagged %v", words(bad))
	}
}

func TestCodeTokens(t *testing.T) {
	lines := []string{
		`x := "hello wrold" // a comentt here`,
		`y := "singleKey" + "utf-8" + "nl\nwrold2"`,
	}
	ranges := [][]Range{
		{{Start: 5, End: 18, String: true}, {Start: 19, End: len(lines[0])}},
		{{Start: 5, End: 16, String: true}, {Start: 19, End: 26, String: true}, {Start: 29, End: len(lines[1]), String: true}},
	}
	got := words(CodeTokens(lines, ranges))
	want := []string{"hello", "wrold", "comentt", "here"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v want %v", got, want)
	}
}

func TestSpellDictionaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "sub", FileName)
	p := OpenPersonal(path)
	if ch, err := p.Reload(false); err != nil || ch {
		t.Fatalf("reload of missing file: %v %v", ch, err)
	}
	for _, w := range []string{"zebra", "alpha", "Mango", "alpha"} {
		if _, err := p.Add(w); err != nil {
			t.Fatal(err)
		}
	}
	data, _ := os.ReadFile(path)
	if string(data) != "Mango\nalpha\nzebra\n" {
		t.Errorf("file = %q", data)
	}
	if entries, _ := os.ReadDir(filepath.Dir(path)); len(entries) != 1 {
		t.Errorf("temp files left behind: %v", entries)
	}
	// A hand edit is picked up, and survives the next Add.
	time.Sleep(10 * time.Millisecond)
	if err := os.WriteFile(path, []byte("Mango\nalpha\nzebra\n\nhand edited\n  extra  \n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if ch, err := p.Reload(false); err != nil || !ch {
		t.Fatalf("reload after edit: %v %v", ch, err)
	}
	if ch, _ := p.Reload(false); ch {
		t.Error("second reload reported a change")
	}
	if _, err := p.Add("beta"); err != nil {
		t.Fatal(err)
	}
	got := p.Words()
	if strings.Join(got, "|") != "Mango|alpha|beta|extra|hand edited|zebra" {
		t.Errorf("words %q", got)
	}
}

func TestLoadAndSize(t *testing.T) {
	l := Builtin()
	if n := l.Len(); n < 50000 || n > 100000 {
		t.Errorf("word list has %d words", n)
	}
	if len(wordData) > 400<<10 {
		t.Errorf("embedded list is %d bytes", len(wordData))
	}
	t.Logf("%d words, %d bytes embedded, loaded in %v", l.Len(), len(wordData), LoadTime())
}
