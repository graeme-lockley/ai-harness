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
resizes the pool live and saves N as `agents:` in `server.yaml`: raising it frees slots at once;
lowering it burns down — running cards keep their slots and run to completion, and new starts
wait until fewer than N are held. An explicit `--agents` wins at start, and `set` says so when
the server was started with one. `harness logs <slot|card>` prints a run log (a bare number is a
slot; `--card` forces a card), and `-f` follows one run from its start and exits 0 when it ends.
The agents stream and the log-follow channel are added to `asyncapi.yaml`.

Out of scope: park/interrupt, history queries.

## Tasks

- [x] `GET /agents` and `harness agents [--json]`: the `/health` `agents` view
- [x] `PUT /agents` and `harness agents set <N>`: live, saved as `agents:` in `server.yaml` with
  comments kept; `--agents` wins at start, noted in the reply
- [x] Agents stream (`/ws/agents`): the whole pool on connect and on every change; in `asyncapi.yaml`
- [x] `GET /logs` (bounded read) and `harness logs <slot|card> [--card]`
- [x] Log follow (`/ws/logs`) and `harness logs -f`: from the run's start to an `end` message; in `asyncapi.yaml`
- [x] Technical design: Server config, Agent pool, Agent slots, Agents stream, Run logs, logging
- [x] Tests, including end-to-end resize with burn-down and restart, the agents stream and a log follow

## Acceptance criteria

- `harness agents set` takes effect at once and survives a restart
- Lowering the pool stops nothing that is running
- `harness logs <card> -f` follows the run log live and exits when the run ends
- `./scripts/check-coverage.sh` passes at 100%
