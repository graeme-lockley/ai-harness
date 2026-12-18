---
id: 74b3edb2-0c70-4ef6-9dfa-c14573065038
title: Card new and show
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Board snapshot and harness status.

Create cards in the store and read them back. `harness card new --board <id> --template <name>
[--from <file|->]` stores the card with a new GUID and places it in the entry column's `ready`.
A one-card read returns content and position. The first history event (card created) is
written. Seed cards in `.ai-harness/cards/` can then be loaded into the store.

Out of scope: `card edit`, template validation gates, starting work.

## Tasks

- [ ] Store schema: cards (content, board, column, sub-column, priority), history events
- [ ] `card new` sync path; GUID assignment; store write guarded by `seq`
- [ ] One-card query path; resolve unique GUID prefixes
- [ ] `harness card new` and a CLI verb for reading one card (add it to Conceptual **CLI**)
- [ ] `harness status` shows card counts per sub-column
- [ ] Load this repo's seed cards via `harness card new --from`

## Acceptance criteria

- A new card appears in the entry column's `ready` in `harness status`
- Reading a card by GUID prefix returns its content; an ambiguous prefix is refused
- A card-created history event is recorded
- Unknown board or template is refused with a structured error
- `./scripts/check-coverage.sh` passes at 100%
