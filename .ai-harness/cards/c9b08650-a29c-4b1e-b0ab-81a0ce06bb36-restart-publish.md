---
id: c9b08650-a29c-4b1e-b0ab-81a0ce06bb36
title: Restart of a failed publish must not dead-end or disagree with requeue
board: build
priority: high
template: story
created_at: 2026-12-21T09:30:00Z
kind: defect
estimate: m
---

## Scope

Builds on: Land onto main (`e89145ba`); spine card (`afca27dd`) for the documented restart rule.

Today:

- `Restart` of a card **failed in `done`** stays in `done`, keeps workspace and **agent slot**, retries only the publish. There is no way to set `facts.branch` or send the card to `ready`. A land that failed with “no card branch” or a missing git identity fails forever.
- `Requeue` of an interrupted **command** publish still sends the card to `ready` (reruns the action). An interrupted **land** stays in `done`. Same user-facing verb family, two policies.

This card must:

1. Match the spine card's chosen restart rule.
2. Give a failed-in-done card an escape (restart-to-ready, or allow facts on restart, or both).
3. Make Requeue and Restart agree for command publish vs land.
4. Stop holding an **agent slot** through a publish retry that does not run Pi (keep the workspace).

Out of scope: `park`/`interrupt`/`move` as new verbs unless the plan proves restart-to-ready is not enough.

## Context

- [`internal/cards/run.go`](internal/cards/run.go) `Restart` (`inDone`), `Requeue` (`f.kind == KindLand`).
- Conceptual invariant 17: failed card holds the slot until restart; restart used to release it.
- Land does not need a slot; holding N through a human conflict-fix starves the pool.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A land that failed because `facts.branch` is missing can be unblocked without SQL (restart-to-ready or facts on restart), then eventually land or be replanned.
- Requeue vs Restart for a command publish is documented and tested as one policy.
- A card failed in `done` waiting for a land retry does not hold an agent slot.
- Tests cover both land and command publish.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Releasing the slot on failed-in-done weakens “failed card holds the line” if the spine card kept invariant 17 literally; the plan must update that sentence.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
