# Competitors and prior art

Compiled November 2026 from research during the design discussion. Details were checked at the time but projects move fast; verify before relying on a specific claim.

## What PAD is positioned against

Persistence of unsaved buffers is now **table stakes**, not a differentiator. PAD's distinct combination: a full terminal editor + **one global scratch pool** + **plain-file, sync-friendly storage** + a scratch-first workflow with one-step promotion to a real file.

| Tool | Relevance |
|---|---|
| **fresh** (Rust, terminal editor) | Closest in spirit; has recovery files, scoped per working directory rather than one global pool. GPL-2.0 licensed |
| **TTT** (Go, MIT, early 2026) | Same stack; Lua plugins; a community "notepad" plugin. Useful layering example. Not adopted as a base |
| **Micro** | Mature Go terminal editor; backups only for crash recovery; migrating to tcell v3 |
| **Helix, Neovim** | Modal, powerful; session restore via plugins. Different interaction model |
| **Zed** | GUI; restores unsaved buffers using SQLite |
| **VS Code, Windows 11 Notepad** | The "untitled tabs survive restart" experience PAD wants in a terminal |
| **Obsidian** (CLI added in early 2026; needs the app running) | Long-term notes. Complement, not competitor; PAD promotes to files that Obsidian can read |
| **Thoth, padz, wtpad, z-scratchpad, nb, note-cli** | Scratch/note tools of various kinds; padz and wtpad have near-identical names |

Unverified: any claim in the original brainstorm docs about a specific tool's behavior (for example, that TTT restores layouts) should be treated as unconfirmed.

## Lessons taken

- Keep the editing core independent of the UI so it is testable (TTT).
- Recovery files alone are not enough; the pool should be first-class and searchable.
- Scope matters: per-working-directory scratch is a different product from one global pool (D-02).
