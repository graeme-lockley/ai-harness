---
name: harness-planning
description: >-
  Fill an ai-harness story card to Cursor-plan quality: Solution, Approach,
  mermaid Task graph of commits, unticked Tasks, Acceptance, Risks. Use in the
  plan column. Do not implement.
---

# Planning a harness card

You are writing a plan another agent will execute without you. The `release` column
auto-approves, so write it as if someone would paste this into Cursor as the plan.

## Sections

| Section | Must contain |
|---|---|
| Scope | One problem, explicit out of scope, `Builds on:` |
| Context | Paths, function names, the invariant or decision |
| Solution | Chosen design, files, seams, what is true after |
| Approach | Staging, the exact `Test…` / `test(…)` names that lock each Acceptance bullet (see Named tests), rejected alternatives (one line each), `Dependencies:` when the planner changes the author's list |
| Task graph | mermaid `flowchart TD`; nodes = commits; edges = dependencies. Replace the `…` skeleton. |
| Tasks | Same nodes as a checklist, **unticked**. A lone `- [ ] …` is empty to the gate. |
| Acceptance | Observable; 100% coverage if Go/runner changes |
| Risks | Restart, land, docs lies, force-push, lost workspace |

## Task graph rules

- **Quote every node label**: `A["type(scope): summary"]`. Commit subjects contain `(scope)`,
  and Mermaid reads `(` inside an unquoted `[...]` label as a node shape, so the diagram fails
  to render. Never put `"` inside a label. Only `["…"]` nodes are accepted.
- Each label is the exact text of its Tasks line (the `task-graph` gate compares them).

```mermaid
flowchart TD
    A["refactor(project): pull outside the registry lock"] --> B["fix(project): keep a land-time pull failure off the error state"]
    B --> C["docs(technical): describe the pull lock"]
```

- One node, one conventional commit, tree green after that commit.
- A node that says “implement X and update docs” is two nodes.
- More than eight nodes **fails** the `task-graph` gate; split the work instead of only noting it in Risks.

## Fields

Set `estimate` (`s`/`m`/`l`), keep `kind` (`defect`/`refactor`/`gap`/`improvement`) accurate,
write `pr_title`: a Conventional Commits title ≤80 chars, type from `kind`
(`fix`/`refactor`/`feat`/`docs`/…), scope the main package. The `pr` column opens the PR with it.
**`title`** (frontmatter field) is the card's board title, shown on the board and turned into the branch slug — keep the author's title or write a short non-empty imperative phrase from the Scope, and never blank it.

## Named tests

For every Acceptance bullet, name the exact `Test…` or `test(…)` that locks it, never "add tests" or a manual check.
Example: `TestPlanPromptCarriesItsSkillRules` or `test("resolves relative file links against the containing file directory")`.
The examples live in `internal/docsguard/docs_test.go` and `ui/test/mdlinks.test.ts`.

## Conditional rules

Spec spine applies only when the card moves behaviour, restart, land, evidence, or a wire field; deep-modules only when a seam is added or moved.

## Read cheaply

Never `echo` a `$HARNESS_*` variable, never `cat $HARNESS_CARD`, and never `cat` or `sed` a file over ~200 lines (`docs/*.md`, `docs/api/openapi.yaml`, `api/api.gen.go`); use `read` with offset/limit or `rg`.
The codebase map is one row, not the whole file: `rg` the owner row you need.

## Parent link

A card with a parent gets a one-line Parent pointer in its appendix: the parent's title, id, board, position and `harness card show <id> --json`. The planner may run only that read-only `harness card show <id> --json` to check the parent's Scope, Decisions, Solution and Children instead of copying them into the child. Dependency discovery still uses the appendix's `Dependencies` section and `## Other open cards`; the spine rule above still forbids running `harness status` or `harness card show` for that. Re-state the parent card id in `Builds on:` and `depends_on` as the existing rules require.

## Dependencies

If Solution touches a spine file (`docs/conceptual-design.md`, `docs/architecture.md`, `docs/technical-design.md`, `docs/ui-ux.md`, `docs/codebase-map.md`, `ui/src/main.js`), add `depends_on` on any open card from `## Other open cards` whose title claims it; do not run `harness status` or `harness card show`; a docs child keeps its author's empty `depends_on` and never depends on siblings of its own idea.

A docs child emitted by refine keeps the author's empty `depends_on`: the spine-file rule does not make it depend on siblings of its own idea, because those siblings depend on it.

Fill `depends_on` as a frontmatter list of **card ids or unique id prefixes only** —
never commit shas, branch names, PR numbers or issue numbers. A `Builds on:` line that names a commit
or branch stays in Scope's context and contributes nothing to `depends_on`. Include:

- every card named in Scope's `Builds on:`;
- any card whose files or spec sections this card must build on, even when Scope did not name it.

The author's list is an assumption: the planner **may add or drop** entries, and when it does it
must record one line in **Approach** of the form
`Dependencies: added X because …; dropped Y because …` so the record is on the card.

Never name a card that is already `closed` (it is already in `main`). Leave `depends_on` empty
when there are none. The agent prompt appendix carries each dependency's id, title, position,
**Solution** and **Task graph**: read them before designing, so the plan builds on the declared
plan rather than a stale `main`.

## Not your job

Do not implement, commit, branch, push, land, tick Tasks, or tick Quality. Gates and later
columns own those. You do not need the build skills (`go-coverage`, `conventional-commits`,
`incremental-commits`) to plan: the Task graph rules above and the 100% coverage rule in
`AGENTS.md` are enough.
Plan does not run the test suite: no `./scripts/check-coverage.sh`, `go test ./...`, `go test -race` or `bun test`.
