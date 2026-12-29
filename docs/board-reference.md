# Board definition reference

Boards are configurable project configuration. Every project defines its own board files,
columns, actions, gates and flow; the harness hard-codes no board layout and ships no fixed
column set. The examples below use generic ids such as `example`, `intake`, `work` and `finish`
to describe the schema, not a required project structure. The schema and validation live in
`internal/board/board.go`; flow interpretation lives in `internal/board/flow.go`.

## Project config

`.ai-harness/harness.yaml` binds a project to the boards it serves. The project's name is its
GitHub `owner/repo`, so the file does not name it.

```yaml
integration: branch
boards:
  - id: example
    priority: 10
  - id: supporting
    priority: 1
```

| Field | Meaning |
|---|---|
| `integration` | Required. `branch` or `main`. `branch` projects land work onto `main` through a `land` publish; `main` projects let an agent push `main` and do not use `land`. |
| `boards` | Required list with at least one board. Each entry has `id` (non-empty and unique in the file) and `priority` (integer; higher numbers are served first, with declaration order breaking ties). |

Each listed board lives at `.ai-harness/boards/<id>.board.yaml`. The file's `id` must match the
`<id>` in its file name. Unknown YAML keys and an empty file are errors in both `harness.yaml` and
a board file. `harness.yaml` is invalid when `integration` is not `branch` or `main`, no board is
listed, a board `id` is empty, or a board `id` is repeated.

## Board file

A board file has the top-level fields `id`, `version`, `entry` and `columns`:

| Field | Meaning |
|---|---|
| `id` | Required. Must match the `<id>` in `<id>.board.yaml`. |
| `version` | Required. Must be `1`. |
| `entry` | Required. Names the declared column where new cards enter the flow; it must not be a holding column. |
| `columns` | Required. At least one column, in declared order. Order is the default flow direction and rank, not a fixed harness pipeline. |

```yaml
id: example
version: 1
entry: intake
columns:
  - id: intake
    description: "Triage the card before work starts."
    wip: 2
    action:
      type: human
      description: "A person sharpens the card."
      prompt: prompts/intake.md
    gates:
      - id: shape
        type: card
        description: "The card carries the required shape."
        require:
          fields: [summary]
          sections: [Scope]
          checklists: [Tasks]
          header: [title]
          closed: [depends_on]
          resolved: [parent]
          children_closed: true
      - id: policy
        type: llm
        description: "Evaluate the written policy criteria."
        model: strong
        prompt: prompts/policy.md
    publish:
      type: keep
    next:
      - { column: work, when: "{{facts.ready}}" }
      - { column: work }
  - id: work
    description: "Do the card's work."
    wip: 3
    wait:
      published: [depends_on]
    action:
      type: agent
      description: "An agent runs the task."
      prompt: prompts/work.md
      budget: 45m
      attempts: 2
      escalation:
        - { attempts: 2, model: fast, description: "Try the fast model first." }
        - { attempts: 1, model: strong, description: "Escalate when the fast model is stuck." }
    gates:
      - id: tests
        type: command
        description: "Run the project's checks."
        run: ./scripts/test.sh
        timeout: 10m
      - id: review
        type: human
        description: "A person reviews the result."
        prompt: prompts/review.md
    publish:
      type: land
      description: "Integrate the card branch onto main."
      timeout: 5m
    rework:
      column: intake
      limit: 2
  - id: finish
    wip: unlimited
    action:
      type: command
      description: "Package the result."
      run: ./scripts/finish.sh
      timeout: 90s
    publish:
      type: command
      description: "Publish the finished card."
      run: ./scripts/publish.sh
      timeout: 2m
  - id: notify
    wip: 1
    publish:
      type: agent
      description: "Ask an agent to emit follow-up cards."
      prompt: prompts/notify.md
  - id: handoff
    wip: 1
    publish:
      type: human
      description: "Ask a person to complete the publish step."
```

### Column fields

Every column has an `id` (required, unique on the board, and not the reserved `closed` or
`stranded` holding name). A column may declare:

| Field | Meaning and defaults |
|---|---|
| `description` | Free-form text. Accepted on a column, action, gate, publish and escalation rung; it changes no behaviour and is served in the board definition for readers and clients. |
| `wip` | Positive integer or `unlimited`. Required when the column has an `action`; a column without an action and without `wip` is unlimited. `unlimited` disables the limit. `0`, negatives and other values are invalid. |
| `action` | Optional work at the column: type `human`, `agent` or `command`. |
| `wait` | Optional pre-start wait `{published: [<field>]}`: a ready card is held while any dependency named by a listed card list field has not published its plan. |
| `gates` | Optional ordered list of acceptance criteria, checked in declaration order after the action. Each gate has a unique `id` (not `action`) and a `type`. |
| `publish` | Optional step after the gates. Defaults to `keep` when omitted. |
| `next` | Optional ordered list of successor rows `{column, when}`. Defaults to the next declared column, or `closed` after the last column. |
| `rework` | Optional bounded return target `{column, limit}` for exhausted failures. |

The three holding columns `draft`, `closed` and `stranded` belong to every board and are not
declared as flow columns (the parser rejects declaring `closed` or `stranded`); `closed` and
`stranded` may be named by `next`, while `rework` may not target `closed`, `stranded` or itself.
Holding columns are not subject to WIP, and `closed` is the drain.

### Column waits

A column may declare `wait: {published: [<field>]}`. The list names card list fields, the
same way `require.closed` does, and must contain at least one name; each name must be non-blank
and must not repeat within the list. Unknown keys inside `wait`, including a nested key other
than `published`, are validation errors. A column without `wait` behaves as if no dependency
hold existed.

This is a **pre-start wait** owned by the column, not a `card` gate owned by `doing`. A card
in `ready` of a waiting column is held while any dependency named by a listed field has not
published its plan. It stays in `ready`, counts no attempt, is not failed, binds no workspace
and takes no agent slot; the coordinator keeps its WIP place, skips its `Start`, and may start
another ready card in the same pass. `Start` re-checks the wait inside its mutation transaction
before freeze, slot or workspace handling, refusing with `ErrWaiting`. The card read and board
positions carry required `waiting_to_start` (true only for a held ready card), and the board
face renders the quiet cue `Waiting — dependencies unpublished` on that card. `GET /boards`
serves the column definition's `wait.published` list only when declared, and the column
definition popover lists it.

"Published its plan" is a position predicate on the dependency, evaluated on the same board:

- a dependency in `closed` is published;
- a dependency in a column that declares `wait.published` for that field is published only in
  its `published` sub-column — the gates and publish are done, and the plan is readable while
  the pull is pending;
- a dependency in any other flow column (with a sub-column) has left the waiting column and is
  published;
- a dependency in `draft`, `stranded`, a column not on the board, a waiting column before
  `published`, or an unresolved, ambiguous or self reference is not published.

A cycle is not refused here: its members simply have no published plan yet and wait. The
existing `deps` `card` gate keeps requiring `closed`; the two dependency waits compose — plan
waits for publication before an agent starts, and deps waits for closure after release.
Boards without `wait` behave exactly as before.

### Action fields

An `action` has a `type` of `human`, `agent` or `command`, an optional `description`, and these
type-specific fields:

| Field | Meaning |
|---|---|
| `prompt` | Prompt path for an action (and an `agent` action requires a non-empty value). Paths are relative to the workspace or use `$PROJECT_HOME`/`$SYSTEM_HOME`. |
| `run` | Shell command for a `command` action; required when the type is `command`. |
| `budget` | Wall-clock duration for an `agent` action; a positive Go duration such as `45m`, default `30m`. |
| `timeout` | Duration for a `command` action; a positive Go duration such as `90s` or `10m`, default `10m`. |
| `attempts` | Failed tries allowed in the column before failure; integer `>= 0` (0 means 1, default 1). For an agent action with an `escalation` ladder the ladder's attempts are used instead. |
| `escalation` | Ordered model ladder for an `agent` action: each rung has `model` (required, non-empty) and `attempts` (`>= 0`; a rung of 0 counts as 1) plus optional `description`. Attempts climb the rungs in order, and the total is the sum of the rung attempts. |

A non-`agent` action may carry extra parsed fields, but only `agent` requires `prompt` and
validates `budget`/`escalation`; only `command` requires `run`. Any `timeout` that is present
must be a positive Go duration, including on a publish or a gate. A column's effective attempts
are the sum of ladder rung attempts (each rung of 0 counting as 1) for an agent ladder, otherwise
`action.attempts` or 1.

### Gate fields

Each gate has a unique `id` and a `type`. The parsed gate types are `human`, `command`, `card` or `llm`:


| Type | Meaning |
|---|---|
| `human` | A person answers pass or fail. Optional `prompt` carries the question. |
| `command` | Runs a deterministic process. Requires `run`; `timeout` defaults to `10m`. |
| `card` | Checks card requirements in-process. Requires `require` with at least one requirement. |
| `llm` | Parsed schema for an LLM verdict gate with optional `model` and `prompt`, but not workable by the coordinator today; a column containing one waits and is not worked. |

Command gates accept `run`, `timeout`, `description` and the standard fields; gates may also
carry `model` and `prompt` where relevant. `require` is allowed only on a `card` gate, and an
unknown key under `require` is an error.

#### Card gate `require`

`require` is a mapping with these list fields and boolean:

| Field | Meaning |
|---|---|
| `fields` | Named template fields that must be present and valid for their declared type. |
| `sections` | Named sections that must exist and be non-empty. |
| `checklists` | Named checklist sections whose every box must be ticked. |
| `header` | Header keys to require. `title` is the only allowed value, and a blank trimmed title fails as `title: missing`. |
| `closed` | List fields whose named cards must all be `closed`. Entries that match no card, match more than one, or are cyclic keep the card waiting with the reason visible. A resolved dependency whose card is `failed` keeps the card waiting too and is named `failed dependency <id>` in the required `waiting_reason` (the resolver's cycle path, unknown/ambiguous ref or failed-dependency sentence; empty when not waiting), which the card, `harness card show` and `harness status` show. |
| `resolved` | List fields whose entries must resolve to exactly one existing card on the board (including `closed`), but not the card itself. An unresolved entry fails the gate rather than waiting. A resolved `depends_on` graph with a cycle is unmet and fails the gate rather than waiting: a cycle reachable from the card is reported as `<field>: dependency cycle: a → b → a`. |
| `children_closed` | When `true`, every child of the card must be `closed`; the card waits for them. |

A `card` gate needs at least one of `fields`, `sections`, `checklists`, `header`, `closed`,
`resolved` or `children_closed: true`. Names in each list must be non-empty after trimming and
must not repeat within that list; `header` entries may only be `title`. A failing `card` gate
reports every unmet requirement together. A `require` on a non-`card` gate is a validation error.

### Publish fields

`publish` turns a card's completed column into its successor. It accepts `type`, `description`,
`run`, `timeout` and `prompt`; `run` is required for a `command` publish and `timeout` defaults
to `10m`. The parsed publish types are `keep`, `command`, `land`, `agent` or `human`:


| Type | Meaning |
|---|---|
| `keep` | The default. Publish the card for free without a process or agent. |
| `command` | Run a deterministic command, then publish when it succeeds. |
| `land` | Coordinator lands the prepared card branch onto `main` in the card workspace. Only valid when the project's `integration` is `branch`; with `integration: main`, loading the board reports `land needs integration: branch`. |
| `agent` | Parsed publish type for an agent publish; not workable by the coordinator today. |
| `human` | Parsed publish type for a human publish; not workable by the coordinator today. |

A column is workable only when its action is absent or `human`, `command` or `agent`; every
gate is `human`, `command` or `card`; and its publish is absent or `keep`, `command` or `land`.
A column with an `llm` gate, an `agent` publish or a `human` publish is parsed and served, but
the coordinator is not yet able to work a card through it.

### Next and rework

`next` is an ordered list of `{column, when}` rows. `column` must be a declared board column or
`closed`. `when` is kept verbatim as a string and predicates are not interpreted yet: rows with
`when` are skipped, the first row without `when` is the catch-all successor, and a column whose
every row has a predicate has no selected successor. With no `next` rows the successor is the
next declared column, or `closed` after the last column. A selected successor that is full
leaves the card waiting; a missing column or a missing successor marks the card failed or
stranded according to the flow rules.

`rework` is `{column, limit}`. `column` must name another open column on the board — not the
column itself, not `closed` or `stranded`, and it must exist. `limit` is optional and defaults to
1; it rejects an explicit `0` or any non-positive or non-integer value. When a step fails and the
column's attempts are exhausted, a card may move to the bottom of the target's `ready` even if
the target is at or over its WIP, clearing step, attempts and failed and releasing its workspace
and agent slot; the coordinator records `rework_from` and `rework_count` facts. Reaching the
limit marks the card failed in place as usual. Queued rework is not an ordinary `Submit`, `Pull`
or `Move` entry, so ordinary entry stays refused while total is at or over WIP. `restart` keeps
the rework facts, so the bound holds across hops.

## Flow interpretation

A column's steps are its action (when `human`, `command` or `agent`; the action step is named
`action`) followed by each workable gate (`human`, `command` or `card`) in declared order. Gates
run in declaration order and stop at the first failure; the coordinator never reorders them.
A command publish or a `land` publish runs after the steps as the `publish` step; a `keep`
publish and a column with no publish have no publish step. A `human` or `command` action requires
`wip`; an agent action needs a prompt and validates its budget and escalation ladder. A column
that runs a command, agent or land needs a workspace, and a column whose action is `agent` needs
an agent slot. A column's WIP counts cards across its four sub-columns, and a column without
`wip` is unlimited.

## Validation failures

`ParseConfig` and `ParseBoard` report every validation problem together after a successful
decode; a YAML decode error, including an unknown key at any level, is reported instead of the
field checks. Invalid configurations include:

- `harness.yaml`: empty file, unknown key, `integration` other than `branch` or `main`, no
  boards, an empty board `id`, or a duplicate board `id`.
- Board file: empty file, unknown key, `id` not matching the file name, `version` not `1`, no
  columns, an empty/duplicate/reserved column id, an `entry` that is not a declared non-holding
  column, and a bad `next` or `rework` target.
- Column/action: `wip` missing on a column with an action, a non-positive or non-integer `wip`,
  unknown action type, negative action attempts, command action missing `run`, agent action
  missing `prompt` or a non-positive/invalid `budget`, and an escalation rung missing `model` or
  with negative attempts.
- Column wait: a `wait.published` list with no names, a blank name, a repeated name, or an
  unknown key under `wait`.
- Gates/publish: unknown gate type or publish type, duplicate/empty gate id, gate id `action`, a
  command gate or publish missing `run`, a non-positive/invalid `timeout`, a `card` gate with no
  requirement, `require` on a non-card gate, an empty or repeated requirement name, a
  non-`title` header requirement, or `land` in a project with `integration: main`.
- Rework: targeting itself, `closed` or `stranded`, an unknown column, an explicit limit below
  1, or an unknown key in the rework mapping.
