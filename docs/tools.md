# Executables reference

Single operator/developer reference for the four binaries built by `scripts/build.sh`:
`harness`, `harness-server`, `harness-runner` and `harness-ui`. Board definitions, prompts and
gates are project configuration and live in `docs/board-reference.md`; the HTTP and WebSocket
wire lives in the API package.

## harness

`harness` is the CLI client and the command-step checker. Invoke it as
`harness <command> [arguments] [flags]`.

Global flags accepted by every command form are `--addr` (a value flag naming the server
address; default from `HARNESS_ADDR`, else `127.0.0.1:8741`) and `-h` or `--help` (prints that
command's usage to stdout and exits 0). `harness help <command>` prints the same usage as
`harness <command> --help`. Bare `harness help`, top-level `-h` and top-level `--help` print
the general screen on stderr and exit 0; bare `harness` prints the general screen on stderr and
exits 2. The CLI takes long flags with a separate value argument for value flags and alone for
boolean flags; it does not accept the equals form. `--` is the text separator for
`session send`, which joins the remaining arguments with spaces.

| Command | Arguments | Flags | Purpose |
|---|---|---|---|
| `health` | none | — | GET /health and print JSON |
| `project add` | `<github-url>` | — | Register a project |
| `status` | none | `--json`, `--project`, `--board`, `--watch` | Boards and columns of every project; `--watch` follows one board |
| `board freeze` | `<board>` (or none with `--all`) | `--project`, `--all` | Freeze one served board or every served board |
| `board resume` | `<board>` (or none with `--all`) | `--project`, `--all` | Resume one served board or every served board |
| `card new` | none | `--board`, `--template`, `--project`, `--from`, `--submit` | Create a draft card, optionally submitted to ready |
| `card submit` | `<card>` | — | Move a draft to its board's entry column |
| `card delete` | `<card>` | — | Delete a card in any column and its events |
| `card edit` | `<card>` | `--from` | Replace a card's content (refused while a command runs) |
| `card show` | `<card>` | `--json` | Print a card file and its position |
| `card check` | none | `--file` | Check a card file against its column's card gates without the server |
| `branch check` | none | `--branch`, `--dir` | Check the branch still rebases cleanly onto origin/main (0 clean, 1 conflicts, 2 cannot check) |
| `branch rebase` | none | `--branch`, `--dir` | Rebase the branch onto origin/main and push it with a lease |
| `answer` | `<card>` | `--pass`, `--fail`, `--note`, `--fact` | Answer the human step a card waits on |
| `reorder` | `<card>` | `--top`, `--up`, `--down` | Move a card within its sub-column |
| `move` | `<card>` | `--column` | Move a stranded card to the bottom of an open column's ready |
| `restart` | `<card>` | `--to-action`, `--fact` | Clear failed and attempts; retry publish in done or send back to ready |
| `agents` | none | `--json` | Show the agent slot pool and the card in each slot |
| `agents set` | `<N>` | — | Resize the agent slot pool live and save it to server.yaml |
| `logs` | `<slot or card>` (or none with `--run`) | `-f`, `--follow`, `--card`, `--run` | Print or follow a run log by slot, card or run id |
| `runs` | `<card>` | — | List every run of the card, newest first |
| `session` | none | `--project`, `--board`, `-f`, `--follow` | Print session status; follow the session stream with `-f` or `--follow` |
| `session send` | none, then `--` and the text | `--project`, `--board`, `--steer`, `--follow-up` | Send a message to the board session |
| `session abort` | none | `--project`, `--board` | Stop the current turn |
| `session new` | none | `--project`, `--board` | Discard the conversation |
| `session compact` | none | `--project`, `--board` | Compact the session conversation |
| `session reset` | none | `--project`, `--board`, `--branch` | Fetch, discard the workspace tree and check out origin of the branch |
| `session model` | `<name>` | `--project`, `--board` | Switch the session model |
| `session cat` | `<path>` | `--project`, `--board` | Read a session workspace file |
| `session ls` | `[path]` | `--project`, `--board` | List a session workspace directory |
| `session diff` | `[path]` | `--project`, `--board` | Show session workspace changes against HEAD |
| `help` | `[<command>]` | — | Print one command's usage, or the general screen when no command is given |

`<card>` is an id or unique prefix. `--fact` takes `k=v` and merges facts. For session
commands `--project` defaults to `HARNESS_PROJECT` and `--board` falls back to `HARNESS_BOARD`,
then the project's only served board; `session cat`, `session ls` and `session diff` without
`--project` resolve the single served project. `branch check` and `branch rebase` default
`--branch` to `facts.branch` from `HARNESS_FACTS`, then the current branch, and refuse `main`.

Environment variables:

| Variable | Required/default | Effect |
|---|---|---|
| `HARNESS_ADDR` | default `127.0.0.1:8741` | Default server address when `--addr` is absent |
| `HARNESS_PROJECT` | unset | Default `--project` for commands that accept it |
| `HARNESS_BOARD` | unset | Default `--board` for commands that accept it, including session commands |
| `HARNESS_REQUIREMENTS` | unset; required by `card check` | Path to the requirements JSON that `card check` reads |
| `HARNESS_CARD` | unset | Card file `card check` reads when `--file` is absent |
| `HARNESS_FACTS` | unset | Card facts JSON; `branch check` and `branch rebase` read `facts.branch` from it |

Config files: none for `harness` itself. `card check` reads the requirements JSON named by
`HARNESS_REQUIREMENTS` and the card file from `--file` or `HARNESS_CARD`; `branch` reads the
JSON in `HARNESS_FACTS`. There is no harness config file.

Exit codes:

- `0` success, help or a clean check.
- `1` command, git or server error, including a health failure and a failed rebase; `branch
  check` returns 1 with the conflicted paths on stdout.
- `2` usage error or cannot check, including unknown commands or arguments, missing flag
  values, bare `harness`, `help` with an unknown command and `help` with extra arguments.
  `branch check` returns 0 when the branch rebases cleanly onto origin/main, 1 when it
  conflicts and 2 when it cannot check. `card check` returns 0 when every gate is met (`ok`),
  1 when gates are unmet and 2 when it cannot check.

## harness-server

`harness-server [flags]` runs the coordinator, store, HTTP/WebSocket server and runner hub. It
accepts no positional arguments. Flags use Go's flag package syntax: one or two leading dashes,
and these non-boolean flags take a separate value or the equals form (-flag value or
-flag=value).

| Flag | Type | Default | Meaning |
|---|---|---|---|
| `-listen` | string | `127.0.0.1:8741` | HTTP listen address |
| `-agents` | int | `1` | Agent slot pool size (`>= 0`) |
| `-session-idle` | duration | `15m` | Idle duration before a live project session ends (`> 0`) |
| `-home` | string | empty | Harness root; resolves `$SYSTEM_HOME` when empty, else `~/.ai-harness` |
| `-repos` | string | empty | Comma-separated GitHub URLs to serve, in serving order |
| `-log-level` | string | `info` | Server log level: `debug`, `info`, `warn` or `error` |
| `-log-format` | string | `text` | Server log format: `text` or `json` |
| `-runner` | string | empty | Pi runner binary; defaults to `harness-runner` beside the executable |
| `-ui-origin` | string | empty | Comma-separated extra browser origins allowed besides the default UI origins |

Environment variables:

| Variable | Required/default | Effect |
|---|---|---|
| `SYSTEM_HOME` | default `~/.ai-harness` | Harness root when `-home` is empty; holds `server.yaml`, the store, logs, skills, repos and workspaces |

Config files: `harness-server` reads `$SYSTEM_HOME/server.yaml` with keys `models`, `agents`
and `session_idle`. A missing file is an empty config; unknown keys are invalid. Explicit
`-agents` and `-session-idle` flags override the file's values; `harness agents set` updates
`agents`. The server also writes `logs/server.log` under `$SYSTEM_HOME`.

Exit codes:

- `0` normal shutdown or accepted restart request.
- `1` startup or runtime failure, including home resolution, layout, log open, skills sync,
  invalid config, store or repo startup, listen or serve failure.
- `2` flag or validation failure, including an unknown flag, `-agents` below 0, a non-positive
  `-session-idle`, an invalid `-log-level` or `-log-format`, or hidden updater usage.

Hidden mode: `harness-server __restart-updater <spec-path>` is dispatched before flag parsing,
takes exactly one spec path (wrong argument count prints usage and exits 2), runs the detached
updater, logs to `$SYSTEM_HOME/logs/restart.log`, and exits 0 on success or 1 on failure.

## harness-runner

`harness-runner` is the Pi runner spawned by `harness-server`. It takes no flags or positional
arguments. Config files: none — one-shot runs read workspace `.pi/skills` directory names and
Pi owns its own config, so there is no harness config file.

Environment variables:

| Variable | Required/default | Effect |
|---|---|---|
| `HARNESS_RUNNER_URL` | required | WebSocket URL to dial |
| `HARNESS_RUNNER_TOKEN` | required | Bearer token sent as the Authorization header (single use) |
| `HARNESS_RUN_ID` | unset | One-shot run id reported on the wire; ignored in session mode |
| `HARNESS_PI` | default `pi` | Pi command started in RPC mode |
| `HARNESS_RUNNER_MODE` | unset or other | `session` selects long-lived project-session mode; unset or any other value selects one-shot mode |

Modes and notes: one-shot mode dials the server, starts Pi on the `run` message, forwards its
output and reports a result; a Pi failure is reported as a run result (`stuck` or `unavailable`)
rather than a process failure. Session mode starts Pi on the `session` message, streams events
for the live project session and never sends a result. The runner exits when the connection
closes or the session ends normally.

Exit codes:

- `0` normal completion, including a Pi failure reported as a run result and a normal session
  end.
- `1` startup, connect or authentication failure, or session connection loss without a normal
  end.

## harness-ui

`harness-ui` is the web UI process. It takes no flags or positional arguments. Config files:
none, and no harness config file.

Environment variables:

| Variable | Required/default | Effect |
|---|---|---|
| `PORT` | default `8742` | Listen port |
| `HARNESS_ADDR` | default `127.0.0.1:8741` | Upstream `harness-server` address for proxying |

Loopback only: the UI binds `127.0.0.1`, serves the embedded page assets with `no-store`, and
proxies `/api/*` to `http://$HARNESS_ADDR` and `/ws/*` to `ws://$HARNESS_ADDR`. The Host and
Origin guard rejects browser requests outside the UI's own origin or configured origins.

Exit codes: there is no application-defined exit code; the process runs until signalled, and
startup failures exit nonzero from Bun.
