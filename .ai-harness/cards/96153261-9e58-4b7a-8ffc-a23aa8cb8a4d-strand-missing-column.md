---
id: 96153261-9e58-4b7a-8ffc-a23aa8cb8a4d
title: Strand cards whose board column disappeared
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: s
---

## Scope

Architecture: “If the card's column is **missing** from the loaded board, the coordinator **strands** it (no dispatch).”

`Ready` skips a missing column (`continue`) and never writes `stranded`. The card stays `ready` forever; operators see a healthy queue that never moves.

Out of scope: rematerialize on edit (next card); wake-all (later).

## Context

- `docs/architecture.md` Coordinator / Missing column.
- [`internal/cards/tick.go`](internal/cards/tick.go) `Ready` — `ok` false → `continue`.
- Store `SetState` already has `stranded`.
- Conceptual / Technical should name the verb if they do not.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A `ready` (and, if the plan includes it, `running`/`failed`) card whose column is gone becomes `stranded` with a summary that names the column.
- Reloading the board with the column restored does not auto-unstick unless the plan says so; document how an operator resumes.
- Tests for skip vs strand; logging fields per Technical (`WARN`/`INFO` as specified).
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Stranding `running` cards is a different recovery path (interrupt vs strand); plan must pick one.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
