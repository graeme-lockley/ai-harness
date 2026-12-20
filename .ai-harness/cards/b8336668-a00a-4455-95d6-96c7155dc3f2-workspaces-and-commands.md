---
id: b8336668-a00a-4455-95d6-96c7155dc3f2
title: Workspaces and command actions
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Coordinator loop with human columns.

The first `start` that binds a workspace. The server keeps a pool of full clones under
`workspaces/<project>/<ws>/`, freshens one on start (ADR-0003), materializes the card to
`.harness/card.md`, and runs `command` actions and gates with the **Environment** contract
(`$PROJECT_HOME`, `$SYSTEM_HOME`, `$HARNESS_CARD`, `$HARNESS_FACTS`, `$HARNESS_OUTPUT`).
Run records and logs go to `runs/<project>/<card>/`. The card is harvested back into the store
after the action, gates and publish.

Out of scope: agents/Pi, land, crash recovery.

## Tasks

- [x] Workspace pool: create, bind, release; pool sizing (Technical open topic)
- [x] Freshen git commands (Technical open topic)
- [x] Materialize and harvest the card file
- [x] Command action and command gate execution with timeouts; `$HARNESS_OUTPUT` summary and facts
- [x] Attempts and the `failed` flag when attempts are exhausted
- [x] Run records and log files; run logs reached from the card (`last_run.log`); `/health` per-slot links stay empty because command runs hold no agent slot
- [x] Tests use local bare repos and trivial shell commands

## Acceptance criteria

- A card in a command column runs in a freshened workspace and moves to `published` on exit 0
- A failing gate retries up to the attempt limit, then marks the card `failed`
- Facts written to `$HARNESS_OUTPUT` appear on the card
- The workspace returns to the pool when the allocation ends
- Freshen commands and pool sizing recorded in Technical design
- `./scripts/check-coverage.sh` passes at 100%
