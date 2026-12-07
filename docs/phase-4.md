# Phase 4 spec: LSP

Status: **approved 2026-12-07** (D-73; spelling D-74, settings D-75). Roadmap reference: `docs/roadmap.md` (Phase 4). `docs/decisions.md` is authoritative; where this spec and a decision disagree, the decision wins.

## Goal

Code and prose get the help a modern editor gives: problems underlined as you type, hover information, go to definition and completion for many languages, and spell checking, in real files and in scratches alike. Nothing about it may slow typing, delay startup or put text at risk: language servers are helpers that can be missing, slow or crash, and PAD carries on.

## Owner answers already given (2026-12-07, before this draft)

1. **Backlog.** Every Phase 2 and Phase 3 section marked "not yet confirmed" in `assumptions-and-open-questions.md` is confirmed as built (to be recorded as D-72), including the two STATUS flags (a dirty file changed on disk is not autosaved until Reload or Keep Mine; an unfocused pane's cursor is not shifted by edits in another pane).
2. **Languages** (open question 6): a wide built-in server table; **Go and Python gate the phase** (must work in a file and a scratch); the rest are checked by hand; Java and C# are best effort.
3. **Spelling** (changes D-49): a **built-in** pure-Go spell checker by default; **Harper** (`harper-ls`) is used instead when it is installed.
4. **Settings file** (open question 8): **TOML** (one dependency, BurntSushi/toml: MIT, pure Go, no further dependencies, about +185 KB on a 7.6 MB binary); **global, with per-pool sections**.

## Already in place

- Scratches are real files with an extension (`Scratch: Set Language…` changes it); Chroma picks the highlighter by extension (P3-7).
- The workspace results channel for work done off the UI goroutine (highlighting, search, history), and the fake clock for timing tests.
- `prefs.json` per pool in local state for settings PAD writes itself (tab position, autosave for files, mouse).
- Overlays and pickers drawn inside a rectangle (P3-11); the palette, `≡` menu and status line.
- Chroma token classes per line, so comments and strings can be found without a server.

## Scope

1. **Settings file** (open question 8): hand-edited TOML, global plus per-pool sections, and named pools (the P3-12 follow-up).
2. **LSP client**: talks to external language servers over stdin/stdout.
3. **Server table**: about a dozen languages, found on `PATH`, overridable in settings.
4. **Diagnostics**: errors and warnings underlined, counted, listed, stepped through.
5. **Hover** and **go to definition** (with Go Back).
6. **Completion**.
7. **Spell checking**: built in; Harper when found.

## Out of scope for Phase 4

Installing or downloading language servers (open question 7 territory); formatting, rename, code actions, signature help, find references, semantic tokens, inlay hints, call hierarchy (all later candidates; the client is built so they are small additions); multi-root workspaces; a debugger (DAP); grammar checking beyond what Harper does; spell checking in languages other than English; editing the settings file through a UI.

## Proposals

### Settings file

| # | Topic | Proposal | Why |
|---|---|---|---|
| P4-1 | Settings file | `settings.toml` in the OS config folder: `os.UserConfigDir()/pad/` (macOS `~/Library/Application Support/pad/`, Windows `%AppData%\pad\`, Linux `$XDG_CONFIG_HOME/pad/` or `~/.config/pad/`). Hand-edited; **PAD reads it and never writes it**, so comments and layout survive. Missing file = all defaults. Settings PAD itself toggles (tab position, mouse, autosave for files, search folder, current label) stay in `prefs.json`; the settings file holds what you set by hand. "Settings: Open Settings File" (palette and `≡` menu) opens it in a tab, creating it first with a commented template that lists every setting and its default. It is re-read when saved from PAD and on focus gain. A parse error keeps the previous (or default) settings and shows `settings.toml line 4: …` in the status line; it never stops PAD from starting | OQ8; hand-edited files must not be rewritten by the program; the config folder is per machine, which suits server paths |
| P4-2 | Per-pool sections and named pools | `[pool.<name>]` defines a named pool: `path = "~/work-pool"` plus any section to override for that pool (`[pool.work.lsp.python]`, `[pool.work.spell]`). `pad --pool work` (and `PAD_POOL=work`) use the named pool's path; a value with a path separator or `~` stays a path as today. A pool given by path that equals a named pool's path also gets that pool's overrides. The pool indicator (P3-12) shows the pool's name instead of its folder name when it has one. Overrides replace values key by key (a pool's `command` replaces the global one; tables merge) | Owner answer 4; finishes the named-pools follow-up from P3-12 with the same mechanism |
| P4-3 | Settings in Phase 4 | `[lsp] enabled` (default true); `[lsp.<language>]`: `enabled`, `command` (list: program and arguments), `extensions`, `root_markers`, `init_options` (a table passed to the server as-is), `env`. A `[lsp.<name>]` for a language not in the table adds it (needs `command` and `extensions`). `[spell] engine = "auto" \| "builtin" \| "harper" \| "off"` (default `auto`), `[spell] check_code = true` (comments and strings in code). `[completion] auto = true` (P4-15). Unknown keys are reported once in the status line and ignored | Smallest useful set; the template documents it |

### LSP client

| # | Topic | Proposal | Why |
|---|---|---|---|
| P4-4 | Protocol layer | `internal/lsp`: JSON-RPC 2.0 over stdio with `Content-Length` framing, written on the standard library (no LSP or JSON-RPC dependency); hand-written types for only the messages used. Requests have ids, timeouts and cancellation (`$/cancelRequest`); server-to-client requests PAD does not support get a "method not found" reply, `workspace/configuration` gets the `init_options` table, `window/showMessage` goes to the status line, `window/logMessage` to the log. No terminal imports, testable alone | Small surface; avoids a dependency for a few hundred lines; keeps the core UI-agnostic (AGENTS.md) |
| P4-5 | Positions | The buffer is UTF-8. PAD offers `utf-8` and `utf-16` in `general.positionEncodings` (LSP 3.17) and converts when the server picks `utf-16` (or does not answer, the protocol default). Conversion is per line and only for the lines a message touches | Most servers still use UTF-16; a wrong column is the most common LSP client bug |
| P4-6 | Document sync | `didOpen` when a tab of that language is opened or restored (and the server is running), `didChange` with incremental ranges built from the buffer's edits (full text when the server only accepts full sync), `didSave` after every save including autosave, `didClose` when the tab closes. Changes are queued and sent off the UI goroutine; a burst of keys is coalesced into one `didChange` at most every 50 ms. A buffer over 10 MiB, or a read-only one, is not sent | Typing must never wait on a pipe; coalescing keeps chatty servers fed without flooding them |
| P4-7 | Server processes | One process per (server, project root). Started lazily: when the first tab that needs it is shown, after the first frame (startup time unchanged). Stopped 60 s after its last document closes, and on quit. On quit PAD saves first (invariant 1), then sends `shutdown` and `exit` and kills whatever is left after 500 ms; quitting never waits longer. On Windows the process is put in a job object so its children die with it. stderr and `logMessage` go to `<state>/lsp/<server>.log` (capped at 1 MiB, one rotation). A crash restarts the server up to 3 times in 5 minutes, re-opening its documents; after that the status line says "gopls stopped (crashed 3 times)" and "LSP: Restart Servers" brings it back | Servers are unreliable helpers; none of their failures may reach the text or the UI loop |
| P4-8 | Project root | Walk up from the file's folder to the first folder containing one of the server's `root_markers` (Go: `go.work`, `go.mod`; Python: `pyproject.toml`, `setup.py`, `setup.cfg`, `requirements.txt`, `.git`; TS/JS: `tsconfig.json`, `jsconfig.json`, `package.json`; Rust: `Cargo.toml`; C/C++: `compile_commands.json`, `compile_flags.txt`, `.git`; and so on, in the table). No marker: the file's own folder. The root is sent as `rootUri` and a single workspace folder | Matches what the servers expect; no workspace concept is needed (D-24 keeps "layout only") |
| P4-9 | Scratches | A scratch is shown to the server through a **mirror**: `<state>/lsp/scratch/<id>/<id><ext>` (a copy written when the server starts and after each save; its text while open always comes from the buffer via `didOpen`/`didChange`). Each scratch is its own one-file project. Locations the server returns inside a mirror map back to the scratch's tab. Mirrors are removed when the scratch is deleted and swept at startup for scratches that no longer exist | All scratches share one folder, so in place `gopls` would treat every `.go` scratch as one package ("main redeclared"), and other servers would mix unrelated scratches. Machine-local (invariant 5) |
| P4-10 | Server table | Built in, per language: extensions, language id, candidate commands (first found on `PATH` wins), root markers, install hint per OS. Starting list: **Go** `gopls`; **Python** `basedpyright-langserver --stdio`, `pyright-langserver --stdio`, `pylsp`; **TypeScript/JavaScript** `typescript-language-server --stdio`; **HTML, CSS, JSON** `vscode-html-language-server`, `vscode-css-language-server`, `vscode-json-language-server` (each `--stdio`); **YAML** `yaml-language-server --stdio`; **Bash** `bash-language-server start`; **Markdown** `marksman server`; **C/C++** `clangd`; **Rust** `rust-analyzer`; **Lua** `lua-language-server`; **TOML** `taplo lsp stdio`; **Java** `jdtls` (best effort); **C#** `csharp-ls` (best effort). A missing server is not an error: highlighting still works, and the status line says once per session per language "No Python language server (LSP: Show Servers)" | Owner answer 2; first-found-wins covers the common alternatives without settings |
| P4-11 | LSP: Show Servers | An overlay listing each language: the command found (or "not found" and the install hint for this OS, e.g. `brew install basedpyright`), whether it is running, for which roots, and its last error. Enter on a row opens its log. Also "LSP: Restart Servers" and "LSP: Toggle for This Tab" (off for one tab until it is reopened) | The one place to answer "why is there no completion?" |

### Features

| # | Topic | Proposal | Why |
|---|---|---|---|
| P4-12 | Diagnostics | From `publishDiagnostics` (and pull diagnostics when that is all a server offers). Drawn as an underline under the range: curly where the terminal supports it, straight otherwise; colour by severity (error red, warning yellow, info and hint dim; spelling see P4-17). Find matches and selection draw over them. The status line shows counts `✖2 ⚠5` for the active tab and the message of the diagnostic under the cursor (cut to fit). Diagnostics are mapped through edits made since they arrived, so they stay on the right text until the server re-sends them. "Problems: Show" opens a list (same style as search results) of the active tab's diagnostics, or all open tabs' with Alt+S; Enter jumps. "Problems: Next" and "Problems: Previous" move the cursor (key candidates in P4-19) | Visible without a gutter, which PAD does not have; one list for code and spelling problems |
| P4-13 | Hover | "Code: Show Hover" shows the server's hover for the cursor position in a box next to the cursor (below, or above when there is no room), at most 60 % of the text area's height, wrapped to its width. Markdown is shown as text with code blocks highlighted by Chroma and the rest plain (no rendering of tables or links). Up/Down/PgUp/PgDn scroll it; any other key closes it and is then handled normally; Esc only closes | On demand only: hover on mouse rest needs pointer-motion reporting, which not all terminals send |
| P4-14 | Go to definition | "Code: Go to Definition" opens the target (switches to its tab if open, else opens it as a file tab) with the cursor on it. Several results: a small picker (`path:line` and the line's text). Targets inside a scratch mirror open the scratch. Targets in read-only locations (Go module cache, GOROOT, `site-packages`, `node_modules`) open normally; a file that is not writable opens read-only as today. "Code: Go Back" and "Code: Go Forward" walk a per-instance list of the last 50 jump origins (machine-local, not saved) | The common navigation pair; Go Back makes a jump safe to try |
| P4-15 | Completion | Automatic by default: after an identifier character once at least 2 characters of the word are typed, or right after a server trigger character (`.` for most languages), with a 50 ms pause; "Code: Complete" asks at any time. The popup lists at most 10 rows below (or above) the cursor: label, kind letter (`f` function, `v` variable, `t` type, `k` keyword…), and detail dimmed. PAD filters and re-ranks the server's list itself as you type (same matcher as the palette), asking the server again only when the list was marked incomplete. Up/Down move, **Tab or Enter accept**, Esc closes, typing a non-word character closes it and types it. Snippets are asked off (`snippetSupport: false`); a snippet that arrives anyway is inserted with its placeholders replaced by their default text. Additional edits (auto-imports) are applied in the same undo step. `[completion] auto = false` makes it on-demand only | Owner question 1 below confirms automatic vs on demand |
| P4-16 | Built-in spell checker | `internal/spell`: an embedded en_US word list from SCOWL (the source of hunspell's en_US; permissive licence) of about 50 000 words plus common technical words, compressed into the binary (a few hundred KB). Checked: Markdown, plain text and scratches with no or a prose extension in full, except code spans and blocks, URLs and paths; in code (`check_code`), comments and strings found by the Chroma token classes. Words are split at camelCase and snake_case boundaries; all-caps words, words with digits and words under 3 letters are skipped. Checking runs off the UI goroutine after edits (debounced like highlighting). Suggestions by edit distance (up to 2) ranked by word frequency. "Spelling: Suggestions…" opens a picker at the cursor's word; "Spelling: Add to Dictionary" adds it to the personal word list (P4-18); "Spelling: Ignore in This Session" | Owner answer 3: works with nothing installed |
| P4-17 | Harper | With `engine = "auto"` and `harper-ls` on `PATH`, Harper is run as one more language server (for every buffer the built-in checker would check), and the built-in checker is not used. Harper's spelling and grammar diagnostics and its code actions for fixes appear in the same places (underline, Problems, "Spelling: Suggestions…"). Spelling problems from either engine are drawn with a dim straight underline, so they are easy to tell from code errors. "Add to Dictionary" writes to the same personal list; it is passed to Harper as its user dictionary | Owner answer 3; one UI whichever engine runs |
| P4-18 | Personal dictionary | `dictionary.txt` (one word per line, UTF-8, sorted on write, atomic write as invariant 2) **in the config folder next to `settings.toml`**: one list per machine, shared by every pool. Hand-editable; re-read on change | See owner question 2 |
| P4-19 | Keys | Palette and `≡` menu (new "Code" submenu) always (invariant 6). Key candidates, to be checked with the spike 1 key tester on Ghostty, VS Code and Terminal.app (and Windows Terminal) before binding, as P3-9 was: **Completion** Ctrl+Space (also sent as Ctrl+@ / NUL by legacy terminals; macOS may use it for input sources); **Go to Definition** F12 or Alt+D; **Go Back** Alt+B is taken by word movement, so Alt+- or Alt+,; **Hover** Alt+K or Alt+H; **Next/Previous Problem** F8 / Shift+F8 or Alt+E. Unconfirmed candidates stay palette-only | D-22, D-32; the split-key check showed guesses fail |

## Performance targets (D-67: these limits locally, twice them on CI)

- Typing with a language server running: key to drawn frame under 16 ms (nothing on the UI goroutine waits on a server).
- Startup: no change (servers start after the first frame).
- Completion: popup drawn within one frame of the server's answer; re-filtering 1 000 items per keystroke under 5 ms.
- Spell check of a 1 MiB Markdown file under 300 ms, off the UI goroutine; a 10 KB file under 10 ms.
- Quit: never more than 500 ms extra because of servers.
- Binary size: the word list and TOML together add under 1 MB.

## Testing

- **Fake server**: a small Go language server used only by tests (the test binary re-runs itself as the server when an environment variable is set, a common Go idiom), scripted per test: answers, delays, crashes, malformed messages, UTF-16 positions.
- **Unit tests**: framing and JSON-RPC (partial reads, large messages, cancellation, timeouts); UTF-8/UTF-16 conversion with wide and astral characters; sync property test (random edits; the fake server rebuilds the text from `didChange` and it must equal the buffer); diagnostic mapping through edits; root detection; scratch mirror paths and mapping back; settings parsing, per-pool merge, named pools, errors; spell tokenizer, suggestions and dictionary; server restart limits with the fake clock.
- **Mock-terminal UI tests**: diagnostics underline and status counts; Problems list and Next/Previous; hover box placement and scrolling; go to definition into another file and into a scratch, then Go Back; completion popup, filtering, accept with Tab and Enter, auto-import edit as one undo step; spelling suggestions and Add to Dictionary; "LSP: Show Servers" with a missing server.
- **Real servers in CI**: `gopls` (installed with `go install` in the workflow) on all three OSes: open a Go file and a Go scratch with an error, see the diagnostic, hover, definition, completion. `basedpyright` (pip) the same for Python where it installs cleanly; otherwise Python is checked by hand.
- **Crash test**: kill the language server mid-typing and kill PAD while a server is running: text is never lost, a relaunch restores it, and no server process is left behind.
- **By hand on the owner's Mac** (listed in STATUS): TS/JS, HTML/CSS/JSON, YAML, Bash, Markdown, C/C++, Rust, Lua, TOML, Harper; Java and C# if installed.

## Acceptance criteria

1. Go and Python: in a file inside a project and in a scratch, diagnostics appear as you type, hover and go to definition work, and completion inserts the chosen item; all from the palette and the chosen keys.
2. With no language server installed, PAD behaves exactly as in Phase 3 apart from a one-time hint per language; with a server that hangs or crashes, typing is never delayed and no text is lost.
3. Spell checking works with nothing installed (prose files, scratches, code comments and strings), offers suggestions and a personal dictionary; with Harper installed, Harper is used instead.
4. `settings.toml` can override or add a server, turn LSP or spelling off, and define named pools with their own overrides; a broken settings file never stops PAD from starting.
5. The other table languages are checked by hand on macOS and the results recorded in STATUS (Java and C#: best effort).
6. Every new action is in the palette (invariant 6); performance targets met; CI green on Windows, macOS and Ubuntu.
7. Owner dogfoods for about a week.

## Work breakdown (one small PR each, into branch `phase-4`)

| # | PR | Depends on | Agent |
|---|---|---|---|
| 0 | Docs: D-72 (backlog confirmed), D-73+ (this spec's answers), STATUS | spec approved | Haiku |
| 1 | `internal/config`: `settings.toml` (TOML dependency, `docs/tech.md` entry), defaults template, per-pool merge, named pools and `--pool name`, reload, error reporting, "Settings: Open Settings File" | 0 | Sonnet |
| 2 | `internal/lsp` protocol: framing, JSON-RPC, types, position encodings, document sync, fake test server | 0 | Sonnet (Opus reviews closely) |
| 3 | Server manager: table, `PATH` lookup, roots, scratch mirrors, lifecycle, crash restart, logs, quit, Windows job object; "LSP: Show Servers", "Restart Servers", "Toggle for This Tab" | 1, 2 | Sonnet (Opus reviews closely) |
| 4 | Diagnostics: underline drawing, status counts and message, mapping through edits, Problems list, Next/Previous | 3 | Sonnet |
| 5 | Hover box; Go to Definition, Go Back/Forward, multiple-result picker | 3 | Sonnet |
| 6 | Completion popup, filtering, accept, additional edits, auto trigger and setting | 3 | Sonnet |
| 7 | `internal/spell`: word list, tokenizer, suggestions, dictionary; diagnostics hookup; Spelling commands; Harper switch | 1, 4 | Sonnet |
| 8 | CI with real `gopls` (and `basedpyright`); LSP crash test | 4, 5, 6 | Sonnet |
| 9 | Key check (spike 1 tool) and bindings; `docs/lsp.md` (install table per OS); README, keybindings, STATUS | all | Haiku |

PRs 1 and 2 run in parallel first; then 3; then 4, 5 and 6 in parallel; then 7 and 8; then 9. Opus reviews every PR before it is pushed.

## Owner answers (2026-12-07)

All four as proposed: automatic completion; dictionary in the config folder; Tab and Enter accept; underline plus status line, no marker column.

### Questions as asked

1. **Completion (P4-15):** automatic popup as you type (with `[completion] auto = false` to turn it off), or only on a key / palette command? Proposed: automatic.
2. **Personal dictionary (P4-18):** in the config folder (one per machine, shared by all pools; proposed), or in the pool (synced with the pool, separate for work and personal)?
3. **Accept key (P4-15):** Tab and Enter both accept (proposed), or Tab only (so Enter always makes a new line)?
4. **Diagnostics display (P4-12):** underline plus the status line (proposed), or also a one-column marker at the left edge of lines with problems (costs a column in every pane)?
