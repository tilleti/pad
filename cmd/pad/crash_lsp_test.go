package main

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tilleti/pad/internal/app"
	"github.com/tilleti/pad/internal/config"
	"github.com/tilleti/pad/internal/lsp/lsptest"
	"github.com/tilleti/pad/internal/state"
	"github.com/tilleti/pad/internal/term/api"
)

// Crash tests with language servers (Phase 4, work item 8). The "server" is
// this test binary acting as the fake server (TestMain calls
// lsptest.MaybeRunServer; settings.toml points the go language at it).
//
//	(a) the server crashes mid-session while text is typed into a scratch and
//	    a file; the child keeps working; the child is then killed; a relaunch
//	    shows the text.
//	(b) PAD is killed while a server runs: the server must go away.
//	(c) a hung server must not hold up quitting.

const (
	lspHelperEnv = "PAD_LSPCRASH_HELPER" // "typing" or "serve"; set in the child only
)

// The child's TestMain made its own empty config folder; the parent's, where
// lspSettings wrote settings.toml, is passed in PAD_CRASH_CONFIG.
func useParentConfig() { os.Setenv("PAD_CONFIG_DIR", os.Getenv("PAD_CRASH_CONFIG")) }

// lspSettings points the go language at the fake server with cfg.
func lspSettings(t *testing.T, cfg lsptest.Config) {
	t.Helper()
	b, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	exe, _ := os.Executable()
	writeSettings(t, fmt.Sprintf("[lsp.go]\ncommand = ['%s']\nenv = { PAD_FAKE_LSP = '1', PAD_FAKE_LSP_CONFIG = '%s' }\n", exe, b))
}

// goProject makes a folder with a go.mod and a main.go and returns the file.
func goProject(t *testing.T, root, body string) string {
	t.Helper()
	dir := filepath.Join(root, "proj")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := filepath.Join(dir, "main.go")
	if err := os.WriteFile(f, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return f
}

func waitFor(t *testing.T, what string, limit time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func readInt(path string) int {
	b, err := os.ReadFile(path)
	if err != nil {
		return 0
	}
	n, _ := strconv.Atoi(strings.TrimSpace(string(b)))
	return n
}

// waitGone fails unless the process with this id is gone within limit.
func waitGone(t *testing.T, what string, pid int, limit time.Duration) {
	t.Helper()
	deadline := time.Now().Add(limit)
	for pidRunning(pid) {
		if time.Now().After(deadline) {
			t.Fatalf("%s (pid %d) is still running %v later", what, pid, limit)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// --- (a) the server crashes while typing, then PAD is killed ---

const lspBase = "start\n"

func lspWord(prefix string, n int) string { return fmt.Sprintf("%s%d ", prefix, n) }

// isStreamPrefix reports whether text is base followed by a prefix of the
// words prefix0 prefix1 ... concatenated.
func isStreamPrefix(text, base, prefix string) bool {
	rest, ok := strings.CutPrefix(text, base)
	if !ok {
		return false
	}
	var sb strings.Builder
	for n := 0; sb.Len() < len(rest); n++ {
		sb.WriteString(lspWord(prefix, n))
	}
	return strings.HasPrefix(sb.String(), rest)
}

// TestLSPTypingHelper is not a test: it is the child process of
// TestLSPCrashWhileTyping.
func TestLSPTypingHelper(t *testing.T) {
	if os.Getenv(lspHelperEnv) != "typing" {
		t.Skip("child process of TestLSPCrashWhileTyping")
	}
	useParentConfig()
	home, _ := os.UserHomeDir()
	cfgPath, _ := config.Path(os.Getenv, runtime.GOOS, home)
	settings := config.NewLoader(cfgPath, home)
	settings.Reload(true)
	dirs, err := state.ResolveDefault(os.Getenv("PAD_CRASH_POOL"))
	if err != nil {
		t.Fatal(err)
	}
	ws, err := app.Start(app.StartOptions{Dirs: dirs, Files: []string{os.Getenv("PAD_CRASH_FILE")}, Settings: settings})
	if err != nil {
		t.Fatal(err)
	}
	ws.StartLSP()
	file := ws.ActiveDoc()
	sc := ws.NewScratch()
	ws.SetLanguage(sc, ".go")
	ws.SetShownDocs([]*app.Doc{file, sc})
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
	progress := os.Getenv("PAD_CRASH_PROGRESS")
	_ = os.WriteFile(os.Getenv(lspHelperEnv+"_MARKER"), []byte("go"), 0o600)
	end := time.Now().Add(60 * time.Second)
	for n := 0; time.Now().Before(end); n++ {
		for _, r := range lspWord("f", n) {
			file.Buf.Insert(file.Buf.DocEndPos(), string(r))
			pump()
			time.Sleep(time.Millisecond)
		}
		for _, r := range lspWord("s", n) {
			sc.Buf.Insert(sc.Buf.DocEndPos(), string(r))
			pump()
			time.Sleep(time.Millisecond)
		}
		_ = os.WriteFile(progress, []byte(strconv.Itoa(n)), 0o600)
		if n%8 == 7 { // a pause: the debounced autosave fires
			for until := time.Now().Add(900 * time.Millisecond); time.Now().Before(until); {
				pump()
				time.Sleep(5 * time.Millisecond)
			}
		}
	}
	os.Exit(0)
}

func TestLSPCrashWhileTyping(t *testing.T) {
	if testing.Short() {
		t.Skip("crash tests are skipped with -short")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	seed := time.Now().UnixNano()
	rng := rand.New(rand.NewSource(seed))

	for it := 0; it < 4; it++ {
		root := t.TempDir()
		t.Setenv("PAD_STATE", filepath.Join(root, "state"))
		poolDir := filepath.Join(root, "pool")
		file := goProject(t, root, lspBase)
		crashState := filepath.Join(root, "crashes")
		marker := filepath.Join(root, "started")
		progress := filepath.Join(root, "progress")
		// The server dies on the first two edits it sees (and is restarted by
		// PAD in between), then behaves.
		lspSettings(t, lsptest.Config{CrashOn: "textDocument/didChange", CrashMax: 2, CrashState: crashState})

		cmd := exec.Command(exe, "-test.run=^TestLSPTypingHelper$")
		cmd.Stderr = os.Stderr
		cmd.Env = append(os.Environ(), "PAD_CRASH_CONFIG="+os.Getenv("PAD_CONFIG_DIR"), lspHelperEnv+"=typing", lspHelperEnv+"_MARKER="+marker,
			"PAD_CRASH_POOL="+poolDir, "PAD_CRASH_FILE="+file, "PAD_CRASH_PROGRESS="+progress)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		killed := false
		kill := func() {
			if !killed {
				killed = true
				_ = cmd.Process.Kill()
				_ = cmd.Wait()
			}
		}
		defer kill()

		waitFor(t, "typing to start", 30*time.Second, func() bool { _, err := os.Stat(marker); return err == nil })
		waitFor(t, "the server to crash", 30*time.Second, func() bool { return readInt(crashState) >= 1 })
		// The child keeps working: its progress grows after the crash.
		at := readInt(progress)
		waitFor(t, "typing to continue after the crash", 30*time.Second, func() bool { return readInt(progress) > at+3 })
		// A scratch must be on disk before the kill, so the check below is
		// about a real scratch.
		waitFor(t, "the scratch to reach the pool", 30*time.Second, func() bool {
			ents, _ := os.ReadDir(poolDir)
			for _, e := range ents {
				if !strings.HasPrefix(e.Name(), ".") {
					return true
				}
			}
			return false
		})
		delay := time.Duration(rng.Intn(1500)) * time.Millisecond
		time.Sleep(delay)
		kill()
		ctx := fmt.Sprintf("iteration %d (seed %d, %d crashes, killed %v later)", it, seed, readInt(crashState), delay)

		// The pool holds a prefix of what was typed into the scratch.
		scratches := map[string]string{}
		ents, _ := os.ReadDir(poolDir)
		for _, e := range ents {
			if strings.HasPrefix(e.Name(), ".") {
				continue
			}
			b, err := os.ReadFile(filepath.Join(poolDir, e.Name()))
			if err != nil {
				t.Fatalf("%s: %v", ctx, err)
			}
			if len(b) > 0 && !isStreamPrefix(string(b), "", "s") {
				t.Fatalf("%s: %s holds %q, not a prefix of what was typed", ctx, e.Name(), b)
			}
			scratches[strings.TrimSuffix(e.Name(), filepath.Ext(e.Name()))] = string(b)
		}
		if len(scratches) != 1 {
			t.Fatalf("%s: %d scratches in the pool, want 1", ctx, len(scratches))
		}
		onDisk, _ := os.ReadFile(file)
		if !isStreamPrefix(string(onDisk), lspBase, "f") {
			t.Fatalf("%s: the file holds %q, not a complete version of what was typed", ctx, onDisk)
		}

		// Relaunch (no language server): the text is back.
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
		sawScratch, sawFile := false, false
		for _, d := range ws.Docs() {
			got := string(d.Buf.Bytes())
			switch {
			case d.ID != "":
				if want, ok := scratches[d.ID]; !ok || want != got {
					t.Fatalf("%s: restored scratch %s has %q, disk has %q", ctx, d.ID, got, want)
				}
				sawScratch = true
			case d.Path == file:
				if !isStreamPrefix(got, lspBase, "f") || len(got) < len(onDisk) {
					t.Fatalf("%s: relaunch shows %q but the file has %q", ctx, got, onDisk)
				}
				sawFile = true
			}
		}
		if !sawScratch || !sawFile {
			t.Fatalf("%s: relaunch lost a tab (scratch %v, file %v)", ctx, sawScratch, sawFile)
		}
		if err := ws.Shutdown(); err != nil {
			t.Fatalf("%s: shutdown: %v", ctx, err)
		}
	}
}

// --- (b) killing PAD must not leave the server behind ---

// TestLSPServeHelper is not a test: it is the child process of
// TestLSPKillPADLeavesNoServer. It runs the whole editor on an in-memory
// screen with a Go file open, so the server starts as it does for a user.
func TestLSPServeHelper(t *testing.T) {
	if os.Getenv(lspHelperEnv) != "serve" {
		t.Skip("child process of TestLSPKillPADLeavesNoServer")
	}
	useParentConfig()
	f := api.NewFake(80, 24)
	newScreen = func() (api.Screen, error) { return f, nil }
	go func() {
		time.Sleep(60 * time.Second) // wait to be killed
		f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "q", Mods: api.ModCtrl})
	}()
	os.Exit(run([]string{"--pool", os.Getenv("PAD_CRASH_POOL"), os.Getenv("PAD_CRASH_FILE")}, os.Stdout, os.Stderr))
}

func TestLSPKillPADLeavesNoServer(t *testing.T) {
	if testing.Short() {
		t.Skip("crash tests are skipped with -short")
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	t.Setenv("PAD_STATE", filepath.Join(root, "state"))
	file := goProject(t, root, "package main\n")
	serverPid := filepath.Join(root, "server.pid")
	childPid := filepath.Join(root, "child.pid")
	lspSettings(t, lsptest.Config{PidFile: serverPid, SpawnChild: childPid})

	cmd := exec.Command(exe, "-test.run=^TestLSPServeHelper$")
	cmd.Stderr = os.Stderr
	cmd.Env = append(os.Environ(), "PAD_CRASH_CONFIG="+os.Getenv("PAD_CONFIG_DIR"), lspHelperEnv+"=serve", "PAD_CRASH_POOL="+filepath.Join(root, "pool"), "PAD_CRASH_FILE="+file)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	killed := false
	t.Cleanup(func() {
		if !killed {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
		// Never leave the sleeping grandchild behind (see below).
		if pid := readInt(childPid); pid > 0 {
			if p, err := os.FindProcess(pid); err == nil {
				_ = p.Kill()
			}
		}
	})
	waitFor(t, "the server to start", 30*time.Second, func() bool { return readInt(serverPid) > 0 && readInt(childPid) > 0 })
	srv, child := readInt(serverPid), readInt(childPid)
	if !pidRunning(srv) || !pidRunning(child) {
		t.Fatalf("server %d / child %d not running before the kill", srv, child)
	}
	_ = cmd.Process.Kill() // SIGKILL / TerminateProcess: PAD gets no chance to clean up
	_ = cmd.Wait()
	killed = true

	// The server reads end-of-file on its stdin and exits (Unix), or the job
	// object ends it with PAD (Windows).
	waitGone(t, "the language server", srv, 5*time.Second)
	if runtime.GOOS == "windows" {
		// The job object ends the whole tree. On Unix nothing can run when PAD
		// is killed, so a helper that a server started and that ignores
		// end-of-file survives; real servers' helpers (go list, node) finish
		// by themselves. Documented in assumptions-and-open-questions.md.
		waitGone(t, "the server's child process", child, 5*time.Second)
	}
}

// --- (c) a hung server does not hold up quitting ---

func TestLSPHungServerDoesNotHoldUpQuit(t *testing.T) {
	if testing.Short() {
		t.Skip("crash tests are skipped with -short")
	}
	root := t.TempDir()
	t.Setenv("PAD_STATE", filepath.Join(root, "state"))
	file := goProject(t, root, "package main\n")
	serverPid := filepath.Join(root, "server.pid")
	lspSettings(t, lsptest.Config{PidFile: serverPid, HangAfterInit: true})

	old := newScreen
	t.Cleanup(func() { newScreen = old })
	f := api.NewFake(80, 24)
	newScreen = func() (api.Screen, error) { return f, nil }
	quitAt := make(chan time.Time, 1)
	go func() {
		for readInt(serverPid) == 0 {
			time.Sleep(5 * time.Millisecond)
		}
		time.Sleep(300 * time.Millisecond) // let it get past "initialized" and hang
		quitAt <- time.Now()
		f.Inject(api.KeyEvent{Key: api.KeyRune, Text: "q", Mods: api.ModCtrl})
	}()
	var stdout, stderr strings.Builder
	done := make(chan int, 1)
	go func() { done <- run([]string{"--pool", filepath.Join(root, "pool"), file}, &stdout, &stderr) }()
	var code int
	select {
	case code = <-done:
	case <-time.After(60 * time.Second):
		t.Fatal("PAD did not quit")
	}
	took := time.Since(<-quitAt)
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	// 500 ms is the budget for stopping servers; the rest is slack for slow CI.
	if took > 2*time.Second {
		t.Errorf("quitting took %v with a hung server", took)
	}
	t.Logf("quit took %v", took)
	waitGone(t, "the hung server", readInt(serverPid), 2*time.Second)
}
