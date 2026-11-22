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
