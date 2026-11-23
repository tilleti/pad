// Package state implements machine-local state: session, instance lock, config dirs.
//
// Everything here is a plain value passed around (no package-level pool
// variable), per AGENTS.md invariant 4. Machine-local state never lives in the
// pool (invariant 5).
//
// Must not import tcell or internal/term.
package state
