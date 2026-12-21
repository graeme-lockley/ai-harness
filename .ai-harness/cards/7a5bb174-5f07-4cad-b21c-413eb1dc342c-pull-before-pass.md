---
id: 7a5bb174-5f07-4cad-b21c-413eb1dc342c
title: Pull origin/main before every dispatch pass
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: m
---

## Scope

Architecture: “Each dispatch tick, after `Refresh`, the coordinator **pulls `origin/main`** … A card whose `integration: branch` is **already an ancestor** of `origin/main` is **already-landed**.”

Today `tick` only `Refresh`es clones (fetch+pull of the **tracked** branch of `repos/<id>`), then `List` + `Ready`. There is **no** per-card `origin/main` ancestor check. Already-landed is only inside `gitclient.Land` when a **land** action runs.

Without a pull-before-pass, a card waiting in land after a peer published can sit until its own land runs; a later column can bind a workspace from a stale `origin/<branch>`.

Out of scope: force-push; registry lock (sibling card); land `facts.sha` (spine card).

## Context

- `docs/architecture.md` Coordinator, Workspaces, On-`main` evidence.
- [`internal/cards/tick.go`](internal/cards/tick.go) `tick`.
- [`internal/project/registry.go`](internal/project/registry.go) `Refresh`.
- Land already-landed: [`internal/gitclient/gitclient.go`](internal/gitclient/gitclient.go).

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- Every coordinator pass that may dispatch a land (or any keep-publish that needs a fresh `origin/main`) sees a current `origin/main` for that project.
- A card whose integration branch is already on `main` is completed as already-landed **without** pushing, matching Architecture.
- Tests: fake registry + git; no extra pull when the project is in error (define behaviour).
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Pulling every tick on many projects is latency; may be “pull if a land is ready” rather than always.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
