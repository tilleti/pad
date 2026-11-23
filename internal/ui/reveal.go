package ui

import (
	"os/exec"
	"runtime"
)

// openFolder asks the OS file manager to show dir. It never blocks and
// failure is not an error: the status bar already shows the path.
func openFolder(dir string) {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", dir)
	case "windows":
		cmd = exec.Command("explorer", dir)
	default:
		bin, err := exec.LookPath("xdg-open")
		if err != nil {
			return
		}
		cmd = exec.Command(bin, dir)
	}
	if cmd.Start() != nil {
		return
	}
	go func() { _ = cmd.Wait() }() // reap the child so it does not linger as a zombie
}
