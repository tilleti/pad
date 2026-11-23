package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	crashMagic  = "PADCRASH"
	crashEnvVar = "PAD_STORE_CRASH_TARGET"
)

// makeContent returns a self-verifying file: a header line with the body
// length and SHA-256, then the body.
func makeContent(r *rand.Rand) []byte {
	size := 1024 + r.Intn(1<<20-1024+1)
	body := make([]byte, size)
	r.Read(body)
	sum := sha256.Sum256(body)
	hdr := fmt.Sprintf("%s len=%d sha=%s\n", crashMagic, size, hex.EncodeToString(sum[:]))
	return append([]byte(hdr), body...)
}

func verifyContent(data []byte) error {
	i := bytes.IndexByte(data, '\n')
	if i < 0 {
		return fmt.Errorf("no header (len %d)", len(data))
	}
	f := strings.Fields(string(data[:i]))
	if len(f) != 3 || f[0] != crashMagic {
		return fmt.Errorf("bad header")
	}
	n, err := strconv.Atoi(strings.TrimPrefix(f[1], "len="))
	if err != nil {
		return err
	}
	body := data[i+1:]
	if len(body) != n {
		return fmt.Errorf("body len %d, header says %d", len(body), n)
	}
	sum := sha256.Sum256(body)
	if hex.EncodeToString(sum[:]) != strings.TrimPrefix(f[2], "sha=") {
		return fmt.Errorf("sha mismatch")
	}
	return nil
}

// TestCrashChild is not a real test: it is the child process of
// TestCrashKillsNeverCorrupt, which re-executes the test binary. Without the
// env var it skips.
func TestCrashChild(t *testing.T) {
	target := os.Getenv(crashEnvVar)
	if target == "" {
		t.Skip("helper for TestCrashKillsNeverCorrupt")
	}
	r := rand.New(rand.NewSource(time.Now().UnixNano() ^ int64(os.Getpid())))
	for {
		if _, err := Write(target, makeContent(r), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "child write:", err)
			os.Exit(2)
		}
	}
}

// TestCrashKillsNeverCorrupt kills a child that overwrites a file in a loop
// and checks the file is always complete and valid afterwards.
func TestCrashKillsNeverCorrupt(t *testing.T) {
	iters := 200
	if testing.Short() {
		iters = 20
	}
	dir := t.TempDir()
	target := filepath.Join(dir, "target.dat")
	r := rand.New(rand.NewSource(time.Now().UnixNano()))
	existed := false
	for i := 0; i < iters; i++ {
		cmd := exec.Command(os.Args[0], "-test.run=^TestCrashChild$")
		cmd.Env = append(os.Environ(), crashEnvVar+"="+target)
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(r.Intn(31)) * time.Millisecond)
		cmd.Process.Kill() // SIGKILL / TerminateProcess
		cmd.Wait()

		data, err := os.ReadFile(target)
		switch {
		case os.IsNotExist(err):
			if existed {
				t.Fatalf("iter %d: target lost", i)
			}
		case err != nil:
			t.Fatalf("iter %d: read: %v", i, err)
		default:
			if verr := verifyContent(data); verr != nil {
				t.Fatalf("iter %d: corrupt (%d bytes): %v", i, len(data), verr)
			}
			existed = true
		}
		// A killed child may leave a temp file; clean up as SweepTemps would.
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if e.Name() != "target.dat" {
				os.Remove(filepath.Join(dir, e.Name()))
			}
		}
	}
	if !existed {
		t.Log("warning: child never completed a write; test was vacuous")
	}
}
