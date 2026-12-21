---
id: 89a8193c-ec4e-4c37-9ad5-20f763675465
title: Report a land timeout only when the push itself timed out
board: build
priority: normal
template: story
created_at: 2026-12-21T15:18:36Z
kind: defect
estimate: s
---

## Scope

Found by the review of card `44ef354d`. `execute.runLand` reports `timed out after <timeout>`
whenever `land` returns an error **and** the land's timeout context has expired
(`case err != nil && tctx.Err() != nil`). Since `44ef354d`, only the push (`e.git.Land`) runs on
`tctx`; the mirror pull and the ancestry check run on their own `MirrorPullTimeout` context from
the run context. So a mirror-pull or ancestry error that merely *arrives after* the land
deadline is summarised as a timeout instead of `pull repos/<project>: …`. The outcome (`stuck`)
is right and the real error is in `WARN land failed`, but the run summary — what the human reads
on the card — names the wrong cause.

Report the timeout only when the push step itself failed because `tctx` expired; every other
error keeps its own words.

Out of scope: the pull budget itself (`MirrorPullTimeout`), the registry's error recording, and
command-run timeouts.

## Context

- [`internal/execute/execute.go`](internal/execute/execute.go) `runLand` (the `tctx.Err()` case)
  and `land(ctx, tctx, …)`, which knows which step failed.
- `internal/execute/land_test.go`: `TestRun_LandTimedOut`, `TestRun_LandMirrorPullOutlivesLandTimeout`,
  `TestRun_LandMirrorPullFails`.
- `docs/technical-design.md` **Land** row states the `timed out after <timeout>` summary.

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- A push that exceeds the land timeout is summarised `timed out after <timeout>` (unchanged).
- A mirror pull that fails after the land deadline has passed is summarised
  `pull repos/<project>: …`, not as a timeout; likewise an ancestry-check error.
- Tests: a stub whose push succeeds, then whose `Refresh` fails after `job.Timeout` has expired,
  asserts the pull summary; the existing timeout test still passes.
- `./scripts/check-coverage.sh` passes at 100%

## Risks

…
