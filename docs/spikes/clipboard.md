# Spike 3: clipboard

Tool: `spikes/clipboard` (see its README for the manual checklist). Date: 2026-11-22. **Status: research and tools done; Terminal.app, the Claude desktop terminal panel and the VS Code terminal tested; iTerm2, tmux and SSH not tested (not installed / no host).**

`spikes/clipboard/cmd/osc52probe` runs with no key presses: it writes 16 B to 1 MB via OSC 52, checks the result with `pbpaste`, then sends an OSC 52 read query and waits 2 s for a reply.

## What tcell v3.6.0 provides

Read from tcell's source (`tscreen.go`, `input.go`, `paste.go`):

- `SetClipboard` / `GetClipboard` use the terminal's clipboard escape sequence (**OSC 52**) only, on every OS, including Windows (there is no Win32 clipboard code in tcell).
- `SetClipboard` always sends the sequence, base64-encoded, with no size limit on tcell's side. The terminal may ignore it.
- `GetClipboard` asks the terminal; the reply arrives later as an `*tcell.EventClipboard` on the event queue. A reply that fails to decode is dropped silently. It is disabled for the `st` terminal.
- Replies larger than **64 KiB are discarded** by default (`OptControlStringLimit`; 0 = unlimited).
- `HasClipboard()` is true only if the terminal advertises clipboard support in its startup reply. Many terminals support OSC 52 without saying so, and tcell skips the startup query for Terminal.app, so **`HasClipboard()` cannot be trusted**.
- Nothing special for tmux: the sequence reaches the real terminal only with `set -g set-clipboard on`.

## Native tools

The spike has a `native` package: `pbcopy`/`pbpaste` on macOS; `wl-copy`/`wl-paste`, then `xclip`, then `xsel` on Linux; the Win32 clipboard via `golang.org/x/sys` on Windows (no CGO; compiles, never run).

| Check | Result |
|---|---|
| macOS native round-trip (ASCII, multiline, accents, CJK, emoji) | Pass (unit test; restores the user's clipboard afterwards) |
| Windows native | Compiles; untested |
| Linux native | Compiles; untested (a container has no clipboard) |

## Terminal matrix (`osc52probe`, or `go run ./spikes/clipboard` by hand)

| Terminal | OSC 52 write | OSC 52 read | Max size written | Notes |
|---|---|---|---|---|
| Terminal.app (488.9) | **No** (clipboard unchanged, all sizes) | **No** (no reply) | n/a | Ignores OSC 52 entirely: PAD needs the native tool here |
| Claude desktop terminal panel (`claude-desktop`) | **No** | **No** | n/a | Same as Terminal.app |
| iTerm2 | not installed | | | Needs "Applications in terminal may access clipboard" |
| VS Code terminal (1.147.0, `vscode`) | **Yes**, exact, all sizes | **Yes**, exact, all sizes | 1 MB tested (no limit hit) | Run by the owner; note tcell drops read replies over 64 KiB unless `OptControlStringLimit` is raised |
| tmux (inside one of the above) | not installed | | | `set -g set-clipboard on` |
| Over SSH | no host available | | | |
| Windows Terminal, Linux | untested | | | |

## Preliminary recommendation

- **Locally:** native tools first (reliable read and write, no size limits or permission settings).
- **Over SSH, or when no native tool exists:** OSC 52 write, always attempted regardless of `HasClipboard()`. Paste usually comes in as a bracketed paste from the terminal anyway.
- **OSC 52 read:** best effort only.
- **Neither works:** internal clipboard, with a one-time notice.

Terminal.app ignoring OSC 52 confirms that native tools must be the local default on macOS. VS Code's full support (write and read, 1 MB) means OSC 52 is a solid path over SSH in terminals that implement it. Remaining cells refine the SSH story only.
