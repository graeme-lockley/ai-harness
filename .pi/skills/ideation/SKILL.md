---
name: ideation
description: >-
  How an idea card moves on the ideation board, and how its children are emitted
  onto the build board. Use when writing or judging an idea. Do not add a skill
  per column.
---

# Ideation

One skill covers the ideation board. Column prompts are the contract for board agents. This file is the session and human reference.

## Columns

`draft` → `capture` → `shape` → `release` → `refine` → `closed`.

`capture` and `release` are human. `shape` answers the questions. `refine` writes the exact child set, a human accepts it, and publish creates those children on the `build` board at `plan`.

## Card

Template: `.ai-harness/templates/idea.md`.

- `capture` requires `kind: idea` and non-empty Intent, Scope and Questions. Questions may be unanswered.
- `shape` writes an `Answer:` on every question, ticks the box, and fills Decisions, Documents and Children. The questions gate checks that each answer is present. It does not judge sufficiency.
- `release` judges the shaped idea and does not reopen sufficiency.
- `refine` rewrites Children in the format `.ai-harness/prompts/refine.md` describes. When Documents is not `None.`, one child has `docs: yes` and the other children depend on it.

Chat stays the ideation conversation. The idea card is the record. Session agents do not commit docs as the ordinary path; a docs child lands them.

## Emit

The server has no emit publish yet. `refine` publish runs `.ai-harness/gates/emit-children.sh`, which creates each child through the card API, sets `parent`, submits the child to `build` `plan`, and records `facts.emitted`. A retry reuses a child that already has this parent and title.

## Skills stay few

Do not add a skill directory per column. Board agents load every `.pi/skills/<name>` except `harness-session`, so a new directory is loaded on delivery runs too.
