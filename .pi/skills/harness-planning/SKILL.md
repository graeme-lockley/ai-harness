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
| Approach | Staging, tests that lock it, rejected alternatives (one line each) |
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
and write `pr_title`: a Conventional Commits title ≤80 chars, type from `kind`
(`fix`/`refactor`/`feat`/`docs`/…), scope the main package. The `pr` column opens the PR with it.

## Not your job

Do not implement, commit, branch, push, land, tick Tasks, or tick Quality. Gates and later
columns own those.
