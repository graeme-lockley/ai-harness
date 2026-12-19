---
id: d1578a7c-5d66-4db2-93d1-725d4c14e5eb
title: Server logging standard
board: build
priority: normal
template: story
created_at: 2026-12-19T06:40:00Z
---

## Scope

Builds on: Store foundation and project registration.

Implement the Technical design **Server logging** standard and log everything the server does
today. The server writes `log/slog` records to stderr and `$SYSTEM_HOME/logs/server.log`, with
`--log-level` and `--log-format`. Clones and pulls of `repos/` are visible, as are startup,
shutdown, the store, and registrations.

Out of scope: log rotation, run logs, history events, exposing the server log over the API.

## Tasks

- [x] `$SYSTEM_HOME/logs/` in the layout; open `logs/server.log` for append (exit 1 if it cannot be opened)
- [x] Build one `*slog.Logger` in `cmd/server` writing to stderr and the file; `--log-level` and `--log-format` flags
- [x] Inject the logger into the project registry, store open and HTTP server; replace the existing `log.Printf`
- [x] `INFO` server start (listen, home, agents) and stop
- [x] `INFO` store opened (path, schema version from/to); `ERROR` store will not open
- [x] `INFO` clone (project, url, dir, commit, duration_ms)
- [x] `INFO` pull with `from`/`to` commits, or `up_to_date=true` when nothing changed
- [x] `WARN` pull failure for a registered project (project, err)
- [x] `INFO` project registered (project, project_id, created true/false)
- [x] `WARN` registration refused (project, url, err)
- [x] `INFO` pi probed at startup (found, path)
- [x] `WARN` shutdown failed (err)
- [x] `INFO` for `POST /projects`; `DEBUG` for `GET /health` and git command lines
- [x] Check no credentials appear in logged URLs
- [x] `/health` reports the server log path as `logs.server`
- [x] Tests assert the records above with a captured handler

## Acceptance criteria

- Starting the server with `--repos` logs the clone of each new repo into `~/.ai-harness/repos/<owner>/<repo>` at `INFO`
- Restarting logs a pull per project, saying whether it changed and from which commit to which
- A failed pull for a registered project logs at `WARN` and the server keeps running
- Records appear on stderr and in `$SYSTEM_HOME/logs/server.log`
- `--log-format json` produces one JSON object per line; `--log-level debug` adds git command lines
- `./scripts/check-coverage.sh` passes at 100%
