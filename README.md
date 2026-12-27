# ai-harness

ai-harness is a local control plane for project boards, cards, coordinator-driven work and
interactive Pi sessions. This file is the entry map for the checkout; detailed behaviour lives in
the linked documents.

## Build and run

```sh
./scripts/build.sh
./scripts/start.sh
```

- `./scripts/build.sh` builds every binary into `bin/`: `bin/harness` (CLI), `bin/harness-server`,
  `bin/harness-runner` (Pi runner) and `bin/harness-ui` (web UI). An optional first argument or
  `OUT` selects another output directory.
- `./scripts/start.sh` requires a prior build, forwards its arguments to `bin/harness-server` and
  supervises the server with `bin/harness-ui`. `HARNESS_ADDR` defaults to `127.0.0.1:8741` (the
  server address the UI dials; match `--listen` when overriding it) and `PORT` defaults to `8742`
  (the UI listen port).

## Entry paths

| Where | What it is for |
|---|---|
| `.ai-harness/` | Project configuration: `harness.yaml` binds the project's integration mode and served boards; `boards/` holds configurable board definitions; `templates/`, `prompts/` and `gates/` hold card templates, column prompts and deterministic commands. Boards are configurable—each project defines its own columns, actions, gates and layout; the harness hard-codes no board. See [project definitions](.ai-harness/README.md) and the [board reference](docs/board-reference.md). |
| `.pi/skills/` | The repo-only workspace skills (`harness-gates`, `harness-planning`, `harness-session` and `ideation`). The harness embeds six harness-generic shipped skills under `internal/skills` and reconciles them into `$SYSTEM_HOME/skills` on start. Board agents receive deployed `$SYSTEM_HOME/skills` directories ahead of workspace `.pi/skills` directories through explicit runner `--skill` arguments, both except `harness-session`, with workspace copies winning name clashes; session agents discover `harness-session` and the rest. See the [agent entry guide](docs/agents.md). |
| `docs/` | The design spine, API and runner wire contracts, guides and ADRs. Start at the [docs index](docs/README.md). |
| `docs/codebase-map.md` | A curated map of packages and modules, common recipes and traps for exploring the tree. |

## Entry documents

- [Agent entry guide](docs/agents.md) — the human operator, session agent and board-agent paths,
  runner flags, prompt ownership and the shipped-skill inventory.
- [Board definition reference](docs/board-reference.md) — the configurable `.ai-harness/` project
  config and board schema, defaults, validation and flow rules.
- [Docs index](docs/README.md) — the design spine, API package, runner protocol, UI/UX and all
  ADRs.
- [ADR 0013](docs/adr/0013-documentation-entry-paths-and-shipped-skills.md) — why these entry
  documents and the shipped-skill loading contract are arranged this way.
- [Project definitions](.ai-harness/README.md) — this repository's dogfooding boards, prompts,
  gates and session setup.
- [Codebase map](docs/codebase-map.md) — package and module ownership, recipes and traps.
