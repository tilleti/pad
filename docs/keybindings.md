# Keybindings

**Decided (D-22):** familiar GUI-style, modeless keys plus a command palette. Every action must be reachable from the palette. No core action may depend on a combination that legacy terminals cannot send.

**The map below is a draft**, being validated by the Phase 0 key-input spike (`docs/spikes/key-input.md`). Rows marked *(spike 1)* were changed from the first results (rex and Terminal.app on macOS, 2026-11-22) and await owner review. Windows and Linux terminals are untested.

## Terminal constraints

In classic terminals some keys are indistinguishable:

- Ctrl+I = Tab, Ctrl+M = Enter, Ctrl+H = Backspace, Ctrl+[ = Esc
- Ctrl+Shift+letter is usually the same as Ctrl+letter
- Ctrl+Tab and Ctrl+Shift+Tab are generally not sent
- Ctrl+S / Ctrl+Q can be eaten by flow control in some setups
- macOS Terminal needs "Use Option as Meta" for Alt combinations
- Windows Terminal and some desktop environments reserve certain shortcuts

Terminals supporting the kitty keyboard protocol (CSI-u) can send more, and tcell v3 handles it, but PAD must work without it.

## Draft map

| Action | Key | Notes |
|---|---|---|
| New scratch | Ctrl+N | |
| Go anywhere (scratches, files, commands with `>`) | Ctrl+P | |
| Command palette | F1 | Also `>` inside Ctrl+P |
| Save / Save As (promote scratch) | Ctrl+S | |
| Close tab | Ctrl+W | |
| Next / previous tab | palette; key TBD *(spike 1)* | Ctrl+Tab never arrives on macOS; Alt+Left/Right arrive as Alt+b/Alt+f in Terminal.app. Candidates being tested: Alt+number, Ctrl+PgUp/PgDn |
| Find | Ctrl+F | |
| Replace | Ctrl+R *(spike 1)* | Ctrl+H dropped: it arrives as Backspace in Terminal.app (legacy protocol). Ctrl+R works in both tested terminals |
| Search across pool/folder | palette (key TBD) | Ctrl+Shift+F not usable |
| Undo / Redo | Ctrl+Z / Ctrl+Y | |
| Cut / Copy / Paste | Ctrl+X / Ctrl+C / Ctrl+V | Ctrl+C is not SIGINT in raw mode |
| Select all | Ctrl+A | |
| Quit | Ctrl+Q | |
| Split pane | palette (key TBD) | |
| Restore previous version | palette | |

## Never bind (from spike 1)

These do not reach the program on macOS in either tested terminal, or merge with other keys in legacy terminals. Actions that would want them stay palette-only:

- Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab / Ctrl+Shift+Tab, F11 (macOS reserves them)
- Ctrl+H, Ctrl+I, Ctrl+M, Ctrl+[ (same as Backspace, Tab, Enter, Esc in legacy terminals)
- Cmd+anything (terminal-dependent)

Home, End, PgUp, PgDn, Delete and Insert are expected for navigation but are still being retested.

Where a GUI shortcut cannot work, the action stays palette-only and the footer shows how to reach it. User remapping is a later question.
