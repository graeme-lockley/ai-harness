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

A **board session** ([ADR-0009](../adr/0009-project-sessions.md)) uses the same runner in
**interactive** mode (`HARNESS_RUNNER_MODE=session`): the server sends `session` instead of
`run`, then further `prompt` / `abort` / `command` messages against the same live Pi, and
`end` when it is done. Sessions are keyed by `(project, board)`: Pi keeps that board's
conversation under `session_dir` (`runs/<owner>/<repo>/boards/<board>/session/pi`, legacy
`runs/<owner>/<repo>/session/` untouched) and resumes it when the server asks. `cwd` is that
board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`, shared with the
files API); the runner refuses a missing, non-directory or non-clone workspace before spawning Pi, and the
child environment carries `HARNESS_PROJECT` and `HARNESS_BOARD` (any inherited `HARNESS_BOARD`
is stripped and the spec board appended). In session mode the runner never sends `result` on its
own; an unexpected Pi exit is reported as `exited`.

## Sync and async

Same split as the client API, on one runner WebSocket:

| Mode | Meaning | Messages |
|---|---|---|
| **Sync** | Request/response correlated by id, answered with `ack` | one-shot `run` and `cancel`; session `session`, `prompt`, `abort`, `command`, `end` (server → runner); one-shot `result` (runner → server) |
| **Async** | Pushed events, no 1:1 reply required | `ready`, `pi_event` (one Pi RPC record), `pi_stderr`, `command_result` (answers a `command` by id) and `exited` (runner → server) |

One-shot `run` carries `prompt`, optional `model`, `cwd`, optional `skills` and optional `deployed_skills`.
Pi always runs with `--no-skills`; when `skills` is present and non-empty the runner passes exactly one
`--skill <entry>` per entry verbatim and ignores deployed and workspace discovery. Otherwise it
passes deployed `deployed_skills` entries first in payload order, skipping `harness-session`,
duplicate names and names shadowed by a workspace skill (workspace copies win name clashes),
then discovers each `.pi/skills/<name>` directory except `harness-session` and passes
`--skill .pi/skills/<name>` in name order.

In session mode the server sends `session` with `cwd`, optional `model`, `session_dir`, optional
`append_prompt` (a file path: the first regular `.ai-harness/prompts/session/<board>.md`, else
regular `.ai-harness/prompts/session.md`, else omitted) and `resume` (a bool). `prompt` carries `text` and `mode` (`prompt`,
`steer` or `follow_up`); `abort` stops the turn in flight and leaves Pi alive; `command` names one
of `new_session`, `compact`, `set_model`, `get_state` or `get_session_stats` with optional `args`,
and its envelope id is reused for Pi's RPC command so the matching `response` returns as
`command_result` (`id`, `success`, `data`, `error`). `end` acks, closes Pi's stdin, waits the
grace period, SIGKILLs if needed, closes the connection and exits 0. A spawn failure reports a
`pi_stderr` line and `exited` with code 1.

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

- **Runner:** [`runner/`](../../runner/) (Bun). `src/session.ts` speaks this protocol (one-shot
  `runSession` and interactive `runProjectSession`, selected by `entry` from
  `HARNESS_RUNNER_MODE=session`) and `src/pi.ts` drives `pi --mode rpc`. `bun test` holds it to
  100% coverage; `scripts/build.sh` compiles it to `bin/harness-runner`.
- **Server:** `internal/runner` (the hub at `/runner`, spawn, log rendering, budget) and
  `internal/execute` (prompt and result). Technical design rows **Agent runs** and **Runner
  protocol** hold the rules.

## Status

Protocol `0.5.0`: one-shot run messages (`run`, `cancel`, `result`) and the interactive session
set (`session`, `prompt`, `abort`, `command`, `command_result`, `end`, `exited`), with `ready`,
`pi_event` and `pi_stderr` shared by both modes. `run` has optional `skills` (explicit entries
replacing discovery) and `deployed_skills` (server-deployed directories passed before workspace
`.pi/skills/<name>` discovery, with workspace shadowing and `harness-session` exclusion);
absent or empty `skills` preserves discovery.
