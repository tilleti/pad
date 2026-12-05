package main

import (
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/state"
)

// Crash test for real-file autosave (Phase 3, P3-2, invariants 1 and 2): a
// child process opens a real file and keeps typing into it, with the real
// clock and the real autosave scheduler; the parent kills it at a random
// moment. Afterwards the file must be one complete version of what was typed
// (never a torn write), and a relaunch must show text at least as new as the
// file: from the file itself, or from the recovery copy. Half of the runs have
// autosave off, where only recovery copies carry the text.

const (
	autoHelperEnv = "PAD_AUTOSAVE_HELPER" // marker file path; set in the child only
	autoBase      = "start\n"
)

// autoWord is the n-th typed word; the file always holds autoBase plus a
// whole-number-of-characters prefix of the concatenation of these.
func autoWord(n int) string { return fmt.Sprintf("w%d ", n) }

// isTypedPrefix reports whether text is autoBase followed by a prefix of the
// typed stream.
func isTypedPrefix(text string) bool {
	rest, ok := strings.CutPrefix(text, autoBase)
	if !ok {
		return false
	}
	var sb strings.Builder
	for n := 0; sb.Len() < len(rest); n++ {
		sb.WriteString(autoWord(n))
	}
	return strings.HasPrefix(sb.String(), rest)
}

// TestAutosaveCrashHelper is not a test: it is the child process of
// TestAutosaveCrashRecovery.
func TestAutosaveCrashHelper(t *testing.T) {
	marker := os.Getenv(autoHelperEnv)
	if marker == "" {
		t.Skip("child process of TestAutosaveCrashRecovery")
	}
	dirs, err := state.ResolveDefault(os.Getenv("PAD_CRASH_POOL"))
	if err != nil {
		t.Fatal(err)
	}
	ws, err := app.Start(app.StartOptions{Dirs: dirs, Files: []string{os.Getenv("PAD_CRASH_FILE")}})
	if err != nil {
		t.Fatal(err)
	}
	if os.Getenv("PAD_CRASH_AUTOSAVE") == "off" {
		if err := ws.SetAutosaveFiles(false); err != nil {
			t.Fatal(err)
		}
	}
	d := ws.ActiveDoc()
	_ = os.WriteFile(marker, []byte("go"), 0o600) // typing starts now
	// pump is what the event loop does between keys: start due writes and
	// apply finished ones.
	pump := func() {
		ws.Tick()
		for drained := false; !drained; {
			select {
			case f := <-ws.Results():
				f()
			default:
				drained = true
			}
		}
	}
	end := time.Now().Add(30 * time.Second)
	for n := 0; time.Now().Before(end); n++ {
		for _, r := range autoWord(n) {
			d.Buf.Insert(d.Buf.DocEndPos(), string(r))
			pump()
			time.Sleep(time.Millisecond)
		}
		if n%8 == 7 { // a pause: the 750 ms debounce fires
			for until := time.Now().Add(900 * time.Millisecond); time.Now().Before(until); {
				pump()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	os.Exit(0)
}

func TestAutosaveCrashRecovery(t *testing.T) {
	iterations := 16
	if testing.Short() {
		iterations = 6
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	seed := time.Now().UnixNano()
	rng := rand.New(rand.NewSource(seed))

	for it := 0; it < iterations; it++ {
		mode := "on"
		if it%2 == 1 {
			mode = "off"
		}
		root := t.TempDir()
		t.Setenv("PAD_STATE", filepath.Join(root, "state"))
		poolDir := filepath.Join(root, "pool")
		file := filepath.Join(root, "work.txt")
		if err := os.WriteFile(file, []byte(autoBase), 0o644); err != nil {
			t.Fatal(err)
		}
		marker := filepath.Join(root, "started")

		cmd := exec.Command(exe, "-test.run=^TestAutosaveCrashHelper$")
		cmd.Stderr = os.Stderr
		cmd.Env = append(os.Environ(), autoHelperEnv+"="+marker, "PAD_CRASH_POOL="+poolDir,
			"PAD_CRASH_FILE="+file, "PAD_CRASH_AUTOSAVE="+mode)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		// Wait for typing to start, then let it run for a random while; the
		// child pauses now and then so the debounced autosave fires, and the
		// kill lands before, during or after a write across many runs.
		limit := time.Now().Add(30 * time.Second)
		for time.Now().Before(limit) {
			if _, err := os.Stat(marker); err == nil {
				break
			}
			time.Sleep(5 * time.Millisecond)
		}
		delay := time.Duration(20+rng.Intn(3000)) * time.Millisecond
		time.Sleep(delay)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		ctx := fmt.Sprintf("iteration %d (autosave %s, seed %d, killed %v after typing began)", it, mode, seed, delay)

		onDisk, err := os.ReadFile(file)
		if err != nil {
			t.Fatalf("%s: %v", ctx, err)
		}
		if !isTypedPrefix(string(onDisk)) {
			t.Fatalf("%s: the file holds %q, not a complete version of what was typed", ctx, onDisk)
		}
		if entries, _ := filepath.Glob(filepath.Join(root, "work.conflict-*")); len(entries) != 0 {
			t.Fatalf("%s: unexpected conflict copies %v", ctx, entries)
		}
		if mode == "on" && delay > 2500*time.Millisecond && len(onDisk) == len(autoBase) {
			t.Fatalf("%s: autosave never wrote after %v of typing", ctx, delay)
		}

		// Relaunch: the newest text is on screen, from the file or a recovery copy.
		dirs, err := state.ResolveDefault(poolDir)
		if err != nil {
			t.Fatal(err)
		}
		ws, err := app.Start(app.StartOptions{Dirs: dirs, Files: []string{file}})
		if err != nil {
			t.Fatalf("%s: restart: %v", ctx, err)
		}
		if !ws.First() {
			t.Fatalf("%s: the killed process still holds the instance lock", ctx)
		}
		var shown string
		for _, d := range ws.Docs() {
			if d.Path == file {
				shown = string(d.Buf.Bytes())
			}
		}
		if !isTypedPrefix(shown) || len(shown) < len(onDisk) {
			t.Fatalf("%s: relaunch shows %q but the file has %q", ctx, shown, onDisk)
		}
		if err := ws.Shutdown(); err != nil {
			t.Fatalf("%s: shutdown: %v", ctx, err)
		}
		// The quit flush wrote the shown text (autosave on) or left it for
		// Ctrl+S (off): either way no text vanished.
		after, _ := os.ReadFile(file)
		if len(after) < len(onDisk) || !isTypedPrefix(string(after)) {
			t.Fatalf("%s: after relaunch and quit the file holds %q", ctx, after)
		}
	}
}
