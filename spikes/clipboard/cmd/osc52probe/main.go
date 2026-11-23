// osc52probe is a non-interactive OSC 52 test for spike 3. THROWAWAY CODE.
//
// Run it inside the terminal under test. For each size it writes a unique
// string to the clipboard with OSC 52, checks the system clipboard with the
// native tool (macOS pbpaste), then asks the terminal to read the clipboard
// back (OSC 52 query) and waits up to 2 s for the reply. Results go to stdout
// and to -out. It needs no key presses.
package main

import (
	"bytes"
	"encoding/base64"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"golang.org/x/term"
)

func main() {
	out := flag.String("out", "", "also write results to this file")
	flag.Parse()

	tty, err := os.OpenFile("/dev/tty", os.O_RDWR, 0)
	if err != nil {
		fmt.Println("open /dev/tty:", err)
		os.Exit(1)
	}
	old, err := term.MakeRaw(int(tty.Fd()))
	if err != nil {
		fmt.Println("raw mode:", err)
		os.Exit(1)
	}

	// One reader for the whole run, so a timed-out read never steals the
	// next reply.
	in := make(chan byte, 1<<20)
	go func() {
		buf := make([]byte, 4096)
		for {
			n, err := tty.Read(buf)
			for _, b := range buf[:n] {
				in <- b
			}
			if err != nil {
				return
			}
		}
	}()

	var res strings.Builder
	fmt.Fprintf(&res, "TERM=%s TERM_PROGRAM=%s TERM_PROGRAM_VERSION=%s TMUX=%v\n",
		os.Getenv("TERM"), os.Getenv("TERM_PROGRAM"), os.Getenv("TERM_PROGRAM_VERSION"), os.Getenv("TMUX") != "")
	fmt.Fprintf(&res, "%-8s | %-28s | %s\n", "size", "write (seen by pbpaste)", "read (OSC 52 query)")

	for _, size := range []int{16, 1 << 10, 10 << 10, 100 << 10, 1 << 20} {
		marker := fmt.Sprintf("pad-osc52-%d-%d-", size, time.Now().UnixNano())
		payload := marker + strings.Repeat("x", max(0, size-len(marker)))

		fmt.Fprintf(tty, "\x1b]52;c;%s\x07", base64.StdEncoding.EncodeToString([]byte(payload)))
		time.Sleep(700 * time.Millisecond)
		got, _ := exec.Command("pbpaste").Output()
		write := "NO (clipboard unchanged)"
		if string(got) == payload {
			write = "YES (exact)"
		} else if bytes.HasPrefix(got, []byte(marker)) {
			write = fmt.Sprintf("PARTIAL (%d of %d bytes)", len(got), len(payload))
		}

		fmt.Fprint(tty, "\x1b]52;c;?\x07")
		read := readReply(in, 2*time.Second, payload)
		fmt.Fprintf(&res, "%-8d | %-28s | %s\n", size, write, read)
	}

	term.Restore(int(tty.Fd()), old)
	fmt.Print(strings.ReplaceAll(res.String(), "\n", "\r\n"))
	if *out != "" {
		os.WriteFile(*out, []byte(res.String()), 0o644)
	}
}

// readReply collects an OSC 52 reply (ESC ] 52 ; ... terminated by BEL or
// ESC \) and compares its decoded body with want.
func readReply(in <-chan byte, timeout time.Duration, want string) string {
	var buf []byte
	deadline := time.After(timeout)
	for {
		select {
		case b := <-in:
			buf = append(buf, b)
			if b == 0x07 || bytes.HasSuffix(buf, []byte("\x1b\\")) {
				i := bytes.Index(buf, []byte("\x1b]52;"))
				if i < 0 {
					buf = buf[:0] // some other reply; keep waiting
					continue
				}
				body := bytes.TrimRight(buf[i+5:], "\x07\x1b\\")
				if j := bytes.IndexByte(body, ';'); j >= 0 {
					body = body[j+1:]
				}
				dec, err := base64.StdEncoding.DecodeString(string(body))
				switch {
				case err != nil:
					return fmt.Sprintf("REPLY, undecodable (%d bytes)", len(body))
				case string(dec) == want:
					return "YES (exact)"
				default:
					return fmt.Sprintf("REPLY, different content (%d bytes)", len(dec))
				}
			}
		case <-deadline:
			if len(buf) > 0 {
				return fmt.Sprintf("NO (timeout, %d stray bytes)", len(buf))
			}
			return "NO (no reply in 2s)"
		}
	}
}
