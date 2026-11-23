// watchtest: compares ways of noticing that a file changed on disk:
//
//	stat   - poll modtime+size
//	hash   - poll sha256 of content
//	notify - fsnotify watcher on the directory
//
// Active mode runs scripted writer scenarios in a scratch subdir of -dir and
// reports detection and latency per method. Passive mode (-passive N) only
// watches -dir for N seconds and prints events, so changes can be made from
// elsewhere (another machine, a cloud-sync client, an editor).
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

type snap struct {
	exists bool
	size   int64
	mod    time.Time
	hash   [32]byte
}

func statSnap(p string) snap {
	fi, err := os.Stat(p)
	if err != nil {
		return snap{}
	}
	return snap{exists: true, size: fi.Size(), mod: fi.ModTime()}
}

func hashSnap(p string) snap {
	b, err := os.ReadFile(p)
	if err != nil {
		return snap{}
	}
	return snap{exists: true, size: int64(len(b)), hash: sha256.Sum256(b)}
}

func statDiffers(a, b snap) bool {
	return a.exists != b.exists || a.size != b.size || !a.mod.Equal(b.mod)
}
func hashDiffers(a, b snap) bool { return a.exists != b.exists || a.hash != b.hash }

type scenario struct {
	name string
	// setup creates the file; op performs the modification.
	op func(p string) error
}

func writeFile(p string, s string) error { return os.WriteFile(p, []byte(s), 0o644) }

var scenarios = []scenario{
	{"in-place write, longer", func(p string) error {
		f, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteString(" more")
		return err
	}},
	{"in-place write, same size", func(p string) error {
		f, err := os.OpenFile(p, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.WriteAt([]byte("HELLO"), 0)
		return err
	}},
	{"atomic rename-over", func(p string) error {
		t := p + ".tmp"
		if err := writeFile(t, "hello"[:4]+"!"); err != nil {
			return err
		}
		return os.Rename(t, p)
	}},
	{"truncate then write (tool-like)", func(p string) error {
		if err := os.Truncate(p, 0); err != nil {
			return err
		}
		time.Sleep(5 * time.Millisecond)
		return writeFile(p, "hello brand new")
	}},
	{"delete then recreate", func(p string) error {
		if err := os.Remove(p); err != nil {
			return err
		}
		time.Sleep(20 * time.Millisecond)
		return writeFile(p, "recreated!")
	}},
	{"touch (mtime only, same bytes)", func(p string) error {
		t := time.Now().Add(2 * time.Second)
		return os.Chtimes(p, t, t)
	}},
}

type result struct {
	detected bool
	lat      time.Duration
	note     string
}

func main() {
	dir := flag.String("dir", "", "directory to test in (default: temp dir)")
	interval := flag.Duration("interval", 50*time.Millisecond, "poll interval")
	timeout := flag.Duration("timeout", 2*time.Second, "per-scenario detection timeout")
	passive := flag.Int("passive", 0, "passive mode: watch -dir for N seconds and print events")
	flag.Parse()

	if *passive > 0 {
		runPassive(*dir, *passive, *interval)
		return
	}

	base := *dir
	if base == "" {
		base = os.TempDir()
	}
	os.MkdirAll(base, 0o755)
	d, err := os.MkdirTemp(base, "watchtest-*")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer os.RemoveAll(d)

	w, err := fsnotify.NewWatcher()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fsnotify:", err)
		os.Exit(1)
	}
	defer w.Close()
	if err := w.Add(d); err != nil {
		fmt.Fprintln(os.Stderr, "fsnotify add:", err)
		os.Exit(1)
	}

	fmt.Printf("dir=%s poll_interval=%v timeout=%v\n", d, *interval, *timeout)
	fmt.Printf("%-34s | %-22s | %-22s | %-30s\n", "scenario", "stat (mtime+size)", "hash (sha256)", "fsnotify (first event)")
	p := filepath.Join(d, "f.txt")
	for _, sc := range scenarios {
		writeFile(p, "hello")
		time.Sleep(300 * time.Millisecond) // let setup events and mtime granularity settle
		drain(w)
		baseStat, baseHash := statSnap(p), hashSnap(p)

		var wg sync.WaitGroup
		res := make([]result, 3)
		// Start pollers, then wait a random fraction of the interval so poll
		// phase is not aligned with the write; latency is measured from op start.
		var t0 time.Time
		var t0mu sync.RWMutex
		getT0 := func() time.Time { t0mu.RLock(); defer t0mu.RUnlock(); return t0 }
		pollStart := time.Now()
		t0 = pollStart
		poll := func(i int, f func(string) snap, differs func(a, b snap) bool, base snap) {
			defer wg.Done()
			for time.Since(pollStart) < *timeout+*interval {
				if differs(base, f(p)) {
					res[i] = result{true, time.Since(getT0()), ""}
					return
				}
				time.Sleep(*interval)
			}
		}
		wg.Add(3)
		go poll(0, statSnap, statDiffers, baseStat)
		go poll(1, hashSnap, hashDiffers, baseHash)
		go func() {
			defer wg.Done()
			deadline := time.After(*timeout)
			for {
				select {
				case ev := <-w.Events:
					if ev.Name == p || ev.Name == p+".tmp" {
						res[2] = result{true, time.Since(getT0()), ev.Op.String()}
						return
					}
				case <-w.Errors:
				case <-deadline:
					return
				}
			}
		}()
		time.Sleep(time.Duration(rand.Int63n(int64(*interval))))
		t0mu.Lock()
		t0 = time.Now()
		t0mu.Unlock()
		if err := sc.op(p); err != nil {
			fmt.Println("op error:", err)
		}
		wg.Wait()
		fmt.Printf("%-34s | %-22s | %-22s | %-30s\n", sc.name, fmtRes(res[0]), fmtRes(res[1]), fmtRes(res[2]))
		os.Remove(p + ".tmp")
	}
	fmt.Println("note: for touch, 'hash' staying MISSED is the correct answer (no content change).")
}

func fmtRes(r result) string {
	if !r.detected {
		return "MISSED"
	}
	s := fmt.Sprintf("ok %dms", r.lat.Milliseconds())
	if r.note != "" {
		s += " " + r.note
	}
	return s
}

func drain(w *fsnotify.Watcher) {
	for {
		select {
		case <-w.Events:
		case <-w.Errors:
		case <-time.After(20 * time.Millisecond):
			return
		}
	}
}

// runPassive watches dir (flat) with all three methods and prints what each sees.
func runPassive(dir string, secs int, interval time.Duration) {
	if dir == "" {
		fmt.Fprintln(os.Stderr, "-passive requires -dir")
		os.Exit(1)
	}
	w, err := fsnotify.NewWatcher()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer w.Close()
	if err := w.Add(dir); err != nil {
		fmt.Fprintln(os.Stderr, "fsnotify add:", err)
		os.Exit(1)
	}
	start := time.Now()
	ts := func() string { return fmt.Sprintf("%7.2fs", time.Since(start).Seconds()) }
	fmt.Printf("passive: watching %s for %ds (poll %v); make changes now\n", dir, secs, interval)

	scan := func() map[string][2]snap {
		m := map[string][2]snap{}
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			if e.Type().IsRegular() || e.Type()&fs.ModeSymlink != 0 {
				p := filepath.Join(dir, e.Name())
				m[e.Name()] = [2]snap{statSnap(p), hashSnap(p)}
			}
		}
		return m
	}
	prev := scan()
	var mu sync.Mutex
	counts := map[string]int{}
	logf := func(method, format string, a ...any) {
		mu.Lock()
		counts[method]++
		fmt.Printf("%s %-7s %s\n", ts(), method, fmt.Sprintf(format, a...))
		mu.Unlock()
	}
	done := time.After(time.Duration(secs) * time.Second)
	tick := time.NewTicker(interval)
	defer tick.Stop()
	for {
		select {
		case ev := <-w.Events:
			logf("notify", "%s %s", ev.Op, filepath.Base(ev.Name))
		case err := <-w.Errors:
			logf("notify", "error: %v", err)
		case <-tick.C:
			cur := scan()
			names := map[string]bool{}
			for n := range prev {
				names[n] = true
			}
			for n := range cur {
				names[n] = true
			}
			var sorted []string
			for n := range names {
				sorted = append(sorted, n)
			}
			sort.Strings(sorted)
			for _, n := range sorted {
				a, aok := prev[n]
				b, bok := cur[n]
				if aok != bok {
					logf("stat", "%s %s", map[bool]string{true: "appeared", false: "disappeared"}[bok], n)
					logf("hash", "%s %s", map[bool]string{true: "appeared", false: "disappeared"}[bok], n)
					continue
				}
				if statDiffers(a[0], b[0]) {
					logf("stat", "changed %s (size %d->%d)", n, a[0].size, b[0].size)
				}
				if hashDiffers(a[1], b[1]) {
					logf("hash", "changed %s", n)
				}
			}
			prev = cur
		case <-done:
			fmt.Printf("summary: notify=%d stat=%d hash=%d events\n", counts["notify"], counts["stat"], counts["hash"])
			return
		}
	}
}
