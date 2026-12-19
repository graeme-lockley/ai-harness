# Injected slog for the server log, separate from history events

The server's operational log uses Go **`log/slog`**, built once in `cmd/server` and **injected**
into each resource. It is diagnostics for the operator, not the harness's event system.

**Status:** accepted

## Context

The server needs a log of what it does: startup, store, clones and pulls of `repos/`,
registrations, requests (Technical design **Server logging**). Two broader shapes were raised:

- route logging through an **event system**, so an observability tool could subscribe to it;
- a **replaceable global singleton** logger.

The harness already has an observable record of domain change: **history events** in the store,
ordered by `seq` and published by the board stream (Architecture **Server log** distinguishes run
logs, history events and the server log). Tests run in parallel and assert the records each
change produces.

## Decision

- **Library:** `log/slog`. One `*slog.Logger` is built in `cmd/server` (stderr and
  `$SYSTEM_HOME/logs/server.log`, level and format from flags) and passed to each resource like
  the store and git seams. No package-level logger, no `slog.SetDefault`.
- **Scope:** the server log is operational diagnostics only. Observable domain changes go through
  history events and the board stream, never the log. Log messages and fields are not a contract
  that clients or tools may depend on.
- **Extension point:** outside observability tools (for example an OpenTelemetry bridge) attach
  later as an additional `slog.Handler` composed in `cmd/server`. Code that logs does not change.

## Alternatives considered

- **Event bus for logs.** Mixes diagnostic noise with domain facts and makes log wording a
  de-facto API. History events already serve subscribers.
- **Replaceable global singleton.** `slog.SetDefault` already provides one. A global makes
  parallel tests race over the same sink and hides each resource's dependency on logging.

## Consequences

- Every constructor that logs takes a `*slog.Logger`; tests pass a buffer-backed JSON handler and
  assert records.
- `cmd/server` is the single place to change destinations, format or add handlers.
- Anything a client must observe is modelled as a history event, not inferred from the log.
