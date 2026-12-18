# SQLite + goose for the harness store

The harness store is **SQLite** (WAL), accessed through a **connection pool** by multiple
server **resources**. Schema changes use **goose** embedded SQL migrations. This is the
**target** store infrastructure, not a throwaway v0.

**Status:** accepted

## Context

Board-clock data needs a real database with migrations, transactions, and concurrent access from
a highly threaded server (API, coordinator loop, and domain resources). JSON-on-disk with a
process lock was rejected as too primitive. “Ship a toy store and replace it later” was rejected
as creaking infrastructure.

Architecture requires that clients and random handlers are not peer writers of board state;
Technical design realises that as **mutations only through domain resources**, while those
resources may hit the DB concurrently.

## Decision

- **Engine:** SQLite, **WAL** mode, sensible `busy_timeout`, pooled connections. Pure-Go driver
  (`modernc.org/sqlite`) — no cgo.
- **Migrations:** [pressly/goose](https://github.com/pressly/goose), SQL migrations embedded in
  the server, applied on startup (and in CI).
- **Access:** multiple resources may issue concurrent DB work; each resource handles its own
  concurrency. Cross-resource consistency uses transactions / `seq` / resource rules — not a
  single global “only one goroutine may touch SQL” rule.
- **Layout:** one database per server at `$SYSTEM_HOME/store/harness.db`, holding the state of
  every project that server serves. Each project has a server-generated UUID; project-owned rows
  reference it as a foreign key. Board definitions stay in the project repos, not the store.
- **Not Postgres** for this single-host product unless a future ADR says otherwise.

## Consequences

- Infrastructure is chosen once; product features still land by slice.
- Goose changelogs are the schema history (Liquibase-like discipline without a JVM).
- SQLite still serializes write *transactions*; concurrent writers retry/queue at the DB — that
  is accepted.
