package state

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func envOf(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestResolvePrecedence(t *testing.T) {
	tmp := t.TempDir()
	flagPool := filepath.Join(tmp, "flag")
	envPool := filepath.Join(tmp, "env")
	envState := filepath.Join(tmp, "st")

	d, err := Resolve(envOf(map[string]string{"PAD_POOL": envPool, "PAD_STATE": envState}), runtime.GOOS, tmp, flagPool)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(d.Pool, "flag") {
		t.Errorf("flag should win, got %q", d.Pool)
	}
	if !strings.HasSuffix(d.State, "st") {
		t.Errorf("state = %q, want suffix st", d.State)
	}

	d, err = Resolve(envOf(map[string]string{"PAD_POOL": envPool, "LOCALAPPDATA": tmp}), runtime.GOOS, tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(d.Pool, "env") {
		t.Errorf("env should win over default, got %q", d.Pool)
	}
}

// The pool is Custom (non-default) when --pool or PAD_POOL chose it, and the
// label is its folder name; the platform default is neither (P3-12).
func TestPoolCustomAndLabel(t *testing.T) {
	tmp := t.TempDir()
	flagPool := filepath.Join(tmp, "work-pool")
	envPool := filepath.Join(tmp, "env-pool")
	env := map[string]string{"PAD_STATE": filepath.Join(tmp, "st")}

	withFlag, err := Resolve(envOf(env), runtime.GOOS, tmp, flagPool)
	if err != nil {
		t.Fatal(err)
	}
	if !withFlag.Custom || withFlag.PoolLabel() != "work-pool" {
		t.Errorf("--pool: Custom=%v label=%q, want true and work-pool", withFlag.Custom, withFlag.PoolLabel())
	}

	withEnv, err := Resolve(envOf(map[string]string{"PAD_POOL": envPool, "PAD_STATE": env["PAD_STATE"]}), runtime.GOOS, tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	if !withEnv.Custom || withEnv.PoolLabel() != "env-pool" {
		t.Errorf("PAD_POOL: Custom=%v label=%q, want true and env-pool", withEnv.Custom, withEnv.PoolLabel())
	}

	def, err := Resolve(envOf(map[string]string{"PAD_STATE": env["PAD_STATE"], "XDG_DATA_HOME": filepath.Join(tmp, "xdg")}), "linux", tmp, "")
	if err != nil {
		t.Fatal(err)
	}
	if def.Custom || def.PoolLabel() != "" {
		t.Errorf("default pool: Custom=%v label=%q, want false and empty", def.Custom, def.PoolLabel())
	}
}

func TestResolveDefaults(t *testing.T) {
	home := t.TempDir()
	j := filepath.Join
	cases := []struct {
		name, goos string
		env        map[string]string
		pool, st   string
	}{
		{"darwin", "darwin", nil,
			j(home, "Library", "Application Support", "PAD", "pool"),
			j(home, "Library", "Application Support", "PAD", "state")},
		{"linux-home", "linux", nil,
			j(home, ".local", "share", "pad", "pool"), j(home, ".local", "state", "pad")},
		{"linux-xdg", "linux", map[string]string{"XDG_DATA_HOME": j(home, "d"), "XDG_STATE_HOME": j(home, "s")},
			j(home, "d", "pad", "pool"), j(home, "s", "pad")},
		{"freebsd", "freebsd", nil,
			j(home, ".local", "share", "pad", "pool"), j(home, ".local", "state", "pad")},
		{"windows", "windows", map[string]string{"LOCALAPPDATA": j(home, "Local")},
			j(home, "Local", "PAD", "pool"), j(home, "Local", "PAD", "state")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			d, err := Resolve(envOf(c.env), c.goos, home, "")
			if err != nil {
				t.Fatal(err)
			}
			// Same canonicalisation as production (macOS temp dirs are symlinked).
			wantPool, _ := canonical(c.pool)
			if d.Pool != wantPool {
				t.Errorf("pool = %q, want %q", d.Pool, wantPool)
			}
			if d.State != c.st {
				t.Errorf("state = %q, want %q", d.State, c.st)
			}
		})
	}
}

func TestResolveErrors(t *testing.T) {
	if _, err := Resolve(envOf(nil), "windows", "", ""); err == nil {
		t.Error("windows without LOCALAPPDATA should fail")
	}
	if _, err := Resolve(envOf(nil), "darwin", "", ""); err == nil {
		t.Error("darwin without home should fail")
	}
	// Explicit pool and state need no home.
	if _, err := Resolve(envOf(map[string]string{"PAD_STATE": t.TempDir()}), "darwin", "", t.TempDir()); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
}

func TestResolveSymlinkStable(t *testing.T) {
	tmp := t.TempDir()
	real := filepath.Join(tmp, "real")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	env := envOf(map[string]string{"PAD_STATE": filepath.Join(tmp, "st")})
	a, _ := Resolve(env, runtime.GOOS, tmp, real)
	b, _ := Resolve(env, runtime.GOOS, tmp, link)
	if a.Pool != b.Pool {
		t.Errorf("symlinked pool differs: %q vs %q", a.Pool, b.Pool)
	}
}

func TestResolveDefaultRuns(t *testing.T) {
	d, err := ResolveDefault(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !filepath.IsAbs(d.Pool) || !filepath.IsAbs(d.State) {
		t.Errorf("not absolute: %+v", d)
	}
}

func TestPoolStateDir(t *testing.T) {
	root := t.TempDir()
	a := PoolStateDir(root, "/pools/a")
	if a != PoolStateDir(root, "/pools/a") {
		t.Error("not stable")
	}
	if a == PoolStateDir(root, "/pools/b") {
		t.Error("different pools collide")
	}
	if filepath.Dir(filepath.Dir(a)) != root || filepath.Base(filepath.Dir(a)) != "pools" || len(filepath.Base(a)) != 16 {
		t.Errorf("unexpected layout: %s", a)
	}
}

func TestEnsurePoolState(t *testing.T) {
	root, pool := t.TempDir(), "/some/pool"
	dir, err := EnsurePoolState(root, pool)
	if err != nil {
		t.Fatal(err)
	}
	if dir != PoolStateDir(root, pool) {
		t.Errorf("dir = %q", dir)
	}
	b, err := os.ReadFile(filepath.Join(dir, "pool.txt"))
	if err != nil || strings.TrimSpace(string(b)) != pool {
		t.Errorf("pool.txt = %q, %v", b, err)
	}
	if _, err := EnsurePoolState(root, pool); err != nil {
		t.Errorf("second call: %v", err)
	}
}

// Child-process helper: the test binary re-executes itself with PAD_TEST_ROLE set.
func TestMain(m *testing.M) {
	switch os.Getenv("PAD_TEST_ROLE") {
	case "try": // exit 0 if first, 3 if not
		l, first, err := AcquireFirst(os.Getenv("PAD_TEST_DIR"))
		if err != nil {
			os.Exit(2)
		}
		if first {
			l.Release()
			os.Exit(0)
		}
		os.Exit(3)
	case "hold": // acquire, signal readiness, wait to be killed
		_, first, err := AcquireFirst(os.Getenv("PAD_TEST_DIR"))
		if err != nil || !first {
			os.Exit(2)
		}
		os.WriteFile(os.Getenv("PAD_TEST_READY"), []byte("ok"), 0o600)
		time.Sleep(time.Minute)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func child(role, dir string, extra ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], "-test.run=^$")
	cmd.Env = append(os.Environ(), "PAD_TEST_ROLE="+role, "PAD_TEST_DIR="+dir)
	cmd.Env = append(cmd.Env, extra...)
	return cmd
}

// childFirst runs a child that tries to acquire; reports whether it got it.
func childFirst(t *testing.T, dir string) bool {
	t.Helper()
	err := child("try", dir).Run()
	if err == nil {
		return true
	}
	if ee, ok := err.(*exec.ExitError); ok && ee.ExitCode() == 3 {
		return false
	}
	t.Fatalf("child failed: %v", err)
	return false
}

func TestLockAcrossProcesses(t *testing.T) {
	dir := t.TempDir()
	l, first, err := AcquireFirst(dir)
	if err != nil || !first || l == nil {
		t.Fatalf("parent acquire: first=%v err=%v", first, err)
	}
	b, _ := os.ReadFile(filepath.Join(dir, lockName))
	if !strings.Contains(string(b), "pid ") {
		t.Errorf("lock file lacks diagnostics: %q", b)
	}
	if childFirst(t, dir) {
		t.Error("child got the lock while parent holds it")
	}
	if err := l.Release(); err != nil {
		t.Fatal(err)
	}
	if err := l.Release(); err != nil {
		t.Errorf("second Release: %v", err)
	}
	if !childFirst(t, dir) {
		t.Error("child should get the lock after Release")
	}
}

func TestLockReleasedWhenHolderKilled(t *testing.T) {
	dir := t.TempDir()
	ready := filepath.Join(dir, "ready")
	cmd := child("hold", dir, "PAD_TEST_READY="+ready)
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() { cmd.Wait(); close(done) }()
	defer func() { cmd.Process.Kill(); <-done }()

	deadline := time.Now().Add(20 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("holder never became ready")
		}
		time.Sleep(20 * time.Millisecond)
	}

	l, first, err := AcquireFirst(dir)
	if err != nil || first || l != nil {
		t.Fatalf("while holder alive: first=%v lock=%v err=%v", first, l, err)
	}

	cmd.Process.Kill()
	<-done

	l, first, err = AcquireFirst(dir)
	if err != nil || !first {
		t.Fatalf("after kill: first=%v err=%v", first, err)
	}
	l.Release()
}
