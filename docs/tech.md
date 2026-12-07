# Tech

## Locked

| Choice | Why |
|---|---|
| **Go** | Single static binary, easy cross-compilation to Windows/macOS/Linux, fast to build with AI agents. Learning Rust is not a goal. (D-12) |
| **tcell v3** | Pure Go, no CGO. Handles modern keyboard protocols; on Windows it uses VT mode, which requires Windows 10 1703 or newer. v3 replaced the old simulation screen with an in-memory mock terminal used for tests. (D-12) |
| **Chroma** (`github.com/alecthomas/chroma/v2`, v2.27.0) | Pure-Go syntax highlighting, enough to start (D-12). Used only for its lexers (file extension to token types); PAD maps the types to a few classes and to the terminal's 16 ANSI colours itself, so none of Chroma's styles or formatters are used. MIT, CGO-free, actively maintained. Brings in `github.com/dlclark/regexp2/v2` (MIT, pure Go, a .NET-style regex engine its lexers need). Lexing speed is about 1.3 MB/s per core, so PAD lexes in the background |
| **fsnotify** (`github.com/fsnotify/fsnotify`) | File-change signal for the store, alongside mtime/size polling. BSD-3, CGO-free, widely used. (D-44) |
| **clipperhouse/uax29** and **clipperhouse/displaywidth** | Grapheme clusters and display width for cursor movement (D-38). MIT, pure Go, already pulled in by tcell |
| **BurntSushi/toml** (`github.com/BurntSushi/toml`, v1.6.0) | Reads the hand-edited `settings.toml` (D-75, P4-1). TOML suits a file people write by hand (comments, tables per language and per pool). MIT, pure Go, CGO-free, no further dependencies, about +185 KB on the binary. PAD only reads the file, never writes it |
| **SCOWL word list** (data, no Go dependency; 2026.02.25, `github.com/en-wl/wordlist`) | The built-in spell checker's English (en_US) words (D-74, P4-16). A generator (`internal/spell/gen`, standard library only) reads SCOWL's `data/scowl-pre.txt` for sizes up to 60 in American spelling and writes `internal/spell/data/words.bin.gz` (about 90 000 words, 181 KB, embedded in the binary with `go:embed`). SCOWL's licence (MIT-like, requires its copyright notice) is kept in `internal/spell/data/LICENSE-SCOWL`. Not a Go module, no CGO |
| **golang.org/x/sys** | Windows POSIX rename, file locks, Win32 clipboard. BSD-3, Go project. (D-36, D-43, D-44) |
| **golang.org/x/term** | Raw mode in spike tools; already a tcell dependency. BSD-3, Go project |

## Possible later (not decided)

| Option | Use | Caveat |
|---|---|---|
| modernc.org/sqlite (FTS5) | Rebuildable search index | Pure Go, no CGO; adds binary size. Only if plain scan gets slow |
| Pure-Go tree-sitter | Better highlighting, structure | Young, small maintainership; verify before depending on it |

## Dependency rules

- No CGO.
- Every new dependency gets a line here: what, why, license, maintenance health.
- Prefer the standard library.

## Targets

Windows 10 1703+, macOS and Linux current releases, on common terminals (final list is an open question). Single binary per OS and architecture.
