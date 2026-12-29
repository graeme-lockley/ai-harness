# API package

Normative **wire** contract for ai-harness clients and server. Built **incrementally** —
framework first, then one path or channel at a time ([ADR-0004](../adr/0004-incremental-api-package.md)).
Protocols: **HTTP + OpenAPI** (sync), **WebSocket + AsyncAPI** (async) —
[ADR-0001](../adr/0001-http-websocket-transport.md).

Operations (what exists) are Conceptual. Boundary (sync vs async) is Architecture. This tree is
only the wire.

## Layout

```
docs/api/
├── README.md           # this file — how to grow the package
├── openapi.yaml        # sync HTTP — shared components + paths we have shipped
└── asyncapi.yaml       # async WebSocket — shared messages + channels we have shipped
```

Absent paths/channels are **not implemented** on the wire. Do not add empty stubs.

## Framework (already in place)

- **OpenAPI 3.0.3** root (the version the Go generator supports; see Technical design): `info`, localhost `servers`, shared `Error` / `ErrorBody` schemas,
  `problem+json`-style error responses. Paths grow under `paths:`.
- **AsyncAPI 3** root: `info`, localhost WebSocket `servers`, shared envelope schemas. Channels
  grow under `channels:`.

Same-host only (Architecture). No cluster auth in this package.

## Dropping in a sync endpoint

1. Confirm the operation exists in Conceptual (command or query).
2. Confirm Architecture treats it as **sync** (or add a stream under AsyncAPI instead).
3. Add the path (and any new schemas) to `openapi.yaml` — request/response bodies, status codes,
   reuse `$ref` to `#/components/schemas/Error` for failures.
4. Realise it in the server under Technical design (coordinator authority for mutations).
5. Do not document the path only in Technical prose.

## Dropping in an async channel

1. Confirm Architecture lists the need (board stream, agents stream, log follow, or session
   stream — or a justified new channel).
2. Add the channel and message payloads to `asyncapi.yaml`.
3. Realise subscription/publish in the server; catch-up remains sync snapshot + stream (or resume
   tokens if/when defined here).

## Conventions

- JSON request/response for HTTP; structured messages on WebSocket.
- Errors: HTTP uses `Error` schema; prefer stable `code` strings clients can switch on.
- Card ids: GUID strings; clients may send unique prefixes where Conceptual allows — wire fields
  stay full ids in resources unless a slice defines prefix resolution.
- Version the package via `info.version` when breaking wire; bump when adding required fields.

## Status

Shipped paths: **`GET /health`** (liveness and runtime detail — agent slots, Pi, logs,
store, registered projects and live session list `sessions`, each with required `project`, `board`, `model`, `busy`, `started_at` and `last_activity`; 503 when the store is unavailable), **`POST /projects`**
(register a project from its GitHub URL), **`POST /projects/inspect`** (read-only preflight of a
GitHub URL before registration: canonical `url`, `name`, `registered`, `main`, `harness`
(`valid`, `missing` or `invalid`) and non-null `errors`, with `project` present only when
registered; it probes `main` with `git ls-remote --heads` without cloning when `main` is
absent, reads `.ai-harness/harness.yaml` from an existing definition clone or a temporary clone
removed on every return, writes no store row, mirror or cache and never logs the raw URL;
400 `invalid_request` for malformed JSON or a blank url, 400 `invalid_url`, 502 `git_failed`,
500 `internal`, 503 `store_unavailable`, all error messages with URL credentials removed),
**`POST /projects/setup`** (start a cardless onboarding setup proposal for an
unregistered repository in a disposable workspace under
`workspaces/<owner>/<repo>/setup/<session-id>/` with the embedded harness skill outside the
clone; body `SetupStartRequest{url, preferences?}` with `SetupPreferences{board?, integration?,
commands?}` and `SetupCommands{test?, build?, lint?, format?}`, limited to 64 KiB and
strict-decoded with unknown fields rejected; returns 202 `SetupSession` in `running` state with
no proposal; 400 `invalid_request` or `invalid_url`, 409 `already_registered`, `no_main` or
`setup_in_progress`, 502 `git_failed` with URL credentials removed, 503 `store_unavailable`,
500 `internal`; never commits, pushes, registers or writes the store and never logs request
bodies),
**`GET /projects/setup/{id}`** (read a setup session: always includes UTC `started_at`,
`last_activity_at` and `activity` as a bounded oldest-first array (`[]` when none, at most 20
entries each with RFC3339 UTC `at` and `text` clipped to 160 runes), plus `phase`
(`preparing`, `proposing`, `validating`) only while `running`; states are `running` (no
proposal), `ready` with the validated `SetupProposal` carrying sorted full `.ai-harness/`
files and commands with static evidence, `failed` with only a fixed safe reason code in
`error` and the retained activity tail, or `applied` with `branch`, `commit` and
`compare_url`; terminal states omit `phase`, and activity is only phase notes plus safe
`tool <name>: <argument>` start lines, never assistant prose, tool results, retries, raw
events, logs or persisted state; 404 `unknown_setup`, 503 `store_unavailable`),
**`DELETE /projects/setup/{id}`** (cancel and clean a setup session in any state including
`applied`, removing its disposable setup and log directories and returning 204 with no body;
never deletes or modifies a remote branch; 404 `unknown_setup`, 500 `internal`, 503
`store_unavailable`),
**`POST /projects/setup/{id}/apply`** (no request body; publish a `ready` proposal to
`harness-setup-<session-id>` based on latest `origin/main` after detached-worktree revalidation,
returning 200 `SetupApplyResult{branch, commit, compare_url}`; repeated calls on `applied`
return the stored result without git, log or push; 404 `unknown_setup`, 409 `invalid_state` or
`main_changed`, 422 `invalid_proposal`, 502 `git_failed` with credentials removed, 503
`store_unavailable`, 500 `internal`; never writes `main`, force-pushes, merges or deletes a
remote branch, and leaves the session `ready` with a pending commit on git failure),
**`POST /projects/setup/{id}/finish`** (no request body; inspect latest `origin/main` in a
detached worktree and register the merged project through the existing registry, returning 200
`Project`; 404 `unknown_setup`, 409 `invalid_state` or `not_merged`, 400 `invalid_url`, 422
`not_a_harness_project` or `invalid_harness_config`, 502 `git_failed` with credentials removed,
503 `store_unavailable`, 500 `internal`; `not_merged` and invalid harness leave the session
`applied` so the operator can retry; never merges, re-pushes or writes `main`),
**`POST /projects/refresh?project=<owner/repo>`**
(pull and reload only that project's board definitions with `git pull --ff-only origin main`,
returning 204 with no body on success; 400 `invalid_request` when `project` is missing or
blank, 404 `unknown_project`, 502 `git_failed` with URL credentials removed from the message
and the previous definitions still serving, 503 `store_unavailable`; other projects and
workspaces are untouched), **`GET /boards`** (every project's boards in
priority order, with columns, WIP limits, a `full` flag, sub-columns, each column's `definition` (the column's description, action, gates, publish, rework and next), a declared `wait` with its `published` list, and the cards in each —
`CardRef`: title, priority, attempts, failed flag, the human step it awaits, the step it runs,
its facts, `depends_on` (as declared), `waiting_on` (dependencies not yet `closed`, or
unresolved, ambiguous or cyclic), required `waiting_reason` (the resolver's cycle path,
unknown or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting),
required nullable `parent` and required `children` summaries
(`CardSummary`: `id`, `title`, `board`, `column`, nullable `sub_column` and `position`; links
include cross-board and holding-column cards, and `children` is always an array), required
`waiting_to_start` (true only for a ready card held by a column's `wait.published` dependency
wait) and an optional compact `last_run` summary (absent when the card has never run; no summary, log or exit code) — plus the `draft`, `closed` and `stranded`
holding columns;
invalid boards carry their
errors; each board carries required `frozen` (server-owned freeze state, not board YAML, default
`true` when no state is stored), optional `project` and `board` filters, 404 when one matches
nothing; `seq` is the store seq the snapshot was read at),
**`GET /overview`** (the estate-wide aggregate snapshot: `seq`, the server's `thresholds`
(`moved_seconds`, `stalled_seconds`, `silent_seconds`), served `projects` in registry order
with each board's `columns`, `cards`, `seams`, `frozen`, `empty`, server-classified `activity`
enum (`working | needs_you | stalled | silent | frozen`), `last_activity_at` and
`oldest_in_flow`, cards with exactly one server-derived `verb` (`running |
waiting_on_dependency | waiting_for_seat | awaiting_human | failed | delivering`), required
`waiting_reason` (the resolver's cycle path, unknown or ambiguous ref, or `failed dependency
<id>` sentence; empty when not waiting) and a summary-only hover-peek `last_run` (never a card
body, run summary or log path), the
oldest-first `attention` rail, estate `seats`, the sorted `health` strip and each project's
`throughput` closed-today plus seven-day series; each column carries required `state`
(`blocked | human | waiting | ok | idle`; precedence `blocked > human > waiting > ok > idle`;
`waiting_for_seat` counts as `waiting` only for a `doing` card in a workable column, and empty or
queued/finished-only columns are `idle`); 503 `store_unavailable`),
**`POST /boards/freeze`** and **`POST /boards/resume`** (set board freeze state from optional
`BoardFreezeRequest{project?, board?}`; both fields target one served board, neither targets every
currently served board, and a partial pair is 400 `invalid_request`; the body is at most 64 KiB,
strict-decoded, and an empty body means `{}`; returns 200 `BoardFreezeResponse{boards}` where each
`BoardFreezeState` carries required `project`, `board`, `frozen` and `in_flight` agent-run count in
serving order; 400 `invalid_request`, 404 `unknown_project` or `unknown_board`, 503
`store_unavailable`; freeze/resume changes advance `seq`, emit a board snapshot on `/ws/board` and
wake the coordinator after commit without card events or report rows; a frozen board withholds new
agent starts and agent dispatches, never stops in-flight runs or blocks manual actions, and refuses
`restart` with 409 `board_frozen`),
**`POST /cards`** (create a draft card, or submit it straight away; optional top-level `parent`
card id or unique prefix is validated and linked), **`GET /cards/{ref}`**
(a card by id or unique prefix, with its rendered file, position, attempts, failed flag, the
step it is running, `waiting_on`, required `waiting_reason` (the resolver's cycle path, unknown
or ambiguous ref, or `failed dependency <id>` sentence; empty when not waiting), required
nullable `parent` and required `children` `CardSummary` summaries, required `waiting_to_start`,
and its last run — a card gate's check is a `gate` run with no log, its summary listing what is
unmet),
**`DELETE /cards/{ref}`** (delete a card in any column and its events: in one transaction it
deletes the card's `runs` and `card_events` rows, releases its workspace binding and frees its
slot, advances `seq` and notifies the project after commit; run log files under `runs/` remain
on disk, and deleting a parent unlinks its children (`parent_id` becomes `NULL`) rather than
deleting them, so open children survive; 204 with no body; 404 `card_not_found`; 409
`ambiguous_card`, `depended_on` (an open card depends on it), `landed` (any land run, whatever
its outcome) or `running` (a run is in flight); 503 `store_unavailable`),
**`GET /cards/{ref}/runs`** (the card's runs, newest first: `id`, `column`, `step`, `kind`,
`attempt`, `started_at`, `ended_at`, `outcome`, `exit_code`, `model` and `has_log` — no summary,
log path or log content; `[]` for a card with no runs),
**`PUT /cards/{ref}/content`** (replace a card's content, in draft or in the flow; `running`
while a command runs for it; `parent` is a reserved header key, so a content `parent` is
discarded with a note),
**`PUT /cards/{ref}/parent`** (set or clear the structural parent with `CardParentRequest`
`{parent}`, a card id or unique prefix or `null`/empty to clear; returns the updated card;
400 `invalid_request`, 404 `card_not_found` or `parent_not_found`, 409 `ambiguous_card`,
`ambiguous_parent`, `parent_other_project`, `parent_self` or `parent_cycle`, 503
`store_unavailable`),
**`POST /cards/{ref}/submit`** (move a draft to the bottom of its entry column's `ready`;
`column_full` when that column is at its WIP limit), **`POST /cards/{ref}/answer`** (pass
or fail the human step a card waits on, with a note and optional facts),
**`POST /cards/{ref}/reorder`** (top, up or down within its sub-column) and
**`POST /cards/{ref}/restart`** (restart a failed card; optional body `CardRestartRequest`:
`to` is `action` or `publish`, default `publish` — a card that failed in `done` clears `failed`
and its attempts in place so only the publish runs again, while `action` sends it back to its
column's `ready`, releasing workspace and slot — and `facts` are merged into the card; any
other failed card goes back to its column's `ready`, releasing workspace and slot; `not_failed`
otherwise; 409 `board_frozen` with `board frozen — resume the board first` while the board is
frozen), **`GET /agents`** (the agent slot pool, as `agents` in `/health`),
**`PUT /agents`** (resize the pool live and save it to `server.yaml`; lowering it burns down)
and **`GET /logs?card=|slot=|run=[&limit=][&format=]`** (the end of a card's current or latest
run log, or one run's log by id, at most 1 MiB; `format=transcript` returns an agent run's
`entries` with `format: "transcript"`, rebuilding an ended run's missing transcript from its saved
Pi events on first read and caching it on the run, and falls back to the text log with
`format: "text"` on a command, gate or land run), **`GET /report?project=&board=&from=&to=`**
(a read-only board card history for `[from, to)`: `project` and `board` are required, `from` and
`to` are RFC 3339 and default to the 30 days ending now, and `from` must be before `to`; the
reply carries the echoed UTC window, the board's column ids, `markers`, `draft_count` and each
included card's opening column at `from` (before any in-window event), reportable events
(`transition`, `rework`, `failed`, `restart`, `answer`) and runs started in the window; an
`answer` event carries its credential-redacted `note` (omitted for other kinds or an empty note),
each run carries its credential-redacted `summary`, and an interrupted run's `summary` is the
stored stop reason `server stopped before the run reported`; summaries and notes are redacted
line by line so URL and `@` credentials never leave the server; `draft_count` counts stored drafts
that never transitioned and were created before `to`, independent of card selection, without
adding drafts to `cards`; the reply never carries card bodies, logs, transcripts or exit codes;
`markers` is always an array of
`{sha, at, subject, paths}` for commits on `main` inside `[from, to)` touching the fixed
instruction areas `.ai-harness`, `.pi/skills` and `AGENTS.md`, with `at` the RFC 3339 UTC
committer time, `sha` the full hash, and `paths` in that fixed order and deduplicated; markers
come from the project's pull-only mirror after a per-request refresh, read without writing by
the read-only `CommitsTouching` git verb; a refresh or git failure keeps the cards, returns
`markers: []` and a redacted `markers_error` string that is omitted on success; 400
`invalid_request`, 404 `unknown_project` or `unknown_board`, 409 `ambiguous_board` or
`invalid_board`, 503 `store_unavailable`),
**`GET /session?project=&board=`** (a served board-keyed session named by `(project, board)`:
`project`, `board`, `live`, `busy`, model, branch, commit, ahead/behind, porcelain `files`, optional `context` and
timestamps; `live: false` and no git fields for a never-used board). All session endpoints
require both `project` and `board` query parameters: missing or blank is 400 `invalid_request`,
an unserved project is 404 `unknown_project`, and a board absent from the loaded board list or
not one clean path segment (`.`, `..` or a path separator) is 404 `unknown_board`. A removed or
renamed board stops its live session, closes its subscribers and rejects further operations
with 404 `unknown_board` while retaining its files; legacy `runs/<project>/session/` files are
untouched. **`POST /session/messages`** (send `text` with mode `prompt`, `steer` or
`follow_up`), **`POST /session/abort`** (stop that board's turn, leave Pi live),
**`POST /session/new`** (discard only that board's conversation and leave the workspace),
**`POST /session/reset`** (optional `branch`, default `main`: abort only that board's turn,
fetch, discard the tree and checkout `origin/<branch>` in that board's session workspace clone
`workspaces/<owner>/<repo>/session/<board>/` shared with the files API, 404 `unknown_branch` with
the tree untouched), **`POST /session/compact`** (ask Pi to compact its context) and
**`PUT /session/model`** (switch to a server-defined model name, 400 `unknown_model`; returns the
session status),
**`GET /session/tree?project=&board=&path=`** (one directory level of the same board's session
workspace clone at `workspaces/<owner>/<repo>/session/<board>/`, created or healed through
`EnsureBoard` before use: an empty non-clone directory is removed and re-cloned, while a
non-empty non-clone path fails with `ErrNotClone` and keeps its contents; `entries` of `name`, `path`,
`kind`, `size`, `git` and `ignored`; `.git` is never
listed and directories sort first, then names), **`GET /session/file?project=&board=&path=[&raw=1]`**
(`path`, `size`, `version` as the SHA-256 of the bytes, `binary`, `truncated` and at most 1 MiB
of `content`; `raw=1` streams the bytes with a sniffed content type, `nosniff`, HTML/SVG as
`text/plain` and inline disposition for images and PDFs), **`PUT /session/file?project=&board=&path=`**
(atomic write of `{content, base_version}` keeping the file mode, creating parents and
returning the new `version`; `base_version: ""` creates and refuses an existing file with 409
`file_exists`, a mismatch is 409 `stale_file` carrying the current version, and a symlink or
`.git` is 403 `forbidden_path`), **`GET /session/status?project=&board=`** (the workspace's porcelain
`entries`: `path`, `codes`, `renamed_from`) and **`GET /session/diff?project=&board=&path=`** (the
unified diff against `HEAD` for one path or the whole tree, untracked files diffed against
empty, capped at 1 MiB with `truncated`). A path escaping that board's session clone is 403
`forbidden_path`, a missing path or wrong kind is 404 `not_found`, an unserved project is
404 `unknown_project`, and an unserved board is 404 `unknown_board`.

**`POST /system/restart`** (restart and rebuild the harness from its source checkout; no request
body — the server never accepts paths, argv, shell text or request-body commands, and the
loopback Host/Origin guard refuses any bad Host or Origin with 403 `forbidden_origin`; the UI
proxy stamps the handshake headers `X-Harness-UI-PID`, `X-Harness-UI-Port` and
`X-Harness-UI-Addr` and overwrites any browser-supplied values; 202 returns `SystemRestart` with
`status` set to `restarting` and the `log` path, while 409 `restart_unavailable` means not a source
checkout, a missing/dead or malformed UI handshake or an invalid listener/port, 409
`restart_in_progress` means a restart is already running, and 500 `restart_failed` means the
detached updater could not be started).

Shipped AsyncAPI channels: **`/ws/board?project=&board=&since=`** (one board: a full snapshot
with required `frozen`, stamped with the store `seq`, whenever it changes after the client's
`GET /boards` snapshot at `since`, including freeze/resume changes; checked before the upgrade
with the REST error envelope; pinged every 30s; closed with 1001, 1008, 1011 or 1013 as
`asyncapi.yaml` describes), **`/ws/agents`** (the whole agent slot
pool on connect and on every change) and **`/ws/logs?card=|slot=|run=[&format=]`** (one run log
from its start as it grows in `log` messages carrying `format: "text"`, or an agent run's
transcript entries as `transcript` messages, then an `end` message with the outcome and a 1000
close), and **`/ws/session?project=&board=`** (a board session named by `(project, board)`: requires both
query parameters with 400 `invalid_request` when missing and 404 `unknown_project`/`unknown_board`
before upgrade; `status`, the bounded transcript as `entry` messages with `truncated` on the
first when older entries were dropped, then live `status` and `entry` updates; pinged every 30s;
closed with 1000, 1001, 1008 `board_gone`, 1011 or 1013 as `asyncapi.yaml` describes).

Also shipped: **`/ws/overview?since=`** (one estate-wide stream: a full `overview` snapshot
with required `seq` when it differs from the last one sent, or at once on connect when the
store has moved past `since`, never a diff or per-board/per-card message; checked before the
upgrade with 400 `invalid_request` for a missing or negative `since` and 503
`store_unavailable` when the first snapshot cannot be read; pinged every 30s and closed with
1001, 1011 or 1013, with no `board_gone` because the snapshot is estate-wide).
