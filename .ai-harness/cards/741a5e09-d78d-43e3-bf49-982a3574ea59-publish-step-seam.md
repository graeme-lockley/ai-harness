---
id: 741a5e09-d78d-43e3-bf49-982a3574ea59
title: One publish step and one land kind
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: refactor
estimate: m
---

## Scope

Behaviour stays the same. Collapse the seams land introduced:

1. `Column.PublishCommand()` / `PublishLand()` are duplicated in `commandStep`, `NeedsWorkspace`, and `NextMove`. One `Column.PublishStep() (Step, bool)` is the seam.
2. Three `land` kinds: `board.Land`, `cards.KindLand` (alias), `execute.KindLand` (string). Dispatch maps step kind → job kind again after `commandStep` already chose it. One string, one mapping.
3. `execute.Git` returns `gitclient.Landing`. The executor should own the result type (or a local struct). `cmd/server`'s `git` interface embedding both `gitclient.Git` and `execute.Git` is a redundant `Clone`.
4. Land still walks the command/agent prepare path (writes `card.md`, sets `HARNESS_*`, reads `output.json`). A land uses none of that. Skip harvest/env for `KindLand`.
5. Tiny: `strings.Join(strings.Split(…, "\n"), ", ")` twice in `gitclient.go`. `Job` is a grab-bag; do not split it in this card unless the plan shows it is free.

Out of scope: changing land evidence, retry, or restart (other cards); adding `park`/`move`.

## Context

- [`internal/board/flow.go`](internal/board/flow.go) `PublishCommand`, `PublishLand`, `NeedsWorkspace`.
- [`internal/cards/run.go`](internal/cards/run.go) `commandStep`.
- [`internal/coordinator/coordinator.go`](internal/coordinator/coordinator.go) `NextMove`.
- [`internal/execute/execute.go`](internal/execute/execute.go) `Git`, `Job`, `runLand`.
- [`cmd/server/main.go`](cmd/server/main.go) `git` interface.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- Call sites of `PublishCommand` / `PublishLand` go through one method.
- Tests still cover command publish, keep, and land; no behaviour change except skipped harvest on land (assert env/files are not required).
- `execute` does not mention `gitclient.Landing` in its exported Git interface.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Skipping harvest on land must not drop facts already on the card.
- A shared `land` string must not collide with a command named `land`.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
