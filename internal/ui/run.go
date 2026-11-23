package ui

import "github.com/tilleti/pad/internal/term/api"

// Run draws ed on screen and handles events until the user quits or the event
// channel closes. The caller owns screen and calls Fini afterwards.
func Run(screen api.Screen, ed *Editor) error {
	draw := func() {
		ed.Draw(screen)
		screen.Show()
	}
	draw()
	for ev := range screen.Events() {
		switch ev := ev.(type) {
		case api.KeyEvent:
			if ed.HandleKey(ev) == ActionQuit {
				return nil
			}
		case api.PasteEvent:
			ed.HandlePaste(ev.Text)
		case api.ResizeEvent:
			// Nothing to record: Draw reads the size from the screen.
		}
		draw()
	}
	return nil
}
