---
id: 3859ac85-915e-4863-9b2a-80d90c3ac7cb
title: Bring CLI help, API README, and harness-server docs in line with the product
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: m
---

## Scope

Docs and CLI strings that contradict the running product (excluding land restart/`facts.sha`, which is the spine card):

- `docs/api/README.md` vs OpenAPI (missing paths, stale request shapes).
- `docs/README.md` still saying API “domain TBD” and runner “messages TBD” if those docs now exist.
- Conceptual open-decisions still listing on-`main` checks, freshen commands, and `seq` as open when Technical has settled them (spine card owns the land/restart rows; this card owns the rest).
- ADR-0002 still saying `workspaces/<project>/<card>/` (now pooled `wsN`, ADR-0003).
- Technical leftover: “Do not block … on … land.”
- `cmd/harness` usage: verbs that exist vs documented; Technical names `harness server` but only `cmd/server` / `harness-server` exists.
- Architecture/Technical mentions of `llm` gates as if they ran; they are not `Workable`.
- Examples in `.ai-harness/` README vs `build.board.yaml`.

Out of scope: implementing `llm` gates; implementing missing verbs (`park`, `interrupt`, `move`, history); land spine text (spine card); `sub_column` log field (operator-UX card).

## Context

- `docs/api/README.md`, `docs/api/openapi.yaml`.
- `cmd/harness`, `cmd/server`.
- `docs/architecture.md` Gates; `internal/board` Workable kinds.
- `.ai-harness/README.md` after the delivery-path change.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A new operator following CLI `-h` and `docs/api/README.md` can hit every shipped endpoint with the right body.
- Architecture does not claim the coordinator runs `llm` gates unless code does.
- Examples match `build.board.yaml`.
- No behaviour change except help text / docs unless a flag name is wrong.

## Risks

- Do not “fix” OpenAPI by inventing endpoints; delete or mark as future.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
