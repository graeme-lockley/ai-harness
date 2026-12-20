---
id: 5a3cab41-09c1-40b1-a3d7-ccb1d16990cb
title: Board stream over WebSocket
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Card requirements gate.

The first async channel (ADR-0001). Clients subscribe over WebSocket and receive board changes
— positions (including `draft`), facts, flags — as the store changes. Catch-up is a sync snapshot followed by the
stream. A `harness status --watch` (or equivalent) client proves it end to end.

Out of scope: agents stream, log follow, resume tokens.

## Tasks

- [ ] Board stream channel and message payloads in `asyncapi.yaml`
- [ ] Server-side publish on store changes; per-subscriber fan-out
- [ ] Snapshot-then-stream catch-up
- [ ] CLI watch mode
- [ ] Tests with an in-process WebSocket client; disconnect and slow-consumer handling

## Acceptance criteria

- A subscribed client sees a card move without polling
- A client that reconnects gets a fresh snapshot, then live changes
- A slow or dead subscriber does not block the coordinator loop
- `./scripts/check-coverage.sh` passes at 100%
