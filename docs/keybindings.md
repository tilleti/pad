# Keybindings

**Decided (D-22):** familiar GUI-style, modeless keys plus a command palette. Every action must be reachable from the palette. No core action may depend on a combination that legacy terminals cannot send.

**The macOS map below is settled (D-32, 2026-11-22)** from the Phase 0 key-input spike (`docs/spikes/key-input.md`) on the D-31 terminals: Ghostty, VS Code and Terminal.app. Windows and Linux terminals are untested and may add constraints.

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
| Command palette | Ctrl+P, then type `>` | F1 also works where it arrives (not in VS Code, which keeps F1) |
| Save / Save As (promote scratch) | Ctrl+S | |
| Close tab | Ctrl+W | |
| Go to tab N / next / previous | Alt+1..9; next/previous via palette *(spike 1)* | Alt+number works in rex and Ghostty (Terminal.app needs Option as Meta). Ctrl+Tab and Ctrl+PgUp/PgDn are taken by macOS or the terminal; Alt+Left/Right arrive as Alt+b/f |
| Find | Ctrl+F | |
| Replace | Ctrl+R *(spike 1)* | Ctrl+H dropped: it arrives as Backspace in Terminal.app (legacy protocol). Ctrl+R works in both tested terminals |
| Search across pool/folder | palette (key TBD) | Ctrl+Shift+F not usable |
| Undo / Redo | Ctrl+Z / Ctrl+Y | |
| Cut / Copy / Paste | Ctrl+X / Ctrl+C / Ctrl+V | Ctrl+C is not SIGINT in raw mode |
| Select all | Ctrl+A | |
| Quit | Ctrl+Q, or "Quit" in the palette | VS Code keeps Ctrl+Q. Closing the terminal is also safe: text is already saved |
| Split pane | palette (key TBD) | |
| Restore previous version | palette | |

| Select up/down, to line start/end | Shift+arrows, Shift+Home/End | Terminal.app does not send Shift+Up/Down or Shift+Home/End: palette commands (select line, select to start/end, expand selection) always work; see setup tips |

## Terminal setup tips (shown in docs; PAD hints at runtime where it can detect the problem)

- **VS Code:** turn on `terminal.integrated.macOptionIsMeta` so Alt+letter and Alt+1..9 reach PAD. If PAD receives Option characters such as `¡` or `™` with no Alt, it shows a one-time hint naming this setting.
- **Terminal.app:** Settings > Profiles > Keyboard: tick "Use Option as Meta key"; optionally add key mappings for Shift+Up/Down and Shift+Home/End so they send the xterm sequences.

## Never bind (from spike 1)

These do not reach the program on macOS in either tested terminal, or merge with other keys in legacy terminals. Actions that would want them stay palette-only:

- Ctrl+arrows (macOS desktop switching), Ctrl+Tab / Ctrl+Shift+Tab and Ctrl+PgUp/PgDn (terminal tab shortcuts), F11 (macOS Show Desktop), Insert (absent on Mac keyboards)
- Ctrl+Shift+letter as the only binding (works in Ghostty, not in Terminal.app or rex)
- Ctrl+H, Ctrl+I, Ctrl+M, Ctrl+[ (same as Backspace, Tab, Enter, Esc in legacy terminals)
- Cmd+anything (terminal-dependent)
- F1, F3, F5, F6, Ctrl+Q as the only binding (VS Code keeps them)

Home, End, PgUp, PgDn and Delete work in Ghostty; Terminal.app still to retest.

Where a GUI shortcut cannot work, the action stays palette-only and the footer shows how to reach it. User remapping is a later question.
