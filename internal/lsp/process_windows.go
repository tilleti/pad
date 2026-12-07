//go:build windows

package lsp

import (
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// treeState holds the job object the server runs in. A Windows job object is a
// group of processes that can be limited and killed together: with
// KILL_ON_JOB_CLOSE the OS ends every process in it when the last handle to
// the job closes, which also happens if PAD itself dies, so no server or
// helper outlives PAD.
type treeState struct {
	mu  sync.Mutex
	job windows.Handle
}

// prepareCmd keeps the server's console window from flashing up and from
// receiving PAD's Ctrl+C.
func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NEW_PROCESS_GROUP,
	}
}

// attach puts the just-started server in a new job object. It is best effort:
// without a job, Kill falls back to ending the server process alone. (A child
// the server starts in the instant before this call escapes the job; servers
// do not do that before answering initialize.)
func (p *Process) attach() {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return
	}
	h, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		return
	}
	defer windows.CloseHandle(h)
	if err := windows.AssignProcessToJobObject(job, h); err != nil {
		windows.CloseHandle(job)
		return
	}
	p.tree.job = job
}

// killTree ends every process in the job (TerminateJobObject), then closes
// the handle, which would end them anyway.
func (p *Process) killTree() {
	p.tree.mu.Lock()
	defer p.tree.mu.Unlock()
	if p.tree.job != 0 {
		_ = windows.TerminateJobObject(p.tree.job, 1)
		_ = windows.CloseHandle(p.tree.job)
		p.tree.job = 0
	}
	_ = p.cmd.Process.Kill()
}
