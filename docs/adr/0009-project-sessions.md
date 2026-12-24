# Project sessions: one interactive Pi per project

Each served project has at most **one session**: an interactive Pi in a **persistent
session workspace**, on a **dedicated seat** that does not count against the board's
agent pool N. The session is the operator talking to the project — it may do anything
the operator can, including mutating the board through the API and pushing `main`.
Closing the UI does not end it.

**Status:** accepted

## Context

Board agents (Pi allocated to a card) are one-shot, card-scoped, and must not see the
board (Conceptual invariant 5). The operator also needs a Cursor-like conversation
*with the project*: a checked-out workspace, a Pi they talk to, files they can view
and edit, and the ability to create cards, run maintenance, and change `main` the way
they would in this chat.

That conversation is not a card. Putting it on the board would consume WIP and an
agent slot, freshen-destroy uncommitted work on every start
([ADR-0003](0003-reusable-project-workspaces.md)), and hide the board behind a studio
view. Pooling it with card workspaces would let a card start wipe the operator's
tree.

## Decision

- **One session per project.** There is never a second conversation on the same
  project. Two UI tabs share the same session and either may send.
- **Dedicated seat.** The session agent is not a board agent and does not hold a
  pool slot. Chatting must not starve the board; N and WIP are unchanged.
- **Persistent session workspace.** One full clone per project, not a pooled card
  workspace, not freshened on card start. Uncommitted work survives visits, idle Pi
  exit, and server restart. Directory naming is Technical design.
- **Unrestricted, through the API.** The session may run a shell, commit and push
  (including to `main`), and call every harness command the operator can. Board
  mutations still go through the API (Conceptual invariant 1). This is a deliberate
  hole in "everything that reaches `main` went through the board's gates"; the
  operator is choosing that, as they do when they type in this chat.
- **Pi process is not the session.** The conversation (Pi session file) and the
  workspace persist. Pi may idle-exit; the next message resumes from the session
  file. `stop` / `terminate` / process crash kill Pi; they do not discard the
  conversation or the tree. `pause` does not stop the session.
- **`/reset` [branch] always pulls.** `/reset` fetches, discards every uncommitted
  change and untracked file, and checks out `origin/main`. `/reset <branch>` does
  the same for `origin/<branch>`. The UI confirms when there is something to lose.
- **`/new` discards the conversation.** Only the current conversation exists; there
  is no archive. The workspace is untouched. `/compact` shrinks context; `/model`
  switches the server-defined model (default `reasoning`).
- **Files stay inside that clone.** Tree, read, write, status and diff are confined
  to the session workspace (no path traversal, no symlink escape). Write refuses
  when the file has changed since the client last read it.
- **The board stays on screen.** Presentation (the right-hand project panel, tabs,
  full-size board with zoom controls, closed panel) is [Web UI / UX](../ui-ux.md), not this ADR.

## Considered options

- **Session as a board card** — reuses allocation, freshen and seats. Rejected:
  chatting would block delivery; freshen would destroy the operator's tree;
  invariant 5 would have to die for every agent.
- **One session per server** — simpler capacity. Rejected: the operator asked for
  a conversation *in the context of a project*.
- **Count the session against N** — honest about CPU. Rejected: a long chat would
  starve the board; the session is a different kind of seat.
- **Pooled / ephemeral workspace** — cheaper disk. Rejected: the operator's
  uncommitted work must persist; `/reset` is the explicit discard.
- **Restrict push to `main`** — keep the gate path sacred. Rejected: the operator
  asked for the same freedom they have in this chat. Card branches in flight still
  rebase and pass `conflict-free` before land; contention is ordinary git
  (Conceptual invariant 2).
- **Archive conversations on `/new`** — nicer history. Rejected: one conversation
  at a time; discard is the rule.

## Consequences

- Conceptual distinguishes **board agent** and **session agent**. Invariant 5 holds
  for board agents only. Invariant 14's wrapper grows an interactive mode. A new
  invariant states one session per project, dedicated seat, persistent workspace.
- Architecture owns the session workspace as a third clone kind beside
  `repos/<project>/` and pooled `workspaces/<project>/ws<n>`. Isolation still
  forbids board agents from mutating the store; the session uses the same client
  API as the operator (loopback, no extra credentials).
- [ADR-0002](0002-land-in-workspace-repos-pull-only.md) and
  [ADR-0003](0003-reusable-project-workspaces.md) are unchanged for **cards**. The
  session workspace is not in that pool and is never a land working tree for a
  card.
- The API package grows session and file paths **when that slice is built**
  ([ADR-0004](0004-incremental-api-package.md)); this ADR does not stub them.
- The runner protocol grows interactive messages in the same slice
  ([ADR-0006](0006-typescript-pi-runner-wire.md)).
- Soft `project remove` stops a new session message once the project is no longer
  served; the tree and conversation stay until `project purge`.
