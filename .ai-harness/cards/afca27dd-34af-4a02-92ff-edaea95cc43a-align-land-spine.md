---
id: afca27dd-34af-4a02-92ff-edaea95cc43a
title: Align land restart and on-main evidence with the spec spine
board: build
priority: high
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: l
---

## Scope

Builds on: Land onto main (`e89145ba`).

Card 13 implemented interview answers (fail land at once; `restart` of a card failed in `done` stays in `done`; evidence = branch-tip ancestry) **without updating Conceptual or Architecture first**. Those documents still say:

- Publish fails → retry the publish only (Conceptual Failure table).
- `restart` returns the card to `ready` and releases workspace and slot (invariant 17, CLI, OpenAPI `restartCard`).
- On-`main` evidence is a **commit identity** (`facts.sha`) reachable from `main`; “ancestry of an arbitrary branch tip alone is not the rule” (Architecture).

The code also publishes a card whose `facts.branch` has **no commits beyond `main`** (already-landed false positive) and never writes `facts.sha`.

This card must **choose one spine** and make code + Conceptual + Architecture + Technical + OpenAPI say the same thing. Preferred unless planning finds a hole: **keep the land behaviour** (fail-at-once, restart-in-done, ancestor check) **and update the spine**, **and** record `facts.sha`, **and** refuse already-landed unless that sha is a commit this land (or a previous land of this card) pushed.

Out of scope: implementing `park`/`interrupt`/`move`; pull-before-each-pass; force-push (other cards).

## Context

- `docs/conceptual-design.md` Failure, Recovery table, invariant 17, CLI restart paragraph.
- `docs/architecture.md` On-`main` evidence.
- `docs/technical-design.md` Land / On-`main` evidence / Card verbs (already describes the new behaviour).
- `docs/api/openapi.yaml` `restartCard` description; `docs/api/README.md`.
- `internal/cards/run.go` Complete (KindLand), Restart (`inDone`), Requeue.
- `internal/gitclient` / `internal/execute` ancestor of branch tip; `res.Facts` not set on land (build prompt now asks for `facts.sha`; land still does not).

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- Conceptual, Architecture, Technical, OpenAPI, and `harness restart` usage describe the **same** restart and on-`main` rule as the code.
- A successful land writes `facts.sha` (the tip).
- A branch that is already an ancestor of `origin/main` **without** that tip being this card's work does not publish the card as landed (empty-branch / forgotten commit is a fail with evidence).
- Open-decision rows that Technical has settled are removed or marked settled in Conceptual.
- `./scripts/check-coverage.sh` passes at 100% if Go changes.

## Risks

- Changing Conceptual invariant 17 is load-bearing; the plan must quote the new text.
- Restart-in-done dead-end (no `facts.branch`) is the next card; this card only makes the docs honest and the already-landed check real.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
