# ai-harness — technical design

Accepted. Constrained by [conceptual-design.md](conceptual-design.md) and
[architecture.md](architecture.md). Client wire lives in the [API package](api/). Server↔runner
wire lives in [`docs/runner/`](runner/). This document says how the pieces are built and how
those packages grow. Infrastructure is target (not v0); product surface grows by slice.

What each document is for is in [README.md](README.md).

## Purpose of this document

Language, process model, persistence, concurrency, and how the server realises the API package,
the runner protocol, and Conceptual behaviour. It settles Technical-owned open decisions. It does
**not** re-list every HTTP path, WebSocket message, or runner message in prose.

## Infrastructure vs product slices

- **Infrastructure** (module layout, listen bind, store engine, migrations, core concurrency
  model) is chosen as the **target** — not a disposable “v0” to replace later. That avoids
  creaking foundations.
- **Product surface** (endpoints, runner messages, freshen, land, predicates, …) still lands
  **incrementally** by slice ([ADR-0004](adr/0004-incremental-api-package.md)).

## Approach: wire packages incrementally

Client API and runner protocol are both **framework first**, then **drop in** messages/paths as
slices need them ([ADR-0004](adr/0004-incremental-api-package.md),
[ADR-0006](adr/0006-typescript-pi-runner-wire.md)).

| Package | Speaks | Spec |
|---|---|---|
| **Client API** | CLI / web / native ↔ server | [`docs/api/`](api/) |
| **Runner protocol** | server ↔ spawned Pi runner (WebSocket; sync + async) | [`docs/runner/`](runner/) |

Rules: source of truth is the package; no parallel prose catalogs; no empty stubs for unbuilt
surface; vertical slices (spec + implementation together).

## Language and binaries

**Go** for **`server`** and **`harness`** (CLI). Binding: [ADR-0005](adr/0005-go-server-and-cli.md).

- Operators use the **`harness`** CLI (`harness status`, `harness server`, …).
- The long-running process is **`server`** (coordinator, store, HTTP + WebSocket, spawns runner
  and command processes).
- CLI is an API client only — no direct store or git.

**TypeScript** for the **Pi runner** process. Binding: [ADR-0006](adr/0006-typescript-pi-runner-wire.md).

- Server **spawns** the runner for each Pi run (not a standing daemon).
- Runner **dials back** over **WebSocket** and speaks sync + async on that connection.
- Runner drives Pi’s machine/RPC surface; it does not write the store.
- Plain command actions/gates do not use the runner (Conceptual).

### Repo layout

Top-level directories are named by **role**, not by language. A `go/` vs `bun/` split would hide
what each tree is for and force `runner/` to be misnamed `bun/`.

```
/
├── .github/
│   └── workflows/           # CI / pipelines (GitHub Actions)
├── docs/
│   ├── api/                 # client ↔ server wire (OpenAPI + AsyncAPI)
│   ├── runner/              # server ↔ Pi runner wire
│   └── …                    # conceptual, architecture, technical, adr/
├── cmd/
│   ├── server/              # Go — server binary
│   └── harness/             # Go — CLI binary (`harness …`)
├── internal/                # Go — server-only (coordinator, resources, store, git, …)
├── api/                     # Go — generated from docs/api/openapi.yaml (types + CLI client)
├── runner/                  # Pi runner role — Bun package lives *inside* here
│   ├── package.json
│   ├── bun.lock
│   └── …                    # TS sources implementing docs/runner/protocol.yaml
├── go.mod                   # Go module root for cmd/, internal/, api/
└── …
```

The remote is **GitHub**. Pipelines live under **`.github/workflows/`** and grow with real jobs
as code appears.

- **`go.mod` at repo root** owns `cmd/`, `internal/`, and `api/`. Bun’s lockfile stays under
  **`runner/`**.
- **`runner/`** is the role; package manager nested inside — not renamed `bun/`.
- **`internal/`** — not for the CLI.

## Frozen infrastructure

| Decision | Binding |
|---|---|
| **Module path** | `github.com/graeme-lockley/ai-harness` |
| **Client API listen** | `127.0.0.1:8741` by default (loopback); overridable by config/flag |
| **Store engine** | **SQLite**, WAL, connection pool, concurrent use by domain resources; one database per server at `$SYSTEM_HOME/store/harness.db`; pure-Go driver `modernc.org/sqlite` ([ADR-0007](adr/0007-sqlite-goose-store.md)) |
| **Project identity** | Name = GitHub `owner/repo` (e.g. `acme/tools`; `other/tools` is a different project). Id = server-generated UUID, used as the foreign key for project-owned rows. Projects are registered from GitHub URLs only. Path segments such as `repos/<project>/` use `<owner>/<repo>`. Tests may use local bare repos behind the git seam; operators cannot. |
| **Migrations** | **goose** embedded SQL migrations; apply on server start and in CI |
| **Store `seq`** | One global monotonic `seq` for the whole store (not per project); every store mutation advances it |
| **Concurrency model** | Server is highly threaded. **Domain resources** own their concurrency. API and coordinator **loop** call resources; resources talk to the DB. Concurrent DB requests are expected. Authority = no bypass of resources (Architecture), not “one goroutine may touch SQL.” |

JSON-on-disk store and disposable “v0 infrastructure” are out of scope.

## Server logging

The server log (Architecture **Server log**) follows one standard so every slice logs the same way.

- **Library:** Go `log/slog`. One `*slog.Logger` is built in `cmd/server` and injected into each
  resource, like the store and git seams; no global logger. Tests capture it with a buffer
  handler. Outside tools attach as extra handlers in `cmd/server`
  ([ADR-0008](adr/0008-injected-slog-server-log.md)).
- **Destinations:** stderr and `$SYSTEM_HOME/logs/server.log` (append; no rotation by the server).
  Same records, same format, to both. If the file cannot be opened the server exits with code 1.
  Failures before `$SYSTEM_HOME` exists (bad flags, unresolvable home) are plain stderr text.
  `GET /health` reports the file path as `logs.server`.
- **Flags:** `--log-level` (`debug`, `info`, `warn`, `error`; default `info`) and `--log-format`
  (`text` or `json`; default `text`).
- **Levels:**

| Level | Use for | Examples |
|---|---|---|
| `ERROR` | The server cannot do its job | store will not open; serve fails |
| `WARN` | Something failed and the server carries on | pull fails for a registered project; registration refused; shutdown did not complete cleanly |
| `INFO` | Lifecycle and every state change | start/stop; pi probed; store opened (schema version from/to); project registered (new or existing); repo cloned; repo pulled; mutating requests such as `POST /projects` |
| `DEBUG` | Detail | exact git command lines; read-only requests such as `GET /health`; timings |

- **Messages** are short lowercase event names (`clone`, `pull`, `project registered`); detail
  goes in fields, not in the message text.
- **Field names** are stable: `project` (`owner/repo`), `project_id`, `url`, `dir`, `commit`,
  `from`, `to`, `up_to_date`, `from_version`, `to_version`, `found`, `path`, `method`, `status`,
  `duration_ms`, `err`; later slices add `card`, `run_id`, `seq`.
- **Never logged:** credentials (including tokens embedded in URLs) and card content. URLs pass
  through `githubrepo.Redact` before they are logged or echoed; request bodies are not logged.
- **Every slice** adds `INFO` records for the state changes it introduces, with tests that assert
  them.

## Settled by slices

| Topic | Binding |
|---|---|
| **`$SYSTEM_HOME` resolution** | `server --home`, else env `SYSTEM_HOME`, else `~/.ai-harness`. `store/`, `repos/`, `workspaces/`, `runs/` and `logs/` are created on start. The run log root is `$SYSTEM_HOME/runs`. |
| **Definition clones** | First registration: `git clone --branch main -- <github-url> repos/<owner>/<repo>` (a repo without `main` is refused). Later starts and re-registration: `git -C repos/<owner>/<repo> pull --ff-only origin main`. Uses the host's `git` credentials. |
| **Startup failures** | If the store cannot open, the server still serves HTTP so `/health` can report it; project registration is refused. Invalid `--repos` input (bad URL, clone failure, no `.ai-harness/harness.yaml`) exits the server with code 1. A pull failure for an already registered project is recorded on that project and does not stop the server. |
| **Health semantics** | `GET /health` returns `status: unavailable` with HTTP 503 when the store cannot be opened or read; otherwise 200 and `ok`. Per-project refresh failures show as that project's `state: error` and do not change the top-level status. `harness health` prints the body either way and exits 1 on 503. |

## Open Technical topics — triage

Infrastructure above is **target**, locked. Remaining items wait on a **product slice** trigger —
not because we plan to swap foundations later.

### Lock with the named slice

| Topic | Resolve when |
|---|---|
| **OpenAPI codegen tool** + generated `api/` layout | First **domain** sync path beyond hand-wired `/health` (or typed CLI client) |
| **Bun tooling inside `runner/`** | Scaffolding the TypeScript runner package |
| **Runner WebSocket path, port, run-scoped credentials** | First **Pi** slice (spawn + dial-back WS) |
| **Run-record file/engine shape** | First delegated execution that must survive crash/reap |
| **Freshen git commands + workspace pool sizing** | First **`start`** that binds a workspace |
| **On-`main` evidence checks** | First **`land`** or `integration: main` completion |
| **Predicate expression language** | First board that needs non-default `next.when` |
| **History storage and retention** | First **history** query/API slice (event kinds frozen) |
| **Agent vs coordinator forge credentials** | First dual-cred push/land need |

Do not block module init or `/health` on freshen, land, predicates, history, or forge split.

## What this is not

- Not a second copy of OpenAPI/AsyncAPI or the runner protocol catalog.
- Not client UI design.
- Not a complete endpoint or runner-message catalog (by design).
- Not a plan to replace store/migration infrastructure after “v0.”
