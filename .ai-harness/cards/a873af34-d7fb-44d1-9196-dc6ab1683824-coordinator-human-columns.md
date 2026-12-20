---
id: a873af34-d7fb-44d1-9196-dc6ab1683824
title: Coordinator loop with human columns
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Card new and show.

Run the coordinator loop for boards whose columns use only `human` actions. Cards move
`ready → doing → done → published` and are pulled into the next column's `ready` under WIP.
`harness answer <card> --pass|--fail --note ... [--fact k=v]` resolves the human step.
Selection follows Conceptual: rank (further right, then nearer the top), `high` priority,
board priority, and WIP gating entry: submitting into a full entry column is refused with
`column_full`. The loop runs slowly with per-project backoff and is woken by known changes;
state changes are serialised through the card resource's verbs. `--fail` is refused until
failed/restart exist.

Out of scope: workspaces, git, agents, commands, predicates, failed/restart.

## Tasks

- [x] Coordinator loop goroutine calling domain resources (Technical concurrency model)
- [x] `start` for human columns (no agent slot needed)
- [x] `answer` sync path and CLI; facts recorded on the card
- [x] `publish: keep` and pull into the default serial `next`; `closed` after the last column
- [x] WIP counts all four sub-columns; full columns hold cards in `published`
- [x] `harness reorder <card> --top|--up|--down`
- [x] History events for each transition
- [x] Table-driven tests for selection order and WIP blocking

## Acceptance criteria

- A card on a two-column human board can be answered through to `closed`
- A full column keeps upstream cards waiting in `published` until room appears
- `high` priority is selected first but never bypasses WIP
- `harness status` reflects every transition
- `./scripts/check-coverage.sh` passes at 100%
