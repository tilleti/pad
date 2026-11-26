//go:build windows

package clipboard

import "testing"

const hasWin32 = true

func TestWin32RoundTrip(t *testing.T) {
	c := New(Options{Env: func(string) string { return "" }})
	if c.Backend() != "native: win32" {
		t.Fatalf("Backend() = %q", c.Backend())
	}
	// Headless runners may have no clipboard at all.
	if err := openClipboard(); err != nil {
		t.Skipf("clipboard cannot be opened: %v", err)
	}
	procCloseClipboard.Call()

	if saved, err := winRead(); err == nil {
		defer winWrite(saved)
	}
	for _, want := range []string{"hello PAD", "multi\r\nline\ttab", "unicode: héllo 日本語 🙂"} {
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
