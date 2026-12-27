# Project onboarding setup branch and registration

A reviewed onboarding proposal becomes a server-pushed setup branch on the remote that the
operator merges manually; the harness never writes `main` or merges on the operator's behalf.

**Status:** accepted

## Context

A repository without `.ai-harness/harness.yaml` on `main` cannot be registered as an
ai-harness project. An onboarding run can inspect it in a disposable setup workspace with an
embedded harness-owned skill and propose the missing `.ai-harness/` files, but a proposal in a
disposable local clone is not usable by the operator: they need a reviewable change on GitHub,
and the harness must not take over their default branch or require forge credentials.

The setup workspace and skill already keep the setup agent away from `repos/<project>/`, card
workspaces and the session workspace, forbid execution of repository code or copying secrets,
and vanish on failure, cancel, shutdown or a restart. The missing decision is how an approved
proposal reaches the remote and how the harness learns that the operator merged it.

## Decision

- The operator reviews the validated proposal in the setup wizard and explicitly approves
  publishing it. The server pushes only the reviewed `.ai-harness/` changes — no other worktree
  files, card content or `.harness/` — to a unique setup branch named
  `harness-setup-<session-id>` based on the latest `origin/main` after revalidating in a
  detached worktree. The commit uses the fixed message
  `chore: add ai-harness project setup`, stages only the proposed paths, and pushes without
  force. A repeated apply after success returns the stored branch, commit and compare URL
  without another git call, log or push.
- The server never merges the setup branch, never writes `main`, never force-pushes, never
  deletes a remote branch and never opens a pull request through the GitHub API. It returns a
  canonical `${repo}/compare/main...harness-setup-<session-id>?expand=1` link; the operator
  opens it and merges on GitHub. Cancelling or closing an applied session cleans only the local
  setup workspace and session, leaving the pushed branch on the remote.
- Merge detection loads the latest `origin/main` in a detached worktree with the running
  server's board and template loaders and requires at least one valid board. It does not test
  commit ancestry, so squash and rebase merges are accepted even though they rewrite the setup
  branch's SHAs. An absent harness is `not_merged`; an invalid or zero-board harness is
  `invalid_harness_config`; both keep the session `applied` for retry.
- Registration after the merge check goes through the existing `Registry.Register`, the single
  registration path used by project add. On success the harness removes the local setup and log
  directories and forgets the session; cleanup failure is logged but does not block forgetting
  the session.
- The controlled publishing operations are methods on `gitclient.Exec` consumed through a
  narrow `internal/onboarding` `PublishGit` interface. The broader `gitclient.Git` interface
  is not widened because registry and report fakes implement it. `repos/<project>/` stays a
  pull-only mirror and card `land` is unchanged.
- The wizard is a palette-only hand-off from the add-project dialog after a read-only
  `POST /projects/inspect`, with one pure token-guarded model in `ui/src/setupwizard.js` and
  the dialog, timer and board-selection wiring in `ui/src/main.js`. Registration merges the
  new project's selector entries and switches only through the existing `mayLeave()` guard.

## Considered options

- **Commit and fast-forward `main` directly** — rejected: a server-side write to the default
  branch bypasses operator review. The setup branch plus manual merge keeps approval with the
  operator.
- **Merge through the GitHub API** — rejected: it requires credentials and scopes the server
  does not own, would auto-merge the operator's change and is unnecessary when a compare link
  opens the pull request.
- **Use commit ancestry as the merge test** — rejected: squash and rebase merges rewrite SHAs,
  so an ancestry test fails valid merged trees. Load latest `main` with the board/template
  loaders and let `Registry.Register` be authoritative.
- **Auto-register from `POST /projects` when setup is needed** — rejected: registration stays
  one synchronous path; a long-running wizard would change the CLI contract and status
  mapping.
- **Use a fixed shared setup branch name** — rejected: a per-session
  `harness-setup-<session-id>` avoids races between setups and never overwrites another
  operator's branch; applied idempotency prevents duplicate pushes and no force reset is ever
  attempted.
- **Delete the pushed branch on cancel** — rejected: remote branch deletion is a destructive
  remote operation. Cancel cleans only the local setup workspace and session.
- **Add a header or empty-state setup button** — rejected: the add-project preflight remains
  the single entry, and the wizard is its hand-off when `main` exists but the harness is
  missing or invalid.
- **Put wizard state, polling and markup in `ui/src/main.js`** — rejected: `main.js` is
  coverage-exempt; transitions, copy, markup and stale-response guards belong in tested
  `ui/src/setupwizard.js`.

## Consequences

- Operators get a reviewable branch and pull request without granting the harness forge write
  or merge rights beyond the existing git push credential; a branch protection rule or push
  rejection fails safely without touching `main`.
- The setup session is in-memory and local; a restart discards unpublished proposals, while a
  successfully pushed setup branch remains on GitHub and can still be merged and registered
  later through a fresh setup or the normal add path.
- Git failures and logged errors are redacted; prompts, proposed file contents, notes, compare
  URLs and credentials are never logged.
