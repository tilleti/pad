//go:build !windows

package clipboard

// win32Backend exists only on Windows; the selection logic can still name
// GOOS "windows" in tests on other systems.
func win32Backend() *native { return nil }
