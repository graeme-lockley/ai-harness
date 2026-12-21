---
id: cd12b57b-08ed-4c13-9db2-d29162bda64b
title: Land operator UX — dirty tree, git identity, down-migration
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: improvement
estimate: m
---

## Scope

Three operator-facing holes around land. Same land function, not a redesign.

1. **Untracked vs dirty index.** `?? coverage.out` failing a land is harsh. `.harness/` is already excluded. Treat untracked separately from a modified index: refuse a dirty index; warn or ignore untracked unless they would be committed. Document the rule in Technical design.
2. **Host identity errors.** A rebase that needs `user.name` / `user.email` fails as a generic rebase error. Surface “git identity not configured on the host” and point at host config (card 13 decision: identity is host-level, not per card).
3. **Down migration `land` → `publish`.** After a downgrade, an in-flight land is requeued as a command publish. Document it in Technical / migrations. If the plan finds that is unsafe, refuse downgrade while `runs.kind = land` is open instead of silently converting.
4. **Log field `sub_column`.** `INFO card restarted` logs `sub_column`, which is not in the Technical field list. Add it to the standard or drop it from the record. Same pass: confirm `tries` / `already` stay listed.

Out of scope: force-push; registry lock; interrupt-window tests (sibling cards).

## Context

- [`internal/gitclient/gitclient.go`](internal/gitclient/gitclient.go) `conflict` / dirty check / rebase.
- [`internal/store/migrations`](internal/store/migrations) `00006_land.sql`.
- [`docs/technical-design.md`](docs/technical-design.md) Server logging field list; Land.
- [`internal/cards/run.go`](internal/cards/run.go) restart log line.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A workspace with only untracked files that are not product (or a documented allow-list) does not fail land the same way a modified tracked file does; the rule is in Technical design and tested.
- Missing `user.name` produces a summary that says identity, not only “rebase failed”.
- Goose down from 6 is either documented as “open land becomes command publish” or refused; tests cover the chosen behaviour.
- Restart logs match the Technical field list.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Ignoring all untracked files can hide a generated `api.gen.go` the agent forgot to add; the plan must not create that hole.
- Refusing down-migration may strand operators on version 6; document the escape.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
