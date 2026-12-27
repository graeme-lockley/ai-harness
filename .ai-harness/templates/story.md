---
id: story
version: 1
fields:
  - name: kind
    type: enum
    values: [defect, refactor, gap, improvement]
    guidance: "defect = wrong or unsafe now; refactor = same behaviour, clearer code; gap = spec/docs/product hole; improvement = better but not required."
  - name: estimate
    type: enum
    values: [s, m, l]
    guidance: "s = one column of work; m = a handful of commits; l = split if the Task graph has more than ~8 nodes."
  - name: pr_title
    type: string
    guidance: "Conventional Commits title for the PR, <=80 chars, e.g. `fix(gitclient): stop land from force-pushing main`. Type follows kind (defect→fix, refactor→refactor, gap→feat or docs, improvement→feat/perf/test). Written by the plan column."
  - name: depends_on
    type: list
    guidance: "Card ids only, never commits or branches: card ids or unique prefixes this card builds on; leave empty when none."
  - name: parent
    type: string
    guidance: "The idea card id this story was emitted from. Leave empty when the card was not emitted."

sections:
  - heading: Scope
    guidance: "What changes, what stays out, and which card this follows (`Builds on:` names a card or `no card (current main)`; a commit or branch mentioned there is context, not a dependency). Enough that planning does not have to invent the problem."
  - heading: Context
    guidance: "Where in the code/docs this lives — name files and functions (e.g. `internal/execute/execute.go` `prepare`), not search hints — the invariant or decision it touches, and how a reviewer would see the failure today."
  - heading: Solution
    guidance: "The plan's chosen design, as rich as a Cursor plan: what is true after, files, seams, and why not the alternatives."
  - heading: Approach
    guidance: "How the work is staged, which tests lock behaviour, and what the human must not have to guess."
  - heading: Task graph
    guidance: "A mermaid flowchart TD of small incremental changes. Nodes are commits; edges are dependencies. No node does two things. Quote every label, A[\"type(scope): summary\"], and use the same text as its Tasks line."
  - heading: Tasks
    kind: checklist
    guidance: "One checkbox per graph node, in an order that respects the edges. Tick each as its commit lands. The plan writes these; the build ticks them; do not tick them during planning."
  - heading: Acceptance criteria
    guidance: "Observable outcomes, including coverage staying at 100% and any spec/docs that must move."
  - heading: Risks
    guidance: "What could go wrong, including restart/land hazards and docs that would then be lying."
  - heading: Work log
    guidance: "What the build actually did: commits, leftover, and anything the gates will not see."
  - heading: Review
    guidance: "Qualitative verdict against Scope, Solution and Task graph. Written by the review column, not the build."
  - heading: Quality
    kind: checklist
    guidance: "Ticked only by the review column, honestly."
views:
  - id: brief
    label: Brief
    sections: [Scope, Context, Solution, Approach]
  - id: plan
    label: Plan
    sections: [Task graph, Tasks, Acceptance criteria, Risks]
  - id: review
    label: Review
    sections: [Work log, Review, Quality]
---

## Scope

Builds on: …

## Context

## Solution

…

## Approach

…

## Task graph

…

## Tasks

- [ ] …

## Acceptance criteria

- `./scripts/check-coverage.sh` passes at 100%
- Behaviour matches Scope; no extra product work

## Risks

## Work log

## Review

## Quality

- [ ] Matches the Solution and Task graph; no extra scope
- [ ] Tests prove the claim, including error paths
- [ ] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [ ] No credentials or card content in logs
- [ ] Commits are small, conventional, and carry `Card: <guid>`
- [ ] Codebase map matches any seam this change added, moved or removed
