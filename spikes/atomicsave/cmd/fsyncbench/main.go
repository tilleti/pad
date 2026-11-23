// fsyncbench: time atomic.WriteFile at several sizes with and without fsync.
package main

import (
	"flag"
	"fmt"
	"os"
	"sort"
	"time"

	"github.com/tilleti/pad/spikes/atomicsave/atomic"
)

func main() {
	dir := flag.String("dir", "", "directory to benchmark in (default: temp dir)")
	runs := flag.Int("runs", 50, "runs per cell")
	flag.Parse()
	d := *dir
	if d == "" {
		d, _ = os.MkdirTemp("", "fsyncbench-*")
	} else {
		os.MkdirAll(d, 0o755)
		d, _ = os.MkdirTemp(d, "fsyncbench-*")
	}
	defer os.RemoveAll(d)
	tgt := d + string(os.PathSeparator) + "target.dat"

	sizes := []struct {
		name string
		n    int
	}{{"1KB", 1 << 10}, {"10KB", 10 << 10}, {"100KB", 100 << 10}, {"1MB", 1 << 20}, {"10MB", 10 << 20}}
	fmt.Printf("runs=%d dir=%s\n%-7s %-6s %10s %10s %10s\n", *runs, d, "size", "sync", "median_ms", "p95_ms", "max_ms")
	for _, s := range sizes {
		data := make([]byte, s.n)
		for i := range data {
			data[i] = byte(i*7 + 13)
		}
		for _, sync := range []bool{true, false} {
			atomic.WriteFileOpts(tgt, data, 0o644, atomic.Options{Sync: sync}) // warm up
			var ts []float64
			for i := 0; i < *runs; i++ {
				data[0] = byte(i)
				t := time.Now()
				if _, err := atomic.WriteFileOpts(tgt, data, 0o644, atomic.Options{Sync: sync, RenameBudget: 2 * time.Second}); err != nil {
					fmt.Println("error:", err)
					os.Exit(1)
				}
				ts = append(ts, float64(time.Since(t).Microseconds())/1000)
			}
			sort.Float64s(ts)
			fmt.Printf("%-7s %-6v %10.2f %10.2f %10.2f\n", s.name, sync, ts[len(ts)/2], ts[int(float64(len(ts))*0.95)-1], ts[len(ts)-1])
		}
	}
}
