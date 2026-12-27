# Structural card family and the delivering column

A card's emitted children are linked to their parent by a durable `cards.parent_id` self-reference,
and an idea waits in a declared `delivering` ideation column until every child is `closed`.

**Status:** accepted

## Context

An idea refined into build cards needs a durable relation between the idea and the children it
produced. Recording the child ids as `facts.emitted` on the parent was a dead end: facts are
free-form strings written by actions, they travel with the card but are not a queryable relation,
and the children have no pointer back to their parent. Closing the parent at emit time also lost
the family: once the idea was `closed` it could no longer show whether its children had been
delivered, and an emitted child that failed or was stranded left no visible parent waiting on it.

The ideation board's flow ends at `refine`, which emits the accepted children onto the build
board's plan column. A holding column is reserved for `draft`, `closed` and `stranded`; the idea
board needs a normal flow column after `refine` that holds the idea while its children close,
not a fourth reserved holding column.

## Decision

- **`cards.parent_id` is the relation.** `cards` carries a nullable self-referencing `parent_id`
  foreign key (migration), set when a card is created as a child and cleared when a parent link
  is removed. Children are derived by query over `parent_id`; there is no `facts.emitted` key and
  no child-id list stored in facts or content.
- **Parent protection and derived children.** A card's parent is protected from ordinary content
  edits, and a parent's children are read from the store by parent id. A card with a parent keeps
  a read-only parent pointer; linking or clearing the parent goes through the dedicated parent
  operation rather than an edit.
- **`delivering` is a declared ideation column.** It sits after `refine` on the ideation board
  with unlimited WIP, keep publish and a `card` gate `children-closed` that waits until every
  child of the idea is `closed`. It is an ordinary declared column, so the three reserved holding
  columns (`draft`, `closed`, `stranded`) stay exactly as they are.
- **No close-on-emit.** Refine emits the children with their `parent_id` set, and the parent
  stays in the flow; it moves into `delivering` and the coordinator closes it only when the
  `children-closed` gate passes. There is no emit-time move of the parent to `closed`.
- **The family is visible and navigable.** The UI shows a clickable parent chip on the child, the
  idea's clickable child chips with their position, a Family block in the card panel, and switches
  board before opening a linked card tab. Every agent column's appendix carries a one-line Parent
  pointer, and the harness contract permits read-only `harness card show --json` while still
  forbidding mutating commands.
- **Wire and docs follow the store.** OpenAPI `CardRef` and `Card` gain the parent, the card gains
  derived child summaries, and a parent route sets or clears it. Conceptual, architecture,
  technical, UI/UX and the codebase map state the relation, its store owner, the `delivering`
  column and the read-only pointer.

## Considered options

- **Keep `facts.emitted` as the relation** — rejected: a free-form fact list cannot be queried
  from the child side, is overwritten by ordinary facts, and has no referential integrity.
- **Store children as a JSON list on the parent** — rejected: two sources of truth for one edge,
  no child-to-parent pointer, and deletes or moves would drift.
- **Reserve `delivering` as a fourth holding column** — rejected: it is a normal column with a
  card gate and WIP participation, and reserving it would change `internal/board`'s holding
  semantics for every project.
- **Close the parent when refine emits children** — rejected: the idea would leave `closed`
  before its children exist on the build board, hiding outstanding or failed delivery and making
  the family unreadable.
- **Let board agents call `harness card show` without restriction** — rejected: the harness
  contract still forbids mutating commands; only read-only `harness card show --json` is allowed
  so an agent can follow its parent pointer.

## Consequences

- The store owns the family: parent and child links survive restarts, board reloads and card
  moves, and `facts.emitted` is removed from the spec and the store contract.
- An idea stays in `delivering` until all of its children are `closed`; a failed, stranded or
  open child keeps the idea waiting, and the `children-closed` gate surfaces which children are
  still open.
- The UI and API expose `parent` and derived `children`; clients navigate between family members
  by card id, switching board first when the linked card lives on another board.
- Prompts gain a read-only Parent pointer and the read-only `card show` exception, while every
  mutating harness command remains forbidden to board agents.
- `docs/adr/0011-project-onboarding-setup-branch.md` already occupies 0011; this decision is
  recorded as 0012.
