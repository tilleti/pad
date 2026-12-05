package ui

import "github.com/tilleti/pad/internal/term/api"

// Pool indicator (P3-12). When the pool was chosen with --pool or PAD_POOL,
// the window title and each focused pane's status line name the pool folder,
// so a work instance is never mistaken for the personal one. With the
// platform default there is no marker.

// SetPoolName sets the folder name of a non-default pool ("" for the default).
// The entry point calls it once, from state.Dirs.PoolLabel.
func (a *App) SetPoolName(name string) { a.poolName = name }

// windowTitle is the terminal title: the focused tab's title, then the pool
// name when there is one.
func (a *App) windowTitle() string {
	t := "PAD — " + a.WS.ActiveDoc().Title() // the focused pane's tab (syncPanes copies it there)
	if a.poolName != "" {
		t += " · " + a.poolName
	}
	return t
}

// setTitle sends the title to the screen, but only when it differs from the
// one last sent, so the terminal is not told every frame.
func (a *App) setTitle(s api.Screen) {
	if t := a.windowTitle(); t != a.title {
		s.SetTitle(t)
		a.title = t
	}
}
