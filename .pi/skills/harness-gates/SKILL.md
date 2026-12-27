---
name: harness-gates
description: >-
  How ai-harness columns, gates, facts, and keep-publish work. Use when planning
  or building so you do not duplicate a gate or land in the wrong clone.
---

# Harness gates

- The card file is `$HARNESS_CARD` and the output file is `$HARNESS_OUTPUT` (both paths).
  `$HARNESS_FACTS` is the facts JSON itself, not a path: `echo "$HARNESS_FACTS"`, never `cat`.
- Your shell carries the harness's `HARNESS_*` variables. Run any local tests with them
  scrubbed, as the gates do: `(. .ai-harness/gates/harness-env.sh; go test ./...)`.
- **Keep-publish releases the workspace.** Anything a later column needs from git must already
  be on `origin/<facts.branch>`. That is why build ends with a push gate.
- `land` runs in the **card workspace**, then pulls `repos/<project>/`. It does not merge on
  `repos/`.
- `llm` gates are not implemented. Qualitative work is an **agent action** plus a `card` gate,
  or a **human** gate. Do not put `type: llm` on a board you expect to run.
- `card` gates check template names: sections non-empty, checklists **all ticked**. They do
  not read for quality.
- The ideation board's `questions-answered` gate checks that every question has a written
  answer. It does not judge whether the answer is sufficient.
- A `card` gate may also **wait** on dependencies with `require: { closed: [depends_on] }`. The
  build board's `deps` column (between `release` and `branch`) uses this: a card stays there,
  with no attempt, no failure, no workspace and no agent slot, until every card named in its
  frontmatter `depends_on` list is `closed`. Unknown, ambiguous, cyclic or failed/stranded
  dependencies keep it waiting; the reason is shown on the card and in `harness status`.
  Re-checking happens on later coordinator passes, including when a dependency reaches `closed`.
- Plan's gates are `shape` (card), `task-graph` (command), `named-tests` (command) and
  `pr-title` (command): one mermaid `flowchart TD`, every node label double-quoted `A["…"]`,
  at most eight nodes, labels equal to the Tasks lines, Approach must name a
  `Test…`/`it(`/`test(` lock, and `pr_title` must be a Conventional Commits title of at
  most 80 characters.
- Command gates are the only deterministic product checks. Build's suite is: not-main,
  has-commits, clean-tree, gofmt, govet, generated, coverage (runs the Go suite under the
  race detector), runner-test (if `runner/` changed), ui-test (if `ui/` changed; runs
  `bun run test` so the bundle exists before the guard test spawns the server), card-commits
  (`Card: <id>` on every commit), facts-sha, push-branch.
  If you re-run that suite in the agent, you are wasting budget; still fix anything you
  know would fail.
- After review, the `pr` column opens a PR (`facts.pr`) titled with the card's `pr_title`.
  `land` then fast-forwards `main` to that head and GitHub marks the PR merged. Never merge a
  card's PR by hand, and never open one from an agent column.
- `facts.branch` is required to land. `facts.sha` should be the landed or built tip.
- Never log credentials or the card body to the server log.
