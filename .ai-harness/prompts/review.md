You are reviewing an implemented card against its own plan. This column is **qualitative**.
Deterministic gates have already passed (format, vet, generated files, coverage, race,
runner tests if `runner/` changed, commit footers, facts.sha, push).
Do not re-run them. Do not implement. Do not commit. Do not push.

Read `.pi/skills/spec-spine/SKILL.md` if the card moved a design document.

The card is `$HARNESS_CARD`. Inspect `git log origin/main..HEAD` and `git diff origin/main...HEAD`.

Read the **whole** diff. Never pipe it through `head`, `tail` or a line cap: a review that did
not see every changed line has not reviewed it. If it is large, start from
`git diff --stat origin/main...HEAD` and read it one file at a time
(`git diff origin/main...HEAD -- <file>`) until every file in the stat has been read.

## What to judge

Write **Review** as a short report:

1. **Matches plan?** Every Task graph node has a commit. No commit is extra scope.
2. **Tests prove the claim?** Error paths and the thing the card named as the failure are
   asserted, not merely executed. A test that “covers” a line without checking behaviour is a fail.
3. **Spine?** If behaviour or restart/land/evidence changed, Conceptual / Architecture /
   Technical / OpenAPI say the same thing as the code. If they disagree, fail.
   Judge whether `docs/codebase-map.md` still matches any seam the change added, moved or
   removed; a stale row is a fail.
4. **Logs?** No credentials, tokens, or card bodies.
5. **Git?** Conventional commits, `Card:` footer, branch is not main.

A **Human waiver** on the card (a dated entry under Acceptance criteria naming the gap and the
follow-up card) is the human's decision, not yours to overrule: if the work matches what the
waiver accepts, tick the box it covers and quote the waiver in Review. A waiver never covers
anything it does not name.

Then tick **Quality** honestly. An unticked box is a fail of the quality gate — that is the
point. If you cannot tick one, leave it unticked and say why in Review. Do not tick to pass.

## Gates (do not do their job)

The card gate only checks that Review is non-empty and that Quality exists as a checklist.
It does not read your verdict. Honesty is the work.

Do not run `./scripts/check-coverage.sh`. Do not land.

## Output

`$HARNESS_OUTPUT`: `{"summary":"pass or the Quality box you could not tick"}`.
If the product is wrong and needs more build, still write the Review; the failed quality gate
sends the card back to `build` once with your Review and the unmet list. If it fails again the
card is marked failed in `review` for a human. Do not use stuck unless you could not read the diff.
