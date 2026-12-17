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

## Sync and async

Same split as the client API, on one runner WebSocket:

| Mode | Meaning | Examples (when added) |
|---|---|---|
| **Sync** | Request/response correlated by id | Accept run / return structured result; cancel → ack |
| **Async** | Pushed events, no 1:1 reply required | Pi event stream (liveness, tokens, log lines) |

This is more moving parts than “spawn and read stdout,” but it matches how Pi actually runs:
streaming events plus a final structured outcome, with server-initiated interrupt.

## Transport

**WebSocket**, runner dials the server (localhost callback). Endpoint path, port, and run-scoped
credentials are Technical design; they must not collide with client AsyncAPI channels in a way
that exposes runner control to clients.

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

## Status

Framework only. First run messages TBD with the first Pi slice.
