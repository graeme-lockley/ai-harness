---
id: 43da7e2c-588e-4bfe-98a8-84cd2400eb21
title: Rematerialize the workspace when a running card is edited
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: m
---

## Scope

Architecture: “**PATCH** of a **running** card's markdown **rematerializes** the workspace (the next agent turn sees the edit).”

`PATCH /cards/{id}` updates the store and does not touch `Workspace.Write`. The bound clone keeps the old `HARNESS_CARD`.

Out of scope: strand missing column; wake-all.

## Context

- `docs/architecture.md` Cards / PATCH.
- [`internal/server/server.go`](internal/server/server.go) `PatchCard`.
- [`internal/workspace`](internal/workspace) `Write` / bind.
- Coordinator already writes the card at dispatch; this is the **in-flight** edit.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- PATCH of markdown on a `running` card with a bound workspace updates the file the agent reads on the next turn (same path as `HARNESS_CARD`).
- PATCH of a card with no workspace is store-only (no error).
- Concurrent dispatch vs PATCH is defined (lock, or last-write-wins with a test).
- Tests with a fake or temp workspace.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Writing while Pi has the file open can race; document “next turn” and maybe a generation counter.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
