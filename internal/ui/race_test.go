//go:build race

package ui

// raceEnabled is true under the race detector, which slows code several-fold:
// timing assertions are relaxed accordingly.
const raceEnabled = true
