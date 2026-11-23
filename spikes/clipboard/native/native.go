// Package native talks to the operating system clipboard without CGO.
// Phase 0 spike (throwaway): macOS pbcopy/pbpaste, Linux wl-clipboard or
// xclip/xsel, Windows Win32 via golang.org/x/sys/windows lazy DLL calls.
package native

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"strings"
	"time"
)

// ErrUnavailable means no native clipboard backend exists on this machine.
var ErrUnavailable = errors.New("no native clipboard tool available")

// Backend is one way of reaching the system clipboard.
type Backend struct {
	Name  string // human description, e.g. "pbcopy/pbpaste"
	Write func(text string) error
	Read  func() (string, error)
}

// Detect picks the backend for this OS and environment, or ErrUnavailable.
func Detect() (*Backend, error) { return detect() }

const cmdTimeout = 5 * time.Second

// runWrite pipes text into the command's stdin.
func runWrite(text string, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(text)
	// Some tools (xclip, wl-copy) fork a daemon that keeps the clipboard
	// owned; do not wait on inherited pipes, only on the process itself.
	done := make(chan error, 1)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
		}
		return nil
	case <-time.After(cmdTimeout):
		_ = cmd.Process.Kill()
		return fmt.Errorf("%s: timed out after %s", name, cmdTimeout)
	}
}

// runRead returns the command's stdout.
func runRead(name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	var out, stderr bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return "", err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return "", fmt.Errorf("%s: %w: %s", name, err, strings.TrimSpace(stderr.String()))
		}
		return out.String(), nil
	case <-time.After(cmdTimeout):
		_ = cmd.Process.Kill()
		return "", fmt.Errorf("%s: timed out after %s", name, cmdTimeout)
	}
}
