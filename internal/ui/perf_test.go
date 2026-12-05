package ui

import (
	"os"
	"testing"
	"time"
)

// perfOnly skips a timing test in CI's main test step, where every package's
// tests run at once and compete for the runner's few CPUs. CI runs these
// tests in a separate step, alone, with PAD_PERF=1. Locally they always run
// (unless -short).
func perfOnly(tb testing.TB) {
	tb.Helper()
	if testing.Short() {
		tb.Skip("timing test; skipped with -short")
	}
	if os.Getenv("CI") != "" && os.Getenv("PAD_PERF") == "" {
		tb.Skip("timing test; CI runs it in its own step (PAD_PERF=1)")
	}
}

// perfLimit is a timing limit for this machine: the spec target locally,
// twice that on CI, whose shared runners are several times slower than a
// developer machine and vary from run to run (D-67).
func perfLimit(target time.Duration) time.Duration {
	if os.Getenv("CI") != "" {
		return 2 * target
	}
	return target
}
