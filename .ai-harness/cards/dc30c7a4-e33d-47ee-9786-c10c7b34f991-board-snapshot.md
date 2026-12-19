---
id: dc30c7a4-e33d-47ee-9786-c10c7b34f991
title: Board snapshot and harness status
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Server logging standard.

Parse and validate board definitions, and serve a read-only board snapshot: columns,
sub-columns (`ready`, `doing`, `done`, `published`), WIP limits, and the `closed` holding
column. `harness status` prints it. No cards yet, so every sub-column is empty.

This is the first board-domain path, so it settles the OpenAPI code generator and the generated
`api/` layout (Technical design open topic).

Out of scope: card counts beyond zero, full/starved signals, predicates.

## Tasks

- [x] Board YAML model and validation (ids, `entry`, `wip` required with an action, `wip: unlimited`)
- [x] `harness.yaml` parsing; boards served in priority order; unknown keys rejected
- [x] Choose OpenAPI codegen tool; generate `api/` types and the CLI client
- [x] Generated code checked in CI against the spec; `*.gen.go` excluded from coverage
- [x] Board snapshot path in `openapi.yaml` (`GET /boards`, including `closed` and `stranded`)
- [x] Boards cached at registration and after each pull; `board loaded` / `board invalid` logged
- [x] `harness status` renders boards and columns (`--json` for the raw snapshot)
- [x] Tests: valid board, missing `wip`, unknown `entry`, duplicate column ids

## Acceptance criteria

- `harness status` shows the `build` board from this repo with its four columns and WIP limits
- Invalid board definitions are reported per board without crashing the server
- Codegen decision recorded in Technical design
- `./scripts/check-coverage.sh` passes at 100%
