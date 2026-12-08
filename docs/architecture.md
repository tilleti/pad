# Architecture

Legend: **[Decided]** = in `decisions.md`. **[Proposed]** = a sensible default for agents to follow, not yet confirmed; change freely.

## Overview

```
 term (tcell) ──► ui (tabs, splits, palette) ──► buffer (text, cursors, selection)
                                  │                    │
                                  ▼                    ▼
                         search / syntax / lsp     store (atomic write, conflicts, history)
                                                       │
                                        ┌──────────────┴──────────────┐
                                        ▼                             ▼
                                  pool (plain files)          state (machine-local)
```

The editing core (`buffer`, `pool`, `store`, `search`) never imports the terminal package, so it can be unit tested without a terminal. **[Proposed]**, following the layering lesson from TTT.

## The pool

- A folder of plain text files, one per scratch. **[Decided: D-14]**
- Self-describing: title = first line, language = extension, IDs random or timestamp-based, never counters. **[Decided: D-15]** Exact ID format is open.
- The pool is an object created from a root path and passed to everything that needs it. One active pool per running instance. **[Decided: D-25]**
- Pool location is configurable; syncing = pointing it at a synced folder. **[Decided: D-18]**
- Trash is a subfolder of the pool; retention only moves files there. **[Decided: D-20]**; folder layout **[Proposed]**.
- Project label: optional, used to filter and rank. **[Decided: D-26]** Storage form (subfolder vs filename) **[Open]**.

## Machine-local state

Kept outside the pool so a synced pool never carries one machine's tabs or cursors to another. **[Decided: D-15]**

- Session: open tabs, split layout, cursor positions. Saved only by the first instance. **[Decided: D-24]**
- Local history snapshots. **[Decided: D-27]**
- Instance lock (which instance is "first"). Mechanism **[Proposed]**: lock file with PID.
- Directories per OS: **[Proposed]** XDG on Linux, `~/Library/Application Support` on macOS, `%LocalAppData%` on Windows; override by flag or environment variable.

## Saving

1. **Scratches:** autosave after a short idle pause, and on quit, blur and tab switch. **[Decided: D-16]** Debounce interval is **[Proposed]**: about 500 ms to 1 s.
2. **Real files:** autosave is a setting, default on. **[Decided: D-23]**
3. **Write path:** write temp file in the same directory, flush, rename over target; on Windows retry the rename with backoff. **[Decided: D-16]**; Windows details to be verified in the Phase 0 spike.
4. **Conflict check** before every write to a file that already exists: compare the recorded modified time (and hash if needed). On mismatch: a clean buffer reloads silently; a dirty buffer is saved as a conflict copy beside the original and the user is notified. **[Decided: D-19]**
5. **File watching** to detect external changes promptly, with a polling fallback on refocus. **[Proposed]**; reliability on Windows and synced folders to be verified in Phase 0.

## Promotion (Save As)

Write and verify the new file, then remove the pool copy. The tab stays open as a file-backed buffer, keeping its in-session undo stack. If the file is deleted externally while open, keep the text and offer to re-save. **[Decided: D-21]**

## Undo and history

Undo is per session. Local history provides restore across sessions: snapshots after idle, on save and on promote, capped by count and age, with a "Restore previous version" command. **[Decided: D-27]** Snapshot format and caps **[Open]**.

## Multi-instance

Several instances can share the pool. The first restores the last layout and is the only one that saves session state; later ones start blank. **[Decided: D-24]** Instances rely on the conflict check (D-19) when two edit the same scratch.

## Search

Plain scan over pool files first; project/folder search with the same engine. **[Decided: D-17]** Optional SQLite FTS5 index later, rebuildable from the files. Go-anywhere (Ctrl+P) ranks current-project items first with an "everything" toggle. **[Decided: D-26]**; ranking details **[Proposed]**.

## Highlighting and LSP

Chroma for highlighting. **[Decided: D-12]**

The LSP client (`internal/lsp`, **[Decided: D-73]**) is written on the standard library: JSON-RPC over stdio with `Content-Length` framing, hand-written types for the messages used, UTF-8/UTF-16 position conversion, and a fake server (`lsptest`) for tests. The server manager (`internal/app`) holds a built-in table of about a dozen languages (`internal/lsp/table.go`), finds commands on `PATH` (never installs), starts one process per language and project root after the first frame, restarts crashes (3 in 5 minutes), stops idle servers after 60 s, and on quit saves first and kills what is left after 500 ms. Nothing on the UI goroutine waits for a server: edits are queued and sent in coalesced `didChange` messages, answers return through the workspace results channel. Scratches are shown to servers through machine-local mirror files (`<state>/lsp/scratch/`), so each is its own project. Diagnostics from every source (servers, spelling) are merged into one list per tab and mapped through later edits by the buffer's edit log. Hover, definition, completion and the Problems list are in `internal/ui`.

Spell checking (`internal/spell`, **[Decided: D-74]**) is a pure-Go checker over an embedded SCOWL word list; when `harper-ls` is found it runs as one more server and replaces it. The personal dictionary is a file in the config folder. Settings (`internal/config`, **[Decided: D-75]**) are a hand-edited `settings.toml`, read but never written, with named pools and per-pool overrides. Pure-Go tree-sitter is a possible later upgrade, **[Open]**.

## Text buffer

The data structure (piece table, rope, gap buffer) is **[Open]**. Any of them will do for scratch-sized files; pick whichever the agent can test best, and hide it behind a small interface so it can be swapped. Must support multiple cursors only if later wanted (not required).
