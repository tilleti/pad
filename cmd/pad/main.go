// Command pad is the PAD terminal editor entry point.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
)

const version = "pad dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run parses args, writes output to stdout and stderr, and returns the exit code.
func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("pad", flag.ContinueOnError)
	fs.SetOutput(stderr)
	poolFlag := fs.String("pool", "", "pool folder (default: PAD_POOL, then the platform default)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}

	if *showVersion {
		fmt.Fprintln(stdout, version)
		return 0
	}

	// Reserved for Phase 1 pool wiring; nothing reads it yet.
	pool := *poolFlag
	if pool == "" {
		pool = os.Getenv("PAD_POOL")
	}
	_ = pool

	fmt.Fprintln(stderr, "pad: not implemented yet (Phase 1 in progress)")
	return 0
}
