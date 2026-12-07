//go:build windows

package app

// Checking that a pid is gone needs more than a signal on Windows; the tests
// that do it are skipped there.
func pidAlive(pid int) bool { return false }

const canCheckPids = false
