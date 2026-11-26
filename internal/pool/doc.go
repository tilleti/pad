// Package pool implements the scratch pool: files, IDs, labels, trash, retention.
//
// The pool is an object (invariant 4, D-25): Open returns a *Pool bound to one
// root folder, and nothing in this package is global mutable state. All file
// reads and writes go through internal/store, so every write is atomic and
// never clobbers a file that changed on disk behind our back (invariants 2, 3).
//
// Must not import tcell, internal/term, internal/ui or internal/state.
package pool
