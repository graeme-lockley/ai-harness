---
id: dc30c7a4-e33d-47ee-9786-c10c7b34f991
title: Board snapshot and harness status
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Store foundation and project registration.

Parse and validate board definitions, and serve a read-only board snapshot: columns,
sub-columns (`ready`, `doing`, `done`, `published`), WIP limits, and the `closed` holding
column. `harness status` prints it. No cards yet, so every sub-column is empty.

This is the first board-domain path, so it settles the OpenAPI code generator and the generated
`api/` layout (Technical design open topic).

Out of scope: card counts beyond zero, full/starved signals, predicates.

## Tasks

- [ ] Board YAML model and validation (ids, `entry`, `wip` required with an action, `wip: unlimited`)
- [ ] Choose OpenAPI codegen tool; generate `api/` types and the CLI client
- [ ] Board snapshot path in `openapi.yaml`
- [ ] `harness status` renders boards and columns
- [ ] Tests: valid board, missing `wip`, unknown `entry`, duplicate column ids

## Acceptance criteria

- `harness status` shows the `build` board from this repo with its four columns and WIP limits
- Invalid board definitions are reported per board without crashing the server
- Codegen decision recorded in Technical design
- `./scripts/check-coverage.sh` passes at 100%
