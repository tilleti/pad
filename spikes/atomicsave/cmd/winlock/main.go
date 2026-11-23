// winlock: hold the target open (as another program would) while WriteFile
// tries to rename over it. Meaningful on Windows; harmless elsewhere.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/tilleti/pad/spikes/atomicsave/atomic"
)

func main() {
	dir := flag.String("dir", "", "directory (default: temp dir)")
	budget := flag.Duration("budget", 2*time.Second, "rename retry budget")
	posixOnly := flag.Bool("posix", false, "run only the POSIX-rename mode (default: both modes)")
	flag.Parse()
	modes := []bool{false, true}
	if *posixOnly {
		modes = []bool{true}
	}

	d := *dir
	if d == "" {
		d, _ = os.MkdirTemp("", "winlock-*")
	} else {
		os.MkdirAll(d, 0o755)
		d, _ = os.MkdirTemp(d, "winlock-*")
	}
	defer os.RemoveAll(d)
	tgt := filepath.Join(d, "target.txt")

	// hold < 0 means "held until after the write attempt finished"
	holds := []time.Duration{0, 50 * time.Millisecond, 200 * time.Millisecond, time.Second, 3 * time.Second, -1}
	fmt.Printf("budget=%v\n%-9s %-12s %-10s %-8s %-8s %-10s %-11s %-12s %s\n", *budget, "mode", "holder", "hold", "renamed", "retries", "elapsed", "newcontent", "holder_sees", "error")
	fail := false
	for _, posix := range modes {
		mode := "movefile"
		if posix {
			mode = "posix"
		}
		for _, kind := range kinds() {
			for _, h := range holds {
				os.WriteFile(tgt, []byte("old"), 0o644)
				var f *os.File
				var err error
				if h != 0 {
					if f, err = openHolder(kind, tgt); err != nil {
						fmt.Println("open holder:", err)
						os.Exit(1)
					}
				}
				var mu sync.Mutex
				closed := false
				release := make(chan struct{})
				done := make(chan struct{})
				go func() {
					defer close(done)
					if h > 0 {
						time.Sleep(h)
					} else if h < 0 {
						<-release
					}
					if f != nil {
						mu.Lock()
						f.Close()
						closed = true
						mu.Unlock()
					}
				}()
				st, werr := atomic.WriteFileOpts(tgt, []byte("new content"), 0o644, atomic.Options{Sync: true, RenameBudget: *budget, PosixRename: posix})
				// While the holder may still have its handle open: what does the
				// holder's handle see, and what does a fresh open of the target see?
				sees := "-"
				if f != nil {
					mu.Lock()
					if !closed {
						buf := make([]byte, 64)
						n, _ := f.ReadAt(buf, 0)
						sees = fmt.Sprintf("%q", buf[:n])
					}
					mu.Unlock()
				}
				newc := "-"
				if werr == nil {
					got, rerr := os.ReadFile(tgt)
					newc = fmt.Sprint(rerr == nil && string(got) == "new content")
				}
				if h < 0 {
					close(release)
				}
				<-done
				label := h.String()
				if h < 0 {
					label = "forever"
				}
				e := "-"
				if werr != nil {
					e = werr.Error()
				}
				fmt.Printf("%-9s %-12s %-10s %-8v %-8d %-10v %-11s %-12s %s\n", mode, kind, label, werr == nil, st.Retries, st.Elapsed.Round(time.Millisecond), newc, sees, e)
				// temp must not linger even on failure
				ents, _ := os.ReadDir(d)
				if len(ents) != 1 {
					fmt.Println("  LEFTOVER FILES:", len(ents)-1)
					fail = true
				}
			}
		}
	}
	if fail {
		os.Exit(1)
	}
}
