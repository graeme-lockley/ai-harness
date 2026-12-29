---
name: harness
description: >-
  Work inside a harness-managed project: definitions, environment, roles,
  read-only inspection and deployed skills. Use when starting a card or session.
---

# Harness

A harness-managed project keeps its configurable definitions under `.ai-harness/`: `harness.yaml`,
boards, templates, prompts and gates. Those files are project configuration, not hard-coded
harness behaviour.

## Environment

Every delegated process starts in the clone it is changing and can rely on:

- `$PROJECT_HOME` — root of the current clone: the card workspace, or that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`) for a session agent.
- `$SYSTEM_HOME` — harness root (for example `~/.ai-harness`). It is exported on purpose; never invent it.
- `$HARNESS_CARD` — path to the materialized card file; the prompt already carries the card.
- `$HARNESS_FACTS` — the card's facts as JSON.
- `$HARNESS_REQUIREMENTS` — path to the column's card-gate requirements and template guidance, when present.
- `$HARNESS_OUTPUT` — path where the run writes structured JSON such as `{ "summary", "facts" }`.

A session agent also inherits the operator's API address (`$HARNESS_ADDR`), its project default
(`$HARNESS_PROJECT`) and the CLI directory on `$PATH`. Card-run variables are absent on a session.

## Roles

- A **human operator** configures projects, boards, models and agents, and reviews results.
- A **session agent** works interactively in that board's session workspace clone
  (`workspaces/<owner>/<repo>/session/<board>/`, shared with the operator files API) and uses the
  same loopback client API as the operator. It may change that workspace and, when asked, commit or
  push. An empty non-clone session directory is removed and re-cloned, a non-empty non-clone path is
  refused with `ErrNotClone` without deleting its contents, and the runner refuses a missing,
  non-directory or non-clone session workspace before spawning Pi. The legacy project clone
  `workspaces/<project>/session/` is preserved untouched and never used by a board session agent.
- A **board agent** executes one card in one column in a card workspace. It never sees the board
  store or another card, and never gets board-mutation credentials.

Board agents follow their column prompt. Do not run mutating `harness` CLI commands or open the
store: the only allowed CLI use is read-only inspection such as `harness card show <id> --json`
when the prompt or card points at a parent or dependency. Do not copy parent context into the
card or commits.

## Skills

The server embeds the harness-generic skills and reconciles them into `$SYSTEM_HOME/skills` on
start, keeping a `manifest.json` of managed files. A project may also keep repo-only skills in
`.pi/skills`. A skill file existing on disk does not mean it was loaded into the current run:
load the skill directory the column prompt names, and do not assume a global or repo-only skill is
available unless the prompt or explicit skill list includes it.

## Output

Write the structured result the column prompt asks for to `$HARNESS_OUTPUT`; do not invent extra
facts and never log credentials or card content.
