---
id: 81b39ff4-c960-405e-a5ca-4baebd236b88
title: Talk to the project session in a Chat tab
board: build
template: story
priority: normal
created_by: human
created_at: "2026-12-23T13:50:56Z"
kind: improvement
estimate: l
pr_title: 'feat(ui): talk to the project session in a Chat tab'
depends_on:
  - 944b0556-f2ba-4b9e-85e9-3b0dff3f1ed3
  - 45756f59-4e75-41f6-bedc-e2c129296f53
facts:
  branch: card/talk-to-the-project-session-in-a-chat-ta-81b39ff4
---

## Scope

Builds on: card 944b0556 (session API and `/ws/session` stream) and card 45756f59 (project
panel and tab model); the console renderer for transcript entries (card 9ec76ff4) is already
on `main`.

The conversation itself (`docs/ui-ux.md` **Project panel → Chat**). It must feel high quality:
fast, legible, never losing what you typed.

After this card:

- **Chat is a permanent tab**, first in the strip, not closable (only the panel closes). "Focus
  chat" (palette row and a shortcut, `⌘L` / `Ctrl-L`) opens the panel on it.
- **Transcript** renders the session's transcript entries with the console renderer from card
  9ec76ff4: user messages as right-aligned quiet bubbles, assistant text as markdown, thinking
  collapsed, tool rows with expandable output, notes/errors as system rows. Streaming: entries
  append incrementally; follow mode sticks to the bottom, "jump to latest" appears when scrolled
  up. Catch-up on connect from the stream's bounded history, with a quiet "earlier messages not
  shown" when truncated.
- **Composer**: multiline, `Enter` sends, `Shift-Enter` newline, history recall with `↑` on an
  empty composer. The draft is kept per project across reloads (`localStorage`) and never lost on
  a failed send (inline error, text stays). While Pi is busy the primary button is **Stop**
  (`POST /session/abort`) and sending again is offered as **Steer** (default) with a toggle for
  **Queue** (follow-up).
- **Slash commands** with an inline completion menu: `/new` (confirm: "discard this
  conversation?"), `/reset [branch]` (confirm listing the dirty count from `status.dirty` and,
  once file tabs exist in card 87ec26a9, unsaved file buffers — this card uses the existing
  discard guard), `/model` (menu of server-defined model names from `GET /health` `models`),
  `/compact`. Unknown commands show an inline hint, not a Pi message.
- **Context chip** above the composer: the selected card (board focus or the active card tab)
  and the active file tab when there is one; each removable; sent as `context` on the message.
- **Header strip** inside the tab: model, branch, dirty count, context usage (from `status`),
  live/idle state.
- **Background cue**: when Chat is not the active tab, its tab shows pine breath while Pi is
  working and an ochre dot when Pi has replied since you last looked; cleared on focus.
- Logic in tested modules (`ui/src/chat.js` for composer state, slash parsing, history,
  steer/queue/stop decisions, unread cue and chat-row rendering; `ui/src/session.js` for
  status → view model; `ui/src/keys.js`/`ui/src/palette.js`/`ui/src/tabs.js` for the tab kind
  and focus action). `main.js` wires the socket and DOM. New API calls go through `ui/src/api.js`.

One correction to the author's assumptions, verified against the code: `GET /health` has **no
`models` field today** (`docs/api/openapi.yaml` `Health` schema; `internal/runtime/snapshot.go`
`Health()`), and card 944b0556 adds only a `sessions` list to health. The `/model` menu needs a
data source, so this card adds `Health.models` (a small API/runtime slice, node A).

Out of scope: `@file` / `@card` mention autocomplete and the header session seat (card
f10a9e78); files UI and file tabs (card 87ec26a9).

## Context

- Wire (after card 944b0556): `GET /session`, `POST /session/messages` `{text, mode?, context?}`
  (202), `POST /session/abort|new|compact`, `POST /session/reset {branch?}`,
  `PUT /session/model {model}`, and `WS /ws/session?project=` which sends `status` at once, then
  bounded transcript `entry` messages (first replayed entry carries `truncated: true`), then live
  `entry`/`status`. `status` fields: `project`, `live`, `busy`, `model`, `branch`, `commit`,
  `ahead`, `behind`, `dirty`, `files`, `context` (usage, when live), `started_at`,
  `last_activity`. Errors map to `unknown_project` 404, `project_removed` 409, `unknown_model`
  400, `unknown_branch` 404, `invalid_request` 400, `store_unavailable` 503.
- Renderer already on `main`: `ui/src/transcript.js` `entryHTML` / `transcriptHTML` /
  `nearBottom` (card 9ec76ff4). It has **no `user` kind** — its kinds are
  `text, thinking, tool, retry, error, settled, stderr, note` — and the runner transcript
  (`internal/runner/render.go`, `api.TranscriptEntry` in `docs/api/openapi.yaml`) records only
  Pi's output. User turns are therefore rendered by the UI from local send state, not the stream.
- Tab model (card 45756f59, still in plan): `ui/src/tabs.js` (open/focus/close/reorder/restore
  with "kinds" so Chat can be added without reshaping it) and `ui/src/panel.js`
  (open/width/clamp/persist). This card adds the `chat` kind on that seam.
- Keyboard: `ui/src/keys.js` is the single binding table feeding both `keyAction` and the `?`
  overlay; `main.js` suppresses global keys in a textarea except `Escape`. `ui/src/palette.js`
  `ACTIONS` is where a "Focus chat" row belongs.
- API client: `ui/src/api.js` `api()` wraps fetch/JSON/error; `wsURL(path)` builds the WebSocket
  URL. `ui/src/edits.js` exports the discard `guard` and `setAsk`; `ui/src/confirm.js` exports
  `confirmHTML`/`confirmSpec` for in-app dialogs.
- Health: `internal/runtime/snapshot.go` `Snapshot.Health()` builds `api.Health`;
  `serverconfig.Config.ModelNames()` (`internal/serverconfig/serverconfig.go`) returns the sorted
  configured names. `cmd/server/main.go` loads `cfg` and already passes it to
  `svc.SetServerConfig(cfg)` but never to the snapshot.
- Docs: `docs/ui-ux.md` **Project panel → Chat**, **Keyboard**, **Implementation notes**;
  `docs/technical-design.md` **Browser safety** module list. Conceptual invariant 20 and
  ADR-0009 already bind the session; this card is presentation only.
- Coverage: 100% lines/functions for `ui/` (`ui/bunfig.toml` ignores only `src/main.js`,
  `src/mermaid-entry.js`, `server.ts`); Go held to 100% statements by
  `./scripts/check-coverage.sh`.

## Solution

**What is true after.** The served project's panel has a permanent, non-closable Chat tab as its
first tab. The operator holds one conversation per project over 944b0556's session wire: a
multiline composer with per-project draft persistence and history, stop/steer/queue while Pi is
busy, `/new`/`/reset`/`/model`/`/compact` slash commands with an inline menu, a removable context
chip, a header strip of session facts, a streamed transcript that reuses the run console
renderer, and a background unread/working cue. All decisions are pure functions in tested
modules; `main.js` only owns sockets and DOM injection.

**Node A — the `/model` data source.** Add `models` to `GET /health`:

- `docs/api/openapi.yaml`: `Health` gains `models: {type: array, items: {type: string}}` with a
  description (sorted `server.yaml` model names; empty when none). Do **not** add it to
  `required` (additive). Run `go generate ./api`.
- `internal/runtime/snapshot.go`: `Snapshot` gains `models []string`; add
  `func (s *Snapshot) SetModels(models []string)` (mutex-guarded, copies the slice); `Health()`
  sets `Models: s.models`.
- `cmd/server/main.go`: after `cfg` loads, call `snap.SetModels(cfg.ModelNames())`.
- Tests: `internal/runtime/snapshot_test.go` `TestHealth_Models` (unset → empty; set → the exact
  sorted slice); `cmd/server/main_test.go` extend the health assertion in
  `TestRun_ReposRegisteredAndServed` to assert `snap.Models` is the configured list.

**Node B — session client and view model.**

- `ui/src/api.js`: add thin wrappers over `api()` — `health()`, `sessionStatus(project)`,
  `sessionSend(project, body)`, `sessionAbort(project)`, `sessionNew(project)`,
  `sessionCompact(project)`, `sessionReset(project, branch)`, `sessionModel(project, model)`.
- `ui/src/session.js` (new): `sessionViewModel(status)` → `{model, branch, dirty, live, busy,
  context, startedAt, lastActivity}` with empty defaults for absent fields; `sessionModels(health)`
  → `health?.models ?? []`. Test `ui/test/session.test.ts`.

**Node C — composer and slash model.** `ui/src/chat.js` (new), pure:

- Draft: `draftKey(project)`, `loadDraft(project, storage)`, `saveDraft(project, text, storage)`
  (`storage` injected; `main.js` passes `localStorage`).
- Slash: `parseSlash(text)` → `{command, arg}` for `/new`, `/reset`, `/model`, `/compact`, else
  `{unknown: name}`; `slashCompletions(query, models)` → the inline menu rows.
- Composer: `composerMode(busy)` → `{primary, secondary}` — idle `primary: "send"`,
  `secondary: null`; busy `primary: "stop"`, `secondary: "steer"` (queue is a toggle the caller
  keeps); `messageBody(text, {mode, context})` → the `POST /session/messages` body.
- History: `historyPush(list, text, limit)` and `historyRecall(list, cursor)` with clamping at
  both ends.
- Unread: `unreadCue({working, replied})` → `"working" | "replied" | null`.
Test `ui/test/chat.test.ts`.

**Node D — chat rows and follow.** In `ui/src/chat.js`: `chatEntryHTML(entry, opts)` renders
`entry.kind === "user"` as a right-aligned quiet bubble (the operator's own sent message, stored
locally) and delegates every other kind to `entryHTML(entry, opts)` from `ui/src/transcript.js`
(reuse, not fork). `truncatedRow()` returns the quiet "earlier messages not shown" row shown when
the stream's first replayed entry carries `truncated: true`. Follow reuses `nearBottom` from
`transcript.js`. Test in `ui/test/chat.test.ts`.

**Node E — tab kind and focus action.**

- `ui/src/tabs.js` (from 45756f59): register the `chat` kind — `{kind: "chat", pinned: true,
  closable: false}`, always first in the strip, focusable via `tabs.focus("chat")`; `panel.open`
  reopens the panel on it.
- `ui/src/keys.js`: add `{action: "focus-chat", label: "Focus chat", display: "⌘L / Ctrl-L",
  bindings: [{key: "l", mod: true}]}`; `keyAction` returns `"focus-chat"` for `mod+l` while plain
  `l` stays "next column".
- `ui/src/palette.js`: add a "Focus chat" row to `ACTIONS`.
Tests: extend `tabs`/`panel` tests (or a pure `chatTab` helper in `tabs.js`), `keys.test.ts`,
`palette.test.ts`.

**Node F — wiring and style.** `ui/src/main.js` (coverage-exempt): fetch `GET /health` for
`models`; open `/ws/session?project=` when Chat is active (one socket, owned while the tab is
active, following the run-log pattern); apply `status` through `sessionViewModel` and entries
through `chatEntryHTML`; wire Enter/Shift-Enter/↑ history in the composer; dispatch
send/stop/steer/queue and slash commands (confirm `/new` and `/reset` through
`confirmSpec` + the `edits.js` discard guard); render the context chip and header strip; apply
the background cue from `unreadCue`; persist/reload the draft. `ui/public/index.html` and
`ui/public/style.css` add the chat DOM and tokens (right-aligned user bubble, quiet system rows,
follow/jump control, working/replied cue colours); `ui/test/style.test.ts` pins the new tokens.

**Why not the alternatives** (see Approach).

**Logging.** No new server state change and therefore no new log records; the only Go change is
the additive read-only `Health.models` field. Prompt text and card content stay out of any log.

## Approach

**Staging.** Node A first so `/model` has a data source; then the pure modules (B, C, D, E), each
with its test suite green; then the coverage-exempt wiring (F); then docs (G). Each node is one
conventional commit carrying `Card: 81b39ff4-c960-405e-a5ca-4baebd236b88`.

**Tests that lock the claims.**

- Go: `snapshot_test.go` `TestHealth_Models` (empty + set + sorted); `main_test.go` health
  assertion; error paths already exercised by the existing `Health_*` tests stay green. 100%
  statements.
- `session.test.ts`: `sessionViewModel` with a full status, a minimal status, missing
  timestamps/fields; `sessionModels` empty and populated.
- `chat.test.ts`: `parseSlash` for each command, `/reset branch` arg, unknown command, empty
  text; `slashCompletions` empty models and matching; `composerMode` idle vs busy; `messageBody`
  with steer/queue and with/without context; `historyPush`/`historyRecall` clamp at both ends and
  the boundary; `unreadCue` all three states; `chatEntryHTML` user bubble vs delegation to
  `entryHTML` vs empty entry; `truncatedRow`.
- `keys.test.ts`: `mod+l` → `focus-chat`, plain `l` still `next-column`, `?` overlay row
  generated. `palette.test.ts`: Focus chat row present and queryable. `tabs`/`panel` tests: chat
  kind is pinned, non-closable and first. `api.test.ts`: each `session*` wrapper success and
  non-OK/error path.
- `style.test.ts`: the new tokens and the no-raw-colour scan still pass.

**Rejected alternatives (one line each).**

- Deriving the `/model` menu from `status.model`: it exposes only the current model, not the
  server's defined names, so it cannot populate a menu.
- Forking a chat renderer: `chatEntryHTML` delegates to `entryHTML`, keeping the run console
  renderer the single source.
- Expecting the session stream to carry user turns: the runner transcript schema
  (`api.TranscriptEntry`, `internal/runner/render.go`) records only Pi's output, so user bubbles
  are rendered from local send state.
- Putting composer/slash logic in `main.js`: it is coverage-exempt; the logic must live in
  `chat.js` to stay at 100%.

**Dependencies:** kept 944b0556 (session wire) and 45756f59 (panel/tabs) exactly as the author
listed; no additions or drops. 9ec76ff4 (console renderer) is already on `main`, so it appears in
`Builds on:` only and is not listed in `depends_on`.

## Task graph

```mermaid
flowchart TD
    A["feat(api): expose configured model names in GET /health"] --> C["feat(ui): add the chat composer and slash command model"]
    C --> D["feat(ui): render chat transcript rows and the follow model"]
    B["feat(ui): add the session status view model and API client"] --> F["feat(ui): wire the chat tab socket, composer and cue into main.js"]
    C --> F
    D --> F
    E["feat(ui): add the chat tab kind and focus-chat action"] --> F
    F --> G["docs(ui-ux): record the shipped Chat tab and its shortcuts"]
```

## Tasks

- [x] feat(api): expose configured model names in GET /health
- [x] feat(ui): add the session status view model and API client
- [x] feat(ui): add the chat composer and slash command model
- [x] feat(ui): render chat transcript rows and the follow model
- [x] feat(ui): add the chat tab kind and focus-chat action
- [x] feat(ui): wire the chat tab socket, composer and cue into main.js
- [x] docs(ui-ux): record the shipped Chat tab and its shortcuts

## Acceptance criteria

- `./scripts/check-coverage.sh` passes at 100% (Go statements and `ui/` lines/functions).
- `GET /health` returns `models` as the sorted `server.yaml` model names, empty when none, and
  the addition is covered by `TestHealth_Models` and the `cmd/server` health test.
- Chat is the first tab, pinned and not closable; `⌘L`/`Ctrl-L` and the palette "Focus chat" row
  open the panel on it.
- Composer: `Enter` sends, `Shift-Enter` inserts a newline, `↑` on an empty composer recalls
  history; the draft survives reload and a failed send (inline error, text stays).
- While busy, the primary action is Stop (`POST /session/abort`) and sending again is Steer by
  default with a Queue (follow-up) toggle; the sent body carries the correct `mode`.
- `/new`, `/reset [branch]`, `/model`, `/compact` appear in an inline completion menu; `/model`
  lists `Health.models`; an unknown command shows an inline hint and never a Pi message; `/reset`
  confirms through the discard guard and shows the dirty count.
- The transcript renders user messages as right-aligned bubbles and assistant text/thinking/tool/
  note/error entries through the run console renderer; follow sticks to the bottom, "jump to
  latest" appears when scrolled up, and a truncated catch-up shows "earlier messages not shown".
- The context chip shows the selected card and active file tab, is removable, and is sent as
  `context` on the message; the header strip shows model, branch, dirty count, context usage and
  live/idle state; the background tab shows the working/replied cue and clears it on focus.
- `docs/ui-ux.md` (Project panel → Chat, Keyboard, Implementation notes) and
  `docs/technical-design.md` (Browser safety module list) reflect the shipped Chat tab; no other
  spec section changes.

## Risks

- **Dependency drift (45756f59).** The tab/panel seam is still in plan; this card targets its
  declared `tabs.js`/`panel.js` contract (kinds, pinned, closable, first-in-strip). If it ships a
  different shape, node E must reconcile at build time. Release should confirm 45756f59's plan
  first.
- **Wire drift (944b0556).** The session wire is released but not landed; nodes B and D name the
  shapes from its Solution (`status.context`, `busy`, `truncated`). The builder must read the
  landed `docs/api/openapi.yaml`/`asyncapi.yaml` before implementing B/D and adjust only field
  names, not the design.
- **`Health.models` is new.** The author's Scope assumed `GET /health` models existed; it does
  not. Node A adds it. If another session card later adds the same field, `openapi.yaml` /
  `api.gen.go` will conflict; regenerate, never hand-edit `api.gen.go`.
- **User turns are not replayed.** The runner transcript has no user kind, so a reload shows
  Pi's side of the conversation only; the draft is the only persisted typed state. Full
  client-side chat-history persistence is a follow-up if wanted.
- **Size.** Seven nodes, at the top of the single-slice budget. If the human wants it smaller,
  node A (the Go wire addition) is the natural split into its own card.
- **No spec-behaviour change.** Conceptual invariant 20 and ADR-0009 already bind the session and
  this card is presentation only, so Conceptual/Architecture must not change; if the build drifts
  into session semantics, spec-spine must move first.
- **Coverage trap.** `main.js` is exempt; the plan keeps decisions in `chat.js`/`session.js`/
  `keys.js`/`palette.js`/`tabs.js` so the 100% threshold is met by tested modules, not by pushing
  logic into the exempt file.

## Work log
- Resolved merge conflicts after rebasing onto main.
- Fixed duplicate declarations in `ui/src/main.js` from messy rebase.
- Verified tests and coverage.

## Review

## Quality

- [x] Matches the Solution and Task graph; no extra scope
- [x] Tests prove the claim, including error paths
- [x] Spec spine (Conceptual / Architecture / Technical / API) is consistent with the code
- [x] No credentials or card content in logs
- [x] Commits are small, conventional, and carry `Card: <guid>`
