# Spike 1: key-input results

Tool: `spikes/keyinput` (tcell v3.6.0). Date: 2026-11-22. Machine: MacBook Air, macOS. Raw logs are local and git-ignored (`keyinput-*.log`).

**Status: results complete for the D-31 terminals (Ghostty, VS Code, Terminal.app); keymap choices await the owner.** Also tested: `rex`. Still to do: iTerm2, VS Code terminal. Windows and Linux terminals untested (owner has only the Mac for now).

## Terminals

| Terminal | TERM_PROGRAM | tcell keyboard protocol | Notes |
|---|---|---|---|
| rex | `rex` | 1 (enhanced) | Distinguishes keys that legacy terminals merge. Wheel scrolling arrives as Up/Down arrow events |
| Terminal.app | `Apple_Terminal` | 0 (legacy) | Classic ambiguities present |
| Ghostty | `ghostty` | 1 (kitty) | Guided run; full table below |
| VS Code 1.147 | `vscode` | 1 (kitty) | Guided run; VS Code keeps some keys for itself |
| Terminal.app 488.9 | `Apple_Terminal` | 0 (legacy) | Guided run (Option as Meta on) |

## Results

Legend: OK = delivered as a distinct key; MERGED = arrives as a different key; MISSING = not delivered (or not seen in the log); n/t = not tested.

| Key | rex | Terminal.app | Notes |
|---|---|---|---|
| Ctrl+N, P, S, W, F, Z, Y, X, C, V, A, Q | OK (N,P,S,Z,Y,V,A tested) | OK (all but X, tested) | Ctrl+S and Ctrl+Q are not eaten by flow control in either |
| Ctrl+R | OK | OK | |
| Ctrl+H | OK (distinct) | MERGED with Backspace | Do not use Ctrl+H for Replace |
| Ctrl+I | OK (distinct) | MERGED with Tab | |
| Ctrl+M | OK (distinct) | MERGED with Enter | |
| Ctrl+[ | OK (distinct) | MERGED with Esc | |
| Shift+Tab | n/t | OK (reported as Backtab) | |
| Alt+Up, Alt+Down | OK | OK | |
| Alt+Left, Alt+Right | n/t | MISSING (arrive as Alt+b / Alt+f) | Likely the terminal's word-jump mapping; needs confirmation with the Option-as-Meta setting |
| Alt+letter | OK | OK | |
| Shift+arrows | OK | OK (Left, Right tested) | |
| Ctrl+arrows | MISSING | MISSING | macOS reserves them (Mission Control / Spaces); not usable on macOS |
| Ctrl+Shift+letter | MISSING | MISSING | Not delivered on macOS in either terminal |
| Ctrl+Tab, Ctrl+Shift+Tab | n/t | MISSING | |
| F1 to F10 | OK | OK | |
| F11 | n/t | MISSING | macOS reserves it |
| F12 | n/t | OK | |
| Home, End, PgUp, PgDn, Delete, Insert | n/t | MISSING (not seen) | Terminal.app uses these for scrollback by default; test with Fn+arrow and Shift variants |
| Cmd+C | delivered as Meta+c | n/t | Cmd combos are terminal-dependent; do not rely on them |
| Bracketed paste | OK (paste event, then characters) | OK (paste event) | |
| Resize | OK | OK | |

## Ghostty (guided run, 2026-11-22)

Kitty protocol, so the legacy ambiguities disappear:

- **Distinct:** Ctrl+H, I, M, [ (no merge with Backspace/Tab/Enter/Esc); **Ctrl+Shift+F and Ctrl+Shift+P arrive** (unlike Terminal.app and rex); Alt+Up/Down; Alt+letter; **Alt+1 and Alt+2**; Shift+arrows; Home, End, PgUp, PgDn, Delete; F2 to F10, F12.
- **Missing:** Ctrl+Left/Right (macOS uses them to switch desktops, confirmed by the owner); Ctrl+Tab and Ctrl+Shift+Tab, Ctrl+PgUp/PgDn (likely Ghostty's own tab shortcuts); Insert (no such key on a Mac keyboard).
- **Merged:** Alt+Left/Right arrive as Alt+b / Alt+f, same as Terminal.app (macOS word-jump mapping).
- **Unclear, retest:** Shift+Home arrived as Shift+End and Shift+End as Shift+Right, which looks like the prompts and presses got out of step; F1 and F11 recorded a Cmd+C (`Meta+c`) first, with F1 arriving just after. F11 is reserved by macOS (Show Desktop).

 (proposed, not yet applied to `keybindings.md`)

- **Replace:** drop Ctrl+H. Use Ctrl+R (works in both terminals) plus the palette.
- **Next/previous tab:** Alt+Left/Right merge in Terminal.app and Ghostty; Ctrl+Tab and Ctrl+PgUp/PgDn are taken by Ghostty. **Alt+1..9 (go to tab N) works in rex and Ghostty**; Terminal.app needs "Use Option as Meta". Proposal: Alt+number plus palette.
- **Anything needing Ctrl+Shift, Ctrl+arrows or Ctrl+Tab:** palette-only as the default (D-22). Ctrl+Shift works in Ghostty, so it can be an extra binding, never the only one.
- **Home/End/PgUp/PgDn/Delete:** retest before assuming they work.
- PAD must detect and work in both legacy (protocol 0) and enhanced terminals.

## Still to test

iTerm2 and VS Code terminal; Home, End, PgUp, PgDn, Delete, Insert; Ctrl+X in Terminal.app; Alt+Left/Right with Option-as-Meta on and off; Alt+number; Ctrl+PgUp/PgDn.

## Appendix: Ghostty guided table

- TERM: `xterm-ghostty`
- TERM_PROGRAM: `ghostty`
- Keyboard protocol: 1 (kitty)

| Key | Result | Arrived as |
|---|---|---|
| Ctrl+N | OK | Ctrl+N (key=78 str="" mods=2) |
| Ctrl+P | OK | Ctrl+P (key=80 str="" mods=2) |
| Ctrl+S | OK | Ctrl+S (key=83 str="" mods=2) |
| Ctrl+W | OK | Ctrl+W (key=87 str="" mods=2) |
| Ctrl+F | OK | Ctrl+F (key=70 str="" mods=2) |
| Ctrl+Z | OK | Ctrl+Z (key=90 str="" mods=2) |
| Ctrl+Y | OK | Ctrl+Y (key=89 str="" mods=2) |
| Ctrl+X | OK | Ctrl+X (key=88 str="" mods=2) |
| Ctrl+C | OK | Ctrl+C (key=67 str="" mods=2) |
| Ctrl+V | OK | Ctrl+V (key=86 str="" mods=2) |
| Ctrl+A | OK | Ctrl+A (key=65 str="" mods=2) |
| Ctrl+Q | OK | Ctrl+Q (key=81 str="" mods=2) |
| Ctrl+R | OK | Ctrl+R (key=82 str="" mods=2) |
| Ctrl+H | OK | Ctrl+H (key=72 str="" mods=2) |
| Ctrl+I | OK | Ctrl+I (key=73 str="" mods=2) |
| Ctrl+M | OK | Ctrl+M (key=77 str="" mods=2) |
| Ctrl+[ | OK | Ctrl+Rune[[] (key=256 str="[" mods=2) |
| Shift+Tab | OK | Backtab (key=278 str="" mods=0) |
| Ctrl+Shift+F | OK | Shift+Ctrl+Rune[f] (key=256 str="f" mods=3) |
| Ctrl+Shift+P | OK | Shift+Ctrl+Rune[p] (key=256 str="p" mods=3) |
| Ctrl+Tab | MISSING | - |
| Ctrl+Shift+Tab | MISSING | - |
| Alt+Left | MERGED | Alt+Rune[b] (key=256 str="b" mods=4) |
| Alt+Right | MERGED | Alt+Rune[f] (key=256 str="f" mods=4) |
| Alt+Up | OK | Alt+Up (key=257 str="" mods=4) |
| Alt+Down | OK | Alt+Down (key=258 str="" mods=4) |
| Alt+a | OK | Alt+Rune[a] (key=256 str="a" mods=4) |
| Alt+1 | OK | Alt+Rune[1] (key=256 str="1" mods=4) |
| Alt+2 | OK | Alt+Rune[2] (key=256 str="2" mods=4) |
| Shift+Left | OK | Shift+Left (key=260 str="" mods=1) |
| Shift+Right | OK | Shift+Right (key=259 str="" mods=1) |
| Shift+Up | OK | Shift+Up (key=257 str="" mods=1) |
| Shift+Down | OK | Shift+Down (key=258 str="" mods=1) |
| Ctrl+Left | MISSING | - |
| Ctrl+Right | MISSING | - |
| Home | OK | Home (key=268 str="" mods=0) |
| End | OK | End (key=269 str="" mods=0) |
| PgUp | OK | PgUp (key=266 str="" mods=0) |
| PgDn | OK | PgDn (key=267 str="" mods=0) |
| Delete | OK | Delete (key=271 str="" mods=0) |
| Insert | MISSING | - |
| Ctrl+PgUp | MISSING | - |
| Ctrl+PgDn | MISSING | - |
| Shift+Home | MERGED | Shift+End (key=269 str="" mods=1) |
| Shift+End | MERGED | Shift+Right (key=259 str="" mods=1) |
| F1 | MERGED | Meta+Rune[c] (key=256 str="c" mods=8); +1 extra: F1 |
| F2 | OK | F2 (key=280 str="" mods=0) |
| F3 | OK | F3 (key=281 str="" mods=0) |
| F4 | OK | F4 (key=282 str="" mods=0) |
| F5 | OK | F5 (key=283 str="" mods=0); +1 extra: Meta+Rune[c] |
| F6 | OK | F6 (key=284 str="" mods=0) |
| F7 | OK | F7 (key=285 str="" mods=0) |
| F8 | OK | F8 (key=286 str="" mods=0) |
| F9 | OK | F9 (key=287 str="" mods=0) |
| F10 | OK | F10 (key=288 str="" mods=0) |
| F11 | MERGED | Meta+Rune[c] (key=256 str="c" mods=8) |
| F12 | OK | F12 (key=290 str="" mods=0) |

## Appendix: VS Code guided table

- TERM: `xterm-256color`
- TERM_PROGRAM: `vscode`
- Keyboard protocol: 1 (kitty)

| Key | Result | Arrived as |
|---|---|---|
| Ctrl+N | OK | Ctrl+N (key=78 str="" mods=2) |
| Ctrl+P | OK | Ctrl+P (key=80 str="" mods=2) |
| Ctrl+S | OK | Ctrl+S (key=83 str="" mods=2) |
| Ctrl+W | OK | Ctrl+W (key=87 str="" mods=2) |
| Ctrl+F | OK | Ctrl+F (key=70 str="" mods=2) |
| Ctrl+Z | OK | Ctrl+Z (key=90 str="" mods=2) |
| Ctrl+Y | OK | Ctrl+Y (key=89 str="" mods=2) |
| Ctrl+X | OK | Ctrl+X (key=88 str="" mods=2) |
| Ctrl+C | OK | Ctrl+C (key=67 str="" mods=2) |
| Ctrl+V | OK | Ctrl+V (key=86 str="" mods=2) |
| Ctrl+A | OK | Ctrl+A (key=65 str="" mods=2) |
| Ctrl+Q | MISSING | - |
| Ctrl+R | OK | Ctrl+R (key=82 str="" mods=2) |
| Ctrl+H | OK | Ctrl+H (key=72 str="" mods=2) |
| Ctrl+I | OK | Ctrl+I (key=73 str="" mods=2) |
| Ctrl+M | OK | Ctrl+M (key=77 str="" mods=2) |
| Ctrl+[ | OK | Ctrl+Rune[[] (key=256 str="[" mods=2) |
| Shift+Tab | OK | Backtab (key=278 str="" mods=0) |
| Ctrl+Shift+F | OK | Shift+Ctrl+Rune[f] (key=256 str="f" mods=3) |
| Ctrl+Shift+P | OK | Shift+Ctrl+Rune[p] (key=256 str="p" mods=3) |
| Ctrl+Tab | MISSING | - |
| Ctrl+Shift+Tab | MISSING | - |
| Alt+Left | MERGED | Alt+Rune[b] (key=256 str="b" mods=4) |
| Alt+Right | MERGED | Alt+Rune[f] (key=256 str="f" mods=4) |
| Alt+Up | MERGED | Ctrl+Up (key=257 str="" mods=2) |
| Alt+Down | MERGED | Ctrl+Down (key=258 str="" mods=2) |
| Alt+a | MERGED | Rune[å] (key=256 str="å" mods=0) |
| Alt+1 | MERGED | Rune[¡] (key=256 str="¡" mods=0) |
| Alt+2 | MERGED | Rune[™] (key=256 str="™" mods=0) |
| Shift+Left | OK | Shift+Left (key=260 str="" mods=1) |
| Shift+Right | OK | Shift+Right (key=259 str="" mods=1) |
| Shift+Up | OK | Shift+Up (key=257 str="" mods=1) |
| Shift+Down | OK | Shift+Down (key=258 str="" mods=1) |
| Ctrl+Left | MISSING | - |
| Ctrl+Right | MISSING | - |
| Home | OK | Home (key=268 str="" mods=0) |
| End | OK | End (key=269 str="" mods=0) |
| PgUp | OK | PgUp (key=266 str="" mods=0) |
| PgDn | OK | PgDn (key=267 str="" mods=0) |
| Delete | OK | Delete (key=271 str="" mods=0) |
| Insert | MISSING | - |
| Ctrl+PgUp | OK | Ctrl+PgUp (key=266 str="" mods=2) |
| Ctrl+PgDn | OK | Ctrl+PgDn (key=267 str="" mods=2) |
| Shift+Home | OK | Shift+Home (key=268 str="" mods=1) |
| Shift+End | OK | Shift+End (key=269 str="" mods=1) |
| F1 | MISSING | - |
| F2 | OK | F2 (key=280 str="" mods=0) |
| F3 | MISSING | - |
| F4 | OK | F4 (key=282 str="" mods=0) |
| F5 | MISSING | - |
| F6 | MISSING | - |
| F7 | OK | F7 (key=285 str="" mods=0) |
| F8 | OK | F8 (key=286 str="" mods=0) |
| F9 | OK | F9 (key=287 str="" mods=0) |
| F10 | OK | F10 (key=288 str="" mods=0) |
| F11 | MISSING | - |
| F12 | OK | F12 (key=290 str="" mods=0) |

## Appendix: Terminal.app guided table

- TERM: `xterm-256color`
- TERM_PROGRAM: `Apple_Terminal`
- Keyboard protocol: 0 (legacy)

| Key | Result | Arrived as |
|---|---|---|
| Ctrl+N | OK | Ctrl+N (key=78 str="" mods=2) |
| Ctrl+P | OK | Ctrl+P (key=80 str="" mods=2) |
| Ctrl+S | OK | Ctrl+S (key=83 str="" mods=2) |
| Ctrl+W | OK | Ctrl+W (key=87 str="" mods=2) |
| Ctrl+F | OK | Ctrl+F (key=70 str="" mods=2) |
| Ctrl+Z | OK | Ctrl+Z (key=90 str="" mods=2) |
| Ctrl+Y | OK | Ctrl+Y (key=89 str="" mods=2) |
| Ctrl+X | OK | Ctrl+X (key=88 str="" mods=2) |
| Ctrl+C | OK | Ctrl+C (key=67 str="" mods=2) |
| Ctrl+V | OK | Ctrl+V (key=86 str="" mods=2) |
| Ctrl+A | OK | Ctrl+A (key=65 str="" mods=2) |
| Ctrl+Q | OK | Ctrl+Q (key=81 str="" mods=2) |
| Ctrl+R | OK | Ctrl+R (key=82 str="" mods=2) |
| Ctrl+H | MERGED | Backspace (key=8 str="" mods=0) |
| Ctrl+I | MERGED | Tab (key=9 str="" mods=0) |
| Ctrl+M | MERGED | Enter (key=13 str="" mods=0) |
| Ctrl+[ | MERGED | Esc (key=27 str="" mods=0) |
| Shift+Tab | OK | Backtab (key=278 str="" mods=0) |
| Ctrl+Shift+F | MISSING | - |
| Ctrl+Shift+P | MISSING | - |
| Ctrl+Tab | MISSING | - |
| Ctrl+Shift+Tab | MERGED | Backtab (key=278 str="" mods=0) |
| Alt+Left | MERGED | Alt+Rune[b] (key=256 str="b" mods=4) |
| Alt+Right | MERGED | Alt+Rune[f] (key=256 str="f" mods=4) |
| Alt+Up | OK | Alt+Up (key=257 str="" mods=4) |
| Alt+Down | OK | Alt+Down (key=258 str="" mods=4) |
| Alt+a | OK | Alt+Rune[a] (key=256 str="a" mods=4) |
| Alt+1 | OK | Alt+Rune[1] (key=256 str="1" mods=4) |
| Alt+2 | OK | Alt+Rune[2] (key=256 str="2" mods=4) |
| Shift+Left | OK | Shift+Left (key=260 str="" mods=1) |
| Shift+Right | OK | Shift+Right (key=259 str="" mods=1) |
| Shift+Up | MERGED | Up (key=257 str="" mods=0) |
| Shift+Down | MERGED | Down (key=258 str="" mods=0) |
| Ctrl+Left | MISSING | - |
| Ctrl+Right | MISSING | - |
| Home | OK | Home (key=268 str="" mods=0) |
| End | OK | End (key=269 str="" mods=0) |
| PgUp | OK | PgUp (key=266 str="" mods=0) |
| PgDn | OK | PgDn (key=267 str="" mods=0) |
| Delete | OK | Delete (key=271 str="" mods=0) |
| Insert | MISSING | - |
| Ctrl+PgUp | MISSING | - |
| Ctrl+PgDn | MISSING | - |
| Shift+Home | MISSING | - |
| Shift+End | MISSING | - |
| F1 | MERGED | Down (key=258 str="" mods=0) |
| F2 | OK | F2 (key=280 str="" mods=0) |
| F3 | OK | F3 (key=281 str="" mods=0) |
| F4 | OK | F4 (key=282 str="" mods=0) |
| F5 | OK | F5 (key=283 str="" mods=0) |
| F6 | OK | F6 (key=284 str="" mods=0) |
| F7 | OK | F7 (key=285 str="" mods=0) |
| F8 | OK | F8 (key=286 str="" mods=0) |
| F9 | OK | F9 (key=287 str="" mods=0) |
| F10 | OK | F10 (key=288 str="" mods=0) |
| F11 | MISSING | - |
| F12 | OK | F12 (key=290 str="" mods=0) |
