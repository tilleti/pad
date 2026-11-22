# Keybindings

**Decided (D-22):** familiar GUI-style, modeless keys plus a command palette. Every action must be reachable from the palette. No core action may depend on a combination that legacy terminals cannot send.

**The map below is a draft**, to be validated by the Phase 0 key-input spike on Windows Terminal, macOS Terminal/iTerm2 and common Linux terminals.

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
| Next / previous tab | Alt+Right / Alt+Left | Ctrl+Tab unavailable |
| Find | Ctrl+F | |
| Replace | Ctrl+H or Ctrl+R | Ctrl+H collides with Backspace on some terminals: palette is the fallback |
| Search across pool/folder | palette (key TBD) | Ctrl+Shift+F not usable |
| Undo / Redo | Ctrl+Z / Ctrl+Y | |
| Cut / Copy / Paste | Ctrl+X / Ctrl+C / Ctrl+V | Ctrl+C is not SIGINT in raw mode |
| Select all | Ctrl+A | |
| Quit | Ctrl+Q | |
| Split pane | palette (key TBD) | |
| Restore previous version | palette | |

Where a GUI shortcut cannot work, the action stays palette-only and the footer shows how to reach it. User remapping is a later question.
