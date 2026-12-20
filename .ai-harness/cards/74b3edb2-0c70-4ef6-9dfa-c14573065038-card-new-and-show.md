---
id: 74b3edb2-0c70-4ef6-9dfa-c14573065038
title: Card new and show
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Board snapshot and harness status.

Create cards in the store and read them back (Conceptual **Card**, **Templates**, **Draft and
submit**). `harness card new --board <id> --template <name> [--from <file|->] [--submit]` stores
the card in the board's `draft` holding column. The id is the one in the file's frontmatter if
no card has it, otherwise a new GUID. Content is never refused; only an unserved project or
board, an id that already exists, and frontmatter that is not valid YAML are.
`harness card submit <card>` moves a draft to the bottom of the entry column's `ready`.
`harness card edit <card> [--from <file|->]` replaces a draft's content. `harness card show
<card>` returns the card file (header, fields, facts, body) and its position. Templates are
loaded from the project repo like boards. The first history events (card created, content
changed, submitted) are written. A seed card from `.ai-harness/cards/` can then be loaded into
the store with its existing id.

Out of scope: `card edit` for cards outside `draft` (park/interrupt rules), the `card` gate
(Card requirements gate), starting work.

## Tasks

- [x] Template model: load `templates/*.md` at registration and pull; fields, sections, guidance
- [x] Convert this repo's `templates/story.md` to the template format
- [x] Card file parsing: header from the command, fields and body as written, facts protected; invalid YAML refused with the parse message
- [x] Store schema: cards (header, fields, facts, body, board, position), history events
- [x] `card new` and `card submit` sync paths; supplied id honoured if unused, else GUID assigned; store writes guarded by `seq`
- [x] `card edit` sync path, draft only; refused for a card outside `draft`
- [x] One-card query path; resolve unique GUID prefixes across the server
- [x] `harness card new`, `submit`, `edit` and `show`
- [x] `harness status` and `GET /boards` show `draft` and card counts per sub-column
- [x] Load one seed card with its id via `harness card new --from`; a repeat is refused

## Acceptance criteria

- A new card appears in `draft`; after `card submit` it is in the entry column's `ready`
- A card with a missing section, undeclared field or unknown template is still created
- A draft can be edited until it is submitted; editing a submitted card is refused
- Reading a card by GUID prefix returns its content and position; an ambiguous prefix is refused
- Created, content-changed and submitted history events are recorded
- An unserved project or board, an existing id, and invalid frontmatter YAML are each refused
  with a structured error
- Loading a seed card keeps its id; loading it again is refused with `card_exists`
- `./scripts/check-coverage.sh` passes at 100%
