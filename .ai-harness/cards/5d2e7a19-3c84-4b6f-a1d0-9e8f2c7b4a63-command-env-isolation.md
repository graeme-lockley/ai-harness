---
id: 5d2e7a19-3c84-4b6f-a1d0-9e8f2c7b4a63
title: Command runs must not inherit the server's own harness env
board: build
priority: high
template: story
created_at: 2026-12-21T14:45:00Z
kind: defect
estimate: s
---

## Scope

`execute.runCommand` builds the child environment as `append(os.Environ(), env...)`. A run sets
`PROJECT_HOME`, `SYSTEM_HOME`, `HARNESS_CARD`, `HARNESS_FACTS`, `HARNESS_OUTPUT` and, only for a
column with card gates, `HARNESS_REQUIREMENTS`. If the **server** process itself was started
with any of those set (it runs inside a harness gate, a dev shell, a test), a column without card
gates passes the server's value to its child, and `harness card check` reads the wrong file.

Strip those names from the inherited environment before appending the run's own. This was found
on card `78f5bd1d`, whose build worked around it out of scope (dropped commit `8515135`); the
gates now scrub the env (`.ai-harness/gates/harness-env.sh`), so this card is the product fix only.
It bit again on card `44ef354d`: the build agent's shell carries `HARNESS_REQUIREMENTS`, so
`TestRun_Requirements` failed locally and cost the agent several steps to diagnose.

Out of scope: the gate scrub (already on main); agent runs' env (check whether the runner path
has the same leak and say so in Risks, but fix only command runs unless the plan shows it is one
helper).

## Context

- [`internal/execute/execute.go`](internal/execute/execute.go) `runCommand` (`cmd.Env = append(os.Environ(), env...)`).
- `TestRun_Requirements` in `internal/execute/execute_test.go` asserts a gate-less column does not
  see earlier requirements; it fails today when the test process has `HARNESS_REQUIREMENTS` set.
- `docs/technical-design.md` **Command runs** row promises only that `HARNESS_REQUIREMENTS` is
  removed between runs; it must state the full isolation.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A command child never sees an inherited `PROJECT_HOME`, `SYSTEM_HOME` or `HARNESS_*` the run did not set itself.
- `TestRun_Requirements` passes with `HARNESS_REQUIREMENTS` set in the test process.
- The **Command runs** row in Technical design names the isolation.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Stripping every `HARNESS_*` would also drop operator variables such as `HARNESS_ADDR` that a command might rely on; strip only the names a run sets.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
