//go:build windows

package main

import "golang.org/x/sys/windows"

// pidRunning reports whether the process is still running: a process that
// ended can still be openable while someone holds a handle, so its exit code
// decides.
func pidRunning(pid int) bool {
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if windows.GetExitCodeProcess(h, &code) != nil {
		return false
	}
	return code == 259 // STILL_ACTIVE
}
