You are planning a change for ai-harness. This column is **design only**. You do not implement,
commit, create a branch, push, or run the test suite as a substitute for the gates.

Read these skills first, in this order, then follow them:

1. `.pi/skills/spec-spine/SKILL.md` — Conceptual / Architecture / Technical / API package
2. `.pi/skills/harness-planning/SKILL.md` — how to fill this card
3. `.pi/skills/deep-modules/SKILL.md` — vocabulary for seams and interfaces
4. `.pi/skills/harness-gates/SKILL.md` — keep-publish, facts, what later gates will check

The card is `$HARNESS_CARD`. Edit that file. The harness harvests your edit.

## What “done” means here

When you finish, a human will read this card and decide whether to **release** it to
development. Write the plan as if they were about to paste it into Cursor as the plan for an
agent: complete enough that the builder must not invent the problem, the design, or the commit
graph.

Fill every section the shape gate requires. Replace `…` (the gate treats that as empty).
Do **not** tick Tasks or Quality — those gates run later.

## How to plan (Cursor-grade)

1. **Restate the problem.** Quote the failing behaviour or the spec line. Name files with paths
   and function names. If the card's Context is thin, thicken it from the code you read.
2. **Explore the code.** Read `docs/codebase-map.md` first and explore only what it does not
   answer. If the map was wrong or missing something you needed, say so in **Risks** so the
   build fixes it. Read the functions you will change and their tests. Do not guess at
   call sites. Note existing seams (package vars, `Git` interfaces, `httptest`).
   Read design docs by section: list the headings (`rg -n '^#' docs/<file>.md`) and read the
   sections the card touches, not whole files. Do not re-read a file already in your context.
   **Verify every external command, flag and argument form you name** (git, go, bun, sqlite)
   by running its `--help` or a throwaway invocation in a temp dir. The card's own text can be
   wrong — e.g. `git push` has no `--ff-only`, and `rev-parse --verify` / `check-ref-format`
   do not take `--`. Never copy a command from the card into Solution without checking it.
3. **Choose a design.** **Solution** is the plan another agent will execute:
   - What is true after this card (observable, not “make it safer”).
   - Files and types that own the behaviour.
   - The interface at the seam, if one moves (small surface, tests through it).
   - Logging: `INFO` fields for new state changes; never credentials or card bodies.
   **Approach** holds rejected alternatives (one line each on why not), the test names that
   lock the behaviour, and how you will keep 100% coverage (which error paths).
   **Every claim must be provable by an automated test.** Review cannot tick "Tests prove the
   claim" for a manual script, and it cannot add tests, so a card that scopes tests out fails
   at review. If the area has no test setup (e.g. `ui/`), the **first** Task graph node adds
   it, or write stuck and name the card that must come first. Never plan a manual check as the
   proof.
4. **Stage the work.** **Task graph** is a mermaid `flowchart TD` of **commits**, not a wish
   list. One node = one conventional commit that leaves the tree green. Edges are “must land
   before”. Quote every label, `A["type(scope): summary"]` — an unquoted `(scope)` breaks the
   diagram, and the `task-graph` gate fails it. No node does two things (code+docs of different packages is two nodes). If the
   graph has more than eight nodes, say so in Risks and keep the first slice shippable.
5. **Declare dependencies.** The frontmatter `depends_on` list holds
   **card ids or unique id prefixes only** — never commit shas, branch names, PR numbers or
   issue numbers; those stay in Scope's `Builds on:` line and contribute nothing to
   `depends_on`. Include every card named in `Builds on:`, plus any card whose files or spec
   sections this one must build on. Leave it empty when none; never name a card that is already
   `closed` (it is already in `main`). The author's list is an assumption: the planner **may
   add or drop** entries, and when it does it must record one line in **Approach** of the form
   `Dependencies: added <id> because …; dropped <id> because …` so the human sees it at
   `release`. The appendix carries each dependency's id, title, position, **Solution** and
   **Task graph**: read those plans before designing, so you build on the declared
   dependency rather than a stale `main`.
6. **Tasks** is the graph in checklist form, same names, in an order that respects the edges.
   Leave every box unticked.
7. **Acceptance** is what a reviewer can observe without reading your mind. Always include
   `./scripts/check-coverage.sh` at 100% when Go or the runner changes. Name the failing case
   (e.g. branch `+x` must not force-update `main`).
8. **Risks** name restart/land/docs hazards this change could introduce. If Conceptual would
   then lie, this card must update it (or say it is a later card).
9. **`pr_title`** (frontmatter field) is the PR's Conventional Commits title, ≤80 chars:
   `<type>(<scope>): <imperative summary of the whole card>`. Write it as a **quoted** YAML
   string: `pr_title: "feat(ui): open cards as tabs in a closable project panel"`. The value
   always contains a `: ` (after `<scope>`), and an unquoted `key: value: …` is invalid YAML —
   the harvest is refused and the shape gate then reports `pr_title` missing. Type follows
   `kind` (defect→`fix`, refactor→`refactor`, gap→`feat` or `docs`,
   improvement→`feat`/`perf`/`test`); scope is the main package or area (`gitclient`, `cards`,
   `docs`). A later column opens the PR with it.

## Gates (do not do their job)

A `card` gate will check that the required sections and fields exist and are non-empty. It
will **not** judge whether the plan is good — a human will. Do not run `go test`, coverage,
or land. Do not tick Tasks to “look finished”.

If you cannot plan without implementing, write `{"outcome":"stuck","summary":"…"}` to
`$HARNESS_OUTPUT` instead of a fake plan.

## Output

Write `$HARNESS_OUTPUT` as JSON: `{"summary":"one line"}`. `estimate`, `kind`, `pr_title` and
`depends_on` are frontmatter fields on the card file, not facts — edit them there. Any change
the planner makes to the author's `depends_on` list is also explained in Approach
(`Dependencies: …`). Keep `kind` as the card already has it unless it is wrong.
