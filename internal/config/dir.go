package config

import (
	"errors"
	"path/filepath"
)

// Dir returns the folder holding settings.toml: PAD_CONFIG_DIR when set (for
// tests and unusual setups), otherwise the OS config folder plus "pad":
// macOS ~/Library/Application Support/pad, Windows %AppData%\pad, Linux
// $XDG_CONFIG_HOME/pad or ~/.config/pad. Like state.Resolve it is pure: the
// environment lookup, the GOOS value and the home folder are passed in.
func Dir(env func(string) string, goos, home string) (string, error) {
	if d := env("PAD_CONFIG_DIR"); d != "" {
		return filepath.Abs(d)
	}
	switch goos {
	case "windows":
		if a := env("APPDATA"); a != "" {
			return filepath.Join(a, "pad"), nil
		}
		return "", errors.New("config: APPDATA is not set; use PAD_CONFIG_DIR")
	case "darwin":
		if home != "" {
			return filepath.Join(home, "Library", "Application Support", "pad"), nil
		}
	default:
		if x := env("XDG_CONFIG_HOME"); x != "" {
			return filepath.Join(x, "pad"), nil
		}
		if home != "" {
			return filepath.Join(home, ".config", "pad"), nil
		}
	}
	return "", errors.New("config: cannot determine home directory; use PAD_CONFIG_DIR")
}

// Path is the full path of settings.toml.
func Path(env func(string) string, goos, home string) (string, error) {
	d, err := Dir(env, goos, home)
	if err != nil {
		return "", err
	}
	return filepath.Join(d, FileName), nil
}
