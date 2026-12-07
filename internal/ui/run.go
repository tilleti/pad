package ui

import (
	"time"

	"github.com/tilleti/pad/internal/term/api"
)

// Run draws a on screen and handles events until the user quits or the event
// channel closes. The caller owns screen and calls Fini afterwards, and
// shuts the workspace down (which does the final save).
//
// The loop waits on three things at once with select: a terminal event, the
// outcome of a background write, and the next autosave deadline.
func Run(screen api.Screen, a *App) error {
	defer a.syncViews()
	clock := a.WS.Clock()
	draw := func() {
		a.Draw(screen)
		screen.Show()
	}
	a.SyncMouse(screen)
	draw()
	if f := a.AfterFirstDraw; f != nil {
		a.AfterFirstDraw = nil
		f()
	}
	for {
		// A nil channel blocks forever in select, so no deadline means this
		// case is simply never chosen.
		var timer <-chan time.Time
		if dl, ok := a.WS.NextDeadline(); ok {
			timer = clock.After(dl.Sub(clock.Now()))
		}
		select {
		case ev, ok := <-screen.Events():
			if !ok {
				return nil
			}
			if a.HandleEvent(ev) == ActionQuit {
				return nil
			}
		case apply := <-a.WS.Results():
			apply()
		case <-timer:
		}
		a.WS.Tick()
		a.SyncMouse(screen)
		draw()
	}
}
