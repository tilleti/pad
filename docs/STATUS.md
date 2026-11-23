# Project status and handoff

Last updated: 2026-11-23. Read this first when resuming; then `docs/decisions.md` and `docs/phase-1.md`.

## Where we are

**Phase 0 is done and merged to `main`.** **Phase 1 is in progress on branch `phase-1`** (approved spec: `docs/phase-1.md`; defaults confirmed as D-31 to D-44).

Workflow: each work item is a small PR into `phase-1`, merged by the agent once CI is green on Windows, macOS and Ubuntu. `phase-1` merges to `main` after owner review and dogfooding at the end of the phase.

| # | Work item | State |
|---|---|---|
| 1 | Skeleton + CI (3 OSes, gofmt, vet, race tests, cross-builds, no-tcell rule) | Merged (#1) |
| 2 | `internal/store`: atomic write, POSIX rename on Windows, conflict copies, crash test | Merged (#3) |
| 3 | `internal/state`: folders, per-pool state, OS instance lock | Merged (#2) |
| 4 | `internal/pool`: IDs, scratches, Save, Set language, trash, Promote | Merged (#5) |
| 5 | `internal/buffer`: lines, graphemes, selection, undo, fuzz test | Merged (#4) |
| 6 | `internal/term` + `internal/ui`: editor view, key normalization, command registry | Merged (#6) |
| 7-8 | Autosave, session restore, tabs, open, Save, Save As, recovery copies | In progress |
| 9 | Command palette (widget in progress; wiring after 7-8) | In progress |
| 10 | Clipboard backend merged (#7); Ctrl+C/X/V wiring after 7-8 | Half done |
| 11 | Crash test in CI | Pending (may come with 7-8) |
| 12 | Docs | Ongoing |

Try it: `go run ./cmd/pad [file]` (Ctrl+Q quits). Until 7-8 lands, nothing is saved.

Behavior choices made during implementation and awaiting owner confirmation are listed in `docs/assumptions-and-open-questions.md` (buffer, pool, editor, clipboard sections).

## Phase 0 summary

## Key findings

- **Keys:** Terminal.app is legacy (Ctrl+H/I/M/[ merge with Backspace/Tab/Enter/Esc); Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab, F11 never arrive on macOS. Keymap draft updated: Replace is Ctrl+R; tab switching is palette-first until a key is confirmed.
- **Atomic save:** temp + fsync + rename never left a partial file in 1000 kills locally and 300 in iCloud Drive; the naive control did (10 of 100). fsync costs ~8 ms per save on macOS. Stale temp files must be swept on start. CI: 0 partial files in 1000 kills on Windows, Ubuntu and macOS. On Windows any open handle blocks `os.Rename`; POSIX-semantics rename replaces the file instantly when the holder allows delete, so use it first. No iCloud conflict copies from rapid single-machine saves.
- **Clipboard:** tcell's clipboard is OSC 52 only (all OSes), caps replies at 64 KiB, and `HasClipboard()` is unreliable. Preliminary: native tools locally, OSC 52 write over SSH, internal fallback.
- **tcell v3 quirks:** Ctrl+letter arrives as `KeyCtrlX` in legacy mode but as rune + `ModCtrl` in enhanced mode; Shift+Tab is `KeyBacktab` vs Tab + Shift likewise; kitty protocol sends key-release events (`Pressed()==false`) to ignore.

## Next steps

1. Agent: finish Phase 1 items 7-11 (above).
2. Owner: try `go run ./cmd/pad` once autosave lands; confirm or change the implementation choices in `docs/assumptions-and-open-questions.md`.
3. Owner: about a week of dogfooding on the Mac (Phase 1 acceptance criterion 7); then merge `phase-1` into `main`.

## Open questions still pending

Windows and Linux terminals and Windows versions (macOS: D-31); mouse support; themes; the optional `pad` CLI; first LSP languages; self-update and telemetry; per-pool settings; release channels.

## Environment notes

- Pushing from Claude Code: SSH has no key loaded there, so push over HTTPS with gh's credentials (token has the `workflow` scope):
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/tilleti/pad.git <branch>`
- Agent worktrees live in `.claude/worktrees/` (git-ignored); they may start from an old commit, so briefs tell agents which branch to base on.

- Go 1.27.4 on the owner's Mac; Claude Code can build, run and test directly. No Docker/`container` installed, so Linux and Windows come from CI.
- Spike logs and result files (`keyinput-*`, `clipboard-*`) and root-level binaries (`/bin/`, `/keyinput`, ...) are git-ignored.
- Agent cost approach: Opus plans, reviews and writes judgment docs; Sonnet writes code and tests; Haiku does mechanical runs and edits.
