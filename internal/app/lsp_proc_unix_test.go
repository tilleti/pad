//go:build !windows

package app

import "syscall"

// pidAlive reports whether a process with this id exists (Unix).
func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

const canCheckPids = true
