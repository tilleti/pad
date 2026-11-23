# Project status and handoff

Last updated: 2026-11-22 (second session). Branch: `phase-0` (local only; push blocked, see below). Read this first when resuming; then `docs/decisions.md` and `docs/spikes/phase-0.md`.

## Where we are

Phase 0 (cross-OS spikes). All three spike tools exist. Spike 2 is complete (macOS, iCloud, and Windows/Ubuntu/macOS CI). What remains is owner key and clipboard testing in real terminals, and owner review. The Phase 1 spec is drafted (`docs/phase-1.md`) and awaits review. No production code (`cmd/`, `internal/`) yet.

| Spike | Tool | Write-up | Remaining |
|---|---|---|---|
| 1 Key input | `spikes/keyinput` (free-form, and `-guided` checklist that writes a results table) | `docs/spikes/key-input.md` (rex, Terminal.app) | Ghostty guided run done. Owner: guided run in VS Code terminal and Terminal.app (D-31 supported set); retest Shift+Home/End, F1, F11 |
| 2 Atomic save | `spikes/atomicsave` + `.github/workflows/spikes.yml` | `docs/spikes/atomic-save.md` (macOS, iCloud, Windows/Ubuntu/macOS CI, Windows POSIX rename) | Second-device iCloud test (owner, optional) |
| 3 Clipboard | `spikes/clipboard` | `docs/spikes/clipboard.md` (tcell research, macOS native; Terminal.app and Claude desktop panel ignore OSC 52) | VS Code terminal: full OSC 52 read/write to 1 MB. iTerm2/tmux/SSH only if they will be supported |

## Owner decisions this session (recorded in `docs/spikes/phase-0.md`)

Spikes run in parallel and are reviewed together; `phase-0` is pushed and a spikes-only CI workflow runs on Windows/Ubuntu/macOS; a temporary iCloud Drive folder may be used (done, deleted); the Phase 1 spec may be drafted now (no Phase 1 code until approved).

## Pushing from Claude Code

SSH has no key loaded in Claude Code's shell. Push over HTTPS with gh's credentials (the token has the `workflow` scope since 2026-11-22):
`git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/tilleti/pad.git phase-0`

## Key findings

- **Keys:** Terminal.app is legacy (Ctrl+H/I/M/[ merge with Backspace/Tab/Enter/Esc); Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab, F11 never arrive on macOS. Keymap draft updated: Replace is Ctrl+R; tab switching is palette-first until a key is confirmed.
- **Atomic save:** temp + fsync + rename never left a partial file in 1000 kills locally and 300 in iCloud Drive; the naive control did (10 of 100). fsync costs ~8 ms per save on macOS. Stale temp files must be swept on start. CI: 0 partial files in 1000 kills on Windows, Ubuntu and macOS. On Windows any open handle blocks `os.Rename`; POSIX-semantics rename replaces the file instantly when the holder allows delete, so use it first. No iCloud conflict copies from rapid single-machine saves.
- **Clipboard:** tcell's clipboard is OSC 52 only (all OSes), caps replies at 64 KiB, and `HasClipboard()` is unreliable. Preliminary: native tools locally, OSC 52 write over SSH, internal fallback.
- **tcell v3 quirks:** Ctrl+letter arrives as `KeyCtrlX` in legacy mode but as rune + `ModCtrl` in enhanced mode; Shift+Tab is `KeyBacktab` vs Tab + Shift likewise; kitty protocol sends key-release events (`Pressed()==false`) to ignore.

## Next steps

2. Owner: run `go run ./spikes/keyinput -guided` in iTerm2, VS Code terminal and Terminal.app; run `go run ./spikes/clipboard` per its README. Leave the generated `.md` files in the repo root (git-ignored) for the agent to fold in.
3. Agent: fold CI and owner results into the three write-ups; finalize `docs/keybindings.md`.
4. Owner: review the three write-ups and `docs/phase-1.md` (confirm or change P-1 to P-15).
5. Merge `phase-0` into `main`; record confirmed P-items as D-31 onward; start Phase 1 (PR 1: skeleton + CI).

## Open questions still pending

Windows and Linux terminals and Windows versions (macOS: D-31); mouse support; themes; the optional `pad` CLI; first LSP languages; self-update and telemetry; per-pool settings; release channels.

## Environment notes

- Go 1.27.4 on the owner's Mac; Claude Code can build, run and test directly. No Docker/`container` installed, so Linux and Windows come from CI.
- Spike logs and result files (`keyinput-*`, `clipboard-*`) and root-level binaries (`/bin/`, `/keyinput`, ...) are git-ignored.
- Agent cost approach: Opus plans, reviews and writes judgment docs; Sonnet writes code and tests; Haiku does mechanical runs and edits.
