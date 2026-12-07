//go:build race

package spell

// raceFactor loosens timing limits under the race detector, which slows code several times.
const raceFactor = 5
