# ai-harness — project definitions (prototype)

This tree is the **definition clock** for dogfooding the harness against itself.

| Path | Role |
|---|---|
| `harness.yaml` | Project binding: boards and integration mode |
| `boards/*.board.yaml` | Board shape (columns, actions, gates, publish) |
| `templates/*.md` | Card content shapes |
| `cards/*.md` | **Seed / prototype backlog** — markdown cards checked into git |

## Important

Cards in `cards/` are a **prototype** of the backlog shape for humans and early
slices. In the real product, card content and board position live in the **harness
store** (board clock), not in the project repo. Do not treat git as the source of
truth for in-flight position, facts, flags, or allocations.

## Card order

Until cards can be loaded into the store, this list stands in for board position: work the
cards top to bottom, and do not start a card before the one above it is done. When seed cards
are loaded with `harness card new --submit`, load them in this order so they land in `intake`'s
`ready` in the same order. Each keeps the id in its frontmatter, so its `Card:` footers still
point at it. After that, the store holds the order and this list is retired.

| # | Card | Status |
|---|---|---|
| 1 | [Set up and service /health](cards/1a52ff8c-652c-4639-b261-56f32589282b-health.md) | done |
| 2 | [Store foundation and project registration](cards/8f4e09be-f294-48b6-a6e0-b9d4f22105b7-store-and-projects.md) | done |
| 3 | [Server logging standard](cards/d1578a7c-5d66-4db2-93d1-725d4c14e5eb-server-logging.md) | done |
| 4 | [Board snapshot and harness status](cards/dc30c7a4-e33d-47ee-9786-c10c7b34f991-board-snapshot.md) | done |
| 5 | [Card new and show](cards/74b3edb2-0c70-4ef6-9dfa-c14573065038-card-new-and-show.md) | done |
| 6 | [Coordinator loop with human columns](cards/a873af34-d7fb-44d1-9196-dc6ab1683824-coordinator-human-columns.md) | done |
| 7 | [Workspaces and command actions](cards/b8336668-a00a-4455-95d6-96c7155dc3f2-workspaces-and-commands.md) | done |
| 8 | [Card requirements gate](cards/e6a4f031-9909-4619-aebd-69d45fdda1b5-card-requirements-gate.md) | done |
| 9 | [Board stream over WebSocket](cards/5a3cab41-09c1-40b1-a3d7-ccb1d16990cb-board-stream.md) | done |
| 10 | [Pi runner and agent actions](cards/ed103471-ba55-4f78-afd0-b685d4a7076f-pi-runner.md) | done |
| 11 | [Action escalation ladder](cards/93ae2ead-fd69-41ac-93c6-fdc2009a0156-escalation-ladder.md) | done |
| 12 | [Agents and log follow](cards/0595c339-68ab-4a6b-9ff2-6d757fd54aac-agents-and-logs.md) | done |
| 13 | [Land onto main](cards/e89145ba-df73-4b10-b10b-acb26baf4603-land.md) | next |

New cards are added at the bottom unless deliberately reordered, matching how a card arriving in
a sub-column is appended.

## Working a card

- Commit straight to `main`.
- Tick the card's tasks as they land and update its status in the table above.
- Every commit for a card carries a `Card: <guid>` footer.
