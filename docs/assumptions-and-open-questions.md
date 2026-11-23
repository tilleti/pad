# Assumptions and open questions

## Assumptions carried over from the original brainstorm docs (NOT decided)

These came from the first AI-generated doc set. Treat them as ideas to confirm, not requirements.

| Assumption | Status |
|---|---|
| Startup time under roughly 100 ms | Plausible target; unconfirmed |
| "Single binary, zero or minimal configuration" | Single static binary is consistent with the stack; "zero config" unconfirmed |
| MVP / V2 / V3 phasing (V2: terminal, explorer, LSP; V3: AI, clipboard, command-output buffers) | Superseded by `roadmap.md`; the terminal and AI items are out of scope |
| AI buffers, clipboard-history buffers, command-output buffers | Not adopted |
| "Everything is a buffer" (files, scratch, shell output, AI chats, todos, meeting notes) | Only scratch and file buffers are in scope |
| Workspaces as a first-class concept | Not adopted; layout restore only (D-24) |
| File explorer sidebar | Unconfirmed; Ctrl+P go-anywhere may be enough |
| Restore everything, including search history | Layout, tabs and cursor positions plausible; search history unconfirmed |
| A minimal set of built-in themes | Unconfirmed |
| Vim keybindings as an optional extra | Unconfirmed; modal editing is out of scope for now |
| Mouse support | Assumed; unconfirmed |
| "A weekend MVP" | Rejected: the agreed scope is larger |
| Daily notes | Explicitly not needed (D-09) |
| Success metric: launching PAD instead of Notepad, a browser tab or a temp file | Proposed in `vision.md`; unconfirmed |

## Design details proposed but not yet confirmed

- ID format for scratches (random or timestamp-based, for example a ULID)
- Default pool and state directories per OS (stdlib has no "data dir" helper; follow XDG on Linux, Application Support on macOS, LocalAppData on Windows)
- How a project label is stored: subfolder of the pool, or a tag in the filename
- Caps for local history (count, age, size per buffer)
- Whether and when to add the SQLite full-text index
- Which languages get LSP first
- Clipboard approach (native tools versus the terminal's clipboard escape sequence)
- How the "first instance" is detected (lock file with PID in the state directory is the likely approach)

## Phase 1 proposals (2026-11-22)

Confirmed as D-32 to D-44 in `decisions.md`. This settles, from the list above: scratch ID format, pool and state folders, first-instance detection, clipboard approach. Still open from that list: project label storage, local history caps, SQLite index timing, first LSP languages.

## Buffer behavior chosen in Phase 1 PR "internal/buffer" (2026-11-22, not yet confirmed)

Implementation choices inside D-38/D-39 that the owner may want to change:

1. One cursor per buffer; movement functions return a new cursor and the UI applies it. Moving the cursor ends the current undo group.
2. A trailing newline is shown as a final empty line ("a\n" has 2 lines), and a file without one stays without one.
3. Files with **mixed** line endings are saved with the ending of their first line break (all lines normalized). Pure LF or pure CRLF files round-trip byte for byte.
4. Typed or pasted text: CRLF and lone CR become line breaks; invalid UTF-8 in pasted text becomes U+FFFD.
5. Undo groups: typing runs end at a space or newline ("hello world" undoes in two steps); a pause over 1 s also ends a group; pastes and multi-character deletes are one step each; undoing back to the saved state makes the buffer clean again.
6. Up on the first line goes to the start of the document; Down on the last line goes to the end.
7. Word movement: Ctrl/Alt+Right lands at the end of a word, Left at its start, skipping spaces first and wrapping across lines.
8. Left/Right with a selection collapses to the selection's edge.
9. "Select line" includes the line break, except on the last line.

## Pool behavior chosen in Phase 1 PR "internal/pool" (2026-11-22, not yet confirmed)

1. Scratch extensions: one dot, then letters, digits, `_`, `-` or `+`, at most 16 characters (`.tar.gz` is rejected).
2. Deleting a scratch moves it to `pool/trash/`; a name clash there becomes `<id>.dup2<ext>`, never an overwrite.
3. Save As refuses (writes nothing) if the destination already exists, rather than leaving a conflict copy in the user's folder.
4. Conflict copies in the pool are listed alongside scratches, flagged as conflicts.

## Editor behavior chosen in Phase 1 PR "editor view" (2026-11-22, not yet confirmed)

1. Ctrl+Left/Right move by word where the terminal sends them; Alt+b / Alt+f (what macOS terminals send for Alt+Left/Right) also move by word. Alt+Up/Down are left free for later.
2. Home is "smart" (first non-space, then column 1); Ctrl+Home / Ctrl+End go to the start / end of the document.
3. PgUp/PgDn move the cursor by one screen minus one line.
4. The status bar shows the 1-based display column, and a "•" only when there are unsaved changes.
5. Pasted text is inserted as typed text: line breaks normalized, tabs kept, one undo step.

## Clipboard behavior chosen in Phase 1 PR "clipboard backend" (2026-11-22, not yet confirmed)

1. Over SSH, native tools are skipped (they would reach the remote machine's clipboard); PAD uses OSC 52 for copy and its internal copy for paste. Paste from your local terminal (Cmd+V) still works.
2. When a native tool works, PAD does not also send OSC 52.
3. If reading the system clipboard fails, paste falls back to the last text copied inside PAD.
4. OSC 52 read (asking the terminal for its clipboard) is not used yet.

## Open questions

1. **Release channels:** the license is decided (MIT, D-29). Still open: whether and where to publish binaries (GitHub releases, winget, Homebrew tap, Scoop).
2. **Which Windows and Linux terminals and Windows versions to support.** macOS is decided (D-31). tcell v3 needs Windows 10 build 1703 or newer; POSIX-semantics rename needs 1607+ (spike 2).
3. **Mouse support:** confirm scope.
4. **Theme and colors:** how many themes, light and dark.
5. **Optional `pad` CLI** (`pad new`, `pad ls`, `pad search`) over the same pool: include in Phase 0 or 1?
6. **First LSP languages.**
7. **Self-update and telemetry:** assumed none; confirm.
8. **Per-pool settings:** which settings (retention, sync, default promote folder) are per pool versus global.
