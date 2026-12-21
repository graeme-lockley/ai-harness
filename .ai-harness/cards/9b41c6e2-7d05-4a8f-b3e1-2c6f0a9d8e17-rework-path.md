---
id: 9b41c6e2-7d05-4a8f-b3e1-2c6f0a9d8e17
title: Send a failed release or review back to the column that can fix it
board: build
priority: high
template: story
created_at: 2026-12-21T14:55:00Z
kind: gap
estimate: l
---

## Scope

Found running card `78f5bd1d`. A failure in a column whose action cannot change the thing it
judges is a dead end:

- `harness answer --fail` on the human action in `release` counts an attempt and marks the card
  **failed in `release`** (`failAttempt` in `internal/cards/flow.go`). `restart` brings it back to
  `release`, not `plan`. The planner never sees the note.
- A failed `quality` card gate in `review` counts attempts in `review`. Review cannot commit, so
  a retry sees the same diff and gives the same verdict; the card ends failed in `review` with
  no way back to `build`.

The only recovery today is a human hand-editing the card and the branch. The board already has
the shape for this — `next` rows with `when` — but `Board.Next` skips every row with a `when`
("until predicates are interpreted").

This card makes rework a first-class move: a failed `release` returns the card to `plan` and a
failed `review` returns it to `build`, carrying the human note / review verdict into the card so
the next run acts on it. The plan decides the mechanism (interpret `when: "{{facts.rework}}"`,
a `rework:` key on a column, or `answer --fail` routing) and must update Conceptual first if the
mechanism is a new rule.

Out of scope: `park` / `interrupt` / `move` as general verbs; `llm` gates.

## Context

- `internal/board/board.go` `Next` (rows with `when` skipped); `internal/board/flow.go`.
- `internal/cards/flow.go` `Answer`, `failAttempt`; `internal/cards/check.go` card-gate failure.
- `internal/coordinator/coordinator.go` `NextMove`.
- `docs/conceptual-design.md` Failure table, `next`/predicates; `docs/architecture.md` coordinator.
- `.ai-harness/boards/build.board.yaml` would gain the rework edges once the product supports them.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- `harness answer <card> --fail --note …` in `release` moves the card to `plan`'s ready with the note visible in the card body (or a fact the plan prompt reads); attempts in `plan` are not exhausted by earlier runs.
- A failed review quality gate moves the card to `build`'s ready with the Review verdict on the card; the build prompt is told to address it.
- A rework loop is bounded (no infinite plan↔release or build↔review cycle); the bound and what happens at it are specified and tested.
- Conceptual, Architecture, Technical and OpenAPI agree with the mechanism.
- `.ai-harness/boards/build.board.yaml` uses it; `TestParseBoard_ThisRepo` still passes.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Re-entering `build` binds a workspace from `origin/<facts.branch>`; review notes must say whether the builder amends or adds commits (never rewrite pushed history silently).
- Interpreting `when` predicates generally is a larger change than a dedicated rework edge; the plan should pick the smallest rule Conceptual can state.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
