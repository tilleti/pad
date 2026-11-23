package clipboard

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func pathOf(tools ...string) func(string) (string, error) {
	return func(name string) (string, error) {
		for _, t := range tools {
			if t == name {
				return "/bin/" + name, nil
			}
		}
		return "", exec.ErrNotFound
	}
}

func TestBackendSelection(t *testing.T) {
	osc := func(string) {}
	tests := []struct {
		name  string
		goos  string
		env   map[string]string
		tools []string
		osc   func(string)
		want  string
	}{
		{"darwin", "darwin", nil, []string{"pbcopy", "pbpaste"}, nil, "native: pbcopy"},
		{"darwin without tools, osc", "darwin", nil, nil, osc, "osc52"},
		{"linux wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"},
			[]string{"wl-copy", "wl-paste", "xclip"}, nil, "native: wl-copy"},
		{"linux wayland missing wl-paste falls to xclip", "linux", map[string]string{"WAYLAND_DISPLAY": "w0", "DISPLAY": ":0"},
			[]string{"wl-copy", "xclip"}, nil, "native: xclip"},
		{"linux x11 xclip", "linux", map[string]string{"DISPLAY": ":0"}, []string{"xclip", "xsel"}, nil, "native: xclip"},
		{"linux x11 xsel", "linux", map[string]string{"DISPLAY": ":0"}, []string{"xsel"}, nil, "native: xsel"},
		{"linux tools but no display", "linux", nil, []string{"xclip", "wl-copy", "wl-paste"}, nil, "internal"},
		{"linux none", "linux", nil, nil, nil, "internal"},
		{"linux none with osc", "linux", nil, nil, osc, "osc52"},
		{"ssh_tty beats native", "darwin", map[string]string{"SSH_TTY": "/dev/pts/1"}, []string{"pbcopy", "pbpaste"}, osc, "osc52"},
		{"ssh_connection no callback", "linux", map[string]string{"SSH_CONNECTION": "a b c d", "DISPLAY": ":0"}, []string{"xclip"}, nil, "internal"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := New(Options{OSC52: tc.osc, Env: envOf(tc.env), LookPath: pathOf(tc.tools...), GOOS: tc.goos,
				Run: func(string, []string, []byte) ([]byte, error) { return nil, nil }})
			if got := c.Backend(); got != tc.want {
				t.Fatalf("Backend() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestWindowsSelection(t *testing.T) {
	c := New(Options{Env: envOf(nil), LookPath: pathOf(), GOOS: "windows"})
	want := "internal" // Win32 code exists only in Windows builds
	if hasWin32 {
		want = "native: win32"
	}
	if got := c.Backend(); got != want {
		t.Fatalf("Backend() = %q, want %q", got, want)
	}
}

func TestToolArguments(t *testing.T) {
	type call struct {
		name  string
		args  string
		stdin string
	}
	var calls []call
	run := func(name string, args []string, stdin []byte) ([]byte, error) {
		calls = append(calls, call{name, strings.Join(args, " "), string(stdin)})
		return []byte("out"), nil
	}
	c := New(Options{Env: envOf(map[string]string{"DISPLAY": ":0"}), LookPath: pathOf("xclip"), Run: run, GOOS: "linux"})
	if _, err := c.Copy("hi"); err != nil {
		t.Fatal(err)
	}
	got, _ := c.Paste()
	if got != "out" {
		t.Fatalf("Paste = %q", got)
	}
	want := []call{
		{"xclip", "-selection clipboard -in", "hi"},
		{"xclip", "-selection clipboard -out", ""},
	}
	if len(calls) != 2 || calls[0] != want[0] || calls[1] != want[1] {
		t.Fatalf("calls = %+v, want %+v", calls, want)
	}
}

func TestCopyFallbackChain(t *testing.T) {
	failing := func(string, []string, []byte) ([]byte, error) { return nil, errors.New("boom") }
	var sent []string
	osc := func(s string) { sent = append(sent, s) }
	env := envOf(map[string]string{"DISPLAY": ":0"})

	// native fails -> OSC 52
	c := New(Options{OSC52: osc, Env: env, LookPath: pathOf("xsel"), Run: failing, GOOS: "linux"})
	if n, _ := c.Copy("a"); n != "" {
		t.Fatalf("unexpected notice %q", n)
	}
	if len(sent) != 1 || sent[0] != "a" {
		t.Fatalf("osc sent = %v", sent)
	}

	// native fails, no OSC 52 -> internal only, notice once
	c = New(Options{Env: env, LookPath: pathOf("xsel"), Run: failing, GOOS: "linux"})
	if n, _ := c.Copy("b"); n != NoticeInternalOnly {
		t.Fatalf("first notice = %q", n)
	}
	if n, _ := c.Copy("c"); n != "" {
		t.Fatalf("second notice = %q, want empty", n)
	}
	if got, err := c.Paste(); got != "c" || err != nil {
		t.Fatalf("Paste = %q, %v; want internal copy", got, err)
	}
}

func TestInternalRoundTrip(t *testing.T) {
	c := New(Options{Env: envOf(nil), LookPath: pathOf(), GOOS: "linux"})
	if c.Backend() != "internal" {
		t.Fatal(c.Backend())
	}
	if n, _ := c.Copy("日本語\nline"); n != NoticeInternalOnly {
		t.Fatalf("notice = %q", n)
	}
	if got, err := c.Paste(); got != "日本語\nline" || err != nil {
		t.Fatalf("Paste = %q, %v", got, err)
	}
}

func TestSSHPasteUsesInternal(t *testing.T) {
	var sent string
	c := New(Options{OSC52: func(s string) { sent = s }, Env: envOf(map[string]string{"SSH_TTY": "x"}),
		LookPath: pathOf("xclip"), GOOS: "linux",
		Run: func(string, []string, []byte) ([]byte, error) {
			t.Fatal("no command expected over SSH")
			return nil, nil
		}})
	if n, _ := c.Copy("remote"); n != "" || sent != "remote" {
		t.Fatalf("notice %q sent %q", n, sent)
	}
	if got, _ := c.Paste(); got != "remote" {
		t.Fatalf("Paste = %q", got)
	}
}

func TestPasteNativeFailureWithoutInternal(t *testing.T) {
	c := New(Options{Env: envOf(map[string]string{"DISPLAY": ":0"}), LookPath: pathOf("xclip"), GOOS: "linux",
		Run: func(string, []string, []byte) ([]byte, error) { return nil, errors.New("no selection") }})
	if _, err := c.Paste(); err == nil {
		t.Fatal("want error")
	}
}
