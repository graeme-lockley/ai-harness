---
id: 3395102f-1355-45d7-8c8d-7ca7130b75a6
title: Interrupt-window tests for land, not SQL theatre
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: improvement
estimate: m
---

## Scope

The e2e “interrupted land” plants a finished land then rewrites SQL. That does not prove the write-ahead intent around a real kill.

Add tests that actually interrupt:

- kill during rebase (workspace left with `rebase-merge`; restart must abort and continue or fail cleanly)
- kill after a successful push, before `Complete` / `Refresh`
- empty branch / `facts.branch` missing
- a `+` force-shaped name (depends on git-safety card `78f5bd1d` if that has not landed; skip or xfail until it has)
- timeout abort wording (`timed out after`, not `signal: killed`)

Prefer seams (`context` cancel, fake git, short timeout) over live `kill`. Do not weaken existing tests.

Out of scope: implementing the force-push fix or registry unlock (those cards); only test the windows, and file a failing test first when the product is still wrong.

## Context

- [`cmd/server/land_test.go`](cmd/server/land_test.go) interrupted land.
- [`internal/gitclient/gitclient_test.go`](internal/gitclient/gitclient_test.go).
- [`internal/execute/execute.go`](internal/execute/execute.go) `runLand`.
- Card 13 promised these windows; the suite fakes completion instead.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- Each window above has a test whose failure mode is the interrupt, not a pre-written `done` row.
- Restart after kill-during-rebase does not require a human to `rebase --abort` unless the product documents that.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Flakes if tests wait on real time; use cancellable contexts and fakes.
- If git-safety has not landed, the `+` case documents the current hole rather than hiding it.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
