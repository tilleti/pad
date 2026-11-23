//go:build !windows && !darwin

package native

import (
	"os"
	"os/exec"
)

func has(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func detect() (*Backend, error) {
	if os.Getenv("WAYLAND_DISPLAY") != "" && has("wl-copy") && has("wl-paste") {
		return &Backend{
			Name:  "wl-copy/wl-paste",
			Write: func(s string) error { return runWrite(s, "wl-copy") },
			Read:  func() (string, error) { return runRead("wl-paste", "--no-newline") },
		}, nil
	}
	if os.Getenv("DISPLAY") != "" {
		if has("xclip") {
			return &Backend{
				Name:  "xclip",
				Write: func(s string) error { return runWrite(s, "xclip", "-selection", "clipboard", "-in") },
				Read:  func() (string, error) { return runRead("xclip", "-selection", "clipboard", "-out") },
			}, nil
		}
		if has("xsel") {
			return &Backend{
				Name:  "xsel",
				Write: func(s string) error { return runWrite(s, "xsel", "--clipboard", "--input") },
				Read:  func() (string, error) { return runRead("xsel", "--clipboard", "--output") },
			}, nil
		}
	}
	return nil, ErrUnavailable
}
