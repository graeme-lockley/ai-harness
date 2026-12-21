# ai-harness — project definitions

This tree is the **definition clock** for dogfooding the harness against itself.

| Path | Role |
|---|---|
| `harness.yaml` | Project binding: `integration: branch`, board `build` |
| `boards/build.board.yaml` | Delivery path (plan → land) |
| `templates/story.md` | Card shape (kind, estimate, plan/build/review sections) |
| `prompts/` | Agent and human instructions per column |
| `gates/` | Deterministic command gates (and `create-branch.sh`) |
| `cards/*.md` | Seed backlog; **store drafts are the board clock** |

Pi skills live in [`.pi/skills/`](../.pi/skills/) (not here). Models `reasoning` and `fast`
must be mapped in `$SYSTEM_HOME/server.yaml` (this host: `litellm/reasoning`, `litellm/fast`).

## Delivery path

Entry is `plan`. Keep-publish **releases the workspace and slot**, so anything a later
column needs from git must already be on `origin/<facts.branch>`.

| Column | Who | Model | What | After |
|---|---|---|---|---|
| `plan` | agent | `reasoning` | Cursor-grade Solution, Approach, mermaid Task graph, unticked Tasks | card shape gate |
| `release` | **human** | — | Pass only if you would execute the plan as-is (`prompts/release.md`) | `harness answer --pass` |
| `branch` | command | — | Branch `card/<slug>-<idprefix>` from `origin/main`, push, `facts.branch` | on-branch gate |
| `build` | agent | `fast`, then one `reasoning` retry | Walk the Task graph; small conventional commits; do not push | format, vet, generated, coverage, race, runner tests, commit footers, `facts.sha`, push, Tasks ticked |
| `review` | agent | `reasoning` | Qualitative report; tick Quality honestly | Review section + Quality checklist |
| `pr` | command | — | `gh pr create` titled with the card's Conventional `pr_title`; `facts.pr` | PR open, head is HEAD, title Conventional |
| `land` | coordinator | — | `publish: land` onto `main`; GitHub then marks the PR merged | — |

Do not merge a card's PR on GitHub: `land` does it, and a hand merge duplicates history.
The server's host needs `gh` signed in (`gh auth login`).

Agents **must not** run the gate suite. Gates after build are exhaustive. The only
non-deterministic quality step is the **review agent** (`llm` gates are not implemented).

Load seeds into **draft** (do not `--submit` until this delivery board is on the clone the
server uses — today that is `origin/main`, which still has the old four-column board):

```sh
HARNESS_LOAD_ADDR=127.0.0.1:8741 ./.ai-harness/scripts/load-drafts.sh
# or:
./bin/harness card new --board build --template story --from .ai-harness/cards/<file>.md
```

`--from` honours the file's `id`. Submit later with `harness card submit <id>` (entry is
`plan` once this tree is on `main`).

## Seed cards (review findings)

Work these in roughly this order once released. Later cards assume earlier land fixes.

### Defects

| Card | Title |
|---|---|
| [78f5bd1d](cards/78f5bd1d-c954-45d1-aea5-cd0fb83f20fa-land-git-safety.md) | Stop land from force-pushing main |
| [44ef354d](cards/44ef354d-3c10-469d-a18f-1e5841402cc6-land-pull-lock.md) | Land pull must not stall the server |
| [c9b08650](cards/c9b08650-a29c-4b1e-b0ab-81a0ce06bb36-restart-publish.md) | Restart of a failed publish must not dead-end |

### Spine / gaps

| Card | Title |
|---|---|
| [afca27dd](cards/afca27dd-34af-4a02-92ff-edaea95cc43a-align-land-spine.md) | Align land restart and on-main evidence with the spec spine |
| [7a5bb174](cards/7a5bb174-5f07-4cad-b21c-413eb1dc342c-pull-before-pass.md) | Pull origin/main before every dispatch pass |
| [96153261](cards/96153261-9e58-4b7a-8ffc-a23aa8cb8a4d-strand-missing-column.md) | Strand cards whose board column disappeared |
| [43da7e2c](cards/43da7e2c-588e-4bfe-98a8-84cd2400eb21-rematerialize-edit.md) | Rematerialize the workspace when a running card is edited |
| [2bd06d97](cards/2bd06d97-423e-44e2-8988-5ac92b048965-wake-all-capacity.md) | Wake every waiting project when an agent slot frees |
| [3859ac85](cards/3859ac85-915e-4863-9b2a-80d90c3ac7cb-stale-docs-cli.md) | Bring CLI help, API README, and harness-server docs in line |
| [a1c3e8f0](cards/a1c3e8f0-2b7d-4c91-9e44-6f0d1a2b3c4d-event-kinds.md) | Align card_events kinds with Architecture's frozen minimum |

### Refactor / improvements

| Card | Title |
|---|---|
| [741a5e09](cards/741a5e09-d78d-43e3-bf49-982a3574ea59-publish-step-seam.md) | One publish step and one land kind |
| [3395102f](cards/3395102f-1355-45d7-8c8d-7ca7130b75a6-interrupt-land-tests.md) | Interrupt-window tests for land |
| [cd12b57b](cards/cd12b57b-08ed-4c13-9db2-d29162bda64b-land-operator-ux.md) | Land operator UX — dirty tree, git identity, down-migration |

Shipped prototype cards (health through land) stay in `cards/` for history; they are **done**.

## Cards still in this tree vs the store

Files in `cards/` are a **seed**. In-flight position, facts, and allocations live in the
harness store. Do not treat git as the source of truth for a running board.
