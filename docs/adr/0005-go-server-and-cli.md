# Go for server and CLI

The harness **server** and **CLI** (`harness`) are both implemented in **Go**. Generated OpenAPI
types (and a Go HTTP client for the CLI) are shared in-repo; the CLI does not import server
internals.

**Status:** accepted

## Context

Two programs must ship on the operator’s machine: a long-running server and a CLI that speaks
only the HTTP/WebSocket API. Language choices under consideration were TypeScript/Bun and Go.

## Decision

- **Go** for binaries **`server`** and **`harness`** (CLI). Naming matches Conceptual:
  operators type `harness …`; the daemon is `server` (`cmd/server`, built as `harness-server` by
  `scripts/build.sh`).
- Monorepo layout with `cmd/server`, `cmd/harness`, and `internal/` for coordinator, store, git,
  etc. API models/client generated from `docs/api/openapi.yaml` into a shared Go package.
- AsyncAPI: generate or hand-maintain message types as channels appear; do not block on AsyncAPI
  codegen maturity.
- Store mutation seriality is realised explicitly in Go (e.g. single loop goroutine / inbox) so
  HTTP handlers are not a second writer (Architecture authority property).
- The **Pi runner** is not Go — see [ADR-0006](0006-typescript-pi-runner-wire.md).

## Considered options

- **TypeScript/Bun for server + CLI** — faster slice iteration, natural event-loop seriality.
  Rejected for server/CLI in favour of Go’s operational profile once running.
- **Go for server + CLI** — chosen. Two binaries; strong process control; explicit single-writer
  loop.

## Consequences

- Technical design freezes Go module layout and codegen from the API package.
- No second language for the CLI. TypeScript appears only for the Pi runner (ADR-0006).
