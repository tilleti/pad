# Project status and handoff

Last updated: 2026-11-26. Read this first when resuming; then `docs/decisions.md` and `docs/phase-2.md`.

## Where we are

**Phases 0 and 1 are done and merged to `main`** (Phase 1 merged 2026-11-25, #21). **Phase 2 is feature-complete on branch `phase-2`** (spec `docs/phase-2.md`, approved as D-63; Ctrl+O picker D-64), awaiting owner dogfooding.

Workflow: each work item is a small PR into `phase-2`, merged once CI is green on Windows, macOS and Ubuntu. Coding agents commit locally in their worktrees; the main session reviews, pushes and opens the PRs (pushing is blocked inside agent worktrees). `phase-2` merges to `main` after owner review and dogfooding.

| # | Phase 2 work item | State |
|---|---|---|
| 1 | `internal/search`: find engine (plain, smart case, whole word, RE2 regex), replace planning, fuzz test | Merged (#22) |
| 2 | Pool: labels as subfolders (D-60), pins as `.pin` filename marker (D-61) | Merged (#24) |
| 3 | Mouse: click, Shift+click, drag, double-click, wheel, tab click/middle-click, View: Toggle Mouse | Merged (#26) |
| 3b | `≡` menu (D-62): dropdown + submenus from the command registry, F10, "Menu: Open" | Merged (#27) |
| 3c | Full line editing in prompts (D-55) | Merged (#23) |
| 3d | Ctrl+O folder picker with recents and path jump (D-64) | Merged (#28) |
| 4 | Find bar and replace in a buffer (Ctrl+F / Ctrl+R, Alt+C/W/R/A) | Merged (#29) |
| 5 | Go anywhere: listing cache, folder walk, ranking, `#label`, `:N`, Set Folder, Set Current Label | Merged (#30) |
| 5b | Ctrl+P ranking: multi-word queries, word-start preference | Merged (#32) |
| 6 | Search in pool and folder: results overlay, scopes, streaming, cancel | Merged (#33) |
| 7 | Replace across files with a preview; crash test for an interrupted apply | Merged (#34) |
| 8 | Label and pin commands (Scratch: Set Label…, Toggle Pin) | Merged (#31) |
| 9 | Docs (README, keybindings, STATUS); CI: run for `phase-*` (#25), timing tests in their own step | This PR |

**Acceptance criteria** (`docs/phase-2.md`):

1. Go anywhere, 3 000 scratches: **partly met; needs an owner decision.** Up to 4 letters of the title's rarest word put the scratch first 60% of the time (93% when that word is unique to the title; top 3: 81%). Remembering two words and typing up to 3 letters of each (≤7 keystrokes) puts it first 96% of the time (top 3: 100%). Single-word misses are words shared by many titles, which 4 letters cannot separate. `TestAcceptanceCriterion1` logs the distribution.
2. Find/replace in a buffer with options; Replace All is one undo step: met (tests).
3. Search across pool and folder, skips, never blocks typing: met (tests).
4. Replace across files: preview first, nothing written on cancel, files changed since the search skipped (size + content hash), interrupted apply leaves only complete files: met (unit tests + `TestReplaceCrashRecovery`).
5. Labels and pins as plain folders and filenames, ranked first: met (tests).
6. Mouse and `≡` menu in mock-terminal tests; mouse can be turned off: met.
7. Every new action in the palette; performance targets: met. CI timing step (run alone): go anywhere ~10–32 ms per keystroke over 5 000 scratches + 20 000 files (limit 50 ms); search first result ~20–35 ms, full search up to 1.6 s for a regex on CI runners (limit 2 s).
8. Owner dogfooding: pending.

Implementation choices awaiting owner confirmation are in `docs/assumptions-and-open-questions.md` (the Phase 2 sections marked "not yet confirmed").

## Phase 0 summary

## Key findings

- **Keys:** Terminal.app is legacy (Ctrl+H/I/M/[ merge with Backspace/Tab/Enter/Esc); Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab, F11 never arrive on macOS. Keymap draft updated: Replace is Ctrl+R; tab switching is palette-first until a key is confirmed.
- **Atomic save:** temp + fsync + rename never left a partial file in 1000 kills locally and 300 in iCloud Drive; the naive control did (10 of 100). fsync costs ~8 ms per save on macOS. Stale temp files must be swept on start. CI: 0 partial files in 1000 kills on Windows, Ubuntu and macOS. On Windows any open handle blocks `os.Rename`; POSIX-semantics rename replaces the file instantly when the holder allows delete, so use it first. No iCloud conflict copies from rapid single-machine saves.
- **Clipboard:** tcell's clipboard is OSC 52 only (all OSes), caps replies at 64 KiB, and `HasClipboard()` is unreliable. Preliminary: native tools locally, OSC 52 write over SSH, internal fallback.
- **tcell v3 quirks:** Ctrl+letter arrives as `KeyCtrlX` in legacy mode but as rune + `ModCtrl` in enhanced mode; Shift+Tab is `KeyBacktab` vs Tab + Shift likewise; kitty protocol sends key-release events (`Pressed()==false`) to ignore.

## Next steps

1. Owner: dogfood the `phase-2` build (criterion 8). Build it with `go build -o pad ./cmd/pad` on the `phase-2` branch.
2. Owner: decide whether criterion 1 is met as "one rare word or two short words" (see above), or whether ranking needs more work.
3. Owner: confirm or change the Phase 2 choices in `docs/assumptions-and-open-questions.md`.
4. Agent: fix what dogfooding finds; then merge `phase-2` into `main` and write the Phase 3 spec.

## Open questions still pending

Linux terminals and other Windows terminals (macOS: D-31, Windows Terminal: D-50); themes; the optional `pad` CLI; first LSP languages; self-update and telemetry; per-pool settings; release channels.

## Environment notes

- Pushing from Claude Code: SSH has no key loaded there, so push over HTTPS with gh's credentials (token has the `workflow` scope):
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/tilleti/pad.git <branch>`
- Agent worktrees live in `.claude/worktrees/` (git-ignored); they may start from an old commit, so briefs tell agents which local branch to base on. Agents cannot fetch or push there; the main session pushes their branches.
- CI: timing tests (`*Performance`) skip in the main test step when `CI` is set and run alone in a "performance" step with `PAD_PERF=1`; they always run locally unless `-short`.

- Go 1.27.4 on the owner's Mac; Claude Code can build, run and test directly. No Docker/`container` installed, so Linux and Windows come from CI.
- Spike logs and result files (`keyinput-*`, `clipboard-*`) and root-level binaries (`/bin/`, `/keyinput`, ...) are git-ignored.
- Agent cost approach: Opus plans, reviews and writes judgment docs; Sonnet writes code and tests; Haiku does mechanical runs and edits.
