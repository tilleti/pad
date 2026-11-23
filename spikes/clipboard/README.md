# Spike 3: clipboard tester (throwaway)

Compares tcell's OSC 52 clipboard (`SetClipboard` / `GetClipboard`) with native OS tools
(macOS pbcopy/pbpaste; Linux wl-copy/wl-paste or xclip/xsel; Windows Win32 via `golang.org/x/sys/windows`).

## Run

    go run ./spikes/clipboard            # optional: -limit 0 to lift tcell's 64 KiB inbound limit

Menu: `1` OSC 52 copy, `2` OSC 52 read (3 s timeout), `3` native copy, `4` native read,
`5` size test (1 KB / 10 KB / 100 KB / 1 MB), `6` fallback detection, `q` quit.
Writes `clipboard-<ts>.log` and, on quit, `clipboard-<TERM_PROGRAM>-<ts>.md` (both gitignored).
Native backend unit test: `go test ./spikes/clipboard/native/` (macOS/Windows; saves and restores your clipboard).

## Manual checklist (per terminal; paste the generated .md into docs/spikes/clipboard.md)

For each environment: press `1`, then paste in another app (does it arrive, including the accents/CJK/emoji?).
Copy something elsewhere, press `2` (does it show your text or "no response"?). Press `3`/`4`.
Press `5`, paste after each size, confirm the tail reads `<END-n>`. Press `6`. Quit with `q`.

- [ ] Terminal.app (Apple_Terminal; tcell skips startup queries here, so HasClipboard is likely false)
- [ ] iTerm2: enable Settings > General > Selection > "Applications in terminal may access clipboard" (read may also need a prompt approval)
- [ ] VS Code integrated terminal
- [ ] Inside tmux with `set -g set-clipboard on` (also try `allow-passthrough on`); test inside iTerm2 and Terminal.app
- [ ] Over SSH (to a Linux box with no native tool): OSC 52 is the only path; then repeat inside tmux on the remote
- [ ] Optional: Windows Terminal, Linux terminals (kitty, gnome-terminal, alacritty, wezterm)
