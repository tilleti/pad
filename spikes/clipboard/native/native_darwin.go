package native

import "os/exec"

func detect() (*Backend, error) {
	if _, err := exec.LookPath("pbcopy"); err != nil {
		return nil, ErrUnavailable
	}
	if _, err := exec.LookPath("pbpaste"); err != nil {
		return nil, ErrUnavailable
	}
	return &Backend{
		Name:  "pbcopy/pbpaste",
		Write: func(s string) error { return runWrite(s, "pbcopy") },
		Read:  func() (string, error) { return runRead("pbpaste") },
	}, nil
}
