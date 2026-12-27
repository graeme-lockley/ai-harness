---
name: incremental-commits
description: >-
  Walk a mermaid Task graph as small green commits. Use when building a released
  card. One node per commit; tick that Task after the commit.
---

# Incremental commits

The **Task graph** on the card is the program. You are the interpreter.

1. Find the next unticked Task whose dependencies (incoming edges) are ticked.
2. Implement only that node. Tests for that node in the same commit. A commit that adds,
   moves or removes a package, module or seam updates the project's codebase map or
   architecture doc, if it has one, in that commit.
3. `git add` the files that node owns — not the whole tree “while you are here.”
4. Commit with Conventional Commits and `Card: <guid>`.
5. Tick that one box on `$HARNESS_CARD`.
6. Repeat until the checklist is complete.

## Parent link

When the appendix has a `## Parent` pointer, use read-only `harness card show <id> --json` to check the parent's scope or decisions referenced by a Task. Do not copy the parent's context into commits or the card, and do not run mutating `harness` commands.

If a node is blocked by a missing fact in the plan, stop with stuck naming the node. If a gate
fails outside the graph (another package, the environment, the harness), stop with stuck and
the evidence — do not add an off-graph commit. A `card-commits` or dirty-tree failure caused by a commit this branch carries after the branch is rebased onto the project's main branch is inside the card's scope: retitle it, add its missing `Card: <id>` footer, or drop a foreign commit from `facts.branch` rather than writing stuck. Do not
invent a twelfth commit the graph does not have. Do not push `main`. Do not push the card
branch (a gate does).
