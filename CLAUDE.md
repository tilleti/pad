# CLAUDE.md

@AGENTS.md

## Session start checklist

0. Read `docs/STATUS.md` first: current state, findings and next steps.
1. Read `README.md`, then `docs/decisions.md` (source of truth), then `docs/roadmap.md`.
2. Anything in `docs/assumptions-and-open-questions.md` is NOT decided. If a task depends on one, ask; do not silently decide.
3. Anything in `docs/archive/` is provenance only. Never treat it as a requirement.
4. Work only on the current roadmap phase. Current phase: **Phase 3 (spec in `docs/phase-3.md`, draft awaiting owner approval; work on branch `phase-3`)**. Update this line when the phase changes.

## Project state

- Phase 0 done (2026-11-22); Phase 1 merged to `main` (2026-11-25); Phase 2 merged to `main` (2026-12-05). Phase 3 on branch `phase-3`: each work item is a small PR into `phase-3`; `phase-3` merges to `main` after owner review at the end of the phase. No Phase 3 code until the spec is approved.
- License: MIT (see `LICENSE`).
- Owner is comfortable with Python and basic programming, not a Go expert: explain non-obvious Go idioms briefly in PR descriptions.

## Conventions

- Record new design choices in `docs/assumptions-and-open-questions.md`; promote to `docs/decisions.md` only after the owner confirms (new D-xx ID, dated).
- Phase 0 code is throwaway: keep it under `spikes/`, and write each result up in `docs/spikes/<name>.md`.
- Commit small and often; never commit secrets or machine-local state.
