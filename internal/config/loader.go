package config

import (
	"errors"
	"io/fs"
	"os"
	"strings"
	"time"
)

// Loader keeps the current Config for one settings file and re-reads it when
// it changes. All methods must be called from one goroutine.
type Loader struct {
	path, home string
	cfg        *Config
	seen       fileStamp
	notified   string // the unknown-settings list last reported
	last       Result // what the latest Reload returned
}

type fileStamp struct {
	mtime  time.Time
	size   int64
	exists bool
}

// NewLoader returns a Loader holding the defaults; call Reload to read the file.
func NewLoader(path, home string) *Loader {
	return &Loader{path: path, home: home, cfg: emptyConfig()}
}

// Path is the settings file's path ("" when it could not be determined).
func (l *Loader) Path() string { return l.path }

// Config is the last good configuration.
func (l *Loader) Config() *Config { return l.cfg }

// Result is what a Reload found.
type Result struct {
	Changed bool   // the configuration was replaced by a different one
	Err     error  // the file could not be read or parsed; the old settings stay
	Notice  string // unknown settings, reported once per distinct list
}

// Reload re-reads the file. Unless force is set it first stats the file and
// does nothing when its modified time and size are as last seen (cheap enough
// for every focus gain). A missing file means the defaults; a broken one keeps
// the previous settings and reports the error (once: the stat is remembered).
func (l *Loader) Reload(force bool) Result {
	res := l.reload(force)
	l.last = res
	return res
}

// Last is what the most recent Reload returned (the zero Result before any).
func (l *Loader) Last() Result { return l.last }

func (l *Loader) reload(force bool) Result {
	if l.path == "" {
		return Result{}
	}
	var now fileStamp
	if fi, err := os.Stat(l.path); err == nil {
		now = fileStamp{fi.ModTime(), fi.Size(), true}
	}
	if !force && now == l.seen {
		return Result{}
	}
	l.seen = now
	if !now.exists {
		l.notified = ""
		return l.replace(emptyConfig())
	}
	data, err := os.ReadFile(l.path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			l.seen = fileStamp{}
			l.notified = ""
			return l.replace(emptyConfig())
		}
		return Result{Err: err}
	}
	cfg, err := Parse(data, l.home)
	if err != nil {
		return Result{Err: err}
	}
	res := l.replace(cfg)
	if note := strings.Join(cfg.Unknown, ", "); note != l.notified {
		l.notified = note
		if note != "" {
			res.Notice = FileName + ": unknown settings ignored: " + note
		}
	}
	return res
}

func (l *Loader) replace(c *Config) Result {
	old := l.cfg
	l.cfg = c
	return Result{Changed: !sameConfig(old, c)}
}
