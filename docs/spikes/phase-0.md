# Phase 0 spec: cross-OS spikes

Status: **done 2026-11-22; merged to `main`.** Roadmap reference: `docs/roadmap.md` (Phase 0). Spike code is throwaway; the written results are what matter.

## Goal

Answer the three riskiest cross-platform questions before any real code depends on the answers.

## Ground rules

- Throwaway code lives in `spikes/<name>/`, one small `main` package per spike. Nothing in `internal/` or `cmd/` yet.
- Go + tcell v3 only (D-12). No CGO. No dependency beyond tcell unless a spike needs it, and then it is recorded in `docs/tech.md`.
- Each spike ends with `docs/spikes/<name>.md`: what was tested, on which OS and terminal, results as a table, and a recommendation.
- Real-terminal testing is manual and done by the owner on his own machines. Agents write the tools and the write-ups; the owner supplies observations.

## Spike 1: key-input tester (do first)

**Why:** the keymap is a draft, and the UI design depends on which keys terminals actually deliver.

**Tool:** a tcell program that puts the terminal in raw mode and, for every key event, prints key name, modifiers, rune, and whether the kitty keyboard protocol was active. `Esc` twice exits. It also logs each event to a timestamped text file so results can be pasted into the write-up.

**Test matrix (minimum):** Windows Terminal, macOS Terminal.app, iTerm2, one Linux terminal (GNOME Terminal or Konsole), and VS Code's integrated terminal.

**Keys to test:** every row of the draft map in `docs/keybindings.md`, plus Ctrl+I/M/H/[, Ctrl+Shift+letter, Ctrl+Tab, Alt+arrows, Shift+arrows, Ctrl+arrows, Home/End, PgUp/PgDn, F1 to F12, Ctrl+S/Q (flow control), bracketed paste.

**Output:** `docs/spikes/key-input.md` with a table (key x terminal x delivered/ambiguous/missing) and an updated `docs/keybindings.md`.

**Done when:** every key in the draft map is marked deliverable, ambiguous or palette-only, on every terminal in the matrix.

## Spike 2: atomic save and file watching

**Why:** invariants 2 and 3 in `AGENTS.md` (never write a partial file; never overwrite a file changed behind our back) must hold on all three OSes.

**Tool:** a small program that writes via temp file + flush + rename, with a retry-with-backoff loop for Windows, plus a stress harness.

**Questions to answer:**
1. Does rename-over-existing work on Windows when another process has the target open for reading? How long does the retry need to be?
2. Is flush (fsync) behavior acceptable for debounced autosave (time per save for typical scratch sizes)?
3. How reliable is file-change detection (modified time vs. hash vs. a watcher library) in a folder synced by iCloud, OneDrive or Dropbox? Is polling on refocus enough?
4. Does a kill -9 / forced termination mid-write ever leave a partial target file? (Run 1000 iterations.)

**Output:** `docs/spikes/atomic-save.md` with results per OS and a recommended `internal/store` approach.

**Done when:** a crash-loop test passes 1000 iterations on each OS with zero partial or lost files, and the Windows retry policy is written down.

## Spike 3: clipboard

**Why:** copy and paste must work, including over SSH.

**Compare:** native tools (pbcopy/pbpaste, wl-copy/xclip, Windows clipboard API without CGO) against the terminal's OSC 52 escape sequence.

**Questions to answer:** which terminals honor OSC 52 for write and for read; size limits; behavior inside tmux and over SSH; what to do when neither works (internal clipboard only, with a notice).

**Output:** `docs/spikes/clipboard.md` with a support table and a recommendation.

**Done when:** copy-out and paste-in are verified on each terminal in the matrix, locally and over SSH where possible.

## Order and sizing

1. Key-input tester (small; unblocks the keymap).
2. Atomic save (largest; protects the core promise).
3. Clipboard (small).

Spikes 2 and 3 are independent of spike 1 and can be run by separate agents in parallel once spike 1's scaffolding (go.mod, folder layout) exists.

## Prerequisites

- Go toolchain installed on the machine where code is built (not currently available in the Cowork VM: build and run spikes on the Mac, and on Windows and Linux for cross-OS testing).
- Decide the Go module path (suggested: `github.com/tilleti/pad`, matching the remote) and minimum Go version.
- CI is not needed for Phase 0; it is the first task of Phase 1.

## Decisions (2026-11-22)

- **Test machines:** Mac only for now. Windows Terminal and Linux terminal-emulator results are deferred; spikes record "untested" for those cells rather than guessing. Linux filesystem and clipboard behavior can be approximated with a container (see below).
- **Module path:** `github.com/tilleti/pad` (D-30).
- **Branch:** all Phase 0 work happens on the `phase-0` branch, merged to `main` when the write-ups are done.
- **Pace:** one spike at a time, owner reviews each before the next starts. Order: key-input, atomic save, clipboard.
- **Go:** installed on the owner's Mac. The agent's command shell is a Linux VM that cannot see it, so the owner builds and runs spike code locally.

## Linux and container testing

Apple's `container` tool runs Linux containers as lightweight VMs on Apple silicon Macs (macOS 26 recommended, macOS 15 minimum). It can run Go-built Linux binaries (`GOOS=linux GOARCH=arm64`), so it is useful for:

- **Atomic save and crash-loop test (spike 2):** yes, to check Linux filesystem semantics (ext4/overlayfs) and kill -9 behavior.
- **Clipboard (spike 3):** only the "no clipboard available" fallback path, since a container has no display or clipboard tool.
- **Key input (spike 1):** not useful. Keys still come from the Mac terminal; a container does not reproduce Linux terminal emulators.

Windows cannot be run this way; it needs a separate machine or VM later.

## Decisions (2026-11-22, second session)

These replace the "one spike at a time" and "agent cannot run Go" notes above.

- **Pace:** spikes 2 and 3 run in parallel with the remaining spike 1 terminal tests; the owner reviews all three write-ups together.
- **Go in the agent shell:** Claude Code runs on the owner's Mac and can build, run and test spike code directly.
- **Windows and Linux via CI:** `phase-0` is pushed to origin and a spikes-only GitHub Actions workflow runs spike 2 on Windows, Ubuntu and macOS runners. Key input and clipboard still need real terminals.
- **Synced-folder test:** spike 2 may use a temporary folder in the owner's iCloud Drive, deleted afterwards.
- **Phase 1 spec:** may be drafted during Phase 0 (spec and proposed defaults only; no Phase 1 code until the owner approves).
