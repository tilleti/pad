// Spike 3 (Phase 0): clipboard tester. THROWAWAY CODE.
//
// Compares tcell's OSC 52 clipboard (SetClipboard/GetClipboard) with native
// OS clipboard tools (package native). Every action is logged to
// clipboard-<timestamp>.log; on exit a results table is written to
// clipboard-<TERM_PROGRAM>-<timestamp>.md.
//
// Run:  go run ./spikes/clipboard            (flag -limit N sets tcell's inbound
// control-string limit in bytes, default 65536; 0 = unlimited)
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gdamore/tcell/v3"
	"github.com/tilleti/pad/spikes/clipboard/native"
)

const readTimeout = 3 * time.Second

type result struct {
	action, outcome string
}

var (
	screen   tcell.Screen
	logFile  *os.File
	lines    []string
	results  []result
	backend  *native.Backend
	nativeEr error
	// internal is the planned fallback: an in-process clipboard.
	internal string
)

func logf(format string, a ...any) {
	msg := fmt.Sprintf(format, a...)
	fmt.Fprintf(logFile, "%s  %s\n", time.Now().Format("15:04:05.000"), msg)
	lines = append(lines, msg)
}

func record(action, outcome string) {
	results = append(results, result{action, outcome})
	logf("RESULT %s: %s", action, outcome)
}

func env(k string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return "(unset)"
}

func isSet(k string) string {
	if os.Getenv(k) != "" {
		return "yes"
	}
	return "no"
}

func termProgram() string {
	if v := os.Getenv("TERM_PROGRAM"); v != "" {
		return v
	}
	return "unknown"
}

func header() []string {
	nb := "none"
	if backend != nil {
		nb = backend.Name
	}
	return []string{
		"PAD clipboard spike (log " + logName + ")",
		fmt.Sprintf("TERM=%s  TERM_PROGRAM=%s  TMUX=%s  SSH=%s",
			env("TERM"), env("TERM_PROGRAM"), isSet("TMUX"),
			map[bool]string{true: "yes", false: "no"}[os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != ""]),
		fmt.Sprintf("tcell HasClipboard()=%v   native backend: %s", screen.HasClipboard(), nb),
		"",
		"[1] copy test string via OSC 52 (tcell SetClipboard)",
		"[2] read clipboard via OSC 52 (tcell GetClipboard, 3s timeout)",
		"[3] copy test string via native tool    [4] read via native tool",
		"[5] size test (1KB 10KB 100KB 1MB)      [6] fallback detection",
		"[q] quit (writes results .md)",
		"",
	}
}

var logName string

func draw() {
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
	y := 0
	for _, l := range header() {
		put(y, l)
		y++
	}
	room := h - y
	start := 0
	if room > 0 && len(lines) > room {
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

// nextEvent waits for one event, redrawing is the caller's job.
func nextEvent(timeout time.Duration) (tcell.Event, bool) {
	var tc <-chan time.Time
	if timeout > 0 {
		tc = time.After(timeout)
	}
	select {
	case ev, ok := <-screen.EventQ():
		if !ok {
			return nil, false
		}
		return ev, true
	case <-tc:
		return nil, false
	}
}

// waitKey blocks until a key press arrives.
func waitKey(prompt string) {
	logf("%s", prompt)
	draw()
	for {
		ev, ok := nextEvent(0)
		if !ok {
			return
		}
		if k, isKey := ev.(*tcell.EventKey); isKey && k.Pressed() {
			return
		}
		if _, r := ev.(*tcell.EventResize); r {
			screen.Sync()
			draw()
		}
	}
}

// readOSC52 sends GetClipboard and waits up to readTimeout for EventClipboard.
func readOSC52() ([]byte, bool) {
	screen.GetClipboard()
	deadline := time.Now().Add(readTimeout)
	for {
		left := time.Until(deadline)
		if left <= 0 {
			return nil, false
		}
		ev, ok := nextEvent(left)
		if !ok {
			return nil, false
		}
		if c, isClip := ev.(*tcell.EventClipboard); isClip {
			return c.Data(), true
		}
		// ignore other events (key releases, resize, ...) while waiting
	}
}

func testString() string {
	return "PAD clipboard test " + time.Now().Format("15:04:05") + " — héllo 日本語 🙂\nline two\ttab"
}

func preview(b []byte) string {
	s := string(b)
	if !utf8.Valid(b) {
		return fmt.Sprintf("(%d bytes, not valid UTF-8)", len(b))
	}
	if len(s) > 60 {
		s = s[:60] + "..."
	}
	return fmt.Sprintf("%d bytes: %q", len(b), s)
}

func doOSCWrite() {
	s := testString()
	screen.SetClipboard([]byte(s))
	logf("OSC52 sent %d bytes: %q", len(s), s)
	record("OSC52 write", fmt.Sprintf("sent %d bytes (check by pasting elsewhere: did it arrive?)", len(s)))
	internal = s
}

func doOSCRead() {
	logf("OSC52 read requested, waiting %s ...", readTimeout)
	draw()
	data, ok := readOSC52()
	if !ok {
		record("OSC52 read", "no response")
		return
	}
	record("OSC52 read", "response: "+preview(data))
}

func doNativeWrite() {
	if backend == nil {
		record("native write", "unavailable: "+nativeEr.Error())
		return
	}
	s := testString()
	if err := backend.Write(s); err != nil {
		record("native write", "error: "+err.Error())
		return
	}
	record("native write", fmt.Sprintf("ok via %s (%d bytes)", backend.Name, len(s)))
}

func doNativeRead() {
	if backend == nil {
		record("native read", "unavailable: "+nativeEr.Error())
		return
	}
	s, err := backend.Read()
	if err != nil {
		record("native read", "error: "+err.Error())
		return
	}
	record("native read", "ok: "+preview([]byte(s)))
}

func sizeString(n int) string {
	const unit = "0123456789abcdefghijklmnopqrstuvwxyz\n"
	end := fmt.Sprintf("<END-%d>", n)
	var sb strings.Builder
	for sb.Len() < n-len(end) {
		sb.WriteString(unit)
	}
	s := sb.String()[:n-len(end)] + end
	return s
}

func doSizeTest() {
	for _, n := range []int{1 << 10, 10 << 10, 100 << 10, 1 << 20} {
		name := fmt.Sprintf("OSC52 size %dKB", n>>10)
		s := sizeString(n)
		screen.SetClipboard([]byte(s))
		logf("%s: sent %d bytes (ends with <END-%d>)", name, len(s), n)
		waitKey(fmt.Sprintf("Copied %d bytes. Paste elsewhere and check it ends with <END-%d>. Press a key.", n, n))
		logf("%s: reading back ...", name)
		draw()
		data, ok := readOSC52()
		switch {
		case !ok:
			record(name, "written (verify by paste); read-back: no response")
		case len(data) == len(s):
			record(name, fmt.Sprintf("written (verify by paste); read-back: full %d bytes", len(data)))
		default:
			record(name, fmt.Sprintf("written (verify by paste); read-back: PARTIAL/DIFFERENT %d of %d bytes", len(data), len(s)))
		}
	}
}

func doFallback() {
	_, oscOK := func() ([]byte, bool) { screen.SetClipboard([]byte("PAD probe")); return readOSC52() }()
	nativeOK := backend != nil
	switch {
	case nativeOK && oscOK:
		record("fallback", "native tool and OSC 52 read both work: no fallback needed")
	case nativeOK:
		record("fallback", "native tool works; OSC 52 read silent: use native for paste")
	case oscOK:
		record("fallback", "no native tool, OSC 52 read works: use OSC 52 both ways")
	default:
		record("fallback", "NO native tool and NO OSC 52 read response: PLANNED BEHAVIOR = internal clipboard only; copy still emits OSC 52 (write-only, may work); show notice \"System clipboard unavailable; copy/paste works inside PAD only\"")
	}
}

func writeReport(started time.Time) {
	tp := termProgram()
	name := fmt.Sprintf("clipboard-%s-%s.md", strings.ReplaceAll(tp, "/", "_"), started.Format("20060102-150405"))
	var sb strings.Builder
	fmt.Fprintf(&sb, "# Clipboard spike results\n\n")
	fmt.Fprintf(&sb, "- Date: %s\n- TERM: %s\n- TERM_PROGRAM: %s\n- TMUX: %s\n- SSH: %v\n- HasClipboard(): %v\n- Native backend: %s\n- Control string limit flag: %d\n\n",
		started.Format(time.RFC3339), env("TERM"), env("TERM_PROGRAM"), isSet("TMUX"),
		os.Getenv("SSH_TTY") != "" || os.Getenv("SSH_CONNECTION") != "",
		hasClip, backendName(), *limit)
	sb.WriteString("| Action | Outcome |\n|---|---|\n")
	for _, r := range results {
		fmt.Fprintf(&sb, "| %s | %s |\n", r.action, strings.ReplaceAll(r.outcome, "|", "\\|"))
	}
	sb.WriteString("\n## Owner notes (fill in)\n\n- Did OSC 52 write reach the system clipboard (paste elsewhere)? \n- Largest size that pasted correctly: \n")
	if err := os.WriteFile(name, []byte(sb.String()), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "report:", err)
		return
	}
	fmt.Println("wrote", name)
}

var (
	hasClip bool
	limit   = flag.Int("limit", 65536, "tcell inbound control-string limit in bytes (0 = unlimited)")
)

func backendName() string {
	if backend == nil {
		return "none"
	}
	return backend.Name
}

func main() {
	flag.Parse()
	started := time.Now()
	var err error
	screen, err = tcell.NewScreen(tcell.OptControlStringLimit(*limit))
	if err != nil {
		fmt.Fprintln(os.Stderr, "NewScreen:", err)
		os.Exit(1)
	}
	if err := screen.Init(); err != nil {
		fmt.Fprintln(os.Stderr, "Init:", err)
		os.Exit(1)
	}
	logName = fmt.Sprintf("clipboard-%s.log", started.Format("20060102-150405"))
	logFile, err = os.Create(logName)
	if err != nil {
		screen.Fini()
		fmt.Fprintln(os.Stderr, "log file:", err)
		os.Exit(1)
	}
	defer logFile.Close()
	hasClip = screen.HasClipboard()
	backend, nativeEr = native.Detect()
	fmt.Fprintf(logFile, "# TERM=%s TERM_PROGRAM=%s TMUX=%s HasClipboard=%v native=%s\n",
		env("TERM"), env("TERM_PROGRAM"), isSet("TMUX"), hasClip, backendName())

	draw()
	quit := false
	for !quit {
		ev, ok := nextEvent(0)
		if !ok {
			break
		}
		switch e := ev.(type) {
		case *tcell.EventResize:
			screen.Sync()
		case *tcell.EventKey:
			if !e.Pressed() {
				break
			}
			logf("key %q", e.Str())
			switch e.Str() {
			case "1":
				doOSCWrite()
			case "2":
				doOSCRead()
			case "3":
				doNativeWrite()
			case "4":
				doNativeRead()
			case "5":
				doSizeTest()
			case "6":
				doFallback()
			case "q", "Q":
				quit = true
			}
		}
		draw()
	}
	screen.Fini()
	writeReport(started)
}
