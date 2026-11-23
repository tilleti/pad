// winlock: hold the target open (as another program would) while WriteFile
// tries to rename over it. Meaningful on Windows; harmless elsewhere.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/tilleti/pad/spikes/atomicsave/atomic"
)

func main() {
	dir := flag.String("dir", "", "directory (default: temp dir)")
	budget := flag.Duration("budget", 2*time.Second, "rename retry budget")
	flag.Parse()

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
	fmt.Printf("budget=%v\n%-12s %-10s %-8s %-8s %-10s %s\n", *budget, "holder", "hold", "renamed", "retries", "elapsed", "error")
	fail := false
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
					f.Close()
				}
			}()
			st, werr := atomic.WriteFileOpts(tgt, []byte("new content"), 0o644, atomic.Options{Sync: true, RenameBudget: *budget})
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
			fmt.Printf("%-12s %-10s %-8v %-8d %-10v %s\n", kind, label, werr == nil, st.Retries, st.Elapsed.Round(time.Millisecond), e)
			// temp must not linger even on failure
			ents, _ := os.ReadDir(d)
			if len(ents) != 1 {
				fmt.Println("  LEFTOVER FILES:", len(ents)-1)
				fail = true
			}
		}
	}
	if fail {
		os.Exit(1)
	}
}
