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

## Results (first free-form runs; superseded where the guided runs below differ)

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

## VS Code terminal (guided run, 2026-11-22)

- **Distinct:** Ctrl+H/I/M/[; Ctrl+Shift+F/P; Home, End, PgUp, PgDn, Delete; Ctrl+PgUp/PgDn; Shift+Home/End; F2, F4, F7 to F10, F12.
- **Taken by VS Code (never arrive):** **F1** (VS Code's command palette), F3, F5, F6, **Ctrl+Q**, Ctrl+Tab, Ctrl+Shift+Tab.
- **Option key:** Alt+letter and Alt+number arrive as typed characters (å, ¡, ™) because `terminal.integrated.macOptionIsMeta` is off by default. Alt+Up/Down arrived as Ctrl+Up/Down. Alt+Left/Right are Alt+b/f as elsewhere.
- **Missing:** Ctrl+Left/Right (macOS), Insert, F11.

## Terminal.app (guided run, 2026-11-22)

- **Merged (legacy protocol):** Ctrl+H/I/M/[ become Backspace/Tab/Enter/Esc; Ctrl+Shift+Tab becomes Shift+Tab; **Shift+Up/Down arrive as plain Up/Down**.
- **Missing:** Ctrl+Shift+letter, Ctrl+Tab, Ctrl+Left/Right, Ctrl+PgUp/PgDn, **Shift+Home/End**, Insert, F11.
- **Works:** every Ctrl+letter tested, including Ctrl+Q and Ctrl+P; Alt+letter and Alt+number (Option as Meta is on); Home, End, PgUp, PgDn, Delete (the earlier "missing" in the table above was wrong); F2 to F10, F12.
- **F1 arrived as Down:** probably out of step; F1 still needs one manual check.

## Keys that work in all three D-31 terminals

Every Ctrl+letter except Ctrl+H/I/M/[ (and Ctrl+Q, which VS Code keeps); Shift+Left/Right; Home, End, PgUp, PgDn, Delete; Esc; F2, F4, F7 to F10, F12. Alt+letter and Alt+number work in all three only with Option-as-Meta enabled in VS Code and Terminal.app.

Problems this found in the draft keymap: F1 (palette) and Ctrl+Q (quit) are taken by VS Code; Shift+Up/Down and Shift+Home/End do not reach the program in Terminal.app.

## Outcome (owner decisions, D-32)

- Palette: Ctrl+P then `>`; F1 is an extra where it arrives.
- Quit: Ctrl+Q plus a palette command.
- Replace: Ctrl+R (Ctrl+H dropped).
- Tabs: Alt+1..9 plus palette; one-time hint when VS Code's Option-as-Meta is off.
- Selection: palette commands cover what Terminal.app cannot send; docs show the profile tweak.
- Ctrl+Shift, Ctrl+arrows, Ctrl+Tab: never the only binding for an action.
- PAD must work in both legacy (Terminal.app) and kitty-protocol terminals (Ghostty, VS Code).

## Still to test

Windows and Linux terminals (no machine yet). Optional: F1 in Terminal.app (one result looked out of step).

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


## Split-pane key candidates (Phase 3, 2026-12-05)

Run by the owner with `go run ./spikes/keyinput -guided -set split` (macOS, Option as Meta on where the terminal has the setting).

| Key | Ghostty (kitty) | VS Code (kitty) | Terminal.app (legacy) |
|---|---|---|---|
| Ctrl+\ | OK | OK | MISSING |
| Alt+\ | OK | MERGED (`«`) | MERGED (Ctrl+\) |
| Alt+` | OK | MERGED (plain `` ` ``) | OK |
| Alt+O | OK | OK | OK |
| Ctrl+] | OK | OK | OK |

Result: only Alt+O and Ctrl+] reach PAD in all three. Bound as Focus Next Pane and Split Right (D-70). Windows Terminal and Linux terminals not tested.

## LSP key candidates (Phase 4, 2026-12-07)

Run by the owner with `go run ./spikes/keyinput -guided -set lsp` (macOS, Option as Meta on).

| Key | Ghostty (kitty) | VS Code (kitty) | Terminal.app (legacy) |
|---|---|---|---|
| Ctrl+Space | OK | MISSING | OK |
| F12 | OK | OK | OK |
| Alt+D | OK | OK | OK |
| Alt+- | OK | MERGED (Alt+`–`) | OK |
| Alt+, | OK | MERGED (Alt+`≤`) | OK |
| Alt+K | OK | OK | OK |
| Alt+H | OK | OK | OK |
| F8 | MERGED (a stray Meta+c event, then F8) | OK | OK |
| Shift+F8 | OK | OK | MERGED (arrives as F16) |
| Alt+E | OK | OK | MERGED (Ctrl+E) |

Result (D-76): bound F12 (definition), Alt+K (hover), F8 (next problem), Shift+F8 (previous problem), Alt+- (go back) and Ctrl+Space (complete). The merged cases that are still recognisable are folded in `internal/term`: Alt+`–` (en dash, only with Alt) is Alt+-, F16 is Shift+F8, and a legacy NUL byte is Ctrl+Space. The stray Meta+c in Ghostty does nothing in PAD. Ctrl+Space is not available in VS Code, where completion is automatic anyway. Alt+, and Alt+E are never bound; Alt+D and Alt+H work everywhere but are unused. Windows Terminal and Linux terminals not tested.
