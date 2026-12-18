---
id: 8f4e09be-f294-48b6-a6e0-b9d4f22105b7
title: Store foundation and project registration
board: build
priority: normal
template: story
created_at: 2026-12-18T04:42:00Z
---

## Scope

Builds on: Set up and service /health.

The server opens its single SQLite store at `$SYSTEM_HOME/store/harness.db` (WAL, goose
migrations, pure-Go driver `modernc.org/sqlite`) and registers projects from GitHub URLs given
to `harness server --repos`. A project's name is its GitHub `owner/repo` (`acme/tools` and
`other/tools` are different projects); its id is a UUID the server generates, used as the
foreign key for everything the project owns in the store. Each repo is cloned into
`repos/<owner>/<repo>/` on `main` (pull/read only). Board definitions stay in
the repo; this card only lists the board files it finds — parsing and validation belong to
"Board snapshot and harness status". `harness project add <github-url>` does the same at
runtime.

Out of scope: cards, coordinator loop, workspaces, `project remove`, board validation.

## Tasks

- [ ] `$SYSTEM_HOME` resolution (default `~/.ai-harness`) and directory layout from Conceptual **Topology**
- [ ] Open `store/harness.db` with WAL and `busy_timeout`; goose embedded migrations applied on start
- [ ] Initial schema: `projects` (UUID id, unique `owner/repo` name, GitHub URL, position, state) and one global store `seq`, advanced by every store mutation
- [ ] `--repos` accepts `https://github.com/<owner>/<repo>` with or without `.git`, normalised; SSH-style URLs are refused; cloning uses the host's `git`/`gh` credentials
- [ ] `harness health` prints the health body and exits 1 when the server reports `unavailable`
- [ ] Project registry as the first domain resource; startup and `project add` both go through it, never straight to SQL
- [ ] `--repos` accepts GitHub URLs only; anything else is refused. It registers missing projects and sets serving order to the listed order; registered projects not listed keep their place after them
- [ ] Registering an `owner/repo` that already exists reuses that project (same UUID), whatever URL form was given
- [ ] Clone or pull each repo into `repos/<owner>/<repo>/` tracking `main`; refuse a repo with no `main` or no `.ai-harness/harness.yaml`
- [ ] List `.ai-harness/boards/*.board.yaml` file names per project
- [ ] `harness project add <github-url>` with its sync path in `openapi.yaml`
- [ ] `/health` adds the store state and each project (id, name, URL, boards found). If the store cannot open, `/health` returns HTTP 503 with `status: unavailable` and the reason; update the `Health` schema to match
- [ ] Clean shutdown: stop serving, close the store; `run` gains a stop hook tests can trigger
- [ ] Injectable seams for opening the database and running git, so migration and git failures are covered without the network. Tests point the git seam at local bare repos; the operator-facing `--repos` stays GitHub-only

## Acceptance criteria

- Starting the server with `--repos https://github.com/<owner>/<repo>` on a repo that has `.ai-harness/` registers `<owner>/<repo>` with a new UUID and clones it into `repos/<owner>/<repo>/`
- `acme/tools` and `other/tools` register as two separate projects
- Restarting reuses the same UUID and store; migrations are idempotent
- A non-GitHub URL or a repo without `.ai-harness/harness.yaml` is refused with a structured error
- `/health` lists registered projects and reports `unavailable` with HTTP 503 when the store cannot open
- Startup and `project add` register projects only through the project registry resource
- `./scripts/check-coverage.sh` passes at 100%
