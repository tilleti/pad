// Package clipboard implements PAD's clipboard policy (decision D-43) with no
// UI and no terminal imports.
//
// Backends, decided once in New:
//
//   - over SSH: OSC 52 write (through a callback the UI wires to the
//     terminal), internal copy for reads. Native tools would reach the
//     remote machine's clipboard, which is not the user's.
//   - locally: a native tool (pbcopy, wl-copy, xclip, xsel, Win32).
//   - otherwise: OSC 52 write if a callback exists, else internal only.
//
// An internal copy is always kept. OSC 52 read is not used (D-43 lists it as
// best effort; skipped for now). Terminal paste (Cmd+V, Ctrl+Shift+V) arrives
// as a separate paste event and is handled by the UI, not here.
package clipboard

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// NoticeInternalOnly is returned by Copy the first time a copy reaches no
// system clipboard.
const NoticeInternalOnly = "Clipboard: copying inside PAD only — no system clipboard found"

// Options configures New. Every field is optional.
type Options struct {
	// OSC52 writes text to the terminal's clipboard. nil means unavailable.
	OSC52 func(text string)
	// Env reads an environment variable. Default: os.Getenv.
	Env func(string) string
	// LookPath finds an executable. Default: exec.LookPath.
	LookPath func(string) (string, error)
	// Run runs a command with stdin and returns its stdout. Default: os/exec
	// with a 2 second timeout.
	Run func(name string, args []string, stdin []byte) ([]byte, error)
	// GOOS overrides runtime.GOOS (for tests). Default: the running OS.
	GOOS string
}

// native is one way of reaching the system clipboard.
type native struct {
	name  string
	write func(text string) error
	read  func() (string, error)
}

// Clipboard is safe for concurrent use.
type Clipboard struct {
	osc52  func(string)
	native *native

	mu      sync.Mutex
	copyBuf string
	warned  bool
}

// New picks the backend once; it does not change afterwards.
func New(opts Options) *Clipboard {
	if opts.Env == nil {
		opts.Env = os.Getenv
	}
	if opts.LookPath == nil {
		opts.LookPath = exec.LookPath
	}
	if opts.Run == nil {
		opts.Run = defaultRun
	}
	if opts.GOOS == "" {
		opts.GOOS = runtime.GOOS
	}
	c := &Clipboard{osc52: opts.OSC52}
	ssh := opts.Env("SSH_TTY") != "" || opts.Env("SSH_CONNECTION") != ""
	if !ssh {
		c.native = detect(opts)
	}
	return c
}

// detect returns the native backend for the OS and environment, or nil.
func detect(o Options) *native {
	has := func(name string) bool { _, err := o.LookPath(name); return err == nil }
	// tool builds a backend whose write and read use the given commands.
	tool := func(name string, writeArgs []string, readCmd string, readArgs []string) *native {
		return &native{
			name: name,
			write: func(s string) error {
				_, err := o.Run(name, writeArgs, []byte(s))
				return err
			},
			read: func() (string, error) {
				out, err := o.Run(readCmd, readArgs, nil)
				return string(out), err
			},
		}
	}
	switch o.GOOS {
	case "darwin":
		if has("pbcopy") && has("pbpaste") {
			return tool("pbcopy", nil, "pbpaste", nil)
		}
	case "windows":
		return win32Backend()
	default: // linux, freebsd, ...
		if o.Env("WAYLAND_DISPLAY") != "" && has("wl-copy") && has("wl-paste") {
			return tool("wl-copy", nil, "wl-paste", []string{"--no-newline"})
		}
		if o.Env("DISPLAY") != "" {
			if has("xclip") {
				return tool("xclip", []string{"-selection", "clipboard", "-in"},
					"xclip", []string{"-selection", "clipboard", "-out"})
			}
			if has("xsel") {
				return tool("xsel", []string{"--clipboard", "--input"},
					"xsel", []string{"--clipboard", "--output"})
			}
		}
	}
	return nil
}

// Backend describes the chosen backend for a status line: "native: pbcopy",
// "osc52" or "internal".
func (c *Clipboard) Backend() string {
	switch {
	case c.native != nil:
		return "native: " + c.native.name
	case c.osc52 != nil:
		return "osc52"
	}
	return "internal"
}

// Copy stores text in the internal clipboard and then in the system
// clipboard, falling back native -> OSC 52 -> internal only. The returned
// notice is non-empty only the first time a copy ends up internal-only; show
// it to the user. err is always nil today: every failure falls back.
func (c *Clipboard) Copy(text string) (notice string, err error) {
	c.mu.Lock()
	c.copyBuf = text
	c.mu.Unlock()

	if c.native != nil && c.native.write(text) == nil {
		return "", nil
	}
	if c.osc52 != nil {
		c.osc52(text) // cannot report failure: the terminal may ignore it
		return "", nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.warned {
		c.warned = true
		return NoticeInternalOnly, nil
	}
	return "", nil
}

// Paste returns the system clipboard when a native backend exists, else the
// internal copy. A failing native read falls back to the internal copy; the
// error is returned only when that is empty too.
func (c *Clipboard) Paste() (string, error) {
	var nerr error
	if c.native != nil {
		s, err := c.native.read()
		if err == nil {
			return s, nil
		}
		nerr = err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.copyBuf == "" && nerr != nil {
		return "", nerr
	}
	return c.copyBuf, nil
}

// defaultRun runs a command with a 2 second timeout. Tools such as xclip and
// wl-copy fork a daemon that keeps the clipboard and inherits our pipes, so
// WaitDelay stops us waiting on them after the parent exits.
func defaultRun(name string, args []string, stdin []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.WaitDelay = 100 * time.Millisecond
	if stdin != nil {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		if ctx.Err() != nil {
			return nil, fmt.Errorf("%s: timed out", name)
		}
		return nil, fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
	}
	return out.Bytes(), nil
}
