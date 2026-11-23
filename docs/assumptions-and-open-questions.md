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

`docs/phase-1.md` proposes defaults P-1 to P-15 (scratch IDs, default extension, pool and state folders, instance lock, autosave timing, buffer structure, encoding, recovery copies for real files, session file, open/Save As prompts, quit behavior). They cover several items in the list above. None is decided until the owner confirms; then each becomes a D-xx entry.

## Open questions

1. **Release channels:** the license is decided (MIT, D-29). Still open: whether and where to publish binaries (GitHub releases, winget, Homebrew tap, Scoop).
2. **Which Windows and Linux terminals and Windows versions to support.** macOS is decided (D-31). tcell v3 needs Windows 10 build 1703 or newer; POSIX-semantics rename needs 1607+ (spike 2).
3. **Mouse support:** confirm scope.
4. **Theme and colors:** how many themes, light and dark.
5. **Optional `pad` CLI** (`pad new`, `pad ls`, `pad search`) over the same pool: include in Phase 0 or 1?
6. **First LSP languages.**
7. **Self-update and telemetry:** assumed none; confirm.
8. **Per-pool settings:** which settings (retention, sync, default promote folder) are per pool versus global.
