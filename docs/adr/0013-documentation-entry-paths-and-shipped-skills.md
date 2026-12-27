# Documentation entry paths and shipped skills

The checkout has three layer-specific entry documents: a root `README.md` map, a guide to the
human, session and board-agent paths in `docs/agents.md`, and a structure-neutral reference for
configurable boards in `docs/board-reference.md`. The skill inventory is locked to the
workspace `.pi/skills` directories, the shipped `internal/skills` embedding and the runner's
explicit allowlist.

**Status:** accepted

## Context

A person or agent landing in the checkout had no root `README.md` to route the build, run,
configuration, skill and documentation entry paths. The design spine explains the domain and
realisation, but it does not give a single guide to who runs what or how the shipped skills load.
The board YAML format is owned by `internal/board` and every project configures its own boards,
so a reference that copied the shipped delivery or ideation board would misstate the schema.

The workspace skills are the directories under `.pi/skills`; the harness ships six
harness-generic skills embedded under `internal/skills` and reconciles them into
`$SYSTEM_HOME/skills` on server start (Technical design). Board runs pass `--approve` and
`--no-skills` with deployed `--skill $SYSTEM_HOME/skills/<name>` entries ahead of workspace
`--skill .pi/skills/<name>` entries, denying `harness-session` to board agents because it
teaches the operator's project-session role; workspace copies win name clashes with deployed
skills, and an explicit `skills` list replaces both. Session agents discover every workspace
skill, including `harness-session`. Column prompts are self-contained and do not tell an agent
to read a skill file as a startup step.

## Decision

- **Separate entry map, actor guide and board reference.** Root `README.md` is an entry map that
  links to the detailed documents rather than duplicating them. `docs/agents.md` covers the human
  operator, the session agent and the board agent, runner invocation, prompt ownership and the
  shipped-skill table. `docs/board-reference.md` documents the configurable board format from
  `internal/board`, with generic YAML examples and no assumed shipped board layout.
- **The skill inventory follows the workspace and the embedded shipped set.** `docs/agents.md`
  lists the workspace `.pi/skills` directories and the six harness-generic skills embedded under
  `internal/skills` (deployed to `$SYSTEM_HOME/skills`), and explains that board agents receive
  deployed `$SYSTEM_HOME/skills` directories ahead of workspace skills through explicit
  `--skill` arguments, both except `harness-session`, with workspace copies winning name clashes
  and explicit `skills` replacing both, while session agents discover `harness-session` and the
  rest. The runner passes `--approve` and `--no-skills` so Pi does not auto-discover global
  skills.
- **Boards are documented from the parser and flow layer.** `docs/board-reference.md` covers
  `.ai-harness/harness.yaml`, `.ai-harness/boards/<id>.board.yaml`, every parsed board, column,
  action, gate, publish, rework, escalation and requirement field, the defaults, validation
  failures and flow interpretation in `internal/board/board.go` and `internal/board/flow.go`.
  Projects configure their own boards; the schema is not hard-coded to the shipped build or
  ideation board.
- **The documentation spine and guides point at the entry documents.** `docs/README.md` indexes
  the new guides and this ADR. Conceptual, architecture and technical design name the entry
  documents, configurable-board ownership and the shipped-skill loading contract. `AGENTS.md`,
  `.ai-harness/README.md` and `docs/codebase-map.md` link the entry documents and keep the
  workspace-skill loading rule consistent.
- **Docsguard locks the result.** `internal/docsguard` tests assert the ADR, index rows, root
  entry map, agent guide inventory and runner rules, every fenced YAML example in the board
  reference parsed through `board.ParseConfig` and `board.ParseBoard`, full schema coverage and
  the guide links.

## Considered options

- **Put the board format in the technical design** — rejected: the design spine explains the
  model and realisation, while a board author needs a field-by-field reference with valid
  examples; keeping it separate avoids turning the spine into a schema manual.
- **Document the shipped build and ideation boards as the reference** — rejected: projects
  configure their own boards and columns, so shipped boards would teach a fixed layout and drift
  whenever the dogfooding boards change.
- **Let each guide list skills by hand without a guard** — rejected: adding or removing a
  `.pi/skills` directory would silently leave the guide stale.
- **Repeat the entry links only in `AGENTS.md`** — rejected: humans, session agents and board
  agents enter through different paths, and a root map plus an actor guide keeps each path clear.

## Consequences

- A newcomer starts at root `README.md`, reads `docs/agents.md` for the actor and skill paths,
  and reads `docs/board-reference.md` before writing or changing a project's boards.
- Adding or removing a workspace or shipped skill requires updating `docs/agents.md` and the
  docsguard inventory test in the same change.
- Changing `internal/board`'s parsed fields, defaults, validation or flow rules requires updating
  `docs/board-reference.md` and its schema guard.
- The design spine and repository guides stay consistent with the entry documents, with
  docsguard pins updated beside any wording they lock.
