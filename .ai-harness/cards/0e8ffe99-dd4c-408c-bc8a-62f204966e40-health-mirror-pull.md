---
id: 0e8ffe99-dd4c-408c-bc8a-62f204966e40
title: Show a failing land-time mirror pull on /health without marking the project error
board: build
priority: normal
template: story
created_at: 2026-12-21T15:18:36Z
kind: gap
estimate: m
---

## Scope

Accepted as a risk by card `44ef354d`. A pull of `repos/<project>/` that fails at land time is
now reported to the land run only (`reload(…, recordPull=false)`), so the project stays
`state: serving`. That was the right fix for a slow pull, but a mirror that is **genuinely
broken** — auth revoked, remote moved, disk full — is now invisible in `GET /health` and
`/boards` until the next startup or registration refresh. The only signals are
`WARN pull failed` and failed land runs.

Make a land-time pull failure visible on the project without making the project `state: error`:
e.g. a separate per-project mirror status (last pull time, last pull error) on the health/board
project view, cleared by the next successful pull. The plan decides the shape; this is a wire
change, so OpenAPI moves first and the generated code with it.

Out of scope: retrying the pull, changing `MirrorPullTimeout`, the coordinator's pull before
every pass (card `7a5bb174`), and the land timeout wording (card `89a8193c`).

## Context

- [`internal/project/registry.go`](internal/project/registry.go) `Refresh` / `reload` and its
  `recordPull` fork; `r.errs` drives `state: error`.
- `internal/server` health and board handlers that render the project's `state` / `error`.
- `docs/api/openapi.yaml` project schema (`Project`, health); `docs/technical-design.md`
  **Health semantics** row, which now states this degradation as a known risk.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- After a land-time pull failure, the project still reports `state: serving`, and its mirror
  status shows the failure (when, and the error message without credentials).
- The next successful pull of that project clears the mirror failure.
- Startup/registration failures still show as `state: error`, unchanged.
- OpenAPI, generated code and Technical design agree with the code.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

…
