// Command pad is the PAD terminal editor entry point.
package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/tilleti/pad/internal/buffer"
	"github.com/tilleti/pad/internal/store"
	"github.com/tilleti/pad/internal/term"
	"github.com/tilleti/pad/internal/ui"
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

	ed, err := newEditor(fs.Arg(0))
	if err != nil {
		fmt.Fprintln(stderr, "pad:", err)
		return 1
	}
	if err := runEditor(ed); err != nil {
		fmt.Fprintln(stderr, "pad:", err)
		return 1
	}
	return 0
}

// newEditor builds the editor for the optional file argument: an empty
// in-memory buffer, or the file's contents. Nothing is written back yet.
func newEditor(file string) (*ui.Editor, error) {
	var data []byte
	title := "Untitled"
	if file != "" {
		var err error
		if data, _, err = store.Read(file); err != nil {
			return nil, err
		}
		title = filepath.Base(file)
	}
	buf, err := buffer.New(data)
	notice := "(not saved: Phase 1 in progress)"
	if errors.Is(err, buffer.ErrInvalidUTF8) {
		notice = "(read-only: not valid UTF-8)"
	} else if err != nil {
		return nil, err
	}
	ed := ui.NewEditor(buf)
	ed.Title = title
	ed.Notice = notice
	return ed, nil
}

// runEditor takes over the terminal until the user quits.
func runEditor(ed *ui.Editor) error {
	screen, err := term.New()
	if err != nil {
		return err
	}
	defer screen.Fini()
	return ui.Run(screen, ed)
}
