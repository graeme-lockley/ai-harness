# Runner protocol (server ↔ Pi wrapper)

Normative **wire** between the Go **server** and the **TypeScript Pi runner**. This is **not**
the client API ([`docs/api/`](../api/)). Clients never speak this protocol.

Binding: [ADR-0006](../adr/0006-typescript-pi-runner-wire.md). Conceptual: runner wrapper (inv 14).

## Role

```
client ──docs/api──► server (Go) ──docs/runner (WS)──► runner (TS, spawned) ──► Pi
                         │                                    │
                         └──────── store / board ─────────────┘
                              (runner does not write the store)
```

The server **spawns** a runner process for a Pi run. The runner is not a daemon: it starts with
the run, **connects back** to the server over **WebSocket**, speaks this protocol for the life
of the run, and exits on completion or kill.

A **project session** ([ADR-0009](../adr/0009-project-sessions.md)) uses the same runner in
**interactive** mode: further `prompt` / abort after the first turn, a Pi session file under
`runs/<project>/session/`, no `output_schema`. Those messages drop in when the session slice is
built — this tree stays the shipped one-shot catalog until then.

## Sync and async

Same split as the client API, on one runner WebSocket:

| Mode | Meaning | Messages |
|---|---|---|
| **Sync** | Request/response correlated by id, answered with `ack` | `run` and `cancel` (server → runner), `result` (runner → server) |
| **Async** | Pushed events, no 1:1 reply required | `ready`, `pi_event` (one Pi RPC record), `pi_stderr` (runner → server) |

This is more moving parts than “spawn and read stdout,” but it matches how Pi actually runs:
streaming events plus a final structured outcome, with server-initiated interrupt.

## Transport

**WebSocket**, runner dials the server (localhost callback): `GET /runner` on the server's
listener, from `HARNESS_RUNNER_URL`, with `Authorization: Bearer $HARNESS_RUNNER_TOKEN`. The token
is made for one run, works for one connection and dies with the run; anything else gets 401. The
path is not part of the client API.

## Layout

```
docs/runner/
├── README.md        # this file
└── protocol.yaml    # envelope + sync/async message registry — grow by slice
```

Absent message types are not implemented. No empty stubs for future Pi features.

## Dropping in a message

1. Decide **sync** vs **async** for that message.
2. Add it under the right section in `protocol.yaml`.
3. Implement in the TypeScript runner and the Go spawn/session code together.

## Implementation

- **Runner:** [`runner/`](../../runner/) (Bun). `src/session.ts` speaks this protocol and
  `src/pi.ts` drives `pi --mode rpc`. `bun test` holds it to 100% coverage; `scripts/build.sh`
  compiles it to `bin/harness-runner`.
- **Server:** `internal/runner` (the hub at `/runner`, spawn, log rendering, budget) and
  `internal/execute` (prompt and result). Technical design rows **Agent runs** and **Runner
  protocol** hold the rules.

## Status

First run messages in place: one Pi run per runner, with result, cancel and Pi's event stream.
