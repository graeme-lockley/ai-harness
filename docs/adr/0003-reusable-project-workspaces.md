# Reusable project workspaces

Workspaces are **full clones of a project**, reused across cards. Disk is managed by reuse, not
by keeping one clone per card forever. When a card is started, the coordinator **freshens** the
assigned workspace before work begins.

**Status:** accepted

## Context

An earlier sketch kept one full clone per card for the life of the card (and after `closed`),
with purge as the main disk valve. That grows without bound as cards accumulate. A workspace is
really “a working copy of the project,” not a permanent per-card vault.

## Decision

- Per project, the server keeps a **pool** of full-clone workspaces (not worktrees).
- An allocation **binds** a card to one workspace for the hold (`ready → doing` until
  `published`, or until `restart` clears a failed hold).
- On **start** (when the card is picked up for that column), the coordinator **freshens** that
  workspace:
  1. Discard all uncommitted changes.
  2. Remove the previous materialized card and that workspace’s run logs for the prior binding.
  3. Check out the branch the card needs and pull.
  4. Materialize the current card from the store.
- When the allocation ends, the workspace returns to the pool for another card.
- Product commits that were pushed remain on the remote; local uncommitted work from a previous
  binding is not preserved across freshen.

Exact pool sizing and directory naming are Technical design. Operator purge may still shrink the
pool; it is not the primary disk strategy.

## Considered options

- **One clone per card, forever** — simple binding; unbounded disk. Rejected for A3.
- **Reusable project workspaces + freshen on start** — chosen. Bounds disk; requires destructive
  freshen so bindings do not leak WIP.

## Consequences

- Conceptual invariant 19 and Architecture housekeeping follow this binding.
- Freshen is destructive to local uncommitted state by design; agents must commit/push what must
  survive.
- `land` and agent git still run in the bound workspace (ADR-0002 unchanged).
- A project's **session workspace** is not in this pool ([ADR-0009](0009-project-sessions.md));
  card start must not freshen it.
