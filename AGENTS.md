# AGENTS.md — rules for AI coding agents

PAD ("Put Anything Down") is a terminal-native editor in Go where scratch buffers are first-class. Read `README.md`, then `docs/decisions.md` (the source of truth) before changing anything.

## Non-negotiable invariants

1. **Never lose user text.** A scratch is on disk shortly after each edit pause, and always on quit, crash-safe.
2. **Never write a partial file.** All writes go to a temp file in the same directory, are flushed, then renamed over the target. On Windows, retry the rename with backoff (other processes may briefly hold the file).
3. **Never overwrite a file that changed on disk behind our back.** Compare the modified time or hash recorded at last read/write; on mismatch, save our version as a conflict copy and tell the user.
4. **The pool is an object, never a global.** Pass the pool root through constructors. One active pool per running instance.
5. **Machine-local state stays out of the pool.** Tabs, layout, cursor positions, history snapshots and instance locks live in the local state directory, not in the (possibly synced) pool.
6. **Every action is reachable from the command palette.** Never make a feature depend on a key combination that legacy terminals cannot send (see `docs/keybindings.md`).
7. **Cross-platform from the first commit.** Windows, macOS and Linux. No CGO. No OS-specific assumptions without a build-tagged fallback.

## Out of scope (do not build, do not suggest)

Extensions or a marketplace, git integration, AI/coding-agent integration, a built-in terminal, daily-note workflows, vim-style modal editing, a GUI. If a task seems to require one of these, stop and ask.

## Stack

Go and tcell v3. Chroma for syntax highlighting. See `docs/tech.md`. Adding a dependency requires a short entry in `docs/tech.md` (what, why, license, CGO-free).

## Code layout (proposed)

Keep the editing core UI-agnostic and testable without a terminal.

```
cmd/pad/            entry point, flags
internal/pool/      scratch pool: files, IDs, labels, trash, retention
internal/store/     atomic writes, conflict detection
internal/history/   local history: snapshots, caps, pruning (machine-local)
internal/state/     machine-local state: session, instance lock, config dirs
internal/buffer/    text buffer, cursors, selection, undo (no terminal imports)
internal/search/    find, go-anywhere ranking, search across pool and folders
internal/syntax/    highlighting
internal/lsp/       LSP client
internal/ui/        widgets, layout, palette, tabs, splits
internal/term/      the only package that imports tcell
```

## Working method

- Work one roadmap phase at a time (`docs/roadmap.md`). Do not start a later phase early.
- Each change: small PR, tests included, `go vet` and `gofmt` clean, CI green on all three OSes.
- Required tests: unit tests for `buffer`, `pool`, `store`; scripted terminal tests for UI flows using tcell's in-memory mock terminal; a crash test (kill mid-typing, relaunch, text restored).
- Prefer the simplest thing that satisfies the acceptance criteria. Record any design choice not covered by `docs/decisions.md` in `docs/assumptions-and-open-questions.md` rather than silently deciding it.

## Definition of done

Acceptance criteria for the phase are met, tests pass on Windows, macOS and Linux, docs are updated, and no invariant above is weakened.
