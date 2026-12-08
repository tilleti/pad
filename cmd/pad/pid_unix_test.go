//go:build !windows

package main

import "syscall"

// pidRunning reports whether a process with this id exists.
func pidRunning(pid int) bool { return syscall.Kill(pid, 0) == nil }
