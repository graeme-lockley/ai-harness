---
id: a1c3e8f0-2b7d-4c91-9e44-6f0d1a2b3c4d
title: Align card_events kinds with Architecture's frozen minimum
board: build
priority: normal
template: story
created_at: 2026-12-21T09:30:00Z
kind: gap
estimate: s
---

## Scope

Architecture froze a minimum event set that includes `allocation`, `facts`, and `intent`. History query is later, but events are already written. Today `card_events` records `created`, `content`, `transition`, `answer`, `reorder`, `run`, `failed`, `restart` — not those three names.

This card must make the written kinds and Architecture say the same thing: either emit `allocation` / `facts` / `intent` (mapped from today's rows, or in addition), or amend Architecture's frozen minimum to the kinds the store actually has, with a sentence on how land's write-ahead intent is represented (`run` row vs `intent` event).

Out of scope: implementing `GET` history; changing land behaviour.

## Context

- `docs/architecture.md` Events / frozen minimum (`allocation`, `facts`, `intent`).
- [`internal/cards`](internal/cards) `addEvents` / event type strings.
- Technical design Card storage / `card_events`.
- Land uses the `runs` row as write-ahead intent; that may be the `intent` Architecture named.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- Architecture's event list and `card_events.kind` values match, including how land intent is recorded.
- If new kinds are written, existing tests that list kinds are updated; no silent rename of old rows without a migration note.
- `./scripts/check-coverage.sh` passes at 100% if Go changes.

## Risks

- Renaming kinds breaks anyone who already queried the store (only this dogfood so far). Prefer additive kinds plus docs if unsure.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
