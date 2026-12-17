# Incremental API package (framework first)

The API package is built **piece by piece**: a small shared framework first, then one
operation or stream at a time as Technical design and implementation need it. We do **not**
write a complete OpenAPI/AsyncAPI surface up front (BDUF).

**Status:** accepted

## Context

A full wire catalog before any server code tends to drift from the running system and from
Conceptual operations that are still being realised. Coherence is easier when each endpoint is
added with a reason (a vertical slice) against a stable envelope.

## Decision

- **`docs/api/`** holds the normative wire contract ([ADR-0001](0001-http-websocket-transport.md):
  HTTP + OpenAPI, WebSocket + AsyncAPI).
- Ship a **framework** first: document root, localhost server, shared error/envelope schemas,
  conventions for adding paths and channels.
- **Drop in** sync operations and async channels only when that slice is being designed or
  built. No empty path stubs for Conceptual commands that are not yet wired.
- Technical design owns how the server mounts and validates against this package; it does not
  invent a parallel prose API.

## Consequences

- The package is always a valid but incomplete contract; “not in the package yet” means not
  implemented on the wire.
- Clients and server grow against the same incremental surface.
- Docs README conventions allow a living `docs/api/` tree; they forbid *vacuous* placeholders
  (empty operation lists pretending to be complete).
