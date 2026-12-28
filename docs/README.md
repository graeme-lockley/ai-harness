# Docs

Three design documents, in order of abstraction, plus a separate **API package** that is the
normative wire contract, a **runner protocol**, and a **web UI / UX** document for presentation.
Each spine document constrains the next. Architecture and technical design **reference** the API
package; they do not re-specify every operation in prose. UI/UX does not constrain the spine.

| Document | Answers | Status |
|---|---|---|
| [Conceptual design](conceptual-design.md) | What is it? Its parts, vocabulary, invariants, and the contracts between them. Open decisions name which later document must settle them. | Accepted |
| [Architecture](architecture.md) | How do the parts fit and talk? Deployment, runtime ownership of data, failure across components. The API as a system boundary: which interactions are request/response and which are ongoing streams. | Accepted |
| [Technical design](technical-design.md) | How is each part built? Language, process model, persistence, concurrency, and how the server realises the wire packages. | Accepted — Go + TS runner; **SQLite + goose** store ([ADR-0007](adr/0007-sqlite-goose-store.md)); infra target, not v0; product surface by slice |
| **[API package](api/)** (`docs/api/`) | Client ↔ server wire. Framework first; endpoints by slice ([ADR-0004](adr/0004-incremental-api-package.md)). | Shipped HTTP paths, schemas and WebSocket channels; [api/README.md](api/README.md) is the live catalogue |
| **[Runner protocol](runner/)** (`docs/runner/`) | Server ↔ spawned Pi runner wire ([ADR-0006](adr/0006-typescript-pi-runner-wire.md)). | Shipped sync and async messages; [runner/README.md](runner/README.md) is the live catalogue |
| **[Web UI / UX](ui-ux.md)** | How the web client presents the API: visual language, card/column anatomy, colour, icons, keyboard, and the project panel (chat, files, card tabs beside the board). Data-driven, AI-native, visually rich. Not the wire and not the domain model. | Proposed — linen-and-pine chrome; hero cards for live work; project panel to the right of the board |
| **[Agent entry guide](agents.md)** | Who runs what, how the human operator, board session agent and board agent enter the harness, runner skill loading, prompt ownership and the workspace `.pi/skills` and shipped `internal/skills` inventory. | Accepted — [ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md) |
| **[Board reference](board-reference.md)** | Project-configurable boards: `.ai-harness/harness.yaml`, `.ai-harness/boards/<id>.board.yaml`, every parsed field, default, validation rule and flow rule from `internal/board`. | Accepted — [ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md) |
| **[Executables reference](tools.md)** | The four binaries built by `scripts/build.sh`: `harness`, `harness-server`, `harness-runner` and `harness-ui` — arguments, flags, environment variables, exit codes, config files and modes. | Accepted |

A [codebase map](codebase-map.md) lists every package and module, the common recipes and the
traps. It is a curated working aid for agents and humans exploring the tree, not part of the
spec spine's authority order above and not a place to settle behaviour — link to the design
documents instead.

Presentation is outside the conceptual / architecture / technical spine. The web
client still holds no business logic; this document only constrains how it looks
and behaves. The CLI and native clients are out of scope there.

## Where the API is designed

The API is the only way clients change or observe the board. It is separated into layers and a
dedicated asset:

| Layer | Where | What it settles |
|---|---|---|
| **Operations** | Conceptual | Which **queries** and **commands** exist (`status`, `card new`, `answer`, `pause`, …). Same surface for every client. No wire format. |
| **Boundary** | Architecture | How clients attach. Which needs are **synchronous** (one request, one reply) and which are **asynchronous** (ongoing: board updates, agent liveness, log tails). Failure and reconnect at that boundary. Points at the API package for the wire. |
| **Wire contract** | **API package** (normative) | The implementable API: schemas, errors, paths/operations, and stream definitions (same-host). **HTTP** + **OpenAPI** for sync. **WebSocket** + **AsyncAPI** for streams. Grown **incrementally** — [api/README.md](api/README.md), [ADR-0004](adr/0004-incremental-api-package.md). |
| **Realisation** | Technical design | How the server implements that contract (process model, concurrency, store). Does not invent commands or fields that contradict Conceptual or the API package. |

**Sync** means: client invokes an operation, waits for a result (success, failure, structured
payload). Commands and ordinary queries are sync unless Architecture says otherwise. Carried over
**HTTP**; specified in **OpenAPI**.

**Async** means: the server pushes or the client follows a stream over time — live board state,
running agents, run logs (`-f`). Carried over **WebSocket**; **AsyncAPI** defines the wire.

### Rules for the API package

- The API package is the **source of truth for the wire**. Architecture and technical design
  reference it; they must not fork a second list of endpoints or schemas in prose.
- Conceptual must not invent transports or JSON fields.
- Architecture must not invent wire schemas; it may require that a channel exist (sync vs async).
- Technical design must not invent new commands that contradict Conceptual, or new wire fields
  that contradict the API package.
- If the wire contract must change, the API package changes first; design docs are updated to
  match.
- **Incremental:** framework first, then drop in paths/channels with vertical slices. No empty
  stubs for operations not yet wired ([ADR-0004](adr/0004-incremental-api-package.md)).
- Write against Architecture’s sync/async split and **HTTP + WebSocket**
  ([ADR-0001](adr/0001-http-websocket-transport.md)).

## How they relate

The conceptual design is the reference for the domain. The API package is the reference for the
wire. Architecture and technical design may add detail but may not contradict conceptual
invariants or the API package. If an invariant has to change, it changes in the conceptual
design first. If the wire has to change, it changes in the API package first. If the web client's
look and feel has to change, it changes in [Web UI / UX](ui-ux.md); that must not invent
operations or fields.

## What each is not

- **Conceptual design** is not architecture: no deployment view, no protocol between components,
  no scaling story. It makes architectural decisions only where the model does not hold without
  them — one writer, cards and state in the harness store, definitions in git, the API boundary,
  Pi-only behind the runner wrapper, recovery by replay.
- **Architecture** is not the technical design: it does not choose a language, a framework, a
  process model, or wire schemas. It names sync vs async, binds them to **HTTP** and
  **WebSocket**, and points at the API package.
- **Technical design** is not operational documentation: no runbooks, no dashboards. It is not a
  second copy of the OpenAPI/AsyncAPI specs.
- **API package** is not domain narrative and not deployment architecture. It is the wire only.
- **Web UI / UX** is not the conceptual model and not the wire. It does not invent commands or
  fields. It is how the web client presents what the API already offers.

## Architecture decision records

Hard-to-reverse choices with real trade-offs live in [`docs/adr/`](adr/). Design documents state
the decision; ADRs hold context, options, and rationale. Design prose must not argue with itself
or re-litigate a settled ADR.

| ADR | Title |
|---|---|
| [0001](adr/0001-http-websocket-transport.md) | HTTP for sync, WebSocket for async |
| [0002](adr/0002-land-in-workspace-repos-pull-only.md) | Land in the card workspace; `repos/` is pull-only |
| [0003](adr/0003-reusable-project-workspaces.md) | Reusable project workspaces; freshen on start |
| [0004](adr/0004-incremental-api-package.md) | Incremental API package (framework first) |
| [0005](adr/0005-go-server-and-cli.md) | Go for `server` and `harness` (CLI) |
| [0006](adr/0006-typescript-pi-runner-wire.md) | TypeScript Pi runner + in-repo wire protocol |
| [0007](adr/0007-sqlite-goose-store.md) | SQLite + goose store (target infrastructure) |
| [0008](adr/0008-injected-slog-server-log.md) | Injected slog for the server log, separate from history events |
| [0009](adr/0009-project-sessions.md) | Board sessions: one interactive Pi per board (dedicated seat, persistent workspace) |
| [0010](adr/0010-unavailable-run-outcome.md) | The `unavailable` run outcome and per-project model backoff |
| [0011](adr/0011-project-onboarding-setup-branch.md) | Project onboarding setup branch and registration |
| [0012](adr/0012-structural-card-family.md) | Structural card family and the `delivering` column |
| [0013](adr/0013-documentation-entry-paths-and-shipped-skills.md) | Documentation entry paths and shipped skills |

## Conventions

- No vacuous placeholders. Design documents that have not been started have no file. The API
  package may exist as a **framework** with only shipped paths/channels — not a fake full catalog.
- Undecided things are written as undecided, not left out.
- Settled trade-offs get an ADR; referencing documents state the binding, not the debate.
