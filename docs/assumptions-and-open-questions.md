# Assumptions and open questions

## Assumptions carried over from the original brainstorm docs (NOT decided)

These came from the first AI-generated doc set. Treat them as ideas to confirm, not requirements.

| Assumption | Status |
|---|---|
| Startup time under roughly 100 ms | Plausible target; unconfirmed |
| "Single binary, zero or minimal configuration" | Single static binary is consistent with the stack; "zero config" unconfirmed |
| MVP / V2 / V3 phasing (V2: terminal, explorer, LSP; V3: AI, clipboard, command-output buffers) | Superseded by `roadmap.md`; the terminal and AI items are out of scope |
| AI buffers, clipboard-history buffers, command-output buffers | Not adopted |
| "Everything is a buffer" (files, scratch, shell output, AI chats, todos, meeting notes) | Only scratch and file buffers are in scope |
| Workspaces as a first-class concept | Not adopted; layout restore only (D-24) |
| File explorer sidebar | Unconfirmed; Ctrl+P go-anywhere may be enough |
| Restore everything, including search history | Layout, tabs and cursor positions plausible; search history unconfirmed |
| A minimal set of built-in themes | Unconfirmed |
| Vim keybindings as an optional extra | Unconfirmed; modal editing is out of scope for now |
| Mouse support | Decided: basic mouse in Phase 2 (D-48) |
| "A weekend MVP" | Rejected: the agreed scope is larger |
| Daily notes | Explicitly not needed (D-09) |
| Success metric: launching PAD instead of Notepad, a browser tab or a temp file | Proposed in `vision.md`; unconfirmed |

## Design details proposed but not yet confirmed

- ID format for scratches (random or timestamp-based, for example a ULID)
- Default pool and state directories per OS (stdlib has no "data dir" helper; follow XDG on Linux, Application Support on macOS, LocalAppData on Windows)
- ~~How a project label is stored~~: decided, a subfolder of the pool (D-60)
- Caps for local history (count, age, size per buffer)
- Whether and when to add the SQLite full-text index
- ~~Which languages get LSP first~~: decided, a wide server table with Go and Python as the Phase 4 gate (D-73)
- Clipboard approach (native tools versus the terminal's clipboard escape sequence)
- How the "first instance" is detected (lock file with PID in the state directory is the likely approach)

## Phase 1 proposals (2026-11-22)

Confirmed as D-32 to D-44 in `decisions.md`. This settles, from the list above: scratch ID format, pool and state folders, first-instance detection, clipboard approach. Still open from that list: project label storage, local history caps, SQLite index timing, first LSP languages.

## Buffer behavior chosen in Phase 1 PR "internal/buffer" (confirmed 2026-11-25 as D-51)

Implementation choices inside D-38/D-39 that the owner may want to change:

1. One cursor per buffer; movement functions return a new cursor and the UI applies it. Moving the cursor ends the current undo group.
2. A trailing newline is shown as a final empty line ("a\n" has 2 lines), and a file without one stays without one.
3. Files with **mixed** line endings are saved with the ending of their first line break (all lines normalized), and opening one shows a one-time status message saying so (D-51). Pure LF or pure CRLF files round-trip byte for byte.
4. Typed or pasted text: CRLF and lone CR become line breaks; invalid UTF-8 in pasted text becomes U+FFFD.
5. Undo groups: typing runs end at a space or newline ("hello world" undoes in two steps); a pause over 1 s also ends a group; pastes and multi-character deletes are one step each; undoing back to the saved state makes the buffer clean again.
6. Up on the first line goes to the start of the document; Down on the last line goes to the end.
7. Word movement: Ctrl/Alt+Right lands at the end of a word, Left at its start, skipping spaces first and wrapping across lines.
8. Left/Right with a selection collapses to the selection's edge.
9. "Select line" includes the line break, except on the last line.

## Pool behavior chosen in Phase 1 PR "internal/pool" (confirmed 2026-11-25 as D-52; item 3 changed)

1. Scratch extensions: one dot, then letters, digits, `_`, `-` or `+`, at most 16 characters (`.tar.gz` is rejected).
2. Deleting a scratch moves it to `pool/trash/`; a name clash there becomes `<id>.dup2<ext>`, never an overwrite.
3. ~~Save As refuses if the destination already exists.~~ Changed (D-52): Save As asks "Overwrite? (y/N)"; it refuses if the destination changed after asking or is open in another tab.
4. Conflict copies in the pool are listed alongside scratches, flagged as conflicts.

## Editor behavior chosen in Phase 1 PR "editor view" (confirmed 2026-11-25 as D-53)

1. Ctrl+Left/Right move by word where the terminal sends them; Alt+b / Alt+f (what macOS terminals send for Alt+Left/Right) also move by word. Alt+Up/Down are left free for later.
2. Home is "smart" (first non-space, then column 1); Ctrl+Home / Ctrl+End go to the start / end of the document.
3. PgUp/PgDn move the cursor by one screen minus one line.
4. The status bar shows the 1-based display column, and a "•" only when there are unsaved changes.
5. Pasted text is inserted as typed text: line breaks normalized, tabs kept, one undo step.

## Clipboard behavior chosen in Phase 1 PR "clipboard backend" (confirmed 2026-11-25 as D-54)

1. Over SSH, native tools are skipped (they would reach the remote machine's clipboard); PAD uses OSC 52 for copy and its internal copy for paste. Paste from your local terminal (Cmd+V) still works.
2. When a native tool works, PAD does not also send OSC 52.
3. If reading the system clipboard fails, paste falls back to the last text copied inside PAD.
4. OSC 52 read (asking the terminal for its clipboard) is not used yet.

## App behavior chosen in Phase 1 PR "scratches and tabs" (confirmed 2026-11-25 as D-55; items 4 and 7 changed, item 9 dropped)

1. A new scratch tab is an unsaved-empty buffer: no pool file exists until the user types. An empty never-saved scratch leaves nothing behind when closed, and is left out of the session.
2. Autosave runs 750 ms after the last edit and at most 5 s after the first unsaved edit; it also runs on tab switch, terminal focus loss, tab close and quit. Disk writes run off the UI goroutine.
3. After a conflict (the scratch or file changed on disk), the tab never writes the original again. A scratch's text moves to a new scratch (the conflict copy is removed once the new file reads back equal; if that fails the copy is kept and autosave stops for the tab). A real file's tab retargets to the conflict copy beside it. The other version stays untouched as its own scratch or file.
4. A scratch whose file was deleted elsewhere stops autosaving, shows "[deleted on disk]", and is written again by Ctrl+S after a "(y/N)" confirmation (D-55), or without asking on tab close or quit (pool.Restore), so no text is lost.
5. Real files are not autosaved in Phase 1 (D-23 is Phase 3). A dirty real file gets a recovery copy in `<state>/recovery/<sha256(path)[:16]>.json`, holding the text and the stamp of the file it was based on. Recovery copies are restored only by the first instance at startup. Closing a dirty file tab keeps its copy, so the file comes back as a dirty tab next launch.
6. Session writes happen at once when the tab set changes and 1 s after a cursor or scroll change. Scroll position is stored; tabs for scratches never written are not.
7. Save As and Open prompts are one-line, edit at the end only (Phase 2 adds full line editing, D-55) (type, Backspace, Ctrl+U to clear, Tab completes, Enter, Esc). Save As to an existing path is refused. Opening a file that does not exist is an error, not a new file.
8. `pad <file> ...` opens each file in a tab after the restored session (or after a blank scratch in a second instance) and activates the last one.
9. ~~Palette-only commands have no key yet and are reachable only through `App.RunCommand` until the palette PR.~~ Obsolete; dropped (D-55).

## Wiring: palette and clipboard (confirmed 2026-11-25 as D-56)

1. Copy and Cut with no selection act on the current line including its line break (on the last line, without one). An empty line copies nothing. Cut is one undo step; on a read-only tab Cut only copies.
2. Paste (Ctrl+V) reads the clipboard and inserts it exactly like a terminal paste event: one undo step, line breaks normalized. A failed read shows "Cannot paste: ..." in the status bar.
3. Ctrl+P (go anywhere) and F1 (commands) are ordinary commands, "Palette: Go to Anywhere" and "Palette: Show All Commands", so they are in the registry and the palette lists them too.
4. Command titles keep a category prefix ("Tab: Go to Tab 3", "File: Save As…", "Select: Line") so typing a word finds the whole group. The key hint shown is the first binding in the keymap (Ctrl+Left, not Alt+B).
5. The palette closes before its command runs. While it is open it gets every key and paste; Ctrl+P inside it does nothing (Esc closes).
6. Tab entries in go-anywhere show Alt+1..9 as their hint.
7. OSC 52 is passed to the clipboard through an optional `SetClipboard(string)` method on the real terminal screen, found by interface check in `cmd/pad`. Tests and the default `ui.NewApp` use a PAD-internal clipboard that never touches the system.

8. Set Language (`scratch.set-language`, palette-only) prompts with the current extension without its dot; a leading dot is optional and input is trimmed. Pending edits are saved synchronously before the rename, so no text is lost; a never-written scratch just remembers the extension. Errors show in the status bar ("Not a valid extension", "Changed elsewhere; not renamed", or the pool error).
9. Reveal Pool Folder (`app.reveal-pool`, palette-only) always shows "Pool: <path>" in the status bar and launches the OS file manager through an injectable `App.RevealFolder` (default: open / explorer / xdg-open if found, started and reaped in a goroutine; launch failure is silent).

## Open questions

1. **Release channels:** the license is decided (MIT, D-29). Still open: whether and where to publish binaries (GitHub releases, winget, Homebrew tap, Scoop).
2. **Which Linux terminals, other Windows terminals and Windows versions to support.** macOS is decided (D-31); Windows Terminal is supported (D-50). tcell v3 needs Windows 10 build 1703 or newer; POSIX-semantics rename needs 1607+ (spike 2).
3. ~~**Mouse support:**~~ decided (D-48); menu: `≡` dropdown, no permanent row (D-62).
4. **Theme and colors:** how many themes, light and dark.
5. **Optional `pad` CLI** (`pad new`, `pad ls`, `pad search`) over the same pool: include in Phase 0 or 1?
6. ~~**First LSP languages.**~~ decided (D-73).
7. **Self-update and telemetry:** assumed none; confirm.
8. **Per-pool settings:** partly decided (D-75): a hand-edited `settings.toml` with global values and `[pool.<name>]` sections. Still open: which later settings (retention, sync, default promote folder) are per pool.

## Delete scratch (confirmed 2026-11-25 as D-57; real files can now be deleted with confirmation)

1. "Scratch: Delete (Move to Trash)" (`scratch.delete`) is palette-only, with no confirmation: nothing is erased, the file goes to `pool/trash/`. The tab's latest text is written first, so the trash copy matches what the tab showed.
2. A never-written empty scratch just closes. If the scratch's file vanished elsewhere, its text is written back and then trashed.
3. A tab whose text sits in a conflict copy refuses to delete (its ID names the other version). On a file tab the command does nothing but say so; real files are deleted with "File: Delete…" after confirmation (D-57).

## Word wrap (confirmed 2026-11-25 as D-58)

1. Wraps by default: `.txt`, `.md`, `.markdown` and files with no extension. Re-checked on every draw, so Set Language and Save As change it, until the user runs "View: Toggle Word Wrap" (`view.wrap`, palette-only) on that tab; from then on the tab keeps the user's choice. The choice is not saved in the session.
2. A row breaks after the last space that fits; a longer word is split between characters. Spaces at a break hang at the end of the row and are not drawn; a cursor among them shows at the last column.
3. Up/Down and PgUp/PgDn move by screen row and keep the column the run of moves started from. Home, End, Smart Home and selection commands still work on the whole line.
4. Tabs in a wrapped row expand from the start of that row.

## Palette cleanup (confirmed 2026-11-25 as D-59)

1. The full command list (F1, or Ctrl+P then `>`) leaves out "quiet" commands: plain cursor moves, Backspace/Delete/Newline/Insert Tab, Go to Tab N (go-anywhere already lists tabs) and "Show All Commands" itself. Typing finds them as before, so every action stays reachable (invariant 6). Selection commands stay listed because Terminal.app cannot send some Shift keys.
2. The last 5 commands run from the palette come first, newest first (a quiet one too, while it is recent). The rest is sorted by title, so categories group together. The recent list is per run, not saved.
3. Matching: a title that starts with the whole query gets a bonus, so typing a title from its start always finds it first ("Select: Line" before "Select: Line End").

## Ctrl+O folder picker details (Phase 2, D-64; confirmed 2026-12-07 as D-72)

1. Recents live in `recent.json` in the pool's state folder (atomic write, `0600`): the last 10 files opened with Ctrl+O (or File: Open) and the last 10 folders those files came from, newest first. Files given on the command line or restored from the session are not recorded. Any running instance may update it: each update re-reads the file, adds the path and rewrites it, so the last writer wins (two instances opening at the same instant can lose one entry). Missing files and folders are skipped when the list is shown, not deleted from the file.
2. Recents are listed (and matched while filtering) only in the start folder. The start folder is the active file tab's folder, else the launch folder.
3. Order: recent files, recent folders, `..` (not at a root), subfolders, files, then hidden (dot) folders and files, each group sorted case-insensitively. Hidden means a leading dot, on every OS (the Windows hidden attribute is not read). Hidden entries are dimmed.
4. Filtering is the palette's fuzzy matcher on the entry name; `..` is not shown while filtering. A separator typed right after the exact name of a subfolder (`src/`) enters it.
5. A filter starting with `/`, `~`, `..` or `./` is a path (Windows also: a drive letter, `\\server`, `\`). Enter opens the file or enters the folder; Tab completes like Save As and lists the candidates when ambiguous; a missing path shows "Not found: ..." in the header and keeps the picker open. `~` expands only for `~`, `~/x` and `~\x`.
6. An unreadable folder shows "Cannot read folder: ..." in the footer and still lists `..`. On Windows going up from a drive root shows the drive list (A: to Z: probed with `os.Stat`).
7. The wheel moves the selection (like the palette); a click on a row selects and accepts it; a click outside the box closes it.

## Go anywhere: sources and ranking (Phase 2 work item 5, confirmed 2026-12-07 as D-72)

1. Listings are cached in memory and built off the UI goroutine: the pool list refreshes every time Ctrl+P opens and on focus gain (only files whose mtime or size changed are re-read for their title); the folder list is built on first Ctrl+P use, when the search folder changes and on focus gain once Ctrl+P was used. No fsnotify watcher on the pool: Ctrl+P always refreshes on open, which already covers the workspace's own creates, saves, renames and deletes.
2. Folder listing skips dot-files and dot-folders, `node_modules`, `vendor`, `target`, `dist`, `build`, files over 1 MiB, and never follows symlinked folders (a symlink to a file is listed). Binary files are not detected for listing (a NUL check would open every file); a listed binary opens read-only. Capped at 20 000 files; a "(file list truncated…)" row ends the results then. Paths are shown with `/` on every OS.
3. Ranking: fuzzy score first, then bucket (open tab, pinned, current-label scratch, other scratch, file), then newer mtime, then list order. Empty query: tabs, pinned, scratches newest first, then files in path order; at most 200 rows are handed to the palette. A scratch or file that is open in a tab is listed once, as the tab.
4. `#label ` filters scratches to that label and hides files; until the space is typed, any label starting with the text counts. `:N` goes to line N of the active tab (past the end goes to the last line). `>` stays command mode.
5. A conflict copy opens as a plain file (saved in place), not as a scratch: it shares its ID with the scratch it conflicted with, so opening it as a scratch would save over that original.
6. The current label is the label named like the launch folder's base name (lowercased) when it exists, until the user runs "Project: Set Current Label…"; an empty answer there means "none" and is remembered (not "guess again"). The search folder and the label are remembered per pool in `prefs.json`.
7. Criterion 1 (Ctrl+P plus at most 4 characters plus Enter) holds when the remembered word identifies the title; four characters cannot separate words that share their first four letters, or a word used by several titles. `TestAcceptanceCriterion1` logs the distribution for two title models.
8. Matching (Ctrl+P, F1 and the folder picker share it): the query is split on spaces; every token must match the title (AND), each is scored on its own and the scores add, so word order does not matter ("kub meet" finds "Meeting notes: kubernetes upgrade"). A token found whole at the start of a word gets a large bonus, and one that is also a whole word gets a further bonus, so "auth" ranks "auth flow" above "authentication", and either above a mid-word or scattered match. Typing a title from its start still wins (extra bonus; it covers multi-word queries too).

## Known limits (2026-11-25)

1. The conflict check (D-44) treats a file with the same mtime and size as unchanged without hashing. A same-size external edit within one filesystem clock tick (a few ms on Linux ext4) of PAD's last read or write is not detected. Rare in practice; revisit for real-file autosave in Phase 3 (option: always compare the hash before writing).

## Find bar behavior chosen in Phase 2 PR "find bar and replace" (confirmed 2026-12-07 as D-72)

1. The current match is selected in the buffer with the cursor at its start, so the view always shows where the match begins. Esc closes the bar and leaves that selection. Find matches are drawn over a selection while the bar is open.
2. Ctrl+F and Ctrl+R open on the find field. Opening with a one-line selection uses it as the query; otherwise the last query comes back with its text selected (typing replaces it). With the bar already open, Ctrl+F focuses the find field and Ctrl+R shows and focuses the replace field.
3. Incremental typing jumps to the first match at or after where the search started; after Enter/Up/Down or a replace the start moves to the current match. Option toggles keep the current match.
4. Alt+C/W/R/A work only while the bar is open (they are not global keys). The "Aa" indicator is lit for Sensitive only; smart case shows as off. Palette commands cover everything: Find, Replace, Find Next/Previous (with the bar closed they search for the remembered query and select the match), Replace All (with the bar closed it opens the replace field), three toggles.
5. While the bar is open Ctrl+Z, Ctrl+Y, Ctrl+S, Ctrl+P, F1, Alt+1..9 and Ctrl+Q still work. Switching tabs closes the bar. The bar is per App; options, query and replacement last for the session.
6. Replace refuses on a read-only buffer with a status message. Replace All reports "Replaced N" and is one undo step. Matches never span lines (internal/search), so the replacement is one line.

## Label and pin commands chosen in Phase 2 PR "label and pin commands" (confirmed 2026-12-07 as D-72)

1. One toggle command, "Scratch: Toggle Pin" (`scratch.pin`), instead of separate Pin and Unpin commands; the status bar says "Pinned" or "Unpinned". It is palette-only, like Set Label.
2. The tab bar shows only the pin mark: `▪ title`. A label is not drawn in the tab (tabs are capped at 28 cells and titles matter more); the status bar shows `#label` after the title of the active scratch instead.
3. Set Label… is prefilled with the current label, Tab completes from existing labels, empty input removes the label. An invalid name is refused with "Labels use a-z, 0-9, - and _, up to 32 characters" and the prompt closes.
4. A never-written scratch just remembers its label and is created in that folder on first save. Pinning a never-written scratch with text saves it first and then pins it; an empty one says "Nothing to pin yet: type something first".
5. Both commands save pending text synchronously, then rename with a conflict check. Refusals: "Changed elsewhere; not moved", "A scratch with that name already exists there; not moved", a tab whose text sits in a conflict copy ("Cannot change: this tab's text is in a conflict copy"), a scratch whose file was deleted behind our back ("Scratch file was deleted elsewhere — Ctrl+S to re-save first"). File tabs: "Labels are for scratches" / "Pins are for scratches".
6. Menu order under Scratch: Set Label…, Toggle Pin, Set Language…, Delete (Move to Trash).

## Search in pool and folder: behavior chosen in Phase 2 work item 6 (confirmed 2026-12-07 as D-72)

1. Files searched: every scratch in the pool root and label folders (conflict copies included and marked `[conflict copy]`; the trash never) plus the files the folder walk lists under the search folder (same skips as go-anywhere, P2-5). Files inside the pool are not searched twice when the search folder contains the pool. The folder walk for a search is capped at 200 000 files (go-anywhere's 20 000 is a listing limit, not a search limit).
2. Skipped after listing, and counted as "(N skipped)" in the header: files over 1 MiB (re-checked at read time), binary files (a NUL byte in the first 8 KiB) and files that are not valid UTF-8. Invalid UTF-8 is skipped rather than searched as bytes: the editor opens such files read-only, so replace-across-files could not change them. Unreadable files are skipped silently.
3. Open tabs with unsaved edits (real files: unsaved buffer; scratches: edits not yet autosaved) are searched from a snapshot of their buffer text taken when the search starts; such a result carries no disk stamp (`FromBuffer`). A brand-new scratch that has never been written is not in the pool yet and is not searched.
4. The 2 000-result limit counts matches (a line with two matches counts twice); the list shows one row per matching line. At the limit the search stops and the header says "results truncated".
5. Results come in source order: pool scratches (newest first, the pool's order) then folder files in path order, whatever order the parallel workers finish in. The first batch is sent as soon as there is a match, later ones at most every 25 ms.
6. The overlay's options and scope are its own. A new overlay starts from the find bar's last query and options (or a one-line selection) with scope "pool + folder"; "Search: Show Last Results" restores the overlay exactly as it was (query, options, scope, results, no re-run). Changing a toggle or the scope re-runs the search when one was run before; editing the query never does (Enter does; the header then says "query changed").
7. Keys: Enter in the query field searches, in the list it opens; Tab swaps focus; Up/Down/PgUp/PgDn also work from the query field and move focus to the list; Alt+C/W/R toggles; Alt+S cycles scope; Esc closes (and stops a running search; the results so far stay for Show Last Results). Ctrl+P and Ctrl+Q work and close the overlay first. The selection skips file header rows; a mouse click on a header opens the file at its first match; the wheel scrolls without moving the selection; clicking Aa, W, .* or the scope text flips them.
8. Opening a result puts the cursor on the match, selected. If the text at that place is no longer what the search saw (the file changed since), the cursor goes to the line and the status says "The text changed since the search". A conflict copy opens as a plain file (as in go-anywhere).
9. A long line is stored as a window of at most 2 KiB around the match so 2 000 results never keep megabytes of file text alive; the display drops indentation and scrolls the line (with a leading "…") so the first match is visible.
10. Quitting cancels a running search, so the final save never waits for it.

## Replace across files: behavior chosen in Phase 2 work item 7 (confirmed 2026-12-07 as D-72)

1. Entry: "Search: Replace in Results…" (`search.replace-files`, palette and Search menu) or Alt+P inside the overlay. From the palette it brings back the last results first. It refuses while a search is running, with no results, or when the results are stale (after a replace; search again first). It replaces what the results were found with (the query and options of the run, not whatever is typed in the query field now).
2. "Replace with:" is a line editor; Enter takes the text exactly (no trimming; empty deletes the matches). With regex on, `$1` and `${name}` expand with Go's rules (so `$1abc` reads group "1abc": write `${1}abc`). The label says so. Esc goes back to the results.
3. Preview: files in result order, a header `[x] name (N matches)` (`[-]` when only some lines are ticked), then each changed line as a `- before` row and a `+ after` row, changed spans highlighted. The checkbox is drawn on both rows of a line and belongs to the line (one state, not two); clicking either one, or Space on either row, toggles the line; on a header it toggles the whole file (all ticked becomes none, otherwise all). Up/Down/PgUp/PgDn/Home/End move; the wheel scrolls. A match whose replacement equals the matched text is left out of the preview. Esc leaves the preview with nothing written and returns to the results.
4. The preview's "after" text is computed from the stored hit text; for a very long line (a 2 KiB window) a regex with anchors (`^`, `$`, `\b`) may preview slightly differently from what the real line gives. Apply always recomputes the replacement from the current line.
5. Apply identifies edits by line, byte range and matched text and re-runs the matcher on the current text; a ticked edit that is not found, or a line whose stored text is no longer there (the whole line for normal lines, the stored window for long ones), skips the whole file ("text no longer matches the search"). Other files still go ahead; each file is independent.
6. Closed files and scratches are read again, compared with the search's Stamp by size and content hash (stricter than `store.Check`, which trusts equal size and mtime), and written with `store.Replace` / the new `Pool.Replace` against the search's Stamp, which checks again right before the atomic rename. A change in between is skipped. `Pool.Replace` is used instead of `Pool.Save` because `Save` turns a changed file into a conflict copy, and this feature must not create conflict copies. The file's mode is kept; its bytes are edited at the byte level, so CRLF, mixed endings, a lone CR and a missing final newline stay exactly as they were (going through the buffer would normalize mixed endings).
7. Open tabs (matched by scratch ID or symlink-resolved path) are edited in their buffer with one `ReplaceRanges` call (one undo step) and the cursor ends after the first replacement, as in Replace All. Real files stay dirty until Ctrl+S, scratches autosave. A tab searched from its buffer text is re-planned against the buffer now; a tab that was clean at search time is also checked against the file on disk and skipped if the file changed. A result from a tab's unsaved text whose tab is closed now is skipped ("its tab was closed after the search"). Conflict copies and read-only (invalid UTF-8) buffers are skipped with a reason.
8. Esc during apply stops after the current file (the rest show as "not processed"); quitting stops it the same way. Tabs are edited first, on the UI goroutine, then closed files one at a time on a worker, with an "N of M files" progress line.
9. Summary: "Changed 7 files (31 replacements). Skipped 2 changed since the search: a.md, b.txt. Failed 0." Skips for other reasons (conflict copy, read-only, nothing to change) are counted separately ("Also skipped N (reasons)"). Below it, one line per file with its outcome. A failure after the atomic rename (only the final directory sync) is reported as failed although the new text is in place. Esc returns to the results, marked "results are from before the replace; Enter to search again", with the query field focused so Enter searches again; the summary sentence is also left in the status line.
10. Crash test: `TestReplaceCrashRecovery` (cmd/pad) runs a child that applies a replacement to 90 folder files and 30 scratches and is killed at a random moment (about 10 s on a laptop). It is skipped under `-short`.

## Vertical tabs: feasibility and proposal (2026-12-05; confirmed as D-66 with a left/right choice; look revised as D-71)

Owner request after dogfooding Phase 2. D-45 left vertical tabs as a possible Phase 5 option.

**Feasible, with no new dependency and no terminal-specific risk.** It is drawing and layout only; nothing touches the pool, store or session format beyond one local setting. What has to change:

1. The editor assumes it starts at column 0 (`Editor.drawAt(s, y0, w, h)` takes a top row but no left column). It needs a left offset for drawing, the cursor, the status line, and mouse-to-text mapping. This is the same change split panes (Phase 3) need: an editor drawn into a rectangle.
2. The tab bar's hit test is one row (`tabHit{x0, x1, i}`, clicks on `Y == 0`). A sidebar needs per-row hits, wheel scrolling of a long list, and middle-click close.
3. Overlays that assume full width (find bar, search results, picker, `≡` menu position) take the text area's rectangle instead of the screen size.
4. Rough size: 300–500 lines plus mock-terminal tests.

**Proposed design (all open):**

1. Tab position: top (default), left or right (D-66), chosen from the palette and the `≡` View menu (invariant 6). The choice is machine-local state per pool, like the mouse toggle (invariant 5). Command names are set in the Phase 3 spec.
2. A side list (left or right) about 24 cells wide (title cut with `…`), one row per tab: pin mark, title, unsaved dot; active row highlighted; a thin rule between the list and the text. Scrolls to keep the active tab visible.
3. The top row keeps only the `≡` button and, optionally, the active title; or the `≡` moves to the sidebar's first row (saves a screen row).
4. Below about 60 columns the sidebar hides and the horizontal bar returns, so narrow terminals stay usable.
5. Later, if wanted: group rows under `#label` headings (pairs well with labels, D-60), and a drag-to-resize edge.

**Recommended timing:** not in Phase 2 (feature-complete and dogfooded; adding layout work now reopens it). Do it in Phase 3, right after split panes: both need "editor in a rectangle", and designing split panes with a sidebar in mind avoids doing that refactor twice. Confirmed by the owner (D-66).

## Syntax highlighting: behavior chosen in Phase 3 work item 5 (confirmed 2026-12-07 as D-72)

- **Lexer choice**: Chroma's own filename matching on `file<ext>` (so `.go`, `.py`, `.ts`, `.tsx`, `.json`, `.yaml`, `.md`, `.sh`, `.c`, `.h`, and the rest of Chroma's list). Chroma's "plaintext"/fallback lexer counts as none. Extensions with no lexer, and scratches without an extension, stay plain. Content sniffing (shebang lines) is not used.
- **Classes and colours**: keyword (magenta, ANSI 5), string (green), comment (grey, ANSI 8), number (yellow, ANSI 3), type and builtin (cyan, ANSI 6), punctuation and operators (dim). Chroma's preprocessor tokens (`#include`) count as keywords, markdown headings as keywords, and tag names (JSON/YAML keys, HTML tags) and decorators as type. Names, functions and variables stay plain. Grey comments can be hard to read on a few terminal schemes; a theme (Phase 5) is the fix.
- **Precedence in drawing**: find match, then selection, then syntax colour.
- **Debounce**: a fixed 30 ms after the first edit that follows a result (not restarted by each key, so a long typing burst still refreshes colours every ~30 ms plus lexing time). A tab's first look at its text starts at once, without the wait.
- **Only one worker per tab**: edits during a lexing run wait for it to finish, then a new run starts (30 ms later).
- **First edited line** is found by comparing the buffer's lines with the lines the result was computed from (unchanged lines share the same string, so the check is fast), not by hooks in the buffer. Colours for a line after an edit that changes a multi-line construct (a comment opened above) therefore show only after the new result arrives, up to ~one lexing run.
- **Limits**: over 2 MiB: nothing highlighted. A line over 4 000 bytes is fed to the lexer as an empty line and gets no colours; lines around it are still lexed.
- **Whole-text lexing**: the text is always lexed in one pass on one worker, so multi-line constructs are always coloured right. Chroma does about 1.3 MB/s, so 1 MiB takes 0.6-1.0 s depending on how token-dense the code is (target: under 1 s, D-69); the UI never waits for it.
- **Toggle**: "View: Toggle Syntax Highlighting" is per tab, on by default, and not saved in the session (a restart turns it on again), like the word wrap toggle's per-tab status.
- **Colours need terminals with ANSI colour**: no fallback for monochrome terminals.

## Local history: behavior chosen in Phase 3 work item 2 (confirmed 2026-12-07 as D-72)

The store is `internal/history`; the triggers are in `internal/app/history.go`. P3-3, P3-4 and P3-5 (D-68) are implemented as written; these are the details the spec left open.

1. **Where the reason lives.** The first line of every `.snap` file is a header `pad-snapshot 1 reason=<reason>`; the text follows byte for byte. Reasons: `opened`, `idle`, `saved`, `promoted`, `before-reload`, `before-restore`, `before-replace`. The file name stays exactly `<unix-ns>-<4 chars>.snap`. Files without the header (hand-made) still list and read, with no reason.
2. **Dedupe** compares only with the newest snapshot of the key (going back to an older text is stored again). Empty text is not stored as an `opened` snapshot.
3. **Idle rule.** An idle snapshot is taken 30 s after the last edit, and at most 2 min after the previous *idle* snapshot of that tab (an opened/saved snapshot does not delay it). A tab restored from a recovery copy counts as edited only from its next edit.
4. **Scratches with no ID yet** (never written) have no history key, so nothing is stored for them until autosave gives them an ID; their first explicit save stores a `saved` snapshot once the ID exists. A before-replace or before-reload on such a tab stores nothing.
5. **Read-only buffers** (invalid UTF-8) are never snapshotted.
6. **Snapshots are best effort.** A failed history write is not reported to the user (the text is still in the buffer and on disk). All history disk work runs on worker goroutines; snapshot times are taken on the UI goroutine, so names follow the order of events.
7. **Save As** of a scratch renames its history folder to the new file key (merging into an existing folder for that path) and then adds a `promoted` snapshot. Save As of a file tab stores a `saved` snapshot under the new path's key; the old path keeps its history.
8. **Retention.** Age is judged from the time in the file name, not the file's mtime. The pool cap measures bytes on disk (header included). A key whose last snapshot is pruned loses its folder and `meta.json`. Pruning runs once at startup and then every hour of the workspace clock, and its next run is part of `Workspace.NextDeadline`, so an idle editor wakes once an hour.
9. **Not done here:** (the Restore Previous Version UI and the before-restore call are done: see "Restore previous version" below) the calls to `Snapshot` before reload and before restore (they belong to the file-watching and restore work items).

## Watching open files: behavior chosen in Phase 3 work item 1 (confirmed 2026-12-07 as D-72)

Choices the P3-1 and P3-13 rows left open. Code: `internal/app/watch.go`.

1. fsnotify watches the folder of every open real file and the pool folder (or label folder) of every open scratch that has a file. The set follows the tabs (checked after every event, recomputed only when a path or label changes). Watching starts only when `Workspace.StartWatching` is called (`cmd/pad` does); tests and tools that never call it get no watcher goroutine, only the focus-gain and save-time checks. If fsnotify cannot start (for example no inotify instances left), PAD carries on without the hint.
2. Any event in a watched folder triggers a check of all open tabs, after a 30 ms pause that merges a burst (temp file, rename, chmod). The check is one stat per tab; a content hash is only read when mtime or size differ (`store.Check`). Our own saves cause events too: a check is skipped for a tab with a write running, and an answer is dropped if the tab was written or re-read meanwhile, so our own save is never mistaken for an outside change.
3. "Clean" means: for a real file, the buffer is not dirty; for a scratch, its latest edit has been autosaved. A scratch edited within the last 750 ms is therefore "dirty": an outside change flags it, and the autosave then takes the existing conflict path (our text continues in a new scratch, the other version is kept).
4. A silent reload replaces the whole text in one `ReplaceRanges` call, restores the cursor to the same line and column (clamped to the new text), leaves scroll alone (the editor clamps it) and marks the buffer saved, so Ctrl+Z restores the old text and makes the buffer dirty again. The line ending style stays the one detected when the tab was opened. A file that is no longer valid UTF-8, or a read-only buffer, is not reloaded: it is flagged `[changed on disk]` instead. No status message is shown for a silent reload.
5. While a buffer is flagged, its recorded stamp stays the old one on purpose, so the next save sees the mismatch and writes the conflict copy (invariant 3). The flag clears when a save lands, when the tab is reloaded, or when a later check finds the buffer clean again (then it reloads). The "check before every save" of the spec is the conflict check inside `store.SafeWrite` / `Pool.Save`, which happens atomically with the write and so is stricter than a separate check before it.
6. A deleted file or scratch sets `[deleted on disk]` at once (before, only a save noticed). Checks skip tabs already known missing; Ctrl+S (with the "(y/N)" for scratches) re-creates as before, and nothing is written for a file that reappears by itself.
7. "File: Reload from Disk" runs synchronously (one file read), drops unsaved edits for the disk version as one undo step and says so in the status line. Local history does not exist yet, so Ctrl+Z is the only safety net until P3-4 adds the snapshot (marked with `TODO(P3-4)`). "File: Keep Mine as Conflict Copy" is `Save`: it writes a conflict copy if the file changed, and is an ordinary save if it did not. Both are in the palette and the `≡` File menu, with no key.
8. Two instances (P3-13) need nothing more: each Workspace watches its own tabs. Tested in one process with two Workspaces on one pool (`TestTwoInstancesSameScratch`).
9. A change with the same size and the same mtime is invisible to `store.Check` (it trusts them without reading); external writers that preserve both are not detected. This is the same rule saves use.

## Editor in a rectangle: choices in Phase 3 work item 6 (confirmed 2026-12-07 as D-72)

1. `rect{x, y, w, h}` and `layout{tabs, text}` live in `internal/ui/layout.go`; `App.Draw` computes the layout once per frame (`computeLayout`) and everything reads `App.lay`. The editor rect includes the editor's status line; the find bar and search overlays sit inside it.
2. Drawing code is not rewritten to add an x offset. A `subScreen` view (`view(s, r)`) shifts coordinates by the rect's corner and clips to it (a wide character that would spill past the right edge is dropped). The editor, find bar, search overlays and tab bar draw in their own rect's coordinates; hit areas that code records (the search overlay's) are therefore rect-local, and mouse events are translated into them.
3. Mouse mapping uses the editor's rect (`Editor.rect`): clicks outside it are not text clicks; dragging left of it selects to the line start.
4. Tab hits are `{x0, x1, y, i}` in screen coordinates, and the ≡ button is `App.menuBtn` (a rect), so a vertical list can record one hit per row with the same x0/x1. `App.menuX0` is kept as the button's column for existing tests.
5. The palette, picker, prompt and ≡ menu stay screen-centred/right-aligned; the menu drops below the tab bar's last row.
6. Tests set a different layout with the unexported `App.layoutHook`; no setting or command exists.

## Split panes: behavior chosen in Phase 3 work item 7 (confirmed 2026-12-07 as D-72)

P3-8 is implemented as written (palette and `≡` View menu only; keys are P3-9). Code: `internal/ui/panes.go`. The details the spec left open:

1. **Model.** A binary tree of panes; a leaf shows one document through its own `Editor` (one per pane and document, so going back to a tab in a pane finds its scroll and find state). The Workspace stays the authority for tabs: its active tab is the focused pane's tab, and `App.syncPanes` (run after every event and before drawing) copies the Workspace's active tab into the focused pane. Every way of choosing a tab therefore shows it in the focused pane without knowing about panes.
2. **Sizes.** "Equal" means equal shares along a direction: three panes split side by side get a third each, not 1/4, 1/4, 1/2. A split across the other direction does not change the width. Left/right gets a one-cell `│` divider; the left pane takes the rounded-down half. A pane's height includes its status line, and the 5-row minimum counts it.
3. **Refusing a split.** The new layout is computed first; if any pane would be under 20 columns or 5 rows the split is undone and the status line says "Not enough room to split". A terminal that has shrunk below what the tree needs is clipped (zero-size panes are skipped), never an error. Panes are not merged or closed automatically.
4. **Per-pane cursor.** The cursor lives in the buffer, so two panes on one buffer cannot both use it. The buffer holds the focused pane's cursor; an unfocused pane keeps its own in its `Editor` and the buffer shows it only while that pane is drawn (`Buffer.SwapCursor`, which does not end the undo group). Edits made in the other pane do not move a parked cursor (it is only clamped), so it can end up in a slightly different place relative to the text.
5. **Status lines.** The focused pane's status line is the grey block style (as inactive tabs); unfocused panes use the dim style. With a single pane nothing changes. The transient status message (`Status`) shows only in the focused pane's line; lasting flags (`[read-only]`) show in each.
6. **Focus.** Closing a pane moves focus to the first pane of the neighbouring subtree. Focus Next/Previous cycle in tree order (left to right, top to bottom) and wrap. A click on any cell of a pane (text, status line) focuses it; the click then also acts as a normal click if it is in the text. The wheel scrolls the pane under the pointer without moving focus. Moving focus closes an open find bar (it belongs to one pane's editor); the palette, picker, prompts and menu stay screen-level.
7. **Closing a tab** that several panes show: each of them switches to the tab that becomes active, as one pane does today. A pane whose tab was closed from elsewhere (middle-click on a tab bar entry) does the same.
8. **Session.** `session.json` gets an optional `layout` tree: splits (`right` or `down`) with two children, panes naming their tab as the session does (scratch ID or file path), and a focus flag. It is omitted for a single pane, so old files restore as one pane and old builds ignore it. A tab that is gone (or a scratch never written) shows the active tab. The focused pane's tab is the session's active tab, and a file named on the command line replaces the focused pane's tab. A layout change is written at once, like a tab-set change.
9. **Not done here:** resizing panes, moving a tab to another pane by drag, per-pane tab lists (there is one list), per-pane word-wrap defaults beyond the existing per-editor toggle.

## Restore previous version: behavior chosen in Phase 3 work item 4 (confirmed 2026-12-07 as D-72)

P3-6 is implemented as written (`internal/ui/restore.go`, `internal/app/restore.go`, `internal/app/linediff.go`); these are the details the spec leaves open.

1. **Commands.** "File: Restore Previous Version…" (`file.restore-version`) and "File: Revert to Opened Version" (`file.revert-opened`), in the palette and the `≡` File menu, no key. A never-written scratch, a read-only buffer and a file with no snapshots give a status message and no overlay. Revert says so when there is no `opened` snapshot, and when the text already equals it.
2. **List.** One row per snapshot, newest first: age (same formatter as go-anywhere: `now`, `5m`, `2h`, `3d`, `4w`, `1y`), the reason in words (`before reload`), size, and `+added −removed`. Counts are what restoring *would do*: added lines are in the version but not in the current text, removed lines are in the current text only. `same` when the lines are equal.
3. **Filter** is a case-insensitive substring match on the age text *and* the reason words ("2h", "saved", "idle"). The selection stays on the same snapshot when it still matches.
4. **Counts fill in after.** The list opens at once (it reads only the snapshot headers); line counts are computed on worker goroutines in batches of 10 snapshots and delivered through the workspace results channel (`…` until then). The diff is exact (Myers, after cutting the common start and end) up to 3 000 differing lines; beyond that the count is an estimate (lines counted without order) shown with a `~`.
5. **Preview** shows only the first difference, not the whole diff: two lines of context, then the differing stretch (`-` lines of the current text, `+` lines of the version), as many as fit, then "… N more changed lines". It is computed from the line where the texts first differ to where they start to agree again at the end.
6. **Restore.** Takes a `before-restore` snapshot of the current text (skipped by the store when it equals the newest snapshot), then replaces the whole text with one `ReplaceRanges` (one undo step); the cursor goes to the first changed line. Restoring text identical to the current text does nothing and says so. The buffer is then simply edited, so autosave and the normal save rules apply.
7. **Mouse.** Click selects, a second click on the same row within 400 ms restores, the wheel moves the selection (the preview follows). Clicks elsewhere are ignored; Esc closes.
8. **Snapshots in flight.** Opening the list first waits for pending history writes (`Drain`), so a snapshot taken a moment ago is listed. The text compared against is the buffer as it was when the overlay opened (the overlay is modal).
9. **Size.** The overlay draws nothing in a text area under 5 rows or 20 columns.

## Real-file autosave: behavior chosen in Phase 3 work item 3 (confirmed 2026-12-07 as D-72)

1. The setting is `files_autosave_off` in the pool's `prefs.json` (machine-local, per pool, absent = on). It is read at startup; the palette and ≡ File menu command is "File: Toggle Autosave for Files" (`file.autosave`).
2. A file autosaves when: the setting is on, it is not read-only, its last known size is at most 10 MiB, it is not `[changed on disk]` and not `[deleted on disk]`. Otherwise it keeps the Phase 2 recovery copy (D-40). The size test uses the size recorded at last read or write, not the live buffer size.
3. A file tab that moved to a conflict copy after a conflict (the tab then points at the conflict file) autosaves into that copy like any other file: the conflict copy is ours, and the original is never written again.
4. Autosave and recovery copies never run for the same version: a dirty autosavable file is written to the file itself at the usual debounce (750 ms / 5 s, tab switch, focus loss, close, quit), and that write removes the recovery copy. A crash before the autosave therefore loses at most what the recovery copy debounce already allowed (the same 750 ms / 5 s windows). Files that are not autosaved, and every file while the setting is off, get recovery copies exactly as before.
5. Turning the setting on while a file is dirty autosaves it at once (its recovery copy is removed after the write); turning it off sends dirty files back to recovery copies at the next tick.
6. A recovered buffer (D-40) in a pool with autosave on is written back to its file at the first tick after startup, through the usual conflict check (the recovery copy keeps the stamp of the file the text was based on, so a file changed meanwhile gets a conflict copy, not an overwrite).
7. A failed autosave (folder gone, disk full) leaves the dot, shows "Save failed", and retries after the usual debounce instead of in a loop.
8. Autosaves are silent on success and take no `saved` history snapshot; only Ctrl+S does. Idle snapshots (P3-4) cover autosaved text.
9. Status line: while the setting is off, every file tab shows `[autosave off]` as a lasting flag (like `[read-only]`), so the reason a dot stays on is visible. Scratch tabs never show it.

## Pool indicator: behavior chosen in Phase 3 work item 9 (confirmed 2026-12-07 as D-72)

1. "Non-default" means the pool was named by `--pool` or `PAD_POOL` (a non-empty value). The platform default never shows the marker, even if a flag points at that same folder. The flag is kept as `Dirs.Custom` in `internal/state`; it is not inferred by comparing paths.
2. The name is the pool folder's base name (`~/work-pool` gives `work-pool`). Two pools with the same folder name in different places look the same; the full path is not shown (the title would be too long for a tab).
3. The title is `PAD — <focused tab title>`, plus ` · <pool name>` when non-default. The focused tab's title is the same text the tab bar shows (file name, or a scratch's first line).
4. The title is sent to the terminal only when its text changes, so idle frames send nothing. Terminals that ignore title escape sequences show no title; nothing else depends on it.
5. The status line marker `[<pool name>]` appears only in the focused pane, after the lasting flags (`[read-only]`, `[changed on disk]`, `[autosave off]`) and before the transient message. Unfocused panes have no marker.
6. Named pools in a config file are not built: they wait for the settings-file decision (open question 8).

## Vertical tabs: behavior chosen in Phase 3 work item 8 (confirmed 2026-12-07 as D-72)

1. The setting is `tabs_pos` (`left` or `right`; absent = top) in the pool's `prefs.json`, machine-local and read at startup. Commands: "View: Tabs on Top", "View: Tabs on Left", "View: Tabs on Right" (`view.tabs-top`, `view.tabs-left`, `view.tabs-right`), also at the head of the ≡ View menu after Toggle Mouse. A change applies at once in this instance; another instance picks it up at its next start (P3-13).
2. The strip is 25 columns: a 24-cell list plus the one-cell rule `│` against the text (the text area is the rest of the screen, full height). The terminal needs at least 60 columns; narrower, the top bar is drawn and the saved setting stays.
3. Row 0 of the list holds the ≡ button (a grey block with `≡`, three cells wide at the list's edge); tabs start on row 1, one per row: a blank cell, `▪ ` for a pinned tab, the title cut with `…`, the unsaved dot `•` at the right end, a blank cell.
4. Styles reuse the top bar's: the active tab is bold on the normal background and the rule beside it is blank (open towards the text); other tabs are grey blocks. A tab shown in a pane that does not have the focus is dim (no grey block, no bold). Tabs in no pane stay grey.
5. Scrolling: the list scrolls only to bring the active tab into view when the active tab, the tab count or the list height changes. The wheel over the strip scrolls it by 3 rows without changing the active tab and the position stays until one of those changes. `▲` / `▼` in the rule column (first and last tab row) show that tabs are hidden above or below. Wheel over the text still scrolls the text.
6. The ≡ menu opens level with the button's row (row 0), beside the strip: left tabs: the dropdown starts right after the rule and submenus open to its right; right tabs: the dropdown ends at the rule and submenus open to its left. With tabs on top it is unchanged.
7. While a prompt (Save As, Set Label…) is open with side tabs, it replaces the text area's bottom row only, so the list stays whole. Other overlays (palette, pickers) still span the whole screen.
8. Switching to or from side tabs re-places the panes at once; if the new text area is too narrow for the panes, the existing minimum-size rules apply as for a resize.
9. Switching sets a status message ("Tabs on left"), adding "(the top bar is used below 60 columns)" when the terminal is narrower.

## Settings file: behavior chosen in Phase 4 work item 1 (not yet confirmed)

1. `PAD_CONFIG_DIR` overrides the config folder (settings.toml lives directly inside it). It exists for tests and for the crash tests' child processes, so a developer's real settings never leak in. Without it the folder is the OS one plus `pad` (lower case, unlike the `PAD` folders for the pool and state): macOS `~/Library/Application Support/pad`, Windows `%AppData%\pad`, Linux `$XDG_CONFIG_HOME/pad` or `~/.config/pad`. If it cannot be worked out (no home, no `%AppData%`), PAD runs on the defaults and "Settings: Open Settings File" says so.
2. Pool names: `--pool work` / `PAD_POOL=work` select a named pool only when the value has no `/`, `\` or `~` and `[pool.work]` exists. A bare name with no matching pool is still a folder of that name under the current directory, as before. The flag wins over `PAD_POOL`, as before.
3. A pool also gets its name (and so its overrides) when its canonical folder (symlinks resolved) equals a named pool's folder, however it was chosen, including the platform default. The pool indicator still never marks the platform default pool (`Custom` is unchanged); when several named pools share a folder, the first name in alphabetical order is used.
4. Each `[pool.<name>]` must have `path`; a pool table without it is an error (the whole file is then rejected). `~` and `~/` (also `~\`) at the start of `path` expand to the home folder; a relative path is relative to the directory PAD starts in.
5. Merge: global values are the base; a pool's values replace them key by key. A list (`command`, `extensions`, `root_markers`) replaces as a whole, even when empty; `init_options` and `env` merge key by key (nested tables inside `init_options` are replaced, not merged). A key not written is "unset" and inherits; `false` and `[]` are real values.
6. Unknown keys are ignored and listed once in the status line (`settings.toml: unknown settings ignored: a.b, c`), again only when the list changes. A wrong type, a bad `spell.engine`, a pool without `path` or a TOML syntax error rejects the whole file: the previous (or default) settings stay and the status line shows `settings.toml line N: …` (plus "keeping the previous settings"). Lines for type errors are found by scanning the text, since the TOML library reports positions only for syntax errors; if the scan fails the message has no line.
7. Reload: on terminal focus gain PAD stats the file and re-reads it only when its modified time or size changed; a successful save of the settings tab (explicit or autosave, files autosave by default) re-reads it at once. A broken file is reported once per change, not on every focus. A deleted file means the defaults. Subscribers (`Workspace.OnSettingsChange`) are called only when the effective settings differ.
8. Which pool's overrides apply is decided at startup and does not change while PAD runs; edits to a pool's `path` apply at the next start.
9. "Settings: Open Settings File" (`settings.open`) is in the File menu after Reveal Pool Folder, palette only, no key. It creates the folder (mode 0755) and the file (0644) from the template with an atomic write only when the file is missing; an existing file is never touched. The check and the write are not one atomic step, so two instances racing to create it could both write the same template; that is harmless.
10. The template has the defaults uncommented (`[lsp] enabled`, `[spell]`, `[completion]`) and the per-language and per-pool examples commented out. A test checks that it parses to exactly the defaults and that the commented examples are valid when uncommented.

## LSP protocol layer: behavior chosen in Phase 4 work item 2 (not yet confirmed)

1. Handlers for incoming notifications and server requests run on the connection's single reading goroutine, in order, and must return quickly. Replies to server requests are written from a separate goroutine so a server that stops reading cannot stall the reader.
2. Writes that can wait (requests, `$/cancelRequest`, `shutdown`/`exit`) stop waiting when their context ends. A frame that was already handed to a blocked pipe is abandoned, not recalled; closing the connection frees it. `Notify` without a context waits for the pipe: callers use a worker goroutine.
3. A message body that is not valid JSON, like a bad header, ends the connection (pending calls fail with the error). Header lines other than `Content-Length` are ignored; a header line over 64 KiB, or a body over 64 MiB, is an error.
4. When a call's context ends, `$/cancelRequest` is sent best effort (it waits at most 1 s, in the background) and a late answer to that call is dropped.
5. Server requests: `workspace/configuration` is answered from a handler (one value per item, `null` for missing ones); `client/registerCapability`, `client/unregisterCapability` and `window/workDoneProgress/create` are answered with `null` (accepted, ignored: PAD uses neither, but servers wait for the answer); everything else gets -32601 "method not found".
6. The server's text is always the buffer's lines joined with `\n`, whatever line ending the file has on disk. `didChange` is therefore never about CR, and file CRLF never reaches a server.
7. Incremental sync sends one change per flush: the smallest range between the common leading and trailing text of the lines last sent and the lines now. The range never splits a UTF-8 character. Full sync sends the whole text; a server with sync kind None gets no `didChange`; an identical text sends nothing and does not raise the version.
8. Versions start at 1 on `didOpen` and increase by 1 per `didChange`; `didClose` then `Open` starts again at 1. `didSave` is sent only when the server asked for it (sync as an object with `save`); a server giving sync as a bare number gets none. The text is included only with `includeText`. `didOpen` and `didClose` are always sent.
9. Position conversion: a byte column inside a character snaps to that character's start; a column past the end of a line clamps to the end; an LSP column inside a UTF-16 surrogate pair snaps back to its start. An invalid UTF-8 byte counts as one UTF-16 unit. Unknown `positionEncoding` values (including `utf-32`, which PAD does not offer) are treated as UTF-16.
10. `initialize` sends `processId`, `rootUri` and `workspaceFolders` as `null` when the caller has none; `initialize` has a 30 s default timeout (`StartParams.Timeout`); `Start` closes the connection if it fails.
11. The client announces `snippetSupport: false`, hover formats markdown and plaintext, `linkSupport` for definitions, `workspace.configuration` and `workspaceFolders`, and no dynamic registration anywhere. `LocationLink` answers are reduced to their target selection range (or target range).
12. The fake server (`internal/lsp/lsptest`) has its own framing and its own edit application written from the LSP text, so a bug in the client's code cannot hide behind the same bug in the test server.

## Language server manager: behavior chosen in Phase 4 work item 3 (not yet confirmed)

- State lives under `<state>/lsp` (machine-local, per pool): `scratch/<id>.<ext>` mirrors and one log per language (`go.log`, rotated once to `.1` at 1 MiB). Nothing goes in the pool.
- One server process per (language, project root); a tab is attached to one server. Harper (work item 7) needs a second attachment per tab and extends `lspWanted`.
- Servers start only after `Workspace.StartLSP()`, called by `cmd/pad` after the first frame is drawn (`App.AfterFirstDraw`). Tests that never call it get no servers.
- Roots: the nearest folder up the tree with a marker; else the file's own folder. The result is cached per tab until LSP: Restart Servers. Markers for html, css, json, yaml, bash, markdown, lua, toml, java and csharp are my choice (the spec gave none).
- Scratch mirrors: a scratch is mirrored to a private folder with its language's extension and sent from there; a never-written scratch is not sent. The mirror is removed on delete and swept at startup. gopls with a mirror folder that has no `go.mod` needs checking with a real server.
- Crash handling: more than 3 crashes in 5 minutes stops the language until LSP: Restart Servers. The message gives the real count ("crashed 4 times"). A failed initialize counts as a crash. The idle timer (60 s) uses the workspace clock.
- Quit: save first, then shutdown+exit in parallel for all servers, kill after 500 ms in total. Background LSP work is not counted by `Drain`, so quit never waits on it.
- Sync: buffers over 10 MiB and read-only buffers are not sent. didSave carries the current buffer text. Consecutive didChange for one document are collapsed in the queue.
- `workspace/configuration` answers from the language's `init_options` by dotted section path; an empty section returns the whole table.
- Requests: callbacks are always delivered asynchronously on the UI goroutine. Hover and definition return `ErrStale` if the buffer changed; completion is delivered anyway with its `Version`. The definition result's line reads happen on the UI goroutine (files over 10 MiB are skipped).
- LSP: Show Servers is a snapshot taken when it opens; the PATH lookup runs on the UI goroutine. Enter opens the log as an ordinary file tab (not locked, no live refresh special case).
- The Windows job object is assigned just after the process starts; a child spawned in that gap would escape it.
- Menu: the commands are in a new "Language" category of the menu.
- The missing-server hint ("No X language server (LSP: Show Servers)") shows once per language per run.

## Diagnostics UI: behavior chosen in Phase 4 work item 4 (not yet confirmed)

- Edit log: the buffer remembers its last 4096 primitive edits (positions only, no text) so problems can be carried forward (`Buffer.EditsSince`, `Edit.MapPos`). A report older than the log cannot be mapped and is dropped until the server reports again. An undo or redo step of several edits shares one version.
- Mapping rules: a range start moves with text inserted exactly at it; a range end stays in front of text inserted exactly at it (typing at the end of a word does not stretch the underline); text deleted inside a range shrinks it; a range whose text is deleted collapses to the edit point and becomes a one-cell mark there (as the spec says) until the server re-sends.
- Underline kinds: error red curly, warning yellow curly, information and hint grey curly (one look for both), spelling grey straight. The terminal layer always asks tcell for the curly kind; tcell sends a plain underline first, so a terminal that does not know curly shows a straight one. No detection is done (there is no reliable query). The underline is added to the syntax colour; a find match or the selection replaces it. Where problems overlap the most severe wins.
- A point range (start == end) underlines the one cell at start; at the end of a line, one blank cell after the text. A multi-line range underlines each line's covered text (empty lines get nothing).
- Sources: `Workspace.SetProblems(doc, source, bufferVersion, items)` is the hook for other producers (spelling, work item 7); the language server is the reserved source "lsp". Sources are merged into one list per tab, sorted by start, then severity. `ProblemSpelling` (5) is its own kind: not counted in ✖/⚠, and not shown in the status line counts at all (the count is in `ProblemList.Spelling`; work item 7 decides whether to show it).
- Status line: `✖2 ⚠5` is a lasting flag after `[autosave off]` and before the pool indicator, for every pane's own tab. The message of the problem under the cursor (first line, most severe first; a range ending exactly at the cursor counts when nothing covers it) is shown in the focused pane in the place of the right-hand hint, cut with an ellipsis; a transient status message hides it.
- Problems: Show lists a snapshot taken on open and on Alt+S (positions do not move while it is open; a late server report does not reshuffle rows). It opens with the problem at or after the cursor selected. Tab headers appear only in the all-tabs view. Marks: ✖ ⚠ ℹ · and abc for spelling. A click on a row jumps at once (as in search results); the wheel scrolls the view.
- Jumping puts the cursor at the start of the problem with its range selected (a point: no selection), switching to its tab first. Next and Previous step by start position (strictly after or before the cursor), wrap, and land on the first of several problems at one position; the status reads "Problem 3 of 7: message". They are palette and menu only; keys are work item 9.
- Menu: "Problems" commands are in the Language category, after the LSP ones.
- The end-to-end test through the fake server lives in `internal/app` (it has the re-run-as-server TestMain); the UI tests inject problems through `Workspace.SetProblems`.

## Hover and go to definition: behavior chosen in Phase 4 work item 5 (not yet confirmed)

1. Commands: "Code: Show Hover" (`code.hover`), "Code: Go to Definition" (`code.definition`), "Code: Go Back" (`code.back`), "Code: Go Forward" (`code.forward`). Palette and ≡ menu only (the menu prefix "Code" shares the "Language" category with "LSP"); keys come with work item 9.
2. Hover box: a border (`┌─┐`) with one cell of padding, at most 80 columns wide including the border (less on a narrow text area, and only as wide as its longest line), at most 60 % of the text rows (border included), below the cursor row when it fits, else above, else on the side with more room (the box is then cut and scrolls). Its left edge is the cursor's column, moved left to fit. If the cursor is scrolled out of view, or the text area is under 5 rows, the box is not drawn (but stays open). `▲`/`▼` on the right border show hidden lines. The wheel scrolls it when the pointer is over it; any mouse press closes it and is handled as usual.
3. The box closes when the tab changes, the text is edited, or another request is made. An answer that arrives when the tab is no longer the active one, or while a palette, menu, prompt or other overlay is open, is dropped. A second request replaces the first: the older answer is ignored.
4. Markdown: fenced blocks (``` or ~~~) are coloured by their tag with Chroma's own names and aliases (`go`, `py`, `ts`); with no tag or an unknown one, by the language of the tab. Only `**` is removed from prose (backticks, `#`, list marks and links stay as written). Lines of three or more `-`, `*` or `_` are a thin rule. Prose wraps at spaces, code wraps at the width; tabs in code become spaces (stops of 4); blank prose runs shrink to one; a block with no closing fence runs to the end.
5. Definition: the cursor goes to the start of the target with no selection, and its line is scrolled to about the middle of the text area. A jump onto the very same place records no origin. A target that cannot be opened ("Cannot open path: error") records no origin either. With several targets the list shows `path:line` (the shortest of the absolute path, the path from the folder PAD works in, and `~/…`; a scratch as `scratch <title>`) and the line's text; Enter or a click opens, Esc or a click outside closes, other keys do nothing while it is open.
6. Errors in the status line: no server "No language server for this file (LSP: Show Servers)"; timeout "The language server did not answer"; any other error "Language server error: …"; a stale or closed-tab answer says nothing. Nothing found: "No hover information" / "No definition found".
7. Jump list: in memory, per instance, 50 origins back and 50 forward, each an open tab (or a closed tab's file or scratch) plus a position. A jump pushes the origin and clears the forward list. Go Back pops the newest origin and puts the place it leaves on the forward list; Go Forward the reverse. If the text changed since, the position is only clamped to the text as it is now (no edit tracking); a column inside a character moves to its start. A closed tab is reopened when its file still exists or its scratch is still in the pool; an entry that cannot be reopened, or a scratch that was never written, is skipped. Messages: "Nothing to go back to" and "Nothing to go forward to".
8. Go Back and Go Forward are not blocked by a hover box; they close it.

## Completion: behavior chosen in Phase 4 work item 6 (not yet confirmed)

Where P4-15 and the owner's answers (automatic popup, Tab and Enter both accept) leave room. Code is in `internal/ui/completion.go` (popup, requests, keys, drawing) and `completion_logic.go` (filter, snippets, accept plan).

- **Asking.** A typed character schedules a request 50 ms later on the workspace clock (`App.NextDeadline` / `App.Tick` extend the workspace's, so the event loop wakes for it and tests drive it with the fake clock). Automatic requests need `[completion] auto = true`, a tab attached to a server, no read-only buffer, no selection, and the text (not an overlay, prompt or find bar) holding the focus. A word character asks once the word has 2 characters; a server trigger character asks at once (after the pause), with an empty word. Pasting never asks. "Code: Complete" (palette, `≡` menu under Language, no key yet) asks immediately, also on an empty word, and says why in the status line when it cannot (read-only, no server, no completions).
- **One in flight.** While a request is out, a newly scheduled one waits for it to return. Closing the popup (Esc, non-word character, no matches) counts as a new "epoch": answers to older requests are dropped. An answer is also dropped if the tab is no longer active, the cursor left the line or the word (its start changed), the line count or the text before the word changed, or something else took the focus.
- **Muted words.** After Esc, after accepting, and after a complete (not incomplete) list has no match, the popup does not open by itself again for the same word (same line and start) until a new word starts. Code: Complete still works.
- **Closing.** Esc (only closes), cursor leaves the word, a non-word character (which is typed), Left/Right/Home/End (which also move), a selection, a click outside, another tab, an overlay opening. Backspace re-filters; the popup closes when the word becomes empty, except when it was opened by hand or right after a trigger character (then it stays until the cursor goes before the word start).
- **Filtering and ranking.** The query of an item is the line text from the start of the item's replace range (if on the cursor's line, at or before the cursor) or else from the word start, to the cursor, matched with the palette matcher against FilterText or Label. Best score first, ties by SortText then Label; an empty query keeps server order (SortText, then Label). The list is re-filtered at every key; the server is asked again only when it said the list was incomplete (the old rows stay on screen meanwhile; the selection resets to the first row when the new answer arrives). 1 000 items take about 0.5 ms (`TestCompletionFilterPerformance`).
- **Kind letters.** `f` method, function, constructor; `v` field, variable, property; `t` class, interface, struct, enum, type parameter; `k` keyword; `m` module; `c` constant, enum member; `s` snippet; a space for the rest (text, unit, value, color, file, reference, folder, event, operator).
- **Popup look.** Grey rows (the inactive tab look), the selected row reversed, detail text dimmed (dim only on unselected rows: the selected row is plain reverse) and cut to 30 cells; label column as wide as the widest label (capped to the width), at most 10 rows, left edge at the word start (moved left to fit). Below the cursor line, or above when there are fewer rows below than above and the list does not fit. `↑` on the first row / `↓` on the last row when more rows exist.
- **Keys while open.** Up/Down wrap, PgUp/PgDn clamp and move a page, Tab and Enter (no modifiers) accept, Esc closes. Keys with modifiers go to the editor (Shift+arrows select, which closes the popup). Mouse: click a row accepts it, the wheel scrolls three rows, a click elsewhere closes it and is then handled as usual.
- **Accepting.** The item's text edit is applied with its range's start kept and its end moved by however much the cursor moved since the list was asked (typed text is replaced too, not kept); if the item has no edit, the word before the cursor is replaced by InsertText or Label. Text after the cursor is not replaced (VS Code's default "insert" mode) unless the server's range reaches over it. Additional edits (auto-imports) join the same `ReplaceRanges` call (one undo step, Ctrl+Z undoes both). They are applied when the text is unchanged since the answer, or when they lie on other lines, or on the cursor's line before the word; otherwise ALL additional edits are skipped and the status line says so. Additional edits that overlap each other or the main edit are skipped the same way. The cursor ends after the inserted text, or at the snippet's `$0` / first placeholder.
- **Snippets.** `snippetText` expands `$1`, `${1:default}` (nested), `${1|a,b|}` (first choice), variables (their default or nothing) and `\$ \} \\`; the cursor goes at `$0`, else at the first of the lowest-numbered tabstop. No linked placeholders or tabstop navigation (snippetSupport stays off).
- **Not built here.** Documentation shown beside the popup; commit characters; resolving items (`completionItem/resolve`); `completion.triggerKind` details beyond what the client library sends.


## Real-server tests and LSP crash test: choices in Phase 4 work item 8 (not yet confirmed)

- **Real servers run only on request.** `internal/app/lsp_real_test.go` runs when `PAD_REAL_LSP=1` and the server is on `PATH`; otherwise each test skips with the reason. CI runs them in a step named "real language servers" after the normal tests, on all three OSes, with `gopls@v0.24.0` and `basedpyright==1.39.10` (pinned; bump on purpose). basedpyright's pip package brings its own Node (`nodejs-wheel-binaries`), so no Node setup is needed.
- **Real tests use an empty settings file**, so they check what a user with no settings gets (built-in table, real `PATH`). Requests are retried for up to 120 s because a cold gopls can need a minute; the fake clock moves 60 ms per round so the 50 ms flush fires.
- **Python server order in the tests** follows the table: basedpyright, then pyright, then pylsp, whichever is on `PATH`.
- **Crash tests (`cmd/pad/crash_lsp_test.go`) are skipped under `-short`.** The test binary acts as the fake server (`PAD_FAKE_LSP=1` from a `settings.toml`); `TestMain` calls `lsptest.MaybeRunServer()`. New `lsptest.Config.PidFile` writes the server's pid so tests can check it by pid.
- **Killing PAD on Unix ends the server, not necessarily its helpers.** After SIGKILL nothing of PAD runs; the server (own process group) reads end-of-file on stdin and exits. A helper the server started that ignores end-of-file (the fake's sleeping child) survives; real helpers (`go list`, node workers) end by themselves. The test therefore checks the server on Unix and the whole tree only on Windows, where the job object kills it with PAD (written but not run on Windows locally; CI will show).
- **A hung server** costs at most the 500 ms quit budget (measured 505 ms); the test allows 2 s for slow CI.

## Spell checking: behavior chosen in Phase 4 work item 7 (not yet confirmed)

Word list
- SCOWL 2026.02.25 (`github.com/en-wl/wordlist`, tag `rel-2026.02.25`). The repository has no `final/` folder any more (SCOWLv2 builds its lists with a Python and SQLite pipeline), so `internal/spell/gen` reads the plain-text database `data/scowl-pre.txt` itself and never runs anything from the archive. Kept: size 60 and smaller, American spelling, variants up to "common variant", no possessives, abbreviations, prefixes, hyphenated or dotted entries. About 89 700 words (a little over the 50 000 to 80 000 target, because proper nouns at size 50 and 60 are included), 181 KB embedded, 8 ms to load; the binary grew by 277 KB (word list, spell code and Harper support together).
- Frequency rank is the SCOWL size (35, 40, 50, 60), with 25 for the words SCOWL tags `[]` at size 35 (its core list) and 30 for the hand-written technical words. It is coarse: suggestions break ties by edit kind (a swap first, so `teh` gives `the`), then rank, then first letter, then length.
- Technical words are a hand-written list in the generator (email, config, JSON, GitHub, macOS, ...).

Checking
- Case: a lower-case entry matches any capitalisation, a capitalised entry needs a capital, all capitals is accepted when the word exists in any case, other mixed case must match exactly. A possessive (`'s`, trailing `'`) is checked as its word. A typographic apostrophe counts as a plain one.
- A camelCase or snake_case run is checked whole first (so `macOS`, `GitHub`, `JavaScript` pass); if unknown it is split and the parts are checked, and only the unknown parts are underlined. Words with digits, under 3 letters or all capitals are skipped.
- Prose (checked in full): no extension, `.md .markdown .txt .text .rst .org .adoc`. Skipped inside prose: fenced blocks (``` or ~~~), inline code, link targets `](...)`, HTML tags, URLs, emails, paths, `@handles` and `#tags`. Indented code blocks are not recognised.
- Code (`check_code`): any file Chroma has a lexer for, except data formats (`.json .jsonl .csv .tsv .lock .sum .svg .map .log`): only Comment and String tokens. A string literal with no space in it (a key, an identifier, a format name) is skipped; backslash escapes in strings are skipped. The spell worker runs Chroma itself on its snapshot rather than reusing the highlighter's result (which belongs to the UI and may be at another version).
- Debounce: 300 ms after the text last changed, a first check at once, one worker per tab, results mapped through later edits by the Problems pipeline. Nothing over 4 MiB is checked.

Engine
- `off`, `builtin`, `harper` (Harper only; if `harper-ls` is missing the status line says so once and nothing is checked), `auto` (default: Harper when found, else built-in). The engine is looked at again on every Tick, so a settings change, "LSP: Restart Servers" after installing Harper, or Harper being given up on after repeated crashes switches engines without restarting PAD. Harper needs `[lsp] enabled` (it is a server); with LSP off, `auto` uses the built-in checker.

Personal dictionary
- `dictionary.txt` next to `settings.toml` (`PAD_CONFIG_DIR` honoured), sorted on write, atomic write, re-read on focus gain when its modified time or size changed. Add to Dictionary reads the newest file first and merges, so a hand edit is never overwritten. The word is added to the in-memory list at once and the file is written off the UI goroutine. A reload that started before an add never undoes it. "Ignore in This Session" is kept in memory only. Without a known config folder (no settings location) words are accepted for the session only, and the status line says so.

Harper
- Harper is a second attachment per tab (`Doc.lspX`, with its own document state and version) on a single `harper-ls` process for all tabs (its root is `<state>/lsp`, not a project). It is attached for every tab the built-in checker would check (prose, and code when `check_code`), in addition to the tab's own server. Code tabs need a language known to the server table (Harper needs the language id to find comments); other code tabs are not sent to Harper.
- Diagnostics: code `SpellCheck` becomes `ProblemSpelling` (dim straight underline, source `harper`); every other Harper diagnostic (grammar, style) becomes `ProblemInfo`. Neither is counted in the status line's errors and warnings, and Harper's output never reaches the language server's own diagnostics.
- Dictionary: harper-ls 3.3.0 reads one word per line from `userDictPath`, our file format as is. It asks for its configuration with an empty `workspace/configuration` item and expects `{"harper-ls": {...}}`, so PAD adds `harper-ls.userDictPath` to the options it hands over (unless `[lsp.harper] init_options` sets one). Harper reads the file only at start, so adding a word (or a hand edit) restarts the Harper process; its tabs are opened again by the manager. No gap, but the restart costs a moment.
- Suggestions: a `textDocument/codeAction` request for the word's range; every action that is a single text edit gives one replacement. Harper's own "add to dictionary" and "ignore" actions are not used: "Add to Dictionary" writes our file. With no Harper answer the built-in suggestions are shown.

Commands
- "Spelling: Suggestions...", "Spelling: Add to Dictionary", "Spelling: Ignore in This Session" in the palette and under Language in the menu. They act on the spelling problem at the cursor (or ending at it); otherwise the status line says "No spelling problem here". The suggestions list opens over the top rows of the text area, like the Go to Definition list, not next to the word; it holds up to 8 replacements, then the two actions. Enter on a replacement rewrites the word as one undo step; if the text changed since the list opened, nothing is replaced.
- The palette's full-list guard moved from 80 to 90 commands.
- No key bindings (palette and menu only, as P4-19 says for unconfirmed candidates).
