# Agent entry guide

The harness has three entry paths: a human operator, a board session agent and a board agent.
They share one server, one API and the same store; they differ in who drives them, what workspace
they act in and which workspace skills they load. Start at [README.md](../README.md) for the
checkout map, [docs/README.md](README.md) for the design spine and ADRs, and
[board-reference.md](board-reference.md) for the configurable board format.

## Human operator

A person builds the binaries with `./scripts/build.sh` and runs the server and web UI with
`./scripts/start.sh`; the script forwards arguments to `bin/harness-server`, defaults
`HARNESS_ADDR` to `127.0.0.1:8741` and the UI port `PORT` to `8742`, and needs a prior build. The
`bin/` directory then holds the CLI (`bin/harness`), server, Pi runner and UI. The CLI and web UI
are ordinary API clients; the server owns the store, definition clones, card workspaces, and each
board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`), shared by that
board's session agent and the operator files API. The legacy project session clone at
`workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
`Manager.Ensure` callers, never by a board session agent.

The operator works on cards through the web UI or `bin/harness`, opens an interactive board
session from the UI, starts and stops projects, and reviews board definitions under
`.ai-harness/`. Boards, templates, prompts and gates are project configuration, not hard-coded
harness behaviour: see [board-reference.md](board-reference.md) and the project's own
[ai-harness definitions](../.ai-harness/README.md). Design and wire references live in
[docs/README.md](README.md), [conceptual design](conceptual-design.md),
[architecture](architecture.md), [technical design](technical-design.md) and
[the codebase map](codebase-map.md).

## Session agent

Each served board has its own session keyed by `(project, board)`: one interactive Pi
conversation, transcript, Pi state, subscriber set and lifecycle independent of every other
board. Its conversation lives under `runs/<project>/boards/<board>/session/` (legacy
`runs/<project>/session/` files are untouched) and session agents work in the project's
persistent session workspace clone `workspaces/<owner>/<repo>/session/<board>/`, shared with the
operator files API. The legacy project session clone at `workspaces/<project>/session/` is
preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a
board session agent. The clone is never reused unless it is a directory containing `.git`: an
empty non-clone directory is removed and re-cloned (`INFO session workspace repaired`), while a
non-empty non-clone path fails with `ErrNotClone` and keeps its contents; the runner refuses a
missing, non-directory or non-clone session workspace before spawning Pi. The board id is one path
component (`.`, `..` or a path separator is refused). It has its own session seat beside the
board's N agent slots, and `/new` discards only that board's conversation while `/reset [branch]`
aborts only that board's turn and resets that board's session workspace clone (retaining its
files). Removing or renaming a board
stops its live session, closes subscribers and rejects further operations with `unknown_board`
while retaining its files. It is not a board agent and is not bound to a card. The operator's
prompt is the first regular `.ai-harness/prompts/session/<board>.md`, else regular
`.ai-harness/prompts/session.md`, else none; another board's prompt is never used. The longer
how-to is `.pi/skills/harness-session/SKILL.md`. A board session agent works on the named board
using `$HARNESS_PROJECT` and `$HARNESS_BOARD` (inherited `HARNESS_BOARD` is stripped), which the
CLI takes as the defaults for `--project` and `--board`; outside a session a board must be named
explicitly and no endpoint guesses one. Session agents discover `harness-session` and every
other workspace skill under `.pi/skills` and act through the same loopback operator API as a
human, with session-agent work in that board's session workspace clone
(`workspaces/<owner>/<repo>/session/<board>/`, shared with the operator files API, which is
confined to that same clone). It may perform operator actions, including
committing and pushing `main` when the operator asks, and it must not write the store directly.

## Board agent

A board agent is a one-shot Pi run dispatched by the coordinator for a card and a column. It
runs in a reusable card workspace clone with the harness environment: `$HARNESS_CARD` is the
materialized card, `$HARNESS_OUTPUT` is where it writes `{"summary", "facts"}` (or an outcome)
and `$HARNESS_FACTS` is the facts JSON itself. It does not see other cards, receives no board
mutation credentials and never writes the store; the coordinator harvests its card edit and
records the result. Its prompt is the column's action prompt plus the harness appendix (card
requirements, parent pointer, previous attempt or rework evidence, dependencies and the card).

Board flow comes from the project's configurable boards, not from fixed harness columns. See
[board-reference.md](board-reference.md) for actions, gates, publishes, `next` and rework. The
shipped project's column prompts are under [`.ai-harness/prompts/`](../.ai-harness/prompts/), its
deterministic gates under [`.ai-harness/gates/`](../.ai-harness/gates/) and its board definitions
under [`.ai-harness/boards/`](../.ai-harness/boards/); the design spine's
[conceptual design](conceptual-design.md), [architecture](architecture.md) and
[technical design](technical-design.md) are the authority for behaviour.

## Runner invocation and skill loading

The server spawns `bin/harness-runner` in the workspace and dials back over the runner protocol
([runner README](runner/README.md)). For a board `run`, the runner starts Pi in the workspace
with:

```
pi --mode rpc --no-session --approve --no-skills [--skill $SYSTEM_HOME/skills/<name> ...] [--skill .pi/skills/<name> ...] [--model provider/id]
```

- `--approve` trusts the workspace's `.pi/skills/` and `AGENTS.md`.
- `--no-skills` suppresses Pi's auto-discovered global skill locations such as
  `~/.agents/skills` and `~/.pi/agent/skills`; `HOME` is still inherited for auth, models and
  settings.
- The runner passes deployed skill directories from `$SYSTEM_HOME/skills` first with
  `--skill <path>` in payload order, skipping `harness-session`, duplicate names and names
  shadowed by a workspace skill (workspace copies win name clashes), then each directory under
  the workspace's `.pi/skills` explicitly with `--skill .pi/skills/<name>` in name order, except
  `harness-session`, which is denied to board runs and belongs to board session agents.

The `harness-session` exception keeps the operator's interactive playbook out of card work:
board agents execute one card under their column prompt, while a board session agent assists the
operator on its named board. An explicit skill list passed on the wire replaces both deployed
and workspace discovery; when no explicit skills are sent, the runner passes the deployed and
workspace skills as above.

## Prompt ownership

Column prompts under `.ai-harness/prompts/` are self-contained: each carries the rules its
column's agent needs, and column prompts carry their own rules and do not tell an agent to read a
skill file as a startup step. The harness appends card requirements, evidence and the harness
contract to the prompt and passes the deployed and workspace skills explicitly. `.pi/skills/` stays the
session and human reference: the workspace skills document conventions and reusable procedures,
they are not an extra mandatory startup step for board agents. When changing a prompt or skill,
keep the matching docsguard pins in step with the text.

## Shipped skills

The harness ships six harness-generic skills embedded under `internal/skills`; the server
reconciles them into `$SYSTEM_HOME/skills` on start. This repository keeps four repo-only skills
in `.pi/skills`: `harness-gates`, `harness-planning`, `harness-session` and `ideation`. Session
agents discover `harness-session` and every other workspace skill; board agents receive the
deployed `$SYSTEM_HOME/skills` directories ahead of workspace skill directories through the
explicit `--skill` allowlist, both except `harness-session`, with workspace copies winning name
clashes.
Humans and board session agents read the matching `SKILL.md`.

| Skill | Location | Purpose | Loaded for |
|---|---|---|---|
| `conventional-commits` | shipped (`internal/skills`) | Format git commits as Conventional Commits 1.0.0 with a `Card: <guid>` footer | Deployed to `$SYSTEM_HOME/skills`; use when creating commits on a card branch |
| `deep-modules` | shipped (`internal/skills`) | Design deep modules behind a small interface at a clean seam, tested through that interface | Deployed to `$SYSTEM_HOME/skills`; use when planning or building a change that adds or moves a seam |
| `go-coverage` | shipped (`internal/skills`) | Enforce 100% Go statement coverage and explain the focused test rules | Deployed to `$SYSTEM_HOME/skills`; use for any Go or runner change |
| `harness` | shipped (`internal/skills`) | Work inside a harness-managed project: definitions, environment, roles, read-only inspection and deployed skills | Deployed to `$SYSTEM_HOME/skills`; use when starting a card or session |
| `harness-gates` | repo-only (`.pi/skills`) | Explain columns, gates, facts, keep-publish and how not to duplicate a gate | Board runs and session agents; use when planning or building |
| `harness-planning` | repo-only (`.pi/skills`) | Fill a story card to Cursor-plan quality in the plan column | Board runs and session agents; use in the plan column, not to implement |
| `harness-session` | repo-only (`.pi/skills`) | Operator guide for the interactive board session agent: board commands, card writing, maintenance and workspace etiquette | Board session agents only; denied to board runs |
| `ideation` | repo-only (`.pi/skills`) | Move an idea card through the ideation board and emit children onto the build board | Board runs and session agents; session and human reference for ideas |
| `incremental-commits` | shipped (`internal/skills`) | Walk a mermaid Task graph as small green commits, one node per commit | Deployed to `$SYSTEM_HOME/skills`; use when building a released card |
| `spec-spine` | shipped (`internal/skills`) | Keep conceptual, architecture, technical design and the API package consistent with code | Deployed to `$SYSTEM_HOME/skills`; use when behaviour, restart, land, evidence or wire fields change |
