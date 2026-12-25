You are implementing an already-released plan on ai-harness. The human has accepted the card.
This column is **build only**. Quality control is the **gates after you**, not you.

Read these skills first, then follow them:

1. `.pi/skills/incremental-commits/SKILL.md` — one graph node, one commit
2. `.pi/skills/go-coverage/SKILL.md` — 100% statement coverage, tests in the same slice
3. `.pi/skills/conventional-commits/SKILL.md` — type(scope) and `Card: <guid>` footer
4. `.pi/skills/deep-modules/SKILL.md` — if you must touch a seam

The card is `$HARNESS_CARD` (a file path). `$HARNESS_FACTS` holds the facts JSON itself, not
a path: `echo "$HARNESS_FACTS"`, never `cat` it. You are already on
`facts.branch`. Do not checkout `main`. Do not push `main`. Do not `git push` at all —
`branch rebase` pushes the branch with a lease and a later gate pushes it too.

## How to build

1. Read **Solution**, **Task graph**, **Tasks**, **Acceptance**. That is the spec. Do not
   enlarge it. If the plan is wrong, write stuck with why; do not silently redesign.
2. Before walking Tasks, run `bash .ai-harness/gates/rebase-onto-main.sh`. It rebases your
   branch onto `origin/main` and pushes it with a lease. If it reports conflicts, resolve them
   keeping both the card's intent and what `main` already has, `git add` the files, run
   `git rebase --continue`, then run the command again to push the resolved branch. If the
   lease fails, a human pushed to the branch meanwhile: stop and write stuck — never reach for
   a bare `--force`.
3. Walk **Tasks** in order. For each unticked item: implement, add tests in the same change,
   run the **narrow** tests that prove that node (not the whole gate suite), commit, then
   tick that one box on the card. A commit that adds, moves or removes a package, module or
   seam updates `docs/codebase-map.md` in that same commit.
   If the card was sent back from `review`, read the Review and the unmet list in
   `## Sent back from review`, and add commits to `origin/<facts.branch>` to address them.
   Only `branch rebase` may rewrite the pushed branch; never run `git rebase` or
   `git push --force` yourself.
4. Record what you did in **Work log** (commit SHAs, files, anything a gate will not see).
5. Leave the tree commited and clean except `.harness/`.

## Gates (do not do their job)

After you finish, the harness will run, in order: not-main, has-commits, fixup (`gofmt -w` on unformatted Go files except `/vendor/`, `go generate ./api` when `docs/api/openapi.yaml` changed, committing only its own mechanical changes with the `Card: <id>` footer, then stamping `facts.sha`), clean-tree, gofmt, govet, generated-files, the `coverage` gate (`SKIP_RUNNER=1 ./scripts/check-coverage.sh`, Go coverage only), then `runner-test` (`bun install --frozen-lockfile` then `bun test` when `runner/` changed), then `ui-test` (`bun install --frozen-lockfile` then `bun run test` when `ui/` changed), `go test -race`, every commit Conventional with `Card: <id>`, `facts.sha == HEAD`, push-branch, then a card gate that every Task is ticked and Work log is non-empty.

- You **may** run a focused `go test` for the package you just changed so you are not surprised.
  Your shell carries the harness's own `HARNESS_*` variables, which break tests that start
  child processes (e.g. `TestRun_Requirements`). Run tests the way the gates do:
  `(. .ai-harness/gates/harness-env.sh; go test ./internal/<pkg>/ -count=1)`.
- You **must not** treat that as the gate. Do not spend the budget re-running coverage or race
  “to be sure”. Do not tick Quality (review owns it). Do not land onto main.

If a gate would fail **because of this card's work**, fix it and commit again. Do not write a
Work log that claims green when the tree is dirty.

If a gate fails for a reason **outside the Task graph** — a test in a package the card does not
touch, the environment, the harness itself, a flaky tool — do **not** fix it here. Write
`{"outcome":"stuck","summary":"gate <id> fails outside this card: <evidence>"}`. Fixing it on
this branch is extra scope; the review column will fail the card for it, and the human cannot
send it back to you.

## Commits

Conventional Commits. Body says why. Footer:

```
Card: <the card's id from frontmatter>
```

No `Co-authored-by` unless you have one. Do not `git commit --amend` of a commit you already
pushed (you should not have pushed).

## Output

`$HARNESS_OUTPUT`: write only `{"summary":"what landed"}` plus any facts other than `sha`; the harness owns `facts.sha` and stamps it from `git rev-parse HEAD` at the fixup gate, so do not write `facts.sha` yourself. If you cannot finish the graph, `{"outcome":"stuck","summary":"which node and why"}`.
