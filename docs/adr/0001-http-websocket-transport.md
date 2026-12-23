# HTTP for sync, WebSocket for async

Sync client–server traffic uses **HTTP**. Async streams (board, agents, log follow, and, when
wired, the session stream) use **WebSocket**. OpenAPI describes the HTTP surface; AsyncAPI (or
an async companion) describes the WebSocket streams.

**Status:** accepted

## Context

Architecture splits the client API into synchronous operations (one request, one reply) and
asynchronous channels (ongoing server push). The protocols that carry those channels had to be
chosen before the API package is written.

## Decision

| Channel | Protocol | Spec |
|---|---|---|
| Sync | HTTP | OpenAPI |
| Async | WebSocket | AsyncAPI (or async companion) |

## Considered options

- **HTTP + SSE** — simpler operationally (no upgrade handshake, easier proxies in some setups).
  Weaker for bidirectional or multiplexed live traffic; typically one direction of push per
  connection.
- **HTTP + WebSocket** — one long-lived connection, server push without per-event HTTP overhead,
  room for multiplexing streams. More operationally complex (framing, resume, proxy behaviour).

HTTP + WebSocket was chosen for responsiveness. The operational cost is accepted.

## Consequences

- The API package and Technical design work **within** these protocols (paths, schemas, framing,
  multiplexing, resume/catch-up, auth). Changing transport means a new ADR and updates to those
  artefacts.
- Architecture states the binding only; rationale lives here.
