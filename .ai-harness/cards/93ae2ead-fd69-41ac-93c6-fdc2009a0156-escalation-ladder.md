---
id: 93ae2ead-fd69-41ac-93c6-fdc2009a0156
title: Action escalation ladder
board: build
priority: high
template: story
created_at: 2026-12-20T16:36:00Z
---

## Scope

Builds on: Pi runner and agent actions.

An agent action's `escalation` ladder is climbed, per Conceptual "Failure and escalation":
attempts 1–3 on the first rung's model, 4–5 on the next, and so on, then the card is marked
`failed`. Today only the first rung runs and its `attempts` is the column's limit; later rungs
are validated and ignored. Each attempt resolves its rung's model through `server.yaml`, so a
board can retry a design column on `cheap`, then `strong`, then `reasoning`. Retries keep the
same workspace, branch and agent slot, and carry the previous attempt's evidence as now.

Out of scope: `llm` gates (their own model choice), changing models mid-run, and per-rung
budgets.

## Tasks

- [x] A column's attempt limit is the sum of its rungs' attempts (a rung's 0 meaning 1)
- [x] Each agent run uses the model of the rung its attempt number falls in
- [x] A rung whose model `server.yaml` does not define makes that attempt stuck, not the column invalid
- [x] `WARN board model undefined` when a loaded board names a model `server.yaml` does not define
- [x] A card whose next attempt falls beyond a shortened ladder is failed at dispatch, with no run
- [x] The run's model (`runs.model`, `agent started`) and the card's view show the rung in use
  (`last_run.model`, `harness card show`)
- [x] Technical design: Steps and attempts, Agent runs
- [x] Tests, including an end-to-end climb from one rung to the next with the fake runner

## Acceptance criteria

- With `[{model: cheap, attempts: 2}, {model: strong, attempts: 1}]`, attempts 1–2 run on
  `cheap`'s Pi model and attempt 3 on `strong`'s, and a third failure marks the card `failed`
- A ladder of one rung behaves exactly as it does today
- `./scripts/check-coverage.sh` passes at 100%
