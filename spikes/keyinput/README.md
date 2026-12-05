# keyinput spike

Throwaway tool for Phase 0 spike 1 (see `docs/spikes/phase-0.md`).

```sh
go mod tidy
go run ./spikes/keyinput
```

Press each key combination on the on-screen checklist. Press Esc twice to quit.
A `keyinput-<timestamp>.log` file is written in the directory you ran it from
(it is git-ignored). Repeat in each terminal: Terminal.app, iTerm2, VS Code.
Note which keys show up as the wrong key, the same key, or not at all.

## Guided mode

```sh
go run ./spikes/keyinput -guided
```

Shows one key per screen ("Press: Home") and records the first key event that
arrives. If nothing arrives within 6 seconds the key is marked MISSING and it
moves on; after each capture it pauses 1.5s to swallow extra events, then
advances by itself. Esc twice quickly quits early. Takes about 10 minutes.

At the end it writes `keyinput-guided-<TERM_PROGRAM>-<timestamp>.md` (git-ignored)
with TERM, TERM_PROGRAM, the keyboard protocol and a `| Key | Result | Arrived as |`
table. Results: OK (distinct and as expected), MERGED (arrived as a different
key), MISSING (nothing arrived), NOT TESTED (quit early). Without `-guided` the
free-form tester runs as before. `go test ./spikes/keyinput` covers the
classification logic and a smoke test on tcell's in-memory terminal.

## Split-pane key candidates (Phase 3, P3-9)

```sh
go run ./spikes/keyinput -guided -set split
```

Five keys only (Ctrl+\, Alt+\, Alt+`, Alt+O, Ctrl+]), about a minute. Run it
in each supported terminal and send the `keyinput-guided-*.md` file it writes.
