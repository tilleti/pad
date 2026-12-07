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

## Try it (Phase 3, in development)

Requires Go 1.27. From the repository root:

```sh
go run ./cmd/pad            # opens a new scratch
go run ./cmd/pad notes.txt  # also opens a file
```

| Do | Keys |
|---|---|
| New scratch / close tab | Ctrl+N / Ctrl+W |
| Go anywhere (tabs, scratches, files) | Ctrl+P |
| Every command | Ctrl+P, then type `>` (F1 where your terminal sends it) |
| Open folder or file | Ctrl+O |
| Save / Save As | Ctrl+S (Save As is in the palette). Real files autosave too (750 ms after you stop typing); "File: Toggle Autosave for Files" turns that off |
| Find / Replace | Ctrl+F / Ctrl+R |
| Switch tab | Alt+1..9 |
| Split right / focus next pane | Ctrl+] / Alt+O (Split Down, Close Pane and Focus Previous are in the palette and the ≡ View menu) |
| Menu | F10, or click ≡ (at the right of the tab bar, or the top row of a side tab list, above the divider) |
| Undo / redo | Ctrl+Z / Ctrl+Y |
| Cut / copy / paste | Ctrl+X / Ctrl+C / Ctrl+V |
| Quit | Ctrl+Q (everything is already saved) |

The mouse works too: click to place the cursor, drag or Shift+click to select, double-click a word, scroll with the wheel, click a tab to switch, middle-click a tab to close it. "View: Toggle Mouse" turns mouse capture off so your terminal's own selection works. "View: Tabs on Left" / "Tabs on Right" / "Tabs on Top" move the tab list to a side strip (kept per pool; terminals under 60 columns always use the top bar).

## Finding things

- **Ctrl+P** lists open tabs, pinned and recent scratches, and files under the search folder. Type words separated by spaces; all of them must match (`kub meet`). Start with `#label` to filter by label, `:N` to go to line N, or `>` to list commands.
- **Ctrl+O** opens the folder picker. Recent files and folders are listed first. Type to filter, Enter opens a file or enters a folder, and Backspace on an empty filter goes up. Type a path starting with `/`, `~`, `..` or `C:\` to jump there, and Tab completes it.
- **Ctrl+F** and **Ctrl+R** open the find and replace bars. Enter or Down goes to the next match, Up to the previous. Alt+C, Alt+W and Alt+R toggle case, whole word and regex. Alt+A replaces all in one undo step. Tab switches fields and Esc closes the bar.
- **Search: In Pool and Folder…** (palette only) searches every scratch and file under the search folder. Alt+S changes the scope and Enter opens the file at the match. **Search: Show Last Results** brings the list back.
- **Search: Set Folder…** sets the search folder (default: the folder PAD was launched from).
- **Scratch: Set Label…** files a scratch under a label (a subfolder of the pool). **Scratch: Toggle Pin** pins it; pinned scratches show ▪ in the tab bar.
- **Search: Replace in Results…** (or Alt+P in the search results) replaces across those files. A preview shows every changed line; untick lines or files with Space, Enter applies, Esc cancels. Files changed since the search are skipped, never overwritten.

Scratches live in `~/Library/Application Support/PAD/pool` on macOS (`$XDG_DATA_HOME/pad/pool` on Linux, `%LocalAppData%\PAD\pool` on Windows); use `--pool <dir>` or `PAD_POOL` for another pool. In VS Code's terminal, turn on `terminal.integrated.macOptionIsMeta` for the Alt keys.

## Safe with real files

- **Changed elsewhere:** if a file changes on disk while it is open and you have no unsaved edits, PAD reloads it (Ctrl+Z brings back what you had). If you do have unsaved edits, the status line shows `[changed on disk]` and PAD never writes over the file: "File: Reload from Disk" takes their version, "File: Keep Mine as Conflict Copy" saves yours beside it.
- **Local history:** PAD keeps earlier versions of every buffer on this machine (when opened, after 30 s idle, on each Ctrl+S, before a reload, restore or replace). "File: Restore Previous Version…" lists them with a preview; Enter restores one as a single undo step. "File: Revert to Opened Version" goes straight back to how the file was when you opened it. Kept: 100 versions per buffer, 30 days (the newest 10 always), 500 MiB per pool.
- **Highlighting** follows the file extension, in your terminal's own colours. "View: Toggle Syntax Highlighting" turns it off for a tab.

## Work and personal pools

Each running instance uses one pool. Pick another with the `--pool` flag or the `PAD_POOL` environment variable:

```sh
pad --pool ~/work-pool
PAD_POOL=~/work-pool pad
```

To make a work pool a one-word command, add an alias to your shell profile:

```sh
alias padw='pad --pool ~/work-pool'
```

When the pool is not the platform default, the window title shows the pool folder name (`PAD — <tab> · work-pool`) and the focused pane's status line shows `[work-pool]`. With the default pool, neither appears. Each pool keeps its own tabs, settings and local history (D-36).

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
