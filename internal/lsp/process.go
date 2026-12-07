package lsp

import (
	"errors"
	"io"
	"os"
	"os/exec"
	"sync"
	"time"
)

// ProcessOptions describes a language server to run.
type ProcessOptions struct {
	Command []string  // program and arguments; Command[0] should be a full path
	Env     []string  // extra KEY=VALUE entries added to PAD's environment
	Dir     string    // working directory ("" = PAD's)
	Stderr  io.Writer // where the server's stderr goes (nil = discarded)
}

// Process is a running language server. It is the io.ReadWriteCloser the
// protocol layer talks through: Read is the server's stdout, Write its stdin.
//
// Things that make it safe to hand to a connection:
//   - The three pipes are made here, not by os/exec, so cmd.Wait never waits
//     for a copying goroutine. A grandchild that inherited stderr cannot make
//     the exit wait hang.
//   - Close is idempotent and unblocks a Read and a Write that are waiting on
//     the pipes (closing a pipe file wakes up goroutines blocked on it).
//   - Kill ends the whole process tree, not just the server: servers start
//     helpers (gopls runs go, jdtls runs a JVM), and those must not outlive
//     PAD or a restart. See process_unix.go and process_windows.go.
type Process struct {
	cmd     *exec.Cmd
	stdin   *os.File // our end of the server's stdin
	stdout  *os.File // our end of the server's stdout
	stderrR *os.File

	exited  chan struct{} // closed when the process has been reaped
	exitErr error         // valid once exited is closed

	closeOnce, killOnce sync.Once
	tree                treeState // platform specific
}

// StartProcess starts the server. The returned Process must be Closed or
// Killed by the caller; Kill is enough to release everything.
func StartProcess(o ProcessOptions) (*Process, error) {
	if len(o.Command) == 0 {
		return nil, errors.New("lsp: empty server command")
	}
	inR, inW, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	outR, outW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		return nil, err
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		inR.Close()
		inW.Close()
		outR.Close()
		outW.Close()
		return nil, err
	}
	cmd := exec.Command(o.Command[0], o.Command[1:]...)
	cmd.Dir = o.Dir
	cmd.Env = append(os.Environ(), o.Env...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = inR, outW, errW
	prepareCmd(cmd)
	err = cmd.Start()
	// The child has its own copies now; ours would keep the pipes open.
	inR.Close()
	outW.Close()
	errW.Close()
	if err != nil {
		inW.Close()
		outR.Close()
		errR.Close()
		return nil, err
	}
	p := &Process{cmd: cmd, stdin: inW, stdout: outR, stderrR: errR, exited: make(chan struct{})}
	p.attach()

	dst := o.Stderr
	if dst == nil {
		dst = io.Discard
	}
	go func() {
		io.Copy(dst, errR)
		errR.Close()
	}()
	go func() {
		p.exitErr = cmd.Wait()
		close(p.exited)
	}()
	return p, nil
}

// Pid is the server's process id.
func (p *Process) Pid() int { return p.cmd.Process.Pid }

// Read implements io.Reader on the server's stdout.
func (p *Process) Read(b []byte) (int, error) { return p.stdout.Read(b) }

// Write implements io.Writer on the server's stdin.
func (p *Process) Write(b []byte) (int, error) { return p.stdin.Write(b) }

// Close closes the pipes to the server: it sees end of input, and a Read or
// Write that is waiting returns an error. It does not kill the process (the
// shutdown handshake lets it exit by itself first); use Kill for that. Safe
// to call more than once and from several goroutines.
func (p *Process) Close() error {
	p.closeOnce.Do(func() {
		p.stdin.Close()
		p.stdout.Close()
	})
	return nil
}

// Exited is closed when the process has exited and been reaped.
func (p *Process) Exited() <-chan struct{} { return p.exited }

// ExitErr is how the process ended (nil for status 0); valid after Exited.
func (p *Process) ExitErr() error {
	select {
	case <-p.exited:
		return p.exitErr
	default:
		return nil
	}
}

// Kill ends the server and everything it started, then closes the pipes. It
// does not wait for the exit; wait on Exited if needed (it follows promptly).
// Safe to call more than once.
func (p *Process) Kill() {
	p.killOnce.Do(func() {
		p.killTree()
		// A grandchild that escaped the kill must not keep our pipes open
		// forever: stop reading its stderr soon after the server is gone.
		go func() {
			<-p.exited
			time.Sleep(200 * time.Millisecond)
			p.stderrR.Close()
		}()
	})
	p.Close()
}
