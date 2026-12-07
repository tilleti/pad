//go:build !windows

package lsp

import (
	"os/exec"
	"syscall"
)

// treeState is the platform's handle on the server's process tree: on Unix it
// is just the process group, which needs no state.
type treeState struct{}

// prepareCmd puts the server in a process group of its own (Setpgid): the
// group's id is the server's pid and every child it starts inherits the
// group. Killing the group (a negative pid in kill(2)) then ends the whole
// tree at once, and a Ctrl+C typed in the terminal is not delivered to it.
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func (p *Process) attach() {}

// killTree sends SIGKILL to the whole group. If the group is already gone the
// call fails harmlessly (ESRCH).
func (p *Process) killTree() {
	_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	_ = p.cmd.Process.Kill() // in case the group call was refused
}
