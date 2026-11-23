# Phase 1 spec: a notepad that never loses anything

Status: **draft, awaiting owner review (2026-11-22).** Roadmap reference: `docs/roadmap.md` (Phase 1). No Phase 1 code is written until the owner approves this spec and the proposed defaults below.

## Goal

A usable everyday notepad: type into a scratch, kill the process at any moment, relaunch, and the text and tabs are back. On Windows, macOS and Linux, proven in CI.

## Scope

1. Go skeleton (`cmd/pad`, `internal/...` per `AGENTS.md`) and CI on all three OSes.
2. Pool as an object (D-25): create, list, read, write and delete scratches.
3. Text editing core: cursor, selection, undo/redo, clipboard (approach from spike 3).
4. Ctrl+N creates a scratch; scratches autosave (D-16).
5. Session restore: tabs and cursor positions, saved only by the first instance (D-24).
6. Tabs.
7. Open an existing file; Save (real files); Save As, which promotes a scratch to a file (D-21).
8. F1 command palette listing every action (D-22, invariant 6).
9. Store layer: atomic write and conflict detection from day one (invariants 2 and 3), using spike 2's results.

## Out of scope for Phase 1

Go-anywhere and search (Phase 2); syntax highlighting, autosave of real files, local history, splits, multi-instance editing rules beyond "first instance saves session" (Phase 3); LSP (Phase 4); retention, trash UI, themes, packaging (Phase 5); mouse; config file; key remapping.

## Proposed defaults (need owner confirmation)

Each of these is a design choice not covered by `docs/decisions.md`. They are also listed in `docs/assumptions-and-open-questions.md`. Once confirmed they become D-31 onward.

| # | Topic | Proposal | Why |
|---|---|---|---|
| P-1 | Scratch ID and filename | Time-sortable ID, 26 characters, Crockford base32 lowercase (48-bit milliseconds + 80 random bits, ULID layout), written with the standard library only. Filename `<id>.<ext>`, e.g. `01jdx3k9q8f2m4n6p0r1s3t5v7.txt` | Never a counter (D-15); sorts by creation time; no collisions across synced machines; no dependency |
| P-2 | Default extension for a new scratch | `.txt`. A palette command "Set language" renames the file to another extension (`.md`, `.py`, ...) | Language comes from the extension (D-15); plain text is the safest default |
| P-3 | Default pool folder | macOS `~/Library/Application Support/PAD/pool`; Linux `$XDG_DATA_HOME/pad/pool` (fallback `~/.local/share/pad/pool`); Windows `%LocalAppData%\PAD\pool`. Override with `--pool <dir>` or `PAD_POOL`. A palette command "Reveal pool folder" prints the path | Matches `architecture.md`. Config file deferred |
| P-4 | Machine-local state folder | macOS `~/Library/Application Support/PAD/state`; Linux `$XDG_STATE_HOME/pad` (fallback `~/.local/state/pad`); Windows `%LocalAppData%\PAD\state`. Override with `PAD_STATE`. Inside it, one subfolder per pool, named from a short hash of the pool's absolute path | Keeps tabs and cursors out of the pool (invariant 5); two pools never share a session |
| P-5 | First-instance detection | An OS file lock (`flock` on macOS/Linux, `LockFileEx` on Windows, via `golang.org/x/sys`) on `instance.lock` in the pool's state subfolder, with the PID written inside for diagnostics. The lock dies with the process, so a crash never leaves a stale lock | PID-only lock files go stale after a crash |
| P-6 | Autosave timing | Save 750 ms after the last edit, and at most every 5 s during continuous typing; also on quit, tab switch and focus loss. Writes run off the UI goroutine | "Shortly after each edit pause" (invariant 1) without blocking typing (D-16) |
| P-7 | Text buffer | A slice of lines behind a small `Buffer` interface. Positions are (line, byte offset); the cursor moves by grapheme cluster and columns use display width (both libraries already come in with tcell). Undo is a list of insert/delete operations, grouped by pause or word | Simplest structure that is easy to test; fine for scratch-sized files; swappable later (`architecture.md`) |
| P-8 | Text encoding and line endings | UTF-8 only. A file with invalid UTF-8 opens read-only with a notice. Line endings: keep the file's style (LF or CRLF) on save; new scratches use LF | Never corrupt a file we cannot represent |
| P-9 | Unsaved edits to real files | Real files save on Ctrl+S only in Phase 1 (autosave of real files is Phase 3, D-23). Until then, a dirty real-file buffer gets a recovery copy in the local state folder, restored on relaunch | Keeps "never lose text" for files too, without writing to the user's file unasked |
| P-10 | Session file | `session.json` in the pool's state subfolder: open tabs (scratch ID or file path), active tab, cursor and scroll per tab. Written atomically, debounced, only by the first instance | D-24 |
| P-11 | Open file | Ctrl+O and palette: a path prompt with Tab completion of folder names | Plain Ctrl+letter keys arrive in every tested terminal (Ctrl+O still to confirm in spike 1); no file explorer needed yet |
| P-12 | Save As prompt | Path prompt prefilled with the current folder and a filename from the scratch's first line | D-21 |
| P-13 | Quit | Ctrl+Q quits immediately after a final save; nothing to confirm, since scratches are always saved and dirty real files have recovery copies | Notepad-like, no "save changes?" dialog |
| P-14 | Clipboard | Decided by spike 3 | |
| P-15 | Keymap | `docs/keybindings.md` after spike 1 review | |

## Conflict handling in Phase 1

Invariant 3 applies from the first commit, so the store records modified time, size and a hash at every read and write, and checks before every write. Phase 1 behavior: a clean buffer reloads silently on refocus; a dirty buffer writes a conflict copy (`<name>.conflict-<timestamp>.<ext>`) beside the original and shows a notice. The fuller UI (compare, choose) comes in Phase 3.

## Testing

- Unit tests for `buffer`, `pool`, `store`, `state` (no terminal imports in those packages).
- Scripted UI tests with tcell v3's in-memory mock terminal: type, switch tabs, palette, Save As.
- **Crash test:** a test helper runs the real app loop on a mock screen in a child process, fed a script of keystrokes; the parent kills it (SIGKILL / TerminateProcess) at random points, relaunches it, and checks every scratch on disk is a complete earlier version and the session restores. Runs in CI on all three OSes.
- CI: GitHub Actions, `ubuntu-latest`, `macos-latest`, `windows-latest`; `gofmt`, `go vet`, `go test -race`, `GOOS` cross-builds. Extends the spikes workflow.

## Acceptance criteria

1. On each OS in CI: type into a new scratch, kill the process mid-typing, relaunch: text and tabs are back (crash test, 200 iterations per OS per CI run).
2. No partial file is ever found by the crash test; no write happens to a file changed on disk behind PAD's back (conflict-copy test).
3. Every action in this phase is in the F1 palette.
4. Two instances on one pool: only the first restores and saves the session; the second starts blank.
5. Save As promotes a scratch: the new file is written and verified before the pool copy is removed; the tab keeps its undo history.
6. Unit, UI and crash tests pass on all three OSes; `gofmt` and `go vet` clean.
7. Owner dogfoods for about a week on the Mac.

## Work breakdown (one small PR each)

| # | PR | Depends on | Suggested agent |
|---|---|---|---|
| 1 | Skeleton: `cmd/pad`, empty packages, CI workflow, `gofmt`/`vet` gate | spec approval | Haiku |
| 2 | `internal/store`: atomic write, conflict check, conflict copy (port of spike 2) | 1 | Sonnet |
| 3 | `internal/state`: OS folders, per-pool state subfolder, instance lock | 1 | Sonnet |
| 4 | `internal/pool`: IDs, create/list/read/write/delete, titles from first line | 2 | Sonnet |
| 5 | `internal/buffer`: lines, cursor, selection, grapheme movement, undo/redo | 1 | Sonnet (Opus reviews closely) |
| 6 | `internal/term` + `internal/ui`: single tab editor view on tcell, mock-terminal tests | 5 | Sonnet |
| 7 | Autosave loop and session save/restore | 3, 4, 6 | Sonnet |
| 8 | Tabs, Ctrl+N, Ctrl+W, open file, Save, Save As | 7 | Sonnet |
| 9 | Command palette | 6 | Sonnet |
| 10 | Clipboard | 6, spike 3 | Sonnet |
| 11 | Crash test in CI on all three OSes | 7 | Sonnet |
| 12 | Docs: README usage, STATUS, decisions | all | Haiku |

PRs 2, 3 and 5 can run in parallel after PR 1.
