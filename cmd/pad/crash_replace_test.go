package main

import (
	"context"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/pool"
	"github.com/tilleti/pad/internal/search"
	"github.com/tilleti/pad/internal/state"
)

// Crash test for replace across files (Phase 2 acceptance 4, invariant 2): a
// child process searches a folder and a pool and applies a replacement to all
// of them (app.Workspace.ApplyReplace, the code behind the overlay's Enter);
// the parent kills it at a random moment and checks that every file is
// byte-for-byte either its complete old text or its complete new text.

const (
	replHelperEnv = "PAD_REPLACE_HELPER" // path of the marker file; set in the child only
	replOld       = "OLDWORD"
	replNew       = "NEWWORD"
	replFolders   = 90 // real files in the search folder
	replScratches = 30 // scratches in the pool
)

// replText is the old text of file i: about 6 KiB, with matches spread out.
func replText(i int) string {
	var sb strings.Builder
	for line := 0; line < 150; line++ {
		if line%30 == i%30 {
			fmt.Fprintf(&sb, "file %d line %d has %s and again %s here\n", i, line, replOld, replOld)
		} else {
			fmt.Fprintf(&sb, "file %d line %d is just filler text to fill the file\n", i, line)
		}
	}
	return sb.String()
}

func replNewText(i int) string { return strings.ReplaceAll(replText(i), replOld, replNew) }

// TestReplaceCrashHelper is not a test: it is the child process of
// TestReplaceCrashRecovery.
func TestReplaceCrashHelper(t *testing.T) {
	marker := os.Getenv(replHelperEnv)
	if marker == "" {
		t.Skip("child process of TestReplaceCrashRecovery")
	}
	dirs, err := state.ResolveDefault(os.Getenv("PAD_CRASH_POOL"))
	if err != nil {
		t.Fatal(err)
	}
	ws, err := app.Start(app.StartOptions{Dirs: dirs})
	if err != nil {
		t.Fatal(err)
	}
	m, err := search.Compile(replOld, search.Options{})
	if err != nil {
		t.Fatal(err)
	}
	var files []app.SearchFile
	searched := false
	ws.StartSearch(context.Background(), m, app.ScopeBoth, os.Getenv("PAD_CRASH_DIR"),
		func(b []app.SearchFile) { files = append(files, b...) },
		func(app.SearchSummary) { searched = true })
	for !searched {
		(<-ws.Results())()
	}
	plan := app.PlanReplaceFiles(m, files, replNew)
	if len(plan.Files) != replFolders+replScratches {
		fmt.Fprintln(os.Stderr, "plan files:", len(plan.Files), "results:", len(files))
		os.Exit(3) // the fixture is wrong: the parent's baseline run notices
	}
	_ = os.WriteFile(marker, []byte("go"), 0o600) // the apply starts now
	done := false
	ws.ApplyReplace(context.Background(), plan, func(int, int) {}, func(app.ReplaceSummary) { done = true })
	for !done {
		(<-ws.Results())()
	}
	os.Exit(0)
}

func TestReplaceCrashRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("kills a child process many times")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	seed := time.Now().UnixNano()
	rng := rand.New(rand.NewSource(seed))

	// setup makes a fresh fixture and returns every file's path and its index.
	setup := func() (root string, paths []string) {
		root = t.TempDir()
		t.Setenv("PAD_STATE", filepath.Join(root, "state"))
		dir := filepath.Join(root, "proj")
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		for i := 0; i < replFolders; i++ {
			p := filepath.Join(dir, fmt.Sprintf("f%03d.txt", i))
			if err := os.WriteFile(p, []byte(replText(i)), 0o644); err != nil {
				t.Fatal(err)
			}
			paths = append(paths, p)
		}
		pl, err := pool.Open(filepath.Join(root, "pool"))
		if err != nil {
			t.Fatal(err)
		}
		for i := 0; i < replScratches; i++ {
			s, _, err := pl.Create(".txt", []byte(replText(replFolders+i)))
			if err != nil {
				t.Fatal(err)
			}
			paths = append(paths, s.Path)
		}
		return root, paths
	}
	spawn := func(root string) *exec.Cmd {
		cmd := exec.Command(exe, "-test.run=^TestReplaceCrashHelper$")
		cmd.Stderr = os.Stderr
		cmd.Env = append(os.Environ(), replHelperEnv+"="+filepath.Join(root, "started"),
			"PAD_CRASH_POOL="+filepath.Join(root, "pool"), "PAD_CRASH_DIR="+filepath.Join(root, "proj"))
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		return cmd
	}
	// classify checks each file is exactly its old or its new text and
	// returns how many are new. i is the index recorded in paths.
	classify := func(ctx string, paths []string) (nNew int) {
		for i, p := range paths {
			b, err := os.ReadFile(p)
			if err != nil {
				t.Fatalf("%s: %v", ctx, err)
			}
			switch string(b) {
			case replText(i):
			case replNewText(i):
				nNew++
			default:
				t.Fatalf("%s: %s is neither its old nor its new text (%d bytes)", ctx, filepath.Base(p), len(b))
			}
		}
		return nNew
	}

	// Baseline: run to the end. Everything is replaced, and the run's length
	// says how long to wait before killing in the next ones.
	root, paths := setup()
	t0 := time.Now()
	cmd := spawn(root)
	if err := cmd.Wait(); err != nil {
		t.Fatalf("baseline run failed: %v", err)
	}
	total := time.Since(t0)
	if n := classify("baseline", paths); n != len(paths) {
		t.Fatalf("baseline replaced %d of %d files", n, len(paths))
	}

	iterations := 10
	var partial int
	for it := 0; it < iterations; it++ {
		root, paths := setup()
		cmd := spawn(root)
		delay := time.Duration(rng.Int63n(int64(total)*12/10 + 1))
		time.Sleep(delay)
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		ctx := fmt.Sprintf("iteration %d (seed %d, killed after %v of %v)", it, seed, delay, total)
		n := classify(ctx, paths)
		if n > 0 && n < len(paths) {
			partial++
		}

		// Relaunch: starting up changes no file, and no conflict copy exists.
		dirs, err := state.ResolveDefault(filepath.Join(root, "pool"))
		if err != nil {
			t.Fatal(err)
		}
		ws, err := app.Start(app.StartOptions{Dirs: dirs})
		if err != nil {
			t.Fatalf("%s: restart: %v", ctx, err)
		}
		if err := ws.Shutdown(); err != nil {
			t.Fatalf("%s: shutdown: %v", ctx, err)
		}
		if after := classify(ctx+" after relaunch", paths); after != n {
			t.Fatalf("%s: relaunch changed files: %d -> %d replaced", ctx, n, after)
		}
		if pl, err := pool.Open(filepath.Join(root, "pool")); err == nil {
			if all, _ := pl.List(); len(all) != replScratches {
				t.Fatalf("%s: pool has %d files, want %d (conflict copy?)", ctx, len(all), replScratches)
			}
		}
	}
	t.Logf("baseline %v; %d of %d kills landed mid-apply (some files new, some old)", total, partial, iterations)
}
