# PAD — Put Anything Down

A terminal-native editor where **scratch is first-class**. Open it, type, close it. Nothing needs a name, nothing needs saving, nothing is lost. When a scratch earns it, save it as a real file.

> Status: design phase, no code yet. This doc set (2026-11-15) supersedes the original brainstorm docs. Everything marked **Decided** was explicitly agreed in the design discussion; everything carried over from the original docs is listed as an **assumption** until confirmed.

## The idea in five lines

1. One **global scratch pool**: every scratch lives in one place, whatever folder you launched from.
2. Scratches **always autosave** and come back on the next launch. No filenames, no save prompts.
3. A scratch can be **promoted to a real file** (Save As). The tab stays open, now pointing at the file.
4. PAD also **opens and edits real files**, with tabs, split panes, syntax highlighting, search and replace, and LSP.
5. **Plain files underneath**: the pool is a folder of text files, readable by any tool and safe to sync.

## Where it runs

Windows, macOS and Linux, in a terminal (TUI). Go + tcell. Single static binary, no CGO.

## Try it (Phase 1, in development)

Requires Go 1.27. From the repository root:

```sh
go run ./cmd/pad            # opens a new scratch
go run ./cmd/pad notes.txt  # also opens a file
```

| Do | Keys |
|---|---|
| New scratch / close tab | Ctrl+N / Ctrl+W |
| Switch tab | Alt+1..9, or Ctrl+P and pick a tab |
| Every command | Ctrl+P, then type `>` (F1 where your terminal sends it) |
| Open file / save | Ctrl+O / Ctrl+S (Save As is in the palette) |
| Undo / redo | Ctrl+Z / Ctrl+Y |
| Cut / copy / paste | Ctrl+X / Ctrl+C / Ctrl+V |
| Quit | Ctrl+Q (everything is already saved) |

Scratches live in `~/Library/Application Support/PAD/pool` on macOS (`$XDG_DATA_HOME/pad/pool` on Linux, `%LocalAppData%\PAD\pool` on Windows); use `--pool <dir>` or `PAD_POOL` for another pool. In VS Code's terminal, turn on `terminal.integrated.macOptionIsMeta` for the Alt keys.

## Not in scope

No extensions or marketplace, no git integration, no AI coding agents, no built-in terminal (maybe later as a nice-to-have), no daily-note workflow (Obsidian covers that).

## Docs

| File | What it covers |
|---|---|
| [AGENTS.md](AGENTS.md) | Rules for AI coding agents working on this repo |
| [docs/vision.md](docs/vision.md) | Problem, principles, who it is for |
| [docs/decisions.md](docs/decisions.md) | Decision log (the source of truth) |
| [docs/assumptions-and-open-questions.md](docs/assumptions-and-open-questions.md) | Unconfirmed ideas from the original docs, and what is still open |
| [docs/architecture.md](docs/architecture.md) | Pool, state, autosave, conflicts, promotion, history, search, LSP |
| [docs/keybindings.md](docs/keybindings.md) | Draft keymap and terminal constraints |
| [docs/roadmap.md](docs/roadmap.md) | Build phases with acceptance criteria |
| [docs/tech.md](docs/tech.md) | Stack, libraries, alternatives considered |
| [docs/competitors.md](docs/competitors.md) | Landscape research (as of November 2026) |
| [docs/naming.md](docs/naming.md) | Name decision and collision research |
| [docs/archive/](docs/archive/) | Original brainstorm material, kept for provenance only |
