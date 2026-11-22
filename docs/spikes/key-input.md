# Spike 1: key-input results

Tool: `spikes/keyinput` (tcell v3.6.0). Date: 2026-11-22. Machine: MacBook Air, macOS. Raw logs are local and git-ignored (`keyinput-*.log`).

**Status: in progress.** Terminals tested: `rex` (TERM_PROGRAM=rex) and Terminal.app. Still to do: iTerm2, VS Code terminal. Windows and Linux terminals untested (owner has only the Mac for now).

## Terminals

| Terminal | TERM_PROGRAM | tcell keyboard protocol | Notes |
|---|---|---|---|
| rex | `rex` | 1 (enhanced) | Distinguishes keys that legacy terminals merge. Wheel scrolling arrives as Up/Down arrow events |
| Terminal.app | `Apple_Terminal` | 0 (legacy) | Classic ambiguities present |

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

## Implications for the keymap (proposed, not yet applied to `keybindings.md`)

- **Replace:** drop Ctrl+H. Use Ctrl+R (works in both terminals) plus the palette.
- **Next/previous tab:** Alt+Left/Right is unreliable in Terminal.app. Candidates to test: Alt+number, Ctrl+PgUp/PgDn, or a palette-only fallback.
- **Anything needing Ctrl+Shift, Ctrl+arrows or Ctrl+Tab:** palette-only on macOS (consistent with D-22).
- **Home/End/PgUp/PgDn/Delete:** retest before assuming they work.
- PAD must detect and work in both legacy (protocol 0) and enhanced terminals.

## Still to test

iTerm2 and VS Code terminal; Home, End, PgUp, PgDn, Delete, Insert; Ctrl+X in Terminal.app; Alt+Left/Right with Option-as-Meta on and off; Alt+number; Ctrl+PgUp/PgDn.
