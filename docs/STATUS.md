# Project status and handoff

Last updated: 2026-11-22. Branch: `phase-0` (not pushed). Read this first when resuming; then `docs/decisions.md` and `docs/spikes/phase-0.md`.

## Where we are

Design is complete and consolidated; Phase 0 (cross-OS spikes) is in progress. Spike 1 (key input) is partly done. No production code exists (`cmd/` and `internal/` are not created).

## What was done (2026-11-22 session)

1. Reviewed the repo, memory and docs; confirmed the design docs (`docs/decisions.md` D-01 to D-28) are the source of truth.
2. Added `CLAUDE.md` (imports `AGENTS.md`, session checklist) and the Phase 0 spec `docs/spikes/phase-0.md`.
3. Recorded decisions: D-29 MIT license, D-30 module path `github.com/tilleti/pad`. Narrowed the license open question to release channels.
4. Owner decisions for Phase 0: Mac only for now; work on a `phase-0` branch, not `main`; review each spike before the next; order is key-input, atomic save, clipboard.
5. Wrote and fixed the key-input tester `spikes/keyinput/main.go` (tcell v3.6.0). Compiles and runs on the owner's Mac.
6. Ran it in two terminals and wrote interim results in `docs/spikes/key-input.md`.

### Commits

| Commit | Branch | What |
|---|---|---|
| `e9a3813` | main, phase-0 | CLAUDE.md and Phase 0 spec |
| `dae404f` | phase-0 | D-29, D-30, plan updates |
| `6726ed0` | phase-0 | key-input tester and go.mod |
| `cb46e8d` | phase-0 | fix for tcell v3 event API |
| `ad08aa4` | phase-0 | interim key-input results |

`main` contains only up to `e9a3813`. Nothing is pushed to `origin`.

## Key findings so far (details in `docs/spikes/key-input.md`)

- Terminal.app uses the legacy keyboard protocol (tcell reports 0): Ctrl+H, I, M and [ merge with Backspace, Tab, Enter and Esc. The `rex` terminal uses an enhanced protocol (1) and keeps them distinct. PAD must work in both.
- On macOS, Ctrl+arrows, Ctrl+Shift+letter, Ctrl+Tab and F11 never reach the program in either terminal.
- Alt+Left/Right arrive as Alt+b / Alt+f in Terminal.app. Alt+Up/Down work.
- Ctrl+S and Ctrl+Q are not eaten by flow control.
- Home, End, PgUp, PgDn, Delete: not seen in Terminal.app; retest.
- Paste arrives as a paste event; resize works.
- Proposed keymap changes (not yet applied to `keybindings.md`): drop Ctrl+H for Replace (use Ctrl+R plus palette); make tab switching palette-driven or test other keys; keep Ctrl+Shift, Ctrl+arrows and Ctrl+Tab actions palette-only on macOS.

## tcell v3.6.0 API notes

- Events: `screen.EventQ()` returns a channel (there is no `PollEvent`). Key events have `Key()`, `Str()`, `Name()`, `Modifiers()`, `Pressed()`, `Repeat()`. There is no `Rune()`.
- Useful extras: `KeyboardProtocol()`, `EnablePaste()`, and for the clipboard spike `SetClipboard`, `GetClipboard`, `HasClipboard` on `Screen`. Check whether these already do OSC 52 before building anything.
- API reference: https://pkg.go.dev/github.com/gdamore/tcell/v3

## Next steps (in order)

1. **Finish spike 1.** Retest in iTerm2 and the VS Code terminal; retest Home/End/PgUp/PgDn/Delete/Insert, Ctrl+X, Alt+Left/Right with Option-as-Meta on and off, Alt+number, Ctrl+PgUp/PgDn. Real-terminal checks need a real terminal; a pty or tmux harness can smoke-test the tester but cannot stand in for iTerm2 or VS Code.
2. **Apply the keymap changes** to `docs/keybindings.md`, finalize `docs/spikes/key-input.md`, owner reviews.
3. **Spike 2: atomic save and file watching** (`docs/spikes/phase-0.md`). Includes a kill-mid-write loop of 1000 iterations and change detection in a synced folder. Linux behavior can be approximated in Apple's `container` tool (Apple silicon, macOS 15+); Windows is untested for now.
4. **Spike 3: clipboard** (native tools versus OSC 52, locally and over SSH; check tcell's built-in clipboard methods first).
5. **Merge `phase-0` into `main`** once write-ups are reviewed; then write the Phase 1 spec (starts with CI on all three OSes).

## Open questions still pending

Supported terminals and Windows versions; mouse support (note: this session showed some terminals turn the scroll wheel into arrow keys); themes; the optional `pad` CLI; first LSP languages; self-update and telemetry; per-pool settings; release channels (winget, Homebrew, Scoop).

## Environment notes

- Go 1.27.4 (Homebrew, darwin/arm64) on the owner's MacBook Air. Run `go mod tidy` after pulling.
- Key-input logs (`keyinput-*.log`) are git-ignored; each run writes a new file in the current directory.
- Claude Cowork sessions run commands in a Linux VM that cannot run the Mac's Go, and git there leaves `.lock` and `tmp_obj_*` files in `.git` unless deletion is approved. Claude Code on the Mac does not have this limitation.
