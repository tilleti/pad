package state

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// Dirs holds the resolved, absolute folders for one running instance.
type Dirs struct {
	Pool  string // the scratch pool folder (may be synced)
	State string // machine-local state root (never synced)
	// Custom is true when the pool was chosen with --pool or PAD_POOL rather
	// than taken from the platform default (P3-12).
	Custom bool
}

// PoolLabel is the pool's folder name when the pool is not the default, and
// "" otherwise. The UI shows it in the title and the status line (P3-12).
func (d Dirs) PoolLabel() string {
	if !d.Custom {
		return ""
	}
	return filepath.Base(d.Pool)
}

// Resolve picks the pool and state folders (D-35, D-36). env looks up an
// environment variable (os.Getenv in production), goos is a runtime.GOOS value
// and home is the user's home directory. Injecting all three keeps it pure.
// Paths are joined with the host's separator via filepath.Join.
func Resolve(env func(string) string, goos, home, poolFlag string) (Dirs, error) {
	var pool, st string

	// LOCALAPPDATA is only required when a Windows default is actually used.
	needLocal := func() (string, error) {
		if l := env("LOCALAPPDATA"); l != "" {
			return l, nil
		}
		return "", errors.New("state: LOCALAPPDATA is not set; use --pool and PAD_STATE")
	}
	needHome := func() error {
		if home == "" {
			return errors.New("state: cannot determine home directory; use --pool and PAD_STATE")
		}
		return nil
	}

	custom := true
	switch {
	case poolFlag != "":
		pool = poolFlag
	case env("PAD_POOL") != "":
		pool = env("PAD_POOL")
	default:
		custom = false
		switch goos {
		case "windows":
			local, err := needLocal()
			if err != nil {
				return Dirs{}, err
			}
			pool = filepath.Join(local, "PAD", "pool")
		case "darwin":
			if err := needHome(); err != nil {
				return Dirs{}, err
			}
			pool = filepath.Join(home, "Library", "Application Support", "PAD", "pool")
		default:
			if x := env("XDG_DATA_HOME"); x != "" {
				pool = filepath.Join(x, "pad", "pool")
			} else {
				if err := needHome(); err != nil {
					return Dirs{}, err
				}
				pool = filepath.Join(home, ".local", "share", "pad", "pool")
			}
		}
	}

	if x := env("PAD_STATE"); x != "" {
		st = x
	} else {
		switch goos {
		case "windows":
			local, err := needLocal()
			if err != nil {
				return Dirs{}, err
			}
			st = filepath.Join(local, "PAD", "state")
		case "darwin":
			if err := needHome(); err != nil {
				return Dirs{}, err
			}
			st = filepath.Join(home, "Library", "Application Support", "PAD", "state")
		default:
			if x := env("XDG_STATE_HOME"); x != "" {
				st = filepath.Join(x, "pad")
			} else {
				if err := needHome(); err != nil {
					return Dirs{}, err
				}
				st = filepath.Join(home, ".local", "state", "pad")
			}
		}
	}

	poolAbs, err := canonical(pool)
	if err != nil {
		return Dirs{}, err
	}
	stAbs, err := filepath.Abs(st)
	if err != nil {
		return Dirs{}, fmt.Errorf("state: %w", err)
	}
	return Dirs{Pool: poolAbs, State: stAbs, Custom: custom}, nil
}

// ResolveDefault is Resolve wired to the real process environment.
func ResolveDefault(poolFlag string) (Dirs, error) {
	home, _ := os.UserHomeDir() // empty on failure; Resolve reports it only if needed
	return Resolve(os.Getenv, runtime.GOOS, home, poolFlag)
}

// canonical makes p absolute and clean and resolves symlinks in the longest
// part of p that exists, re-appending the rest. A pool that does not exist yet
// therefore maps to the same path as after it is created (on macOS /var is a
// link to /private/var), so it always gets the same per-pool state folder.
func canonical(p string) (string, error) {
	abs, err := filepath.Abs(p)
	if err != nil {
		return "", fmt.Errorf("state: %w", err)
	}
	rest := ""
	for cur := abs; ; {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(resolved, rest), nil
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return abs, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// PoolStateDir returns stateRoot/pools/<16 hex chars of sha256(poolAbs)>.
func PoolStateDir(stateRoot, poolAbs string) string {
	sum := sha256.Sum256([]byte(poolAbs))
	return filepath.Join(stateRoot, "pools", hex.EncodeToString(sum[:])[:16])
}

// EnsurePoolState creates the per-pool state folder (mode 0700) and a
// human-readable pool.txt naming the pool it belongs to. It returns the folder.
func EnsurePoolState(stateRoot, poolAbs string) (string, error) {
	dir := PoolStateDir(stateRoot, poolAbs)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("state: %w", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pool.txt"), []byte(poolAbs+"\n"), 0o600); err != nil {
		return "", fmt.Errorf("state: %w", err)
	}
	return dir, nil
}
