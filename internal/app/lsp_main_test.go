package app

import (
	"os"
	"testing"

	"github.com/tilleti/pad/internal/lsp/lsptest"
)

// TestMain lets the test binary act as the fake language server when a
// workspace under test starts it (settings point a language's command at the
// test binary with PAD_FAKE_LSP=1).
func TestMain(m *testing.M) {
	lsptest.MaybeRunServer()
	os.Exit(m.Run())
}
