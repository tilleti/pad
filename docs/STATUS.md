# Project status and handoff

Last updated: 2026-11-25. Read this first when resuming; then `docs/decisions.md` and `docs/phase-1.md`.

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
| 7-8 | Autosave, session restore, tabs, open, Save, Save As, recovery copies | Merged (#9) |
| 9 | Command palette: widget (#8) and wiring (#10) | Merged |
| 10 | Clipboard: backend (#7) and Ctrl+C/X/V (#10) | Merged |
| 11 | Crash test in CI (kill mid-typing 50x, relaunch, text and tabs back) | Merged (#9) |
| 12 | Docs: README "Try it", STATUS | Done |
| 13 | Dogfood fix: tab styling and gap under the tab bar (D-45) | Merged (#13) |
| 14 | Dogfood fix: "Scratch: Delete" to trash (D-47) | Merged (#14) |
| 15 | Dogfood fix: soft word wrap (D-46) | Merged (#15) |
| 16 | Dogfood fix: shorter palette list, recent commands first (D-48) | Merged (#16) |
| 17 | Owner review: confirm prompts (Save As overwrite, re-save deleted scratch, File: Delete) (D-52, D-55, D-57) | Merged (#19) |
| 18 | Owner review: notice for mixed line endings (D-51) | Merged (#18) |

**Phase 1 is feature-complete (2026-11-23).** First dogfooding round (Windows Terminal, work laptop) produced D-45 to D-50; items 13-16 are the resulting fixes. All acceptance criteria 1-6 are covered by tests in CI on Windows, macOS and Ubuntu. Criterion 7: the owner dogfooded extensively on Windows (2026-11-25) with no further feedback, and confirmed the implementation choices as D-51 to D-59 with small changes (items 17-18, merged). **Phase 1 is done**; `phase-1` merges to `main` and Phase 2 starts on branch `phase-2`. Phase 2 spec draft: `docs/phase-2.md` (D-60 to D-62 confirmed). Try it: see README "Try it".

Bugs found and fixed in review: autosave after a conflict would have overwritten the external version (invariant 3); macOS `/var` symlink broke session restore on first run; autosave timers never fired with a real clock; Windows needed POSIX-semantics rename and lock-region tweaks.

Behavior choices made during implementation and awaiting owner confirmation are listed in `docs/assumptions-and-open-questions.md` (buffer, pool, editor, clipboard sections).

## Phase 0 summary

## Key findings

- **Keys:** Terminal.app is legacy (Ctrl+H/I/M/[ merge with Backspace/Tab/Enter/Esc); Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab, F11 never arrive on macOS. Keymap draft updated: Replace is Ctrl+R; tab switching is palette-first until a key is confirmed.
- **Atomic save:** temp + fsync + rename never left a partial file in 1000 kills locally and 300 in iCloud Drive; the naive control did (10 of 100). fsync costs ~8 ms per save on macOS. Stale temp files must be swept on start. CI: 0 partial files in 1000 kills on Windows, Ubuntu and macOS. On Windows any open handle blocks `os.Rename`; POSIX-semantics rename replaces the file instantly when the holder allows delete, so use it first. No iCloud conflict copies from rapid single-machine saves.
- **Clipboard:** tcell's clipboard is OSC 52 only (all OSes), caps replies at 64 KiB, and `HasClipboard()` is unreliable. Preliminary: native tools locally, OSC 52 write over SSH, internal fallback.
- **tcell v3 quirks:** Ctrl+letter arrives as `KeyCtrlX` in legacy mode but as rune + `ModCtrl` in enhanced mode; Shift+Tab is `KeyBacktab` vs Tab + Shift likewise; kitty protocol sends key-release events (`Pressed()==false`) to ignore.

## Next steps

0. Phase 2 (`docs/phase-2.md`, approved as D-63; Ctrl+O picker D-64) on branch `phase-2`. Coding agents commit locally in their worktrees; the main session reviews, pushes and opens the PRs (pushing is blocked inside agent worktrees).

1. Owner: dogfood PAD for about a week on the Mac (criterion 7), in Ghostty, VS Code and Terminal.app. Note anything odd.
2. Owner: confirm or change the implementation choices in `docs/assumptions-and-open-questions.md` (buffer, pool, editor, clipboard, app, wiring, delete scratch, word wrap, palette sections).
3. Agent: fix what dogfooding finds; then merge `phase-1` into `main` and write the Phase 2 spec.

## Open questions still pending

Windows and Linux terminals and Windows versions (macOS: D-31); mouse support; themes; the optional `pad` CLI; first LSP languages; self-update and telemetry; per-pool settings; release channels.

## Environment notes

- Pushing from Claude Code: SSH has no key loaded there, so push over HTTPS with gh's credentials (token has the `workflow` scope):
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/tilleti/pad.git <branch>`
- Agent worktrees live in `.claude/worktrees/` (git-ignored); they may start from an old commit, so briefs tell agents which branch to base on.

- Go 1.27.4 on the owner's Mac; Claude Code can build, run and test directly. No Docker/`container` installed, so Linux and Windows come from CI.
- Spike logs and result files (`keyinput-*`, `clipboard-*`) and root-level binaries (`/bin/`, `/keyinput`, ...) are git-ignored.
- Agent cost approach: Opus plans, reviews and writes judgment docs; Sonnet writes code and tests; Haiku does mechanical runs and edits.
