// Command pad is the PAD terminal editor entry point.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term"
	"github.com/tilleti/pad/internal/term/api"
	"github.com/tilleti/pad/internal/ui"
)

const version = "pad dev"

// newScreen opens the terminal. Tests replace it with an in-memory screen.
var newScreen = func() (api.Screen, error) { return term.New() }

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

	if err := edit(*poolFlag, fs.Args()); err != nil {
		fmt.Fprintln(stderr, "pad:", err)
		return 1
	}
	return 0
}

// edit opens the pool (first instance restores the last session), runs the
// editor until the user quits, and saves everything on the way out.
func edit(poolFlag string, files []string) (err error) {
	dirs, err := state.ResolveDefault(poolFlag)
	if err != nil {
		return err
	}
	// state resolves symlinks only in folders that exist, so the first run
	// (no pool yet) and later runs would map to different state folders where
	// a parent is a link (macOS /var). Create the pool, then resolve again.
	if err := os.MkdirAll(dirs.Pool, 0o700); err != nil {
		return err
	}
	if dirs, err = state.ResolveDefault(poolFlag); err != nil {
		return err
	}
	ws, err := app.Start(app.StartOptions{Dirs: dirs, Files: files})
	if err != nil {
		return err
	}
	// Whatever happens below, the final save and lock release must run.
	defer func() {
		if serr := ws.Shutdown(); err == nil {
			err = serr
		}
	}()
	screen, err := newScreen()
	if err != nil {
		return err
	}
	defer screen.Fini()
	return ui.Run(screen, ui.NewApp(ws))
}
