# Roadmap

Build order agreed in D-28. Work one phase at a time. Each phase gets a short spec with acceptance criteria before agents start, and about a week of dogfooding afterwards. Scope inside each phase is a proposal; the order is the decision.

## Phase 0: Spikes (throwaway code)

Answer the risky questions before building on them.

1. **Key-input tester** that prints what each key combination sends, run on Windows Terminal, macOS Terminal/iTerm2 and a few Linux terminals. Output: the real keymap.
2. **Atomic save and file watching**: temp+rename, including Windows rename-over-open-file behavior; watcher reliability on a synced folder.
3. **Clipboard**: native tools versus the terminal's clipboard escape sequence (OSC 52), including over SSH.

*Done when:* each spike has a short written result in `docs/` and the keymap draft is updated.

## Phase 1: A notepad that never loses anything

Go skeleton and CI on all three OSes; pool as an object; text editing core (cursor, selection, undo, clipboard); Ctrl+N creates a scratch; autosave; session restore; tabs; Save As; open files; F1 command palette.

Dogfooding fixes (D-45 to D-47): tab styling and a gap under the tab bar; soft word wrap; delete a scratch to trash.

*Done when:* type into a scratch, kill the process mid-typing, relaunch, and the text and tabs are back; same on all three OSes in CI; unit tests for buffer, pool and store.

## Phase 2: Find anything

Ctrl+P go-anywhere; find and replace in a buffer; basic mouse support and the menu-bar decision (D-48); search across scratches and a chosen folder; project labels; pinning.

*Done when:* any scratch from a pool of a few thousand is reachable in under a few keystrokes; replace across files shows a preview before applying.

## Phase 3: Real files, comfortably

Chroma highlighting; the autosave-real-files setting; conflict copies; local history with "Restore previous version"; split panes; vertical tabs on the left or right, after split panes (D-66); the pool flag for work/personal; the multi-instance rule.

*Done when:* editing a real file with autosave on, then changing it externally, never loses either version; two instances on one pool behave per D-24.

## Phase 4: LSP

Diagnostics, hover, go-to-definition, completion for a wide table of languages, Go and Python first (D-73); built-in spell checking, Harper when installed (D-74); the settings file (D-75). Spec: `docs/phase-4.md`. Scratches are real files with extensions, so they get this too.

*Done when:* the first chosen language works in both a file and a scratch.

## Phase 5: Polish

Retention and trash, themes, packaging (winget, Homebrew tap, Scoop), documentation.

## Optional

A tiny `pad new / ls / search` CLI over the same pool; FTS5 index; tree-sitter. Not scheduled.

## Agent workflow

- Short spec per phase with acceptance criteria.
- Non-goals list kept in `AGENTS.md`.
- Unit tests for buffer and storage; scripted terminal tests in CI on all three OSes; a crash test every phase.
- Review diffs, not just outcomes; dogfood daily.
