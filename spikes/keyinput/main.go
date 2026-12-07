// Spike 1 (Phase 0): key-input tester. THROWAWAY CODE.
//
// Puts the terminal in raw mode and shows what tcell delivers for every key
// press, so we learn which keys PAD can rely on in which terminals.
// Esc pressed twice quickly exits. Every event is also appended to a log file
// (keyinput-<timestamp>.log in the current directory) for pasting into
// docs/spikes/key-input.md.
//
// Guided mode: go run ./spikes/keyinput -guided  (see guided.go)
//
// Run:  go mod tidy && go run ./spikes/keyinput
// Note: written against tcell v3.6.0 (Screen.EventQ, EventKey.Str/Pressed/Repeat).
// If the compiler complains, paste the error back.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/gdamore/tcell/v3"
)

var checklist = []string{
	"Ctrl+N  Ctrl+P  Ctrl+S  Ctrl+W  Ctrl+F  Ctrl+Z  Ctrl+Y  Ctrl+X  Ctrl+C  Ctrl+V  Ctrl+A  Ctrl+Q",
	"Ctrl+H  Ctrl+R  Ctrl+I  Ctrl+M  Ctrl+[   (ambiguity checks: Backspace, Tab, Enter, Esc)",
	"Ctrl+Shift+F  Ctrl+Shift+P  Ctrl+Tab  Ctrl+Shift+Tab",
	"Alt+Left  Alt+Right  Alt+Up  Alt+Down  Alt+letter",
	"Shift+arrows  Ctrl+arrows  Home  End  PgUp  PgDn  Delete  Insert",
	"F1 .. F12",
	"Also try: paste some text (bracketed paste), and resize the window.",
	"Esc twice quickly = quit",
}

// stepSet is the -set flag (throwaway spike code: a package variable is fine).
var stepSet = "all"

func main() {
	guided := flag.Bool("guided", false, "walk through a fixed key checklist and write a markdown results table")
	set := flag.String("set", "all", "guided key set: all, split (Phase 3 split-pane key candidates) or lsp (Phase 4 LSP key candidates)")
	flag.Parse()
	stepSet = *set
	screen, err := tcell.NewScreen()
	if err != nil {
		fmt.Fprintln(os.Stderr, "NewScreen:", err)
		os.Exit(1)
	}
	if err := screen.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "Init:", err)
		os.Exit(1)
	}
	if *guided {
		path := runGuidedMode(screen)
		screen.Fini()
		if path != "" {
			fmt.Println("Results written to", path)
		}
		return
	}
	defer screen.Fini()

	logName := fmt.Sprintf("keyinput-%s.log", time.Now().Format("20060102-150405"))
	logFile, err := os.Create(logName)
	if err != nil {
		screen.Fini()
		fmt.Fprintln(os.Stderr, "log file:", err)
		os.Exit(1)
	}
	defer logFile.Close()
	fmt.Fprintf(logFile, "# TERM=%s TERM_PROGRAM=%s COLORTERM=%s\n",
		os.Getenv("TERM"), os.Getenv("TERM_PROGRAM"), os.Getenv("COLORTERM"))

	var lines []string
	var lastEsc time.Time

	draw := func() {
		screen.Clear()
		w, h := screen.Size()
		put := func(y int, s string) {
			x := 0
			for _, r := range s {
				if x >= w {
					break
				}
				screen.SetContent(x, y, r, nil, tcell.StyleDefault)
				x++
			}
		}
		put(0, "PAD key-input tester. Log: "+logName)
		y := 2
		for _, c := range checklist {
			put(y, c)
			y++
		}
		y++
		start := 0
		if room := h - y; len(lines) > room && room > 0 {
			start = len(lines) - room
		}
		for _, l := range lines[start:] {
			if y >= h {
				break
			}
			put(y, l)
			y++
		}
		screen.Show()
	}

	screen.EnablePaste()
	fmt.Fprintf(logFile, "# keyboard protocol: %v\n", screen.KeyboardProtocol())
	lines = append(lines, fmt.Sprintf("keyboard protocol: %v", screen.KeyboardProtocol()))

	draw()
	for ev := range screen.EventQ() {
		switch e := ev.(type) {
		case *tcell.EventKey:
			line := fmt.Sprintf("%s  key=%d  str=%q  mods=%d  pressed=%v  repeat=%d",
				e.Name(), int(e.Key()), e.Str(), int(e.Modifiers()), e.Pressed(), e.Repeat())
			lines = append(lines, line)
			fmt.Fprintf(logFile, "%s  %s\n", time.Now().Format("15:04:05.000"), line)
			if e.Key() == tcell.KeyEscape {
				if time.Since(lastEsc) < 600*time.Millisecond {
					return
				}
				lastEsc = time.Now()
			}
		case *tcell.EventResize:
			screen.Sync()
			msg := "(resize event)"
			lines = append(lines, msg)
			fmt.Fprintf(logFile, "%s  %s\n", time.Now().Format("15:04:05.000"), msg)
		default:
			msg := fmt.Sprintf("(other event: %T)", ev)
			lines = append(lines, msg)
			fmt.Fprintf(logFile, "%s  %s\n", time.Now().Format("15:04:05.000"), msg)
		}
		draw()
	}
}

// runGuidedMode runs the checklist on a live screen and writes the markdown
// report to the current directory. It returns the file path ("" on failure).
func runGuidedMode(screen tcell.Screen) string {
	prog := os.Getenv("TERM_PROGRAM")
	cfg := defaultGuidedConfig()
	switch stepSet {
	case "split":
		cfg.Steps = splitSteps()
	case "lsp":
		cfg.Steps = lspSteps()
	}
	cfg.Header = "PAD key-input guided mode. Terminal: " + prog + " TERM=" + os.Getenv("TERM")
	results := runGuided(screen, cfg)
	name := prog
	if name == "" {
		name = "unknown"
	}
	path := fmt.Sprintf("keyinput-guided-%s-%s.md", name, time.Now().Format("20060102-150405"))
	f, err := os.Create(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, "report file:", err)
		return ""
	}
	defer f.Close()
	writeReport(f, os.Getenv("TERM"), prog, screen.KeyboardProtocol(), results)
	return path
}
