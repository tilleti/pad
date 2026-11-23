package native

import (
	"runtime"
	"testing"
)

func TestRoundTrip(t *testing.T) {
	b, err := Detect()
	if err != nil {
		t.Skipf("no native backend: %v", err)
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "windows" {
		t.Skip("round-trip test only enabled on macOS and Windows (Linux needs a live display)")
	}
	saved, serr := b.Read() // preserve the user's clipboard
	if serr == nil {
		defer b.Write(saved)
	}
	for _, want := range []string{"hello PAD", "multi\nline\ttab", "unicode: héllo 日本語 🙂"} {
		if err := b.Write(want); err != nil {
			t.Fatalf("write %q: %v", want, err)
		}
		got, err := b.Read()
		if err != nil {
			t.Fatalf("read: %v", err)
		}
		if got != want {
			t.Fatalf("round trip: got %q want %q", got, want)
		}
	}
}
