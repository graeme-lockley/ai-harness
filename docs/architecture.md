# ai-harness — architecture

Accepted. Constrained by [conceptual-design.md](conceptual-design.md). Wire schemas live in the
[API package](api/) (framework first, endpoints by slice — [ADR-0004](adr/0004-incremental-api-package.md));
this document names the sync/async boundary those specs must cover. Language, store engine, and
process internals are [Technical design](technical-design.md).

What each document is for is in [README.md](README.md). The root [README.md](../README.md) is
the checkout entry map, [agents.md](agents.md) describes the human, board-session and board-agent paths
and shipped skills, and [board-reference.md](board-reference.md) documents the configurable board
format ([ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md)).

## Purpose of this document

How the runnable pieces sit on a machine, who owns which data, how clients attach, and what
fails when a piece dies. It settles Architecture-owned rows from Conceptual **Open decisions**
where a system-boundary answer is enough; exact algorithms stay Technical design.

## Deployment

One **server process** on the operator's machine. It is the only process that:

- opens the harness store;
- owns definition clones (`repos/<project>/`), card workspaces (`workspaces/…/ws<n>`), and each
  board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`), shared by that
  board's session agent and the operator files API; the legacy project session clone
  `workspaces/…/session` (`workspaces/<project>/session/`) is preserved untouched and served only
  by explicit legacy `Manager.Ensure` callers, never by a board session agent;
- spawns Pi and command subprocesses (board agents and session agents);
- serves the client API.

```
                    operator machine
  ┌─────────────────────────────────────────────────────────────┐
  │  clients (same host)                                        │
  │    CLI ──┐                                                  │
  │    web ──┼── sync + async API ──► server process            │
  │    native┘                         │                        │
  │                                    ├─ store/harness.db      │
  │                                    ├─ repos/<project>/      │  (main, pull/read)
│                                    ├─ workspaces/…/ws<n>/   │  (pool; land here)
│                                    ├─ workspaces/…/session/<board>/ │  (per-board clone shared by session agent and files API; legacy project session preserved)
│                                    ├─ runs/…/               │
│                                    └─ child: pi | commands  │
  └─────────────────────────────────────────────────────────────┘
```

- **All on one host.** Clients (CLI, web, native) and the server run on the operator’s machine.
  The API is a local network boundary (e.g. localhost), not a multi-machine deployment. No
  off-box client requirement and **no cluster** — no remote coordinator, no multi-machine HA, no
  multi-tenant isolation. Same-host access needs no cluster-style auth; any local binding (e.g.
  loopback-only listen) is Technical design / API package.
- **Several servers** only for **disjoint** project sets on that host (Conceptual invariant 3).
  They must not share a `$SYSTEM_HOME` (and so a store). Machine CPU/RAM/Pi capacity is shared; two servers do not
  double agent capacity.

Server config, model definitions, and `$SYSTEM_HOME` layout follow Conceptual **Topology**.

### Entry paths and configurable boards

Boards are configurable project configuration loaded from `.ai-harness/` in each project's
definition clone; `harness.yaml` selects the served boards and each `.ai-harness/boards/<id>.board.yaml`
declares its own columns, actions, gates and flow. The server reads and validates those files with
`internal/board` and hard-codes no board layout; the schema and flow rules are in
[board-reference.md](board-reference.md). The server spawns Pi through the runner for both board
agents and session agents, with different skill loading: board runs receive deployed
`$SYSTEM_HOME/skills` skill directories ahead of workspace `.pi/skills` directory entries,
both through explicit `--skill` arguments except `harness-session`, because that skill is the
operator's interactive board-session playbook, and workspace copies win name clashes with
deployed skills; an explicit `skills` list replaces both, while session agents discover
`harness-session` and every other workspace skill. Column prompts
carry their own rules. The human, board-session and board-agent paths and the exact shipped-skill
inventory are in [agents.md](agents.md), recorded by
[ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md).

### Dependency waits

A card can be held by a dependency in two places with different predicates and owners. Both are
board configuration, never a hard-coded column name, and they compose.

- **Pre-start published wait.** A column may declare `wait: { published: [<field>] }`. A ready
  card in that column is held in `ready` — taking no attempt, workspace or agent slot — while
  any dependency named by a listed card list field has not published its plan. It counts against
  WIP, the coordinator skips its `Start` and may start another ready card in the same pass, and
  `cards.Service.Start` re-checks the wait inside its mutation transaction before freeze, slot
  or workspace handling so a race cannot take a seat. `internal/board` owns `Column.Wait` and
  `Column.WaitsOnPublished`; `internal/depends.ResolveRefs` owns the pure list-field resolution
  (unknown, ambiguous and self references); `internal/cards` owns the `planWait` predicate,
  `FlowCard.WaitOpen`/`WaitReason`, required `WaitingToStart` on `Card` and `Ref`, and wrapped
  `ErrWaiting`. The
  post-start `closed` card-gate wait stays where it is; a published plan is defined by position
  on the same board (closed; the `published` sub-column of a column declaring the same wait;
  any other flow column with a sub-column), so dependencies only need to have left the waiting
  column with their plan published, not closed. A `depends_on` cycle is not refused; it waits.
  `GET /boards` serves `ColumnDefinition.wait` only when declared and required
  `waiting_to_start` on `CardRef` and `Card`; the card face shows the quiet
  `Waiting — dependencies unpublished` cue and the column definition popover lists the wait.
- **Post-start closed wait.** A `card` gate with `require: { closed: [<field>] }` holds a card
  in `doing` until every dependency named by the field is `closed`, with the same no-attempt,
  no-failure, no-workspace, no-slot terms and the existing waiting-reason reporting. The
  pre-start published wait does not replace it and does not wait for closure itself.

### Detached updater

A restart has three processes at the handoff: the old server, the UI, and a short-lived
**detached updater**. The updater is not a second server: it starts only after
`POST /system/restart` is accepted, has no listener, never opens the store, and exits when it has
stopped the old pair, pulled and rebuilt the source checkout, and started the replacement pair.
The old server writes a 0600 JSON handoff spec under `$SYSTEM_HOME/logs/` and starts the hidden
`__restart-updater <spec>` mode of its own executable in a new session with stdin closed and
stdout/stderr on `logs/restart.log`; it replies `202` and then shuts down through the shared
graceful path.

The updater targets only the exact PIDs in the spec: the server PID it recorded and the UI PID
from the validated handshake headers. It signals those PIDs (`SIGTERM`, then `SIGKILL` after a
grace period) and waits for them to die; it never matches process names. It then waits until both
the server listener and the UI's loopback address can be bound again, runs `git pull --ff-only`
and `scripts/build.sh` in the source checkout, starts the server executable with the saved argv
and environment in its own session, probes its listen address with a TCP dial until it accepts
connections, starts `bin/harness-ui` with the saved environment plus the saved UI `PORT` and
`HARNESS_ADDR`, and probes the UI address until it accepts connections. Any
failure stops the fresh processes it started and records the reason in `logs/restart.log`.

A request is accepted only from a source checkout (`<root>/bin/harness-server` with `.git`,
`scripts/build.sh` and `bin/harness-ui`), on a non-ephemeral listen port, with a live UI PID
different from the server's, a UI port in 1..65535 and a loopback UI address; otherwise it is
refused before anything is spawned. Only one restart can be in progress per server process.

### Project add and soft remove

| Command | Effect |
|---|---|
| **`project add`** | Takes a GitHub URL. Ensure `repos/<project>/` exists (clone definitions); register the project in the store under a new UUID if missing; begin serving. Does not import cards from git. |
| **`project remove`** | **Soft.** Stop **pull** and **start** on that project; refuse `card new` / emit into it. In-flight cards may finish their **current column** (action → gates → publish). When that drain completes, mark the project **removed** — no longer served. Retain store, `repos/`, workspaces, and runs. |
| **`project purge`** | **Later.** Hard delete of remaining traces for a removed project. Not required in this Architecture; not implied by soft remove. |

Before registration, `POST /projects/inspect` (`Registry.Inspect`) preflights a GitHub URL
read-only: `RemoteMain` probes `refs/heads/main` with `git ls-remote --heads` before any clone,
an existing `repos/<project>/` definition clone is read when present, otherwise `main` is
cloned into a temporary directory removed on every return, and `harness.yaml` is loaded without
writing the store, mirror or cache. It returns canonical `url`/`name`, `registered`, `main`,
`harness` (`valid`, `missing`, `invalid`), `errors` and the registered `project` when present.
The UI's palette **Add project from GitHub** action uses this preflight before `project add`.

### Project onboarding setup

An unregistered repository without valid harness files can be proposed a setup without writing
the store: `POST /projects/setup` starts one active cardless onboarding run per project in a
disposable setup workspace at `workspaces/<project>/setup/<session-id>/`, with a `main` clone in
`repo/` and the embedded harness-owned skill outside the clone at
`skill/harness-onboarding/SKILL.md`. The run inspects the repository statically with an explicit
skill path so target `.pi/skills` are never loaded, and writes proposed `.ai-harness/` files plus
a structured manifest that the server validates. `GET /projects/setup/{id}` reports `running`,
`ready` with the validated reviewed proposal, or `failed` with a fixed safe reason and the
retained activity tail, plus UTC `started_at`/`last_activity_at` and a bounded in-memory
activity list of at most 20 phase notes and safe `tool <name>: <argument>` start lines (each
at most 160 runes), exposed only through the API and never logged or persisted;
`DELETE /projects/setup/{id}` cancels and cleans it. A setup never uses `repos/<project>/`, card
or session workspaces, never freshens, commits, pushes, registers or writes the store, and a
server restart discards the in-memory setup sessions. Setup workspaces and their safe logs are
removed on failure, cancel, shutdown or a new setup for the same project. The setup wizard
polls the session every 500ms and shows the phase, elapsed time, liveness cue and recent
activity while preserving focus and the activity well's scroll position. The setup agent runs in
an untrusted clone and the workspace is not a sandbox: the prompt and skill forbid executing
repository code or copying secrets, validation never executes proposed scripts, and the run is
bounded to 10 minutes.

Publication is a separate, operator-approved step. The server pushes only the reviewed
`.ai-harness/` proposal to a unique `harness-setup-<session-id>` branch based on latest
`origin/main`, without force, and returns a GitHub compare URL; the operator opens and merges it
in GitHub. It never merges the setup branch, never writes `main`, never force-pushes, never
deletes a remote branch and never calls a forge API. Merge detection loads latest `origin/main`
in a detached worktree as a valid harness project with at least one board, so squash and rebase
merges are accepted without an ancestry test, and registration reuses `Registry.Register`; the
pull-only `repos/<project>/` mirror and card `land` are unchanged. The controlled git publishing
methods live on `gitclient.Exec` and onboarding consumes a narrow `PublishGit` interface, so the
`Git` interface used by the registry and report fakes is not widened.

Per-card workspace purge (disk housekeeping) stays separate from project purge.

### Agent pool

| Rule | Binding |
|---|---|
| **N** | Max **held agent slots** (server runtime config). A slot is a reservation, not a live Pi. |
| **Pi** | Episodic: spawned only for agent work (an agent action or agent publish) via the runner wrapper. `llm` gates are accepted by the parser but not workable, so a column with one is never worked and spawns no Pi run. Idle while the slot is still held (card/command/human gates, between phases, `awaiting_human`, failed hold in `doing`); a card in `done` holds its workspace and no slot. |
| **Workspace** | Holds work in progress for the card across those phases. |
| **Who counts** | Slots held by columns that run an agent (action or agent publish), from `ready → doing` until `done`, including `failed` and `awaiting_human` holds in `doing`; the slot is released at `doing → done`, and an exhausted column's `rework` hop or `restart` releases it earlier. A card in `done` holds its workspace, not a slot. Columns made only of command, human and card steps do not consume N. A ready card held by a column's pre-start `wait.published` dependency wait takes no workspace and no slot. |
| **Raise N** | Effective on the next `start`. |
| **Lower N** | **Burn-down.** Do not kill Pi to meet N. Refuse new starts while held slots exceed N; capacity returns as work reaches `done`, a `rework` hop sends the card back, or `restart` clears a hold in `doing`. |
| **Freed capacity** | A committed release of a held agent slot wakes **every** waiting project on the coordinator's next pass, not only the card's own project, so a slot freed in one project can start work in another without waiting out its backoff. Raising N offers the new capacity the same way. |
| **Not this** | `terminate` kills for shutdown; pool resize does not. A **session seat** is not an agent slot and is not capped by N ([ADR-0009](adr/0009-project-sessions.md)). |

Detail and selection interaction stay Conceptual **Agent pool** / **Selection**. Board session
capacity is one live Pi per served board, beside N, not instead of it.

### Workspace phases

At most one delegated execution on a card workspace at a time (Conceptual invariant 11): action
→ gates → publish/`land` are serial. The held slot may outlive any single Pi run; `land` is the
publish phase on that workspace, not a parallel git job beside an agent run.

## Runtime ownership of data

| Data | Owner | Location | Writers |
|---|---|---|---|
| Board definitions, templates, `harness.yaml` | Project git | Remote + server `repos/<project>/` on `main` | Humans (git); server **pull/read only** on this clone |
| Projects, card content, positions, facts, flags, allocations, parent-child relation, intents, held emit, `seq` | Server | `store/harness.db` (one per server; rows keyed by project UUID) | Coordinator only |
| Parent-child family (`cards.parent_id` nullable self-reference, children derived by query) | Server | `store/harness.db`, owned by the store | Coordinator on emit and the parent operation; never a fact, never cached by a client |
| Board freeze state (`board_state` per project and board, seeded-active marker) | Server | `store/harness.db`, owned by the store | Server board-state resource on freeze/resume; never in board YAML or client state |
| Card workspace (product clone + gitignored `.harness/` files: card, review diff and commits) | Server | `workspaces/<project>/<ws>/`, bound to one card at a time | Coordinator (materialize, **`land`**); board agent/commands (product + card file); coordinator (harvest) |
| Legacy project session workspace | Server | `workspaces/<project>/session/` | Preserved untouched; served only by explicit legacy `Manager.Ensure` callers, never by a board session agent |
| Board session workspace | Server | `workspaces/<owner>/<repo>/session/<board>/` | Shared by that board's session agent and the operator files API (tree, read, write, status, diff): `EnsureBoard` creates or heals it (empty non-clone directory removed and re-cloned, non-empty non-clone path refused with `ErrNotClone` without deleting contents); keyed by `(project, board)`, never shared between boards; never a card land tree |
| Board session conversation | Server | `runs/<project>/boards/<board>/session/` | Server / runner wrapper (Pi session file, transcript, log, events); legacy `runs/<project>/session/` untouched |
| Onboarding setup workspace (clone, embedded skill, raw events) | Server | `workspaces/<project>/setup/<session-id>/` | Onboarding manager and cardless transient runner; disposable, never `repos/<project>/` or a card/session workspace |
| Run records, run logs, gate evidence | Server | `runs/<project>/<card>/` | Server / runner wrapper |
| Runtime config, model names | Server | `$SYSTEM_HOME/server.yaml` | Operator via CLI → API |
| Server operational log | Server | stderr and `$SYSTEM_HOME/logs/server.log` | Server |
| Restart updater log | Detached updater | `$SYSTEM_HOME/logs/restart.log` | Detached updater (timestamped, credential-redacted steps; distinct from the server log) |
| Product commits on `main` / branches | Project git | Hosted remote; workspace clones; `repos/` mirrors `main` after pull | Board agents and/or coordinator `land` **in the card workspace**; each board's session agent and operator file edits via the files API in that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`) |

`repos/<project>/` is a **pull/read mirror** of remote `main`: definitions and on-`main` evidence
are read there; the harness never merges, commits, pushes, or checks out another branch on that
clone. All product git work for a card — agent actions and coordinator **`land`** — runs in that
card’s workspace. After remote `main` moves, the coordinator pulls `repos/<project>/`. Binding:
[ADR-0002](adr/0002-land-in-workspace-repos-pull-only.md). An operator-triggered refresh,
`POST /projects/refresh?project=<owner/repo>`, reuses the definition-clone pull path
(`git pull --ff-only origin main`) and reloads that project's boards and templates; it never
touches workspaces or other projects, and a pull failure keeps the previous definitions
serving.

**Held emit** is durable store state on the card. Only the coordinator loop applies it (Conceptual
invariant 16); the API does not. Apply-once / hold / replay rules stay Conceptual.

**The parent-child relation is store state.** The store owns it as the nullable
`cards.parent_id` self-reference; a card's children are derived by query over that column rather
than from `facts.emitted`, a child-id list or client state. The coordinator links emitted
children to their parent in the same write that creates them and never closes the parent on
emit; an idea closes only through the `delivering` column's `children-closed` gate once every
child is `closed`. The API exposes the parent pointer and derived children, and the UI follows
the relation by card id, switching board before opening a linked card tab.

**Board freeze state is store state.** The store owns one `frozen` flag per served board
(`board_state` keyed by project and board) and a one-time seeded marker; board YAML never carries
it. The server seeds boards already served at first rollout active, records later first-seen
boards as frozen, and keeps flags across restarts and a board disappearing and returning.
`GET /boards` and `/ws/board` serve required `frozen` (missing state defaults frozen), and
`POST /boards/freeze` / `POST /boards/resume` set flags through the server's board-state resource
and log `INFO board frozen` / `board resumed` without card content or credentials. **Board freeze
is enforced at the server boundary.** The card service reads freeze state inside its active
`Store.Mutate` transaction before admitting an agent column (`Start`) or dispatching an agent
step (`Dispatch`) and before `Restart`, returning `ErrFrozen` (`board frozen — resume the board
first`), which HTTP maps to 409 `board_frozen`; the coordinator reads the same per-board flag to
withhold only agent moves, treats a raced `ErrFrozen` as a quiet board-turn end, and a
post-commit freeze/resume notifier calls `Wake` so resume starts promptly. Existing runs are not
stopped, command and manual actions keep working, and freeze/resume writes no card events or
report rows.

### Run records

Every delegated execution — Pi (action / agent publish), command action or gate, and
`land` — has a **durable run record** under `runs/<project>/<card>/` (alongside logs and gate
evidence). A `card` gate is not delegated: the coordinator checks it in-process, and its result
is recorded as gate evidence and an `attempt` history event, with no run record. The record identifies at least: run id, card, kind, process identity while live, and
completion. `observe`, `reap`, and restart recovery read these records; they do not invent which
orphans belong to which card, and they do not infer liveness from a timer alone (Conceptual
invariant 10 — live liveness still comes from the runner event stream). Exact file/engine shape
is Technical design.

### Server log

The server keeps an operational log of what it is doing — lifecycle, store, git on `repos/`,
registrations, and every state change it makes. It is written to stderr and to
`$SYSTEM_HOME/logs/server.log`. It is one of three distinct records:

| Record | Where | Answers |
|---|---|---|
| Run logs | `runs/<project>/<card>/` | What one Pi or command run did; followed with `logs -f` |
| History events | Store | What happened to a card |
| Server log | stderr + `logs/server.log` | What the server process did |

The server log is not part of the API, and no client needs it to understand board state; anything
a client must observe is a history event ([ADR-0008](adr/0008-injected-slog-server-log.md)).
`/health` reports where the log file is. Level, format, and field rules are Technical design.

Portability: a board moves with the **store** (and any pushed product branches). A bare app clone
is definitions only.

## Control plane vs data plane

Inside the server process (logical; not a process-model choice):

- **Control plane** — coordinator loop: observe completions, verify/publish/pull/start/reap,
  apply store transitions, evaluate `next`, lifecycle (`pause` / `stop` / `terminate`). Never
  blocks on Pi (Conceptual invariant 12). Paced per project: a slow pass with backoff while
  idle, and an immediate pass when the API reports a change to that project.
- **Data / execution plane** — delegated work: Pi via the runner wrapper (board agents and the
  session agent), command actions/gates,
  `land` git work **in the card workspace**, workspace housekeeping, pull of `repos/<project>/`.
  The executor runs each delegated step off the loop and reports its result through a card
  verb (`complete`), which takes the card lock only for that write and wakes the loop. The loop
  never waits on a run, and the card lock is never held while one runs.
- **API plane** — accepts sync commands/queries and async subscriptions; presents the same
  coordinator authority to clients; reads store and run logs for queries and streams.

Clients never touch the store or git directly.

### Store mutation authority

Clients never write the harness store. Mutations enter only through the **server**: the
coordinator loop and the API both use **domain resources** that own board-clock rules
(Conceptual invariant 1). Handlers and clients are not peer writers beside those resources.

Property Architecture requires:

- No store writes outside server domain resources (no client-direct SQL, no ad-hoc handler SQL
  that bypasses resources).
- A client never observes board state that could only arise from racing the API against the
  coordinator as unstructured peers.
- Resources may be invoked concurrently from the API and the loop; how each resource and the DB
  handle that concurrency is **Technical design**. The card resource exposes verbs (submit,
  start, answer, pull, reorder, …), not generic updates, and serialises them, so the loop and
  the API cannot interleave two changes to the board clock.

Architecture does not require a single-threaded process or a single DB connection. It requires
the authority boundary above. Engine choice (SQLite, migrations, pooling) is Technical design.

## Client–server API boundary

All clients use the same operations (Conceptual **API**). Wire form is the API package.

### Synchronous

One request, one reply. Used for:

- All **commands**: `card new` / `edit` / `submit`, `answer`, `reorder`, `restart`, `park`, `interrupt`,
  `move`, project add/remove/refresh, project inspect, project setup, board freeze / resume,
  agent count, board session send / abort / `/new` / `/reset` / `/model` /
  `/compact`, board session file write, `pause` / `resume` / `stop` / `terminate`.
- **Point-in-time queries**: board snapshot, one card, one history page, agent list at a moment,
  a bounded log read without follow, board session status, board session file tree / read / git
  status and diff.

A sync command is accepted or rejected with a structured result. Acceptance means the mutation
(or recorded intent) has been applied **under coordinator authority** as defined for that
command — not that a delegated Pi run finished (unless the command is inherently about that
completion, e.g. `answer`).

### Asynchronous

Ongoing channels. Used for:

- **Board stream** — positions, facts, flags, full/starved/saturated signals and
  each column's full definition as the store changes.
- **Agents stream** — which slots are live, which card each holds, liveness from the runner event
  stream (relayed, not invented by a timer alone).
- **Log follow** — run log and gate evidence as bytes/events append (`logs -f`).
- **Board session stream** — named by `(project, board)`: transcript entries as that board's
  session agent works, and board session status (live, model, branch, dirty) as it changes. A
  board that stops being served closes its stream with `board_gone`; removing or renaming a
  board stops its live session, closes subscribers and rejects further operations with
  `unknown_board` while retaining its files.

Async does not replace sync commands. A UI that “clicks answer” still uses sync `answer`; the
board stream then shows the effect.

### Transport

| Channel | Protocol | Carries |
|---|---|---|
| Sync | **HTTP** | All commands and point-in-time queries (request/response) |
| Async | **WebSocket** | Board stream, agents stream, log follow, board session stream |

OpenAPI describes the HTTP surface. AsyncAPI (or an async companion) describes the WebSocket
streams and message shapes. Framing, multiplexing (one socket vs many), resume/catch-up, and
auth are API package + Technical design. Decision record: [ADR-0001](adr/0001-http-websocket-transport.md).

### Failure at the API boundary

| Event | Behaviour |
|---|---|
| Sync request, server up | Reply success or structured error. No partial store write visible unless Conceptual recovery allows that window. |
| Sync request, server down | Client connection error; retry is client policy. |
| Async stream disconnect | Client resubscribes; must be able to catch up from a sync snapshot + stream, or from stream resume tokens if the API package defines them. |
| Server `pause` | Allocate/start commands are **rejected**. Other sync commands (`park`, `interrupt`, `answer`, `card edit`, `reorder`, `restart`, `move`, board session send / files, …) still apply. In-flight delegated *card* work drains. Board sessions are not paused. Streams still reflect state. |
| Server `stop` / `terminate` | Streams close; sync fails. After `stop` drain of card work, each board's session Pi is stopped, then the process exits. After `terminate`, children (board agents and each board's session Pi) are killed then process exits. Each board's session file and session workspace remain. |
| Restart requested | Preconditions refusing (not a source checkout, ephemeral listener, dead or malformed UI handshake, already in progress, or spawn failure) leave the running harness untouched and answer 409 or 500. Once accepted, the old pair exits and a failure in the updater leaves the harness stopped with the cause in `logs/restart.log`. |

## Integration and git (boundary, not recipes)

This section fixes **who** does what when product code reaches `main`, and **which clone** each
action uses. Exact `git` invocations (merge vs rebase, conflict loops, forge API calls) are
Technical design. Binding: [ADR-0002](adr/0002-land-in-workspace-repos-pull-only.md).

### Working copies

| Clone | Role |
|---|---|
| `repos/<project>/` | Always on `main`. **Pull/read only.** Board definitions and on-`main` evidence. The harness never merges, commits, pushes, or checks out another branch here. |
| `workspaces/<project>/<ws>/` | Pooled full clone, bound to one card while allocated. Board-agent product work, commands, push/PR prep, and coordinator **`land`** all run here. |
| `workspaces/<project>/session/` | Legacy project session clone, preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a board session agent; never pooled and never a card land tree ([ADR-0009](adr/0009-project-sessions.md)). |
| `workspaces/<owner>/<repo>/session/<board>/` | Per-board session workspace clone shared by that board's session agent and the operator files API (tree, read, write, status, diff), created or healed on first use through `EnsureBoard` (an empty non-clone directory is removed and re-cloned; a non-empty non-clone path is refused with `ErrNotClone` without deleting its contents), never shared with another board and never pooled. Each board's conversation is under `runs/<project>/boards/<board>/session/`, legacy `runs/<project>/session/` untouched, and the board id is one path component. Never a card land tree ([ADR-0009](adr/0009-project-sessions.md)). |
| `workspaces/<project>/setup/<session-id>/` | Disposable onboarding setup clone with the embedded harness-owned skill outside `repo/`. Never freshened, landed or used as a card or session workspace; removed on failure, cancel, shutdown or a new setup for the same project. An operator-approved apply publishes a setup branch from it and a finish after the manual merge removes it. |

Card content is not part of the product path: it is harvested into the store; the workspace card
file is gitignored. `land` merges **product** code only.

### Roles

| Actor | Responsibility |
|---|---|
| Board agent (card workspace) | Prepares product work on the card branch, and/or opens a PR, and/or pushes — according to the project’s `integration` mode and the column’s actions. Always in the card workspace. |
| Session agent (board session workspace) | The operator's interactive Pi for that `(project, board)`: any branch, commit, push (including `main`), and every harness API command the operator can. Always in that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`, shared with the files API), with `$HARNESS_PROJECT` and `$HARNESS_BOARD` naming the session and the board's prompt (`prompts/session/<board>.md`, else `prompts/session.md`) appended; the runner refuses a missing, non-directory or non-clone session workspace before spawning Pi. |
| Coordinator | Runs `land` in the **card workspace** when integration is `branch`; pulls `repos/<project>/` after product arrives on the remote and before each pass that has work to dispatch; decides completion from **on-`main` evidence** read from that mirror (and forge metadata when a fact points there). |
| Harness | Does **not** serialize agents behind a global lock on `main`. Does **not** use `repos/<project>/` as a land working tree. |

### Agents collide like people

Each card workspace is a full clone. Board agents may use any branch, push, or open a PR the way a
human would on the same remote. The session agent is another actor on that remote. Concurrent
pushes and merges are ordinary git contention
(rejected push, conflict). The harness records failure evidence and retries per the board; it
does not invent a project-wide mutex so only one agent can integrate at a time. A deterministic `rebase` column between `build` and `review` rebases and pushes the card branch immediately before review starts, and on a conflict aborts the rebase and sends the card back to `build` through `rework` naming the conflicted files.

### How product reaches `main`

- **`integration: branch`** — the agent prepares a card branch (and may open a PR) in the
  workspace. The coordinator’s **`land`** first loads the branch head’s `.ai-harness/` with the
  running server’s own loaders and refuses, leaving `main` untouched, when any served board or
  template would be invalid: `main` may only carry definitions the server that landed it can
  serve. It then integrates that work onto `main` **in the same workspace** (then pushes as
  required) and pulls `repos/<project>/` so the definition mirror matches the remote. Once
  `main` has moved the land is complete: a post-land reload that finds the board invalid or
  missing the card’s column never fails the landed card — it closes, keeping its `facts.sha`.
- **`integration: main`** — the agent may commit and push `main` from the workspace. There is no
  `land`. The coordinator pulls `repos/<project>/` and observes arrival via evidence.

### Completion

A land or publish is complete when the product change is **on remote `main`**, not merely when a
subprocess exits successfully. The coordinator records evidence (facts or intents), pulls
`repos/<project>/`, and confirms that evidence against the refreshed mirror (and forge metadata
when a fact points there).

### On-`main` evidence

On-`main` evidence is the **card branch tip that a land pushed**: the land records it on the card
as `facts.sha` and proves it with a landed marker ref `refs/harness/landed/<branch>` pushed
atomically with `main`, and the commit is reachable from `main` on the refreshed
`repos/<project>/` mirror. An already-landed shortcut is accepted only when the marker names the
branch tip; a branch that is an ancestor of `main` with no matching marker did not land.

The other evidence families:

- a **pull request identity** (`facts.pr`) reported merged, with the merged result on `main`;
- for `integration: main`, the action’s reported commit identity reachable from `main` after
  pull.

Ancestry of an arbitrary branch tip alone is not the rule.

### Workspace housekeeping

Workspaces are a **reusable pool** of full project clones ([ADR-0003](adr/0003-reusable-project-workspaces.md)).
An allocation binds one workspace to one card; when the allocation ends, the workspace returns to
the pool.

**Freshen** at **start** (Conceptual **Workspace lifetime**):

1. Discard uncommitted changes.
2. Remove prior materialized card and that workspace’s run logs from the previous binding.
3. Check out the needed branch and pull.
4. Materialize the current card from the store.

Further materialize while bound keeps `$HARNESS_CARD` aligned with the store. Exact git commands
and pool sizing are Technical design.

**Purge** may shrink the pool (operator or scheduled) — not implied by `closed`, `stranded`, or
soft **`project remove`**, and not the primary disk strategy (reuse is). Project-level hard delete
is **`project purge`** (later); see **Project add and soft remove**.

### `land` and conflicts

`land` runs in the execution plane, in the **card workspace**, delegated like other long work.
It never uses `repos/<project>/` as its working tree. Conflict and retry loops stay Technical
design; Architecture requires that a land conflict surfaces in the run summary by naming the
conflicted files, and that a failed land publish follows the land column's bounded `rework`:
under the limit the card goes back to the target column's `ready` with that summary as evidence,
releasing its workspace and agent slot, while a land column with no rework target or a spent
limit fails the card in `done` with its workspace and branch (its agent slot was released when
it reached `done`), retried only by `restart` after a human fixes the branch, or sent back to the
column's action with `restart --to-action` (Conceptual failure table), never as a silent
coordinator guess.

Before dispatching a land, the coordinator checks the branch head's `.ai-harness/` with the
running server's loaders. If it cannot be loaded, the card stays parked in `done` of its land
column — not `failed`, with no run, attempt or event, and `main` untouched — logging
`INFO card waiting` with `reason: "config_unloadable"` once per parked entry while other cards keep moving.
The parked card is skipped on later passes and re-checked only when it leaves and
re-enters `done` or when a fresh server loop starts; the first pass after the operator rebuilds and restarts the
server with the new code from that branch dispatches the land normally. As a backstop, before
touching `main`, `land` refuses a branch head whose `.ai-harness/` the running server cannot
load, naming the file, the error, and that the server must be rebuilt and restarted with the
new code from that branch first (Conceptual failure table). A land that did move `main` is
never failed by the post-land reload.

## Card history (event kinds)

History is a **append-only sequence of events** per card, queryable via sync API (and optionally
summarised on the board stream). Technical design owns storage and retention.

Architecture freezes **what counts as an event** (minimum set, the ten kinds `card_events.kind`
allows):

| Kind | When |
|---|---|
| `created` | `card new` or emit apply |
| `transition` | column/sub-column change (including submit from draft, pull, start, publish, move from stranded, restart) |
| `failed` | card marked failed |
| `restart` | failed card restarted |
| `answer` | human step answered (outcome and note; facts changes are a `facts` event) |
| `run` | action/gate/publish/land attempt dispatched, finished or interrupted, with outcome (`ok`, `stuck`, `interrupted` or `unavailable`; `unavailable` is a model-gateway transport failure, HTTP 402/429/502/503/504/529, or provider billing/quota refusal that is retried without counting an attempt) |
| `facts` | facts map changed, with the source (`run`, `answer` or `restart`) and the keys written, never values |
| `content` | harvest or `card edit` changed stored content (hash or revision id, not necessarily full body) |
| `reorder` | card reordered within its sub-column |
| `rework` | card sent back to a rework target |

Each frozen name above is a stored kind. The earlier `flag`, `attempt`, `allocation`, `intent`
and `lifecycle` concepts are represented as follows rather than as kinds of their own:

- **`flag` → `failed` and `restart`.** A failed card is a `failed` event, a restart a `restart`
event (which clears `failed` and attempts). `awaiting_human` is not stored state: a card's
`awaiting` is computed from the board, so it cannot have an event.
- **`attempt` → `run`.** `run` covers dispatched, finished and interrupted attempts, including a
card gate's in-process check. An `unavailable` run is recorded the same way but does not
count as an attempt. `answer` is the human-step equivalent and is listed beside it.
- **`allocation` is not an event.** An agent slot is durable state on the card (`cards.slot`), and
it only ever changes inside the same `Mutate` as a `transition`, `run`, `restart` or `rework`
event; the server log records `slot taken` / `slot released`. Workspace binding is the same. No
event duplicates it.
- **`intent` is not an event.** The write-ahead intent for the only irreversible operation is the
`runs` row written before the land starts (kind `land`), resolved when the run ends; restart
recovery reads `runs`, not history.
- **`lifecycle` is not an event.** `interrupt` is already a `run` event with
`outcome = interrupted`. `park` does not exist yet, so it stays in later-slice prose; a later
card adding it (or a slot ledger) must re-add the kind with its own migration rather than assume
the frozen set already promises it.

Run log lines are **not** history events; they are linked by attempt/run id. Clients that need
prose open the log stream or a bounded log query.

## Failure across components

| Failure | Effect | Recovery |
|---|---|---|
| Server process crash | Children may be orphaned; store may have open intent | On restart: reconcile per Conceptual **Recovery**; identify orphans via **run records**; kill orphans; refuse loop if `seq`/git disagree unresolvably |
| Pi hang / death | Slot stays held (Conceptual) | `reap` → failed attempt or `failed` card; `interrupt` for human stop-now |
| Board session Pi hang / death | That board's session seat may be held while Pi is dead | The next message on that board respawns from that board's session file; abort kills a live turn; the tree is untouched |
| Command gate crash | Same class as action failure | Retry / escalate per board |
| Store write tear | Incomplete mutation | `seq` + replay; refuse to start if unrecoverable |
| Git remote unavailable | Fetch/land/push fail | Card stays; attempt fails with evidence; operator fixes network/credentials |
| Model gateway unavailable | Runner reports `unavailable`; the run is recorded, the card stays in `doing` with its workspace and slot, no attempt is counted | Coordinator retries after its per-project backoff; any agent result that reaches the model resets it |
| Definition clone corrupt | Live boards unreadable | Server reports; do not guess board shape; operator repair |
| Client crash | Server continues | Client reconnects; sync snapshot + async catch-up |
| Disk full (workspaces/logs) | Spawns/writes fail | Operator purge/housekeeping; cards may `failed` with evidence |

Isolation: Pi is not a sandbox (Conceptual). Delegated processes get the Conceptual
**Environment** contract — including **`$SYSTEM_HOME`** exported so agents need not guess the
harness root. Architecture requires: no dedicated store-path variable, and no write path to the
store except the API. Board agents still get no board-mutation credentials. A **session agent**
uses the same loopback client API as the operator (no extra credentials); file tree/read/write/
status/diff are confined to that board's session clone
`workspaces/<owner>/<repo>/session/<board>/` (resolve the path, refuse escape and symlink-out),
the legacy project session directory `workspaces/<project>/session/` is preserved untouched and
never used by a board session agent or the files API; it is served only by explicit legacy
`Manager.Ensure` callers. An empty non-clone session directory is removed and re-cloned
(`INFO session workspace repaired`); a non-empty non-clone path is refused with `ErrNotClone`
without deleting its contents.
Narrowing forge credentials for board agents vs coordinator is Technical design.

## Consistency with Conceptual clocks

| Clock | Architectural locus |
|---|---|
| Definition | Pulled into `repos/<project>/` (read-only mirror); **board shape** read by control plane each pass. Prompt files are resolved in the card workspace. Live edits and `stranded` on a missing column are Conceptual **Fetching**. |
| Board | Store only; mutated by control plane; observed by sync query + board stream |
| Product | Card workspaces + per-board session workspace clones + remotes; `land`/push in the card workspace (execution plane); board session push in that board's session workspace clone; evidence confirmed after pull of `repos/` |

## Open decisions (Architecture → Technical / API package)

Settled here for the boundary; remaining detail:

| Topic | Remains for |
|---|---|
| Concrete on-`main` git/forge checks | Technical design |
| Exact freshen git commands and workspace pool sizing | Technical design |
| Run-record file/engine shape (Architecture requires the record exists) | Technical design |
| Store engine and `seq` implementation | Technical design |
| Store engine, migrations, resource concurrency at the DB | Technical design ([ADR-0007](adr/0007-sqlite-goose-store.md)); Architecture requires resource authority only |
| OpenAPI / AsyncAPI domain paths/channels (framework exists); framing/multiplex/resume; local listen | API package (incremental) + Technical design |
| Board session and file HTTP paths; board session WebSocket channel | API package when the board-session slice lands ([ADR-0009](adr/0009-project-sessions.md)); Architecture already lists them as sync/async needs |
| Predicate language for `next.when` | Technical design |
| Whether agent forge credentials differ from coordinator | Technical design |

## What this is not

- Not a language or framework choice.
- Not the OpenAPI/AsyncAPI documents.
- Not a multi-region, multi-tenant, or clustered deployment — all on one host.
- Not client visual design.
