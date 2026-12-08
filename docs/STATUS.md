# Project status and handoff

Last updated: 2026-12-07. Read this first when resuming; then `docs/decisions.md` and `docs/phase-4.md`.

## Where we are

**Phases 0 to 3 are done and merged to `main`** (Phase 1: 2026-11-25, #21; Phase 2: 2026-12-05, #39; Phase 3: 2026-12-07, #53, spec `docs/phase-3.md`, approved as D-68; D-69 to D-71 added during the phase). **Phase 4 (LSP) is in progress on branch `phase-4`: spec `docs/phase-4.md`, approved 2026-12-07 (D-73; spelling D-74, settings file D-75). Backlog of unconfirmed Phase 2/3 choices confirmed as D-72.**

| # | Phase 4 work item | State |
|---|---|---|
| 0 | Spec, D-72 to D-75, STATUS | Pushed to `phase-4` |
| 1 | Settings file, named pools | Merged (#54) |
| 2 | LSP protocol layer, fake server | Merged (#55) |
| 3 | Server manager, scratch mirrors, Show Servers | Merged (#56) |
| 4 | Diagnostics, Problems list | Merged (#57) |
| 5 | Hover, Go to Definition, Go Back | Merged (#58) |
| 6 | Completion | Merged (#59) |
| 7 | Spell checking (built-in, Harper) | Merged (#61) |
| 8 | Real-server CI, LSP crash test; Windows path fixes (short names, `c%3A` URIs) | Merged (#60) |
| 9 | Key check (D-76), key bindings, `docs/lsp.md`, README, STATUS | In review (#62) |

Owner's Mac has every table server installed except jdtls and csharp-ls (2026-12-07); Harper is installed too.

### Phase 4 acceptance criteria (`docs/phase-4.md`)

1. Go and Python in a file and a scratch: diagnostics, hover, definition, completion from the palette and keys: met by tests with the fake server and with real `gopls` and `basedpyright` in CI (`PAD_REAL_LSP=1`). Keys (D-76) checked by the owner in Ghostty, VS Code and Terminal.app; mock-terminal tests cover each key and alias. **Owner: dogfood both by hand.**
2. No server installed: Phase 3 behaviour plus a one-time hint; a hung or crashing server never delays typing or loses text: met (tests, `cmd/pad/crash_lsp_test.go`; quit with a hung server about 505 ms).
3. Spelling with nothing installed, suggestions, personal dictionary; Harper used when installed: met by tests (Harper by a fake server). **Owner: try with the real `harper-ls`.**
4. `settings.toml` overrides or adds a server, turns LSP or spelling off, defines named pools; a broken file never stops PAD: met (tests).
5. Other table languages by hand on macOS: **not done yet; owner's checklist below.** Java and C# best effort.
6. Every new action in the palette; performance targets; CI green on three OSes: met (#54 to #61 green on Windows, macOS and Ubuntu, including the real-server step).
7. Owner dogfoods for about a week: **pending.**

### Hand checks on macOS (owner)

For each language: open the sample as a file inside a small project (create the folder, add the marker file) and again pasted into a scratch with the language set (`Scratch: Set Language…`). Check: (1) a problem is underlined and listed (F8 moves to it); (2) Alt+K shows hover on a symbol; (3) F12 jumps to a definition and Alt+- comes back; (4) typing a few letters opens completion and Tab accepts. "LSP: Show Servers" tells you if the server is missing.

| Language | Project marker | Sample idea |
|---|---|---|
| Go, Python (gate) | `go.mod` / `pyproject.toml` | Go: `package main` with `func main() { x := 1 }` (unused variable); Python: `import os` unused plus `print(undefined_name)` |
| TS/JS | `package.json` | `const n: number = "a"; function f() {}; f(` |
| HTML | none | `<div><span></div>` and typing `<di` |
| CSS | none | `a { colr: red; }` and `a { col` |
| JSON | none | `{"a": 1,}` (trailing comma) |
| YAML | none | `a: [1, 2` (unclosed) |
| Bash | none | `echo $(` unclosed, `if [ -z $x ]` (quoting hint) |
| Markdown | none | two headings, a `[link](#heading)`; go to definition on the link |
| C/C++ | `compile_flags.txt` | `int main() { int x = "a"; }` |
| Rust | `Cargo.toml` (`cargo new`) | `fn main() { let x: i32 = "a"; }` |
| Lua | none | `local x = ; print(y)` |
| TOML | none | `a = ` and `[t` |
| Harper | none | a Markdown scratch with `teh quick brown fox` and `This are wrong` |
| Java, C# (optional) | `pom.xml` / `.csproj` | `class A { int x = "a"; }` |

Also: kill a server (`pkill gopls`) while typing and confirm PAD carries on; quit with a server running.

## Phase 3 record

Workflow: each work item is a small PR into `phase-3`, merged once CI is green on Windows, macOS and Ubuntu. Coding agents commit locally in their worktrees; the main session reviews, pushes and opens the PRs. Branches already pushed are updated with merge commits, not rebases (force-push is blocked by the auto-mode classifier); PRs are squash-merged. `phase-3` merges to `main` after owner review and dogfooding.

| # | Phase 3 work item | State |
|---|---|---|
| 1 | Watch open files: clean reload, `[changed on disk]`, Reload from Disk / Keep Mine; two-instance test (P3-1, P3-13) | Merged (#43) |
| 2 | Local history store, snapshot triggers, caps and pruning (P3-3 to P3-5) | Merged (#41) |
| 3 | Real-file autosave, per-pool toggle, crash test (P3-2) | Merged (#47) |
| 4 | Restore Previous Version overlay, Revert to Opened Version (P3-6) | Merged (#45) |
| 5 | Chroma highlighting, whole-text lexing off the UI goroutine (P3-7, D-69) | Merged (#44) |
| 6 | Editor, find bar and overlays draw inside a rect (P3-11) | Merged (#42) |
| 7 | Split panes with one shared tab list, session layout (P3-8) | Merged (#46) |
| 8 | Vertical tabs on the left or right (P3-10, D-66) | Merged (#50) |
| 9 | Pool indicator in the title and status line (P3-12) | Merged (#49) |
| 10 | Split keys checked in Ghostty, VS Code, Terminal.app (#48); Ctrl+] / Alt+O bound (D-70); README, keybindings, STATUS | Merged (#51) |
| 11 | Side tab list look after dogfooding: plain indented tabs, blue `▌` on the active one, `≡` set apart by a divider (D-71) | Merged (#52) |

**Acceptance criteria** (`docs/phase-3.md`):

1. External change to a real file never loses either version, autosave on or off: met (tests in `internal/app` watch and autosave suites, `TestTwoInstancesSameFile`, crash test `cmd/pad/crash_autosave_test.go`).
2. Restore Previous Version from this or an earlier session, as one undo step: met (tests).
3. Highlighting for Go, Python, JS/TS, JSON, YAML, Markdown, shell and C in files and scratches, never delaying typing: met (tests; 1 MiB of typical Go ~0.65 s off the UI goroutine, key to frame well under 16 ms).
4. Panes show different or the same buffer; layout restored after restart: met (tests).
5. Tabs on top, left or right by palette, `≡` menu and mouse; persisted: met (tests).
6. Two instances per D-24 / P3-13: met (tests).
7. Every new action in the palette; performance targets: met locally, CI timing step green (D-67 limits).
8. Owner dogfooding: done 2026-12-07, no issues; one visual request (the side tab list read as one grey slab and `≡` looked like a tab), fixed as D-71. Owner approved merging to `main` without more dogfooding.

Bugs found and fixed during the phase (from CI): history prune vs a first snapshot (meta.json), two instances drawing the same snapshot name, an order-sensitive reload test.

Implementation choices awaiting owner confirmation are in `docs/assumptions-and-open-questions.md` (Phase 2 and Phase 3 sections marked "not yet confirmed"). Worth a look first: a dirty buffer whose file changed on disk is not autosaved until you choose Reload or Keep Mine (P3-1 and P3-2 disagreed; P3-2 was followed); an unfocused pane's cursor is not shifted by edits above it in another pane.

### Phase 2 record

| # | Phase 2 work item | State |
|---|---|---|
| 1 | `internal/search`: find engine (plain, smart case, whole word, RE2 regex), replace planning, fuzz test | Merged (#22) |
| 2 | Pool: labels as subfolders (D-60), pins as `.pin` filename marker (D-61) | Merged (#24) |
| 3 | Mouse: click, Shift+click, drag, double-click, wheel, tab click/middle-click, View: Toggle Mouse | Merged (#26) |
| 3b | `≡` menu (D-62): dropdown + submenus from the command registry, F10, "Menu: Open" | Merged (#27) |
| 3c | Full line editing in prompts (D-55) | Merged (#23) |
| 3d | Ctrl+O folder picker with recents and path jump (D-64) | Merged (#28) |
| 4 | Find bar and replace in a buffer (Ctrl+F / Ctrl+R, Alt+C/W/R/A) | Merged (#29) |
| 5 | Go anywhere: listing cache, folder walk, ranking, `#label`, `:N`, Set Folder, Set Current Label | Merged (#30) |
| 5b | Ctrl+P ranking: multi-word queries, word-start preference | Merged (#32) |
| 6 | Search in pool and folder: results overlay, scopes, streaming, cancel | Merged (#33) |
| 7 | Replace across files with a preview; crash test for an interrupted apply | Merged (#34) |
| 8 | Label and pin commands (Scratch: Set Label…, Toggle Pin) | Merged (#31) |
| 9 | Docs (README, keybindings, STATUS); CI: run for `phase-*` (#25), timing tests in their own step | Merged (#25, #35, #38) |

**Acceptance criteria** (`docs/phase-2.md`):

1. Go anywhere, 3 000 scratches: **met as restated by D-65** (owner, 2026-11-26). Up to 4 letters of a word unique to the title: first result 93%. Two remembered words, up to 3 letters each: first 96%, top 3 100%. `TestAcceptanceCriterion1` guards these.
2. Find/replace in a buffer with options; Replace All is one undo step: met (tests).
3. Search across pool and folder, skips, never blocks typing: met (tests).
4. Replace across files: preview first, nothing written on cancel, files changed since the search skipped (size + content hash), interrupted apply leaves only complete files: met (unit tests + `TestReplaceCrashRecovery`).
5. Labels and pins as plain folders and filenames, ranked first: met (tests).
6. Mouse and `≡` menu in mock-terminal tests; mouse can be turned off: met.
7. Every new action in the palette; performance targets: met. CI timing step (run alone): go anywhere ~10–32 ms per keystroke over 5 000 scratches + 20 000 files (limit 50 ms); search first result ~20–35 ms, full search up to 1.6 s for a regex on CI runners (limit 2 s).
8. Owner dogfooding: done 2026-12-05, no issues; one request (vertical tabs) scheduled for Phase 3 (D-66).

## Phase 0 summary

## Key findings

- **Keys:** Terminal.app is legacy (Ctrl+H/I/M/[ merge with Backspace/Tab/Enter/Esc); Ctrl+Shift+letter, Ctrl+arrows, Ctrl+Tab, F11 never arrive on macOS. Keymap draft updated: Replace is Ctrl+R; tab switching is palette-first until a key is confirmed.
- **Atomic save:** temp + fsync + rename never left a partial file in 1000 kills locally and 300 in iCloud Drive; the naive control did (10 of 100). fsync costs ~8 ms per save on macOS. Stale temp files must be swept on start. CI: 0 partial files in 1000 kills on Windows, Ubuntu and macOS. On Windows any open handle blocks `os.Rename`; POSIX-semantics rename replaces the file instantly when the holder allows delete, so use it first. No iCloud conflict copies from rapid single-machine saves.
- **Clipboard:** tcell's clipboard is OSC 52 only (all OSes), caps replies at 64 KiB, and `HasClipboard()` is unreliable. Preliminary: native tools locally, OSC 52 write over SSH, internal fallback.
- **tcell v3 quirks:** Ctrl+letter arrives as `KeyCtrlX` in legacy mode but as rune + `ModCtrl` in enhanced mode; Shift+Tab is `KeyBacktab` vs Tab + Shift likewise; kitty protocol sends key-release events (`Pressed()==false`) to ignore.

## Next steps

1. Owner: review and merge the open Phase 4 PRs into `phase-4` (items 5 to 9).
2. Owner: the macOS hand checks above, then dogfood for about a week.
3. Owner: confirm the "not yet confirmed" Phase 4 sections in `docs/assumptions-and-open-questions.md` (settings file, protocol layer, server manager, diagnostics, hover and definition, completion, real-server tests, spelling), so they can be promoted to decisions; then merge `phase-4` to `main` and update CLAUDE.md's phase line.

## Open questions still pending

Key bindings for Phase 4 are decided (D-76). Still open: whether Go Forward, Problems: Show and the LSP commands should get keys later; Linux terminals and other Windows terminals (macOS: D-31, Windows Terminal: D-50); themes; the optional `pad` CLI; self-update and telemetry; which later settings are per pool (D-75 made the file); release channels.

## Environment notes

- Pushing from Claude Code: SSH has no key loaded there, so push over HTTPS with gh's credentials (token has the `workflow` scope):
  `git -c credential.helper= -c credential.helper='!gh auth git-credential' push https://github.com/tilleti/pad.git <branch>`
- Agent worktrees live in `.claude/worktrees/` (git-ignored); they may start from an old commit, so briefs tell agents which local branch to base on. Agents cannot fetch or push there; the main session pushes their branches.
- CI: timing tests (`*Performance`) skip in the main test step when `CI` is set and run alone in a "performance" step with `PAD_PERF=1`; they always run locally unless `-short`.

- Go 1.27.4 on the owner's Mac; Claude Code can build, run and test directly. No Docker/`container` installed, so Linux and Windows come from CI.
- Spike logs and result files (`keyinput-*`, `clipboard-*`) and root-level binaries (`/bin/`, `/keyinput`, ...) are git-ignored.
- Agent cost approach: Opus plans, reviews and writes judgment docs; Sonnet writes code and tests; Haiku does mechanical runs and edits.
