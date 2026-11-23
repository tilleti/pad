# Tech

## Locked

| Choice | Why |
|---|---|
| **Go** | Single static binary, easy cross-compilation to Windows/macOS/Linux, fast to build with AI agents. Learning Rust is not a goal. (D-12) |
| **tcell v3** | Pure Go, no CGO. Handles modern keyboard protocols; on Windows it uses VT mode, which requires Windows 10 1703 or newer. v3 replaced the old simulation screen with an in-memory mock terminal used for tests. (D-12) |
| **Chroma** | Pure-Go syntax highlighting, enough to start. (D-12) |

## Possible later (not decided)

| Option | Use | Caveat |
|---|---|---|
| modernc.org/sqlite (FTS5) | Rebuildable search index | Pure Go, no CGO; adds binary size. Only if plain scan gets slow |
| Pure-Go tree-sitter | Better highlighting, structure | Young, small maintainership; verify before depending on it |
| Native clipboard tools / OSC 52 | Clipboard | Decided by Phase 0 spike |
| github.com/fsnotify/fsnotify | File-change watching | BSD-3, CGO-free. Used only by the Phase 0 atomic-save spike (`spikes/atomicsave/cmd/watchtest`) to compare against polling; not decided for production |

## Dependency rules

- No CGO.
- Every new dependency gets a line here: what, why, license, maintenance health.
- Prefer the standard library.

## Targets

Windows 10 1703+, macOS and Linux current releases, on common terminals (final list is an open question). Single binary per OS and architecture.
