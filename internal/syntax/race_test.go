//go:build race

package syntax

// raceEnabled is true under the race detector, which slows code many-fold.
const raceEnabled = true
