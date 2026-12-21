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
│   ├── package.json         # no dependencies yet, so no bun.lock
│   ├── bunfig.toml          # bun test: coverage threshold 100%
│   ├── src/                 # TS sources implementing docs/runner/protocol.yaml
│   └── test/                # bun tests, a fake pi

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
| **OpenAPI codegen** | [oapi-codegen](https://github.com/oapi-codegen/oapi-codegen) v2.9.0, pinned as a Go `tool` in `go.mod`. `docs/api/openapi.yaml` is **OpenAPI 3.0.3** (what the generator supports). `go generate ./api` writes models and the typed HTTP client to `api/api.gen.go` (config `api/oapi-codegen.yaml`: optional fields as values, enum constants prefixed). The server mounts its own handlers and uses the generated types; the CLI uses the generated client. CI fails if `api/` is out of date with the spec. `*.gen.go` is excluded from the 100% coverage gate; hand-written code is not. |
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
| `WARN` | Something failed and the server carries on | pull fails for a registered project; registration refused; board invalid; project config invalid; a coordinator pass failed; a card failed; a run was interrupted by a stop; a run's result or card file was refused; an agent's runner failed to connect; a board names an escalation model `server.yaml` does not define; shutdown did not complete cleanly |
| `INFO` | Lifecycle and every state change | start/stop; pi probed; runner probed; server config loaded; store opened (schema version from/to); project registered (new or existing); repo cloned; repo pulled; board loaded; template loaded; card created, submitted, edited, answered, checked, reordered, moved or restarted; board or agents stream subscribed or closed; agent pool resized; run log followed or follow closed; workspace bound, created, freshened or released; agent slot taken or released; run started or finished; agent started or finished; coordinator started/stopped; mutating requests such as `POST /projects` |
| `DEBUG` | Detail | exact git command lines; read-only requests such as `GET /health`; timings |

- **Messages** are short lowercase event names (`clone`, `pull`, `project registered`); detail
  goes in fields, not in the message text.
- **Field names** are stable: `project` (`owner/repo`), `project_id`, `url`, `dir`, `commit`,
  `from`, `to`, `up_to_date`, `from_version`, `to_version`, `found`, `path`, `method`, `status`,
  `board`, `columns`, `errors`, `duration_ms`, `err`, `card`, `template`, `column`, `revision`, `step`,
  `outcome`, `attempt`, `attempts`, `kind`, `branch`, `run_id`, `workspace`, `exit_code`, `unmet` (a count; the
  unmet requirements themselves are card content), `since` and `seq` (store seqs), `reason`, `slot` (agent slot index), `model` (Pi model, `provider/id`), `models` (names defined in `server.yaml`), `pid`, `after` (a duration), `held` (agent slots held), `stream` (`board` or `agents`), `bytes` (log bytes sent). `from` and `to` on `card moved` are positions written
  `column/sub_column`, or the holding column alone.
- **Never logged:** credentials (including tokens embedded in URLs and runner tokens) and card
  content (an answer's note is card content; so is an agent's prompt). URLs pass
  through `githubrepo.Redact` before they are logged or echoed; request bodies are not logged.
- **Every slice** adds `INFO` records for the state changes it introduces, with tests that assert
  them.

## Settled by slices

| Topic | Binding |
|---|---|
| **`$SYSTEM_HOME` resolution** | `server --home`, else env `SYSTEM_HOME`, else `~/.ai-harness`. `store/`, `repos/`, `workspaces/`, `runs/` and `logs/` are created on start. The run log root is `$SYSTEM_HOME/runs`. |
| **Definition clones** | First registration: `git clone --branch main -- <github-url> repos/<owner>/<repo>` (a repo without `main` is refused). Later starts and re-registration: `git -C repos/<owner>/<repo> pull --ff-only origin main`. Uses the host's `git` credentials. |
| **Startup failures** | If the store cannot open, the server still serves HTTP so `/health` can report it; project registration is refused. Invalid `--repos` input (bad URL, clone failure, no `.ai-harness/harness.yaml`) exits the server with code 1. A pull failure for an already registered project is recorded on that project and does not stop the server. |
| **Board definitions** | Read from `repos/<owner>/<repo>/.ai-harness/` at registration and after every pull, then cached; `GET /boards` serves the cache, never the disk, with each card's title, priority, attempts, failed flag, `awaiting`, `running` and facts, and a column's `full` (its four sub-columns hold `wip` cards; never for an unlimited column). `seq` is read before the boards, so a change racing the read is streamed again rather than missed. `project` (`owner/repo`) and `board` filter it; a filter matching nothing is `unknown_project` or `unknown_board` (404). `harness.yaml` lists the served boards (`integration` is `branch` or `main`; at least one board; ids present and unique); boards are ordered by priority, highest first. Unknown keys in either file are errors. A board is invalid when its `id` does not match `<id>.board.yaml`, `version` is not 1, it has no columns, a column id is empty, duplicated or `closed`/`stranded`, `entry` is not a column, a column with an action lacks `wip`, `wip` is not a positive integer or `unlimited`, an action/gate/publish type is unknown (gates accept `command`, `human`, `llm` and `card`), a `card` gate lacks `require` with at least one field, section or checklist, `require` is on any other gate, a `require` name is empty or listed twice, a gate id is empty or duplicated, a `next` target is neither a column nor `closed`, or an `agent` action lacks `prompt`, has a `budget` that is not a positive Go duration, or an `escalation` rung without `model` or with negative `attempts`. `when` predicates are kept as strings until the predicate language is settled. An invalid or missing board is reported in the snapshot with its errors and the server keeps serving. A missing `harness.yaml` refuses registration (`not_a_harness_project`); an invalid one refuses it (`invalid_harness_config`) or, on refresh, puts the project in `state: error`. |
| **Templates** | `.ai-harness/templates/<id>.md`: YAML frontmatter (`id` matching the file name, `version: 1`, `fields`, `sections`; unknown keys are errors) and a markdown skeleton body. A field has a `name` (not a header key or `facts`; unique), a `type` (`string`, `url`, `enum`, `list`, `bool`), `values` (only and always for `enum`) and optional `guidance`. A section has a unique `heading`, optional `kind: checklist` and `guidance`. Loaded and cached with the boards, at registration and after every pull; an invalid template is logged (`WARN template invalid`) and kept with its errors. A card naming an unknown or invalid template is still accepted. |
| **Card files** | A card file is `---\n`, YAML frontmatter, `---\n`, then the markdown body; a file without a leading `---` is all body. Frontmatter that is not valid YAML, or a block with no closing `---`, is refused (`invalid_frontmatter`, 422). Nothing else about content is refused. The header keys (`id`, `title`, `board`, `template`, `priority`, `created_by`, `created_at`) and `facts` are the harness's: changes to `board`, `template`, `created_by`, `created_at` and `facts` are discarded with a note; `title` and `priority` (`high` or `normal`; anything else keeps the current value with a note) are taken from the file; a supplied `id` is honoured (canonical lower case) when no card has it, else `card_exists`. Every other key is a template field, stored as given. Rendering writes the header, then fields in template order, remaining fields sorted, then `facts` only when non-empty. `created_by` is `human` for CLI and API callers. |
| **Card storage** | `cards` (migrations 2 and 3): header columns, `fields` and `facts` as JSON, `body`, `column_id`, `sub_column` (NULL exactly when the column is `draft`, `closed` or `stranded`), `rank` within its sub-column (lowest is the top), `revision`, `step` (steps passed in the current column; reset on every column change), `attempts` (failed tries in the current column; reset when the card enters another column or is restarted), `failed`, and `run_id` (the run in flight). `card_events` records `created`, `content`, `transition`, `answer` (with the outcome, note and facts), `reorder`, `run` (dispatched, finished or interrupted), `failed` and `restart` events stamped with the store `seq`; `Store.Mutate` advances `seq` first and passes it to the mutation. `card new` puts a card in `draft`; `submit` (or `--submit`) moves it to the bottom of the entry column's `ready`, refused with `invalid_board` when the board is invalid. `submit` works on drafts only (`not_draft`); `card edit` works on any card while no command runs for it (`running`, 409), so a human can meet a card gate in the flow. A card is addressed by its id or any unique prefix across the server: hex digits and dashes only, case-insensitive; no match is `card_not_found`, two matches `ambiguous_card`. `--project` is optional when exactly one served project has the board (`ambiguous_board` otherwise). |
| **Coordinator loop** | `internal/coordinator` runs one goroutine started with the server once the store opens, and stopped before `server stopped`. Each pass visits projects in serving order and their valid boards by priority; per board it repeatedly takes the next move — finish a card whose steps have all passed, then check a card at a `card` gate, then dispatch the command or agent step a card in `doing` is at (for a card without a workspace, only while one is free; for an agent step without an agent slot, only while one is free), then publish a done card (`keep`, or dispatch its `command` publish), then pull a published card into an open selected next (or `closed`), then start a ready card (in a column that runs commands or an agent, only while the project has a free workspace; in an agent column, only while an agent slot is free) — ordered by card priority (`high` first), then further right, then lower rank, until none is left. Failed cards and cards with a run in flight are never chosen but count against WIP. A column is worked only when its action is absent, `human`, `command` or `agent`, every gate is `human`, `command` or `card`, and publish is absent, `keep` or `command`; a column with an `llm` gate or an `agent` or `land` publish waits for a later slice, and cards are still pulled into it under WIP and wait in `ready`. A refusal for want of a workspace (`ErrNoWorkspace`) or an agent slot (`ErrNoSlot`) ends the board's turn. Selected next is the first `next` row without `when` (predicates are not interpreted yet; a column whose every row has one holds its published cards), else the next declared column, else `closed`. A column without `wip` is unlimited. Pacing per project: 2s after a pass that moved a card, doubling to 5 minutes while passes move nothing; `cards.Service` and the registry call `Wake(project)` after a submit, answer, reorder or `POST /projects`, which resets that project and runs a pass at once. |
| **Card verbs** | `cards.Service` takes one mutex for every state change (`New`, `Submit`, `Edit`, `Start`, `Finish`, `Publish`, `Pull`, `Answer`, `Check`, `Reorder`, `Dispatch`, `Complete`, `Restart`, `Requeue`); each re-reads the card and its board under the lock, checks the position it expects (`ErrWrongPosition` to the loop, which ends that board's turn), and writes with a conditional `UPDATE` as a backstop. Submit and pull count all four sub-columns of the target against its `wip` inside the same write (`column_full`). `harness answer` needs a note and exactly one of `--pass` and `--fail`; `--pass` moves the card to its next step, `--fail` follows the attempt rule below; a card not waiting on a human step (including a failed one) is `not_awaiting_answer`. Facts from `--fact k=v` replace keys of the same name. `harness reorder` swaps rank with the neighbour (`--up`, `--down`) or takes one less than the top (`--top`); at the edge it changes nothing and returns a note. A card's `awaiting` names its current human step (`action` or a gate id); `running` names the step of its run in flight (command or agent). `harness restart` sends a failed card to the bottom of its column's `ready` with `failed`, attempts and step cleared and its workspace released; any other card is `not_failed` (409). |
| **Steps and attempts** | A column's steps are its action (when `human`, `command` or `agent`) then each gate in order; a `command` publish runs after them in `done`. A command step's `timeout` is a Go duration (`90s`, `10m`; default 10m) and `run` is required. Exit 0 is `ok` (even at the deadline); anything else, a timeout or a setup failure is `stuck`. A failed action or gate (or `answer --fail`) counts an attempt and goes back to the action, except a failed `card` gate in a column whose action is `human`, which goes back to the action without counting one (the human edits the card and answers again); a failed publish counts an attempt and retries the publish. The action, gates and publish share one budget per column. `action.attempts` (default 1; `>= 0`, 0 meaning 1) is the number of failed tries a column allows — for an agent action with an `escalation` ladder, the sum of its rungs' `attempts` (a rung of 0 counting as 1; `action.attempts` is then ignored): when they are used up the card is marked `failed` and keeps its sub-column, WIP and workspace. A gate id may not be `action`. |
| **Workspaces** | Table `workspaces (project_id, name, dir, card_id, freshen)`. `Start` in a column with a command or agent step or a command publish binds an idle workspace of the project, else creates `ws<n>` at `$SYSTEM_HOME/workspaces/<owner>/<repo>/ws<n>`, while fewer than `--agents` of the project's workspaces are bound (`agents` is harness-wide, so the server holds at most agents × projects); otherwise the card waits in `ready`. A card in `doing` or `done` that reaches a command or agent step without a workspace (its column gained one after it started) is bound when the step is dispatched, while one is free. The binding lasts until the card is published (keep or command publish) or restarted. A workspace is cloned on its first run (`git clone --branch main` into `ws<n>.clone`, then moved into place, so a clone cut short is redone), `.harness/` is added to `.git/info/exclude` before every run when missing, and it is freshened before the first run after each bind: `git fetch --prune origin`, `git reset --hard`, `git clean -fdx`, `git checkout -B <branch> origin/<branch>`, where the branch is the card's `facts.branch`, else `main`. The freshen stays pending until one succeeds. Later steps and retries of the same binding reuse the clone as the previous step left it. Run logs are kept per card under `runs/`, so freshen leaves them; the card file is written at the start of every run, which is when a command reads it. |
| **Command runs** | `internal/execute` runs each dispatched command step in its own goroutine: write the rendered card to `.harness/card.md`, remove `.harness/output.json`, run `sh -c <run>` in the workspace in its own process group with `PROJECT_HOME` (the workspace), `SYSTEM_HOME`, `HARNESS_CARD`, `HARNESS_FACTS` (JSON), `HARNESS_OUTPUT` (`.harness/output.json`) and, in a column with `card` gates, `HARNESS_REQUIREMENTS` (`.harness/requirements.json`, removed before every run so a column without card gates never sees an earlier one), stdout and stderr to the run log; the group is killed when the command exits (taking anything it left in the background), on timeout, or on server stop. Afterwards it reads `$HARNESS_OUTPUT` (`summary`, `facts`; unreadable JSON is noted in the log and ignored) and the card file, and reports through `cards.Complete`, which merges the facts, takes back a changed card file like an edit (header kept, with discarded protected changes noted on the `content` event; an unparsable file is refused with a `WARN`), and applies the outcome. When the card's board turns invalid or loses its column while the command runs, the run is recorded, what it returned is discarded and the card is failed (`WARN card failed` with `err`), so a restart recovers it once the board is fixed. A run stopped by shutdown reports nothing; one that finishes as the server stops is still recorded, and the server waits for every run before `server stopped`. |
| **Run records** | Table `runs (id, card_id, project_id, column_id, step, kind, attempt, started_at, ended_at, outcome, exit_code, summary, log, model)`; `outcome` is `ok`, `stuck` or `interrupted`, `exit_code` is NULL when the command did not exit (always, for an agent run), and `model` is an agent run's Pi model (`provider/id`; empty for Pi's default or a command). The log is `$SYSTEM_HOME/runs/<owner>/<repo>/<card>/<run>.log`. A `card` gate's check is recorded as a finished `gate` run with an empty `log`, no exit code and the unmet requirements as its summary, one per line, and a `run` event carrying `unmet`. A card's latest run is served as `last_run` (with `model`, an agent run's Pi model), and `harness card show` prints its outcome, its model when it has one, log path when it has one, and summary lines. On start, before the loop, every run still in flight is marked `interrupted` and its card goes back to the bottom of its column's `ready` (attempts cleared, workspace and agent slot released). Reaping a run that outlives its server stays open. |
| **Server config** | `$SYSTEM_HOME/server.yaml` (`internal/serverconfig`), read once at start: `models` maps a model name, as boards use it in `escalation[].model`, to a Pi model `provider/id` (`cheap: litellm/deepseek-v4-flash`), and `agents` is the saved agent pool size N. A missing or empty file defines no models and no N; unknown keys, a blank name, a value without a `/` or a negative `agents` exit the server with code 1 (`ERROR server config invalid`). `INFO server config loaded` (`path`, `models`). The server writes the file only to save `agents` (below): it edits the YAML tree, so comments, key order and every other key are kept, writes `.server.yaml.tmp` beside it with the file's mode (0644 when new) and renames it into place. |
| **Agent slots** | N (see **Agent pool**) is also a harness-wide pool of agent slots, stored as `cards.slot` (unique while held; migration 5). `Start` in a column whose action is `agent` takes the lowest free slot index and a workspace in one write, refused with `ErrNoSlot` while N or more slots are held — so lowering N never stops a run; it refuses new starts until enough are released (burn-down). A card reaching an agent step without a slot takes one at dispatch, under the same rule. The slot is released when the card is published (keep or command publish), restarted or requeued after an interrupted run; a failed card keeps it. `INFO slot taken` and `slot released` (`slot`, `card`, `project`). `GET /health` reports `agents.held` and, per held slot lowest first, `cardId`, `project` (`owner/repo`), `piStatus` (`idle` while the card has no run in flight; else the agent's live status from the runner hub: `starting`, `running` or `stopped`) and `logUrl` (the card's current or latest run log, also listed in `logs.slots`). |
| **Agent runs** | An `agent` action needs `prompt` (a path relative to the workspace, or using `$PROJECT_HOME`/`$SYSTEM_HOME`) and may set `budget` (a positive Go duration; default 30m, a wall-clock limit) and `escalation` (each rung needs `model`; `attempts >= 0`). Each attempt climbs the ladder: attempt N runs on the model of the rung N falls in (with `[{model: cheap, attempts: 3}, {model: strong, attempts: 2}]`, attempts 1–3 on `cheap` and 4–5 on `strong`), counting every failed attempt of the card in the column, whichever step failed. The name is resolved through `server.yaml`; no ladder means Pi's default, and a name `server.yaml` does not define makes that attempt stuck with that as its summary (`WARN board model undefined`, with `project`, `board`, `column` and `model`, is logged for it whenever the board is loaded). A card whose next attempt falls beyond the ladder (it was shortened under the card) is marked `failed` when it would be dispatched, with no run. The prompt is the prompt file, a blank line, then an appendix: **Card requirements** (each card gate's fields, sections and checklists with their template type and guidance, when the column has card gates), **Previous attempt** (on a retry, the latest failure in the column: a stuck run's summary and the last 4KB of its log from a line start, a failed card gate's unmet lines, or a failed human answer's note) and **Harness contract** (edit `$HARNESS_CARD`; write `{"summary","facts"}` to `$HARNESS_OUTPUT`, or `{"outcome":"stuck","summary"}` to give up). The executor prepares the workspace as for a command, then `internal/runner` spawns `harness-runner` (`--runner`, default beside the server executable; `INFO runner probed` with `found`, `path`) in the workspace in its own process group with the command variables plus `HARNESS_RUNNER_URL`, `HARNESS_RUNNER_TOKEN` and `HARNESS_RUN_ID`; its stdout and stderr go to the run log. The runner dials back (below), runs `pi --mode rpc --no-session [--model provider/id]` in the workspace and sends the prompt. The hub renders Pi's events into `<run>.log` (assistant text a message at a time; each tool call with its command, path, pattern or URL cut to 120 characters; tool errors; retries; refusals; how Pi settled; the outcome) and appends each raw event to `<run>.events.jsonl`. Pi settling normally is `ok`, overridden by `outcome: stuck` in `$HARNESS_OUTPUT` (whose summary and facts are taken as for a command); Pi aborted, an assistant error, a refused prompt, Pi exiting before it settles, the runner failing to start, exiting or not connecting within 30s (`WARN agent failed to connect`), disconnecting without a result, or the budget running out (`cancel`, then the process group killed after 10s; summary `budget 30m exceeded`) are `stuck`, with the runner's summary kept over the output's. Server stop kills the run and reports nothing, as for commands. `INFO agent started` (`project`, `card`, `run_id`, `slot`, `model`, `pid`) and `agent finished` (`project`, `card`, `run_id`, `outcome`); the prompt and token are never logged. |
| **Runner protocol** | `docs/runner/protocol.yaml`. The runner dials `GET /runner` on the server's listener (not part of the client API) with `Authorization: Bearer <token>`: 32 random bytes, hex-encoded, made per run, good for one connection, dropped when the run ends; anything else is 401. Envelope `{type, ts, run_id, id, payload}`; sync `run` and `cancel` (server to runner) and `result` (runner to server), each acked with `{type: ack, id}`; async `ready` (`pid`), `pi_event` (one Pi RPC record) and `pi_stderr` (`line`). Pi's stdout is split on LF only (never U+2028/U+2029), dropping a CR before it; a line that is not a JSON object goes out as `pi_stderr`. After its result is acked the runner closes Pi's stdin, waits up to 10s and kills it; on `cancel` it sends Pi `abort`, closes stdin and sends SIGTERM, then SIGKILL after 10s; the connection closing kills Pi. **Tooling:** Bun, no dependencies; `bun test` with `coverageThreshold = 1.0` (run by `scripts/check-coverage.sh` and CI's `runner` job) against a fake `pi` and a `Bun.serve` stand-in server; `scripts/build.sh` compiles `runner/src/main.ts` with `bun build --compile` into `bin/harness-runner`. Server tests use a Go fake runner (`internal/runner/testdata/fakerunner`). |
| **Card requirements** | A `card` gate (`require: { fields, sections, checklists }`) is checked by the coordinator in-process, with no workspace, by `internal/requirements`, which `harness card check` shares. Against the card's template: a missing template is `template "X" is not defined`, an invalid one `template "X" has errors`, and a name the template does not declare fails as `… is not declared by template "Y"` (a checklist must be a `kind: checklist` section). Fields: `string` is non-blank text, `url` an absolute `http`/`https` URL with a host, `enum` one of `values`, `list` a non-empty list of non-blank text, `bool` `true` or `false`; a missing or invalid value is reported with what was found (quoted, cut at 40 characters). Sections match a `## ` heading exactly (the first wins) and run to the next `## `; one is empty when blank or holding only placeholders (`…` or `...`, optionally after a list or checkbox marker). Checklist items are `- [ ]`/`- [x]` lines (`*`, `+` and `X` too) other than placeholders; none is `has no items`, else `N of M boxes not ticked`. Every unmet requirement is reported. `$HARNESS_REQUIREMENTS` is JSON: `template`, `template_problem` when the template is missing or invalid, `gates` (each `id` with `fields` — `name`, `declared`, `type`, `values`, `guidance` — and `sections` and `checklists` — `heading`, `declared`, `checklist`, `guidance`), and on a retry after a failed card gate in the column, `unmet` as `<gate>: <requirement>` lines. `harness card check [--file]` reads it and the card (`$HARNESS_CARD` by default), prints `ok` or the unmet lines in that form, and exits 0, 1, or 2 when it cannot check. |
| **Board stream** | `GET /ws/board?project=&board=&since=` (`github.com/coder/websocket`) streams one board; project, board and a non-negative `since` are required (`invalid_request`, 400), and the board must be served (404) and readable (503) before the upgrade. Every committed `Store.Mutate` (`Store.SetCommitted`) and every registry refresh calls `Hub.Changed`, which never blocks: each subscriber has a one-slot wake, so a burst of changes costs one re-read. A woken subscriber rebuilds its board as `GET /boards` would and sends `{type: board, ts, seq, data: {project: {id, name}, board}}` only when the board's JSON differs from the last one sent. Catch-up: when the store has moved past `since`, the first read is sent at once; otherwise it becomes the baseline and the first message is the next change. Up to 16 messages wait for a subscriber; the next one closes it with 1013 (`slow`) and the client reconnects with a fresh snapshot. A writer goroutine pings every 30s and closes with 1001 (`ping`) when no pong comes within 30s. The board ceasing to be served closes with 1008 (`board_gone`), a failed read with 1011 (`error`), the client leaving is `client`, and stopping the server closes every stream with 1001 (`shutdown`) before the HTTP server shuts down. `INFO stream subscribed` (`stream: board`, `project`, `board`, `since`) and `INFO stream closed` (`stream: board`, `project`, `board`, `reason`, `seq` last sent). `harness status --watch --project --board` takes the snapshot, follows the stream, clears and redraws on each message, and on a close starts again after 1s, doubling to 30s (reset by a successful connection); an unknown project or board exits 1, Ctrl-C exits 0. |
| **Agent pool** | `internal/agents` holds N while the server runs. At start N is `--agents` when given explicitly, else `agents` in `server.yaml`, else 1. `PUT /agents {"agents": N}` (`harness agents set <N>`) resizes it live: N must be an integer `>= 0` (`invalid_request`, 400); `server.yaml` is saved first, and when that fails N is unchanged (`config_write_failed`, 500). Then the card resource takes N at once (an atomic read by every `Start`, `Dispatch` and workspace check), the coordinator visits every project, and the agents stream is woken. Raising N frees slots and workspaces for the next pass; lowering it stops nothing — running cards keep their slots and run to completion, and new starts are refused until fewer than N are held (burn-down). The reply is `{agents, previous, note}`, `agents` being the pool as below; `note` says, when the server was started with an explicit `--agents`, that the flag overrides the saved value at the next start (the value is saved anyway). `GET /agents` (`harness agents [--json]`) and `agents` in `GET /health` are one view: N, `held`, and each held slot. `INFO agents set` (`from`, `to`, `held`, `path`). |
| **Agents stream** | `GET /ws/agents` streams the pool through the board stream's hub: `{type: agents, ts, data}` with `data` as `GET /agents`, sent at once on connect and again whenever it differs from the last one sent. It is woken by every store commit (slots are taken and released in card writes), every resize and every change of an agent's live status (`runner.Hub.SetOnStatus`). Pings, the 16-message queue and closes are as on the board stream; there is no `board_gone`. 503 `store_unavailable` before the upgrade when the store is not open. `INFO stream subscribed` and `stream closed` with `stream: agents` and no seqs. |
| **Run logs** | A log is addressed by agent slot (the card holding it) or card ref; `harness logs <slot|card>` reads a bare number as a slot unless `--card` is given. The run is the card's run in flight, else its latest run with a log (a card gate's check has none). `GET /logs?card=|slot=[&limit=]` returns `{card, run, step, running, size, truncated, content}`: at most the last `limit` bytes (default and maximum 1 MiB); a read starting part way through a line drops that line unless nothing follows it; a log not yet created is empty. Exactly one of `card` and `slot` (`invalid_request`, 400); `card_not_found`, `slot_free` and `no_run_log` are 404, `ambiguous_card` 409. `GET /ws/logs?card=|slot=` (`harness logs -f`) is checked the same way before the upgrade, then follows that run from the start of its log: every 200ms it reads what the log has grown by and sends `{type: log, ts, data: {run, offset, text}}` (at most 64 KiB a message; a UTF-8 rune cut at the end waits for the next read), and once the run has ended (`runs.ended_at`) it sends the rest, `{type: end, ts, data: {run, outcome}}` and closes with 1000 (`ended`). The client leaving is `client`, a failed read 1011 (`error`), and stopping the server closes every follow with 1001 (`shutdown`). `harness logs -f` prints the text as it comes, then `run <id> ended: <outcome>` on stderr, and exits 0; Ctrl-C exits 0. `INFO log followed` (`card`, `run_id`, `path`) and `log follow closed` (`card`, `run_id`, `reason`, `bytes`); log content is never logged. |
| **Health semantics** | `GET /health` returns `status: unavailable` with HTTP 503 when the store cannot be opened or read (including the held agent slots); otherwise 200 and `ok`. Per-project refresh failures show as that project's `state: error` and do not change the top-level status. `harness health` prints the body either way and exits 1 on 503. |

## Open Technical topics — triage

Infrastructure above is **target**, locked. Remaining items wait on a **product slice** trigger —
not because we plan to swap foundations later.

### Lock with the named slice

| Topic | Resolve when |
|---|---|
| **Run-record reap** | First agent run that must survive a server crash (command and agent runs are otherwise settled in **Run records** and **Agent runs**) |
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
