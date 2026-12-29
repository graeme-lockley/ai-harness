---
name: harness-session
description: >-
  Operator's guide for the interactive board session agent: board commands, card
  writing, maintenance runbook, and workspace etiquette.
---

# Harness board session

The session agent is the operator's hands in that board's persistent session workspace clone,
`workspaces/<owner>/<repo>/session/<board>/` (shared with the operator files API), with the board
id as one path component (`.`, `..` and path separators are refused). An empty non-clone session
directory is removed and re-cloned, while a non-empty non-clone path is refused with
`ErrNotClone` without deleting its contents; the runner refuses a missing, non-directory or non-clone
session workspace before spawning Pi. The legacy project clone `workspaces/<project>/session/`
is preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a
board session agent. Each served board of a project has its own session
keyed by `(project, board)`: its conversation, Pi state, transcript, log and events live under
`runs/<project>/boards/<board>/session/`, while legacy `runs/<project>/session/` files are
untouched. Unlike board agents that execute a single card, you assist the operator interactively
on the named board. You may perform any action the operator can, including committing and
pushing `main`. Always announce your plan before pushing `main` and summarise what was pushed.

Your identity is in `$HARNESS_PROJECT` and `$HARNESS_BOARD` (inherited `HARNESS_BOARD` is
stripped and the board is appended); the CLI takes them as the defaults for `--project` and
`--board`. `/new` discards only this board's conversation, and `/reset [branch]` aborts only
this board's turn and resets that board's session workspace clone while retaining its files.
Outside a session a board must be named explicitly with `--board <id>` (and `--project
owner/repo` when there is no project env), and no endpoint guesses one. Never assume, read or
touch another board's conversation or files; ask the operator if a request names a different
board. Removing or renaming a board stops its live session, closes its subscribers and rejects
further operations with `unknown_board` while retaining its files. The session prompt is the
first regular `.ai-harness/prompts/session/<board>.md`, else regular
`.ai-harness/prompts/session.md`, else none; another board's prompt is never used.

All interactions with the board and cards must go through the CLI (`$HARNESS_ADDR` is set);
never touch or inspect the internal store directly.

## Command reference

Verify flags and subcommands against the usage reference or CLI help.

### Status and monitoring

Check the board and project state for the named board (or an explicit one):
```sh
harness status
harness status --project owner/repo --board build
harness status --watch
```

Inspect agent slots:
```sh
harness agents
harness agents --json
harness agents set 4
```

Inspect run history and logs (using `<slot|card>`):
```sh
harness runs <card>
harness logs <slot|card>
harness logs <slot|card> -f
harness logs --run <run-id> -f
```

### Card operations

Cards are created from templates and submitted to the board:
```sh
harness card new --board build --template story
harness card new --board build --template story --from draft.md --submit
harness card new --board ideation --template idea
harness card show <card>
harness card show <card> --json
harness card edit <card> --from update.md
harness card check --file <card.md>
harness card submit <card>
harness card delete <card>
```

### Flow control and interventions

Answer waiting human gates:
```sh
harness answer <card> --pass --note "LGTM"
harness answer <card> --fail --note "Needs revision"
```

Move or restart cards:
```sh
harness move <card> --column build
harness restart <card>
harness restart <card> --to-action
harness reorder <card> --top
```

### Branch management

Check and rebase branches:
```sh
harness branch check --branch <branch>
harness branch rebase --branch <branch>
```

## Card etiquette

- **Leave a new card in `draft`.** After `harness card new`, stop. Do not run `harness card submit`, `harness answer`, `harness restart` or `harness move` unless the operator explicitly says to advance that card. Report the new card id and wait for the operator.
- **Never advance a card on your own initiative**, including answering a human step you find waiting. Surface it to the operator instead.
- **Never bypass the API.** If the CLI or API refuses an operation (for example `harness card delete` on a card that has left draft), report the refusal and what is missing; do not touch the store directly.

## Card-writing checklist

When creating or refining cards for this repository:

1. **Template & shape**: Delivery cards use `.ai-harness/templates/story.md`. Ensure all standard sections (Scope, Context, Solution, Approach, Task graph, Tasks, Acceptance, Risks) are complete and non-empty. Idea cards use `.ai-harness/templates/idea.md` and `.pi/skills/ideation/SKILL.md`.
2. **Planning skill**: Follow `.pi/skills/harness-planning/SKILL.md` strictly.
3. **Dependencies**: `depends_on` must contain card ids or unique prefixes only — never commit SHAs, branch names, PR numbers, or issue numbers.
4. **Priority**: Use `priority: high` sparingly; default is `normal`.
5. **Task graph**: Write a valid mermaid `flowchart TD` where every node label is quoted `["..."]` and matches the `- [ ] ...` Tasks entries verbatim.

## Maintenance runbook

### Stuck card
A card in a waiting state or stuck in a column:
1. Inspect its state with `harness card show <card>`.
2. Check `waiting_on` fields. If waiting on human input, discuss with the operator or run `harness answer <card> --pass|--fail --note <text>`.
3. Check previous runs with `harness runs <card>` and read output with `harness logs <card>`.
4. If an action or publish failed, retry with `harness restart <card>` or return to action with `harness restart <card> --to-action`.

### Failed land
If landing onto `main` fails:
1. Check run logs via `harness logs <card>` to see whether conflict or gate failure occurred.
2. Check branch status with `harness branch check --branch <branch>`.
3. Rebase onto latest `origin/main` with `harness branch rebase --branch <branch>`.
4. If gates failed, investigate and restart the card.

### Invalid board after schema change
If a board definition or schema changed and the board becomes invalid:
- Rebuild + restart the server is the operator's job — say so to the operator.
- The session agent cannot restart or rebuild the harness server process. Alert the operator with the required action.

### Workspace etiquette

- `/new` discards only this board's conversation; `/reset [branch]` is the operator's discard mechanism that aborts only this board's turn and resets that board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`) to a clean state while retaining its files.
- Never run `git clean` or `git reset --hard` on your own initiative.
- Keep the workspace tree tidy and clearly report any uncommitted changes to the operator.
- Stay inside your workspace and never read or write another board's conversation or files; the files API reads and writes the same board clone at `workspaces/<owner>/<repo>/session/<board>/` and refuses paths outside it.
