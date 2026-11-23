// crashloop: parent spawns a child that overwrites a target file forever,
// SIGKILLs it after a random 0-50ms, and verifies the target is never partial.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/tilleti/pad/spikes/atomicsave/atomic"
)

const magic = "PADCRASH"

// makeContent returns a self-verifying file: header line with body length and
// sha256, then the body.
func makeContent(r *rand.Rand) []byte {
	size := 1024 + r.Intn(1<<20-1024+1)
	body := make([]byte, size)
	r.Read(body)
	sum := sha256.Sum256(body)
	hdr := fmt.Sprintf("%s len=%d sha=%s\n", magic, size, hex.EncodeToString(sum[:]))
	return append([]byte(hdr), body...)
}

func verify(data []byte) error {
	i := bytes.IndexByte(data, '\n')
	if i < 0 {
		return fmt.Errorf("no header (len %d)", len(data))
	}
	f := strings.Fields(string(data[:i]))
	if len(f) != 3 || f[0] != magic {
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

func child(target, mode string, posix bool, seed int64) {
	r := rand.New(rand.NewSource(seed))
	o := atomic.DefaultOptions
	o.PosixRename = posix
	for {
		c := makeContent(r)
		switch mode {
		case "naive": // control: in-place truncate+write, expected to produce partial files
			os.WriteFile(target, c, 0o644)
		default:
			if _, err := atomic.WriteFileOpts(target, c, 0o644, o); err != nil {
				fmt.Fprintln(os.Stderr, "child write:", err)
				os.Exit(2)
			}
		}
	}
}

func main() {
	dir := flag.String("dir", "", "directory for the target (default: new temp dir)")
	n := flag.Int("n", 1000, "iterations")
	isChild := flag.Bool("child", false, "internal: run as the writing child")
	target := flag.String("target", "", "internal: target path for child")
	mode := flag.String("mode", "atomic", "atomic or naive (control: in-place os.WriteFile)")
	posix := flag.Bool("posix", false, "use POSIX-semantics rename (Windows)")
	maxDelay := flag.Int("maxdelay", 50, "max random ms before kill")
	flag.Parse()

	if *isChild {
		child(*target, *mode, *posix, time.Now().UnixNano()^int64(os.Getpid()))
		return
	}
	d := *dir
	if d == "" {
		var err error
		if d, err = os.MkdirTemp("", "crashloop-*"); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer os.RemoveAll(d)
	} else {
		d, _ = filepath.Abs(d)
		os.MkdirAll(d, 0o755)
		sub, err := os.MkdirTemp(d, "crashloop-*")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		d = sub
		defer os.RemoveAll(d)
	}
	tgt := filepath.Join(d, "target.dat")
	exe, _ := os.Executable()
	r := rand.New(rand.NewSource(time.Now().UnixNano()))

	var valid, corrupt, lost, absentOK, temps int
	existed := false
	var sizes []int
	for i := 0; i < *n; i++ {
		cmd := exec.Command(exe, "-child", "-target", tgt, "-mode", *mode, fmt.Sprintf("-posix=%v", *posix))
		cmd.Stderr = os.Stderr
		if err := cmd.Start(); err != nil {
			fmt.Fprintln(os.Stderr, "start:", err)
			os.Exit(1)
		}
		time.Sleep(time.Duration(r.Intn(*maxDelay+1)) * time.Millisecond)
		cmd.Process.Kill() // SIGKILL / TerminateProcess
		cmd.Wait()

		data, err := os.ReadFile(tgt)
		switch {
		case err != nil && os.IsNotExist(err):
			if existed {
				lost++
				fmt.Printf("iter %d: target LOST\n", i)
			} else {
				absentOK++
			}
		case err != nil:
			corrupt++
			fmt.Printf("iter %d: read error: %v\n", i, err)
		default:
			if verr := verify(data); verr != nil {
				corrupt++
				fmt.Printf("iter %d: CORRUPT (%d bytes): %v\n", i, len(data), verr)
			} else {
				valid++
				existed = true
				sizes = append(sizes, len(data))
			}
		}
		ents, _ := os.ReadDir(d)
		for _, e := range ents {
			if e.Name() != "target.dat" {
				temps++
				os.Remove(filepath.Join(d, e.Name()))
			}
		}
	}
	fmt.Printf("crashloop mode=%s posix=%v iterations=%d valid=%d corrupt=%d missing=%d absent_before_first_write=%d leftover_temps=%d\n",
		*mode, *posix, *n, valid, corrupt, lost, absentOK, temps)
	if corrupt > 0 || lost > 0 {
		os.Exit(1)
	}
}
