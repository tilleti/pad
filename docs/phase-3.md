# Phase 3 spec: real files, comfortably

Status: **draft, awaiting owner approval** (2026-12-05). Roadmap reference: `docs/roadmap.md` (Phase 3). `docs/decisions.md` is authoritative; where this spec and a decision disagree, the decision wins.

## Goal

Editing a real file is as safe as editing a scratch: it autosaves, it is never silently overwritten by us or overwrites someone else's change, and any earlier version can be brought back. Code is easier to read (highlighting), and more than one file can be on screen at once (split panes, vertical tabs).

## Already in place (from Phases 1 and 2)

- Conflict check at save time and conflict copies for scratches and files (D-19, D-55 items 3 and 4).
- Recovery copies for dirty real files (D-40).
- `--pool` flag and `PAD_POOL` (D-25); one state subfolder per pool (D-36).
- First-instance lock; only the first instance restores and writes the session (D-24, D-41).
- fsnotify, used for the pool listing (D-44).

## Scope

1. **Watch open files** (completes D-19): a clean buffer reloads silently when its file changes on disk; a dirty one is marked and never overwritten.
2. **Autosave for real files** (D-23): a setting, default on, with the same timing and conflict check as scratches.
3. **Local history** (D-27): machine-local snapshots of each buffer, and "File: Restore Previous Version…".
4. **Syntax highlighting** with Chroma (D-12), for files and scratches, by extension.
5. **Split panes**: show two or more buffers side by side or stacked.
6. **Vertical tabs** (D-66): tabs on top, left or right.
7. **Pool indicator** for work/personal pools (D-25): show which pool an instance uses when it is not the default.
8. **Two instances on one pool** (D-24): defined behaviour when both have the same scratch or file open, with tests.

## Out of scope for Phase 3

A diff or merge view for conflicts; drag-to-resize panes and the side tab list; themes and a light/dark choice (Phase 5; Phase 3 uses the terminal's own 16 colours); tree-sitter; LSP and spell checking (Phase 4); per-file autosave overrides; named pools in a config file; a file explorer sidebar; retention and the trash view (Phase 5).

## Proposals

| # | Topic | Proposal | Why |
|---|---|---|---|
| P3-1 | Watching open files | Each open file and scratch is checked by mtime + size (then a content hash when those differ) on fsnotify events for its folder, on terminal focus gain, and before every save (fsnotify is a hint to re-check, never the answer: spike 2). **Clean buffer, file changed:** reload silently, keeping the cursor line (clamped) and scroll; the reload is one undo step, so Ctrl+Z brings back the old text; a local-history snapshot of the old text is taken first. **Dirty buffer, file changed:** status shows `[changed on disk]`; nothing is written over the file. The next save (manual or autosave) writes our text as a conflict copy, as today (invariant 3). Two commands: "File: Reload from Disk" (our unsaved text goes to local history first, so nothing is lost) and "File: Keep Mine as Conflict Copy" (saves now). **File deleted:** as today, `[deleted on disk]`, Ctrl+S re-creates it after "(y/N)" (D-55) | D-19 asked for this from the start; Phase 1 only checked at save time |
| P3-2 | Autosave for real files (D-23) | On by default. Same timing as scratches (D-37): 750 ms after the last edit, at least every 5 s while typing, and on tab switch, focus loss, close and quit; atomic write (invariant 2) with the conflict check (invariant 3). "File: Toggle Autosave for Files" turns it off or on for this pool on this machine (local state, like the mouse toggle); when off, Phase 1 behaviour returns (Ctrl+S, recovery copies). Not autosaved: read-only buffers, files over 10 MiB, and a buffer in `[changed on disk]` state. The tab's unsaved dot shows only between an edit and its autosave | D-23; one rule for scratches and files is easier to trust |
| P3-3 | Local history storage (D-27) | `<state>/history/<key>/`, where key is the scratch ID or `sha256(absolute path)[:16]` (as recovery copies). One file per snapshot, named `<unix-nanoseconds>-<4 random chars>.snap`, holding the text; `meta.json` in the folder holds the path or ID for display. Identical consecutive texts are not stored twice (hash compare). Both instances may write here: unique names, no shared index file, so no locking is needed | Machine-local (invariant 5); plain files; safe for two instances |
| P3-4 | When snapshots are taken | When a buffer is first opened in a session (the version on disk), after 30 s idle following edits (at most one per 2 min while editing), on every manual save, on promote (Save As), before a reload from disk, before "Restore Previous Version" replaces the text, and before replace-across-files edits that buffer | Covers every moment text could be replaced; idle snapshots bound the loss to about 2 minutes of typing |
| P3-5 | Local history caps | Per buffer: keep the 100 newest snapshots; drop snapshots older than 30 days, but always keep the newest 10. Per pool: if history exceeds 500 MiB, delete the oldest snapshots across all buffers until under 400 MiB. Pruning runs at startup and once an hour, off the UI goroutine. On promote, the scratch's history folder is renamed to the file's key | Resolves the open "caps for local history" question; cheap on disk |
| P3-6 | Restore Previous Version | "File: Restore Previous Version…" (palette and `≡` File menu) opens a list for the active buffer, newest first: age (`5m`, `2h`, `3d`), what caused it (opened, idle, saved, before reload, ...), size, and lines added/removed against the current text. Typing filters by age text. Moving the selection shows the version's first differing lines in a preview area under the list. Enter replaces the buffer's text with that version as **one undo step** (so Ctrl+Z undoes the restore) and then autosaves by the normal rules. Esc closes. Also "File: Revert to Opened Version" restores the "opened" snapshot directly | D-23's "revert to last saved" net becomes a special case of local history |
| P3-7 | Syntax highlighting | Chroma lexer chosen by file extension (scratches: their extension; Set Language changes it), falling back to no highlighting. Token types map to the terminal's 16 ANSI colours (so it follows the terminal's light or dark scheme until themes in Phase 5): keywords, strings, comments, numbers, types/builtins, punctuation dim. Tokenizing runs off the UI goroutine after edits (debounced 30 ms) on the whole buffer; drawing uses the last result for lines before the first edited line and plain text after it until the new result arrives, so typing never waits. Not highlighted: files over 2 MiB and lines over 4 000 bytes. "View: Toggle Syntax Highlighting" per tab | Chroma is already chosen (D-12); ANSI colours avoid shipping a theme before Phase 5 |
| P3-8 | Split panes | A pane shows one buffer; panes form a tree of left/right and top/bottom splits with equal sizes. Tabs stay one global list: choosing a tab shows it in the focused pane. The same buffer can be in two panes, each with its own cursor and scroll, sharing text and undo. Each pane has its own status line; the focused pane's is highlighted. Commands: "View: Split Right", "View: Split Down" (the new pane shows the same buffer), "View: Close Pane" (the buffer stays open as a tab), "View: Focus Next Pane", "View: Focus Previous Pane". Mouse: click a pane to focus it. A split is refused when a pane would be under 20 columns or 5 rows. The first instance saves and restores the layout (D-24) | Simplest model that covers "two files side by side"; no per-pane tab lists to manage |
| P3-9 | Split keys | Candidates, to be checked with the spike 1 key tester on Ghostty, VS Code and Terminal.app (and Windows Terminal) before binding: Ctrl+\ for Split Right (VS Code habit; arrives as a control byte in legacy terminals), Alt+\` or Alt+O for Focus Next Pane. Until confirmed, palette only (invariant 6) | F6 is taken by VS Code (spike 1) |
| P3-10 | Vertical tabs (D-66) | Three commands: "View: Tabs on Top" (default), "View: Tabs on Left", "View: Tabs on Right"; also in the `≡` View menu. The choice is kept per pool in local state. A side list is 24 cells wide with a one-cell rule against the text: one tab per row (pin mark, title cut with `…`, unsaved dot), active tab highlighted, tabs shown in an unfocused pane marked dimly. It scrolls to keep the active tab visible; the wheel scrolls it; click switches, middle-click closes. The `≡` button moves to the side list's first row, so no top row is used. Below 60 columns the top bar is used whatever the setting | D-66; saves vertical space and fits long tab lists |
| P3-11 | Editor in a rectangle | Refactor first: the editor, find bar and overlays draw into a rectangle (x, y, w, h) instead of assuming column 0 and the full width; mouse hits map through it. Splits and the side tab list are both built on this | Both P3-8 and P3-10 need it; doing it once avoids rework |
| P3-12 | Pool indicator (D-25) | When the pool is not the platform default (chosen with `--pool` or `PAD_POOL`), the terminal title is `PAD — <active title> · <pool folder name>` and the status line shows `[<pool folder name>]`; otherwise the title is `PAD — <active title>`. README gains a short "work and personal pools" recipe using a shell alias (`alias padw='pad --pool ~/work-pool'`). Named pools in a config file wait until settings files are decided (open question 8) | `--pool` already works; what was missing is seeing which pool you are in |
| P3-13 | Two instances (D-24) | Each instance watches its open buffers (P3-1), so: the same scratch or file open in both, edited in one: the other reloads silently if clean. Edited in both: the second to save writes a conflict copy and says so (invariant 3); nothing is lost. Session and layout: first instance only (as today). Local history: both write (P3-3). The autosave toggle and tab position are read at startup, so a change in one instance applies to the other at its next start | Makes the existing rule observable and tested |

## Performance targets (D-67: these limits locally, twice them on CI)

- Typing in a 10 000-line Go file with highlighting on: key to drawn frame under 16 ms.
- Highlighting a 1 MiB file finishes in under 300 ms, off the UI goroutine.
- A clean buffer reloads within 500 ms of an external change on local disk.
- Opening "Restore Previous Version" with 100 snapshots of a 100 KiB file lists in under 100 ms (diff counts may fill in after).

## Testing

- Unit tests: history store (snapshot names, dedupe, caps and pruning, promote rename, two writers), watcher logic (clean reload, dirty mark, delete), autosave for files (timing via the fake clock, toggle, size limit), highlighting (lexer choice, token-to-colour map, stale-result drawing), pane tree (split, close, focus, min sizes, layout save and restore).
- Mock-terminal UI tests: external change reloads a clean tab; dirty tab shows `[changed on disk]` and Ctrl+S makes a conflict copy; Restore Previous Version picks a version and Ctrl+Z undoes it; split right, type in one pane, see it in the other; tabs on left and right, clicks and wheel; narrow terminal falls back to the top bar.
- Two-instance test: two Workspaces on one pool in one test process, exercising P3-13.
- Crash test extended: kill during real-file autosave; the file is either its old or new complete version, and relaunch shows the newest text (file or recovery or history).
- CI on Windows, macOS and Ubuntu.

## Acceptance criteria

1. Edit a real file with autosave on, then change it externally: if our buffer was clean it reloads; if dirty, neither version is lost (ours in a conflict copy or local history, theirs on disk). Same with autosave off.
2. Any buffer can be brought back to a version from earlier in the session or a previous session with "Restore Previous Version", as one undoable step.
3. Highlighting works for at least Go, Python, JavaScript/TypeScript, JSON, YAML, Markdown, shell and C, in files and scratches, and never delays typing (targets above).
4. Two or more panes can show different buffers or the same buffer; the layout comes back after restart.
5. Tabs can be on top, left or right, by palette, `≡` menu and mouse; the choice persists.
6. Two instances on one pool behave per D-24 and P3-13 in tests.
7. Every new action is in the palette (invariant 6); performance targets met.
8. Owner dogfoods for about a week.

## Work breakdown (one small PR each, into branch `phase-3`)

| # | PR | Depends on | Agent |
|---|---|---|---|
| 1 | `internal/store` + app: watch open buffers, clean reload, dirty mark, Reload / Keep Mine commands | spec | Sonnet |
| 2 | Local history store: snapshots, triggers, caps, pruning, promote rename | spec | Sonnet |
| 3 | Real-file autosave and toggle; crash test extension | 1 | Sonnet (Opus reviews closely) |
| 4 | Restore Previous Version overlay; Revert to Opened Version | 2 | Sonnet |
| 5 | `internal/syntax`: Chroma lexers, ANSI colour map, async tokenizing; editor drawing | spec | Sonnet |
| 6 | Editor in a rectangle (P3-11): editor, find bar, overlays, mouse mapping | spec | Sonnet |
| 7 | Split panes: tree, commands, focus, session layout | 6 | Sonnet |
| 8 | Vertical tabs: left/right list, commands, `≡` placement, fallback | 6, 7 | Sonnet |
| 9 | Pool indicator; two-instance tests | 1 | Haiku |
| 10 | Key check for split keys (spike 1 tool), keybindings, README, STATUS, D-xx entries | all | Haiku |

PRs 1, 2, 5 and 6 run in parallel first; then 3, 4 and 7; then 8 and 9; then 10.

## Questions for the owner before approval

1. Autosave for real files **on by default** (D-23 says so): still what you want, now that it will write to files other tools may also be watching (build watchers, git)?
2. History caps (P3-5: 100 per buffer, 30 days, 500 MiB per pool): fine?
3. Split model (P3-8): one global tab list, panes just show tabs. The alternative is VS Code-style groups, each with its own tab row; more familiar, much more work. OK with the simpler one?
4. Pool indicator (P3-12) instead of named pools in a config file: enough for now?
