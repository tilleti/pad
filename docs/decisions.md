# Decision log

The source of truth. Every entry here was explicitly discussed and agreed on 2026-11-15, unless marked otherwise. Anything from the original brainstorm docs that is not listed here is an *assumption* (see `assumptions-and-open-questions.md`).

## Scope

| ID | Decision | Notes |
|---|---|---|
| D-01 | PAD is a scratch pad that can also open files; scratch is first-class | Not "an editor with a scratch feature" |
| D-02 | One global scratch pool, not per-folder | |
| D-03 | Runs on Windows, macOS and Linux | He uses all three |
| D-04 | Terminal-native TUI, no GUI | GUI adds complexity and latency; VS Code covers GUI needs |
| D-05 | No extensions or marketplace | |
| D-06 | No git integration | |
| D-07 | No AI coding-agent integration | Existing tools already cover this |
| D-08 | No built-in terminal for now | Possible nice-to-have later |
| D-09 | Daily-note workflow is not needed | Obsidian covers it |
| D-10 | Wanted features: syntax highlighting, tabs, split panes, search and replace (including across the pool and a folder), LSP | |

## Project and stack

| ID | Decision | Notes |
|---|---|---|
| D-11 | Build from scratch, as a side project, with AI agents; use other tools as stopgaps meanwhile | Not forking TTT or Micro |
| D-12 | Go with tcell (v3) | Learning Rust is not a goal. Chroma for highlighting to start |
| D-13 | Name: **PAD**, expanded as **Put Anything Down** | |
| D-29 | PAD is open source under the MIT license (2026-11-22) | `LICENSE` is in the repo. Release channels are still an open question |
| D-30 | Go module path is `github.com/tilleti/pad` (2026-11-22) | Matches the GitHub remote |
| D-28 | Build order: Phase 0 spikes, then phases 1 to 5 | See `roadmap.md` |
| D-31 | Supported macOS terminals: Ghostty, the VS Code integrated terminal, and Terminal.app (2026-11-22) | Every core action must work in all three; Terminal.app (legacy keyboard protocol, no OSC 52) sets the floor. Windows and Linux terminals still open |

## Storage and safety

| ID | Decision | Notes |
|---|---|---|
| D-14 | Plain files are the source of truth: one text file per scratch in the pool folder | Any search index is a disposable, rebuildable cache |
| D-15 | Each scratch is self-describing: title from its first line, language from its file extension, random or timestamp IDs (never counters). Machine-local state (tabs, layout, cursors) lives outside the pool | Makes the pool sync-friendly |
| D-16 | Scratches always autosave: debounced, written to a temp file then atomically renamed, never blocking typing | |
| D-17 | Search starts as a plain scan of the pool; a SQLite full-text index may be added later as a rebuildable cache | Pure-Go SQLite driver keeps the binary CGO-free |
| D-18 | Pool location is configurable. Syncing across machines is opt-in: point the pool at a synced folder | Not the default |
| D-19 | Sync and concurrent-edit conflicts are handled from the start: check modified time or hash on save and on refocus; clean buffers reload silently; dirty buffers are never overwritten and get a conflict copy | |
| D-20 | Retention: keep forever by default. Opt-in auto-delete after N days; pinned scratches are exempt; expired ones go to a trash folder first | |
| D-21 | Promotion (Save As): write and verify the new file before removing the pool copy; the tab stays open as a normal file buffer with its undo history; if the file is deleted externally while open, keep the text and offer to re-save | |
| D-23 | Autosave of real files is a setting, default on, with an option to turn it off. Safety nets: a "revert to last saved" snapshot, debounced saves, and the same conflict check as D-19. Scratches always autosave regardless | |
| D-27 | The undo stack is session-only. Instead, local history: periodic machine-local snapshots of each buffer (after idle, on save, on promote), capped by count and age, with a "Restore previous version" command | |

## Interaction

| ID | Decision | Notes |
|---|---|---|
| D-22 | GUI-style, modeless keybindings with a command palette; every action reachable via the palette; no core action depends on keys that legacy terminals cannot send | Draft keymap in `keybindings.md` |
| D-32 | macOS keymap from spike 1 (2026-11-22): palette is Ctrl+P then `>` (F1 extra where it arrives); quit is Ctrl+Q plus palette; Replace is Ctrl+R; tabs are Alt+1..9 plus palette, with a one-time hint when VS Code's Option-as-Meta is off; selection keys Terminal.app cannot send are covered by palette commands and a documented profile tweak | Details in `keybindings.md` |

## Pools, instances and projects

| ID | Decision | Notes |
|---|---|---|
| D-24 | Two instances can run at once over the same pool. The first instance restores the last layout and is the only one that saves session state; extra instances start blank | |
| D-25 | One active pool per running instance, chosen at launch (flag, environment variable or config), e.g. for work versus personal. No in-app pool switching or cross-pool search for now. In code, the pool is an object, not a global | |
| D-26 | Projects are an optional label inside a pool, used to filter and rank (PAD may suggest one from the launch folder), not a separate pool. Nothing is hidden by default | How the label is stored (folder versus filename) is still to be settled |

## Conventions

- Anything in the original brainstorm docs counts as an assumption, not a decision, unless it appears in this log.
- Decisions are changed only by an explicit new decision, recorded here with the date.

## Phase 1 defaults (confirmed by the owner 2026-11-22; details in `phase-1.md`)

| ID | Decision | Was |
|---|---|---|
| D-33 | Scratch IDs are time-sortable 26-character ULID-layout IDs (Crockford base32, lowercase, standard library); filename `<id>.<ext>` | P-1 |
| D-34 | New scratches default to `.txt`; a "Set language" command renames the extension | P-2 |
| D-35 | Default pool: macOS `~/Library/Application Support/PAD/pool`, Linux `$XDG_DATA_HOME/pad/pool`, Windows `%LocalAppData%\PAD\pool`; override with `--pool` or `PAD_POOL`. Not under Documents, which macOS may sync (keeps D-18 opt-in) | P-3 |
| D-36 | Machine-local state: macOS `~/Library/Application Support/PAD/state`, Linux `$XDG_STATE_HOME/pad`, Windows `%LocalAppData%\PAD\state`; override with `PAD_STATE`; one subfolder per pool. First instance is detected with an OS file lock (flock / LockFileEx) that dies with the process | P-4, P-5 |
| D-37 | Scratch autosave 750 ms after the last edit, at least every 5 s while typing, and on quit, tab switch and focus loss; writes off the UI goroutine | P-6 |
| D-38 | Text buffer is a list of lines behind a small interface; cursor moves by grapheme cluster with display-width columns; undo grouped by pause or word | P-7 |
| D-39 | UTF-8 only; invalid UTF-8 opens read-only with a notice. Each file keeps its LF/CRLF style; new scratches use LF | P-8 |
| D-40 | Until real-file autosave (Phase 3), dirty real-file buffers get a recovery copy in local state, restored on relaunch | P-9 |
| D-41 | Session is `session.json` in the pool's state subfolder, written atomically by the first instance only. Ctrl+O and Save As use path prompts (Tab completion; Save As prefilled from the folder and first line) | P-10 to P-12 |
| D-42 | Quit saves and exits with no confirmation dialog | P-13 |
| D-43 | Clipboard: native tools first; OSC 52 write over SSH or when none exist (always attempted, `HasClipboard()` ignored); otherwise an internal clipboard with a one-time notice | P-14, spike 3 |
| D-44 | Store: Windows renames use POSIX semantics first, then `os.Rename`, retrying 2 s with backoff; PAD never holds files open; stale temp files are swept on start. External changes are detected by mtime + size (hash on mismatch) on focus and before each save, with fsnotify as a "re-check now" signal | Spike 2 |

## Dogfooding feedback, round 1 (confirmed by the owner 2026-11-23)

| ID | Decision | Notes |
|---|---|---|
| D-45 | Tabs get clearer styling (coloured tab bar, distinct active tab) and a gap between the tab bar and the first text line. Done in Phase 1 as a dogfooding fix | Vertical tabs: a possible option in Phase 5, not scheduled |
| D-46 | Soft word wrap, done before Phase 2: on by default for prose files (`.txt`, `.md`, and scratches with those extensions), off for other extensions, with a "View: Toggle Word Wrap" command per tab. PAD draws the screen, so the terminal cannot wrap for it | Up/Down move by screen row while wrapping |
| D-47 | "Scratch: Delete" palette command in Phase 1: moves the scratch to `pool/trash/` (D-20) and closes its tab. Nothing is erased. A trash view and restore stay in Phase 5 | |
| D-48 | Basic mouse support in Phase 2: click to place the cursor, click a tab, wheel scroll, drag to select. Whether to add a menu bar is decided with it, in the Phase 2 spec. Meanwhile, make the palette less crowded | Resolves open question 3 |
| D-49 | *(Superseded by D-74.)* Spell checking comes through an LSP spelling server in Phase 4 (for prose files and scratches). Simple word suggestions from open buffers may come in Phase 4 too. No autocorrect | |
| D-50 | Windows Terminal is a supported terminal on Windows | Extends D-31; other Windows and Linux terminals still open |

## Phase 1 implementation choices (confirmed by the owner 2026-11-25)

The behavior choices made while building Phase 1 (listed in `assumptions-and-open-questions.md`, sections "Buffer" to "Palette cleanup") are confirmed as written there, with the changes noted here.

| ID | Decision | Notes |
|---|---|---|
| D-51 | Buffer behavior (one cursor, trailing newline, undo grouping, word moves, line selection) as listed | Change: a file with mixed line endings is still saved with its first ending, but opening it shows a one-time status message saying so |
| D-52 | Pool behavior (extension rules, trash name clashes, conflict copies listed) as listed | Change: Save As to an existing file asks "Overwrite? (y/N)" instead of refusing; it still refuses if the destination changed after asking or is open in another tab |
| D-53 | Editor keys and status bar (word moves, smart Home, PgUp/PgDn, column and "•") as listed | |
| D-54 | Clipboard behavior (OSC 52 over SSH, native first, internal fallback) as listed | |
| D-55 | App behavior (empty scratches, autosave triggers, conflicts, recovery copies, session timing, `pad <file>`) as listed | Changes: Ctrl+S on a scratch deleted on disk asks "Save it again? (y/N)"; tab close and quit still write it back without asking (invariant 1). Prompts get full line editing (cursor movement inside the text) in Phase 2. The note about palette-only commands without a key is obsolete and dropped |
| D-56 | Palette and clipboard wiring (copy/cut whole line without a selection, category prefixes, palette closes before its command runs) as listed | |
| D-57 | "Scratch: Delete" moves a scratch to the pool trash without confirmation, as listed | Change: PAD can delete real files too, with "File: Delete…" (palette), after a "(y/N)" confirmation. The tab's text is first copied to `<state>/deleted/`, then the file is removed. Refused if the file changed on disk |
| D-58 | Word wrap defaults and behavior as listed; the per-tab toggle is not kept across restarts | |
| D-59 | Palette list: quiet commands hidden from the full list, last 5 commands first (per run) | |

## Phase 2 choices (confirmed by the owner 2026-11-25)

| ID | Decision | Notes |
|---|---|---|
| D-60 | A project label is a subfolder of the pool: `pool/<label>/<id>.<ext>`. One label per scratch | Resolves D-26's open storage question. Sync-safe: no shared index file |
| D-61 | A pinned scratch carries a marker in its filename: `<id>.pin.<ext>`, so pins sync and retention on every machine respects them (D-20) | |
| D-62 | No permanent menu row. A clickable `≡` at the right of the tab bar opens a dropdown of categories (File, Edit, Selection, View, Search, Scratch, Tabs) whose submenus list the main commands with their keys, plus "All Commands…" (the palette). Keyboard: arrows, Enter, Esc, first letter; opened also by "Menu: Open" in the palette and F10 where the terminal sends it | Resolves the menu-bar part of D-48. A permanent menu row is not ruled out later |
| D-63 | Phase 2 spec approved: proposals P2-1 to P2-12 in `phase-2.md`. Ctrl+P matches titles only (full text is "Search: In Pool and Folder"); the search folder defaults to the launch folder, changeable with "Search: Set Folder…" and remembered per pool | |
| D-64 | Ctrl+O opens a folder picker, not a path prompt. It starts in the active file's folder (else the launch folder) and lists recent files and recent folders first, then the folder's subfolders and files. Typing filters; Enter opens a file or enters a folder; Backspace on an empty filter goes up (on Windows, past the drive root to the drive list); typing a path starting with `/`, `~`, `..`, a drive letter or `\\server` jumps there, with Tab completion. Mouse-clickable. First Phase 2 work item, with full line editing in prompts | Owner feedback 2026-11-25: typing whole paths without cursor movement is painful |
| D-65 | Phase 2 acceptance criterion 1 is restated (2026-11-26): in a pool of 3 000 scratches, a scratch is reachable with Ctrl+P by up to 4 letters of a word unique to its title, or by up to 3 letters each of two remembered title words (at most 7 keystrokes), plus Enter. Measured: 93% and 96% first result (two words: 100% in the top 3); `TestAcceptanceCriterion1` guards these | A single word shared by many titles cannot be told apart in 4 letters; the original wording was not achievable |
| D-66 | Vertical tabs move from Phase 5 to Phase 3, built right after split panes (both need the editor drawn into a rectangle). Tab position is top (default), left or right, chosen with palette commands (also in the `≡` View menu) and kept per pool in machine-local state. A side tab list is about 24 cells wide, one tab per row (pin mark, title, unsaved dot), clickable, wheel-scrollable, middle-click closes; below about 60 columns it falls back to the top bar. Details go in the Phase 3 spec | Owner request after Phase 2 dogfooding, 2026-12-05. Supersedes the Phase 5 note in D-45 |
| D-67 | Timing tests check the spec targets locally and twice those limits on CI (`CI` set): go anywhere 100 ms per keystroke, search first result 400 ms, full search 4 s. The spec targets themselves are unchanged and are checked on a developer machine before each phase merges to `main` | Owner, 2026-12-05. Shared CI runners missed the 50 ms Ctrl+P limit by 2–8 ms on most `phase-2` runs since 2026-11-26 while a laptop measures ~10 ms |
| D-68 | Phase 3 spec approved (2026-12-05): proposals P3-1 to P3-13 in `phase-3.md`. Real-file autosave on by default (D-23 kept); local history caps 100 snapshots per buffer, 30 days with the newest 10 always kept, 500 MiB per pool; split panes share one global tab list; work/personal pools get a pool indicator, named pools wait for the settings-file decision | Owner answered the spec's four questions, all as proposed |
| D-69 | Syntax highlighting always lexes the whole text in one pass, so multi-line comments, strings and code blocks are always coloured right. The Phase 3 target for highlighting a 1 MiB file becomes under 1 s (was 300 ms); it runs off the UI goroutine, so typing is never slowed | Owner, 2026-12-05. Splitting large texts into parallel chunks met 300 ms on a 10-core Mac but could mis-colour constructs crossing a split. Measured ~0.65 s for 1 MiB of typical Go; very token-dense code takes about 1 s |
| D-70 | Split-pane keys: Ctrl+] = View: Split Right, Alt+O = View: Focus Next Pane. Split Down, Close Pane and Focus Previous Pane stay palette and ≡ menu only. Ctrl+\, Alt+\ and Alt+` are never bound | Owner, 2026-12-05, after the split-key check (`docs/spikes/key-input.md`): only Alt+O and Ctrl+] arrive in Ghostty, VS Code and Terminal.app. Resolves P3-9 |
| D-71 | Side tab list look: the `≡` button is the only grey block, on row 0, with a `─` divider row under it; tabs are plain text indented two cells (no grey fill), the active tab bold with a blue `▌` in its first cell and the rule open beside it; a tab shown in an unfocused pane is dim | Owner, 2026-12-07, after Phase 3 dogfooding: full-width grey rows touched each other and read as one slab, and `≡` looked like a tab |
| D-72 | Every Phase 2 and Phase 3 implementation choice recorded as "not yet confirmed" in `assumptions-and-open-questions.md` is confirmed as built, including: a dirty file changed on disk is not autosaved until Reload from Disk or Keep Mine; an unfocused pane's cursor is not shifted by edits made in another pane | Owner, 2026-12-07, before Phase 4 |
| D-73 | Phase 4 spec approved (2026-12-07): proposals P4-1 to P4-19 in `phase-4.md`. A wide built-in language server table (Go, Python, TS/JS, HTML, CSS, JSON, YAML, Bash, Markdown, C/C++, Rust, Lua, TOML; Java and C# best effort); Go and Python gate the phase. Completion pops up automatically (setting to turn it off); Tab and Enter both accept; problems are shown as underlines plus the status line, no marker column; the personal dictionary lives in the config folder, shared by all pools on a machine | Owner, 2026-12-07. Resolves open question 6. PAD finds servers on `PATH` and never installs them |
| D-74 | Spell checking is built into PAD (pure Go, embedded en_US word list); when `harper-ls` is installed, Harper is used instead (spelling and grammar). Replaces D-49's "through an LSP spelling server" | Owner, 2026-12-07: spelling should work with nothing to install |
| D-75 | Settings file: `settings.toml` in the OS config folder (`os.UserConfigDir()/pad/`), hand-edited, read but never written by PAD; global values plus `[pool.<name>]` sections that define named pools (`pad --pool <name>`) and override settings for that pool. Settings PAD toggles itself stay in `prefs.json`. TOML via BurntSushi/toml | Owner, 2026-12-07. Partly resolves open question 8 |
| D-76 | Language keys: F12 = Code: Go to Definition, Alt+K = Code: Show Hover, F8 / Shift+F8 = Problems: Next / Previous, Alt+- = Code: Go Back, Ctrl+Space = Code: Complete. Go Forward stays palette and menu only. Aliases: Alt+en dash (U+2013) counts as Alt+-, F16 as Shift+F8, NUL as Ctrl+Space. A stray Meta+c is ignored. Ctrl+Space is missing in VS Code (completion is automatic anyway). Alt+, Alt+E, Alt+D and Alt+H are never bound | Owner, 2026-12-07, after the LSP key check (`docs/spikes/key-input.md`): F12, Alt+D, Alt+K, Alt+H reach PAD in all three terminals; Alt+- and Alt+, are merged in VS Code (`–`, `≤`); Alt+E is Ctrl+E in Terminal.app; Shift+F8 is F16 in Terminal.app; Ghostty sends a stray Meta+c before F8; Ctrl+Space is missing in VS Code. Resolves P4-19 |
