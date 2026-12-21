---
id: 78f5bd1d-c954-45d1-aea5-cd0fb83f20fa
title: Stop land from force-pushing main
board: build
priority: high
template: story
created_at: 2026-12-21T09:30:00Z
kind: defect
estimate: m
---

## Scope

Builds on: Land onto main (`e89145ba-df73-4b10-b10b-acb26baf4603`).

`gitclient.Exec.Land` builds `git push origin <facts.branch>:main`. Git treats a leading `+` on a refspec as **force**. A valid branch name such as `+x` can overwrite `main` with unrelated history. The same unvalidated name is passed to `rebase` and `rev-parse` (a leading `-` is an option; a tag can win over a branch).

Also in this card, because they are the same function:

- `git check-ref-format --branch` (or equivalent) before using the name; put `--` on commands that accept options so a leading `-` cannot become a flag.
- Push `refs/heads/<branch>:refs/heads/main` with no leading `+` and no `--force` (git push has no `--ff-only`; without force it already refuses a non-fast-forward). `--force-with-lease` is the wrong tool for `main`.
- Retry a push only when main moved (non-fast-forward), not on auth or protected-branch rejection.
- `status --porcelain` is trimmed as one blob, so the first line loses its leading space.
- A land whose rebase is killed by timeout or shutdown can leave `rebase-merge` in place; `conflict()` then aborts on a cancelled context and every later land fails as “uncommitted changes.”
- After a successful rebase, push the card branch to `origin/<facts.branch>` so a later freshen does not rewind the workspace to the pre-rebase tip.

Out of scope: registry lock during `Refresh` (next card); facts.sha / empty-branch already-landed (spine card); restart-in-done policy.

## Context

- [`internal/gitclient/gitclient.go`](internal/gitclient/gitclient.go) `Land` (~line 127): `push origin branch+":main"`.
- `conflict()` (~line 140): `rebase --abort` on the land's `ctx`.
- Architecture / Technical: land is fast-forward only. Tests in `gitclient_test.go` never use a `+` name or a cancelled rebase.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A branch named `+x` cannot force-update `main`; land fails as an invalid branch or pushes only `refs/heads/+x` without `+` force semantics.
- The main push is `git push origin refs/heads/<branch>:refs/heads/main` with no force of any kind, proven against a real bare remote.
- Auth / protected-branch failures are not retried three times; a lost race still is, up to 3.
- Porcelain in the dirty-workspace error keeps status XY columns on every line.
- `Land` aborts a leftover rebase at start, and abort during conflict uses a context that is not already cancelled.
- After a successful land, `origin/<facts.branch>` is at least the rebased tip (not the pre-rebase commit).
- Tests with a local bare remote cover `+` names, a cancelled rebase, a non-FF retry vs an auth-shaped failure, and the branch push after rebase.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

- Refusing `+` in branch names might reject a real branch; prefer a refspec that cannot force rather than banning the character if git allows a safe form.
- Hosts with `receive.denyNonFastForwards` already reject; `--ff-only` is defense in depth on the client.

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
