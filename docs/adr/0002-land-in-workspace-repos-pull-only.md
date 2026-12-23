# Land in the card workspace; `repos/` is pull-only

Coordinator **`land`** (and all other product git work) runs in the **card workspace**
clone. The server’s `repos/<project>/` clone stays on `main`, is **never written** by the
harness, and is updated only by **fetch/pull** so definitions and on-`main` evidence stay
current.

**Status:** accepted

## Context

The server keeps one clone per project under `repos/<project>/` for board definitions, and a
pool of reusable full-clone workspaces under `workspaces/<owner>/<repo>/ws<n>`
([ADR-0003](0003-reusable-project-workspaces.md)) for agent work. An earlier sketch treated
`repos/<project>/` as both the definition surface and the place where `land` merged onto
`main`. That puts a read-every-pass checkout and a mutating integrate on the same working
tree.

## Decision

| Clone | Role |
|---|---|
| `repos/<project>/` | Definitions + mirror of remote `main`. Harness **fetch/pull** and **read** only. No merge, commit, push, or branch checkout. |
| `workspaces/<owner>/<repo>/ws<n>` (pooled, [ADR-0003](0003-reusable-project-workspaces.md)) | All product git actions for the card bound to that workspace: agent work, push, PR prep, and coordinator **`land`**. |

After product reaches remote `main` (via `land`, an agent push, or a merged PR), the
coordinator pulls `repos/<project>/` and confirms on-`main` evidence there.

## Considered options

- **Land on `repos/<project>/`** — one place that already tracks `main`. Rejected: concurrent
  with definition reads; not how people work (they integrate in their own clone).
- **Land in a throwaway third clone** — isolates git mutation. Rejected for now: extra disk and
  no benefit over the card workspace, which is already a full clone of the same remote.
- **Land in the card workspace** — chosen. Matches “agents collide like people”; definition
  clone stays a stable read mirror.

## Consequences

- Architecture and Conceptual state this binding; exact `git` steps stay Technical design.
- Definition reads and `land` never share a working tree.
- `repos/<project>/` can lag the remote until the next pull; completion still requires evidence
  confirmed after refresh.
