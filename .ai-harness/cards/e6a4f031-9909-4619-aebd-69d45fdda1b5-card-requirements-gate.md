---
id: e6a4f031-9909-4619-aebd-69d45fdda1b5
title: Card requirements gate
board: build
priority: normal
template: story
created_at: 2026-12-20T07:30:00Z
---

## Scope

Builds on: Workspaces and command actions.

Add the native `card` gate (Conceptual **Card**, **Templates**, **Working with requirements**).
A column's `card` gate lists the fields, sections and checklists the card must satisfy before it
can leave `doing`; the coordinator checks them against the card and its template with no process
and no model. A failing gate reports every unmet requirement, and that list is fed into the
retry. The requirements are written to `$HARNESS_REQUIREMENTS`, and `harness card check` runs the
same check locally inside a workspace.

Out of scope: appending requirements to agent prompts (Pi runner card), `llm` gates.

## Tasks

- [ ] Board model: `type: card` gate with `require: { fields, sections, checklists }`
- [ ] One checker shared by the coordinator and the CLI
- [ ] Gate execution in the coordinator; unmet requirements as gate output for the retry
- [ ] `$HARNESS_REQUIREMENTS` written into the workspace for columns with a `card` gate
- [ ] `harness card check [--file <path>]` (local; no server)
- [ ] Give this repo's `build` board a `card` gate on `implement` and `verify`

## Acceptance criteria

- A card missing a required field or section cannot leave `doing`, and the retry input lists
  exactly what is missing
- `harness card check` in a workspace reports the same result as the gate
- A required name the card's template does not declare fails the gate and says so
- `./scripts/check-coverage.sh` passes at 100%
