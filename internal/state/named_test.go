package state

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestNamedPools(t *testing.T) {
	tmp := t.TempDir()
	workDir := filepath.Join(tmp, "work-pool-folder")
	named := map[string]string{"work": workDir}
	st := map[string]string{"PAD_STATE": filepath.Join(tmp, "st")}
	resolve := func(env map[string]string, flag string) Dirs {
		t.Helper()
		all := map[string]string{}
		for k, v := range st {
			all[k] = v
		}
		for k, v := range env {
			all[k] = v
		}
		d, err := ResolveNamed(envOf(all), runtime.GOOS, tmp, flag, named)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	want := func(name string, d Dirs, pool, label string, custom bool) {
		t.Helper()
		wantPool, _ := canonical(pool)
		if d.Pool != wantPool || d.PoolLabel() != label || d.Custom != custom {
			t.Errorf("%s: pool=%q label=%q custom=%v; want %q %q %v", name, d.Pool, d.PoolLabel(), d.Custom, wantPool, label, custom)
		}
	}

	// By name, from the flag and from PAD_POOL; the name is the label.
	d := resolve(nil, "work")
	want("flag name", d, workDir, "work", true)
	if d.Name != "work" {
		t.Errorf("Name = %q", d.Name)
	}
	want("env name", resolve(map[string]string{"PAD_POOL": "work"}, ""), workDir, "work", true)

	// The flag wins over PAD_POOL, as before.
	other := filepath.Join(tmp, "other")
	want("flag over env", resolve(map[string]string{"PAD_POOL": "work"}, other), other, "other", true)

	// A bare name that no pool has stays a path (relative to the cwd).
	d = resolve(nil, "nosuch")
	abs, _ := filepath.Abs("nosuch")
	want("unknown bare name", d, abs, "nosuch", true)
	if d.Name != "" {
		t.Errorf("unknown name got Name %q", d.Name)
	}

	// A value with a separator or "~" is a path even when it looks like a name.
	named["a/b"], named["~x"] = filepath.Join(tmp, "nope1"), filepath.Join(tmp, "nope2")
	for _, v := range []string{"a/b", "~x", "./work"} {
		d := resolve(nil, v)
		if d.Name != "" {
			t.Errorf("%q treated as a name: %+v", v, d)
		}
	}

	// A pool given by path that equals a named pool's path gets its name,
	// through a symlink or a messy path too.
	d = resolve(nil, workDir)
	if d.Name != "work" || d.PoolLabel() != "work" {
		t.Errorf("path match: Name=%q label=%q", d.Name, d.PoolLabel())
	}
	if err := os.MkdirAll(workDir, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(tmp, "link")
	if err := os.Symlink(workDir, link); err == nil {
		if d := resolve(nil, link); d.Name != "work" {
			t.Errorf("symlinked path: Name = %q", d.Name)
		}
	}
	if d := resolve(nil, filepath.Join(tmp, "x", "..", "work-pool-folder")); d.Name != "work" {
		t.Errorf("unclean path: Name = %q", d.Name)
	}

	// The platform default pool never shows a marker, even when it is a named
	// pool's folder; the overrides still apply (Name is set).
	xdg := filepath.Join(tmp, "xdg")
	named["dflt"] = filepath.Join(xdg, "pad", "pool")
	d, err := ResolveNamed(envOf(map[string]string{"PAD_STATE": st["PAD_STATE"], "XDG_DATA_HOME": xdg}), "linux", tmp, "", named)
	if err != nil {
		t.Fatal(err)
	}
	if d.Custom || d.PoolLabel() != "" || d.Name != "dflt" {
		t.Errorf("default pool: Custom=%v label=%q Name=%q", d.Custom, d.PoolLabel(), d.Name)
	}

	// No named pools at all: Resolve behaves as before.
	if d, _ := Resolve(envOf(st), runtime.GOOS, tmp, "work"); d.Name != "" || d.PoolLabel() != "work" {
		t.Errorf("without config: %+v", d)
	}
}
