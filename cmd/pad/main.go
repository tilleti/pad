// Command pad is the PAD terminal editor entry point.
package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/clipboard"
	"github.com/tilleti/pad/internal/config"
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
	poolFlag := fs.String("pool", "", "pool folder, or the name of a [pool.<name>] in settings.toml (default: PAD_POOL, then the platform default)")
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
	// The settings file is read first because it defines named pools, which
	// decide which pool opens. A missing or broken file never stops startup:
	// the loader then holds the defaults and the workspace shows the problem.
	home, _ := os.UserHomeDir()
	cfgPath, _ := config.Path(os.Getenv, runtime.GOOS, home) // "" if unknown
	settings := config.NewLoader(cfgPath, home)
	settings.Reload(true)
	dirs, err := state.ResolveDefaultNamed(poolFlag, settings.Config().PoolPaths())
	if err != nil {
		return err
	}
	ws, err := app.Start(app.StartOptions{Dirs: dirs, Files: files, Settings: settings})
	if err != nil {
		return err
	}
	// The hint is optional: without it changes are found on focus gain and at
	// save time, so a failure here is not fatal.
	_ = ws.StartWatching()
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
	opts := clipboard.Options{}
	// OSC 52 is optional: only the real terminal screen can send it.
	if c, ok := screen.(interface{ SetClipboard(string) }); ok {
		opts.OSC52 = c.SetClipboard
	}
	a := ui.NewApp(ws)
	a.AfterFirstDraw = func() {
		ws.StartLSP()
		ws.StartSpell()
	}
	a.SetClipboard(clipboard.New(opts))
	a.SetPoolName(dirs.PoolLabel()) // "" for the platform default (P3-12)
	return ui.Run(screen, a)
}
