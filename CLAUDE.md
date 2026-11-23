# CLAUDE.md

@AGENTS.md

## Session start checklist

0. Read `docs/STATUS.md` first: current state, findings and next steps.
1. Read `README.md`, then `docs/decisions.md` (source of truth), then `docs/roadmap.md`.
2. Anything in `docs/assumptions-and-open-questions.md` is NOT decided. If a task depends on one, ask; do not silently decide.
3. Anything in `docs/archive/` is provenance only. Never treat it as a requirement.
4. Work only on the current roadmap phase. Current phase: **Phase 0 (spikes; spec in `docs/spikes/phase-0.md`; all three tools built, awaiting owner tests and CI). Phase 1 spec drafted in `docs/phase-1.md`, not approved**. Update this line when the phase changes.

## Project state

- Design phase complete. Phase 0 in progress on branch `phase-0`: key-input spike partly done (see `docs/STATUS.md`). No production code yet; no CI.
- License: MIT (see `LICENSE`).
- Owner is comfortable with Python and basic programming, not a Go expert: explain non-obvious Go idioms briefly in PR descriptions.

## Conventions

- Record new design choices in `docs/assumptions-and-open-questions.md`; promote to `docs/decisions.md` only after the owner confirms (new D-xx ID, dated).
- Phase 0 code is throwaway: keep it under `spikes/`, and write each result up in `docs/spikes/<name>.md`.
- Commit small and often; never commit secrets or machine-local state.
