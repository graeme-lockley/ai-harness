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
