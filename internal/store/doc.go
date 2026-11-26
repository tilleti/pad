// Package store implements atomic writes, conflict detection and conflict
// copies (AGENTS.md invariants 2 and 3). Local history will be added later.
//
// PAD never holds a file open (D-44): Read opens, reads and closes at once, and
// every write goes to a temp file beside the target, is fsynced, and is renamed
// over it. Each Read and Write returns a Stamp (mtime, size, SHA-256) that the
// caller remembers; Check and SafeWrite compare it with the disk before a
// write so a file changed behind our back is never overwritten (D-19): our
// text goes to a conflict copy instead. A file deleted behind our back is not
// recreated silently (D-21): SafeWrite reports Missing and the caller offers a
// re-save.
//
// Must not import tcell, internal/term or internal/ui.
package store
