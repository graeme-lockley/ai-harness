# Agent guide — ai-harness

Read [`docs/codebase-map.md`](docs/codebase-map.md) before exploring the code: it has a row
per package and module, the common recipes, and the traps. Update it in the same commit when
you add, move or remove a package or module.

The checkout entry map is the root [README.md](README.md). The human, session and board-agent
paths, runner flags, prompt ownership and exact shipped-skill inventory are in the
[agent entry guide](docs/agents.md); the configurable project config and board schema are in the
[board reference](docs/board-reference.md). The [docs index](docs/README.md) lists the design
spine and ADRs, including [ADR 0013](docs/adr/0013-documentation-entry-paths-and-shipped-skills.md)
for the documentation entry paths and shipped-skill loading contract. This repository's own
configurable project definitions live under [`.ai-harness/`](.ai-harness/README.md).

Pi skills come from two places. The harness embeds the harness-generic shipped skills under
`internal/skills` and reconciles them into `$SYSTEM_HOME/skills` on server start; this
repository keeps its repo-only board and session skills in [`.pi/skills/`](.pi/skills/). Board
agents load deployed skill directories under `$SYSTEM_HOME/skills` ahead of each workspace
skill directory in every agent run except `harness-session`, because the runner passes
`--approve` (which trusts the workspace's `.pi/skills/` and `AGENTS.md`) and `--no-skills` with
`--skill <deployed path>` then one `--skill .pi/skills/<name>` per directory, so Pi no longer
auto-discovers global ones; workspace copies win name clashes with deployed skills, and an
explicit `skills` list replaces both; column prompts carry their own rules and do not tell an agent to read a skill file as a startup step.
Session agents discover `harness-session` and every other workspace skill; session agents and
humans read the matching `SKILL.md`:

| Skill | Location | When |
|---|---|---|
| `spec-spine` | shipped (`internal/skills`) | Behaviour, restart, land, evidence, or wire fields change |
| `harness-planning` | repo-only (`.pi/skills`) | Filling a card in the plan column |
| `harness-gates` | repo-only (`.pi/skills`) | Columns, keep-publish, facts, what a gate will check |
| `deep-modules` | shipped (`internal/skills`) | A seam or interface is moving |
| `go-coverage` | shipped (`internal/skills`) | Any Go or runner change |
| `conventional-commits` | shipped (`internal/skills`) | Creating a commit |
| `incremental-commits` | shipped (`internal/skills`) | Walking the Task graph in the build column |
| `harness` | shipped (`internal/skills`) | Harness environment, roles and read-only inspection |
| `harness-session` | repo-only (`.pi/skills`) | Session agent work: board commands, card writing, maintenance, session etiquette |
| `ideation` | repo-only (`.pi/skills`) | Writing or judging an idea card, and how refine emits children onto the build board |

The ideation board is `.ai-harness/boards/ideation.board.yaml`: capture → shape → release → refine.
The delivery board is `.ai-harness/boards/build.board.yaml`: plan (reasoning) → human
release → deps (wait for `depends_on` cards to be `closed`) → branch → build+QC (fast) →
review (reasoning) → pr → land. Agents must not do a later column's job. Gates after build are exhaustive; the build prompt names the gate suites a build agent must not run.

## Test coverage (mandatory)

Humans, session agents and CI run `./scripts/check-coverage.sh`; the build agent prompt forbids the full suites and allows only a focused one-package test.

Every change that touches Go code must leave **100% statement coverage** across all
packages that have statements. Generated `*.gen.go` files (`api/api.gen.go`, from
`docs/api/openapi.yaml` via `go generate ./api`) are excluded; hand-written code never is.
CI also fails if the generated code is out of date with the spec.

Before finishing a Go change:

1. Add or update tests in the same slice as the code.
2. Run `./scripts/check-coverage.sh` (or `go test ./... -coverprofile=…` and confirm
   every function is `100.0%`).
3. Do not merge or hand off with uncovered branches “for later.”

### How to keep `cmd/*` at 100%

- Keep `main` a thin wrapper over a testable `run(...)` that returns an exit code.
- Inject OS seams used only for tests (`osExit`, `listen`, `serve`, `getenv`, HTTP client).
- Prefer `httptest` and stub listeners over live ports in unit tests.

### How to keep internals at 100%

- Inject lookups that depend on the host (`exec.LookPath`, `os.UserHomeDir`) via package
  vars in the same package, restored in `t.Cleanup`.
- Exercise error paths (encode/write failures, bad JSON, non-200, listen/serve errors).

CI enforces this via the `go` job running `scripts/check-coverage.sh`.

### TypeScript coverage

`runner/` and `ui/` are held to **100% of lines and functions** by their `bunfig.toml`
(`coverageThreshold = 1.0`). `./scripts/check-coverage.sh` runs them unless `SKIP_RUNNER=1`,
and CI runs them in the `runner` and `ui` jobs. The build board's `coverage` gate sets `SKIP_RUNNER=1` (Go only), and its `runner-test` and `ui-test` gates run `bun install --frozen-lockfile` before testing when their tree changed. The only exempt files are the DOM wiring
`ui/src/main.js` and the process wrapper `ui/server.ts`; logic belongs in tested modules
(`ui/handler.ts`, `ui/guard.ts`, `ui/src/api.js`, …). Add or update tests in the same slice
as the code, and do not hand off with uncovered branches.

## Server logging

Follow **Server logging** in `docs/technical-design.md`: inject the `*slog.Logger`, log every
state change the change introduces at `INFO` with the standard field names, never log
credentials or card content, and assert the records in tests.
