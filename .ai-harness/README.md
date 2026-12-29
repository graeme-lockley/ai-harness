# ai-harness — project definitions

This tree is the **definition clock** for dogfooding the harness against itself. It is
configurable project configuration: the schema and flow rules for `harness.yaml` and board files
are in the [board reference](../docs/board-reference.md), and the harness hard-codes no board
layout. The [root README](../README.md) is the checkout entry map; the [agent entry guide](../docs/agents.md)
covers the human, board-session and board-agent paths and shipped skills; the [docs index](../docs/README.md)
lists the design spine and [ADR 0013](../docs/adr/0013-documentation-entry-paths-and-shipped-skills.md).

| Path | Role |
|---|---|
| `harness.yaml` | Project binding: `integration: branch`, boards `ideation` and `build` |
| `boards/ideation.board.yaml` | Ideation path (capture → shape → release → refine → delivering → closed) |
| `boards/build.board.yaml` | Delivery path (plan → release → deps → branch → … → land) |
| `templates/idea.md` | Idea card shape (Intent, Scope, Questions, Decisions, Documents, Children; views Shape, Refine) |
| `templates/story.md` | Delivery card shape (kind, estimate, plan/build/review sections; views Brief, Plan, Review) |
| `prompts/` | Agent and human instructions per column |
| `gates/` | Deterministic command gates (and `create-branch.sh`) |

Harness-generic shipped skills are embedded under `internal/skills` and reconciled into
`$SYSTEM_HOME/skills` on server start. This repository's repo-only Pi skills live in
[`.pi/skills/`](../.pi/skills/) (not here), with the shipped inventory and board-versus-session
loading rule in the [agent entry guide](../docs/agents.md). Models `reasoning` and `fast` must be
mapped in `$SYSTEM_HOME/server.yaml` (this host: `litellm/reasoning`, `litellm/fast`).

Each served board has its own session keyed by `(project, board)`: the operator's interactive Pi
on its own session seat beside the board's N agent slots, with its conversation under
`runs/<project>/boards/<board>/session/` (Pi session state, transcript, log, events). Session
agents and the operator files API share that board's persistent session workspace clone at
`workspaces/<owner>/<repo>/session/<board>/`; the legacy project session clone
`workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
`Manager.Ensure` callers, never by a board session agent, and legacy `runs/<project>/session/`
files are untouched. An empty non-clone session directory is removed and re-cloned, while a
non-empty non-clone path is refused with `ErrNotClone` without deleting its contents; the runner
refuses a missing, non-directory or non-clone session workspace before spawning Pi. `/new` affects only that
board's conversation; `/reset [branch]` aborts only that board's turn and resets that board's
session workspace clone to `origin/<branch>` while retaining its files. The board id is one path component (`.`, `..` or a path separator is refused). Its prompt
is the first regular `.ai-harness/prompts/session/<board>.md`, else regular
`.ai-harness/prompts/session.md`, else none, and another board's prompt is never used; the longer
how-to is `.pi/skills/harness-session/`. The agent works on the named board through
`$HARNESS_PROJECT` and `$HARNESS_BOARD` (`--project` and `--board` defaults; inherited
`HARNESS_BOARD` is stripped); outside a session a board must be named explicitly. Removing or
renaming a board stops its live session, closes its subscribers and rejects further operations
with `unknown_board` while retaining its files.

## Ideation path

Entry is `capture`. An idea card uses template `idea`. Chat stays the conversation; the card is the record.

| Column | Who | What | After |
|---|---|---|---|
| `capture` | **human** | Intent, Scope, and named Questions. Answers are not required yet (`prompts/capture.md`) | `captured` gate |
| `shape` | agent | Answer every question; fill Decisions, Documents, Children | `shaped`, `questions-answered` |
| `release` | **human** | Accept the shaped idea. Do not reopen whether an answer is sufficient (`prompts/idea-release.md`) | rework `release → shape` |
| `refine` | agent, then **human** | Exact children; a human accepts the set | `children`, `children-ready`, `accept-children`; publish creates the children on `build` `plan` and links them to the idea |
| `delivering` | coordinator | — | Wait until every emitted child is `closed`; no action, workspace or agent slot | `children-closed` gate |

The questions gate checks that each answer is present. It does not judge sufficiency. When Documents is not `None.`, refine writes one docs child with `depends_on: none` and the other children depend on it. Publish links each child through the card parent relation; the idea waits in `delivering` until its `children-closed` gate sees every child `closed`, then closes.

## Delivery path

Entry is `plan`. A card in `plan` waits in `ready` until every card named in its `depends_on`
list has published its plan, without taking a workspace, agent slot or attempt; its share of the
agent pool stays free for another ready card. The `release` column auto-approves: a planned card
passes straight through to `deps` with no human action. Keep-publish **releases the workspace and
slot**, so anything a later column needs from git must already be on `origin/<facts.branch>`. A
card in `deps` waits until every card named in its `depends_on` list is `closed`; unknown,
ambiguous, cyclic or failed dependencies keep it waiting with the reason shown on the card — the
resolver's cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence.

| Column | Who | Model | What | After |
|---|---|---|---|---|
| `plan` | agent | `reasoning` | Wait in `ready` until dependency plans are published; then Cursor-grade Solution, Approach, mermaid Task graph, unticked Tasks | `shape`, `task-graph`, `named-tests`, `pr-title` gates |
| `release` | coordinator | — | Auto-approve: the plan passes straight to `deps` with no human action | — |
| `deps` | coordinator | — | Wait until every card named in `depends_on` is `closed`; no attempt, workspace or agent slot | `dependencies` gate |
| `branch` | command | — | Branch `card/<slug>-<idprefix>` from `origin/main`, push, `facts.branch` | `on-branch` gate |
| `build` | agent | `fast`, then one `reasoning` retry | Walk the Task graph; small conventional commits; do not push | `not-main`, `has-commits`, `fixup`, `clean-tree`, `gofmt`, `govet`, `generated`, `coverage`, `runner-test`, `ui-test`, `card-commits`, `facts-sha`, `push-branch`, `done` gates |
| `rebase` | command | — | Rebase and push the card branch onto `origin/main` before review starts (`rebase-before-review.sh`); abort a conflict and rework to `build` | no gates; rework `rebase → build` |
| `review` | agent | `fast` | Qualitative report; tick Quality honestly | `conflict-free`, `quality` gates; rework `review → build` |
| `pr` | command | — | `gh pr create` titled with the card's Conventional `pr_title`; `facts.pr` | `conflict-free`, `pr-open` gates; rework `pr → build` |
| `land` | coordinator | — | `publish: land` onto `main`; GitHub then marks the PR merged | rework `land → build` |

Do not merge a card's PR on GitHub: `land` does it, and a hand merge duplicates history.
The server's host needs `gh` signed in (`gh auth login`).

Agents **must not** run the gate suite. Gates after build are exhaustive. The only
non-deterministic quality step is the **review agent** (`llm` gates are not implemented).

## Cards

Cards live only in the harness store (`$SYSTEM_HOME/store`); there are no card files in this
tree. Create them in the web UI (`./scripts/start.sh`, **New card**) or with the CLI, then
submit. On the ideation board the template is `idea`; on the build board it is `story`.

```sh
./bin/harness card new --board ideation --template idea --from <file>.md
./bin/harness card new --board build --template story --from <file>.md   # honours the file's id
./bin/harness card submit <id>
```

The store is the only copy of the backlog, its plans, work logs and reviews: back up
`$SYSTEM_HOME/store` if you recreate the harness home.
