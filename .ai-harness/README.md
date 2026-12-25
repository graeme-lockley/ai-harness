# ai-harness — project definitions

This tree is the **definition clock** for dogfooding the harness against itself.

| Path | Role |
|---|---|
| `harness.yaml` | Project binding: `integration: branch`, board `build` |
| `boards/build.board.yaml` | Delivery path (plan → release → deps → branch → … → land) |
| `templates/story.md` | Card shape (kind, estimate, plan/build/review sections) |
| `prompts/` | Agent and human instructions per column |
| `gates/` | Deterministic command gates (and `create-branch.sh`) |

Pi skills live in [`.pi/skills/`](../.pi/skills/) (not here). Models `reasoning` and `fast`
must be mapped in `$SYSTEM_HOME/server.yaml` (this host: `litellm/reasoning`, `litellm/fast`).

The project session is the operator's interactive Pi in `workspaces/<project>/session/`,
and its prompt lives at `.ai-harness/prompts/session.md` with the longer how-to in
`.pi/skills/harness-session/`.

## Delivery path

Entry is `plan`. Keep-publish **releases the workspace and slot**, so anything a later
column needs from git must already be on `origin/<facts.branch>`. A card in `deps` waits
until every card named in its `depends_on` list is `closed`; unknown, ambiguous, cyclic or
failed dependencies keep it waiting with the reason shown on the card.

| Column | Who | Model | What | After |
|---|---|---|---|---|
| `plan` | agent | `reasoning` | Cursor-grade Solution, Approach, mermaid Task graph, unticked Tasks | `shape`, `task-graph`, `named-tests`, `pr-title` gates |
| `release` | **human** | — | Pass only if you would execute the plan as-is (`prompts/release.md`) | `harness answer --pass`; rework `release → plan` |
| `deps` | coordinator | — | Wait until every card named in `depends_on` is `closed`; no attempt, workspace or agent slot | `dependencies` gate |
| `branch` | command | — | Branch `card/<slug>-<idprefix>` from `origin/main`, push, `facts.branch` | `on-branch` gate |
| `build` | agent | `fast`, then one `reasoning` retry | Walk the Task graph; small conventional commits; do not push | `not-main`, `has-commits`, `fixup`, `clean-tree`, `gofmt`, `govet`, `generated`, `coverage`, `runner-test`, `ui-test`, `card-commits`, `facts-sha`, `push-branch`, `done` gates |
| `rebase` | command | — | Rebase and push the card branch onto `origin/main` before review starts (`rebase-before-review.sh`); abort a conflict and rework to `build` | no gates; rework `rebase → build` |
| `review` | agent | `reasoning` | Qualitative report; tick Quality honestly | `conflict-free`, `quality` gates; rework `review → build` |
| `pr` | command | — | `gh pr create` titled with the card's Conventional `pr_title`; `facts.pr` | `conflict-free`, `pr-open` gates |
| `land` | coordinator | — | `publish: land` onto `main`; GitHub then marks the PR merged | — |

Do not merge a card's PR on GitHub: `land` does it, and a hand merge duplicates history.
The server's host needs `gh` signed in (`gh auth login`).

Agents **must not** run the gate suite. Gates after build are exhaustive. The only
non-deterministic quality step is the **review agent** (`llm` gates are not implemented).

## Cards

Cards live only in the harness store (`$SYSTEM_HOME/store`); there are no card files in this
tree. Create them in the web UI (`./scripts/run-ui.sh`, **New card**) or with the CLI, then
submit to `plan`:

```sh
./bin/harness card new --board build --template story --from <file>.md   # honours the file's id
./bin/harness card submit <id>
```

The store is the only copy of the backlog, its plans, work logs and reviews: back up
`$SYSTEM_HOME/store` if you recreate the harness home.
