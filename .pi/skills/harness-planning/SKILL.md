---
name: harness-planning
description: >-
  Fill an ai-harness story card to Cursor-plan quality: Solution, Approach,
  mermaid Task graph of commits, unticked Tasks, Acceptance, Risks. Use in the
  plan column. Do not implement.
---

# Planning a harness card

You are writing a plan another agent will execute without you. The human releases the card
only if they would paste this into Cursor as the plan.

## Sections

| Section | Must contain |
|---|---|
| Scope | One problem, explicit out of scope, `Builds on:` |
| Context | Paths, function names, the invariant or decision |
| Solution | Chosen design, files, seams, what is true after |
| Approach | Staging, tests that lock it, rejected alternatives (one line each), `Dependencies:` when the planner changes the author's list |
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
- More than eight nodes: ship a first slice; say so in Risks.

## Fields

Set `estimate` (`s`/`m`/`l`), keep `kind` (`defect`/`refactor`/`gap`/`improvement`) accurate,
write `pr_title`: a Conventional Commits title ≤80 chars, type from `kind`
(`fix`/`refactor`/`feat`/`docs`/…), scope the main package. The `pr` column opens the PR with it.

## Dependencies

Fill `depends_on` as a frontmatter list of **card ids or unique id prefixes only** —
never commit shas, branch names, PR numbers or issue numbers. A `Builds on:` line that names a commit
or branch stays in Scope's context and contributes nothing to `depends_on`. Include:

- every card named in Scope's `Builds on:`;
- any card whose files or spec sections this card must build on, even when Scope did not name it.

The author's list is an assumption: the planner **may add or drop** entries, and when it does it
must record one line in **Approach** of the form
`Dependencies: added X because …; dropped Y because …` so the human sees it at `release`.

Never name a card that is already `closed` (it is already in `main`). Leave `depends_on` empty
when there are none. The agent prompt appendix carries each dependency's id, title, position,
**Solution** and **Task graph**: read them before designing, so the plan builds on the declared
plan rather than a stale `main`.

## Not your job

Do not implement, commit, branch, push, land, tick Tasks, or tick Quality. Gates and later
columns own those. You do not need the build skills (`go-coverage`, `conventional-commits`,
`incremental-commits`) to plan: the Task graph rules above and the 100% coverage rule in
`AGENTS.md` are enough.
