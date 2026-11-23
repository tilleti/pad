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
	"github.com/tilleti/pad/internal/term/api"
)

// The crash test (Phase 1 acceptance): the real app loop runs in a child
// process on an in-memory screen, fed typed keys with the real clock. The
// parent kills the child at a random moment (SIGKILL / TerminateProcess), then
// checks that no text was lost or corrupted and that the session restores.

const crashHelperEnv = "PAD_CRASH_HELPER"

// crashScript is what the helper types: one text per tab, with Ctrl+N between.
// The parent knows it too, so it can check what survived is a prefix.
func crashScript() []string {
	var texts []string
	for i := 0; i < 3; i++ {
		var sb strings.Builder
		fmt.Fprintf(&sb, "tab%d:", i)
		for j := 0; sb.Len() < 80; j++ {
			fmt.Fprintf(&sb, " w%d", j)
			if j%6 == 5 {
				sb.WriteByte('\n')
			}
		}
		texts = append(texts, sb.String())
	}
	return texts
}

// TestCrashHelper is not a test: it is the child process of TestCrashRecovery.
func TestCrashHelper(t *testing.T) {
	if os.Getenv(crashHelperEnv) == "" {
		t.Skip("child process of TestCrashRecovery")
	}
	f := api.NewFake(80, 24)
	newScreen = func() (api.Screen, error) { return f, nil }
	go func() {
		_ = os.WriteFile(os.Getenv(crashHelperEnv), []byte("go"), 0o600) // marks the start of typing
		for i, text := range crashScript() {
			if i > 0 {
				f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "n", Mods: api.ModCtrl})
			}
			for _, r := range text {
				f.Type(string(r))
				time.Sleep(time.Millisecond)
			}
		}
		time.Sleep(30 * time.Second) // wait to be killed
		f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "q", Mods: api.ModCtrl})
	}()
	os.Exit(run([]string{"--pool", os.Getenv("PAD_CRASH_POOL")}, os.Stdout, os.Stderr))
}

func TestCrashRecovery(t *testing.T) {
	iterations := 50
	if testing.Short() {
		iterations = 10
	}
	seed := time.Now().UnixNano()
	rng := rand.New(rand.NewSource(seed))
	texts := crashScript()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	for it := 0; it < iterations; it++ {
		root := t.TempDir()
		poolDir := filepath.Join(root, "pool")
		marker := filepath.Join(root, "started")
		t.Setenv("PAD_STATE", filepath.Join(root, "state"))

		cmd := exec.Command(exe, "-test.run=^TestCrashHelper$")
		cmd.Env = append(os.Environ(), crashHelperEnv+"="+marker, "PAD_CRASH_POOL="+poolDir)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		delay := time.Duration(20+rng.Intn(1200)) * time.Millisecond
		time.Sleep(delay)
		killedAt := time.Now()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		var typedFor time.Duration // how long the child had been typing
		if fi, err := os.Stat(marker); err == nil {
			typedFor = time.Since(fi.ModTime())
		}
		ctx := fmt.Sprintf("iteration %d (seed %d, killed after %v, typing for %v)", it, seed, delay, typedFor)

		// 1. Every scratch on disk holds a prefix of exactly one tab's text.
		check := func(when string) map[string]string {
			files := map[string]string{}
			ents, _ := os.ReadDir(poolDir)
			for _, e := range ents {
				if strings.HasPrefix(e.Name(), ".") {
					continue // a temp file from an interrupted write
				}
				b, err := os.ReadFile(filepath.Join(poolDir, e.Name()))
				if err != nil {
					t.Fatalf("%s %s: %v", ctx, when, err)
				}
				ok := false
				for _, full := range texts {
					if strings.HasPrefix(full, string(b)) && len(b) > 0 {
						ok = true
					}
				}
				if !ok {
					t.Fatalf("%s %s: %s holds %q, not a prefix of anything typed", ctx, when, e.Name(), b)
				}
				files[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))] = string(b)
			}
			return files
		}
		before := check("after kill")

		// 2. Relaunch: the session restores, and starting up changes nothing.
		dirs, err := state.ResolveDefault(poolDir)
		if err != nil {
			t.Fatal(err)
		}
		ws, err := app.Start(app.StartOptions{Dirs: dirs})
		if err != nil {
			t.Fatalf("%s: restart: %v", ctx, err)
		}
		if !ws.First() {
			t.Fatalf("%s: the killed process still holds the instance lock", ctx)
		}
		for _, d := range ws.Docs() {
			if d.ID == "" {
				continue
			}
			if got, ok := before[d.ID]; !ok || got != string(d.Buf.Bytes()) {
				t.Fatalf("%s: restored tab %s has %q, disk has %q", ctx, d.ID, d.Buf.Bytes(), got)
			}
		}
		// A scratch last written well before the kill had time to reach the
		// session, so its tab must be back.
		for id := range before {
			matches, _ := filepath.Glob(filepath.Join(poolDir, id+".*"))
			if len(matches) != 1 {
				continue
			}
			fi, err := os.Stat(matches[0])
			if err != nil || killedAt.Sub(fi.ModTime()) < 750*time.Millisecond {
				continue
			}
			found := false
			for _, d := range ws.Docs() {
				found = found || d.ID == id
			}
			if !found {
				t.Fatalf("%s: scratch %s was saved %v before the kill but its tab did not come back", ctx, id, killedAt.Sub(fi.ModTime()))
			}
		}
		if err := ws.Shutdown(); err != nil {
			t.Fatalf("%s: shutdown: %v", ctx, err)
		}
		after := check("after relaunch")
		if len(after) != len(before) {
			t.Fatalf("%s: relaunch changed the pool: %d -> %d scratches", ctx, len(before), len(after))
		}
		for id, text := range before {
			if after[id] != text {
				t.Fatalf("%s: relaunch changed %s: %q -> %q", ctx, id, text, after[id])
			}
		}
	}
}
