---
id: 0595c339-68ab-4a6b-9ff2-6d757fd54aac
title: Agents and log follow
board: build
priority: normal
template: story
created_at: 2026-12-20T15:56:00Z
---

## Scope

Builds on: Pi runner and agent actions.

`harness agents` lists the agent slots and the card each holds. `harness agents set <N>`
resizes the pool (lowering it burns down; no run is killed) and saves N to `server.yaml`.
`harness logs <agent|card>` prints a run log, and `-f` follows it live. The agents stream and
the log-follow channel are added to `asyncapi.yaml`.

Out of scope: park/interrupt, history queries.

## Tasks

- [ ] `harness agents` and the sync query behind it
- [ ] `harness agents set <N>`, persisted as `agents:` in `server.yaml` (`--agents` overrides at start)
- [ ] Agents stream channel in `asyncapi.yaml`
- [ ] Log follow channel in `asyncapi.yaml`; `harness logs <agent|card> [-f]`
- [ ] Tests

## Acceptance criteria

- `harness agents set` takes effect on the next start and survives a restart
- `harness logs <card> -f` follows the run log live
- Go coverage stays at 100%
