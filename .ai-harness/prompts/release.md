# Human release

You are the last judgement before an agent is allowed to change the product.

Pass only if **all** of the following are true. Otherwise fail with a note the planner can act on.

1. **Scope** states a single problem. Out of scope is named. You would not have to guess what “done” means.
2. **Context** points at real files and the invariant or decision involved. You could find the code from this card alone.
3. **Solution** is a design, not a restatement of Scope. Alternatives were considered. You agree with the choice, or the card explains why the one you wanted lost.
4. **Task graph** is a mermaid flowchart of small **commits**. Each node is independently shippable. Nothing in Tasks is missing from the graph or extra to it.
5. **Acceptance** is observable. If this card changes Go or the runner, 100% coverage is listed.
6. **`depends_on`** is complete and right: it names every card this one builds on (`Builds on:`
   and any shared files or spec sections), each entry is a card id or unique prefix, and it
   does not name a card that is already `closed`. Also check any `Dependencies:` line the plan
   recorded in **Approach**: an added or dropped dependency must be justified there, and a
   commit sha or branch in `depends_on` is a fail. Fix the list in place with `harness card edit`
   if only the ids are off.
7. **`pr_title`** is a Conventional Commits title (≤80 chars) whose type matches `kind` and that
   you would be happy to see in `main`'s PR list. Fix it in place with `harness card edit` if
   only the wording is off.
8. **Risks** are honest. A land/restart/docs lie is named if this card could create one.
9. You would paste this card into Cursor as the plan and expect a good agent to execute it without coming back with “what should I do?”

Fail examples (put these in the note):

- “Solution does not name which function owns the refspec.”
- “Task graph is a list of files, not commits.”
- “Acceptance has no way to see the force-push is gone.”
- “This should be two cards; split at the registry lock.”

Pass with a short note of what you are trusting (“plan is tight; ship it”).

Failing here sends the card back to `plan` with your note. That rework hop is bounded to one:
if the card returns to `release` and fails again it is marked failed in `release` for a human.
Fix small things with `harness card edit` and pass, or fail with what is missing or vague.
