package main

import (
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/gdamore/tcell/v3"
)

func ctrl(c rune) expect {
	return expect{Label: "Ctrl+" + strings.ToUpper(string(c)), Key: tcell.KeyRune, Str: string(c), Mod: tcell.ModCtrl}
}

func named(label, hint string, k tcell.Key, mod tcell.ModMask) expect {
	return expect{Label: label, Hint: hint, Key: k, Mod: mod}
}

func altRune(c rune) expect {
	return expect{Label: "Alt+" + string(c), Key: tcell.KeyRune, Str: string(c), Mod: tcell.ModAlt}
}

// guidedSteps is the fixed list of keys, in order.
func guidedSteps() []expect {
	var s []expect
	for _, c := range "npswfzyxcvaqr" {
		s = append(s, ctrl(c))
	}
	h := ctrl('h')
	h.Hint = "legacy terminals often send this as Backspace"
	i := ctrl('i')
	i.Hint = "legacy terminals often send this as Tab"
	m := ctrl('m')
	m.Hint = "legacy terminals often send this as Enter"
	br := expect{Label: "Ctrl+[", Key: tcell.KeyRune, Str: "[", Mod: tcell.ModCtrl,
		Hint: "press ONCE (legacy terminals send Esc; Esc twice quickly quits)"}
	s = append(s, h, i, m, br)
	s = append(s,
		named("Shift+Tab", "", tcell.KeyTab, tcell.ModShift),
		expect{Label: "Ctrl+Shift+F", Key: tcell.KeyRune, Str: "f", Mod: tcell.ModCtrl | tcell.ModShift},
		expect{Label: "Ctrl+Shift+P", Key: tcell.KeyRune, Str: "p", Mod: tcell.ModCtrl | tcell.ModShift},
		named("Ctrl+Tab", "", tcell.KeyTab, tcell.ModCtrl),
		named("Ctrl+Shift+Tab", "", tcell.KeyTab, tcell.ModCtrl|tcell.ModShift),
	)
	arrows := []struct {
		n string
		k tcell.Key
	}{{"Left", tcell.KeyLeft}, {"Right", tcell.KeyRight}, {"Up", tcell.KeyUp}, {"Down", tcell.KeyDown}}
	for _, a := range arrows {
		s = append(s, named("Alt+"+a.n, "Mac: Option+arrow", a.k, tcell.ModAlt))
	}
	s = append(s, altRune('a'), altRune('1'), altRune('2'))
	for _, a := range arrows {
		s = append(s, named("Shift+"+a.n, "", a.k, tcell.ModShift))
	}
	s = append(s,
		named("Ctrl+Left", "", tcell.KeyLeft, tcell.ModCtrl),
		named("Ctrl+Right", "", tcell.KeyRight, tcell.ModCtrl),
		named("Home", "Mac laptop: try Fn+Left", tcell.KeyHome, 0),
		named("End", "Mac laptop: try Fn+Right", tcell.KeyEnd, 0),
		named("PgUp", "Mac laptop: try Fn+Up", tcell.KeyPgUp, 0),
		named("PgDn", "Mac laptop: try Fn+Down", tcell.KeyPgDn, 0),
		named("Delete", "Mac laptop: try Fn+Backspace", tcell.KeyDelete, 0),
		named("Insert", "Mac laptop: often absent; wait for MISSING", tcell.KeyInsert, 0),
		named("Ctrl+PgUp", "", tcell.KeyPgUp, tcell.ModCtrl),
		named("Ctrl+PgDn", "", tcell.KeyPgDn, tcell.ModCtrl),
		named("Shift+Home", "", tcell.KeyHome, tcell.ModShift),
		named("Shift+End", "", tcell.KeyEnd, tcell.ModShift),
	)
	for n := 0; n < 12; n++ {
		s = append(s, named(fmt.Sprintf("F%d", n+1), "Mac laptop: may need Fn", tcell.KeyF1+tcell.Key(n), 0))
	}
	return s
}

// stepResult is the recorded outcome for one step.
type stepResult struct {
	Exp    expect
	Status Status
	Arrive string // what arrived (empty for MISSING / NOT TESTED)
}

type guidedConfig struct {
	Steps   []expect
	Capture time.Duration // wait for the first key event
	Drain   time.Duration // pause after capture to swallow extra events
	Header  string        // shown on every screen
}

func defaultGuidedConfig() guidedConfig {
	return guidedConfig{Steps: guidedSteps(), Capture: 6 * time.Second, Drain: 1500 * time.Millisecond}
}

// splitSteps are the Phase 3 key candidates for split panes (P3-9): split
// right and focus the next pane. Run with -guided -set split.
func splitSteps() []expect {
	bs := expect{Label: "Ctrl+\\", Key: tcell.KeyRune, Str: "\\", Mod: tcell.ModCtrl,
		Hint: "candidate: View: Split Right"}
	bt := altRune('`')
	bt.Hint = "candidate: View: Focus Next Pane"
	o := altRune('o')
	o.Hint = "candidate: View: Focus Next Pane (Mac: needs Option as Meta)"
	ab := altRune('\\')
	ab.Hint = "candidate: View: Split Down"
	cb := expect{Label: "Ctrl+]", Key: tcell.KeyRune, Str: "]", Mod: tcell.ModCtrl,
		Hint: "candidate: View: Focus Next Pane"}
	return []expect{bs, ab, bt, o, cb}
}

// lspSteps are the Phase 4 key candidates (P4-19): completion, go to
// definition and back, hover, next/previous problem. Run with -guided -set lsp.
func lspSteps() []expect {
	with := func(e expect, hint string) expect { e.Hint = hint; return e }
	return []expect{
		with(expect{Label: "Ctrl+Space", Key: tcell.KeyRune, Str: " ", Mod: tcell.ModCtrl}, "candidate: Code: Complete (macOS may use it to switch input sources)"),
		with(named("F12", "", tcell.KeyF12, 0), "candidate: Code: Go to Definition"),
		with(altRune('d'), "candidate: Code: Go to Definition"),
		with(altRune('-'), "candidate: Code: Go Back"),
		with(altRune(','), "candidate: Code: Go Back"),
		with(altRune('k'), "candidate: Code: Show Hover"),
		with(altRune('h'), "candidate: Code: Show Hover"),
		with(named("F8", "", tcell.KeyF8, 0), "candidate: Problems: Next"),
		with(named("Shift+F8", "", tcell.KeyF8, tcell.ModShift), "candidate: Problems: Previous"),
		with(altRune('e'), "candidate: Problems: Next"),
	}
}

// runGuided walks all steps. It returns early (remaining steps NOT TESTED) when
// Esc is pressed twice quickly during the drain phase after a capture; the step
// being tested then is also NOT TESTED. Results always has len(cfg.Steps) rows.
func runGuided(screen tcell.Screen, cfg guidedConfig) []stepResult {
	results := make([]stepResult, len(cfg.Steps))
	for i, e := range cfg.Steps {
		results[i] = stepResult{Exp: e, Status: StatusNotTested}
	}
	events := screen.EventQ()

	show := func(i int, status string) {
		screen.Clear()
		w, _ := screen.Size()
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
		put(0, cfg.Header)
		put(2, fmt.Sprintf("Step %d of %d", i+1, len(cfg.Steps)))
		put(4, "Press: "+cfg.Steps[i].Label)
		if h := cfg.Steps[i].Hint; h != "" {
			put(5, "Hint: "+h)
		}
		put(7, status)
		put(9, "Nothing in 6s = MISSING. Esc twice quickly = quit early (results are still saved).")
		screen.Show()
	}

	for i, e := range cfg.Steps {
		show(i, "Waiting for key...")
		var first *tcell.EventKey
		timer := time.NewTimer(cfg.Capture)
	capture:
		for first == nil {
			select {
			case ev, ok := <-events:
				if !ok {
					timer.Stop()
					return results
				}
				switch k := ev.(type) {
				case *tcell.EventKey:
					if k.Pressed() {
						first = k
					}
				case *tcell.EventResize:
					screen.Sync()
				}
			case <-timer.C:
				break capture
			}
		}
		timer.Stop()
		if first == nil {
			results[i].Status = StatusMissing
			show(i, "MISSING (nothing arrived)")
			continue
		}

		res := &results[i]
		res.Status = classify(e, first)
		res.Arrive = describe(first)
		show(i, fmt.Sprintf("%s: arrived as %s", res.Status, res.Arrive))

		// Drain phase: collect extra events (Alt as Esc+key, paste, repeats).
		var extras []string
		lastEsc := time.Time{}
		if first.Key() == tcell.KeyEscape {
			lastEsc = time.Now()
		}
		drain := time.NewTimer(cfg.Drain)
	drainLoop:
		for {
			select {
			case ev, ok := <-events:
				if !ok {
					drain.Stop()
					return results
				}
				k, isKey := ev.(*tcell.EventKey)
				if !isKey || !k.Pressed() {
					continue
				}
				if k.Key() == tcell.KeyEscape {
					if !lastEsc.IsZero() && time.Since(lastEsc) < 600*time.Millisecond {
						drain.Stop()
						res.Status, res.Arrive = StatusNotTested, ""
						return results
					}
					lastEsc = time.Now()
				}
				extras = append(extras, k.Name())
			case <-drain.C:
				break drainLoop
			}
		}
		if len(extras) > 0 {
			res.Arrive += fmt.Sprintf("; +%d extra: %s", len(extras), strings.Join(extras, ", "))
		}
	}
	return results
}

// writeReport writes the markdown results file contents.
func writeReport(w io.Writer, term, termProgram string, proto tcell.KeyProtocol, results []stepResult) {
	fmt.Fprintf(w, "# Key-input guided results\n\n")
	fmt.Fprintf(w, "- TERM: `%s`\n- TERM_PROGRAM: `%s`\n- Keyboard protocol: %d (%s)\n\n", term, termProgram, int(proto), protoName(proto))
	fmt.Fprintln(w, "| Key | Result | Arrived as |")
	fmt.Fprintln(w, "|---|---|---|")
	for _, r := range results {
		arrived := strings.ReplaceAll(r.Arrive, "|", `\|`)
		if arrived == "" {
			arrived = "-"
		}
		fmt.Fprintf(w, "| %s | %s | %s |\n", strings.ReplaceAll(r.Exp.Label, "|", `\|`), r.Status, arrived)
	}
}

func protoName(p tcell.KeyProtocol) string {
	switch p {
	case tcell.LegacyKeyboard:
		return "legacy"
	case tcell.KittyKeyboard:
		return "kitty"
	case tcell.Win32Keyboard:
		return "win32"
	case tcell.XTermKeyboard:
		return "xterm modifyOtherKeys"
	}
	return "unknown"
}
