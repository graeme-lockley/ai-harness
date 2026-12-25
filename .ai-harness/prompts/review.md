You are reviewing an implemented card against its own plan. This column is **qualitative**.
Deterministic gates have already passed (format, vet, generated files, coverage under the race
detector, runner tests if `runner/` changed, commit footers, facts.sha, push).
Do not re-run them. Do not implement. Do not commit. Do not push.

The rules from this column's skills are already in this prompt: do not spend a tool call reading skill files or AGENTS.md.

The card is `$HARNESS_CARD`. Inspect the branch's commits and every changed line of its diff.
If `.harness/commits.txt` exists it lists the commits; read it instead of running `git log`.
If `.harness/diff.patch` exists it holds the diff against `origin/main`; read it in chunks or
one file section at a time. Never `cat` the whole patch into one tool result. If `.harness/diff.patch` is absent, run
`git diff --stat origin/main...HEAD`, then
`git diff origin/main...HEAD -- <file>` for every file in the stat until every changed line
has been read. A review that did not see every changed line has not reviewed it.

## Spec spine

Authority, in order:

1. `docs/conceptual-design.md` — invariants and operations. If an invariant must move, it moves here first.
2. `docs/architecture.md` — deployment, ownership, sync vs async. Must not contradict Conceptual.
3. `docs/api/openapi.yaml` and `docs/api/asyncapi.yaml` — the wire. If the wire must change, the package changes first.
4. `docs/technical-design.md` — how the server realises the above. Must not invent commands or fields that contradict 1–3.
5. `docs/adr/` — hard-to-reverse choices. Design prose states the binding, not the debate.

`docs/README.md` is the rule that the later document must not fork a second list.

When you change behaviour:

- If restart, land, publish-failure, or on-`main` evidence changes, update Conceptual **and** Architecture in the same slice as the code, or the code is lying.
- If an HTTP path or schema changes, edit `docs/api/openapi.yaml` and run `go generate ./api`. Never hand-edit `api/api.gen.go`.
- Technical design rows that are settled must match the code; open-decision tables must not still list a settled topic.
- `internal/docsguard` pins some doc sentences word for word. Before rewording a doc, search `internal/docsguard/*_test.go` for the text you are changing; if you reword a pinned sentence, update the guard in the same commit, or the coverage gate fails.

Do not:

- “Fix” Conceptual by implementing an interview answer and leaving Conceptual describing the old rule.
- Add a wire field only in Technical prose.

## What to judge

Judge the six **Quality** boxes below. Write **Review** as at most one short paragraph per box
(or a list of `{box, verdict, evidence}` entries), and nothing else beyond a one-line
summary. Every verdict names **evidence** — a test name, file and line, or the exact missing
thing — not “looks good”. Do not restate every commit SHA or retell the Tasks: the Tasks
list and `.harness/commits.txt` already have them.

1. **Matches plan?** Every Task graph node has a commit. No commit is extra scope.
2. **Tests prove the claim?** Error paths and the thing the card named as the failure are
   asserted, not merely executed. A test that “covers” a line without checking behaviour is a fail.
3. **Spine?** If behaviour or restart/land/evidence changed, Conceptual / Architecture /
   Technical / OpenAPI say the same thing as the code. If they disagree, fail.
4. **Logs?** No credentials, tokens, or card bodies.
5. **Git?** Conventional commits, `Card:` footer, branch is not main.
6. **Codebase map?** `docs/codebase-map.md` matches any seam the change added, moved or
   removed; a stale row is a fail.

A **Human waiver** on the card (a dated entry under Acceptance criteria naming the gap and the
follow-up card) is the only override: it is the human's decision, not yours to overrule: if
the work matches what the waiver accepts, tick the box it covers and quote the waiver in
Review. A waiver never covers anything it does not name.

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
