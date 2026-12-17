# TypeScript Pi runner with an in-repo wire protocol

Agent work goes through a **TypeScript runner** process that the Go **server spawns** (not a
long-lived runner daemon). Server and runner speak a **bidirectional wire protocol** — both
**sync** (request/response) and **async** (event push) — over **WebSocket**. The normative
definition lives under `docs/runner/`. The runner talks to Pi; the coordinator never shells to
the Pi UI or Pi CLI.

**Status:** accepted

## Context

Conceptual requires one runner wrapper around Pi (`run({…}) → { text, structured, events }`).
Driving Pi via its UI or CLI is too limited. The wrapper needs a capable host language for Pi’s
machine/RPC surface. The Go server still owns the coordinator, store, and client API.

A spawned process must return structured results **and** stream events while it runs, and the
server must be able to cancel or otherwise control the run — so the wire is richer than
stdout-only. That protocol is distinct from the **client ↔ server** API package.

## Decision

- **Runner language:** TypeScript (Bun or Node — pick when scaffolding).
- **Lifecycle:** server **spawns** a runner process for delegated Pi work (action / `llm` /
  agent publish). It is not a standing daemon; it exits when the run completes or is killed
  (`interrupt` / `terminate` / reap).
- **Transport:** the runner **connects back** to the server over **WebSocket** (localhost
  callback). Bidirectional by nature of WS.
- **Channels on that socket:**
  - **Sync** — request/response (e.g. accept run params, final structured result, cancel).
  - **Async** — server-pushed or runner-pushed events without a 1:1 reply (e.g. Pi event stream
    for liveness and log relay).
- **Spec home:** `docs/runner/` (framework first, messages by slice — same discipline as
  ADR-0004). Not the client API; clients never speak runner protocol.
- Command actions/gates that are plain processes do **not** use this runner (Conceptual).
- Path/port/auth of the runner WebSocket (run-scoped token, etc.) are Technical design detail
  within WebSocket-callback.

## Considered options

- **Stdio-only framing** — simpler spawn; weaker for structured sync+async multiplexing and
  server-initiated cancel. Rejected.
- **WebSocket callback to server** — chosen. Matches bidirectional sync+async; reuses the
  server’s WS stack family already used for clients (separate endpoint/protocol from `docs/api/`).

## Consequences

- Repo has Go (`cmd/server`, `cmd/harness`) plus a TypeScript runner package; host needs a JS
  runtime for agent work.
- `docs/api/` = client↔server (HTTP + WS). `docs/runner/` = server↔runner (WS, sync + async).
- Conceptual invariant 14 still holds: one wrapper path; values crossing into the coordinator
  stay structured; the runner does not write the store.
