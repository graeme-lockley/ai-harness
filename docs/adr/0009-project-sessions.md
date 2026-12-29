# Board sessions: one interactive Pi per board

Each served board of a project has at most **one session**: an interactive Pi in a **persistent
board-session workspace**, on a **dedicated seat** that does not count against the board's agent
pool N. A session is keyed by `(project, board)`: the operator talks to one named served board,
and its conversation, Pi state, transcript, subscribers and lifecycle are independent of every
other board of the same project. Each board's session agent and the operator files API share one
persistent clone at `workspaces/<owner>/<repo>/session/<board>/`. The legacy project clone at
`workspaces/<project>/session/` is preserved untouched and served only by explicit legacy
`Manager.Ensure` callers, never by a board session agent. It may do anything the operator can,
including mutating the board through the API and pushing `main`. Closing the UI does not end it.

**Status:** accepted

## Context

Board agents (Pi allocated to a card) are one-shot, card-scoped, and must not see the
board (Conceptual invariant 5). The operator also needs a Cursor-like conversation
*with a served board*: a checked-out workspace, a Pi they talk to, files they can view
and edit, and the ability to create cards, run maintenance, and change `main` the way
they would in this chat.

A project serves more than one board (for example `build` and `ideation`), and boards have
independent flows, definitions and cards. A single conversation shared by every board would mix
those contexts, and one shared workspace would let work for one board collide with another. The
conversation must belong to a named `(project, board)` while still not being a card.

That conversation is not a card. Putting it on a board would consume WIP and an
agent slot, freshen-destroy uncommitted work on every start
([ADR-0003](0003-reusable-project-workspaces.md)), and hide the board behind a studio
view. Pooling it with card workspaces would let a card start wipe the operator's
tree.

## Decision

- **One session per board.** A session is keyed by `(project, board)` and there is never a
  second conversation on the same board. Two UI tabs on that board share the session and either
  may send; another board has its own independent conversation, transcript, Pi state,
  subscribers and lifecycle (the session agent and the files API share that board's own clone).
  A project with N served boards may hold N board sessions.
- **Identity is explicit.** Every session operation and stream names both the served project
  and the served board. No endpoint guesses a board, and a board that is not served cannot be
  opened or watched as a session. A board that stops being served closes its session stream
  with `board_gone`; removing or renaming a board stops its live session, closes its subscribers
  and rejects further operations with `unknown_board` while retaining its files; a removed
  project refuses session operations with `project_removed`. Technical design owns the paths,
  API error vocabulary, CLI defaults and log fields.
- **Dedicated seat per board.** Each served board's session agent is not a board agent and does
  not hold a pool slot. One Pi may be live for each served board, beside the board's N slots, and
  chatting on one board must not starve that board or another board. N and WIP are unchanged.
- **Persistent board-session workspace.** One persistent full clone per board at
  `workspaces/<owner>/<repo>/session/<board>/`, shared by that board's session agent and the
  operator files API (tree, read, write, status, diff), with each board's conversation under
  `runs/<project>/boards/<board>/session/`. The clone is not a pooled card workspace and is not
  freshened on card start. The legacy project clone at `workspaces/<project>/session/` is
  preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a
  board session agent; an empty non-clone directory is removed and re-cloned (`INFO session
  workspace repaired`), while a non-empty non-clone path is refused with `ErrNotClone` without
  deleting its contents, and the runner refuses a missing, non-directory or non-clone session workspace
  before it starts Pi: it checks the `.git` marker with `os.Lstat` and fails with `is not a clone`. Legacy `runs/<project>/session/` files are neither read nor deleted, so a
  rename leaves the old board's transcript, Pi directory, logs, events and workspace files on
  disk. The board id is one path component: `.`, `..` or a path separator is refused and never
  joined. Uncommitted work survives visits, idle Pi exit, and server restart. Directory naming
  is Technical design.
- **Unrestricted, through the API.** A board session may run a shell, commit and push
  (including to `main`), and call every harness command the operator can. Board mutations still
  go through the API (Conceptual invariant 1). This is a deliberate hole in "everything that
  reaches `main` went through the board's gates"; the operator is choosing that, as they do when
  they type in this chat. The session stays on its board through `$HARNESS_PROJECT` and
  `$HARNESS_BOARD`, not by guessing.
- **Pi process is not the session.** For each board, the conversation (Pi session file) and the
  workspace persist. Pi may idle-exit; the next message on that board resumes from its session
  file. `stop` / `terminate` / process crash kill Pi; they do not discard any board's
  conversation or tree. `pause` does not stop board sessions.
- **`/reset` [branch] always pulls.** `/reset` aborts only that board's turn, fetches,
  discards every uncommitted change and untracked file, and checks out `origin/main` in that
  board's session workspace clone (`workspaces/<owner>/<repo>/session/<board>/`). `/reset
  <branch>` does the same for `origin/<branch>`. Other boards' live Pi processes and
  conversations are untouched. The UI confirms when there is something to lose.
- **`/new` discards only that board's conversation.** Only the current conversation for that
  board exists; there is no archive. The workspace and every other board are untouched.
  `/compact` shrinks context; `/model` switches the server-defined model (default `fast`).
- **Prompt selection follows the board.** Pi's appended prompt is the first regular
  `.ai-harness/prompts/session/<board>.md` then regular `.ai-harness/prompts/session.md`,
  otherwise none; another board's prompt is never used.
- **Files stay inside the board session clone.** Tree, read, write, status and diff operate on
  the same board session workspace clone as the session agent at
  `workspaces/<owner>/<repo>/session/<board>/` and never share it with another board (no path
  traversal, no symlink escape); the legacy project session directory is never moved,
  overwritten or used by a board session agent. Write refuses when the file has changed since
  the client last read it.
- **The board stays on screen.** The UI's selected board owns the session seat, Chat tab, Files
  tree and file operations; switching boards switches the session subscription after the
  unsaved-edit guard. Presentation (the right-hand project panel, tabs, full-size board with zoom
  controls, closed panel) is [Web UI / UX](../ui-ux.md), not this ADR.

## Considered options

- **Session as a board card** — reuses allocation, freshen and seats. Rejected:
  chatting would block delivery; freshen would destroy the operator's tree;
  invariant 5 would have to die for every agent.
- **One session per server** — simpler capacity. Rejected: the operator asked for
  a conversation *in the context of a project and board*.
- **One session shared by every board of a project** — simpler identity and one workspace.
  Rejected: a project serves multiple independent boards; one conversation would mix board
  contexts and one workspace would collide across boards. The operator works on a named board.
- **Count the session against N** — honest about CPU. Rejected: a long chat would
  starve the board; each board session is a different kind of seat.
- **Pooled / ephemeral workspace** — cheaper disk. Rejected: the operator's
  uncommitted work must persist; `/reset` is the explicit discard.
- **Restrict push to `main`** — keep the gate path sacred. Rejected: the operator
  asked for the same freedom they have in this chat. Card branches in flight still
  rebase and pass `conflict-free` before land; contention is ordinary git
  (Conceptual invariant 2).
- **Archive conversations on `/new`** — nicer history. Rejected: one conversation per board
  at a time; discard is the rule.

## Consequences

- Conceptual distinguishes **board agent** and **session agent**. Invariant 5 holds
  for board agents only. Invariant 14's wrapper grows an interactive mode. Invariant 20 states
  one session per board, a dedicated seat per served board, and a persistent board-session
  workspace; the Environment contract adds `$HARNESS_BOARD` and makes `$PROJECT_HOME` that
  board's session workspace (`workspaces/<owner>/<repo>/session/<board>/`) for a session agent.
- Architecture owns the per-board session workspace clone at
  `workspaces/<owner>/<repo>/session/<board>/`, shared by that board's session agent and the
  files API, as an additional clone kind beside `repos/<project>/` and pooled
  `workspaces/<project>/ws<n>`; the legacy project clone at `workspaces/<project>/session/` is
  preserved untouched and served only by explicit legacy `Manager.Ensure` callers, never by a
  board session agent. Each board's conversation lives under
  `runs/<project>/boards/<board>/session/`. Isolation still forbids board agents from mutating
  the store; a board session uses the same client API as the operator (loopback, no extra
  credentials).
- [ADR-0002](0002-land-in-workspace-repos-pull-only.md) and
  [ADR-0003](0003-reusable-project-workspaces.md) are unchanged for **cards**. A board-session
  workspace is not in that pool and is never a land working tree for a card.
- The API package grows board-scoped session and file paths **when that slice is built**
  ([ADR-0004](0004-incremental-api-package.md)); this ADR does not stub them. Technical design
  owns the paths, API error vocabulary, CLI defaults and log fields.
- The runner protocol grows interactive messages in the same slice
  ([ADR-0006](0006-typescript-pi-runner-wire.md)).
- Soft `project remove` stops new session messages on every board once the project is no longer
  served; a removed board stops serving its session and closes its stream with `board_gone`. The
  tree and conversation stay until `project purge`.
