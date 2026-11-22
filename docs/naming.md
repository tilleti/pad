# Naming

**Decided (D-13):** the name is **PAD**, expanded as **Put Anything Down**. Binary name `pad`.

## Why

Short, easy to type, says what it is, and the expansion captures the scratch-first idea. Other candidates (coined words, acronyms) were discussed but PAD felt right.

## Things to check before any public release

- `pad` availability on package channels: winget IDs are publisher-qualified; Homebrew can ship from your own tap; Scoop likewise. Not verified.
- Near-names in the same space: `padz`, `wtpad`. Not blocking, but worth a search before publishing.
- A `pad` command may clash with other tools on a given machine; the install docs should mention it.

## Names ruled out in discussion

`jot` (a BSD utility ships with macOS); `scratch`, `cairn`, `tuck` (crowded).
