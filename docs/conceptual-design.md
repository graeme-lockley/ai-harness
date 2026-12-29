# ai-harness — conceptual design

Accepted. Frozen decisions are in **Invariants**; open decisions name which later document must settle them.

This is the conceptual design in a set of three design documents plus a separate API package
(OpenAPI + AsyncAPI). What each is for, how they relate, and where the API (sync and async) is
designed, is in [README.md](README.md). The checkout entry map is the root [README.md](../README.md);
[agents.md](agents.md) describes the human, board-session and board-agent entry paths and the shipped
skills, and [board-reference.md](board-reference.md) is the structure-neutral reference for the
configurable board format ([ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md)).

## Purpose

Run one or more kanban-style boards against application repositories. Board definitions,
templates, and project harness config live in the project under `.ai-harness/`; a board belongs
to exactly one project and is never shared. Cards and mutable board state live in a **harness
store** owned by the server — not in the project repo. Every Pi process is **Pi**
([pi.dev](https://pi.dev)), spawned by the server through one thin runner wrapper: a **board
agent** inside a card's workspace, or a **session agent** inside that board's session
workspace. A second backend is not a product requirement.

Two flows share one card model:

```
flow 1 — ideation / refinement                  flow 2 — delivery

  capture ─► shape ─► refine ─► delivering ─► closed   intake ─► build ─► review ─► merge ─► closed
    │        │         │           ▲                      ▲
    │        │         └── emits cards with parent_id ───┘
    │        └── human / agent
    └── human, external tool, checked by a `card` gate
```

A card that emits creates its children in the target board's `ready` with `cards.parent_id`
pointing at it, and does not close on emit. On the ideation board the idea waits in the declared
`delivering` column until its `children-closed` gate sees every child `closed`; only then does
the coordinator close the idea. The content stays in the store and the family relation is store
state, not a fact.

Three clocks, deliberately separate:

- **Definition clock** — boards, templates, `harness.yaml`: in the project repo, reviewed with
  the app, read live on every coordinator pass.
- **Board clock** — card content, position, facts, flags, allocations: harness store only. Status
  and content move together; neither waits on a product merge.
- **Product clock** — application code in the card's workspace clone until it reaches `main`
  through the project's integration (`branch` + `land`, or the agent pushing `main`). Never
  carries card content or board state.

## Components

Three runnable pieces. The server is the only one that holds the store or touches a repo.

```
                     ┌────────────────────────────┐
        CLI ──API───►│  server                    │
    web ──API───►│    coordinator loop        │──► project repos
   native──API──►│    agent pool              │──► harness store
                     │    store (cards + state)   │
                     │    sessions                │
                     │    run logs                │
                     └────────────────────────────┘
```

- **Server.** Hosts the coordinator loop, the agent pool, board sessions, the harness store, and run logs. It is
  the only writer of the store. It exposes an API. Humans push board definitions; they do not
  write the store.
- **CLI.** A client. Starts and configures the server, performs human transitions, shows running
  agents, tails their logs, talks to a board session.
- **Web app.** A client. Same API: board visualisation, live agent activity, the human
  commands, and the board session (chat, files, card tabs beside the board).
- **Native apps** (e.g. iOS). Clients of the same API. Same queries and commands as the CLI and
  web app.

Clients hold no business logic and never write the store; every mutation is an API call. That is
what keeps invariant 1 true no matter how many clients there are. Every client exposes the same
operations; presentation is outside this document set.

### API

Queries:

- boards, cards (content from the store), positions and facts;
- running agents, and which card each holds;
- one card's history;
- an agent's run log, and a card's runs;
- a board's session (whether Pi is live, model, branch, dirty tree);
- files in the board's session workspace (`workspaces/<owner>/<repo>/session/<board>/`): tree, one file, git status and diff.

Commands:

- `card new`, `card edit` — create a card in `draft`, or replace its content (rematerializes the
  workspace);
- `card submit` — the author's "this card is finished": move it from `draft` into the board;
- `card delete` — remove a card in any column and its events;
- `answer` (optional facts), `reorder`, `restart`, `park`, `interrupt`, `move`;
- `project add`, soft `project remove` (drain then mark removed; purge later); set the agent count;
- board session: send a message, abort the turn, `/new` (discard that board's conversation),
  `/reset` [`branch`] (discard the session workspace and reset it to `origin/<branch>`),
  `/model`, `/compact`; write a file in the session workspace (refused if stale);
- `pause`, `resume`, `stop`, `terminate` — server lifecycle (see **Server lifecycle**).

Nothing here fixes a transport. Keeping a board view current and following a log as it grows are
**async** API needs; ordinary commands and point-in-time queries are **sync**. Architecture
places that split at the client–server boundary. The normative wire contract lives in the **API
package** — HTTP + OpenAPI for sync, WebSocket + AsyncAPI for streams — which Architecture and
Technical design reference. See [README.md](README.md#where-the-api-is-designed).

### Server config vs project config

The repo owns **definitions** — boards, templates, which boards run and in what order. Prompt
files are ordinary project files in that same repo; at run time they are read from the workspace.
The server owns **runtime config** — which repos to serve, how many agents, what credentials are
available, and **model definitions** — and the **harness store** — every card's content, position,
facts, flags, and allocations. Neither the repo nor the runtime config is the store's source of
truth. Board definitions are edited like the rest of the repo and pushed. Every change to a card
is an API call or a coordinator transition, and the server writes the store. The CLI does not
write the store except through the API.

Model names used on boards (`cheap`, `strong`, and any others) are introduced in server setup,
not in the project. A board only refers to those names; the server maps each name to whatever Pi
must be invoked with. Adding or renaming a model is a server config change.

Prompt paths on a board are **project-relative**: they are resolved inside the card's
**workspace** — the clone of the project under development — from that clone's root. Where an
absolute path is needed, the board may use `$PROJECT_HOME` / `$SYSTEM_HOME` (see
**Environment**). The coordinator expands those names when resolving prompts before a run.

## Environment

Normative. These variables are the contract for **delegated** Pi and command processes (cwd =
the card workspace). The coordinator exports them into that environment so agents and commands
do not guess paths.

| Variable | Meaning |
|---|---|
| **`$PROJECT_HOME`** | Root of the clone the process is running in — the card workspace, or that board's session workspace (`workspaces/<owner>/<repo>/session/<board>/`) for a session agent. |
| **`$SYSTEM_HOME`** | Harness root (e.g. `~/.ai-harness`). Exported on purpose; an agent that needs the harness root must not invent it. |
| **`$HARNESS_PROJECT`** | The session agent's project (`owner/repo`). The CLI takes it as the default `--project`. |
| **`$HARNESS_BOARD`** | The session agent's board id. The CLI takes it as the default `--board`. |
| **`$HARNESS_CARD`** | Path to the materialized card file (gitignored under the workspace; not a product path). The agent prompt carries the card and says not to `cat` it. |
| **`$HARNESS_FACTS`** | The card's facts as JSON. |
| **`$HARNESS_REQUIREMENTS`** | Path to the current column's `card` gate requirements and the template's guidance, as JSON. Absent when the column has no `card` gate. |
| **`$HARNESS_OUTPUT`** | Path where a command (or wrapper collection) may write structured `{ "summary", "facts" }` (and emit/verdict shapes as applicable). |

Not part of this contract: a dedicated store-path variable, board mutation credentials, or any
handle that lets a process write the harness store. **Board agents** never see the board
(invariant 5); `$SYSTEM_HOME` may contain the store on disk, but the store is not an agent API.
A **session agent** inherits `$HARNESS_ADDR` (and the rest of the operator's environment the
CLI uses) so it can call the same API the operator uses; it still has no store-write handle
(invariant 1). It also gets `$HARNESS_PROJECT` (its project, `owner/repo`) and
`$HARNESS_BOARD` (its board id), which the CLI takes as the defaults for `--project` and
`--board`, and the CLI's directory first on `$PATH`, so `harness` is the CLI built beside the
server. Card-run variables (`$HARNESS_CARD`, `$HARNESS_FACTS`, `$HARNESS_REQUIREMENTS`,
`$HARNESS_OUTPUT`) are absent on a session. For a session, `$PROJECT_HOME` is that board's
persistent **session workspace** clone at `workspaces/<owner>/<repo>/session/<board>/`, shared
by the board's session agent and the operator files API, while each board has its own
conversation under `runs/<project>/boards/<board>/session/`. The legacy project clone at
`workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
`Manager.Ensure` callers, never by a board session agent. An empty non-clone directory is
removed and re-cloned; a non-empty non-clone path is refused with `ErrNotClone` without deleting
its contents, and the runner refuses a missing, non-directory or non-clone session workspace before it
starts. Outside a session a board must be named explicitly.

## Language

Normative. Use these words and no others. The **not** column lists the synonyms this design
deliberately rejects; using one of them is a defect in the document, not a style choice.

### Objects

| Term | Means | Not |
|---|---|---|
| **harness** | the whole system: server, CLI, web app, native apps | tool, engine, orchestrator |
| **server** | the process hosting the coordinator and the API | daemon, service |
| **client** | CLI, web app, or native app; reads and commands, never writes the store | frontend |
| **coordinator** | the loop inside the server: selection, transitions, the only writer of the store | scheduler, controller, daemon |
| **store** | server-owned board data: card content and state. Not in the project repo | database, backlog, repo |
| **runner** | the server's Pi wrapper: spawn, stream, collect. The only agent backend | provider, adapter, Cursor |
| **agent** | one running Pi process: a **board agent** allocated to a card, or a **session agent** allocated to a served board's session | worker |
| **board agent** | Pi handed one card, one column action, one card workspace; never sees the board | worker |
| **session agent** | Pi in that board's session workspace clone; the operator's interactive conversation with one served board | copilot, assistant |
| **session** | the one conversation a served board may have, keyed by `(project, board)`: Pi session file under `runs/<project>/boards/<board>/session/` + session workspace clone. Not a card | chat, thread |
| **session workspace** | the persistent full clone of the project for one board at `workspaces/<owner>/<repo>/session/<board>/`, shared by that board's session agent and files API (tree, read, write, status, diff); the legacy project clone at `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy callers, never by a board session agent; never pooled with card workspaces | worktree, sandbox |
| **session seat** | dedicated capacity for that served board's session agent; not an **agent slot** and not counted against N | worker slot |
| **agent slot** | one unit of board-agent capacity in the pool | worker slot |
| **project** | one git repo containing `.ai-harness/` definitions | app |
| **board** | one flow definition inside a project | pipeline, workflow |
| **column** | a position on a board: one action, zero or more gates, an optional publish, a `next` | lane, stage |
| **card** | the unit of work; content lives in the store | ticket, issue, item, task |
| **template** | the shape of a card's content (`story`, `epic`): its fields, its sections, and guidance for whoever writes them | type, kind, schema |
| **header** | the fixed frontmatter keys every card has, whatever its template | metadata |
| **field** | an authored key/value in a card's frontmatter, declared by its template and edited through the card | fact, metadata, attribute |
| **section** | a `##` part of a card's body, named by its template; its content is freeform markdown | block |
| **requirement** | what a column's `card` gate demands of the card before it can leave `doing` | rule, validation |
| **id** | a GUID on every card, with no semantic value | number, key |
| **fact** | evidence the coordinator records on a card, from the coordinator itself or an action's output. Never edited through the card | field, metadata, meta, attribute |
| **model** | a named Pi configuration in server setup (`cheap`, `strong`, …). Boards only use the name | provider model id, LLM |
| **`$PROJECT_HOME`** | env: root of the clone the process is running in (card workspace or that board's session workspace) | |
| **`$HARNESS_BOARD`** | env: board id of the session agent's board; the CLI default for `--board` | |
| **`$SYSTEM_HOME`** | env: harness root (e.g. `~/.ai-harness`) | |
| **action** | the work performed at a column | step, task |
| **publish** | the action that turns `done` into `published`; may emit children linked to the card by `cards.parent_id` | post-step, handoff |
| **land** | the coordinator integrating a card's product commits onto `main` for a `branch` project, run in that card's **workspace** after parking a land whose branch head's `.ai-harness/` this server cannot load until the operator rebuilds and restarts, refusing it before moving `main` as a backstop, then pulling `repos/<project>/` | agent merge; land on the definition clone |
| **held emit** | a validated emit recorded on the card until every target has room | retry, partial fill |
| **materialize** | copy the card from the store into its bound workspace when the card starts, and whenever the store copy changes while bound | checkout |
| **harvest** | copy that file back into the store at the end of the action, the gates, and publish | commit, sync, push |
| **stranded** | holding column for cards whose column disappeared | failed, orphan, lost |
| **draft** | holding column for cards their author has not finished; where `card new` puts a card | backlog, inbox, pending |
| **gate** | an executable acceptance criterion | check, test |
| **workspace** | a reusable full clone of the **project**, pooled for **cards**. Bound to at most one card while allocated; freshened on start. Not a worktree and not the **session workspace** | worktree, sandbox, per-card forever clone |
| **state** | positions, facts, flags, and allocations inside the store | status, state.yaml |
| **status** | the output of `harness status` | state |

`story` and `epic` are template names, not domain types. A card may have one **parent** and any
number of **children**: the structural family is stored as a nullable `cards.parent_id`
self-reference, and a card's children are derived by query over it. It is not a template type and
not a fact.

### Sub-columns

| Term | Means | Not |
|---|---|---|
| **ready** | this column has accepted the card; not started | pending, queued, backlog, inbox |
| **doing** | started; an agent is allocated | in progress, wip |
| **done** | every gate passed; publish pending | complete, verified |
| **published** | the publish action succeeded; waiting for the selected `next` | complete, finished, delivered |

### Ordering

| Term | Means | Not |
|---|---|---|
| **card priority** | deliberately rare: `high` or `normal`. `high` is selected first | urgency, importance, weight |
| **board priority** | the project's ordering of its boards; higher wins | board order |
| **rank** | derived from position: further right first, then nearer the top of its sub-column. Never stored. | order, index |

`draft`, `closed` and `stranded` are holding columns, not sub-columns. A card in `draft` has not
entered the flow yet; its author submits it with `harness card submit`. A card in `closed` has
left the flow. A card in `stranded` lost its column; a human moves it into a named column with
`harness move`. `failed` and `awaiting_human` are flags, not sub-columns. A failed card cannot
continue. It keeps its sub-column, its WIP, and its workspace and branch until a human clears it;
the runner is dead. An agent slot is kept while a failed card is in `doing`; one that failed in
`done` holds no slot. A waiting card is blocked on a human. It stays exactly where it is and
keeps its WIP.

### Moves

| Term | Means | Not |
|---|---|---|
| **next** | exclusive successor(s) of a column, each with an optional predicate. Default: the next declared column | graph, edge, branch |
| **predicate** | condition on the card (facts and content) that selects one `next`. First match wins | rule, guard, query |
| **pull** | `published(here) → ready(selected next)` | promote, advance, push |
| **submit** | `draft → ready(entry)`: the author says the card is finished | publish, send, promote |
| **start** | `ready → doing`, allocating an agent | claim, dispatch, begin |
| **park** | mark a card `awaiting_human` after the current delegated phase; it keeps its sub-column | suspend, block |
| **interrupt** | kill the card's Pi run now, harvest, set `awaiting_human`, so a human can edit immediately | pause, cancel |
| **pause** | finish in-flight agent work, then stop allocating; the server stays up | suspend |
| **stop** | like pause, then bring the server down | shutdown, quit |
| **terminate** | hard-stop all agents and bring the server down | kill, abort |
| **full** | a column at its WIP limit | closed, blocked |

## Topology

One server on the developer's machine, given a list of repositories. Definitions are discovered
from each repo. Cards and state are not: they live in the harness store on the server host.

```
harness-server --repos https://github.com/acme/aurora,https://github.com/acme/rivermark

~/.ai-harness/
├── server.yaml                     # runtime config: agent count, model definitions
├── store/harness.db                # harness store: one SQLite database for all projects (ADR-0007)
├── repos/<project>/                # server's clone, always on main; pull/read only
│   └── .ai-harness/
│       ├── boards/*.board.yaml     # definitions only; not shared
│       ├── templates/*.md
│       └── harness.yaml            # which boards, in what order
├── workspaces/<project>/<ws>/      # pool of full clones of the project — reused across cards
│   ├── …                           # project under development; board-agent work and land happen here
│   └── .harness/card.md            # gitignored copy of the bound card; never a product commit
├── workspaces/<owner>/<repo>/session/<board>/ # board session clone shared by session agent and files API (not pooled); legacy workspaces/<project>/session/ preserved untouched
├── runs/<project>/<card>/                  # run records, logs, gate evidence — never committed
├── runs/<project>/boards/<board>/session/  # board session conversation (Pi session file, transcript, log, events); legacy runs/<project>/session/ untouched
├── skills/                         # embedded harness-generic skills and manifest.json
├── logs/server.log                 # the server's own operational log
└── logs/restart.log                # detached updater's record of each restart
```

The server embeds the harness-generic skills and reconciles them into `$SYSTEM_HOME/skills` on start: managed files are written atomically, stale managed files are removed, and unmanaged files are kept and warned about. The deployed directory keeps a `manifest.json` of managed files; reconciliation logs `WARN` `skills unmanaged file` for each unmanaged file and `INFO` `skills synced` with the `installed`, `updated`, `unchanged`, `removed` and `unmanaged` counts.

The store engine is **SQLite** with goose migrations ([ADR-0007](adr/0007-sqlite-goose-store.md);
schema detail is Technical design). Ownership and the clocks are Conceptual. Workspace pooling
and freshen are in **Workspace lifetime** and [ADR-0003](adr/0003-reusable-project-workspaces.md).

- **Project add / soft remove.** A repo that contains `.ai-harness/` becomes a project when
  added from its GitHub URL: the server clones definitions into `repos/<project>/`, registers the
  project in the store under a new UUID if it is not already registered, and starts serving it.
  The project's name is its GitHub `owner/repo`, so `acme/tools` and `other/tools` are different
  projects. Cloning does not bring in-flight cards; those
  live in the store. **`project remove` is soft.** The coordinator stops **pull** on that
  project (no `published → ready(next)`). Cards already in a column may **finish that column**
  (action, gates, publish — including `land` when that is the publish). No new **start** from
  `ready`, and no new cards into the project (`card new` / emit targets refused). When every
  in-flight column has drained, the project is **marked removed**: it is no longer served.
  Store, `repos/<project>/`, card workspaces, each board's session workspace, each board's conversation
  files, and runs stay on disk. Once the project is no longer served, new session messages are
  refused on every board; a removed or renamed board stops serving its live session, closes its
  subscribers and session stream with `board_gone`/`unknown_board` errors, and keeps its
  transcript, Pi directory, logs, events and workspace files. The conversation and tree remain
  until purge. A later **`project purge`**
  (not in this document’s command set as a hard requirement yet) deletes those traces; it is not
  implied by soft remove.
- **The project repo carries definitions and product code.** The store carries the board. A git
  clone of the app is not a portable record of cards or state. Portability of a board requires
  the store (and, for in-flight product work, any card branches that were pushed). What a restart
  can replay is in **Recovery**.
- **The server keeps one clone of each repo on `main` under `repos/<project>/`.** It is a
  **pull/read mirror**: definitions are read from it; the harness never merges, commits, pushes,
  or checks out another branch there. After product reaches remote `main` (or definitions are
  pushed), the coordinator pulls this clone. **Workspaces** are a pool of **full clones of the
  project**, reused across cards (not one forever-clone per card). While allocated, a card is
  bound to one workspace; agents work there without worktree restrictions: any branch, push
  `main`, or a PR. Coordinator **`land`** runs in that bound workspace, not in `repos/<project>/`.
  The card file in a workspace is a gitignored copy. Neither clone holds board state. A board's
  persistent **session workspace** is `workspaces/<owner>/<repo>/session/<board>/`, not in the
  pool and shared by that board's session agent and the operator files API (each board's
  conversation is under `runs/<project>/boards/<board>/session/`), with the board id validated
  as one path component ([ADR-0009](adr/0009-project-sessions.md)). The legacy project clone at
  `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
  `Manager.Ensure` callers, never by a board session agent. An empty non-clone directory is
  removed and re-cloned (`INFO session workspace repaired`); a non-empty non-clone path is
  refused with `ErrNotClone` without deleting its contents. See
  [ADR-0002](adr/0002-land-in-workspace-repos-pull-only.md) and
  [ADR-0003](adr/0003-reusable-project-workspaces.md).
- **Projects are served in the order you list them.** A `--repos` list naming the `ledger` repo
  before the `aurora` repo serves `ledger` first; within a project, board priority decides. **Selection** is the whole order.
- **Repository access is `git` and `gh`**, with whatever rights the host has granted them.
- **Agent runs are Pi**, installed on the host. The server spawns them through the runner wrapper
  in each card's workspace, and each served board's session agent in that board's session
  workspace; see **Runner wrapper (Pi)** and **Session**.
- **Several servers are fine across disjoint repos**, which is the escape hatch when a project
  needs dedicated attention. They share machine resources, so two servers do not double your
  agent capacity. One store per server; two servers must not share a `$SYSTEM_HOME`.

## Fetching

The human pushes board definitions to `main`. Product commits reach remote `main` through the
project's integration — a card branch the coordinator `land`s **in the card workspace**, or an
agent that pushes `main` from that workspace. The coordinator does not commit cards or state to
the project repo, and it does not mutate `repos/<project>/` except by pull. After product or
definitions move on the remote, it pulls `repos/<project>/`. It pulls (or fetches) before each
pass that has work to dispatch — not on a pass whose cached boards offer no move — so board edits
and on-`main` evidence are visible to the move it is about to apply.

Board **shape** (columns, WIP, `next`, gates, publish) is what the coordinator reads from
`repos/<project>/` on every pass — not from the card workspace. Prompt files and product code
live in the workspace; the board YAML that governs the card is the definition-clock mirror.
Definitions are **live**: an edit takes effect at each card's next decision point — its next
attempt, its next start, its next publish — and never mid-run, because a running action already
has its prompt and its gates. When that run finishes, the coordinator takes over again and uses
the current board. That means a board fix reaches cards without ceremony at the next decision.
The one hard case is a column that disappears while cards are in it: those cards are harvested,
their agent slot is released, the workspace returns to the pool, and they are moved to
`stranded`. Pushed branches remain on the remote. A human sends each one to a named column with
`harness move`.

An operator can pull definitions on demand through the command palette's **Reload board definitions** action without restarting the harness or losing the active card, panel, edit, view or zoom state. It calls `POST /projects/refresh?project=<owner/repo>`, which reuses the
current project's definition-clone pull and reload path; only that project's board selector
entries are fetched and replaced. When the current board is still served the board re-renders
in place. If the board disappeared, the unsaved-edit guard runs before selecting the saved or
first remaining board of the same project, or the empty state `No boards served for <project>.`
when the project serves none. A failed pull keeps the previous definitions serving and shows
the inline error notice; other projects are untouched.

An operator can also add a project from the command palette's **Add project from GitHub**
action. Before registration the harness preflights the GitHub repository read-only: it
checks that `main` exists and that `.ai-harness/harness.yaml` is present and valid, without
writing the store, a definition clone or the board cache. A missing `main` branch, missing
harness or invalid harness is reported inline in the dialog and the project is not
registered; an already registered project is selected from the preflight without a second
registration. Only an accepted add merges that project's boards into the selector, and the
unsaved-edit guard runs before switching boards. No message echoes the raw input or
credentials. In the add-project dialog, a repository with `main: true` and a missing or invalid
harness hands off to the setup wizard instead of registering; a repository with `main: false`
stays inline with the missing-`main` message.

For a repository that is not ready to register, the harness can propose a setup through
`POST /projects/setup`: a transient onboarding run inspects the repository statically in a
temporary inspection workspace with a harness-owned skill and returns a reviewed proposal of
`.ai-harness/` files and commands for the operator to confirm. Setup never writes the store,
commits, pushes or registers anything, and never executes repository code or copies secrets.
Setup workspaces and in-progress proposals are discarded on failure, cancel, shutdown or the
next setup, and a server restart discards in-progress proposals. While the setup agent runs,
the wizard shows visible evidence of life: the current phase (`preparing`, `proposing` or
`validating`), elapsed time, a liveness line with last-activity age that turns quiet after 30
seconds, and a bounded recent-activity list of phase notes and safe tool-call starts; on
failure the tail is retained so the operator can see where the run stopped. Assistant prose,
tool results, retries and raw events never appear in that activity, and activity is never
logged or persisted.

After the operator reviews and approves a proposal, the harness publishes it to a unique setup
branch named `harness-setup-<session-id>` based on latest `origin/main`, committing only the
reviewed `.ai-harness/` files with the fixed message `chore: add ai-harness project setup` and
pushing without force. It never writes `main`, auto-merges, opens a pull request through a forge
API or deletes a remote branch; the operator merges the setup branch on GitHub. The harness then
checks latest `origin/main`: when that tree loads as a valid harness project with at least one
board, it registers the project through the existing registry and discards the setup workspace.
Loading the merged tree means squash and rebase merges are accepted without an ancestry test.
Until then the session stays `applied` and can be retried; nothing is registered from the setup
branch itself, and cancelling an applied session cleans only local state while the pushed branch
remains on GitHub.

## Recovery

The coordinator writes the store while doing things to git that git will not undo. There is no
transaction spanning the two, so the design does not pretend there is one. Instead it bounds the
damage:

- **Git is the judge for product effects.** Anything irreversible in the repo leaves a trace in
  git. On start, the coordinator reconciles store allocations and open intents against the repo
  rather than trusting the store alone for those effects.
- **Write-ahead intent.** Before an irreversible transition — a `land`, an emit, a close — the
  coordinator records the intent in the same store write. After the effect it replaces the intent
  with the result. An intent found at startup is resolved by asking git (for `land`) or the store
  (for emit/close) what actually happened.
- **Idempotent effects.** Creating a workspace, creating a branch, creating store card entries,
  and landing a branch all check whether they already happened before doing anything.
- **Optimistic store writes.** Store mutations are guarded by a monotonic `seq`. A write that
  finds `seq` has moved when this coordinator did not move it means something else wrote the
  store, and the server refuses rather than overwrites.
- **Refuse to guess.** If reconciliation finds a disagreement it cannot resolve, the server does
  not start the loop. It reports and waits.

### Same host, new host

The table below is a restart on the same host. The store, workspace clones, card branches, and
run logs are still on disk, and reconciliation can ask them what happened.

A new host has definitions from the project repo once it clones. It does not have the store,
workspaces, run logs, or card-branch commits that were never pushed. Without a restored store
there is no board to run. Where a restored store describes an allocation whose branch is not
available, the effect cannot be replayed. The server reports those cards and does not start the
loop.

What each window resolves to:

| Crash point | On start |
|---|---|
| After an apply intent is written, before the child store entries | The intent names the children; create the missing store entries. A held emit is not an apply: the ids are recorded and the entries wait until every target has room. |
| After a product push or land, before the store write | Remote `main` has the work; after pull, `repos/<project>/` shows it — complete the transition in the store. |
| After a store write that did not finish | Re-read `seq` and replay; refuse if `seq` moved elsewhere. |
| After the store write, before the git effect | The intent is open; re-run the effect. |
| While a command or agent run was in flight | The run is marked `interrupted` with the run summary `server stopped before the run reported`; the card goes back to the bottom of its column's `ready` with its attempts cleared, and its workspace returns to the pool. The step runs again from the column's action on the next start. |

None of this is correct unless every effect is idempotent. That is the property to enforce in
code, and it is worth more than any amount of store-file structure.

## Invariants

These are the load-bearing rules. Everything else is negotiable.

1. **Single writer, through the coordinator only.** The server owns the harness store: every
   card's content, facts, position, flags, and allocations. Clients call the API and never write
   the store. Actions return facts; the coordinator records them and harvests card content after
   a run. The loop's own transitions — pull, start, gates, publish, `land`, an emit — are the
   same process. WIP, a failed card holding its slot, a held emit, and recovery by replay are
   true because board-clock data changes only in those writes. If `seq` moved and this
   coordinator did not move it, the server does not start the loop.
2. **Product `main` holds definitions and code, not the board.** Card content and state live only
   in the store. The workspace copy of a card sits in a gitignored directory and is never a
   product commit. Workspaces are reusable full clones of the project, so agents are unrestricted
   like people: any branch, push to `main`, or a PR. How product commits reach remote `main` is
   the project's integration. `branch`: the agent prepares a card branch; the coordinator's
   `land` integrates that work onto `main` **in the bound workspace**, then pulls
   `repos/<project>/`. `main`: the agent may commit and push `main` from the workspace; there is
   no `land`. `repos/<project>/` is pull/read only. Agents on the same project **collide like
   people** — concurrent pushes and merges are ordinary git contention, not something the harness
   serializes away. Detailed git mechanics (merge vs rebase, conflict loops) are not
   conceptual; see [ADR-0002](adr/0002-land-in-workspace-repos-pull-only.md) and
   [ADR-0003](adr/0003-reusable-project-workspaces.md).
3. **One coordinator per project store.** Two would both write the store and clobber each other.
   Several servers across disjoint repos (and stores) are fine.
4. **Cards are self-contained context packets.** Everything the work needs — the fields and
   sections its template declares, such as scope, tasks and acceptance criteria — is in the card.
   An agent needs no conversational memory to work one.
5. **Board agents never see the board.** A board agent is handed one materialized card, one
    column's action, one card workspace. It does not know or care what else is in flight, and it
    does not call the API for board mutations. Its appendix carries a one-line Parent pointer, and
    it may use the read-only `harness card show --json` to follow that pointer; mutating harness
    commands stay forbidden. A **session agent** is not a board agent: it is
    the operator's interactive Pi in that board's session workspace clone. It may call the same API
    the operator uses (cards, answer, restart, agents, git including `main`) because it is acting
    as the operator. It still never writes the store except through the API (invariant 1).
    Binding: [ADR-0009](adr/0009-project-sessions.md).
6. **Agents do; the coordinator verifies.** Gates never run inside the agent's run.
7. **WIP gates entry, and `unlimited` disables it.** All four sub-columns count. No card enters a
   column while its total is at `wip`, except a `rework` hop: it queues the card in the target's
   `ready` even when the target is at or over its `wip`, so the target total may temporarily exceed
   `wip`; ordinary entry stays refused while total is at or over `wip`. A column at its limit is
   **full**, which is what makes published-but-unpulled work block new starts.
8. **A card enters `doing` only when work actually starts on it.** A column that runs an agent —
   an agent action, an `llm` gate, or an agent publish — takes its allocation with the
   `ready → doing` move. Its **workspace** is held until the card reaches `published`, while its
   **agent slot** is released when the card reaches `done`: nothing in `done` runs Pi, so the
   workspace (not the slot) holds the line there. A `failed` card still in `doing` keeps its slot
   until `restart` or an exhausted column's `rework` hop clears it (invariant 17); one failed in
   `done` holds no slot. After release the workspace returns to the pool and the next start
   freshens (possibly another workspace). Columns are never pre-filled with cards nobody is
   working on.
9. **The pull is separate from the start.** `published(here) → ready(selected next)` moves a
   published card without an agent, as soon as the selected successor has room. The successor is
   exclusive: one card, one column, one `next` at a time. `ready → doing` is the start, and only
   that move allocates.
10. **One owner per card.** Ownership is an explicit record. Liveness is observed from the
    runner's event stream, not guessed from a timer.
11. **One owner per workspace, one phase at a time.** The **workspace** holds work in progress
    for the card. An **agent slot** may be held for the whole column while **Pi runs only when
    there is agent/`llm` work** — idle between phases, during card/command/human gates, while
    `awaiting_human`, or after a failed run with the slot still held. Delegated phases on that
    workspace are serial: action → gates → publish (including `land`) never overlap. `interrupt`
    kills a live Pi run if any; otherwise it applies after the current non-Pi phase.
12. **The coordinator loop never waits.** It delegates Pi runs, command runs, and gates, then
    continues. Completions are observed on a later pass. Cards wait; the loop does not.
13. **Gates, then publish.** A card leaves `doing` only when every gate passes, and leaves `done`
    only when its publish action succeeds. A gate may also **wait**: waiting leaves the card where
    it is, counts no attempt and never marks it `failed`, and never bypasses WIP. A column may
    also declare a pre-start `wait.published` hold, which keeps a ready card in `ready` under the
    same terms — no attempt, not `failed`, no workspace or slot, WIP kept — until the listed
    dependencies publish their plans.
14. **Pi only, behind the runner wrapper.** The coordinator never shells to `pi` itself and never
    embeds a second agent product. Every board-agent action, agent publish, and `llm` gate goes
    through one wrapper the server owns: spawn Pi in the card workspace, stream events, collect
    structured output. A **session** uses the same wrapper in interactive mode: spawn (or resume)
    Pi in that board's session workspace clone, stream events, accept further prompts; there is no
    `output_schema` because the operator is the collector. Values a board agent returns are
    structured; prose stays inside the card. A later backend is allowed only if it implements
    that same wrapper — it is not planned.
15. **Recovery is replay.** Every effect is idempotent, and every irreversible transition records
    an intent before it runs. Startup reconciles the store against git for product effects and
    resolves open intents; it never guesses. Replay of an open apply intent creates the children
    named there with their `parent_id` and does not mint new ids. A held emit waits.
16. **An emit is applied once.** The coordinator validates it and records the child ids and their
    parent relation in that write. If every target has room, one store write creates the children
    in the target `ready` with `cards.parent_id` set to the emitting card; the emit never closes
    the parent. The parent content stays in the store. A `delivering` idea later closes only when
    its `children-closed` gate sees every child `closed`. If a target lacks room and the emit still
    fits in its `wip`, the validated emit is held and the action is not run again. If the emit is
    larger than a target's `wip`, it can never land, and the card is marked `failed`.
17. **A failed card holds the line.** It keeps its sub-column, its WIP, and its workspace and
    branch until a human clears it with `restart` — unless the column declares where its failure
    goes: on attempt exhaustion or a failed `land` publish a column with `rework` sends the card
    back to its target's `ready`, releasing its workspace and agent slot and recording
    `rework_from` and `rework_count`, while the count is below `rework.limit`. A rework hop queues in the target's
    `ready` even when the target is at or over its `wip`, so the target total may temporarily exceed
    `wip`; only reaching `rework.limit` marks the card `failed` in place. The runner is
    already dead. A card failed in `doing` still holds its agent slot so the pool cannot spend
    it on another card; in `done` the slot was already released as the card entered `done`,
    because nothing in `done` runs Pi, and the **workspace** is what holds the line there.
    Releasing the workspace, or moving the card aside, hides a process defect and lets the
    board keep producing it. A card whose **publish** failed is failed **in `done`**: it keeps
    its workspace and branch there, and `restart` clears `failed` and the attempt count **in
    place**, so only the publish runs again (unless `--to-action` sends it back to the action).
    Every other failed card goes back to its column's `ready`, releasing workspace and slot.
18. **Card content and status share the board clock.** The server owns the card. While a
    workspace is bound, freshen/materialize copies the card into the workspace; the end of the
    action, the gates, and publish each harvest it back. A human edit writes the store and
    rematerializes so both stay in sync. Content never waits on a product merge. Ordinary
    `card edit` is refused while a run is in flight; `interrupt` then `card edit` is the
    stop-now path. Every dispatch writes the current card to the workspace card file.
19. **Card workspaces are reusable project clones.** They are full clones of the project (not
    worktrees), pooled and bound to a card only while allocated. On **start**, the coordinator
    **freshens** the workspace (discard uncommitted changes; clear prior card file and that
    workspace’s run logs; check out the needed branch and pull; materialize the card). When the
    allocation ends, the workspace returns to the pool. Disk is managed by reuse; operator purge
    may shrink the pool but is not the primary valve. See [ADR-0003](adr/0003-reusable-project-workspaces.md).
    A served board's **session workspace** is not in this pool (invariant 20).
20. **One session per board.** Every served board has at most one session, keyed by
    `(project, board)`; the session agent's persistent session workspace clone is that board's
    own `workspaces/<owner>/<repo>/session/<board>/`, shared by the board's session agent and
    the operator files API, and each board's conversation runs under
    `runs/<project>/boards/<board>/session/` with Pi state, transcript, log and events; legacy
    `runs/<project>/session/` files are neither read nor deleted. The legacy project clone at
    `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
    `Manager.Ensure` callers, never by a board session agent. The workspace is never pooled with
    card workspaces and never freshened by a card start, and uncommitted work persists until
    `/reset`. The board id is one path component: `.`, `..` or a path separator is refused and
    never joined. Each served board's Pi occupies its own **session seat**, not an agent slot, so
    each served board may hold one session Pi beside N and chatting never counts against N or
    WIP. Closing a client does not end the session; Pi may idle-exit and resume from that
    board's session file on the next message. `/new` discards only that board's conversation,
    leaving the workspace and every other board untouched. `/reset` [`branch`] always fetches,
    then discards uncommitted and untracked files and checks out `origin/main` or
    `origin/<branch>` in that board's session workspace clone (only the selected board's turn is
    aborted). Removing or renaming a board stops its live session, closes subscribers and
    rejects further operations with `unknown_board`, retaining its files. The session prompt is
    the first regular `.ai-harness/prompts/session/<board>.md` then regular
    `.ai-harness/prompts/session.md`, otherwise none, and another board's prompt is never used.
    Tree, read, write, status and diff operate on the same board session clone (created with
    `EnsureBoard`, never shared between boards), and paths stay confined inside that clone. An
    empty non-clone directory is removed and re-cloned (`INFO session workspace repaired`); a
    non-empty non-clone path is refused with `ErrNotClone` without deleting its contents. The
    runner refuses a missing, non-directory or non-clone session workspace before it spawns Pi. Binding:
    [ADR-0009](adr/0009-project-sessions.md).

## Domain model

| Concept | Meaning |
|---|---|
| **Project** | One application, one git repo. Holds `.ai-harness/` definitions. |
| **Store** | Server-owned board data for one project: card content and state. |
| **Board** | Per-project flow: columns, WIP, actions, gates. Never shared. |
| **Board freeze** | Per-board server-owned flag stored in the store, never board YAML; `POST /boards/freeze` and `POST /boards/resume` set it. A frozen board withholds agent admission only: no `Start` into a column needing an agent slot and no agent `Dispatch`, while command, land, human, card, check, finish, publish, pull and diagnostic moves continue, in-flight agent runs finish normally, and `restart` is refused with `board frozen — resume the board first` because it can re-enter an agent action. |
| **Card** | The unit of work. Content and position both in the store. |
| **Card priority** | `high` or `normal`, default `normal`. Deliberately rare. Never creates room. |
| **Template** | A card shape in `.ai-harness/templates/`: declared fields, declared sections, and guidance. Says what a card can hold, not when it must hold it. |
| **Field** | Authored `key → value` in the card's frontmatter, declared by the template. Agents and humans edit it through the card. |
| **Fact** | `key → value` evidence recorded on the card. Written only by the coordinator. |
| **Parent** | The card that emitted this card, stored as nullable `cards.parent_id`, set or cleared only through `PUT /cards/{ref}/parent`, protected from ordinary content edits (a supplied content `parent` is discarded with a note) and shown as a one-line pointer to board agents. |
| **Child** | A card whose `cards.parent_id` names another card; a card's children are derived by query, never stored as a fact list. |
| **Delivering** | The declared ideation column after `refine` that holds an idea until its `children-closed` `card` gate sees every child `closed`. It is a normal flow column, not a holding column. |
| **Rank** | Derived from position, never stored: further right first, then nearer the top of its sub-column. |
| **Column** | A position on a board: one action, zero or more gates, an optional publish, a `next`. |
| **next** | Exclusive successor list. Default: the next column in the board's declared order; after the last, `closed`. May name a preceding column (rework). |
| **Sub-column** | `ready`, `doing`, `done`, `published`. All four count to WIP. |
| **Holding column** | `draft`, `closed` and `stranded`. Outside the flow, not subject to WIP. |
| **failed** | A flag on a card that cannot continue. It stays in its sub-column and keeps its WIP and its workspace and branch after the runner is dead; an agent slot is kept only while it is in `doing`, and released when the card reaches `done`. A human clears it with `restart` (retrying only the publish in `done`, or with `--to-action` sending it back to its column's action and discarding the workspace; `--fact` merges facts). An exhausted column with `rework` sends the card back instead while its bound allows, queuing in the target's `ready` even when it is at or over its `wip`; only reaching the bound sets the flag in place. |
| **Runner** | The server's Pi wrapper. Only agent backend. |
| **Agent** | One running Pi process: a board agent (a card) or a session agent (a served board's session). |
| **Agent slot** | One unit of board-agent pool capacity. Not a session seat. |
| **Session** | The one interactive conversation a served board may have, keyed by `(project, board)`. Not a card. |
| **Session workspace** | Persistent board session clone at `workspaces/<owner>/<repo>/session/<board>/`, shared by that board's session agent and files API; conversation per board under `runs/<project>/boards/<board>/session/`; legacy project clone at `workspaces/<project>/session/` preserved untouched and never used by a board session agent. Not a pooled card workspace. |
| **Session seat** | Dedicated capacity for that board's session agent; not counted against N. |
| **Action** | The work performed at a column: `human`, `agent`, or `command`. |
| **Publish** | Runs after the gates. Default `keep`. May be `command`, `agent`, `human`, or `land`, and may emit children linked by `cards.parent_id`. `land` integrates the card's commits onto `main` in the card workspace for a `branch` project. An emit does not close the parent; a `delivering` idea closes only when its `children-closed` gate passes. |
| **Integration** | Project choice: `branch` (coordinator `land`) or `main` (the agent may push `main`). |
| **Gate** | An executable acceptance criterion: `card`, `command`, `human`, or `llm`. |
| **Attempt** | One action run for a card in a column. Counted per column, reset on pull. A run the model gateway could not serve (`unavailable`: transport failure, HTTP 402/429/502/503/504/529, or provider billing/quota refusal) is not an attempt: the card stays in place with its workspace and agent slot, and the coordinator retries it after the per-project model backoff. |
| **Allocation** | `(card → workspace, branch, agent slot?, started_at)`. Taken at `ready → doing`; the workspace is held until the card is `published`, the agent slot only until the card reaches `done`. Reserves the slot and owns the workspace WIP; it does **not** mean Pi is running the whole time. |
| **Workspace** | A reusable full clone of the project, pooled for cards. Bound to a card while allocated; freshened on start; returned to the pool when the allocation ends. Not a worktree and not the session workspace. |
| **Held emit** | A validated emit recorded on the card until every target has room. Applied once. The action is not run again. |
| **Verdict** | Structured output of an `llm` gate: pass/fail + reasons. |

## Board definition

Each project carries its own boards under `.ai-harness/boards/`. They are versioned with the
code they govern, reviewed like any other change, and never shared between projects. Boards are
configurable project configuration loaded from `.ai-harness/` and parsed and validated by
`internal/board`; the harness hard-codes no board layout, and a project defines its own columns,
actions, gates and flow as documented in [board-reference.md](board-reference.md).

A board's freeze state is server-owned store state, never board YAML. The server seeds the boards
already served at first rollout active, records later first-seen boards as frozen, and keeps
flags across restarts and a board disappearing and returning. `GET /boards` and the board stream
carry required `frozen` (defaulting to frozen when no state is stored), and
`POST /boards/freeze` and `POST /boards/resume` set one board or every served board and report
each board's `in_flight` agent-run count. Freeze is per board: another board of the same project
keeps admitting agent work.

On a frozen board the coordinator withholds `Start` into a column that needs an agent slot and
withholds agent `Dispatch` at a card's current step, while command, land, human, check, finish,
publish, pull and strand moves stay selectable in the same pass. Existing runs are not stopped:
`Complete` accepts their result and the card's checks, finish, publishes, pulls and manual
actions keep working. Agent runs already in flight finish normally; card create, edit, submit,
delete, answer, move and diagnostics continue. `restart` is refused on a frozen board with
`board frozen — resume the board first` before any card, fact or event write, because it can
re-enter an agent action. The card service re-reads freeze state inside the write transaction, so
a freeze landing after coordinator selection refuses the agent start or dispatch rather than
starting a run; the coordinator treats that raced refusal as a quiet board-turn end and retries
after resume or any wake. A successful freeze or resume wakes the coordinator after commit
without writing card events, runs or report/cycle-time rows; a failed mutation does not wake it.

```yaml
# .ai-harness/boards/delivery.board.yaml
id: delivery
version: 1
entry: intake

columns:
  - id: intake
    wip: unlimited              # no limit
    description: "Confirm the card is specific enough to build."
    action:
      type: human
      prompt: "Confirm the card is specific enough to build."
      description: "A human sharpens the card before any work starts."

  - id: build
    wip: 2
    description: "Build and quality-check the card."
    action:
      type: agent
      prompt: prompts/build.md
      description: "The build agent walks the Task graph; attempts climb the ladder."
      budget: 45m
      escalation:
        - { attempts: 3, model: cheap, description: "Fast model for the first attempts." }
        - { attempts: 2, model: strong, description: "Strong model when fast is stuck." }
    gates:
      - id: shape
        type: card                  # checked by the coordinator; no process, no model
        description: "The card is complete: required fields, sections and checklists."
        require:
          fields: [estimate]
          sections: [Implementation notes]
          checklists: [Tasks]       # every box ticked
      - id: unit-tests
        type: command
        description: "The project's test suite passes."
        run: pnpm test
        timeout: 10m
      - id: design-fidelity
        type: llm
        description: "The change matches the intended design."
        model: strong
        prompt: prompts/verify-design.md
    publish:
      type: keep                # default: the card itself moves to `published`
      description: "Keep: publish the card, land nothing."

  - id: review
    wip: 1
    description: "Review the branch."
    action:
      type: agent
      prompt: prompts/review.md
      description: "The review agent reads the diff; a retry sees the same diff."
    rework: { column: build }       # attempt exhaustion sends the card back

  - id: merge
    wip: 1
    description: "Prepare the branch for landing."
    action:
      type: agent
      prompt: prompts/merge.md      # prepare the branch: rebase, resolve conflicts
      description: "The merge agent rebases and resolves conflicts."
    publish:
      type: land                     # coordinator lands product onto main in the card workspace
      description: "Land: fast-forward main to the card branch head."
```

Rules:

- A column with an action requires `wip`; `wip: unlimited` disables the limit.
- A column, an action, a gate, a publish and each escalation rung may carry a free-form `description`.
  The coordinator ignores prose — it changes no behaviour — and the text is served in the board snapshot as the column's `definition`
  beside the rendered summary. Unknown keys still error,
  including a misspelt `description`; `rework` has no description because its target and limit
  are self-describing.
- A card is in **exactly one column**. `next` never puts it in two. Parallel occupancy is out of
  scope; AND-join is out of scope. Several columns may name the same successor (OR-join): that is
  only “more than one place can pull into this `ready`.”
- **`next` defaults to serial.** Omit it and the successor is the next column in the board's
  declared list; after the last column, `closed`. The list order is also rank (“further right”).
  To choose among successors, declare `next` as an ordered list of `{ column, when }`. `when` is a
  predicate over the card's facts and content. First match wins. A row with no `when` always
  matches and is the catch-all. `column` may be any board column or `closed` — including a
  **preceding** column. That is how rework happens: leave `published` and pull back into an
  earlier station's `ready`. The board is still not a job graph; the card still occupies one
  column. Cycles are allowed when a board author writes them.

```yaml
  - id: review
    wip: 1
    action:
      type: agent
      prompt: prompts/review.md
    next:
      - { column: build, when: "{{facts.needs_rework}}" }   # back to a preceding column
      - { column: merge, when: "{{facts.pr}}" }
      - { column: closed }
```

  The predicate expression language is not frozen here — see **Open decisions**. The coordinator
  evaluates `next` at pull, on the card as it stands in `published`. The first matching successor
  is the only candidate. If that column is **full**, the card stays in `published` and waits; later
  rows are not a bypass of WIP. If no predicate matches, the card is marked `failed` where it
  stands — the board gave no successor. If the selected column does not exist, the card goes to
  `stranded`. A pull into any column — forward or back — resets that column's attempt count, same
  as today.
- A column may declare where its exhausted failure goes with `rework: { column, limit }`.
  `column` must name another open column on the board (not itself, not `closed` or `stranded`);
  `limit` defaults to 1 and must be at least 1. When a step in that column fails and the
  column's attempts are used up, the card moves to the bottom of the target column's `ready`
  with `step`, `attempts` and `failed` cleared and its workspace and agent slot released. The
  coordinator records `rework_from` (the column that sent it) and `rework_count` (how many
  rework hops the card has made) on the card, and the next run in the target is prompted with
  the failure evidence from the source column. A rework hop queues in the target's `ready` even
  when the target is at or over its `wip`, so the target total may temporarily exceed `wip`;
  ordinary `Submit`, `Pull` and `Move` entry stays refused while total is at or over `wip`. Only
  reaching `rework.limit` marks the card `failed` in place as usual, and `restart` still
  recovers it. Rework is only on attempt exhaustion or a failed `land` publish. `next` predicates
  remain uninterpreted.
- A column may declare a pre-start wait with `wait: { published: [<field>] }`. The list names at
  least one non-blank, unique card list field (the same way `require.closed` names fields);
  unknown keys inside `wait` are errors. A ready card whose column has that wait is held while
  any dependency named by a listed field has not published its plan, using the position
  predicate in the gate section below; a board column without `wait` keeps its current
  behaviour. The card's definition serves the declared `wait.published` list only when set.
- Every board has three holding columns, `draft`, `closed` and `stranded`. None is declared in
  the config and none is subject to WIP. `closed` is the drain; if it could fill, the rightmost
  column could never be emptied. A `next` of `closed` is always open. `draft` is where a card
  waits for its author, so it never holds up the flow.
- Gates run in the order the board declares and stop at the first failure. The coordinator
  never reorders them, so putting cheap `command` gates before expensive `llm` gates is a
  board design choice, not a harness rule.
- A `card` gate checks the card against its template and the gate's `require` list: each named
  field is present and valid for its declared type, each named section exists and is not empty,
  and each named checklist section has every box ticked. A board does not fix which templates
  reach a column, so names are checked against the card's own template when the gate runs: a
  name that template does not declare is an unmet requirement, not a pass. Requirements
  accumulate by placing gates: a later column requires more because its gate lists more, not
  because the template knows about columns. A failing `card` gate reports every unmet
  requirement at once, and that list is what the retry prompt receives.
- A `card` gate may also require the card's header `title` — `require: { header: [title] }` —
  and reports `title: missing` when the stored title is blank after trimming. `title` is the
  only header key that can be required; the rest are harness-set. This check is ordinary: the
  gate fails and retries like any other unmet requirement, and never makes the card wait.
- A `card` gate may require that the cards named by a list field — `require: { closed: [<field>] }` —
  are `closed`, so a card waits in its column until every card it depends on is closed. Unlike
 every other result, this gate has a third outcome: **waiting**. This is the post-start,
 **closed** dependency wait: nowhere else in `doing`, `done` or `published`, or at a `card`
 gate without a `closed` requirement, do open or unresolved dependencies stop the coordinator
 from dispatching, checking, finishing, publishing or pulling a card. A waiting card stays
 where it is, counts no attempt, is not `failed`, binds no workspace and holds no agent slot;
 the coordinator re-checks it on later passes, so it moves on as usual once every dependency
 is `closed`. `closed` is the only column that satisfies this wait; `failed`, `stranded`,
 `draft` and every flow column keep it waiting. An entry that matches no card or more than one,
 and a dependency cycle, keep the card waiting with that reason visible on the card. A failed
 dependency also keeps it waiting and is named in the resolver's required `waiting_reason` as
 `failed dependency <id>`, alongside a cycle path or unknown/ambiguous ref; `waiting_reason`
 is empty when the card is not waiting and is shown on the card. Waiting never bypasses WIP.
- A column may also declare a **pre-start, published** wait — `wait: { published: [<field>] }` —
  owned by the column rather than by a `card` gate. A card in `ready` of that column is held
  while any dependency named by a listed field has not published its plan. It stays in `ready`,
  counts no attempt, is not `failed`, binds no workspace and takes no agent slot; the coordinator
  keeps its WIP place, skips its `Start`, and may start another ready card in the same pass.
  "Published its plan" is a position predicate on the dependency, evaluated on the same board:
  a dependency in `closed` is published; one in a column that declares `wait.published` for
  that field is published only in its `published` sub-column (the gates and publish are done);
  one in any other flow column with a sub-column has left the waiting column and is published;
  a dependency in `draft`, `stranded`, a column not on the board, a waiting column before
  `published`, or an unresolved, ambiguous or self reference is not published. A cycle is not
  refused here: its members simply have no published plan yet and wait. The deps `card` gate's
  `closed` wait is unchanged and composes with this pre-start wait: plan waits for publication,
  deps waits for closure, and its `waiting_reason` carries the cycle path, unknown or ambiguous
  ref or `failed dependency <id>` sentence (empty when not waiting) and is shown on the card.
  The card read and board positions carry required `waiting_to_start`, true only for a held
  ready card, and its face shows `Waiting — dependencies unpublished`. Boards without `wait`
  behave as before.
- A `card` gate may instead require that every entry of a list field —
  `require: { resolved: [<field>] }` — *resolves* to exactly one existing card on the board, in
  any column, `closed` included. An entry naming no card, several, or the card itself is an
  unmet requirement and fails the gate like any other, so the run is stuck and the retry prompt
  carries the reason; it never makes the card wait.
  A resolved `depends_on` graph with a cycle is unmet and fails the gate rather than waiting.
- An `llm` gate is a Pi run with a verdict-only contract, so it uses the same runner wrapper. The
  prompt carries the criteria: what counts as `pass`, and what each `fail` reason must point at.
  Without that, the gate invents a different standard on every run and stops being a gate.
- Boards do not name a runner. `type: agent` and `type: llm` always mean Pi via the server
  wrapper. Model choice stays on the board as a **server-defined name** (`cheap`, `strong`, …);
  the server maps that name to the Pi invocation. Prompt paths are relative to the workspace
  (the project under development), or absolute via `$PROJECT_HOME` (project) /
  `$SYSTEM_HOME` (harness root).
- `publish` is optional and defaults to `keep`: the card itself moves to `published` for free.
  An override can be deterministic (`command`), an agent, or a human, and may emit cards.
  `land` is the coordinator merging the prepared **product** branch onto `main` **in the card
  workspace** when the project's integration is `branch`; the card then moves to `published` in
  the store. When integration is `main`, the agent may push `main` and the column does not use
  `land`. An emit writes the children into the target's `ready` with `cards.parent_id` pointing at
  the emitting card and does not close the parent. A `delivering` idea leaves only through its
  `children-closed` gate once every child is `closed`.
- Boards carry no ordering of their own. Which board is served first is a project decision —
  see **Project config**.
- Preparing a branch and landing it are different, and only a `branch` project lands through the
  coordinator. An action may prepare the card branch and open a PR. `publish: land` is the
  coordinator integrating that work onto `main` in the **same workspace**, then pulling
  `repos/<project>/`. `land` merges product code only; the card file is gitignored and already
  harvested into the store. Agents collide like people: concurrent integration is ordinary git
  contention. A branch that no longer rebases onto `main` is caught before land: build's first
  step rebases the card branch onto `origin/main` and pushes it with a lease, so the agent
  resolves the conflict with the card's context: a deterministic `rebase` column between `build` and `review` rebases and pushes immediately before review starts; on a conflict it aborts the rebase and sends the card back to `build` through `rework` naming the conflicted files. `review` and `pr` keep a deterministic `conflict-free` gate, so a conflict that appears after the pre-review rebase goes back to `build` through `rework`.
  If a conflict appears after that check, or any other land publish fails, the failed publish follows
  the land column's declared `rework`: `land` sends the card back to `build` through `rework` with
  the conflicted files (or the failure) as evidence, and fails in `done` in place only when the land
  column declares no rework target or the limit is spent, leaving a human to fix the branch and run
  `restart`. Before a land is dispatched, the
  coordinator checks the branch head's `.ai-harness/` (boards and templates) with the running
  server's own loaders: if any served board or template there would be invalid, the card stays
  parked in `done` of its land column — not `failed`, with no run, attempt or event, `main`
  untouched, the coordinator logging `INFO card waiting` with `reason: "config_unloadable"` —
  skipped while parked so other cards keep moving; it is re-checked when the card leaves and
  later re-enters `done`, not on later passes while it stays parked.
  After the operator rebuilds and restarts the server with the new code from that branch, the first pass dispatches the land normally.
  As a backstop, before moving `main`, `land` loads the branch head's `.ai-harness/` again: if
  any served board or template there would be invalid, `land` refuses — `main` is untouched,
  the card fails in `land`, and the reason names the file, the error, and that the server must be
  rebuilt and restarted with the new code from that branch before retrying. Once `main` has moved,
  the land has happened: a post-land board reload that turns invalid or loses the card's column
  never fails the landed card — it closes, keeping its `facts.sha`. On-`main` evidence
  is the card branch tip that a land pushed — proved by its landed marker ref and recorded as
  `facts.sha` — reachable from `main` in the pulled `repos/<project>/` mirror. Binding:
  [ADR-0002](adr/0002-land-in-workspace-repos-pull-only.md).
- A `main` project does not use `land`. The last column's agent action may commit and push
  `main` from its workspace clone; publish is typically `keep`. After a product push, the
  coordinator pulls `repos/<project>/`. Card content stays in the gitignored directory either way.

### Command actions

A column whose work is deterministic does not need an agent:

```yaml
  - id: format
    wip: 1
    action:
      type: command
      run: pnpm prettier --write .
      timeout: 5m
```

The command runs in the card's workspace with the **Environment** contract. It may write
`{ "summary": "...", "facts": { ... } }` to `$HARNESS_OUTPUT`. Exit `0` is `ok`; anything else is
`stuck`, and a stuck command that supplies no summary of its own reports the last 15 trimmed
non-empty lines of its run log. Gates and publish then run exactly as they do after an agent
action. The coordinator
harvests `$HARNESS_CARD` at the end of the action, the gates, and publish.

Two differences from an agent action: there is no model, so no escalation ladder — attempts
default to 1 and the board can raise them. And the agent slot belongs to the *column*, not the
action: a column reserves one if anything in it runs an agent — an agent action, an `llm` gate, or
an agent publish. A column made only of `command`, `human` and `card` steps runs without one. A command
action followed by an `llm` gate still needs an agent, and will not start without one.

The ideation board is the same shape: `capture` (human + `card` gate), `shape`, `release`,
`refine` (agent whose publish action emits children linked by `cards.parent_id` onto the target
board), and `delivering` (a normal declared column after `refine`, unlimited WIP and keep
publish, with a `children-closed` `card` gate that waits until every child is `closed`). The `delivering` gate requires `children_closed: true`, and the idea moves through `delivering` to close only once that gate passes.

## Project config

`.ai-harness/harness.yaml` binds a project to its boards and decides how they are ordered.

The project's name is its GitHub `owner/repo`, so `harness.yaml` does not name it.

```yaml
integration: branch   # branch | main
boards:
  - { id: ideation, priority: 2 }   # higher number is served first
  - { id: delivery, priority: 1 }
```

`integration` is the project's philosophy for product commits. `branch` — work stays on the card
branch until the coordinator `land`s it in that workspace. `main` — the agent may push `main`
from its workspace clone; there is no `land`. The coordinator only reads the value. Workspaces
are full clones so either philosophy can run without worktree checkout limits.
`repos/<project>/` stays a pull/read mirror of `main`. Agents on one project collide like
people; the harness does not invent a global lock on `main`.

Priority is strict and a higher number is served first. The coordinator works through boards in
that order and does not look at a lower board while a higher one has an eligible card, so a
higher board that always has work never yields. Everything about *why* one board is served before
another — human pace, background throughput, how much WIP a board's columns allow — is board and
project design. The coordinator only reads the number.

Project onboarding uses the same config. Until `.ai-harness/harness.yaml` exists on `main`, a
repository cannot be registered: a disposable setup workspace and harness-owned onboarding skill
propose `.ai-harness/` files, and the operator reviews and approves a setup branch. The server
pushes only the reviewed `.ai-harness/` changes to a unique setup branch without force, never
writes `main`, auto-merges or opens a pull request; the operator merges on GitHub. The server
re-checks latest `main` and registers the project only when that tree loads as a valid harness
project through the existing registry; repositories without `main` remain out of scope.
([ADR-0011](adr/0011-project-onboarding-setup-branch.md))

## Card

A card is one markdown file: frontmatter, then a body. That file is how everyone — human, agent,
command — reads and writes a card. The store keeps its parts separately, but materialize and
harvest always go through this one shape.

```markdown
---
id: 6f1c2a84-1b3d-7a9e-8c2f-4d5e6f7a8b9c
title: Board status command
board: delivery
template: story
priority: normal
created_by: 0190f3b7/refine
created_at: 2026-12-12T08:40:20Z
estimate: m
design_doc: https://example.com/designs/status
facts:                       # read-only: recorded by the coordinator
  branch: card-6f1c2a84
  pr: https://github.com/acme/aurora/pull/12
---

## Scope
...

## Tasks
- [ ] ...

## Acceptance criteria
- Unit tests cover the pull selection rule
- `harness status` lists full columns
```

The card has four parts:

| Part | Keys / shape | Who writes it |
|---|---|---|
| **Header** | `id`, `board`, `template`, `created_by`, `created_at` (fixed at creation); `parent` (family link, set or cleared through `PUT /cards/{ref}/parent`); `title`, `priority` | Coordinator at creation; `title` and `priority` editable through the card; `parent` editable only through the parent operation |
| **Fields** | Any other top-level frontmatter key, declared by the template (`estimate`, `design_doc`) | Humans and agents, through the card |
| **Facts** | The `facts:` map | Coordinator only, from its own records and action output. Materialized so the card's reader sees them |
| **Body** | Freeform markdown, organised into the template's `##` sections | Humans and agents, through the card |

Card content is not judged on write — not by `card new`, `card edit`, or a harvest. Judging content
is what `card` gates are for, and they judge it only once the card is in the flow. Two parts are
protected rather than judged: the fixed header keys (including `parent`, which only the parent
operation changes) and the `facts:` map always keep the coordinator's values, and a write that
changes them has that change discarded and noted in the run log or the command's reply. Anything else is stored as written — an undeclared key, a field
of the wrong type, a missing section — and fails the next `card` gate that looks at it.

Two things are refused. The first is frontmatter that is not valid YAML, apart from one recovery.
A top-level unquoted `pr_title` whose value is a Conventional Commits title (`type(scope): summary`
or `type: summary`) is read as if quoted. Any other invalid frontmatter cannot be told apart as
header, fields and body, so there is nothing to store; the write fails with the parse message and
the card is unchanged. That is a syntax error, not a judgement about content.

The second is a missing `title`: a card must have a non-empty `title` after trimming whitespace,
so `card new` with no `title:` line (or an empty, whitespace-only or null one) and `card edit`
that clears the title are refused (`missing_title`, 422) and leave the card unchanged. An edit
that omits `title` keeps the stored title; a titleless card already in the store is repaired only by an edit that adds a non-empty `title:`.
That is a required header, not a judgement about content.

Fields and facts are kept apart on purpose. A field is a claim — an estimate, a design link, a
risk — and whoever works the card may change it. A fact is evidence — the branch, the PR, the
commit — and `land` and the on-`main` checks rely on it, so only the coordinator writes it.
Predicates and prompts can read both (`{{fields.estimate}}`, `{{facts.pr}}`).

A card carries no position: no column, no sub-column, no agent, no attempt. Position is state.
Authored content and state both live in the store. Content and status share the board clock:
when an agent ticks a task, rewrites Scope or fills in a field, that change is harvested into the
store when the action returns, and is visible to the next column without waiting for `land`.

`priority` is the one piece of card content that affects selection, and it is meant to be rare:
`high` or `normal`, defaulting to `normal`. It lifts a card above its position; it never creates
room. Most ordering should come from position. If everything is `high`, nothing is. Priority
lives in the store with the rest of the card; changing it is a store write, not a product commit.

### Templates

A template is a markdown file in `.ai-harness/templates/<id>.md`. Its frontmatter is the shape
the harness checks; its body is guidance for whoever writes the card, never a default body for a new card.

```markdown
---
id: story
version: 1
fields:
  - { name: estimate, type: enum, values: [s, m, l], guidance: "Rough size once the work is understood." }
  - { name: design_doc, type: url }
sections:
  - { heading: Scope, guidance: "What changes, and what stays out of scope." }
  - { heading: Tasks, kind: checklist, guidance: "Small, checkable steps." }
  - { heading: Acceptance criteria }
  - { heading: Implementation notes, guidance: "Decisions made while building, for the reviewer." }
---
## Scope

## Tasks
- [ ] …

## Acceptance criteria
- …
```

Field types are `string`, `url`, `enum` (with `values`), `list` (of strings) and `bool`. A
section is matched by its `##` heading text, exactly. A section of `kind: checklist` is a list of
`- [ ]` / `- [x]` items. A body may hold sections the template does not name; they are kept and
never checked.

A template may also declare ordered `views` of `{id, label, sections}` in its frontmatter. View
ids and labels are non-empty and ids are unique, each view lists at least one declared section,
and every declared section appears in exactly one view. A template with no `views` is valid and
declares none. Card responses carry `template_views` resolved from the template, or `[]` when
the template is unknown, invalid or no longer served. This is response evidence only: no
restart, land or on-`main` rule changes, and an invalid view still fails `CheckLand` just like
any other template error.

A template says what a card **can** hold, not **when** it must hold it. The card format grows as
it moves because each column's `card` gate requires more of it — the template does not name
columns. The same template can travel through different boards with different requirements.

A card is checked against its template by a `card` gate, and nowhere else. A card whose
`template` names no template in the project is still created; every `card` gate it meets fails
with "template is not defined" until someone fixes the card.

### Draft and submit

`harness card new` creates the card in the board's `draft` holding column. The coordinator
writes the header from the command (`board`, `template`, `id`, `created_by`, `created_at`) and
keeps the rest of the supplied content as written: the body is taken from the supplied content,
never from the template, and the frontmatter must carry a non-empty `title`. The `id` is the one
in the supplied frontmatter if no card has it, otherwise a new GUID; supplying an id that already
exists is refused as already existing, which makes loading seed cards safe to repeat.
Only addressing errors, an existing id, a missing `title`, and frontmatter that is not valid YAML
apart from the unquoted `pr_title` recovery refuse `card new`; an addressing error means a
project or board that is not served, so the card has nowhere to live. A draft is
the author's: it is outside the flow, counts against no WIP, and `harness card edit` may change
it at any time.

`harness card submit <card>` is the author saying the card is finished. It moves the card from
`draft` to the bottom of the entry column's `ready`, and from there the card travels like any
other. Submit does not judge the card either: the entry column's `card` gate does, and a card that
fails it waits in that column's `doing` for the author to fix it. `card new --submit` creates and
submits in one write, for cards that are finished when written. Cards emitted by a publish action
skip `draft`: they go straight to their target's `ready`.

A card in any column may also be deleted — `harness card delete <card>`, `DELETE /cards/{ref}`,
or the detail pane's **Delete card** action. One store transaction releases the card's workspace
binding, removes its `runs` and `card_events` rows and deletes the card, advancing `seq` so the
board stream sees the change; after commit it frees the card's agent slot and wakes the
coordinator. Run log files under `runs/` remain on disk. Deleting a parent unlinks its children
(`parent_id` becomes `NULL`) rather than deleting them, so open children survive. A card is
refused with 409 `running` while a run is in flight, `landed` when it has any `land` run whatever
its outcome, and `depended_on` when a non-closed card on the same board depends on it.

### Working with requirements

An agent should know the target before it starts, not only after a gate fails. When a column has
a `card` gate, the coordinator appends the gate's requirements — with the template's guidance for
each named field and section — to the action prompt, and writes them as JSON to
`$HARNESS_REQUIREMENTS`. `harness card check` runs the same check locally against
`$HARNESS_CARD`, so an agent or command can check itself before returning. It reads only those
two files: it does not call the server and does not see the board.

New cards are created through the server — by `harness card new` into `draft`, or by a publish
action emitting into a target's `ready` — and the coordinator writes the card content and its
state entry in one store write. There is no card file in the project tree.

### Materialize and harvest

The server owns the card. While a card is bound to a workspace, the coordinator
**materializes** store content to `<workspace>/.harness/card.md` (on freshen at start, and
whenever the store copy changes). That directory is listed in the workspace's `.git/info/exclude`,
so it is gitignored and the ignore rule is not itself a product commit. `$HARNESS_CARD` points at
that path. The agent, a command, or a human edit may change it. For a review agent, the server
also writes the branch's `origin/main...HEAD` diff to `.harness/diff.patch` and its commit log to
`.harness/commits.txt` there before Pi starts; other runs clear those stale files, and all are
gitignored.

### Workspace lifetime

A workspace is a **full clone of the project**, not a worktree and not a permanent per-card
directory. The server keeps a **pool** of them per project. An allocation binds one workspace to
one card for the hold; when the allocation ends (`published`, a `rework` hop sending the card
back, or `restart` clearing a failed hold or sending a failed `done` card to its action), the
workspace returns to the pool for another card. Binding: [ADR-0003](adr/0003-reusable-project-workspaces.md).

**Freshen** runs when an agent **starts** a card on a workspace (pick-up for that column):

1. Discard all uncommitted changes in the clone.
2. Remove the previous materialized card file and that workspace’s run logs from the prior binding.
3. Check out the card's `facts.branch` as origin has it, or `main` when the card has none.
4. Materialize the current card from the store.

Uncommitted local work from a previous binding does not survive freshen; pushed remote commits do.
Pool size and directory naming are Technical design. Operator purge may shrink the pool; it is
not implied by `closed` or `stranded`, and reuse is the primary disk strategy.

At the end of the action, at the end of the gates, and at the end of publish, the coordinator
**harvests** the file back into the store and records any returned `facts`. The copy is never
part of a product commit and is never landed onto `main`.

Store and workspace stay in sync both ways while bound. A harvest updates the store from the
workspace. A human or coordinator write to the store **materializes** again so the workspace copy
matches.

Human edits are controlled because an agent may be mid-run on the same file:

- **`harness park`** — takes effect after the current delegated phase (action, gates, or publish)
  finishes and harvests, then sets `awaiting_human` without leaving the sub-column. The slot
  stays held. `harness card edit` is then allowed. `harness answer --pass` clears the flag and
  the card continues where it was. Optional `--fact k=v` values are recorded by the coordinator
  like any other facts (last write wins).
- **`harness interrupt`** — the stop-now path. Kills the card's Pi run if one is live, harvests,
  sets `awaiting_human`, and refuses further starts until cleared. `card edit` is then allowed
  immediately. Use when the card is wrong and work must not continue on the old content.
- **`harness card edit`** — writes the store and rematerializes the workspace copy. Refused
  while a run is in flight unless `interrupt` (or a completed `park`) has already set
  `awaiting_human`. Every dispatch writes the current card to the workspace file.

Ids are GUIDs with no semantic value. The coordinator generates one when it creates a card —
`harness card new` (unless the supplied frontmatter names an unused id), or validating an
emit — and records it in that same store write. A replay
creates the named store entries and does not mint new ids. Nothing has to be counted or reserved.
A full GUID is unusable on a command line, so every `harness` command accepts any unique prefix
of an id; the examples below abbreviate ids to eight characters.

## Session

A **session** is the operator's interactive conversation with one served board of a project. It
is keyed by `(project, board)`, not a card, not an allocation, and not a column. Binding:
[ADR-0009](adr/0009-project-sessions.md).

- **One per board.** Two clients on the same board share it; either may send. There is no second
  conversation on the same board, and another board of the same project has its own independent
  conversation. A project with N served boards may hold N sessions.
- **Board-session workspace.** Each board has one persistent session clone at
  `workspaces/<owner>/<repo>/session/<board>/`, shared by its session agent and the files API,
  and each board's conversation is under `runs/<project>/boards/<board>/session/` (legacy
  `runs/<project>/session/` untouched). The legacy project clone at
  `workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
  `Manager.Ensure` callers, never by a board session agent. A non-clone path is never reused: an
  empty directory is removed and re-cloned (`INFO session workspace repaired`), while a
  non-empty non-clone path fails with `ErrNotClone` and keeps its contents. The runner refuses a
  missing, non-directory or non-clone session workspace before it starts Pi. The clone is never pooled with
  card workspaces ([ADR-0003](adr/0003-reusable-project-workspaces.md) does not apply) and never
  freshened by a card start. The board id is one path component: `.`, `..` or a path separator
  is refused and never joined. Uncommitted work persists until `/reset`, and Pi or the operator
  may check out any branch. The clone is not a land working tree for a card. Removing or
  renaming a board stops its live session and closes its subscribers while retaining
  transcripts, Pi session dirs, logs, events and workspace files.
- **Session seat.** Each served board's session agent has its own **session seat** and does not
  hold an **agent slot**. N and WIP are unchanged; each served board may hold one session Pi
  beside the board pool.
- **Unrestricted.** A board session may run a shell, commit and push (including to `main`), and
  call every harness command the operator can. Board mutations go through the API (invariant 1).
  This deliberately bypasses the board's gates when the operator (or Pi acting as them) pushes
  `main`; contention with card branches is ordinary git (invariant 2).
- **Pi is not the session.** Closing a client, an idle exit, `pause`, and a process crash that
  recovery restarts do not discard that board's conversation or tree. `stop` / `terminate` kill
  each board's Pi; every board's session file and workspace remain. The next message on a board
  resumes its Pi from that board's session file. Default model is the server-defined `fast`;
  `/model` switches.
- **`/new`** discards only that board's conversation and starts empty. The workspace and
  every other board are untouched. There is no archive.
- **`/reset`** aborts only that board's turn, then fetches, discards every uncommitted change
  and untracked file and checks out `origin/main` in that board's session workspace clone
  (`workspaces/<owner>/<repo>/session/<board>/`, shared with the files API).
  **`/reset <branch>`** does the same for `origin/<branch>` there. A client confirms when there
  is something to lose (including unsaved editor buffers). Other boards' live Pi processes and
  conversations are untouched.
- **`/compact`** shrinks that board's conversation context. It does not change the tree.
- **Files.** Tree, read, write, git status and diff operate on that board's own session clone
  at `workspaces/<owner>/<repo>/session/<board>/` (created on first use via `EnsureBoard`, the
  same clone the board's session agent works in), never shared with another board, and paths
  never escape the clone. The legacy project clone at `workspaces/<project>/session/` is
  preserved untouched and is never used by a board session agent. A write is refused when the
  file has changed since the client last read it. Path traversal and symlink escape are refused.
  Binaries and oversized files are bounded (Technical design).
- **Prompt.** The session prompt (and any session skill) is project config, read from the
  session workspace like other prompts: a regular `.ai-harness/prompts/session/<board>.md` first,
  otherwise a regular `.ai-harness/prompts/session.md`, otherwise none; another board's prompt is
  never used. It teaches how to create cards, how to maintain the harness, that `/reset` is the
  discard, and that the agent works on the named board. The session agent gets
  `$HARNESS_PROJECT` and `$HARNESS_BOARD` (inherited `HARNESS_BOARD` is stripped and the board is
  appended), while outside a session a board must be named explicitly.

## State

State is the positions, facts, flags, and allocations inside the store. The sketch below is
illustrative; the persistence engine is a technical design choice.

```yaml
# harness store — written only by the coordinator
version: 1
seq: 42
boards:
  delivery:
    columns:
      intake:
        ready:     [ { card: 6f1c2a84 } ]
        doing:     [ ]
        done:      [ ]
        published: [ ]
      build:
        ready:     [ ]
        doing:
          - { card: 0b9e4d12, agent: w2, attempt: 2,
              facts: { branch: card-0b9e4d12, sha: a1b2c3d } }
        done:      [ { card: 3c7a10ff, agent: w3 } ]
        published: [ ]
    draft:
      cards: [ { card: 2a90c4e7 } ]
    closed:
      cards: [ { card: 8d2f6b30 } ]
    stranded:
      cards: [ ]
```

The lists are ordered: index 0 is the top of its sub-column, and that position *is* the card's
rank. A card has exactly one position, `(board, column, sub-column)`, plus an optional
allocation. A card arriving at a sub-column is appended to the bottom; a human can move it
within that sub-column afterwards.

- `ready` means the column has accepted the card and nobody has started it. No agent.
- `doing` means work has started, and the card is allocated. A crash can leave that allocation
  without a live runner. The slot stays held; recovery starts a new run in it, or marks the card
  `failed` when the attempts are exhausted.
- `done` means the action returned and every gate passed. The publish action is pending and
  **the agent is still held**.
- `published` means the publish action succeeded and the card is waiting for its selected `next`
  to take it. No agent.
- Facts are a flat key/value map on the card's state entry. The coordinator never invents a
  branch: an action that works on one records it as `facts.branch`, and freshen checks that
  branch out (`main` when the card has none). Actions add and overwrite keys as they go. Last write wins. Facts
  travel with the card across every transition, including into `closed`. The parent-child
  relation is store state: each child stores a nullable `cards.parent_id`, and a card's children
  are derived by query, never written as a fact list.
- A held emit is stored on the card's state entry: the validated children, already named, waiting
  until every target has room. The card stays in `done` under its allocation. Applying the hold
  is one write, and the publish action does not run again.
- A card marked `failed` stays in its sub-column and keeps counting against WIP. Failure is a
  flag, not a location.
- `draft` cards sit outside the flow and are not counted against WIP. They have no allocation
  and no workspace, so `card edit` is always allowed. `harness card submit` is the only way
  out: it appends the card to the entry column's `ready`. A stored draft that never transitioned
  and predates the report window's end is counted separately as `draft_count` in the board's
  redacted report evidence, without entering the cards or charts; answers show their redacted
  note and runs their redacted summary (an interrupted run's is the fixed stop reason).
- `closed` cards sit outside the flow and are not counted against WIP.
- `stranded` cards sit outside the flow and are not counted against WIP. The agent slot is
  released; the workspace returns to the pool; pushed branches remain on the remote.
  `harness move <card> --column <id>` is the only way out: the column must exist and be open, and
  the card enters its `ready`.
- While an irreversible transition is in flight, the card's entry carries an `intent`; **Recovery**
  explains how an open intent is resolved on startup.

## Flow

Every column has four sub-columns:

```
                  column (wip: 2)
   ┌─────────┬─────────┬──────────┬─────────────┐
   │  ready  │  doing  │   done   │  published  │
   │ accepted│ working │ criteria │  output is  │
   │    ,    │         │   met    │    real,    │
   │ not yet │         │          │  awaiting   │
   │ started │         │          │  the next   │
   └─────────┴─────────┴──────────┴─────────────┘
```

All four count toward `wip`. Six transitions:

| Transition | Rule |
|---|---|
| new card → this `ready` | Intake, or a publish action emitting. WIP applies at the target. |
| `published(here) → ready(selected next)` | The first matching `next` must be open (`closed` always is). The pull. No agent. |
| `ready → doing` | A free agent when the column runs one; allocation is fused with this move. A column made of human and command steps needs no agent: it starts the card at once, binding a free workspace of the project when it runs a command. `doing` then works through the steps in order — the action, then each gate — running each command and waiting on `harness answer` for each human step. A failed step (`--fail`, or a command that exits non-zero) counts an attempt and goes back to the action. |
| `doing → done` | Every gate passes. Content has been harvested at the end of the action and again at the end of the gates. |
| `done → published` | The publish action succeeds. Free when `publish` is `keep` (typical after a `main` push). `land` integrates onto `main` in the card workspace on a `branch` project, then the coordinator pulls `repos/<project>/`; the card is `published` in the store (or `closed` if its board became invalid or lost the column after `main` moved). An emit creates its children in the target's `ready` with `cards.parent_id` set, in one store write, once every target has room; it never closes the parent, and an idea then waits in `delivering` until its `children-closed` gate passes. |

Default `next` after the last declared column is `closed`, which is always open, so the board can
always drain. There is no separate last-column transition.

A column is **full** when `ready + doing + done + published >= wip`. A full column cannot be
entered, so published work whose selected `next` is that column sits in `published` and blocks
there — including when that `next` is a preceding column (rework). That is the whole point: the
board physically cannot start (or resume) work when the selected successor cannot take it. A
later `next` row is not an overflow lane.

The middle band — `doing → done → published` — is governed only by quality. Once a card is
inside a column, nobody else's WIP can hold it back. Capacity is felt only at the boundaries.

There are distinct ways for a card to be waiting, and they mean different things:

- **`published`** — the card has been published here and its selected `next` is full. The
  constraint is downstream.
- **`ready`** — either the column has not taken it because no agent or workspace is free yet
  (the constraint is agents), or the column declares `wait.published` and a listed dependency
  has not published its plan (the constraint is the dependency's plan). A pre-start-wait card
  stays in `ready` without taking a workspace, agent slot or attempt, and shows
  `Waiting — dependencies unpublished`.

Reporting these separately is the point of the fourth sub-column: it tells you whether to look
at a full board, a starved one, or a dependency still being planned.

**Cards enter the flow at the entry column's `ready`**, by `harness card submit` from `draft`
or by a publish action emitting into a target's `ready`. `harness card new` creates a card in
`draft`, outside the flow; `card new --submit` does both in one write. Each is a coordinator
write to the store: content and state entry together. Nothing in the project tree creates a
card. WIP applies at the entry column too: submitting into a full entry column is refused with
`column_full` and the card stays in `draft` until there is room (`card new --submit` still
creates the card, in `draft`, and says so).

## Selection

Two separate coordinator passes, `pull_one()` and `start_one()`. Each pass picks exactly one
card. The coordinator works through projects in the order given to the server, then through that
project's boards by board priority. It does not consider a later project while an earlier one
has an eligible card, and it does not consider a lower-priority board while a higher one has an
eligible card. Within that board it takes cards in card-priority order, and rank breaks the tie:

1. **project** — the order given with `--repos`;
2. **board priority** — higher number first;
3. **card priority** — `high` before `normal`;
4. **rank** — further right first, then nearer the top of its sub-column.

```
pull_one():
  eligible = every card in a `published` sub-column whose selected next is open
  pull the first of them in the order above

start_one():
  eligible = every card in a `ready` sub-column that can run
             and whose column's `wait.published` hold is satisfied
             (a free agent is needed only when the column runs one)
  start the first of them in the order above
```

- `open(column)` is `total(column) < wip(column)`, or `wip == unlimited`, or the target is
  `closed`. Selected next is the first matching `next` row, or the next declared column when
  `next` is omitted.
- Card priority never makes room. A card whose next column is full is not eligible, however
  urgent it is. That is what "priority does not usurp WIP" means.
- The pull never allocates; the start does. A card is never moved into `doing` before something
  is ready to work it. A ready card held by a column's `wait.published` wait is not eligible for
  `start_one`: it stays in `ready`, still counts against WIP, takes no workspace, agent slot or
  attempt, and the coordinator may start another ready card in the same pass. `Start` re-checks
  the wait inside its mutation transaction before freeze, slot or workspace handling, so a race
  cannot take a seat.
- When the column runs an agent, the workspace is held from `ready → doing` until the card reaches
  `published`; the agent slot is released at `doing → done`. A slow publish blocks its own
  workspace, not anyone else's slot.
- A human wait holds the agent slot too, deliberately; a card in `done` (the publish phase) holds
  the workspace and no slot.

**The cost of prioritisation.** Card priority is compared before rank, so a `high` card at
`intake` is started ahead of a `normal` card waiting at `merge.ready` — the fresher card wins,
and the nearly finished one waits. That is precisely what lets a `high` card accelerate through
every column, and it also means priority can delay finishing. If you would rather rank always
win, swap rules 3 and 4: priority then reorders cards *within* a column and nothing more.

The same shape applies one level up. A project, or a board, that always has an eligible card
never yields to the next one.

**Humans reorder; the board moves.** You can move a card up or down inside its current
sub-column, and that changes its rank immediately. You cannot move it across sub-columns or
columns by hand — those are transitions, and they exist to apply gates and WIP. Reordering is a
request to the coordinator (`harness reorder <card> --top|--up|--down`), so invariant 1 still
holds: the human decides, the coordinator writes.

## Coordinator loop

```
while running:
  observe()    # collect completions from delegated Pi, command, and gate runs
  verify()     # harvest → start next gate or doing → done — never blocks on a run
  publish()    # harvest; apply held emit or start land/publish — never blocks on a run
  pull()       # published → ready(selected next) while that column has room; materialize
  park()       # human action, gate, or publish → awaiting_human
  start()      # ready → doing; delegate the action; one per free agent
  reap()       # probe quiet runners, kill dead ones; the allocation stays held
```

The loop **delegates** and returns. It never waits for Pi, a command, a gate, or a land merge to
finish. Cards wait on those completions; the coordinator does not. `observe()` is what turns a
finished run into the next transition on a later pass.

**Pacing.** The loop runs slowly and is woken by change. A project whose pass moved nothing is
visited less and less often, backing off to a ceiling; any move, or a known change to the
project — a submit, an answer, a reorder, a registration or pull — wakes it for an immediate
pass. Every state change goes through the card resource, which applies them one at a time, so
a pass deciding on a stale read is refused there and simply tries again next time. The
coordinator also owns a per-project model-gateway backoff: after a run the model could not
serve, that project's agent dispatches wait 30s, doubling to 5m, and any agent run that reaches
the model resets it. Other moves on the board continue while agent work waits.

`verify()` and `publish()` come first because they free capacity using agents the board already
holds. `pull()` moves work into each card's selected `next` before `start()` reaches for
anything new — forward, back for rework, or into `closed`.

Three distinct idle conditions, which `status` must tell apart:

- **empty** — no cards anywhere on the board;
- **saturated** — every column is full; the only progress is draining through `next` into
  `closed` (or waiting on a target at or over its `wip` to drain);
- **starved** — a column is open and has a card that can run, but every agent slot is taken. The
  pool is fully in use. That is a healthy board, not a fault. Human `park` / `awaiting_human`
  holds a slot on purpose, so the pool can look starved while a person edits.

## Inside a column

```
 ready ──start──► doing ──gates──► done ──publish──► published ──pull──► selected next.ready
      ▲                                                         │
      └──────────────────── board intake ───────────────────────┘
```

In a column that runs an agent, the **slot** is not released between the action and the publish.
It holds the workspace from `ready → doing` until the card is `published`, and the agent slot
only until the card reaches `done`. Pi runs only for the agent/`llm` stretches; command and human
gates in `doing` run with the slot still held and Pi idle, and once in `done` nothing runs Pi so
the slot is released. A column that runs no agent holds only the workspace. Gates are delegated by
the coordinator, not run inside the agent's action (invariant 6). Phases on that workspace stay
serial (invariant 11). Once published, the workspace is released; the next allocation may be
this same card at its selected `next` (forward or rework).

When the card starts and its workspace is bound, the coordinator materializes it. At the end of the action, the
gates, and publish, it harvests the gitignored copy into the store. Each step returns structured
output and never edits the board directly:

```json
// action
{
  "outcome": "ok | stuck",
  "summary": "one line for the run log",
  "facts": { "sha": "a1b2c3d", "pr": "https://github.com/..." }
}

// gates: card    → checked by the coordinator: pass, or every unmet requirement
//        command → exit code
//        llm     → { "verdict": "pass | fail", "reasons": [...] }
//        human   → harness answer --pass|--fail --note "..." [--fact k=v ...]

// publish, default — the card moves to published
{ "emit": ["self"] }

// publish, override — children are created in the store with cards.parent_id set
{ "emit": [
    { "target": "delivery:intake", "template": "story", "content": { "title": "..." } }
] }
```

`land` is not an agent result. On a `branch` project the coordinator integrates the product work
onto `main` in the card workspace, pulls `repos/<project>/`, and then publishes the card as
itself in the store. An agent publish returns an emit list; `land` does not. A conflicted rebase
or other failed land publish fails the land run at once, naming the conflicted files or cause in
the run summary; the land column's `rework` target and bound then apply: below the limit the card
goes back to the target column's `ready` with that summary and log tail as evidence, while no
rework target or a spent limit leaves it `failed` in `done` for a human to fix the branch and run
`restart`. Completion is recorded as `facts.sha`, the landed tip proved by the landed marker ref.

The coordinator validates the output (each target is a served board and column; child content is
not judged here, the target's `card` gate does that) and assigns child ids in
that validation write. If every target has room, one store write creates the children together
with `cards.parent_id` naming the emitting card; the parent stays in its column and is not closed
on emit. A crash can leave neither half of that write applied. If a target lacks room and the
emit still fits in its `wip`, the write records a held emit and the card stays in `done`.
`publish()` applies the hold later with the same parent relation, and the action is not run
again. If the emit is larger than a target's `wip`, the card is marked `failed`.

An action's or command step's `facts` are recorded on the card as-is, so the block above becomes
`facts.sha` and `facts.pr`. Prompts and gates read them with `{{facts.branch}}` or `{{facts.pr}}`, which is how a
later column finds the branch or the PR without being told out of band. Last write wins: a later
column that writes the same key replaces it.

The harness never creates or renames a branch. An action that works on one records it as
`facts.branch`; freshen checks that branch out as origin has it, and a card without
`facts.branch` works on `main`. An action that wants a different branch name renames the branch
itself and records the new fact.

Because emitted cards are created in the target column's `ready` in the store, the next start
moves one into `doing`. They are not pulled from a `published` sub-column. If the target's free
space cannot take every child, the emit is held until it can. It is not applied in part.

## Failure and escalation

| Event | Response |
|---|---|
| Action returns `stuck` | The action stopped short of `ok`. Count a failed attempt, harvest, retry the action with the summary appended, same allocation |
| Model gateway could not serve an agent run | The run is `unavailable`, not `stuck`: transport failure, HTTP 402/429/502/503/504/529, or provider billing/quota refusal (`insufficient_balance`, exceeded monthly quota). The card stays in `doing` at the same step keeping its workspace and agent slot, no attempt is counted, it is not `failed` and it does not climb the escalation ladder. The coordinator logs `WARN model unavailable` and retries that project's agent work after its backoff (30s, doubling to 5m, reset by any run that reaches the model) |
| `card` gate fails | Retry the action, with the list of unmet requirements appended |
| `card` gate waits on `closed` dependencies | The card stays in place: no attempt is counted, it is not `failed`, and it binds no workspace or agent slot. This is the post-start dependency wait: only this gate holds a card in `doing` on `closed`; a column's `wait.published` pre-start wait separately holds a card in `ready` before any slot is taken, and the two waits compose. The coordinator re-checks it on later passes and it moves on once every dependency is `closed`; an unknown, ambiguous or cyclic dependency is shown as the waiting reason, and a failed dependency is named `failed dependency <id>` in the required `waiting_reason` (which carries the resolver's cycle path or unknown/ambiguous ref and is empty when not waiting) |
| `command` gate fails | Retry the action, with the gate output appended to the prompt |
| Branch no longer rebases onto `main` | Build's first step rebases the card branch onto `origin/main` and pushes it with a lease, so the agent resolves the conflict with the card's context. A deterministic `rebase` column between `build` and `review` rebases and pushes immediately before review starts; on a conflict it aborts the rebase and sends the card back to `build` through `rework` naming the conflicted files. `review` and `pr` keep `conflict-free` as a deterministic gate, so a later conflict fails there and goes back to `build` through `rework` instead of failing the card in `done` |
| `llm` gate returns `fail` | Retry the action, with the verdict and reasons appended |
| `human` gate returns `fail` | Retry the action, with the human's note appended |
| Publish fails | A failed command publish marks the card `failed` in `done`, keeping its workspace and branch (its agent slot was released on entering `done`); `restart` retries only the publish, or `--to-action` sends the card back to the column's action. A failed `land` publish counts an attempt and follows the land column's `rework`: below the limit it goes back to the target column's `ready` like an exhausted action, with the run summary and log tail (naming any conflicted files) as evidence, releasing its workspace and slot; with no rework target or a spent limit it fails in `done` in place, and `restart` retries only the land. A git conflict at land is rare, since review and pr already refused a branch that conflicts |
| `land` cannot load the branch head's harness config | The coordinator checks the branch head's `.ai-harness/` with the running server's loaders before dispatching the land. While it is unloadable the card stays parked in `done` of its land column — not `failed`, no run, attempt or event, `main` untouched — logging `INFO card waiting` (`reason: "config_unloadable"`) once per parked entry while other cards keep moving; the parked card is skipped on later passes and re-checked only when it leaves `done` and returns or the server restarts, and the first pass after the operator rebuilds and restarts the server with the new code dispatches the land normally. As a backstop, if a land is dispatched anyway it refuses before moving `main`: `main` is untouched, the land run fails (counting an attempt), and the reason names the file, the error, and that the server must be rebuilt and restarted with the new code from that branch (`harness restart <card>`) before retrying; the failed land publish then follows the land column's `rework` target and bound, failing in `done` in place only when no rework target is declared or the limit is spent |
| Board reload invalid after a land moved `main` | The land stands: the card closes, keeping its `facts.sha` and releasing its workspace; the invalid board is logged, never used to fail a landed card |
| Interrupted command publish or land | Leave the card in `done` with its workspace and mark the run `interrupted` with summary `server stopped before the run reported`; the coordinator dispatches the publish again (a publish command must be replayable; `land` already is) |
| Emit does not currently fit | Hold the emit. The action is not retried |
| Emit larger than the target `wip` | Mark the card `failed`. It can never be applied |
| Attempt budget exceeded | Kill the agent run, count a failed attempt, retry in the same allocation |
| Attempts exhausted | Card is marked `failed`. It stays in its sub-column, keeps its WIP and its workspace and branch, stops retrying, and waits for a human; a card failed in `doing` keeps its agent slot, one that failed in `done` holds none |
| Attempts exhausted in a column with `rework`, or a failed `land` publish in one | Send the card to the bottom of the target column's `ready`, clearing `step`, `attempts` and `failed`, releasing its workspace and agent slot, and recording `rework_from` and `rework_count`. The hop queues even when the target is at or over its `wip`, so the target total may temporarily exceed `wip`; ordinary entry stays refused while total is at or over `wip`. Only reaching `rework.limit` marks the card `failed` in place as usual |
| Runner silent past threshold | Probe it; no answer → kill the agent run, count a failed attempt, retry in the same allocation. The slot is not released |

Escalation is per column: attempts 1–3 on the cheap model, 4–5 on the strong one, then the card
is marked `failed` and left where it stands — unless the column declares `rework`, in which case
attempt exhaustion sends the card back there while the bound allows. The next run in that target
is prompted with the failure evidence from `rework_from`; that evidence is card content and
never enters a log.
Retries reuse the same workspace and branch so work accumulates rather than restarting.
Harvested content from a failed attempt stays in the store; the next attempt materializes that
version.

A failed card holds the line, unless its column's `rework` rule sent the card back on attempt
exhaustion. Once `failed`, it keeps its sub-column, its WIP, and its workspace and branch until a
human clears it with `restart`. A card failed in `doing` also keeps its agent slot, so the pool
cannot route around it. A card failed in `done` holds no slot — the slot was released when the
card reached `done` — but its workspace still holds the line. The runner is dead. On a column
with finite WIP the column stops with it. On an `unlimited` column the held slot (in `doing`) or
workspace (in `done`) is what stops the line. Moving the card aside, or freeing the workspace,
hides a process defect and lets the board keep producing it.

`restart` sends a failed card back to the same column's `ready` and clears `failed`, the attempt
count, and the agent slot; the workspace returns to the pool and the next start binds (possibly
another) workspace and freshens. A card that failed in `done` has an escape and a default: with
`--to-action` it goes back to the column's action (releasing workspace and slot, discarding the
workspace), while without it, or with `--fact`, it stays in `done`, clearing `failed` and
attempts, keeping its workspace, retrying only the publish, and merging the facts. `--to-action`
is never the default because it discards uncommitted work in the workspace.

The single most important signal in the system is the failure evidence fed into the retry prompt.
Without it, a retry is a re-roll.

## Agent pool

The server’s agent pool size **N** is runtime config (`--agents` at start; changeable via the
API). **N** caps how many **agent slots** may be held at once. A held slot is a reservation; it
is not a continuously running Pi process. Pi is spawned through the runner wrapper **only when
there is agent or `llm` work** for that card; between phases the slot can stay held while the
**workspace** keeps the work in progress. A **session seat** is not an agent slot and is not
capped by N (invariant 20). Each served board may hold one session Pi besides the board pool.

- A column **consumes a slot** when it runs an agent — an agent action, an `llm` gate, or an
  agent publish. That slot is taken at `ready → doing` and released when the card reaches
  `done` (nothing in `done` runs Pi), or when a `rework` hop or `restart` sends the card back.
  `failed` and `awaiting_human` in `doing` keep the slot held even when no Pi is live
  (invariants 8 and 17); a card failed in `done` holds its workspace, not a slot.
- A column made only of `command`, `human` and/or `card` steps **does not** consume a pool slot.
- Concurrent Pi runs cannot exceed held slots, and held slots cannot exceed N.
- **Raising N** takes effect on the next `start`: more free slots become available immediately.
- **Lowering N** is a **burn-down**, not a kill. If held slots already exceed the new N, in-flight
  work continues; no Pi is killed to honour N. New starts are refused until held slots fall
  to ≤ N (cards reach `done`, a `rework` hop sends the card back, or `restart` releases a
  failed hold in `doing`). `terminate` remains the only path that kills agents for server shutdown — not
  for resizing the pool.

## Server lifecycle

Three ways to idle or leave, distinct from parking a single card:

| Command | Behaviour |
|---|---|
| **`pause`** | Let every in-flight agent (and delegated gate/command) finish. Do not allocate any further cards. The server stays up and ready to **`resume`**, which starts allocating again. |
| **`stop`** | Same drain as `pause`, then bring the server process down. |
| **`terminate`** | Hard-stop all agents immediately, then bring the server down. No drain. |

`pause` / `resume` do not clear `failed` or `awaiting_human` cards. They only stop and restart
allocation. They do not stop any board session. `stop` and `terminate` are how the operator
leaves: `terminate` kills each board's session Pi as it does board agents; `stop` drains board
work and then stops each board's session Pi. Every board's session file and session workspace
survive; recovery on the next start is
unchanged.

### Restart and rebuild

The command palette's **Restart and rebuild harness** action asks the operator to confirm, then
sends `POST /system/restart` (guarded like every client request). The server accepts only when it
is running from a source checkout as `<root>/bin/harness-server`, listening on a fixed
(non-ephemeral) port, with a live loopback UI supplying its own PID, port and address. It replies
`202 {status:"restarting", log}` and exits through the same graceful shutdown path as `stop`:
streams close, each board's session Pi ends, in-flight delegated work drains, the coordinator
stops and the HTTP server closes. Running cards and board sessions are therefore interrupted,
and the next server start recovers them as after any stop.

Before exiting, the server writes a 0600 handoff spec and spawns a **detached updater**: the same
binary in the hidden `__restart-updater <spec>` mode, in its own session, with standard input
closed and standard output and error appended to `$SYSTEM_HOME/logs/restart.log`. That restart log
is a distinct record from `logs/server.log`. The updater stops only the exact server and UI PIDs
it was given (SIGTERM, then SIGKILL after a grace period; never matching process names), waits for
both ports to be free, runs `git pull --ff-only` and `scripts/build.sh` in the source checkout,
starts `harness-server` with its original argv and environment and then `harness-ui` with its
saved environment (overriding `PORT` and `HARNESS_ADDR`), and dials each listen address until
it accepts connections (a bind check would mean the fresh process is not listening yet). It is a
one-shot maintainer, not a second server: it never opens the store or serves the API.

If a precondition fails, the request is refused with `409` (`restart_unavailable` or
`restart_in_progress`) and the running harness is untouched; a spawn failure is `500`
(`restart_failed`). Once accepted, a failure while the harness is stopped (stop, port wait, pull,
build, or starting either process) is written to `logs/restart.log`; the updater stops any fresh
children it started and leaves the harness stopped rather than starting a stale or half-new pair.
The operator fixes the cause and starts the harness again; the UI's blocking overlay reports
**Harness did not come back** and points at the restart log when the harness does not return.

## Runner wrapper (Pi)

Pi is the only agent backend. The server owns one wrapper around it. The coordinator calls that
wrapper and nothing else for agent work.

```
run({ model, prompt, workspace, budget, output_schema }) → { text, structured, events }
session({ model, workspace, session_dir }) → stream of events; further prompt / abort
```

- One path for board-agent actions, agent publishes, and `llm` gates (`run`). Command actions and
  command gates are plain processes and never touch it. A **session** uses `session`: the same
  wrapper, interactive, no `output_schema`, no budget by default (Technical design may idle-exit
  Pi and resume from the session file).
- For `run`, the wrapper spawns Pi in the card's workspace clone (`cwd` = that clone) with the
  **Environment** contract. That Pi does not see the board or other cards and does not write the
  store. The board agent is unrestricted inside the clone, the way a person with a local checkout is.
  For `session`, `cwd` is that board's session workspace clone
  (`workspaces/<owner>/<repo>/session/<board>/`), which the runner refuses before spawning when
  it is missing or not a directory; the session agent inherits `$HARNESS_ADDR`,
  `$HARNESS_PROJECT` and `$HARNESS_BOARD` and may call the API on that board.
- `model` on the call is a server-defined name. The wrapper resolves it through server model
  definitions before invoking Pi. Prompt paths are resolved inside the workspace (or via
  `$PROJECT_HOME` / `$SYSTEM_HOME`) and read by the coordinator; the wrapper receives the prompt
  text (or a resolved path), not an unbound board string.
- `output_schema` is mandatory: actions return an outcome, agent publishes return an emit list,
  gates return a verdict. `land` does not cross the wrapper.
- The wrapper does not write the store. The coordinator harvests card content and records facts
  after the run returns.
- Invocation is Pi's machine interface (RPC / structured session — not the Pi UI or ad-hoc CLI
  as the integration path). The wrapper may be a **spawned** process that speaks a server↔runner
  wire protocol ([ADR-0006](adr/0006-typescript-pi-runner-wire.md); [`docs/runner/`](runner/)).
  Per-invocation resolved model makes the escalation ladder a parameter on the same wrapper.
- Liveness comes from Pi's event stream. The wrapper surfaces events; the coordinator does not
  guess from a timer.
- Setup costs sit here: Pi must be installed and authenticated on the host. That is accepted in
  exchange for one process model and one output path everywhere an agent runs.
- A second backend is out of scope. If one ever appears, it implements this wrapper; boards and
  the coordinator do not grow a `runner:` field.

### Shipped skills and agent loading

The workspace skills are the directories under `.pi/skills`: `harness-gates`,
`harness-planning`, `harness-session` and `ideation`. The harness also ships six
harness-generic skills embedded under `internal/skills` (`conventional-commits`, `deep-modules`,
`go-coverage`, `harness`, `incremental-commits` and `spec-spine`), reconciled into
`$SYSTEM_HOME/skills` on start. Board runs pass `--approve` and `--no-skills`, then deployed
`--skill $SYSTEM_HOME/skills/<name>` entries in name order ahead of workspace
`--skill .pi/skills/<name>` entries in name order, so Pi does not auto-discover global skills;
workspace copies win name clashes with deployed skills, and `harness-session` is denied to board
runs because it is the operator's interactive board-session playbook. An explicit `skills`
list replaces both deployed and workspace discovery. Session agents discover `harness-session`
and every other workspace skill. Column prompts are self-contained and carry their own rules; they
do not tell an agent to read a skill file as a startup step. The exact inventory and entry paths
are in [agents.md](agents.md), locked by
[ADR-0013](adr/0013-documentation-entry-paths-and-shipped-skills.md).

## CLI

```
harness server --repos <github-url>,... --agents N # planned: start the server
harness health                                     # liveness and runtime detail
harness agents set <N>                             # pool size; lowering burns down (no kill)
harness status                                     # boards, columns, full/failed/waiting, frozen marker
harness board freeze <board> [--project owner/repo]  # freeze one served board
harness board freeze --all                         # freeze every currently served board
harness board resume <board> [--project owner/repo]  # resume one served board
harness board resume --all                         # resume every currently served board
harness agents                                     # running agents and the card each holds
harness logs <slot|card> -f                        # tail a run log
harness logs --run <id> -f                         # tail one run's log by id
harness runs <card>                                # list a card's runs, newest first
harness answer <card> --pass|--fail --note "..." [--fact k=v]...  # human action/gate/publish + optional facts
harness reorder <card> --top|--up|--down           # change rank inside a sub-column
harness restart <card> [--to-action] [--fact k=v]...  # clear failed and attempts; in done retry only publish unless --to-action (back to ready, discards workspace); --fact merges facts
harness card new --board <id> --template <name> [--project owner/repo] [--from <file|->] [--submit]   # create a card in draft
harness card submit <card>                         # draft → entry column's ready: the card is finished
harness card delete <card>                         # delete a card in any column and its events
harness card edit <card> [--from <file|->]         # replace a card's content (any column; refused while a command runs)
harness card show <card> [--json]                  # card file (header, fields, facts, body) and position
harness card check [--file <path>]                 # check a card file against $HARNESS_REQUIREMENTS; local, no server
harness branch check [--branch <name>] [--dir <path>]  # check the branch rebases cleanly onto origin/main (0 clean, 1 conflicts, 2 cannot check)
harness branch rebase [--branch <name>] [--dir <path>] # rebase onto origin/main and push the branch with a lease
harness park <card>                                # planned: pause after the current delegated phase
harness interrupt <card>                           # planned: kill Pi now; harvest; awaiting_human; then edit
harness move <card> --column <id>                  # stranded → that column's ready
harness project add <github-url>                   # clone definitions; register in store if needed; serve
harness project remove <name>                      # planned: soft: drain current columns, no pull/start; mark removed
harness pause / resume                             # planned: drain allocations; stay up / allocate again
harness stop                                       # planned: drain, then bring the server down
harness terminate                                  # planned: hard-stop agents, then bring the server down
harness session --project owner/repo --board <id> [-f]          # board session status; -f follows that board's stream
harness session send --project owner/repo --board <id> [--steer|--follow-up] -- <text>  # send a message to that board
harness session abort --project owner/repo --board <id>         # stop that board's turn in flight
harness session new --project owner/repo --board <id>           # discard that board's conversation, leave the workspace
harness session compact --project owner/repo --board <id>       # shrink that board conversation's context
harness session reset --project owner/repo --board <id> [--branch <name>]  # fetch, discard that board's tree, checkout origin/main or origin/<branch>
harness session model <name> --project owner/repo --board <id>  # switch that board's session model
```

`<card>` is a GUID or any unique prefix of one. Every command above except `card check` is a thin
call against the server's API — none of them reads or writes a repo, or the store, directly.
`card check` reads only a card file and `$HARNESS_REQUIREMENTS`, so it works inside a workspace
without board access. `status`, `agents`, `logs`, `card show`, `card check` and `session` (without a verb) are reads and
change nothing; the rest are commands. `board freeze|resume` are commands that set one served
board's server-owned freeze state or, with `--all`, every currently served board; a bare board id
is resolved through the served snapshot and refused as unknown or ambiguous, so pass
`--project owner/repo` when more than one project serves it. Session commands take both
`--project owner/repo` and `--board <id>`, defaulting to `$HARNESS_PROJECT` and `$HARNESS_BOARD`
inside a session; outside a session a board must be named explicitly and no command guesses one.
`status` marks frozen boards with
` (frozen)` and `--json` passes through each board's `frozen` field. Board agents may use the read-only `harness card show
--json` to follow the Parent pointer their appendix carries, while mutating harness commands stay
forbidden to board agents. `move` is legal only from
`stranded`. `card edit` is refused while a run is in flight unless the card is already
`awaiting_human` (`park` or `interrupt`). Card content shown to a client comes from the store via
the API, not from the project repo. Soft **`project remove`** does not delete the store or
clones; a future **`project purge`** will. Workspace disk purge (per-card housekeeping) remains
separate from project purge — see **Workspace lifetime**.

Every client — CLI, web app, native app — talks to the same API. The CLI documents the full
command set in this design; web and native apps expose the same operations. How each client is
laid out is not part of these design documents.

## Open decisions

Questions this document deliberately does not settle. Each row names the document that must
answer it. Architecture and technical design may add detail but may not contradict the
invariants above; if an invariant must move, it moves here first.

| Open question | Why it is open | Responsible |
|---|---|---|
| Board session idle-exit duration, file size caps, and the exact runner prompt/abort messages | Bound in invariant 20 and [ADR-0009](adr/0009-project-sessions.md); numbers and wire wait on the slice. | Technical design; API package / runner protocol |
| Normative wire API: OpenAPI on HTTP (sync), AsyncAPI on WebSocket (async) | Protocols ([ADR-0001](adr/0001-http-websocket-transport.md)); package grows by slice ([ADR-0004](adr/0004-incremental-api-package.md)); framework in [api/](api/). | API package; Technical design realises it |
| Predicate expression language for `next.when` (facts, content, operators) | First-match exclusive successor is frozen; the expression syntax is not. | Technical design |
| Whether agent forge credentials differ from the coordinator’s | Isolation principle in Architecture; concrete creds not. | Technical design |

## What this is not

- Not a client presentation guide. CLI, web, and native share one API; chrome and layout are out
  of this document set.
- Not a review tool — review is whatever a column's action and gates say it is.
- Not a sandbox. Pi has no permission prompts by design, so isolation has to come from the
  environment the coordinator runs in (workspace boundaries, what the wrapper exposes). A
  session agent is the operator: it may push `main` and mutate the board through the API. File
  APIs are still confined to that board's session workspace clone
  (`workspaces/<owner>/<repo>/session/<board>/`).
- Not a second product besides the board. A board session is how the operator talks to one
  served board while watching that board. Presentation of the panel is [Web UI / UX](ui-ux.md).
- Not a multi-backend agent platform. Pi is the only runner; Cursor and others are not supported.
- Not a job graph or workflow DAG. A card occupies exactly one column. `next` is exclusive
  choice when leaving `published` — including back to a preceding column for rework — not
  parallel occupancy and not AND-join.
- Not a drag-and-drop board. A card crosses a sub-column only through a transition; a human can
  only reorder within a sub-column.
- Not a second copy of the product backlog in git. Cards and state are the harness store; the
  project repo holds definitions and code.
