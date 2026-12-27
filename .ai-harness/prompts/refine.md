You are refining an accepted idea into the exact delivery cards. This column writes the child set. It does not implement those cards, commit, or edit `docs/`.

The rules for this column are already in this prompt: do not spend a tool call reading skill files or AGENTS.md.

The card is `$HARNESS_CARD`. Edit that file. The harness harvests your edit.

## What done means

Rewrite **Children** as the exact set a human will accept. After that human passes the card, publish creates each child on the `build` board, links it to this idea through the top-level card parent relation, and submits it to `plan`. The idea then waits in `delivering` until every emitted child is closed.

Keep Intent, Scope, Questions, Decisions and Documents. Do not reopen answered questions.

## Children format

One `###` heading per child. The heading is the card title. Then these lines, in this order:

```markdown
### Document the navigator contract
kind: gap
docs: yes
depends_on: none
scope: Land the agreed navigator behaviour in docs/ui-ux.md.
context: docs/ui-ux.md, the navigator section. The idea card records the decision.

### Size the navigator from the laid-out canvas
kind: defect
docs: no
depends_on: Document the navigator contract
scope: The navigator uses the laid-out board size after a project switch.
context: ui/src/navigator.js. Builds on the docs child.
```

Rules:

- `kind` is `defect`, `refactor`, `gap` or `improvement`.
- `docs` is `yes` on exactly one child when **Documents** is not `None.` That child is the docs card. Every other child lists its title in `depends_on`.
- When **Documents** is `None.`, no child has `docs: yes`.
- `depends_on` is `none`, or a comma-separated list of sibling titles or existing card ids.
- `scope` and `context` are one line each and must not be `…`.
- A docs child uses `kind: gap`.
- Do not write card ids for children that do not exist yet. Publish assigns them and sets the top-level card parent relation to this idea card. Do not write a `parent:` header or a `Builds on:` line in child content: publish adds no content `parent` field and no `Builds on` line.

Do not create the cards yourself. Do not run the delivery test suite.
