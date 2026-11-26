# Phase 2 spec: find anything

Status: **approved 2026-11-25** (D-60 to D-63). Roadmap reference: `docs/roadmap.md` (Phase 2). `docs/decisions.md` is authoritative.

## Goal

Any scratch in a pool of a few thousand is a few keystrokes away, any text in the open buffer, the pool or a chosen folder can be found and replaced safely, and the mouse works for the basics.

## Scope

1. **Go anywhere (Ctrl+P)** lists open tabs, every scratch in the pool, and files under the search folder; `>` switches to commands (as today); `:N` jumps to line N.
2. **Find and replace in a buffer:** Ctrl+F opens a find bar, Ctrl+R opens it with a replace field.
3. **Search across the pool and a folder** with a results list; open a hit at its line.
4. **Replace across files** with a preview of every change before anything is written.
5. **Project labels** (D-26): set, clear, filter by, rank by.
6. **Pinning:** pin a scratch so it ranks first (and, in Phase 5, is exempt from retention, D-20).
7. **Basic mouse** (D-48): click to place the cursor, click a tab, wheel scroll, drag to select; click a palette or results row.
8. **`≡` menu** (D-62): a dropdown of command categories, opened by click, F10 or the palette.
9. **Prompts with full line editing** (D-55): Left/Right, Home/End, word moves, Delete inside the text, for Open, Save As, Set Language and the new find and search prompts.
10. **Ctrl+O folder picker** (D-64) replaces the Open path prompt.

## Out of scope for Phase 2

SQLite/FTS5 index (only if the plain scan misses the performance targets below); syntax highlighting, splits, local history, real-file autosave (Phase 3); LSP (Phase 4); retention, trash view, themes (Phase 5); multiple cursors; regex replace with capture groups beyond `$1`-style references (see P2-4); .gitignore parsing beyond P2-5.

## Proposals

| # | Topic | Proposal | Why |
|---|---|---|---|
| P2-1 | Go-anywhere sources and order | One list, fuzzy-matched on title (scratches: first line; files: path relative to the search folder). Order when the query is empty: open tabs, pinned scratches, then scratches by last modified, then files. With a query: match score first, then the same buckets as tie-breakers, current project label ahead of others. Scratches show title, label and age (`2h`, `3d`); files show the relative path. Conflict copies show a marker | Recency is what you remember about a scratch; pins and labels refine it without hiding anything (D-26) |
| P2-2 | Content matching in go-anywhere | Go-anywhere matches titles only. Full-text lives in "Search: In Pool and Folder" (P2-3) so Ctrl+P stays instant | Reading thousands of files on each keystroke would make Ctrl+P slow |
| P2-3 | Search across files | Palette command "Search: In Pool and Folder" (no key: Ctrl+Shift+F is not sendable, D-32). A prompt for the query, then a results overlay grouped by file: one row per matching line, with the match highlighted. Enter opens the file or scratch at that line; Esc closes; the last search reopens with "Search: Show Last Results". Scope toggles in the overlay: pool, folder, both (default both). Search runs off the UI goroutine and streams results | Same engine for pool and folder (D-17); never blocks typing |
| P2-4 | Find options | Case-insensitive by default, smart case (an uppercase letter in the query makes it case-sensitive); toggles for case, whole word and regex (Go `regexp`, RE2 syntax, so no catastrophic backtracking). Regex replace supports `$1` / `${name}` (Go's `Expand`). Toggle keys in the find bar: Alt+C, Alt+W, Alt+R, plus palette commands | VS Code habits; RE2 is safe on untrusted text |
| P2-5 | Search folder | The folder PAD was launched from, changeable with "Search: Set Folder…" (path prompt with completion, same as Open). Remembered per pool in local state. Skipped: hidden files and folders (dot-prefixed), `node_modules`, `vendor`, `target`, `dist`, `build`, files over 1 MiB, and binary files (a NUL byte in the first 8 KiB). Limits: 20 000 files listed for go-anywhere, 2 000 result lines per search, with a "results truncated" notice | Simple, predictable, no .gitignore parser yet |
| P2-6 | Replace across files | From the search results: "Replace in Results…" asks for the replacement, then shows a preview (each changed line before and after, with a per-file and per-line checkbox, all ticked). Enter applies, Esc cancels. Apply: open tabs are edited in their buffer (one undo step per tab, then saved by the normal rules); scratches are written through the pool; closed real files are written through the store with the conflict check (invariant 3). A file that changed since the search is skipped and listed, never overwritten. A summary shows files changed, skipped and failed | Roadmap acceptance: preview before applying; never lose text |
| P2-7 | Project labels (**D-60**) | A label is a **subfolder of the pool**: `pool/<label>/<id>.<ext>`. Unlabelled scratches stay in the root. One label per scratch; names are lowercase letters, digits, `-` and `_`, at most 32 characters; `trash` is reserved. Commands: "Scratch: Set Label…" (prompt with completion from existing labels, empty input clears), "Go Anywhere: Filter by Label" (`#label ` prefix in Ctrl+P). The current label is guessed from the launch folder's name when a label of that name exists, and can be changed with "Project: Set Current Label…" (per pool, local state). Moving a scratch between labels is a rename inside the pool, done like Set Language (save first, conflict-checked) | Plain files stay self-describing (D-14, D-15); visible in a file manager; syncs without a shared index file that two machines could fight over |
| P2-8 | Menu (**D-62**) | No permanent menu row. A clickable `≡` at the right end of the tab bar opens a dropdown: File, Edit, Selection, View, Search, Scratch, Tabs, then "All Commands…". Hovering or arrowing onto a category opens its submenu: the main commands of that category (not the quiet ones, D-59) with their key hints. Keyboard: Up/Down/Left/Right, Enter, Esc, first letter of a category. Also opened by "Menu: Open" in the palette and by F10 where it arrives. Clicking outside closes it. Menu contents come from the command registry (category = title prefix) plus a curated order, so new commands appear without menu code | Discoverable for mouse users, teaches the keys, costs no screen row |
| P2-9 | Pinning (**D-61**) | A pinned scratch's filename carries a marker: `<id>.pin.<ext>` (inside its label folder if any). "Scratch: Pin" / "Scratch: Unpin" commands; pinned scratches show a `▪` in go-anywhere and in the tab bar. Stored in the pool (not local state) so retention on any machine sees it | Pin must sync, because retention (Phase 5) must respect it on every machine |
| P2-10 | Mouse | On by default; "View: Toggle Mouse" turns it off for the session (and the choice is kept per pool in local state) so the terminal's own text selection works. Left click places the cursor (clears selection); Shift+click extends; drag selects with auto-scroll at the edges; double-click selects a word; wheel scrolls 3 lines without moving the cursor; click a tab to switch, middle-click a tab to close; click a palette or results row to choose it. No right-click menu | D-48; the toggle covers terminals where mouse capture is unwelcome |
| P2-11 | Find bar UI | One line above the status bar: `Find: [query]  3 of 17  Aa W .*`. Enter / Down: next match; Up: previous (Shift+Enter is not reliably sent). All matches highlighted, current one distinct. Esc closes and leaves the cursor on the match. With a replace field: Tab moves between fields; Enter in the replace field replaces the current match and moves on; "Replace All" is Alt+A and a palette command, one undo step. Opening Ctrl+F with a selection on one line pre-fills it | Fits the existing one-line prompt pattern |
| P2-12 | Pool listing cache | The UI keeps an in-memory list of scratches (path, title, label, pin, mtime), refreshed from fsnotify events and on focus; titles are read once per file change. The folder file list is built off the UI goroutine on first use and refreshed on focus | Keeps Ctrl+P instant at thousands of scratches |

## Performance targets (checked by a benchmark test in CI)

- Pool of 5 000 scratches (10 KiB each): go-anywhere opens and the first query renders in under 50 ms after the cache is warm; the cold cache builds in under 2 s on CI runners.
- "Search: In Pool and Folder" over those 5 000 scratches returns its first results in under 200 ms and finishes in under 2 s.

## Testing

- Unit tests in `internal/search`: fuzzy ranking, buckets and tie-breaks, find (plain, case, whole word, regex, multi-line buffers, grapheme-safe matches), folder walk filters, replace planning, and replace apply against changed files (skipped, not overwritten).
- Pool tests: labels and pins as renames (conflict-checked, never overwriting), listing across label folders, `trash` reserved.
- Scripted UI tests on the mock terminal: Ctrl+P to a scratch by a few letters out of 3 000; find/replace in a buffer with undo; search results to opening a hit; replace-across-files preview, untick a line, apply; mouse click, drag, wheel, tab click, `≡` button.
- Crash test extended: kill during a replace-across-files apply; relaunch; every touched file is either its old or new complete version.
- CI on Windows, macOS and Ubuntu, as in Phase 1.

## Acceptance criteria

1. In a pool of 3 000 scratches, a scratch is reachable with Ctrl+P plus up to 4 letters of a word unique to its title, or up to 3 letters each of two remembered title words, plus Enter; pinned and recent ones with 0 to 2. (Restated by D-65; was: "any word, at most 4 characters".)
2. Find and replace in a buffer works with case, whole word and regex options; Replace All is one undo step.
3. Search across pool and folder finds every match in the test fixtures, skips the excluded folders and binary files, and never blocks typing.
4. Replace across files shows a preview before writing; nothing is written on cancel; a file changed after the search is skipped, not overwritten (invariant 3); an interrupted apply leaves only complete files (invariant 2).
5. Labels and pins are stored in the pool as plain folders and filenames and survive a restart; go-anywhere ranks pinned and current-label scratches first.
6. Mouse: click, drag-select, wheel, tab click and the `≡` menu (mouse and keyboard) work in the mock-terminal tests; mouse can be turned off.
7. Every new action is in the palette (invariant 6). Performance targets met in CI.
8. Owner dogfoods for about a week.

## Work breakdown (one small PR each, into branch `phase-2`)

| # | PR | Depends on | Agent |
|---|---|---|---|
| 1 | `internal/search`: find engine (plain, case, whole word, regex) over a buffer; replace planning | spec | Sonnet |
| 2 | Pool: labels (subfolders), pins (filename marker), listing across folders | spec | Sonnet |
| 3 | `internal/term` + UI: mouse events, click/drag/wheel/tab click, toggle | spec | Sonnet |
| 3b | `≡` menu: dropdown and submenus, keyboard and mouse, F10, "Menu: Open" | 3 | Sonnet |
| 3c | Prompt line editing (cursor inside the text, word moves, Delete) | spec | Haiku |
| 3d | Ctrl+O folder picker (D-64) | 3c | Sonnet |
| 4 | Find bar and replace in a buffer (Ctrl+F, Ctrl+R) | 1 | Sonnet |
| 5 | Pool listing cache and go-anywhere sources, ranking, `#label`, `:N` | 2 | Sonnet |
| 6 | Folder walk, search across pool and folder, results overlay | 1, 5 | Sonnet |
| 7 | Replace across files: preview and apply; crash test extension | 6 | Sonnet (Opus reviews closely) |
| 8 | Label and pin commands, current label, ranking | 2, 5 | Sonnet |
| 9 | Benchmarks, docs (README, keybindings, STATUS), D-xx entries | all | Haiku |

PRs 1, 2, 3 and 3c run in parallel first; then 3b, 3d, 4 and 5; then 6 and 8; then 7.
