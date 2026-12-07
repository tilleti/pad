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
| Go anywhere (tabs, pinned and recent scratches, files under the search folder, commands with `>`) | Ctrl+P | Words separated by spaces must all match. `#label` filters by label, `:N` goes to line N |
| Command palette | Ctrl+P, then type `>` | F1 also works where it arrives (not in VS Code, which keeps F1) |
| Save / Save As (promote scratch) | Ctrl+S | |
| Close tab | Ctrl+W | |
| Go to tab N / next / previous | Alt+1..9; next/previous via palette *(spike 1)* | Alt+number works in rex and Ghostty (Terminal.app needs Option as Meta). Ctrl+Tab and Ctrl+PgUp/PgDn are taken by macOS or the terminal; Alt+Left/Right arrive as Alt+b/f |
| Open folder or file | Ctrl+O | Folder picker: recent items first, type to filter, Enter opens or enters, Backspace on empty filter goes up, Tab completes a typed path |
| Menu | F10 | Also click ≡ (at the right of the tab bar, or the top row of a side tab list, above the divider), or "Menu: Open" in the palette |
| Find | Ctrl+F | Find bar: Enter/Down next, Up previous, Alt+C case, Alt+W whole word, Alt+R regex, Tab switches fields, Esc closes. Palette "Search: Find…" and related commands are the fallback |
| Replace | Ctrl+R *(spike 1)* | Same bar as Find, plus Alt+A replace all (one undo step). Ctrl+H dropped: it arrives as Backspace in Terminal.app (legacy protocol). Ctrl+R works in both tested terminals |
| Search across pool/folder | palette only, "Search: In Pool and Folder…" (no key) | Results overlay: Alt+S changes scope, Enter opens at the match. Ctrl+Shift+F not usable |
| Undo / Redo | Ctrl+Z / Ctrl+Y | |
| Cut / Copy / Paste | Ctrl+X / Ctrl+C / Ctrl+V | Ctrl+C is not SIGINT in raw mode |
| Select all | Ctrl+A | |
| Quit | Ctrl+Q, or "Quit" in the palette | VS Code keeps Ctrl+Q. Closing the terminal is also safe: text is already saved |
| Split right / focus next pane | Ctrl+] / Alt+O (D-70) | Alt+O needs Option as Meta on macOS terminals (see setup tips). Split Down, Close Pane and Focus Previous Pane are palette and ≡ View menu only. A click focuses a pane |
| Go to definition / go back | F12 / Alt+- (D-76) | Go Back also accepts Alt+`–`, which is what VS Code sends for Alt+-. Go Forward is palette and ≡ Language menu only |
| Hover | Alt+K (D-76) | Any other key closes the box; Up/Down/PgUp/PgDn scroll it |
| Complete | Ctrl+Space (D-76) | Completion also pops up by itself. Not available in VS Code (it keeps Ctrl+Space); legacy terminals send it as NUL, which PAD accepts. macOS may use it to switch input sources: then use the palette |
| Next / previous problem | F8 / Shift+F8 (D-76) | Terminal.app sends Shift+F8 as F16, which PAD treats as Shift+F8. Ghostty sends a stray Meta+c before F8, which PAD ignores |
| Tab position | palette and `≡` View menu (no key): View: Tabs on Top, View: Tabs on Left, View: Tabs on Right | Kept per pool; below 60 columns the top bar is used |
| Restore previous version, revert to opened version | palette and `≡` File menu (no key) | "File: Restore Previous Version…", "File: Revert to Opened Version" |

| Select up/down, to line start/end | Shift+arrows, Shift+Home/End | Terminal.app does not send Shift+Up/Down or Shift+Home/End: palette commands (select line, select to start/end, expand selection) always work; see setup tips |

## Mouse

Mouse is optional; every mouse action has a key or palette command.

- Click places the cursor, Shift+click extends the selection, drag selects, double-click selects a word.
- Wheel scrolls. Click a tab to switch to it, middle-click a tab to close it. Click ≡ (at the right of the tab bar, or the top row of a side tab list, above the divider) to open the menu. With tabs on the left or right, the wheel over the list scrolls it without changing the tab.
- "View: Toggle Mouse" turns mouse capture off so the terminal's own selection and copy work. Turn it on again the same way.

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
- Ctrl+\ (missing in Terminal.app), Alt+\ (arrives as `«` in VS Code and as Ctrl+\ in Terminal.app), Alt+` (arrives as a plain backtick in VS Code): split-key check, 2026-12-05
- Alt+, (arrives as `≤` in VS Code), Alt+E (arrives as Ctrl+E in Terminal.app): LSP key check, 2026-12-07. Alt+D and Alt+H work in all three but are not used. Ctrl+Space is missing in VS Code, so nothing may depend on it

Home, End, PgUp, PgDn and Delete work in Ghostty; Terminal.app still to retest.

Where a GUI shortcut cannot work, the action stays palette-only and the footer shows how to reach it. User remapping is a later question.
