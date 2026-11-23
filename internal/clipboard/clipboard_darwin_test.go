//go:build darwin

package clipboard

import (
	"os/exec"
	"testing"
)

func TestDarwinRoundTrip(t *testing.T) {
	if _, err := exec.LookPath("pbcopy"); err != nil {
		t.Skip("pbcopy not found")
	}
	// Ignore SSH variables so the native backend is chosen.
	c := New(Options{Env: func(string) string { return "" }})
	if c.Backend() != "native: pbcopy" {
		t.Fatalf("Backend() = %q", c.Backend())
	}
	if saved, err := c.Paste(); err == nil { // preserve the user's clipboard
		defer c.Copy(saved)
	}
	for _, want := range []string{"hello PAD", "multi\nline\ttab", "unicode: héllo 日本語 🙂"} {
		if n, err := c.Copy(want); err != nil || n != "" {
			t.Fatalf("Copy(%q) = %q, %v", want, n, err)
		}
		got, err := c.Paste()
		if err != nil {
			t.Fatalf("Paste: %v", err)
		}
		if got != want {
			t.Fatalf("round trip: got %q want %q", got, want)
		}
	}
}
