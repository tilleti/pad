# Vision

## Problem

Most terminal editors assume every buffer eventually becomes a file: open, edit, save, close. Real work is messier. You paste a log, jot a SQL fragment, sketch an idea, keep a command you will need again. VS Code and Windows Notepad handle this well with untitled tabs that survive restarts. Terminal editors mostly do not, so people fall back to Notepad, a browser tab, or a temp file they forget about.

PAD is for people who live in a terminal and want that behavior there.

## Thesis

> Every thought deserves a place to land, but not every thought deserves a filename.

PAD is a scratch pad that can also open files. Scratch is first-class: it is created instantly, saved continuously, restored automatically, searchable, and promotable to a real file when it earns one.

## Who it is for

A developer who works in the terminal across Windows, macOS and Linux, already uses Obsidian for long-lived notes and VS Code as the GUI editor, and wants a fast capture-and-edit tool that stays out of the way.

## Principles

1. **Put anything down.** Capture never asks for a name, a place, or a save.
2. **Nothing is lost.** Scratches always autosave, writes are atomic, and local history can restore earlier versions.
3. **One global pool.** Context comes from optional labels and search, not from forcing a choice of container at capture time.
4. **Plain files underneath.** The pool is a folder of text files that any tool can read and any sync tool can carry.
5. **Familiar keys.** GUI-style, modeless, with a command palette. Every action is reachable without special key combinations.
6. **Small on purpose.** No extensions, marketplace, git, AI agents or built-in terminal.
7. **Terminal-native, cross-platform.** A TUI, one static binary, Windows, macOS and Linux.

## What PAD is not

Not a PKM (Obsidian already does that), not a VS Code replacement, not an IDE. It borrows the useful editor features (tabs, splits, highlighting, search, LSP) so that scratch work and real files can live side by side.

## Success criteria (proposed, not yet confirmed)

Reaching for PAD becomes the instinctive move for "I need somewhere to put this" instead of Notepad, a browser tab, or a temp file; and no text is ever lost.
