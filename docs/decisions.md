# Decision log

The source of truth. Every entry here was explicitly discussed and agreed on 2026-11-15, unless marked otherwise. Anything from the original brainstorm docs that is not listed here is an *assumption* (see `assumptions-and-open-questions.md`).

## Scope

| ID | Decision | Notes |
|---|---|---|
| D-01 | PAD is a scratch pad that can also open files; scratch is first-class | Not "an editor with a scratch feature" |
| D-02 | One global scratch pool, not per-folder | |
| D-03 | Runs on Windows, macOS and Linux | He uses all three |
| D-04 | Terminal-native TUI, no GUI | GUI adds complexity and latency; VS Code covers GUI needs |
| D-05 | No extensions or marketplace | |
| D-06 | No git integration | |
| D-07 | No AI coding-agent integration | Existing tools already cover this |
| D-08 | No built-in terminal for now | Possible nice-to-have later |
| D-09 | Daily-note workflow is not needed | Obsidian covers it |
| D-10 | Wanted features: syntax highlighting, tabs, split panes, search and replace (including across the pool and a folder), LSP | |

## Project and stack

| ID | Decision | Notes |
|---|---|---|
| D-11 | Build from scratch, as a side project, with AI agents; use other tools as stopgaps meanwhile | Not forking TTT or Micro |
| D-12 | Go with tcell (v3) | Learning Rust is not a goal. Chroma for highlighting to start |
| D-13 | Name: **PAD**, expanded as **Put Anything Down** | |
| D-29 | PAD is open source under the MIT license (2026-11-22) | `LICENSE` is in the repo. Release channels are still an open question |
| D-30 | Go module path is `github.com/tilleti/pad` (2026-11-22) | Matches the GitHub remote |
| D-28 | Build order: Phase 0 spikes, then phases 1 to 5 | See `roadmap.md` |
| D-31 | Supported macOS terminals: Ghostty, the VS Code integrated terminal, and Terminal.app (2026-11-22) | Every core action must work in all three; Terminal.app (legacy keyboard protocol, no OSC 52) sets the floor. Windows and Linux terminals still open |

## Storage and safety

| ID | Decision | Notes |
|---|---|---|
| D-14 | Plain files are the source of truth: one text file per scratch in the pool folder | Any search index is a disposable, rebuildable cache |
| D-15 | Each scratch is self-describing: title from its first line, language from its file extension, random or timestamp IDs (never counters). Machine-local state (tabs, layout, cursors) lives outside the pool | Makes the pool sync-friendly |
| D-16 | Scratches always autosave: debounced, written to a temp file then atomically renamed, never blocking typing | |
| D-17 | Search starts as a plain scan of the pool; a SQLite full-text index may be added later as a rebuildable cache | Pure-Go SQLite driver keeps the binary CGO-free |
| D-18 | Pool location is configurable. Syncing across machines is opt-in: point the pool at a synced folder | Not the default |
| D-19 | Sync and concurrent-edit conflicts are handled from the start: check modified time or hash on save and on refocus; clean buffers reload silently; dirty buffers are never overwritten and get a conflict copy | |
| D-20 | Retention: keep forever by default. Opt-in auto-delete after N days; pinned scratches are exempt; expired ones go to a trash folder first | |
| D-21 | Promotion (Save As): write and verify the new file before removing the pool copy; the tab stays open as a normal file buffer with its undo history; if the file is deleted externally while open, keep the text and offer to re-save | |
| D-23 | Autosave of real files is a setting, default on, with an option to turn it off. Safety nets: a "revert to last saved" snapshot, debounced saves, and the same conflict check as D-19. Scratches always autosave regardless | |
| D-27 | The undo stack is session-only. Instead, local history: periodic machine-local snapshots of each buffer (after idle, on save, on promote), capped by count and age, with a "Restore previous version" command | |

## Interaction

| ID | Decision | Notes |
|---|---|---|
| D-32 | macOS keymap from spike 1 (2026-11-22): palette is Ctrl+P then `>` (F1 extra where it arrives); quit is Ctrl+Q plus palette; Replace is Ctrl+R; tabs are Alt+1..9 plus palette, with a one-time hint when VS Code's Option-as-Meta is off; selection keys Terminal.app cannot send are covered by palette commands and a documented profile tweak | Details in `keybindings.md` |
| D-22 | GUI-style, modeless keybindings with a command palette; every action reachable via the palette; no core action depends on keys that legacy terminals cannot send | Draft keymap in `keybindings.md` |

## Pools, instances and projects

| ID | Decision | Notes |
|---|---|---|
| D-24 | Two instances can run at once over the same pool. The first instance restores the last layout and is the only one that saves session state; extra instances start blank | |
| D-25 | One active pool per running instance, chosen at launch (flag, environment variable or config), e.g. for work versus personal. No in-app pool switching or cross-pool search for now. In code, the pool is an object, not a global | |
| D-26 | Projects are an optional label inside a pool, used to filter and rank (PAD may suggest one from the launch folder), not a separate pool. Nothing is hidden by default | How the label is stored (folder versus filename) is still to be settled |

## Conventions

- Anything in the original brainstorm docs counts as an assumption, not a decision, unless it appears in this log.
- Decisions are changed only by an explicit new decision, recorded here with the date.
