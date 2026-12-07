//go:build !windows

package lsp_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/lsp"
	"github.com/tilleti/pad/internal/lsp/lsptest"
)

func pidAlive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitGone(t *testing.T, pid int, what string) {
	t.Helper()
	waitFor(t, what+" to be gone", func() bool { return !pidAlive(pid) })
}

// A server's helper processes die with it: Kill ends the process group.
func TestKillEndsTheWholeProcessTree(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	for _, how := range []string{"kill", "shutdown"} {
		os.Remove(pidFile)
		srv := startFake(t, lsptest.Config{SpawnChild: pidFile}, nil, nil)
		var child int
		waitFor(t, "the child's pid", func() bool {
			b, err := os.ReadFile(pidFile)
			child, _ = strconv.Atoi(strings.TrimSpace(string(b)))
			return err == nil && child > 0
		})
		if !pidAlive(child) {
			t.Fatal("the helper process is not running")
		}
		if how == "kill" {
			srv.Kill()
		} else {
			srv.Shutdown(time.Second)
		}
		waitGone(t, child, "the helper process")
		waitGone(t, srv.Pid(), "the server")
	}
}

// Even a server that never exits by itself is gone after Kill, with no zombie
// left behind (the process is reaped).
func TestKillHungServerLeavesNoProcess(t *testing.T) {
	b, _ := json.Marshal(lsptest.Config{HangAfterInit: true})
	srv, err := lsp.StartServer(lsp.ServerOptions{Command: []string{os.Args[0]},
		Env: []string{lsptest.EnvVar + "=1", lsptest.EnvConfig + "=" + string(b)}})
	if err != nil {
		t.Fatal(err)
	}
	pid := srv.Pid()
	srv.Kill()
	waitGone(t, pid, "the hung server")
}
