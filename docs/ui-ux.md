# Web UI / UX

Proposed. This is **presentation**: how the web client shows the API. It does not
change the conceptual model, the architecture, or the wire. The spine still says
clients hold no business logic; every mutation is an API call
([conceptual design](conceptual-design.md)).

The CLI and a future native client are out of scope here. They share operations,
not chrome.

## Purpose

The web app is the operator's room: a live board of cards, the agent pool, the
human commands (submit, answer, restart, reorder), and a **board session**
beside the board (chat, files, card tabs). Today the board works. It also
looks like GitHub's developer chrome was pasted onto a Kanban. The target is
the opposite of that: a **WOW**, Scandinavian, sophisticated surface — calm
paper, one accent used as meaning, icons as a second language — that is
**data-driven, AI-native, and visually rich**. The board stays on screen;
the panel is optional and closable.

This document:

1. Audits what shipped (`ui/public/style.css`, `ui/src/html.js`, `ui/src/main.js`).
2. Records what the best boards actually do, from first-party sources.
3. Sets a visual and interaction language for *this* product, which is not
   Jira, not Trello, and not Linear — including the **project panel** to the
   right of the board (chat, files, card tabs). The panel is not shipped;
   **Project panel** is the north star.

## Three qualities

These are product requirements on the presentation, not a mood. They change
the face of the board. They do not change the chrome: linen, pine, receding
header, no Primer, no Monday rainbow.

**Data-driven.** The view is a function of the board snapshot and the card.
Column chrome comes from `action.type`, `wip`, gate count, `full` — never from
a hardcoded "plan is blue". Card chrome comes from `facts`, `running`,
`awaiting`, `last_run`, `depends_on`, `waiting_on`, `waiting_reason`, and the card body (task
graph, checklists), plus `waiting_to_start` for the ready-card dependency cue. Unknown fact keys still render, as a generic chip; known
shapes (`branch`, `sha`, a URL) have a visual. Configuration text (`publish:
keep`, the gate id list) is not standing copy. If the snapshot does not carry
a field the face needs, the [API package](api/) changes first — see
**Implementation notes**.

**AI-native.** Agents are the default actors. The human is the releaser, the
answerer, the exception handler, and the person talking to the **board
session** — a dedicated Pi for the selected board, not a board slot. A card in
`doing` with a run in flight is a *studio*, not a ticket that happens to be
blue: live elapsed, model, the step it is on, a ribbon of the log, interrupt
within reach. The pool is seats of presence, not a count. The session is a
conversation in the selected board's own checkout, with the board still visible.
Linear and Jira are human-coordination tools with optional automation; this
board is the other way around.

**Visually rich.** Richness is the work showing through, the Josef Frank
exception made structural: diagrams, evidence, live ink, and relationship
threads on a calm field — not more badges and not Unsplash. A plan card's
cover is its task graph. A running card's cover is the log breathing. A
landed card's cover is the short sha. Empty ready cards stay quiet; life is
allowed to be dense.

The earlier "title + one glyph, everything else waits" rule is **withdrawn**.
It was the right critique of badge-soup and the wrong brief for this product.

## This board is not a ticket tracker

Colour and icons encode **pipeline state**, not generic priority/assignee/label.

A column is an action + gates + optional publish, with a WIP limit and four
sub-columns (`ready`, `doing`, `done`, `published`). Cards are allocated to
**agent slots**. Humans answer at `human` steps. Facts, run logs, and the
card's own diagrams *are* the picture.

| What the eye should answer | How |
|---|---|
| Where is life? | Hero cards in `doing`: pine wash, breath, log ribbon, model |
| What needs *me*? | Human-awaiting as tide, with the step name and a Pass within reach |
| What is stuck? | Failed as rust plus the `last_run` summary line, not a `failed` chip |
| What is the evidence? | Fact vocabulary on the card (`branch`, `sha`, …); never JSON on the face |
| How is the work shaped? | Task-graph / mermaid thumbnail when the body has one |
| Who depends on whom? | Passively-drawn SVG threads: pine when satisfied, ochre while waiting, end-caps for off-board targets |
| Can this column take more? | WIP as a vessel fill (`2 / 3`), not a `full` badge |
| What is this column *for*? | Icon from `action.type`; gate count, not the gate id list |

## Current experience

Audited against the running UI (loopback, December 2026) and the source.

### It is GitHub Primer

`ui/public/style.css` is a hand-copied Primer light theme. Hex values match
[Primer color primitives](https://primer.style/product/primitives/color/)
almost 1:1:

| Ours | Primer token | Hex |
|---|---|---|
| `body` background | `--bgColor-inset` / `--bgColor-muted` | `#f6f8fa` |
| `body` / title text | `--fgColor-default` | `#1f2328` |
| Header | `--bgColor-emphasis` | `#24292f` (we use this) |
| Borders, buttons | `--borderColor-default` | `#d0d7de` / `#d1d9e0` |
| Primary button | `--button-primary-bgColor-rest` | `#1f883d` |
| Danger | `--bgColor-danger-emphasis` | `#cf222e` |
| Running / accent | `--fgColor-accent` | `#0969da` |
| Awaiting | `--bgColor-attention-muted` | `#fff8c5` / `#bf8700` |
| Failed left rail | `--fgColor-danger` | `#cf222e` |
| Published rail | `--fgColor-done` | `#8250df` |
| Tab underline | Primer coral | `#fd8c73` |
| Card flash | `--bgColor-attention-muted` | `#fff8c5` |

Card markdown is [github-markdown-css](https://www.npmjs.com/package/github-markdown-css)
(`github-markdown-light.css` copied at bundle time). Type is the system UI
stack (`-apple-system, BlinkMacSystemFont, "Segoe UI"`). Icons are Unicode
substitutes (`○ ◐ ✓ ⇪ ▶ ⚙ ⟳ ✕ ⇈ ↑ ↓`).

That is why it reads as a backend engineer wrote it: it *is* GitHub's
developer aesthetic, including the inverse header, the green primary, the
red danger, and the issue-page drawer.

### Surfaces

- **Header.** 44px, dark, crowded: the `ai-harness` wordmark, which is a two-state **Board ⇄ Overview** toggle reflecting the current surface and switching surfaces on click, carries an always-visible compact live glyph (needs-you card count, boards working and an estate-health warning mark; see **Overview**), and sits beside a custom board picker trigger
  (`#board-select` button with `aria-haspopup="dialog"`, `aria-expanded` and
  `aria-controls="board-popover"`) showing `owner/repo · board` plus a
  `● Active` or `⏸ Frozen` status cue, a `live`/`offline` pill, agent slots as
  grey/blue chips (`#0 d69ee884 running 1m 32s`). The trigger sizes itself to
  its longest `owner/repo · board` option (or the `No boards served for
  <project>.` placeholder) plus the status cue, never truncates the label,
  stays on one line, and remeasures when the options or the Schibsted Grotesk
  web font change. The popover groups boards by project in serving order and
  closes on Escape or outside pointerdown, restoring focus to the trigger or
  the toggled row after a repaint. The header never clips it (`overflow: visible`):
  an `overflow: hidden` header swallows the popover, leaving every row unclickable.
- **Board picker and freeze cues.** The header trigger shows `owner/repo · board` with a
  `● Active` or `⏸ Frozen` status cue and opens a grouped `role="dialog"` popover
  (`boardPopoverHTML`): each project is a labelled group whose rows select the board and
  toggle **Freeze** / **Resume**, and the footer offers **Freeze all boards** and
  **Resume all boards**. A placeholder target renders the disabled `No boards served for
  <project>.` row before the groups while other boards remain selectable. While a request
  is in flight the controls are disabled; the popover closes on outside pointerdown or
  Escape and focus returns to the toggled row after the repaint. A frozen board shows the
  in-flow `#board-banner` with the exact copy
  `Frozen — no new agent work starts. Command and human steps still run.`; an active board
  hides the banner. Freezing never blocks
  board or card controls: human steps still run, and a server refusal on a frozen board
  shows its message in the notice area. Ready cards in frozen agent-action columns carry
  the quiet `Waiting — board frozen` cue. The command palette exposes **Freeze this board**,
  **Resume this board**, **Freeze all boards** and **Resume all boards** after **Toggle
  navigator**.
- **Board.** Horizontal row of 296px wells on `--canvas`. Holding columns
  (draft, stranded) are dashed; closed cards are not a board column and live in
  the panel's pinned Closed tab. A pipeline column header is a gauge,
  not a config dump: a display name derived from the column id, the action
  mark, entry and land icons, and `occupied / wip` in tabular figures
  (`2 / ∞` when unlimited). A quiet pine-soft wash behind the header tracks
  occupancy through `--fill`; at the limit the fraction turns rust and the
  well darkens a step. Gate count and names, the action word and the publish
  rule remain a focusable `.cpop` peek on hover or focus, not standing copy;
  the full rules live in the column info popover opened by the header's
  `info` button.
- **Sub-columns.** Cues, not labelled bands: a compact header stepper carries
  the state icons with counts (ready `circle`, doing `circle-dot`, done
  `check`, published `upload`), and only non-empty groups render in the body,
  in flow order, separated by a hairline and keeping their per-state left
  rail. Empty groups collapse rather than rendering band sentences.
- **Cards.** Derived faces per sub-column (`ui/src/card.js` + `html.js`):
  every face leads its title with the ochre priority dot iff high;
  ready/holding compact (title, dependency count); a ready card whose
  `waiting_to_start` is true carries the quiet `.cue.waiting-deps` line
  `Waiting — dependencies unpublished` (same quiet style as the frozen cue);
  doing hero (pine edge, model · step · live elapsed, `×n` past attempt 1);
  a doing card whose latest run is `unavailable` stays compact with the ochre
  unplug mark and `Waiting for model` until the coordinator retries it;
  done/published evidence (state icon + fact gems); failed (rust edge,
  `outcome · step`, `×n` past attempts 1, facts); awaiting (tide edge, hand
  icon + step display name). A doing card carries one `.cover` shell under
  its meta line (`ui/src/covers.js`): the body's `## Task graph` mermaid
  thumbnail and `n / m` ticked Tasks, fetched with `GET /cards/{id}` once
  while doing and rendered quietly (an unparseable diagram leaves no cover),
  plus while running a muted mono ribbon of the latest log line followed
  over `WS /ws/logs` and updated in place from a bounded buffer. Leaving
  doing closes the stream and drops the body cache; ready/done cards fetch
  and subscribe to nothing. The short UUID and tag pile are gone; id stays in
  the card tab and on `data-id`. Selected = 2px pine outline. Hover = a grey
  shadow. Move = flash. Cards are focusable (`tabindex="0"`); hovering or
  focusing one draws dependency **threads** in a passive `#threads` SVG overlay:
  pine to closed dependencies and satisfied blockers, ochre to open ones, from
  either direction. A dependency that is off-screen or unresolved becomes a
  small stacked end-cap on the card's right edge with its `title · position`
  (or `unknown <short>`) on hover. The overlay never intercepts clicks, and
  redraws on board pushes, hover/focus, scroll and resize. A held ready
  card's `Waiting — dependencies unpublished` cue does not change the
  dependency count or the threads.
- **Project panel and card tabs.** The board stays left; a resizable panel
  sits right as a flex sibling (never an overlay): a drag handle clamps it to
  360px–60% of the viewport, and a header button, `⌘\` / `Ctrl-\` or the
  palette row "Toggle panel" closes and opens it. Closing pauses nothing and
  keeps tabs and unsaved edits; reopening restores width, tabs and the active
  tab. State (`open`, `width`, tab ids, active tab) persists per project in
  `localStorage`; tabs for cards that no longer exist are dropped quietly. The
  strip shows icon + label, × close, middle-click close, drag reorder and
  overflow scrolling; re-opening an open card focuses its tab. Closing a tab
  with unsaved edits runs the discard guard (`#dlg-confirm`). Opening the panel
  never compacts the board: columns keep their 296px width and full contents
  (empty columns stay shown) while `main#board` scrolls horizontally beneath
  the floating `#zoom` control. The command palette's **Open Report** action opens
  the report as a full-width work-area view replacing the board, not a panel
  body; opening Report creates no panel tab and leaves the panel's open state,
  active tab and drafts untouched, the panel may remain open beside it, and
  **Show board**, **Back to board** or Escape restores the board's scroll and zoom. Family
  chips sit in the child card's header and in the card's Family block; a closed
  card's family chip opens its card tab, and a chip for a card on another board switches
  `#board-select` and the board stream first before opening the tab. Each card tab holds the card face: header (title with `.prio`
  ochre dot iff high, a receding `Column · Subcolumn · template` meta line
  with the sub-column state icon and a copyable full id, and icon actions
  with `title`/`aria-label`: submit `send` (draft only), delete `trash-2`
  (**Delete card**, every card except while running or with land history), restart
  `rotate-ccw`, reorder `chevrons-up`/`arrow-up`/`arrow-down`, refresh
  `refresh-cw`), a clickable parent chip under the meta line when the card has
  a parent (`parent · <short id> · <title>`), a now strip while running (`step
  · model · elapsed` and a 3-line live log tail) or awaiting (hand icon, step
  name, Pass/Fail that open the answer dialog; failed cards leave it to
  Evidence), Evidence (fact vocabulary with full values and copy for
  branch/sha, last-run outcome and `×N` attempts), the dependency/family block
  `#d-deps` above the sub-tab strip (with the escaped required `waiting_reason` above the Waiting on
  list when non-empty, and the resolver's cycle path, unknown/ambiguous ref or `failed dependency
  <id>` sentence; empty when not waiting), and content sub-tabs derived from the
  card's `template_views`: one tab per declared view labelled from `view.label`,
  each rendering only the `##` body sections that view names, in view order,
  through the existing markdown/Mermaid path with escaped labels and headings,
  followed by the fixed Edit (raw file) / Log (full follow of the selected run:
  structured transcript for agent runs, ANSI terminal text for command/land
  runs, thinking/tool-result filters, follow / jump-to-live) / Raw
  (`JSON.stringify`) tabs. A card with no usable `template_views` (missing,
  empty or malformed) renders one `Card` tab with every `##` body section in
  card order. This repo's story template renders `Brief`, `Plan` and `Review`
  view tabs, and its idea template renders `Shape` and `Refine` view tabs.
  `#d-deps` stays outside every pane and visible on every tab; a
  stale saved sub-tab that is not in the card's current tabs resolves to the
  first current tab. Only the active tab holds a log socket; the studio
  sheet and `#scrim` are retired, and `Escape` closes overlays and dialogs
  only. The frontmatter table is gone. New card is a modal that asks
  for a template name and a markdown body.
- **Restart and rebuild.** The command palette lists **Restart and rebuild harness**
  (hint `pull, build, restart`) immediately after **Show board** and before quick
  open, searchable by `restart`, `rebuild` or `harness`. Choosing it closes the palette
  and opens the in-app confirmation with title **Restart and rebuild harness**, message
  **Stop the harness, pull, rebuild and start it again? Running cards and board sessions
  will be interrupted.**, danger button **Restart and rebuild** and Cancel;
  cancel leaves the app running. Confirming posts `POST /api/system/restart`; a refusal
  shows an inline error notice and leaves the board live. On acceptance the
  `#restart-overlay` (`role="alertdialog"`, `aria-modal="true"`, `hidden` until needed)
  covers the viewport on the scrim above dialogs and cannot be dismissed by Escape or
  an outside click. While the old server still answers it shows title **Restarting
  harness…** and detail **Waiting for the harness to stop.**; after an observed outage
  it shows **Restarting harness…** / **Pulling, rebuilding and starting the harness.**,
  with `Restart log: <path>` from the accepted reply. It closes the board, agents and
  board session sockets and suppresses reconnect notices while restarting, polls `/health`
  every 2s, requires the outage before a healthy reply, then reloads once. After 5m
  without recovery it shows **Harness did not come back** / **Check the restart log,
  then reload.** with a manual **Reload** button and stops polling. Reloaded assets
  come from the no-store UI responses.
- **Reload board definitions.** The command palette lists **Reload board definitions**
  (hint `pull and reload`) immediately after **Restart and rebuild harness** and before quick open,
  searchable by `reload`, `board` or `definitions`. Choosing it closes the palette and
  posts `POST /api/projects/refresh?project=<owner/repo>` for the current project, then fetches
  `/boards?project=<owner/repo>` only. A pull or fetch failure shows the inline error notice
  and leaves the board, selector and workspace untouched; no success notice is shown. When the
  current board is still served the selector entries update in place and the board re-renders
  through the snapshot/stream path without calling `selectBoard`, preserving the active card
  tab, edit text, panel width/open state, tab strip, view mode, zoom and the selected board's
  chat/session/agent streams, and closing transient column-info and card-progress popovers. If the current board
  disappears from `harness.yaml`, the unsaved-edit guard runs first; accepting selects the
  saved or first remaining board of the same project via `selectBoard`, or stops the board
  stream and shows `No boards served for <project>.` with a disabled selector placeholder
  when the project serves none. Other projects are never pulled, fetched or re-rendered.
- **Add project from GitHub.** The command palette lists **Add project from GitHub**
  (hint `owner/repo or URL`) immediately after quick open and before the zoom rows,
  searchable by `add`, `project` or `github`; **Restart and rebuild harness** and
  **Reload board definitions** stay pinned ahead of quick open. Choosing it closes the
  palette and opens `#dlg-add-project` with `#add-project-url` focused. The dialog accepts
  `owner/repo`, `github.com/owner/repo`, `www.github.com/owner/repo` or
  `https://github.com/owner/repo` (optional trailing slash and one `.git` suffix) and
  normalises them to `https://github.com/<owner>/<repo>`. Blank input shows
  **Enter a GitHub repository, for example owner/repo.**; malformed or unsafe input (other
  hosts or schemes, credentials, queries, fragments, extra path segments or bad segments)
  shows **Use a GitHub repository like owner/repo or https://github.com/owner/repo.** before
  any request. Neither message echoes raw input or credentials. Continue preflights the
  normalised URL with `POST /api/projects/inspect` (`Checking…`) before anything is
  registered: a missing `main` branch shows **This repository has no main branch. Push main
  and try again.** and stays inline in the dialog, while a repository with `main` and a
  missing harness preflights **This repository is not an ai-harness project yet: add
  .ai-harness/harness.yaml on main.** and an invalid harness preflights **This repository's
  harness.yaml is invalid: <errors>** inline; with `main: true`, a missing or invalid harness
  closes `#dlg-add-project` and hands off to the project setup wizard below instead of ending
  at that inline message, and `main: false` stays inline in `#dlg-add-project` with its
  missing-`main` copy even when harness is missing or invalid, and no blocked repository
  calls `POST /api/projects`. An already registered valid project is selected from the
  inspect result without a second registration; an addable project continues to
  `POST /api/projects` (`Adding…`). Server failures stay inline for retry (for example
  **Could not reach the repository: <detail>** or **The harness store is unavailable.
  Check the server and try again.**) and never echo raw input. While pending, duplicate
  submits, Cancel and Escape are ignored, and stale responses after close or reopen are
  discarded. Success closes the dialog, merges only that project's entries into the board
  selector through `replaceProjectBoards` and re-renders the board picker through
  `boardPopoverHTML` without `loadBoards()`, writes
  no storage and shows no success notice; when the current project still serves its board
  it re-renders in place through `snapshotAndStream()`, else the unsaved-edit guard runs
  before switching to the project's first board, and declining the guard keeps the current
  board, tabs, editor text, panel, view and zoom untouched while the new selector entries
  remain. A project with no boards only merges selector entries.
- **Project setup wizard.** The wizard is a palette-only hand-off from the add-project
  dialog: there is no header, page or empty-state setup button. `#dlg-setup` sits after
  `#dlg-add-project` as a wide modal (`width: min(880px, 92vw)`, body scrolling within a
  maximum height) with a non-`method="dialog"` form, `#setup-title`, `#setup-body`, a hidden
  `#setup-error` carrying `role="alert"`, and `#setup-actions` in a `<menu>`. The steps are
  `needs`, `prompts`, `inspecting`, `review` and `applied`:
  - `needs` names the repository, its canonical URL and whether `.ai-harness/harness.yaml`
    on `main` is missing or invalid, and explains that a setup branch must be merged on
    GitHub before registration. **Back** returns to `#dlg-add-project` with the URL
    prefilled; **Start setup** opens `prompts`.
  - `prompts` defaults to board `build` and integration `branch` and offers optional command
    overrides for `test`, `build`, `lint` and `format`; a blank board shows **Enter a board
    id.** and an integration outside `branch`/`main` shows **Integration must be branch or
    main.** **Back** returns to `needs`; **Inspect and propose** posts
    `POST /api/projects/setup` and enters `inspecting`.
  - `inspecting` polls `GET /api/projects/setup/{id}` on a 500ms timer until the session is
    `ready` or `failed`, while offering **Cancel**; the hint says the proposal may take a few
    minutes and to keep the dialog open. While `running`, the body keeps that copy and adds
    the current phase label (exact copy **Preparing the setup workspace...**, **Analysing the
    repository...**, **Validating the setup proposal...**, fallback **Working on the setup
    proposal...**), `Elapsed <duration>` in whole seconds (**42s** under a minute, **1m 5s**
    at a minute or more; invalid or future timestamps and a missing clock clamp to **0s**), a
    liveness line (**Waiting for the first activity...** for an empty tail, **Last activity
    just now.** under one second, **Last activity <duration> ago.** under 30 seconds, or
    **No new activity for <duration>.** at 30 seconds or more with the extra `quiet` class on
    `.setup-status`) and, when the tail is non-empty, a bounded scrolling `.setup-activity`
    well with `aria-label="Setup activity"` and escaped `<li>` rows. Poll repaints call
    `setupBodyHTML(state, Date.now())`, preserve the focused control id across reparenting
    (so focus on **Cancel** survives) and restore the well's scroll position, staying pinned
    to the bottom when it was within 1px or when no old well existed. A failed session and a
    poll error use fixed safe copy and offer **Close** and **Edit prompts**, plus **Try
    again** on a poll error; **Try again** resumes polling the same session without starting
    another. A failed session keeps the fixed failure copy and appends **Last activity** and
    the retained escaped activity well only when the tail is non-empty; an empty tail omits
    both. The timer stops immediately on close, step change, cancel, terminal state or token
    change, and late poll, start, apply or finish responses for a closed, reopened or
    superseded dialog are ignored.
  - `review` shows board and integration, inferred commands through `commandsHTML` (name,
    command in mono, evidence text), proposed files through `proposalFilesHTML` (sorted full
    paths, escaped read-only `<pre>` previews in mono wells with scrolling, never Markdown
    HTML or an executed command) and escaped notes, with empty states **No inferred
    commands.** and **No files proposed.** Actions are **Cancel**, **Edit prompts** and
    **Apply setup branch**. **Edit prompts** cancels the old session best-effort through
    `cancelSetup`, stops timers, prefills board, integration and command overrides from
    `prefsFromProposal` (or the current preferences when it failed before review) and returns
    to `prompts`; resubmitting creates a new session and therefore a new setup branch.
  - `applied` shows the setup branch, commit and an external **Compare and open pull request
    on GitHub** link only when `safeCompareURL` accepts the canonical
    `https://github.com/<owner>/<repo>/compare/main...harness-setup-<id>?expand=1` URL for
    that project; otherwise it renders escaped plain text or no link. The link uses
    `target="_blank" rel="noopener noreferrer"` and follows the no-blue link style: ink,
    underlined, pine on hover and a pine focus ring. **Close** closes the wizard and leaves
    the pushed branch on GitHub; **Check merge** calls `POST /api/projects/setup/{id}/finish`.
    `not_merged` stays on `applied` with the exact copy **The setup branch is not on main
    yet. Merge the pull request, then check again.**, and registration errors stay inline on
    `applied` with mapped actionable copy. Success closes the wizard, merges the returned
    project's boards with `replaceProjectBoards` and re-renders the board picker through
    `boardPopoverHTML` (using the no-boards placeholder only when the picker is empty)
    without `loadBoards()` or duplicates for other projects, computes the first board with
    `registeredChoice`, and calls `selectBoard()` only after `mayLeave()` accepts. If the
    guard declines, the new selector entries remain visible while the current project, board
    and workspace stay untouched. **No success notice is shown.**
  - Every pending start, apply, finish or cancel disables all wizard controls and shows the
    action-specific pending label (`Starting...`, `Applying...`, `Checking...`,
    `Cancelling...`); Escape, double submits and repeated clicks are ignored while a request
    is pending. Otherwise **Cancel**, **Close**, Escape and the native dialog `cancel` close
    the wizard, call `cancelSetup` best-effort whenever a session exists (including
    `applied`), increment the token, stop polling and clear timers; they clean only the local
    setup session and never delete or modify a remote branch.
  - Focus moves to `#setup-board` on entering `prompts`, to `#setup-title` or the first
    control on other step changes and to `#setup-error` when an error appears. The opener is
    saved before `showModal()` (ignoring anything inside a dialog) and focus returns to it or
    `#board-select` on close; late responses never paint into a closed or reopened dialog.
    All errors use fixed operator copy and never echo raw server or git errors, credentials,
    repository input or proposed file content.
  - Styles use existing tokens only: the dialog surface, backdrop, scrollable body and mono
    command/file previews (`.setup-file-preview` scrolls in a `var(--canvas)` well), the
    `.setup-phase`, `.setup-elapsed`, `.setup-status`, `.setup-status.quiet`,
    `.setup-last-activity` and `.setup-activity` well (max height 180px, `overflow-y: auto`,
    `var(--canvas)` and hairline border), the compare link and the non-italic `var(--rust)`
    alert line. `ui/src/setupwizard.js` owns the pure model with no DOM, fetch, timers, clock
    or storage.

### What already works

The information architecture is honest, and some of the *data* is already
on the wire: `CardRef` carries `facts`, `depends_on`, `waiting_on`,
`waiting_reason`, `running`, `awaiting`. It also carries `waiting_to_start` for the ready-card
dependency cue. The drawer renders each view pane's Mermaid when its pane is shown and follows the log over WebSocket. Sub-column icons are not colour-only.
Elapsed time on a running slot is the one number that matters. None of
that should be thrown away — it is currently labelled (chips, JSON, a
fourth tab) instead of drawn.

### Engineer-built tells (this UI, specifically)

- Inverse GitHub header on a light board (two products glued together).
- Every control at the same visual weight: `⚙`, `live`, `#1 free`.
- UUIDs and `rev N` as standing copy on cards (fixed: faces derive by state and sub-column; the full id stays in the drawer and on `data-id`).
- Status as a pile of badges instead of one mark.
- `prompt("Agent slots:")` and `alert(err.message)` for pool resize and
  errors (fixed: the stepper, inline notice and in-app confirmation dialog).
- Empty state as italic grey (`nothing here`).
- No keyboard map beyond Escape; no command palette; no drag (fixed: command
  palette, keyboard flow and `?` overlay; drag stays forbidden).
- Markdown rendered as GitHub's readme, including Primer link blue `#0969da`.

## Research

Claims below are from first-party product docs, design systems, or the
product's own engineering write-ups. Secondary roundups are not used as
sources.

### Cross-cutting patterns

**Card anatomy is a stack, and the face is sparse.** Jira's default card is
summary, then at most three extra fields, then type/priority/assignee — open
the item for the rest
([Customize cards](https://support.atlassian.com/jira-software-cloud/docs/customize-cards/)).
Linear does not put descriptions on board cards; Space peeks, opening the
issue shows properties
([Board layout](https://linear.app/docs/board-layout)).
Display properties (id, labels, time-in-status, …) are opt-in
([Display options](https://linear.app/docs/display-options)).
Trello treats the card as a brand object with a fixed order of cover, label
dashes, title, badges
([Trello visual brand guide](https://www.atlassian.com/blog/trello/the-how-and-why-behind-trellos-visual-brand-guide);
[`<trello-card>` fields](https://developer.atlassian.com/cloud/trello/guides/components/card-components/)).

**Columns are wells; movable cards are raised.** Atlassian's elevation model
is explicit: the page canvas is `surface` (white); Kanban columns are
`elevation.surface.sunken`; cards you can move are `surface-raised` +
`shadow-raised`; column radius `xlarge` (12px), card radius `large` (8px)
([Elevation](https://atlassian.design/foundations/elevation),
[DESIGN.md](https://atlassian.design/DESIGN.md),
[tokens](https://atlassian.design/components/tokens/all-tokens)).
They warn against the drift of "grey page, white cards" as the *outermost*
canvas — sunken is a well *inside* a white page.

**WIP is a header fraction, then a column-level warning.** GitHub Projects
shows count and limit on the column and highlights when exceeded; the limit
does not hard-block
([Board layout](https://docs.github.com/en/issues/planning-and-tracking-with-projects/customizing-views-in-your-project/customizing-the-board-layout)).
Jira paints a column red at max and yellow at min
([Configuring columns](https://confluence.atlassian.com/jirasoftware/configuring-columns-1688898410.html)).
Neither dumps the workflow YAML into the heading.

**Colour is a scarce accent in the products people call "designed", and a
party in the rest.** Linear's 2024 rebuild generates light/dark from three
LCH knobs — base, accent, contrast — and then *limits how much chrome (their
blue) leaks into surfaces*, so the UI reads as neutral
([How we redesigned the Linear UI](https://linear.app/now/how-we-redesigned-the-linear-ui)).
The 2026 refresh is explicit: *don't compete for attention you haven't
earned*; icons got smaller and lost coloured team backgrounds; borders were
softened so "structure should be felt not seen"; the default palette moved
from cool blue-grey toward a warmer grey that still feels crisp
([A calmer interface](https://linear.app/now/behind-the-latest-design-refresh)).
Trello, by contrast, chose bright cheerful colours on purpose to avoid
"stodgy, dull" PM tools, and gave every hue ten Material-like weights
([brand guide](https://www.atlassian.com/blog/trello/the-how-and-why-behind-trellos-visual-brand-guide)).
monday.com is the control case: Kanban columns *are* saturated status
headers (`Done`, `Working on it`, `Stuck`, `Live`) and "intuitive
color-coding" is a marketing headline
([Kanban feature](https://monday.com/features/kanban),
[Kanban View](https://support.monday.com/hc/en-us/articles/360000661379-The-Kanban-View)).
That is a valid product, and the opposite of this one.

**Drag is physical, not playful.** Atlassian's DnD spec: implied-draggable
cards, origin stays at 40% opacity, overlay elevation while dragging,
preview at most 280×280, **no rotation except Trello at 4°**
([Pragmatic drag and drop](https://atlassian.design/components/pragmatic-drag-and-drop/design-guidelines/)).

**Density can be a zoom, not more badges.** Taiga documents four zooms
(compact heat-map → expanded fields) as a personal setting
([Kanban overview](https://community.taiga.io/t/the-5-min-kanban-module-overview/122)).
That is the same axis as our compact-ready vs hero-doing faces.

**Keyboard is a first-class view, not a hidden extra.** Linear's board shares
shortcuts with list: `Cmd-B` layout, `X` select, `Opt-Shift-Up/Down` to top
or bottom, `T` swimlanes, Space to peek, click-drag empty space to pan
([Board layout](https://linear.app/docs/board-layout)).
Plane's table layout advertises keyboard property edits
([Layouts](https://docs.plane.so/core-concepts/issues/layouts)).

**Empty groups are optional.** Linear lets you hide empty groups and hide
columns; hidden columns remain drop targets at the far right.

**Age-in-column is a first-class Kanban cue.** Jira's "days in column" dots
are on by default for Kanban, because stagnation is the failure mode
([Customize cards](https://support.atlassian.com/jira-software-cloud/docs/customize-cards/)).
For this harness the analogue is *elapsed on a running agent* and *time
waiting for a human* — not calendar days in `ready`.

### Product notes (what to steal, what to refuse)

| Product | Steal | Refuse |
|---|---|---|
| **Linear** | Receding chrome; LCH themes from three knobs; Mercury White `#F7F8F8` / Nordic Gray `#232326` ([brand](https://linear.app/brand)); peek; `Cmd-K` since 2019; keyboard parity; purpose-built, not a Lego kit ([Method](https://linear.app/method/introduction)) | Cloning Inter + indigo + dark-first. Linear is a US company with a Finnish designer-CEO ([press](https://linear.app/now/press)), not a Swedish HQ. We are light-paper, not Linear-night |
| **Atlassian / Jira** | Four-plane elevation; card face = title + ≤3 extras; WIP as column colour/count; days-in-column as *one* extra signal | Left-edge rainbow for type/priority; JQL-coloured cards; Unsplash covers |
| **Trello** | Card as a designed object with a fixed badge order; colourblind patterns on labels | Cheerful Material rainbow; image covers; 4° drag-tilt as personality |
| **GitHub Projects** | Count/limit in the header; field visibility as a view option; slicing | Primer as *our* brand (we already have this, and it is the problem) |
| **Plane** | Board + subgroup; display properties as a checklist the user can hide | Showing ID, estimate, labels, attachments, … all at once by default |
| **Height** | Column as a pipeline; task identity as colour + icon (index excerpt of [product](https://height.app/product); **live fetch failed** Dec 2026) | A 10k-icon library as identity |
| **Things 3** | "A simple white sheet of paper" so content leads; motion that you would miss if it vanished ([Cultured Code via TapSmart](https://www.tapsmart.com/features/the-classic-app-things/)) | Skeuomorphic booklets; GTD chrome |
| **Craft** | Fluency and an animation *system*, not one-off CSS; refuse a backend-first UI culture ([Pragmatic Engineer](https://newsletter.pragmaticengineer.com/p/design-first-software-engineering)) | Custom engine as a vanity — we stay on the web stack |
| **monday.com** | — | Colour *is* the board language (saturated status headers, 40 status colours). The documented anti-pattern for this product |
| **ClickUp** | Their own warning: "Showing every available field slows scanning" ([Kanban setup](https://help.clickup.com/hc/en-us/articles/40674788220311-Set-up-a-Kanban-board-for-task-tracking)) | Default image covers + stacked fields + property icons |
| **Superhuman Docs** | Canvas as paper *above* nav; brand colour is a moment, not selection chrome; warm cream panels ([Docs identity](https://blog.superhuman.com/docs-new-visual-identity/)) | Spending pine on every selected row |
| **Taiga / WeKan / Focalboard** | Taiga: four zooms as a density axis; WIP warns but still allows; archive so done piles do not load | Using them as a visual north star. WeKan is every Kanban switch at once |

### Scandinavian vocabulary

Not "pastel IKEA". The sources are function, nature, light, and craft.

Swedish design, per the Swedish Institute, combines **functionality,
simplicity and sustainability**, with a "strong relationship to nature and
materials" — wood, textile, glass used thoughtfully
([sweden.se](https://sweden.se/culture/arts-design/swedish-design)).
Ellen Key's *Skönhet för alla* (1899), as retold in SI's ten principles:
light walls and muted tones give a sense of calm; every element a
meaningful function
([10 principles](https://ru.sweden.se/kultura/iskusstvo-i-dizajn/shvedskij-dizajn-10-glavnyh-principov)
— SI Russian edition; no English twin found on sweden.se).
Visit Sweden names the same spine: functionalism plus crafts heritage, love
of nature, and **appreciation of light**; "the beauty of less is more";
"every line has to be considered and the quality of material and
craftsmanship has to be beyond reproach"
([The enduring appeal of Swedish design](https://visitsweden.com/what-to-do/design-architecture/design/enduring-appeal-swedish-design/)).
Gregor Paulsson's 1919 *Vackrare vardagsvara* ("more beautiful everyday
objects") is the brief for this UI: the board is an everyday object and
should be beautiful without becoming a gallery piece.

The NGV's *Nordic Cool* wall texts put a usable list on it: craftsmanship,
quality, humanity, **restraint**, respect for natural materials
([Nordic Cool: Modernist Design](https://www.ngv.vic.gov.au/wp-content/uploads/2015/02/NordicCoolLabels-web.pdf)).
They also record the necessary counterpoint: Josef Frank and Stig Lindberg
refused monochrome functionalism. Frank's textiles for Svenskt Tenn put
nature's colours on a calm interior — pattern as life, not as chrome. That
is the colour *and richness* rule for us: **the work is the pattern**
(diagrams, evidence, live log, threads); tide is the leaf that says a human
must act, while ochre stays scarce for waiting and operator attention. Linen
stays the field. A painted dashboard is still wrong.

Transferable rules:

- **Light, not sterile.** Warm off-white, like paper in north light. Cool
  GitHub grey (`#f6f8fa`) is fluorescent office, not a Swedish room.
- **One deep accent.** Pine, fjord, or ink — not Primer's simultaneous
  green, blue, purple, orange, red.
- **Structure felt, not seen.** Hairlines and whitespace, not boxes in boxes.
  Linear's 2026 phrasing is the same idea from a software house.
- **Material.** Paper cards in a quieter well. Wood/stone/water as the
  *metaphor* for tokens (pine, tide, ochre, rust, ink), never as textures.
- **Democratic everyday.** No luxury-for-its-own-sake. Beautiful because it
  is the thing you look at for three hours.

### Engineer-built anti-patterns (general)

These are the moves that make a board look like an internal tool:

1. System / GitHub fonts, GitHub markdown CSS, GitHub colours.
2. Inverse dark header on a light app (chrome from a different product).
3. UUIDs, ISO timestamps, `rev N`, raw enum names on the card face.
4. A badge for every field the API returns.
5. Thick `#ccc` borders and equal-weight buttons.
6. Colour as chrome (primary green, danger red, accent blue, all at once).
7. Empty states that apologise in italic.
8. `prompt` / `alert` / `confirm` as UI.
9. No keyboard map, no command palette, no board zoom.
10. Showing the configuration (gate id lists, publish type) as standing
    paragraph text — as opposed to showing *live* evidence (the run's model,
    the sha, the summary).
11. Hiding the only data that matters behind `JSON.stringify` or a "raw" tab.

We currently hit most of this list.

## Direction

Name: **linen and pine.** Light-first, warm grey, one living green, tide when
a human is awaiting and ochre only for scarce waiting and operator attention.
Craft that you notice after a minute, then cannot unsee.

### Principles

1. **Don't compete for attention you haven't earned.** Linear's 2026 rule,
   applied here: the board is the stage; the header, tabs, and meta recede.
   Live work is allowed to compete. Chrome is not.
2. **Colour means pipeline, never decoration.** Agent living = pine. Human
   awaiting = tide. Waiting / operator attention = ochre. Failed = rust.
   Command/mechanical = ink. Idle is colourless.
3. **One *visual* per fact, never a badge pile.** A running card is not a
   blue rail *and* a `▶ build` chip *and* a UUID pill. It is a pine wash, a
   breath, elapsed time, and a log ribbon — one composition. A sha is a
   gem, not `fact: sha` in a table.
4. **The configuration is not the view; the evidence is.** Gate id lists,
   `publish: keep`, and `rev N` wait. Facts, `last_run`, diagrams,
   checklists, and dependency threads do not. Density follows sub-column:
   `ready` is compact, `doing` is a studio, `done` is evidence-forward.
5. **Icons are a second language.** Same optical size, same stroke, never
   emoji, never colour-fills behind them. Lucide's rules are the craft
   standard: 24×24, 2px stroke, round caps/joins, consistent weight, low
   density ([design language](https://lucide.dev/contribute/icons/design-principles)).
6. **Paper, not panels.** White (warm) page, sunken well, raised card. No
   nested grey. Richness is ink on paper (diagrams, threads, type), not
   extra chrome.
7. **Motion is physical and short.** 120–180ms, ease-out, no bounce. A card
   that starts running *breathes*; the log ribbon ticks. It does not flash
   yellow.
8. **Accessible without looking like a warning system.** Colour is never the
   only cue (already true for sub-column rails). Focus rings match pine.
   Contrast on linen must hold. Offer a later high-contrast theme the way
   Linear does with a contrast knob.
9. **The view is derived.** Column and card faces are computed from the
   snapshot. No special-case paint for `plan` vs `build`. A new board
   definition gets a correct-looking board for free.
10. **The board is one step away at full size.** The project panel is to the
    right of the board, not a second product. It closes in one chord and
    restores exactly, and opening it never compacts the board. The Report is
    one work-area view that replaces the board (the Overview is the other; see
    **Overview**), opened by the command palette's **Open Report** action: it
    takes the board's full width while the panel stays independently open or
    closed, creates no tab and leaves the panel's active tab and drafts
    untouched, so report and board never share width. **Show board**, **Back to board** or Escape returns to the board
    with its scroll and zoom restored exactly. Chrome in the panel recedes the
    same way the header does; live work (Pi speaking, a dirty file) is allowed
    to compete.

### Colour

Generate from three LCH/OKLCH knobs, as Linear does: **base** (warm grey),
**accent** (pine), **contrast**. Do not hand-author 40 hexes that drift.

Proposed light defaults (starting point, to be tuned in the running UI — Linear
had to iterate "go too warm and it looks muddy"):

| Token | Role | Start (hex) | Notes |
|---|---|---|---|
| `--canvas` | Page | `#F6F3EE` | Warm paper. Not `#f6f8fa` |
| `--well` | Column | `#EBE6DC` | Sunken, still warm |
| `--card` | Card face | `#FFFdf8` | Paper |
| `--ink` | Text | `#1F1C18` | Warm black |
| `--muted` | Secondary | `#6F6A63` | Stone |
| `--faint` | Empty, hints | `#9A948C` | |
| `--hairline` | Borders | `#E4DFD6` | Structure felt |
| `--pine` | Agent living, focus, primary | `#2F5D50` | Deep, not GitHub `#1f883d` |
| `--pine-soft` | Running wash | `#DCE8E3` | |
| `--ochre` | Waiting / operator attention | `#B8873A` | The Frank leaf |
| `--ochre-soft` | Waiting wash | `#F4E9D2` | |
| `--tide` | Awaiting human | `#2E5F7A` | |
| `--tide-soft` | Awaiting-human wash | `#DDE9EC` | |
| `--rust` | Failed | `#9C4A32` | Terracotta, not `#cf222e` |
| `--fjord` | Command / mechanical | `#3D5568` | Quiet blue-grey |
| `--moss` | Done, passed, live-ok | `#5A7A4E` | Receding success |

Rules:

- **Header is canvas**, not inverse black. Connection healthy is a 6px pine
  dot on the mark, or nothing. Offline is rust, labelled.
- **Primary button is pine**, not GitHub green. Danger is rust *text* on a
  ghost button until hover; filled rust is for the one irreversible act
  (delete a card). The delete confirmation is titled **Delete card** and asks
  `Delete “<title>”? This cannot be undone.` before **Delete**.
- **No purple.** Published is a small up-arrow icon, not `#8250df`.
- **No Primer blue.** Links in card bodies are ink + underline, or pine.
- **Filled pine surfaces take warm-white text.** The operator bubble is pine
  (`--pine`) with `--card` text, never `--ink` (2.3:1 fails AA); links inside it
  are `--card` and inline code keeps `--ink` on its `--well` chip.
- **High priority** is a 6px ochre dot before the title, not a `high` chip.
  Normal priority is nothing.
- **WIP full** darkens the well a step and sets the fraction in rust. No
  `full` badge.
- **Awaiting human** is tide. The high-priority dot, stalled and needs-you
  cues, warnings and the full-WIP wash stay ochre; the WIP-full fraction
  itself stays rust.

Josef Frank exception: tide is for awaiting human, while ochre stays scarce
for waiting and operator attention. Diagrams, threads, and live logs are
allowed to be abundant — they are the pattern on the linen, not a second
accent. If more than a handful of cards await a human, the header grows a
count (`3 need you`) and each card keeps a single tide pin.

### Type

One grotesque, well set. Not Inter (Linear), not system UI (GitHub), not a
display face shouting on cards.

- **UI and card titles:** [Schibsted Grotesk](https://fonts.google.com/specimen/Schibsted+Grotesk)
  (SIL OFL; drawn for the Norwegian media house). **Settled** as the UI
  typeface: one self-hosted variable woff2 (latin subset, `ui/public/font.woff2`,
  from `@fontsource-variable/schibsted-grotesk`), served by the UI server and
  embedded in `bin/harness-ui`; no font CDN. 13px UI, 13px card title at
  weight 500, 11px meta, 12px column name at 500 with slight tracking.
- **IDs, facts, logs, YAML:** a tabular mono. `ui-monospace` is acceptable;
  IBM Plex Mono is the designed alternative.
- **Tabular lining figures** on WIP, elapsed, counts, slot indices.
- Column titles are **display names** (`Plan`, `Release`, `Build`), never
  the raw id with a Unicode arrow.

Schibsted Grotesk is the chosen face; if it ever has to be replaced
(licensing, metric, or "too newspaper"), **Source Serif 4 is wrong**; stay
grotesque:
[Manrope](https://fonts.google.com/specimen/Manrope) or a licensed Northern
European face (Söhne, National 2, LL Brown). Do not pick Geist or Inter —
those are someone else's product.

### Icons

Lucide, 16px in chrome, 14px on cards, `stroke-width` 1.5 and `currentColor`
(clipped from lucide-static v1.96.0, ISC) so they match Schibsted's weight.
One optical size in a given row. No emoji, no filled-on-coloured-square. The
first bundled subset ships behind `icon()` in `ui/src/icons.js`; call sites
follow in the face cards.

| Meaning | Icon (Lucide name) | Colour |
|---|---|---|
| Column action `agent` | `sparkles` | pine when doing, ink otherwise |
| Column action `human` | `hand` | tide if any card awaits, ink otherwise |
| Column action `command` | `terminal` | fjord / ink |
| Column gates-only | `gate` / `shield-check` | ink |
| Publish `land` | `git-merge` | ink |
| Sub `ready` | `circle` | faint |
| Sub `doing` | `circle-dot` | pine |
| Sub `done` | `check` | moss |
| Sub `published` | `upload` | ink |
| Running (on card) | breath + log ribbon; not `▶ build` | pine |
| Awaiting human | `bell` or tide pin | tide |
| Failed | `x` in a circle, 12px | rust |
| Fact `branch` | `git-branch` | ink |
| Fact `sha` | no icon; 7 tabular glyphs | ink |
| Depends-on unresolved | end-cap on the card + unresolved text in the drawer | ochre |
| Agent slot free | empty ~28px seat | hairline |
| Agent slot held | same seat + pine breath + elapsed | |
| WIP | occupancy wash; the fraction *is* the icon | pine → rust at limit |
| Connection live | none | |
| Connection down | `unplug` | rust |

Never sit an icon on a coloured pill unless it is the agent-slot occupied
state. Linear's 2026 refresh removed coloured icon backgrounds for a reason.

### Surfaces and elevation

Follow Atlassian's four planes, with our warmer tokens:

| Plane | Use |
|---|---|
| Canvas (`--canvas`) | Page, header |
| Sunken (`--well`) | Columns |
| Raised (`--card` + 1px hairline + `0 1px 2px rgba(31,28,24,0.06)`) | Cards |
| Overlay (card + `0 8px 24px rgba(31,28,24,0.12)`) | Dialogs, command palette, column info popover |

Radius: columns 12px, cards 8px, controls 8px, pills (rare) 999px. The
project panel is docked beside the board — `--card` surface with a hairline
left edge, width 360px–60% of the viewport, no box-shadow and no scrim. The
column info popover (`#col-info`) also sits on the overlay plane at `z-index:
20` below the `z-index: 30` modal overlays, fixed to the viewport rather than
the zoomed board so it stays unscaled at 50% and does not overflow at 150%.

### Motion

| Event | Motion |
|---|---|
| Card selected | Hairline → pine focus ring, 120ms |
| Card starts running | Grows to hero height 220ms; pine wash; breath 2.4s linear |
| Log ribbon | New lines fade in; pin to bottom; `prefers-reduced-motion` = static last line |
| Card moves column | FLIP 220ms ease-out; no yellow flash |
| Panel toggle | Instant dock/undock; no slide-in, no scrim |
| WIP hits limit | Well darkens 160ms |
| Agent slot take/release | Cross-fade 160ms |
| Dependency threads | Redraw on hover/focus, board push, scroll and resize |
| Drag | Origin stays, 40% opacity; overlay on the ghost; **no tilt** |

No `flash` keyframe. No bounce. No Trello 4° tilt. No confetti.

### Fact vocabulary

Facts are evidence. They get a visual registry, not `fact: k` in a table.
The registry is data-driven from the key (and, when obvious, the value
shape). Unknown keys still render.

| Key / shape | On the card | In the drawer |
|---|---|---|
| `branch` | git-branch icon + short name | copyable full ref |
| `sha` | 7-char tabular gem | copyable full, `is on main` when the land evidence holds |
| URL value | link icon, host only | full URL |
| `awaiting` / current step | already a state mark | step in the column's stepper |
| everything else | muted key, truncated value | definition list |

Do not invent fact keys in the UI. The coordinator writes them; the view
only knows how to *show* them.

### Charts

The report screens are editorial pages, not a BI dashboard. The chart language is binding
presentation law; later report cards import the primitives from `ui/src/charts.js` and the
classes from `ui/public/style.css` rather than choosing a library or a palette. This is the
light theme only and every colour names a token from **Colour** above.

- **Stance** — ink on linen: editorial, quiet, confident (FT / Linear Insights, not a BI
  dashboard). Every element earns its ink; richness comes from data shape, direct labels and
  annotation, never chrome.
- **Page composition** — the article flow, composed as an editorial page rather than a stack
  of charts. A headline strip carries four equal headline tiles: throughput, p50 delivery
  time, retries per card and rework rate. Each tile has a 32px Schibsted Grotesk 500 tabular
  value, an 11px muted label above it with `n` on the label line (`Throughput · n = 12`), a
  24px-high sparkline below it and change versus compare as an arrow plus text in moss
  (better) or rust (worse), never a coloured pill; a suppressed delta shows nothing rather
  than a floating `n = N`. The tiles collapse to 2×2 below 720px. **Board flow** is the
  full-width hero, then **Cumulative flow** and **Throughput** sit side by side in two
  columns that stack below 960px, followed by **Retries**, **Cycle time** and **Burn-up**.
  Sections are separated by 48px whitespace, not boxes. In the full-width Report view, charts
  sit on `--card` paper inside the 1280px centred page with canvas side margins; no
  card-in-card, no shadows and no plot borders. Use an 8px spacing grid and fluid plot widths.
  There is exactly one heading per chart: the chart's finding title is the heading. No
  duplicate heading, no section label above a single-chart section, and no repeated
  subtitles across rows; a section carries a 12px muted label only when it groups several
  charts (only Cycle time does).
- **Real-pixel chart sizing** — every chart renders at the measured pixel width of its
  container rather than scaling a fixed-width drawing. The chart's `viewBox` width equals the
  rendered container width, so the SVG scale is 1 and 11px labels stay 11 CSS pixels at 480,
  960 and 1280 wide containers. Layout uses the actual width: long labels wrap inside the
  frame or flow node well without losing characters, tick labels thin out, and inline bar
  labels appear only where they fit. CSS keeps `.chart-plot` and `.flow-plot` at
  `width: 100%; height: auto`. A debounced `ResizeObserver` measures the chart containers,
  repaints only when a width changed, and never replays the range-change morph.
- **Titles say the finding** — a 15px weight 600 sentence about the data when one can be
  computed ("Build retries fell 62% since 18 Dec"), else a plain name ("Retries by column").
  A 12px muted subtitle carries the definition and `n`.
- **Data-ink** — No outer frame, no plot background, no 3D, no gradients as decoration, no drop shadows, no default legend box.
  Horizontal gridlines only, at most four, --hairline 1px; no vertical gridlines.
  The baseline is the only axis line (1px `--ink` at 40%). Omit axis ticks; tick labels sit
  outside the plot in 11px `--muted` tabular figures. Direct labelling is the default:
  Each series is named directly at its right end in its own colour with collision avoidance.
  A legend row is allowed only for a stacked composition with more than five bands; a legend box is never drawn.
  A rare legend is an inline row of label plus an 8px swatch above the plot.
- **Colour means pipeline** — Colour means pipeline: column series take agent pine, command fjord, human tide and coordinator-only stone; no purple, no Primer blue, no rainbow categorical palette, and every colour is a CSS custom property, never a hex literal in JS.
  Human tide stays scarce (the Josef Frank rule) and coordinator-only series use stone
  (`--muted`). Several columns of one type step through a generated OKLCH lightness ramp of
  that hue. Outcomes are moss for closed/passed, rust for agent stuck, rust at 60% for gate
  failure, rust hatched (45°, 1px) for rework and `--faint` for unavailable.
  The compare range is a ghost of the current series: same hue at 35% opacity, dashed 4/3 for lines, never a second hue.
- **Line, area and mark craft** — trend lines are monotone cubic at 1.5px with round caps and
  joins; a focused series is 2px with a 3px dot at its last point; cumulative and count
  series that change in steps use steps. Stacked areas use 85% fill with a 1px `--card`
  separator. Bars have 2px top radius and a gap of 30% of band width, never outlined.
  Scatter marks are 5px circles at 70% opacity with a 1px `--card` ring, size capped at three
  discrete values. Reference lines are 1px dashed `--muted` with an inline right-end label
  ("p85 · 3.2 d"). A burn-up draws cumulative scope in muted steps with no area and closed
  cards in moss steps with a soft moss area; its burn-down toggle keeps the same scales and
  draws only remaining as a thin rust line. A forecast continues the closed series as a
  dotted line with a `--pine-soft` band between p50 and p85, labels both dates as an estimate
  with `n`, and is hidden below three closed cards, when nothing remains or with no recent
  throughput.
- **Annotation** — change markers are merged per local day and drawn once on a thin
  `--hairline` track above the plot: one 6px pine diamond per day with a `count` badge when
  more than one commit lands that day and a hairline `--pine` rule at 50% through the plot.
  Hover/focus shows a tooltip of up to eight commit subjects and touched areas plus `+N more`;
  only the merged marker nearest the latest data point carries a short default label, and
  only when it fits without colliding. Annotations are first-class storytelling, not
  decoration.
- **Numbers and units** — tabular lining figures everywhere. Durations are humanised to two
  significant figures with a thin space ("3.2 d", "45 min", "6 h"). Dates read "18 Dec",
  adding the year only when the range crosses one. Percentages drop decimals above 10%,
  thousands use a thin space, and `NaN`, `Infinity`, `undefined` and raw ISO strings never
  reach the screen.
- **Interaction** — hover/focus shows a crosshair (1px `--ink` at 25%) and one tooltip on the
  overlay plane (`--card`, `0 8px 24px` from **Surfaces and elevation**, radius 8, 12px text,
  tabular values, series named in their colour); other series dim to 25%. Every plot is
  focusable, arrow keys move the crosshair between data points, and Enter on a card-backed
  mark opens the card's tab. The range control is a segmented row of text options (7d, 30d,
  90d, All, Custom) with the active option in `--ink` weight 600 and a 2px pine underline,
  plus a "Compare with previous period" toggle, never a preset dropdown.
- **Motion** — a range change morphs marks over 220ms ease-out (paths interpolated, not
  redrawn from zero); no draw-on, looping or bounce. `prefers-reduced-motion` changes
  instantly.
- **Honest empty and small states** — fewer than five cards shows the value and "n = 3" with
  no trend sentence. When there are none, one quiet `--faint` line ("No cards closed in this
  range") replaces the plot, never an empty axis or a zero line.
- **Accessibility** — colour is never the only cue (compare dashes, rework hatching, outcomes
  differ in position and label); graphical objects hold 3:1 contrast against `--card`.
  Each chart SVG is `role="img"` with an `aria-label` summarising the finding, and a "View as table" toggle renders the same data as a plain table.

### Card anatomy (north star)

Density follows sub-column. Same object, three faces.

**Ready (compact)** — waiting work, cheap to scan:

```
┌──────────────────────────────────┐
│  ·  Title of the card            │  · = ochre iff high
│  ⎯⎯⎯⎯  3/8                       │  checklist or step, if any
│                     sha · 2 →    │  known facts + dep count
└──────────────────────────────────┘
```

**Doing (hero)** — the AI-native studio. WIP is small, so these may be
taller. This is the WOW:

```
┌──────────────────────────────────┐
│  ◎  Title                        │  pine breath + title
│  cheap · action · 12m 04s        │  model · step · elapsed
│                                  │
│  ┌────────────────────────────┐  │
│  │  task-graph thumbnail      │  │  cover: quiet mermaid from the
│  │                     3 / 7  │  │  body's Task graph + ticked Tasks
│  │  latest log line…          │  │  ribbon: latest log line while running
│  └────────────────────────────┘  │
│  ████████░░  4/7 gates           │  stepper from the column
│  branch  sha  ·  1 →             │  fact gems
└──────────────────────────────────┘
```

**Done / published (evidence)** — what landed, not that it is "done":

```
┌──────────────────────────────────┐
│  Title                           │
│  ✓  sha  branch                  │  moss check + fact gems
│  last_run summary, one line      │  receding, two lines max
└──────────────────────────────────┘
```

**Failed** is the done face with rust instead of moss, plus the summary
that tells you *why* (`last_run.summary` / unmet gate lines). Attempts
as `×2` only when > 1.

**Awaiting human** is the hero face with tide instead of pine, the step
name (`release`, `review`, a gate id as a display name), and Pass/Fail
within the peek — not buried behind a dialog until the operator commits.

Hidden until hover, copy, or drawer: UUID, `rev N`, the word `high`,
raw gate ids. A hover peek (`Space`) is deferred to a later card; the drawer
is the only card surface today.

Selected card: pine ring. Dependencies are **threads**: a hairline SVG path
from the focused card to each resolved `depends_on` and to each card that
depends on it, pine when the dependency is closed and ochre otherwise. A
target that is not on the rendered, visible board (closed, scrolled out, or
an unknown/ambiguous ref) becomes a stacked end-cap on the focus card's
right edge, labelled `title · position` or `unknown <short>` in an SVG
`<title>`. The overlay is `pointer-events: none` and redraws on board render,
hover/focus change, `main#board` scroll and window resize. Cards without
edges stay still.

Linear's "descriptions are not on cards" is **refused**. The description
here is a task graph and a live run. Those belong on the face.

### Column anatomy

```
  ✦ Build                      1 / 3
  ○0  ◐2  ✓0  ⇪0
  ▓▓▓░░░░░░░░░░░░               ← occupancy wash from --fill
  ┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈┈
  [hero cards in doing]
  [ready, compact]
```

- Display names are derived from the column id (`build` → `Build`,
  `menard-lang` → `Menard Lang`); the entry column carries a `log-in` icon
  and `land` a `git-merge` icon, never a Unicode arrow.
- Title + tabular WIP (`occupied / wip`, `2 / ∞` for unlimited). Occupancy
  is a pine-soft wash behind the header proportional to occupancy from
  `--fill`; unlimited columns have no wash. At the limit the fraction turns
  rust and the well darkens a step; there is no `full` badge.
- Action type is the Lucide mark from `action.type` (`sparkles` agent, `hand`
  human, `terminal` command, `list-checks` card, `git-merge` land), coloured
  by pipeline meaning: pine agent, tide human, fjord command/mechanical, ink
  chrome. The action word, gate count and names (`gates 2: go, ui-test`) and
  publish rule live in a `.cpop` tooltip revealed by hover or focus, not
  printed as a config line.
- **Column definition popover.** Each valid column header carries an `info`
  button (`.cinfo`, faint until hover/focus turns it ink) that opens
  `#col-info`, a fixed, unscaled overlay `min(760px, calc(100vw - 32px))`
  wide on `--card` with a `--hairline` border, `--r-col` radius and
  `--shadow-overlay`. The head keeps the display name, entry/land marks,
  tabular WIP and column description; the scrolling body is a two-column grid
  (`248px 1fr`, collapsing to `1fr` at `max-width: 700px`) with the
  action/publish/rework/next rail on the left and gates on the right; a
  declared column `wait` renders as a `Wait` section in that rail listing its
  `published` field names, and is omitted when undeclared. The body
  scrolls vertically (`max-height: min(70vh, 640px)`, visible `--muted`
  scrollbar thumb on a transparent track) while the head stays put. Everything
  uses linen-and-pine tokens: the header's action/gate icons and words, pine
  agent, tide human, fjord command/mechanical, ink chrome, and gate rows with
  a 2px per-type left rail. Each gate leads with its description then
  structured facts beneath (`command` run, `card` require lists,
  `human` prompt, `llm` model/prompt) and each gate's timeout sits once in
  the gate-head mark; the action shows description,
  prompt/budget/timeout/attempts and the attempt-range escalation ladder, and a
  column with no gates says `no gates`. Prose fields render as DOMPurify-sanitised
  Markdown through `renderMarkdown` with `code` styled from `--well`, while structured
  values stay escaped monospace. Workspace file references are links: a single
  path-like `prompt` is a mono anchor, path tokens inside a `run` command keep the
  command text plain, path mentions in prose are auto-linked in the Markdown source,
  and the fixed footer links `.ai-harness/boards/<board>.board.yaml` for the current
  board. Every path link targets `#file/<percent-encoded path>` and opens the file
  in the panel's File tab after closing the popover; prompt, run and footer anchors
  use `class="ci-file-link"` and carry the raw path in `title`, while prose path
  mentions become Markdown anchors before DOMPurify sanitises the prose. Only
  workspace-relative files are linked, so URLs, absolute paths, `..` traversal,
  directories and ratios stay plain. Click the button again, click outside,
  press Escape (focus returns to the button), scroll the board, resize the
  window or switch board to close it; a board re-render keeps it open when the
  column survives.
- **Empty sub-columns collapse.** The header stepper carries the state icons
  and counts; only non-empty groups render in flow order, separated by a
  hairline. Doing, when present, is the visual centre and is allowed to take
  height for hero cards.
- Columns are 296px, inside the 280–320px range.
- Holding columns stay quiet. Draft and stranded use the dashed well; closed
  cards are not a board column and live in the panel's pinned Closed tab with
  its own scroll and filter. A closed card that has a parent or children carries
  a quiet family chip (`parent` or `N children`) beside its title; clicking the
  chip opens that card's tab.

### Agent pool

The pool is the heartbeat. It is a presence strip, not a GitHub label row.

- N seats in the header, ~28×28, hairline. Free seats are empty paper.
- Held seats show: pine breath and a tabular elapsed duration for the held
  card's run — a live open run ticks from `started_at` and a parseable ended
  run shows the static `ended_at - started_at` duration — with the duration
  nowrap and no extra margin in the compact seat. On hover (or always if
  N ≤ 4) the card title is shown truncated beside the column; an off-board
  card loads its summary once from `GET /cards/{id}` (separate from the hover
  cache) so its duration and wide title appear too, while loading or failed
  lookups fall back to the short id and retry on the next agents snapshot.
  Hover or keyboard focus opens the
  single-card detail tooltip with the card title, short id, project/board,
  column/sub-column position, Pi status, current step, run elapsed and
  ordered column stages with durations, live and rework markers; there is no
  native `title`. Click opens the card as a tab in the project panel
  (today: the studio sheet) on the live log. If the card lives on another
  project or board, seat selection first switches `#board-select` and the
  board stream to its owning board (after the unsaved-edit guard); a
  same-board seat opens directly, and a failed lookup or ownerless card
  shows the inline pool notice without changing the board or open tabs.
- The **session seat** for the selected board (when that board's Pi is live) sits beside the
  pool, visually distinct (not numbered with N; `sparkles` icon). Clicking it opens the panel on
  Chat. When the panel is closed, that board's session mark in the header carries the same idle
  outline, working breath, and ochre "replied" cue. Another served board has its own seat and
  mark; one board's seat never stands in for another. The seat's `aria-label` and `title` name
  the active board (`Session idle · <board>`, `Session working · <board>`, `Session replied ·
  <board>`).
- The occupied seat and the hero card on the board are the same object
  visually (same breath, same elapsed). Do not repeat the UUID in both.
- Model is on the card, not on the seat.
- Resize ships as the header − / + stepper, never `prompt()`; the planned
  `a` then a number chord is deferred to a later card. A rejected resize shows
  an inline notice that fades, never `alert()`.
- Restart is on the card surface (today the drawer; later the card tab) and in
  the palette, not a hidden slot menu; interrupt, if the API allows it, is not
  shipped yet.

### Project panel

The board stays on the left at full size, except while the full-width Report view is open. A
resizable panel on the right holds **everything that is not the board or the Report**: the
selected board's session, its files, and open cards. Closing it gives the board that width back.
Binding of the session itself is Conceptual invariant 20 and
[ADR-0009](adr/0009-project-sessions.md); this section is presentation only.

**Shipped: the shell, the permanent Chat, Closed and Files tabs, card tabs, card-tab
progress detail, file tabs and code views.** The docked, resizable, closable panel, per-project persistence (a
restored panel with no live tab opens on Chat), full-size board with zoom controls,
tab strip (icon + label, close, middle-click close, drag reorder, overflow), the Chat
tab, the pinned Closed tab (live count, filter, on-demand list), card tabs, the pinned
Files tab (Tree with git marks and a filter, Changes with diffs, quick open; its tree
and status load on first selection), the command palette's **Open Report** action (which
opens the Report view replacing the board, with range controls, headline strip and its
measured-width charts), file tabs
(formatted rendered markdown or read-only syntax-highlighted CodeMirror for source files,
image/binary, raw, diff, and CodeMirror 6 edit with Save)
are live. The logic lives in `ui/src/panel.js`, `ui/src/tabs.js`, `ui/src/closed.js`,
`ui/src/chat.js`, `ui/src/session.js`, `ui/src/files.js`, `ui/src/filetab.js`,
`ui/src/languages.js`, `ui/src/codemirror-languages.js`, `ui/src/quickopen.js`,
`ui/src/report.js`, `ui/src/cfd.js`, `ui/src/charts.js` and
`ui/src/editor.js` while `main.js` stays wiring;
`ui/test/main.test.ts` drives that wiring against `index.html` so a broken merge fails
the UI gate. The session seat, Chat tab, Files tree and file operations follow the selected
board: every `/session/*` request and the `/ws/session` subscription carry both
`project=<owner/repo>` and `board=<id>`, and no endpoint guesses a board. Switching boards runs
the unsaved-edit guard first; on acceptance the session stream resubscribes to
`/ws/session?project=<owner/repo>&board=<id>` and the Chat and Files views refetch that board's
conversation, status and tree. Panel layout and card tabs stay per project, while Chat drafts
and file edit buffers are scoped to `(project, board)` so no draft leaks from one board to
another. Selecting another board closes the old `/ws/session` socket, opens one with both
`project` and `board`, clears the old transcript/status/cue/files state, history, errors and
live connection/composer state, ignores stale old-socket messages and loads the new board's
draft and stream. Chat drafts are keyed exactly
`harness:draft:<project>:<board>`, and a missing project or board reads and writes nothing.
Every session helper in `ui/src/api.js` and `ui/src/session.js` sends both `project` and `board`,
including raw file URLs and URL-encoded board ids; every session call site in `ui/src/main.js`
uses the active board. The Chat header names the active board as `project · board` in a
`#chat-board` pill before the branch pill; the session seat's `aria-label` and `title` name the
active board (`Session idle · <board>`, `Session working · <board>`, `Session replied · <board>`).

```
  [ board, or full-width report view ] │ [ tabs: Chat · Closed <n> · Files · foo.ts · card title ]
                                       │ [ active tab body ]
```

- **Toggle.** A header button, `⌘\` / `Ctrl-\`, or the command palette closes
  and opens the panel. Closing pauses nothing: Pi keeps working, unsaved
  buffers and open tabs stay. Reopening restores width, tabs and the active
  tab. Default for a project that has never opened the panel is **closed**.
- **Closing focuses the most recently viewed tab.** Closing the active tab moves
  focus to the most recently activated tab that is still open — the tab viewed
  before it, and so on — rather than a positional neighbour, so closing a file tab
  after viewing Chat returns to Chat and the panel never goes blank. Closing a
  background tab leaves the active tab alone. The history is held in memory only
  (`state.mru`, maintained by `touchMru` from `ui/src/tabs.js`, which `closeTab`
  also consults); it is not persisted, so the saved `active` remains the sole
  focus across reloads.
- **Full-size board and zoom controls.** The panel never narrows columns,
  folds empty ones, or changes card faces; it just takes its flex width beside
  the board, and closing it gives the board that space back. `main#board` is
  the scroll container and `#board-sizer` bounds its scroll range while
  `#board-canvas` is scaled with CSS `zoom` through `--board-zoom`. The
  navigator, dependency threads, and board scroll range use the laid-out
  zoomed canvas (`#board-canvas` offset size times `--board-zoom`), at least
  the client box, even when a browser leaves `scrollWidth` or `scrollHeight`
  on the previous board; `#board-sizer` takes that zoomed canvas size and
  clips overflow;
  the floating `#zoom` control, header, panel, dialogs and palette stay
  outside the canvas. The control has out, percentage label, in, reset and
  fit buttons (`out` / `reset` / `in` / `fit`). Levels run 50%–150% in steps
  of 50, 75, 100, 125 and 150; fit sizes the board to the available width and
  column count, floors at 50% and never magnifies past 100%. `Ctrl`/`⌘`-wheel
  or pinch over the board zooms continuously while keeping the content point
  under the pointer fixed; the control, keyboard and palette zoom around the
  board centre, and a plain wheel still scrolls. The level is remembered per
  project in `localStorage` (`harness:zoom:<project>`, `{"zoom": n}`), and
  switching boards restores that board's level. Dependency threads remain a
  child of `main#board` and redraw after zoom changes. The command palette
  carries `Zoom in`, `Zoom out`, `Reset zoom` and `Fit board` rows.
- **Board navigator.** A 200×140 minimap floats over the bottom-right corner of
  the board, above the `#zoom` control, inside `#board-shell` so it never overlaps
  the panel. It draws every column and card scaled to fit, colouring card marks by
  the board's existing states (`failed`, `awaiting`, `running`, neutral otherwise)
  and distinguishing holding columns. Its marks and viewport are re-measured when
  board column content changes size after render (covers, Mermaid diagrams, live
  ribbons), not only on board render, zoom or window resize; the viewport rectangle
  tracks the visible board through scrolling, zooming, window resize, panel
  open/close/resize and stream updates. Clicking centres the board there, dragging
  the viewport pans live, and arrow keys pan while `#navigator` has focus without
  moving card focus. The zoom
  control's map toggle and the palette's `Toggle navigator` row hide/show it,
  persisted per project in the same `harness:zoom:<project>` record as
  `{"zoom": n, "navigator": {"visible": bool, "pinned": bool}}` (`pinned` is
  written only when true). A default navigator auto-hides when the whole board
  fits; an explicit show persists as `"pinned": true` and overrides auto-hide,
  and an explicit hide stays hidden even when the board overflows. The toggle's
  label and `aria-pressed` reflect what is actually on screen, so an auto-hidden
  navigator reads **Show navigator**.
- **Tabs, not panes.** Everything in the panel is a tab:
  - **Chat** — permanent, cannot be closed (only the panel can). One
    conversation per selected board (`/new` discards only that board's conversation), keyed by
    `(project, board)`. Streaming replies, Stop,
    steering mid-turn, slash commands (`/new`, `/reset` [`branch`], `/model`,
    `/compact`). The header's model select sits immediately left of the connection
    pill, lists the configured models, and switches that board's session model through the same
    endpoint carrying `project` and `board`; the `/model <name>` row stays as the keyboard path. A context chip above
    the composer names the selected card
    and the active file tab; either can be removed. `@file` and `@card`
    mentions autocomplete via `@` dropdown and render as interactive chips in
    user bubbles; card chips open the card tab and file chips open the file tab.
    Assistant responses linkify full card IDs and unique prefixes (`#card/<id>`).
    Each exchange renders as a turn: the operator's message is a filled pine bubble with
    warm-white (`--card`) text on the right; Pi's reply sits under a quiet header (model,
    start time, duration with exact time on hover) above one folded summary line (`Worked through N steps · read F files · ran C
    commands · K exited non-zero`, zero parts omitted) and the answer, which offers Copy and,
    when it names a card, Open card. Expanding the summary shows long thoughts captioning the
    tools they led to, expanded by default with **Show less** and collapsing to the three-line
    clamp with **Show more** only after the operator collapses them, consecutive same-verb calls
    grouped (`Read 5 files`), and an errored tool opening the fold. A live Chat turn stays one
    calm line (`Running <arg>` or `Thinking`) with elapsed and Stop; expanding shows every
    streamed step and streams answer text below. Thoughts and opened or closed work and tool
    folds keep their state across live repaints, filter toggles and Summary/Timeline switches.
    `settled` is never a row and aborted turns say `aborted`. Older transcripts with no `user`
    entries open with an implicit turn and a truncated replay keeps its notice. The Log tab
    defaults to Timeline with its time gutter and flat rows and offers a Summary view that
    renders the same turn without an operator bubble; a live Summary opens the work fold so
    streaming reasoning is visible while the live activity line and elapsed time stay. Follow
    sticks to the bottom while live, **jump to live** appears when scrolled away, and scrolling
    up pauses following without a repaint pulling the reader back. Chat never renders a gutter.
    Tool touches pulse affected cards on the board. While Chat is in the background,
    its tab shows pine breath while Pi is working and an ochre mark when it has replied or
    needs the operator.
  - **Closed** — permanent and pinned beside Chat, cannot be closed (only the panel
    can). Its label carries the live count (`Closed <n>`). Selecting it renders the
    closed cards on demand in their own scrolling list with a filter ranked like the
    command palette; clicking a row opens a normal card tab. A closed card that has
    a parent or children carries a quiet family chip (`parent` or `N children`)
    beside its title; clicking the chip opens that card's tab, whose Family block
    lists the clickable parent and child chips. Closed cards stay in the snapshot
    and `⌘K`, but never occupy a board column.
  - **Files** — permanent and pinned beside Chat and Closed, cannot be closed (only
    the panel can). Its body renders on demand, and the selected board's session tree and status
    are fetched lazily on first selection and refetched when the selected board changes. It
    shows that board's session workspace tree with dirty marks from git status; file reads,
    writes, diffs and quick-open paths stay inside that board's workspace. Opening a file opens
    another tab.
  - **Report view** — not a panel tab: the command palette's **Open Report** action opens
    the report page for the current board as a full-width work-area view replacing the
    board, with **Show board**, **Back to board** and Escape returning to the board; the
    pinned tab strip stays `Chat · Closed <n> · Files` plus open card and file tabs, and
    opening Report creates no tab and leaves the panel's open state, active tab and
    drafts untouched. The view carries a persisted range control (7d, 30d, 90d, All,
    Custom local date inputs) and **Compare with previous period**, a headline strip with
    Throughput computed and p50 delivery time, retries per card and rework rate as em
    dashes until their cards land, then **Cumulative flow** with its finding title and
    direct band labels, **Throughput** day/week bars, retries, cycle time and burn-up.
    Loading, inline error with Retry keeping the last range, empty and small-n states are
    all rendered in the view.
  - **File tabs** — one per open file. Formatted (markdown, mermaid,
    syntax-highlighted code), raw, diff of uncommitted changes, and edit.
    Binary files render by kind: raster images inline, binary PDFs as a
    full-height document frame, everything else as a download. Save uses
    the files API and refuses if the file changed on disk (Pi
    edited it); the newer version is shown. Unsaved buffers use the same
    discard guard as card edit, including before `/reset`. Markdown in a
    file tab resolves relative links against that file's own directory: a
    relative file link opens or focuses the existing file tab (active or
    background, reopening the panel if closed, never a duplicate); a file
    plus `#fragment` link also scrolls the matching heading into view,
    with GitHub-style slug ids on rendered headings and `-1`, `-2` suffixes
    for duplicates; a trailing-slash directory link opens the Files tab,
    clears any hidden filter or Changes view, expands every ancestor down
    to that directory and scrolls its tree row into view (idempotent when
    already expanded). External URLs, `mailto:` and hash-only links stay
    ordinary browser links; relative targets that escape the workspace or
    are malformed render as plain text rather than in-app links.
  - **Code views** — whole-workspace views (uncommitted changes; later
    search) as tabs.
  - **Card tabs** — one per open card, holding what the studio sheet holds
    today (header, now strip, evidence, the dependency block, template-view
    content tabs followed by the fixed Edit / Log / Raw tabs; a card without
    usable `template_views` gets one `Card` tab with every body section).
    Opening a card, a file, or Focus chat **reopens the panel** on that tab
    if it was closed. Nothing covers the board: the sheet is retired when
    card tabs ship. Every card tab's header action row includes a quiet
    `info` control labelled **Card progress** (the same `.cinfo` treatment as
    column headers). Clicking it toggles a fixed `#card-progress` dialog
    anchored to the control, showing the card's title and short id,
    project/board, position, current step, run elapsed and the same ordered
    column stages as agent-seat hover with durations, live and rework markers
    (including repeated column visits after rework), for closed, failed,
    awaiting, non-running and running cards. The dialog has `role="dialog"`
    semantics, a scrollable body for long histories and never fabricates a
    seat `Pi` stat. Clicking the control again, Escape (returning focus to
    the control), outside pointerdown, switching or closing the card tab,
    closing the panel or changing boards dismisses it. Opening it never
    changes the active tab, edit buffer, log socket, selection, stored state
    or existing card actions, and board card faces gain no progress control.
- **Chat is a tab, so opening a file hides the conversation.** That is
  accepted. The Chat tab's background cue, and the context chip when you
  return, keep the loop. Split-pane (chat beside a file) is out of the first
  slice; the tab model must not preclude it.
- **Quick open.** `⌘P` / `Ctrl-P` opens a file into a tab (and the panel).
- **Focus chat.** `⌘L` / `Ctrl-L` or the command palette switches to the Chat
  tab (reopening the panel if closed) and focuses the composer.
- **State** is remembered per project for the panel layout: open/closed, width, tab strip and
  card tabs, active tab. Chat drafts and file edit buffers are scoped to `(project, board)` and
  never leak across boards; switching boards runs the unsaved-edit guard before resubscribing.
- **Session seat and header mark.** See **Agent pool**. Each served board has its own seat and
  mark. Two browser tabs on the same project and board share that board's session; either may
  send. The session stream is `/ws/session?project=<owner/repo>&board=<id>` and is never opened
  without a board.

### Report

The Report is a full-width work-area view opened by the command palette's **Open Report**
action and left via **Show board**, **Back to board** or Escape: it creates no panel tab and
leaves the panel's open state, active tab and drafts untouched, and report and board never
share width. The view takes the board's full flex area, hides the board and its navigator and
zoom controls, and carries a visible **Back to board** button in its top bar. **Show board**,
**Back to board** or Escape closes the view and restores the board's exact scroll position and
persisted zoom.
The view scrolls on `--canvas`; its content is `max-width: 1280px`, centred with canvas side
margins, and chart figures and sections sit on `--card` paper. Its layout runs top to bottom:
range and **Compare with previous period** controls (the 7d, 30d, 90d, All and Custom
local-date range is persisted per project; with no saved preference the default follows
recorded history from its first event through today, capped at 30 days, while explicit
choices stay exact and no option is highlighted for the default), four equal headline tiles
with 32px figures,
sparklines, deltas and `n` in each label line (Throughput computed, p50 delivery time,
retries per card and rework rate — p50 delivery time, retries per card and rework rate
filled with their current value and a delta against the previous period, or no delta when
the comparison is suppressed), **Board flow** as the full-width hero with its forwarding
ribbons and rework arcs, **Cumulative flow** and **Throughput** side by side stacking below
960px, **Retries by column**, **Cycle time**, and **Burn-up**. **Cumulative flow** carries its
finding title, direct band labels and per-column occupancy, and charts only the board's flow
columns (WIP): holding columns `closed`, `stranded` and `draft` are excluded from bands,
labels and findings, and a finding with no flow-column move falls back to `Work in progress
by column`; removed real flow columns stay labelled `(removed)`. When the axis starts before
the first recorded event the plot carries a quiet muted `No history before 20 Dec` note at
the left instead of a flat lead-in. **Throughput** remains the place closures are counted:
it draws day or week bars with its own `n` and, when comparing, the previous period's `n`. A
failed fetch renders inline with Retry keeping the last range. There is exactly one heading per chart; only Cycle
time, which groups several charts, carries a 12px muted section label, and no section label
sits above a single-chart section.

**Retries by column** is one chart, not a grid of small multiples. It draws one line per column that had any retry in the range in its Charts colour on one shared rate scale, directly labelled at the right end with collision avoidance; each line shows the trailing 7-day retry rate per card entering that column (daily samples up to 90 days, weekly buckets beyond). Compare is a dashed 35% ghost line. A compact cause split beside the chart for the hovered or selected column (defaulting to the worst-rate column) shows the four stacked causes in the Charts outcome colours: agent `stuck` rust, gate failure rust at 60% opacity, rework rust hatch, and gateway `unavailable` in `--faint`; human restarts and strands are separate counts in the section footer, never in the retry rate or cause stack. Columns with no retries are named in one quiet `No retries:` line; when every column is zero the section renders one honest empty state with no SVG, axes or cause bar. The chart carries one equivalent table view. Change markers for `.ai-harness/`, `.pi/skills/` and `AGENTS.md` are merged per local day into one diamond on a thin marker track above the retries chart with a count badge when more than one commit lands that day, and a hairline rule through the plot at the day's bucket centre; hover or focus shows a tooltip listing up to eight commit subjects and touched areas plus `+N more`, and only the latest marker carries a short default label when it fits without colliding; a `markers_error` shows a quiet `Markers unavailable · <error>` notice while the charts still render. When compare is on, the compare strip lists each column's current and previous rates with both `n` and shows a ratio only when both sides have at least five cards. When the selected range starts before 2026-12-23 the section shows the quiet approximation footnote "Before 2026-12-23 gateway failures were recorded as agent stuck."

**Board flow** is the Report's hero figure: the board's columns left to right as quiet
nodes in board order, then any columns already removed from the board faded at the end when
the range contains their events. Each node carries the column type mark from the column
vocabulary (`typeIcon` / `typeWord`: agent, human, command or coordinator), its display
name, the cards entered, the median time in the column, and the retry rate from the retries
module, with the compare range as a small moss-or-rust delta. Forward moves are smooth
Sankey-like ribbons in the source column's hue at 60%, width proportional to count and
tapered into the nodes; rework arcs leave the top of a node, land on the earlier column and
arc above the line in rust with per-pair curvature, so loss is visible at a glance.
`draft` and `stranded` appear only when entered, `closed` is not a node, and paired
transition events are not double-counted as forward moves. Hovering a ribbon highlights it
and dims the rest to 25%, with a tooltip naming the count and share. The figure's
`aria-label` is its finding sentence (heaviest forward edge, busiest rework pair, highest
retry rate), and an **Edge table** disclosure lists kind, from, to, count and share.
Clicking a node — or pressing Enter on it — scrolls the **Retries by column** chart's matching series and the **Where the time went** row for that column into view and highlights both. It
draws only through `ui/src/charts.js` primitives and tokens; `ui/src/flow.js` owns the
model, layout and SVG.

**Cycle time** follows the retries section and has two clocks, Lead and Delivery,
switched by the toggle in the section's 12px muted label row; it measures wall-clock time
only (no business days or working hours, with UTC day boundaries for the range). The
percentile figures sit beside the scatter in a two-column grid. **Percentiles** is a
large-figure row for p50, p85 and p95, never a table: nearest-rank over the closed cards in
the range, with each figure's `n` and the compare range's `n` beneath it, showing the before
range and its delta (or `n = N` suppression when either side has no closed cards or fewer
than five). Lead time runs from the `draft` → entry `ready` transition to `closed`; delivery
time runs from the first passing `answer` in `release` (falling back to the first
`release → deps` transition) to `closed`. Open cards are excluded and `n` counts closed
cards only; an empty range renders "no closed cards" instead of NaN. **Where the time went**
sits below as one horizontal stacked-bar chart on a shared time scale, with one labelled row per column in board order: the median per card for each closed card that visited the column, split into queueing (`ready`/`published`), working (`doing`, agent or command), gates, publish (`done`) and waiting on a human (`release`, any `awaiting` sub-column). Rows share one time scale rather than being normalised to 100%, with direct row and segment labels and one table view; the compare range adds a ghost row beside each current row without a second column anchor. **Scatter** places one point per card closed in the range — x is its UTC close date, y its cycle time on the selected clock, colour its `estimate` (s, m, l or unknown) and size its retries — with labelled p50 and p85 dashed reference lines; clicking a point opens that card's tab. Each chart carries its finding `aria-label` and a "View as table" disclosure.

**Burn-up** follows Cycle time and tracks a selected set of cards over the Report's active
range, in UTC days. Its editor takes card ids or unique id prefixes, a date range and a title
substring; matched cards list their mono short id and title, while unknown ids and ambiguous
prefixes stay inline in rust warnings. It shows only the selection field (with inline
warnings and matches) and a one-line explanation until the selection matches cards, with no
toggle, chart, axes, SVG or table; once a selection matches cards it reveals the chart,
toggle and table. The chart draws cumulative scope as muted steps and closed cards as moss
steps with a soft moss area, plus the p50 and p85 forecast dates from the last 14 days of
throughput labelled as an estimate with `n` (hidden below three closed cards, when finished,
or with no recent throughput). A **Burn-down** toggle swaps to a single thin rust
remaining line without rescaling or refetching. The selection — ids, from, to and title — is
stored per project at `harness:burnup:<project>`, normalising malformed values and
swallowing storage errors; the table disclosure lists date, scope, closed and remaining.

Every chart on the page renders at its measured container width in real pixels and reflows
when its container resizes, as **Charts** requires. Every visual rule for this page —
palette, marks, ghost compare, direct labels, gridlines, small-n and empty states,
formatters, interaction, motion and accessibility — is the **Charts** section.
This page adds no new visual rules; it composes only primitives from `ui/src/charts.js`.

### Overview

The header wordmark is a two-state **Board ⇄ Overview** toggle. It reflects the current
surface and clicking it switches surfaces; it keeps the board picker and freeze cues
available in both states, and the always-visible compact live glyph shows the needs-you
card count, boards working and a warning mark for estate health. Overview has its own URL
route that carries the origin `project` and `board`, so it is deep-linkable and a reload
returns to the same estate view with the same origin; **Back** or **Esc** returns to the
origin board with its scroll and zoom restored. Opened with no origin, Back/Esc falls back
to the default board. Drill-through from any board, attention item or search result opens
that destination, and **Back** returns to Overview. Board strips open their board, and
attention lines switch project/board and open the card tab in the panel. Overview creates no
panel tab and leaves the panel's open state, active tab and drafts untouched.

Overview is the estate-wide work-area view: one **GET /overview** snapshot rendered through
read-only links and column buttons only in v1 (every board link, attention item, popover card
row and search result is a link; column cells are focusable buttons or non-interactive spans;
the view offers no drag, move, freeze or edit controls). Its top is the **attention rail** across every
served project — oldest first, awaiting-human or failed cards as one compact link line per
item carrying the verb (`failed ×N` for failures, `awaiting_human` for humans), title,
`project/board`, the human step only for awaiting-human items, and age — followed by one
compact **status line**: the **health strip** (`model_backoff`, `pull_failed` and
`invalid_config` from the server; a client-synthesised `stream_disconnected` item while the
stream is down), or a quiet `All healthy` item when none apply, seat capacity (`used` of
`agents`, plus served project count), and one inline per-project throughput headline
(`closed_today`, including zero). There is no sparkline, global oldest fact or WIP list.

Below the status line, every served board renders as a board strip under the owner → project
→ board hierarchy: projects are grouped by owner from `splitProjectName(project.name)` in
first-occurrence snapshot order (projects without a slash and names starting with `/` share
one heading-less ownerless group), projects with no boards are omitted, each owner group
carries an `h3` heading only when the owner is non-empty, each project an `h4` label after
the first slash or the whole name (falling back to the project id), and each board one `h5`
board strip in snapshot order. Every board is shown, including silent, frozen and empty
boards: there is no `silent (N)`/`frozen:` quiet fold and no board name is hidden. Board
activity is one of five server-classified states — `working`, `needs_you`, `stalled`,
`silent` and `frozen` — with `frozen` winning every other state. Frozen boards are
deliberately parked and excluded from busy/silent judgement, and `stalled` is distinct from
`silent`: a board with a card in `doing` and no recent run looks alive but is not.
Thresholds come only from the snapshot's `thresholds` (`moved_seconds` 600 / 10m,
`stalled_seconds` 900 / 15m, `silent_seconds` 3600 / 1h); the browser never hard-codes
them. Silent and frozen strips set `data-inactive="true"` and render grey with faint/muted
tokens, while active boards keep an ink title; the server activity word is always printed
as text so state is never colour-only, and `stalled` keeps its ochre activity word.

Each board strip shows every declared column in declared order in one wrapping flex row with
no horizontal scroll. Each column cell shows the shared `displayName(col.id)` label (`plan` →
`Plan`, `menard-lang` → `Menard Lang`), one count computed from the server column's
`ready + doing + done + published` (`occ / wip` for limited columns, plain `occ` for
unlimited columns), with zero counts faint and the server `col.full` cue retained as an
ochre-soft well with a rust fraction. Counts are never split into ready/doing/done/published
and columns are not links (no column route). Column state comes only from the server
`col.state` — `blocked`, `human`, `waiting`, `ok` or `idle` — with missing or unknown states
presented as `idle`; the browser never derives state from cards or verbs. The state is shown
by colour and weight plus a small bundled Lucide icon beside the name (`blocked` `x` bold
rust, `human` `hand` bold tide, `waiting` `circle` bold ochre, `ok` `circle-dot` bold pine,
`idle` muted normal weight with no icon), never colour or weight alone. A column with at
least one in-flow card is a focusable button carrying `aria-haspopup="dialog"`,
`aria-expanded` and an accessible label naming the display name, count, state word and card
count; an empty column is a non-interactive span and opens no popover. Declared columns with
no cards still show their zero count, and a valid empty board stays visible as a strip rather
than disappearing.

Cards are not rendered on the strips. Hovering, focusing or tapping a column button opens
one fixed column popover (`#overview-col-pop`, `role="dialog"`) listing that column's
in-flow cards in snapshot order as compact link rows with verb chip, title, per-verb detail
and age; the popover stays open while the pointer or focus is in the cell or the popover,
and closes on leaving both, focusout, Escape (returning focus to the column button), outside
click, route change and stream repaint. Only one column popover is open at a time. Popover
rows drill through to the card on click or Enter with Back returning to the overview, and
they never open a stacked hover peek.

Below the board strips, when any board has in-flow cards, a **Cards in progress** panel
renders as a distinct card-surface section (hairline border, card radius and padding) with
no heading row and no total count — only `aria-label="Cards in progress"` on the section
for assistive technology; cards group owner → project → board with the owner in normal
case (as served) styled like the strip owner heading only when non-empty, the project as an
ink `h4`, each populated board as a bordered block whose `--well` header band carries the
board link and a right-aligned card count, followed by full-width hairline-divided rows on
card tokens; each row orders the verb/state chip, the card's column display name from
`displayName(card.column)` (`build` → `Build`, `menard-lang` → `Menard Lang`) as a neutral
metadata chip, the title link taking all remaining horizontal space and ellipsizing only
when exhausted, and a right-aligned nowrap tail grouping the optional per-verb detail
(which ellipsizes before the timing) and the age so the age stays fully visible at the far
right; a card with no column omits the column chip; no card ids, model/log-tail/seam tiles,
action buttons, WIP lists or sparklines are rendered in the panel and no new fetch is
added.

The attention rail keeps its **hover peek** built only from the snapshot's summary (the
card's verb, step, attempts and compact `last_run`: status, elapsed, model and clipped log
tail line); it never fetches a card, body, run summary or log path and opens no
subscription. Every in-flow card has exactly one server-derived verb: `running`,
`waiting_on_dependency`, `waiting_for_seat`, `awaiting_human`, `failed` or `delivering`. On
the board, a card's dependency wait prefers its required `waiting_reason` (the resolver's
cycle path, unknown/ambiguous ref or `failed dependency <id>` sentence, escaped) over seam
labels and `waiting_on` titles; `waiting_on_dependency` and `waiting_for_seat` name their
wait; a dependency wait prefers the card's escaped `waiting_reason` (cycle path,
unknown/ambiguous ref or `failed dependency <id>` sentence) over seam labels and
`waiting_on` titles; `awaiting_human` shows the human step with age; `failed` shows attempts
and last-run age; `delivering` shows an idea's open child count. A `running` card shows a
step with live elapsed, model and one log tail line on the board, and the overview never
mixes verbs or recomputes classification in the browser. Persistent **Cards in progress**
rows drill through to the card on click or Enter with Back returning to the overview. A
persistent row whose snapshot verb is `running` shows the same rich `#seat-detail`
agent-slot popover as a held board seat on hover or focus — loading then ready with title,
short id, project/board and position, live seat Pi status or `—` when unmatched, Step, Run,
and card stage history, card-fetch failure `Details unavailable` keeping the row title, and
report failure keeping card details with the history note — using only the existing card
and report fetch/cache and never passing the summary as a known card; it is placed under
the row with `aria-describedby="seat-detail"`, closes on leave, focusout, switching rows,
outside click, column popover, Escape (before leaving the overview), route change, Back and
stream repaint, and an agents repaint re-anchors and refreshes it. Non-running persistent
rows and the attention rail keep the compact snapshot hover peek; a running row never opens
both, column popover rows never open a stacked peek, and the rich detail and compact peek
are mutually exclusive.

The command palette searches the whole estate — every project,
board and card — and selecting a result drills through to its board or card. Data updates
from the same `GET /overview` snapshot and the single **`/ws/overview?since=<seq>`** stream,
which sends only full snapshots when they change; there is no per-board or per-card
subscription and no diff protocol.

### Pi's output (north star)

Chat and a card's Log tab both render Pi's transcript through one builder
(`entryHTML`), and today both read as a **log**: every thought, tool call and
answer is one timestamped row of equal weight. A real session shows the cost —
6 answers buried under 74 tool rows and 40 thoughts, each behind a
`2026-12-24 07:35:48` gutter that takes a third of the panel. Functional, not
calm. The direction is a **conversation** in Chat and a **timeline** in the
Log tab, built from the same parts.

**What already works and stays:** tool rows with icon, key argument and
duration; expanding a tool to see its output; markdown answers; card links and
board pulses on tool touches.

**Shipped in Chat and the Log Summary.** Chat renders turns through
`ui/src/turns.js`, and the Log tab's Summary / Timeline toggle
(`ui/src/logview.js`, default Timeline, per-browser `harness:log-view`) renders
the same answer-only reply through `ui/src/transcript.js` while Timeline keeps
the gutter and flat rows below.

**What reads as engineer-built:**

- **No turns.** The operator's prompts are not in the transcript, so a reload
  shows answers without questions, and an exchange ends in a grey `SETTLED`
  row rather than a boundary.
- **Flat hierarchy.** A one-line `ls` gets the same space as the paragraph
  that explains the root cause.
- **Raw thoughts.** The first line is the summary; the rest is escaped italic
  text, so a 4,000-character thought expands into an unformatted wall.
- **Alarm inflation.** A `grep` with no match exits 1 and gets the same red ✗
  as a tool that broke.
- **Log chrome in a conversation.** The absolute-time gutter belongs to an
  audit view, not a chat.

**Chat — the turn is the unit.**

```
                              ┌──────────────────────────────┐
                              │ Card 4f8496df is stuck. Why? │   you, pine bubble
                              └──────────────────────────────┘
  π  Pi · 07:35 · 4m 12s
  ┌ › Worked through 18 steps · read 6 files · ran 11 commands · 2 exited 1 ┐
  └──────────────────────────────────────────────────────────────────────────┘
  Root cause                                                    answer, prose
  4f8496df · Board navigator was stuck because …
  Copy · Open card
```

1. **Turns.** The operator's message is a filled pine bubble with warm-white
   (`--card`) text on the right.
   Pi's reply sits left under one quiet header: model, start time, how long
   it worked. No per-row timestamps; exact times on hover.
2. **Answer first, activity second, reasoning third.** A settled turn folds
   its work into one summary line (steps, files read, commands run, anything
   that needs attention). The answer below it is the content. Expanding the
   line shows the steps.
3. **Thoughts caption the work that follows.** Pi thinks, then acts on it.
   Each thought is a soft `--well` bubble, **markdown rendered**; long
   thoughts are expanded by default with an explicit **Show less** control,
   collapse to the existing three-line clamp with **Show more** only after the
   operator collapses them, and short thoughts keep no toggle. Thoughts and
   opened or closed work and tool folds keep their state across live repaints,
   filter toggles and Summary/Timeline switches. The tool calls a thought led
   to sit under it. The work reads as a narrative, not an interleaved log.
4. **Tools read as verbs.** *Read* `internal/cards/complete.go`, *Searched*
   "harvest refused", *Ran* `harness card edit …`; runs of one kind group
   ("Read 5 files"). Expanding keeps today's behaviour; output sits in a code
   block with copy, edits show as a diff. A tool **error** stays rust; a
   command that only **exited non-zero** gets a small ochre `exit 1` tag.
5. **Live is one calm line.** While Pi works, its live Chat turn stays one
   calm line with what it is doing now, the elapsed time
   (`Running harness logs 4f8496df -f · 0:42`) and Stop; expanding shows every
   step. A live Log Summary opens the work fold so streaming reasoning is
   visible while the live activity line and elapsed time stay. Streaming text
   gets a caret, not rows. Follow sticks to the bottom while live, **jump to
   live** appears when scrolled away, and scrolling up pauses following without
   a repaint pulling the reader back.
6. **Type carries hierarchy.** Proportional type at a readable measure for
   prose; monospace only for code, paths and commands. Colour has one job
   each: pine for the operator and success, ochre for attention, rust for
   failure.
7. **Actionable things look actionable.** Card ids are chips with the card
   title; family chips are clickable and switch board before opening the linked
   card tab; paths open a file tab; each answer offers Copy and, when it names a
   card, Open card.

**Log tab — the timeline stays.** A card run is audited, not conversed with:
the time gutter and every step are the point. It reuses the thought bubble,
verb tool row and output block, keeps its gutter, and gains a **Summary /
Timeline** toggle (Summary is the Chat turn shape, for a quick read of what an
agent did). Long thoughts render expanded by default with **Show less** and
collapse to **Show more** only after the operator collapses them; thought and
work/tool fold state survives live repaints, filter toggles and
Summary/Timeline switches. A live Summary opens the work fold so streaming
reasoning is visible while the live activity line and elapsed time stay, and
Follow/Jump and scroll-up-to-pause are unchanged. Command and land runs stay
terminal text.

**What landed.** Grouping entries into turns and steps, verb labels, the
summary line, the live line and answer actions are `ui/` work in
`ui/src/turns.js` and `ui/src/transcript.js`; the session appends the operator's
prompt to the transcript as a `user` entry, so turns keep their left-hand side
after a reload. The Log tab keeps its gutter and timeline rows by default and
gains the Summary / Timeline toggle: Summary renders the run as one answer-only
turn through the shared reply builder, Timeline stays the default, the choice is
stored per browser under `harness:log-view`, a live Summary opens the work fold
so streaming reasoning is visible, and command/land terminal runs show no
toggle. Thoughts and work/tool folds carry stable `data-fold-key` state across
repaints, filter toggles and view switches.

### Drawer (historical)

**Retired.** The full-height studio sheet and `#scrim` are gone; the card
surface is now the **card tab** in the project panel (above). The content
below is the card-tab body, kept as the live contract; the pure builders in
`ui/src/drawer.js` are unchanged. `ui/src/drawer.js` owns every card-face
decision as pure DOM-free builders (`drawerTitle`, `drawerMeta`, `nowStrip`,
`tailLines`, `factList`, `runOutcome`, `evidenceHTML`, `sections`,
`cardViews`, `cardTabs`, `cardTab`, `cardTabsHTML`, `cardViewsHTML`);
`ui/src/runs.js` owns the Log tab's run picker and timed run
header as pure builders (`runState`, `runMark`, `runLabel`, `runPickerHTML`,
`pickRun`, `formatStamp`, `runHeaderHTML`); `ui/src/transcript.js` owns the
transcript builders (`toolIcon`, `keyArg`, `durationText`, `gutterLabel`,
`nearBottom`, `exitCodeText`, `entryHTML`, `transcriptHTML`) and
`ui/src/ansi.js` owns chunk-safe `ansiHTML`; `main.js` only injects them and
owns sockets and clipboard. The live surface is the first thing you see; the
full log stays one tab away.

1. **Surface.** Retired as a sheet: the card face lives in a **card tab**
   inside the docked project panel. Tabs close with × or middle-click; a
   close with unsaved edits keeps the discard guard; the panel itself toggles
   from the header button, `⌘\` / `Ctrl-\` or the palette.
2. **Header.** Title with an ochre `.prio` dot iff `priority === "high"`; a
   receding `Column · Subcolumn · template` meta line where the sub-column
   carries its state icon (`SUB_ICON`: ready `circle`, doing `circle-dot`,
   done `check`, published `upload`) and the full id is a copyable `copy-id`
   button. When the card has a parent, a clickable parent chip (`parent ·
   <short id> · <title>`) sits under the meta line. Actions are icon buttons
   with hover labels (`title`/`aria-label`): submit `send` (draft only), delete
   `trash-2` (**Delete card**, every card except while running or with land
   history), restart `rotate-ccw`, reorder
   `chevrons-up`/`arrow-up`/`arrow-down`, refresh `refresh-cw`.
3. **Now strip.** Running: `step · model · elapsed` and a live 3-line log tail
   (`pre.now-log`, same WebSocket as the Log tab; model omitted for a command
   run). Awaiting: hand icon + step name + Pass/Fail opening the answer dialog.
   Failed cards render nothing here; the failure story is Evidence.
4. **Evidence.** Facts in the fact vocabulary from `card.js` `factEntries`
   (`branch` → `git-branch` + full ref, `sha` → full mono value, `url` →
   `link` + full link, `kv` → `key: value`; branch/sha copyable; `javascript:`
   never a link), last-run outcome (`ok` check/moss, `stuck`/`interrupted`
   x/rust) and `×N` when attempts > 1.
5. **View tabs (default: first view).** `cardViews(card)` reads the card's
   `template_views` (ordered `{ label, sections }`, with index-based ids
   `view-0`, `view-1`, …) and falls back to one `Card` tab with every `##`
   body section in card order when the field is missing, empty or malformed.
   This repo's story template declares `Brief`, `Plan` and `Review`, and its
   idea template declares `Shape` and `Refine`.
   `sections(body)` splits on `## `; each view tab renders only its named
   sections in view order through `renderMarkdown`, skips missing headings,
   escapes headings and labels, and shows an empty state when a view yields
   no sections. Mermaid renders only after its view pane is shown: hidden panes
   keep their `pre.mermaid` source unparsed until the user switches to that tab,
   then the pane's diagrams render once. The dependency block
   `#d-deps` sits above `#card-tabs` outside every pane, and a stale saved
   sub-tab resolves through `cardTab(card, wanted)` to the first current tab.
   The **Family** block sits at the top when the card has a parent or children:
   the clickable parent chip and the derived child chips, each showing
   `title · short id · position` (column and sub-column, or `closed`). Clicking
   any family chip switches `#board-select` and the board stream to the linked
   card's owning board first when it differs (through the unsaved-edit guard,
   like seat selection), then opens or focuses that card's tab by card id.
6. **Fixed tabs.** Edit keeps the raw YAML+markdown textarea and
   stale-revision banner; Log keeps the full live follow of the selected run;
   Raw renders `JSON.stringify`. A fixed top bar holds the timed
   header (`#run-head`), which is also the run switch (`#run-switch`: click
   to drop down the run picker `#run-picker`; choosing a run, clicking away
   or `Escape` closes it), and the filter/status/follow controls; only the log
   body (`#d-log`) scrolls, and nothing inside it scrolls on its own. The
   filters show only for transcripts and Follow only while the run is live.
   The picker lists every run newest-first, labelled `Column · Step [· Kind] · attempt N` with
   a live/ok/bad state mark, defaults to the run in flight else the latest,
   and keeps the operator's selection when a new run appears. The header shows
   `column · step`, model (agent runs only), `×N` past attempt 1 and
   `started <local time>`, ticking a live elapsed while in flight or showing
   `ended <local time> · took <duration>` and the outcome mark once ended;
   command and land runs also show their exit code.
   Selecting a row requests `format=transcript` — the live run over
   `WS /ws/logs?run=…&format=transcript`, an ended run once from
   `GET /logs?run=…&format=transcript`, and a run with no log as
   `no_run_log` in `#log-status` with the header still visible. Agent runs
   render entries as they land: assistant text as sanitised markdown,
   thinking in the shared thought bubble with long thoughts expanded by default
   and an explicit **Show less** / **Show more** toggle, tool calls as
   one-line rows (icon, name, key argument with workspace paths relative to
   the clone and ellipsised, duration and ok/failed mark at the right; the
   row itself expands the result inline, with a truncation notice; failed
   calls rust and open by default, a running call spins), and retry/error/settled/stderr/note as quiet system rows (errors
   rust). A time gutter offsets each entry from the run's start with local time
   on hover. Filters hide/show thinking and tool results; thought and work/tool
   fold state survives live repaints, filter toggles and Summary/Timeline
   switches. Follow sticks to the bottom while live, a `jump to live` control
   appears when scrolled up, and scrolling up pauses following without a repaint
   pulling the reader back. A Summary / Timeline toggle appears only for agent
   transcripts: Timeline is the default gutter/timeline view, Summary renders
   the run as one Chat-style turn with its header, work and answer, and a live
   Summary opens the work fold so streaming reasoning is visible while the live
   activity line and elapsed time stay; the choice persists per browser under
   `harness:log-view` (the Thinking and Tool results filters stay per-tab and
   are not persisted). Chat's live turn keeps its single calm line with elapsed
   and Stop intact.
   Command and land runs, and runs with neither a transcript nor saved events,
   fall back to monospaced terminal text (`.log-body.terminal`) with ANSI colours mapped
   to the token palette, `harness:` lines styled as quiet notes, rendered
   incrementally as chunks arrive. Agent runs recorded before transcripts existed
   rebuild their transcript from saved events on first read and show the timeline. `ui/src/runs.js` holds the picker and
   header decisions (`runState`, `runMark`, `runLabel`, `runPickerHTML`,
   `pickRun`, `formatStamp`, `runHeaderHTML`),
   `ui/src/transcript.js` holds the transcript builders, and `ui/src/ansi.js`
   holds `ansiHTML`. Raw keeps `JSON.stringify`. Fields are no longer a
   frontmatter table.

Pine marks the active tab; the Primer coral underline is gone.

Peek (`Space`) is deferred to a later card: it would show a floating hero
card with the diagram or log + Pass if awaiting, without committing to the
sheet.

New card: title + template chips. Raw markdown is an advanced
disclosure. Creating opens Edit.

### Empty states

Empty is a designed sentence, not italic grey.

- Board with no projects: "Nothing is served. Add a project from the command palette (⌘K)." (no inline button).
- Empty `doing` in an agent column: omit the band.
- Empty draft: "New card starts here."
- Empty closed list: "No closed cards"; a filter that matches nothing: "No matches".
- Log with no run: "This card has not run yet." (the `#run-picker` empty state).

No humour. No mascots. Craft, not cute.

### Keyboard (shipped)

Parity with the mouse for the verbs we already have.

| Key | Action |
|---|---|
| `⌘K` / `Ctrl-K` | Command palette: jump to a card by title or id, switch board, new card, submit / restart / delete the focused card (delete hints `any column`), change agent slots, open Files tab, view Changes, open Report view, show board, restart and rebuild harness, reload board definitions, quick open file, zoom in / out, reset zoom, fit board |
| `⌘P` / `Ctrl-P` | Quick open file |
| `⌘S` / `Ctrl-S` | Save active file in editor |
| `j` / `↓` | Next card |
| `k` / `↑` | Previous card |
| `l` / `→` | Next column |
| `h` / `←` | Previous column |
| `Enter` | Open the focused card as a tab in the project panel (reopening it if closed) |
| `⌘\` / `Ctrl-\` | Toggle the project panel |
| `Escape` | Close overlays and dialogs only (shortcuts overlay, run switch, palette, quick open, confirm dialogs); the panel stays unless toggled |
| `Escape` | Close overlays and dialogs only (shortcuts overlay, run switch, palette, confirm dialogs); the panel stays unless toggled |
| `⌘L` / `Ctrl-L` | Focus the Chat tab in the project panel (reopening it if closed) |
| `Escape` | Close overlays and dialogs only (shortcuts overlay, run switch, palette, confirm dialogs); the panel stays unless toggled |
| `n` | New card |
| `+` / `=` | Zoom the board in |
| `-` | Zoom the board out |
| `0` | Reset the board zoom to 100% |
| `?` | Toggle the shortcuts overlay |

The `?` overlay is generated from the same binding table (`ui/src/keys.js`)
the handler reads, so the map and the overlay cannot drift. Keys are suppressed
while focus is in an input, textarea or contenteditable, except `Escape` and the
arrows inside the palette input. Linear's lesson: board and list share a map;
we have one view, so one map.

`Escape` closes overlays and dialogs only; the blocking restart overlay ignores
it (and outside clicks) until the harness returns or the timeout offers Reload.

**Deferred to a later card** (listed here so they are not advertised as live):
`Space` peek, `⌘Enter` submit / Pass when awaiting, `[` / `]` reorder, `g` then
`c` jump to closed, `a` then a number pool resize, split-pane (chat beside a
file), and with the chat slice: focus chat and palette row for focus chat.
`Space` peek, `⌘S` save edit (file tab and card edit), `⌘Enter` submit / Pass
when awaiting, `[` / `]` reorder, `g` then `c` jump to closed, `a` then a
number pool resize, split-pane (chat beside a file), and with the session
slice: `⌘P` / `Ctrl-P` quick-open a file and palette rows for open file /
focus chat.
`Space` peek, `⌘S` save edit (file tab and card edit), `⌘Enter` submit / Pass
when awaiting, `[` / `]` reorder, `g` then `c` jump to closed, `a` then a
number pool resize, split-pane (chat beside a file), and with the session
file slice: `⌘P` / `Ctrl-P` quick-open a file and palette rows for open file.

### What we will not copy

- Trello cheerful palettes, drag-tilt, Unsplash covers. **Do** steal the
  *idea* of a cover: ours is generated from the card (task graph, live log,
  sha), never from a stock photo.
- Jira left-strip rainbow.
- Linear dark-first indigo, Inter Display, "descriptions are not on cards".
- Monday rainbow columns and equal-loud everything. Visually rich ≠
  colourful chrome.
- GitHub Primer, including `github-markdown-css` as the card body.
- A second view (list, timeline, calendar) **instead of** the board. This
  product *is* the board. Richness happens *on* the board. The project panel
  is not a second product: it is the operator's conversation and files
  **beside** the board, and it closes. A Cursor-like studio that hides the
  board is refused.

## Implementation notes

Out of scope for this document to land; constraints for whoever does:

- **Presentation needs snapshot fields the board face visualises.**
  `CardRef` carries `facts`, `depends_on`, `waiting_on`, `waiting_reason`, `running`,
  `awaiting`, `failed`, `attempts` and an optional compact `last_run` (`id`,
  `column`, `step`, `kind`, `attempt`, `started_at`, `ended_at`, `outcome`,
  `model`; absent when the card has never run, and no `summary`, `log` or
  `exit_code`). It deliberately carries no body / diagram, checklist
  progress or card content (Browser safety). The body half is settled:
  doing cards lazy-fetch `GET /cards/{id}` once while doing and cache it
  until they leave doing; `ui/src/covers.js` extracts the `## Task graph`
  mermaid source, `## Tasks` progress (`taskProgress`) and the latest log
  line (`lastLogLine` over a bounded `appendTail` buffer). The board cover
  renders through `makeDiagrams(loader, { quiet: true })` so an unparseable
  plan diagram leaves no cover and no `.mermaid-error`, while the drawer
  keeps its error box. The ribbon follows the existing `WS /ws/logs?card=`
  stream and updates in place without re-rendering the board.
- **Token foundation shipped.** `ui/public/style.css` declares the
  linen-and-pine palette and the spacing, radius and shadow tokens on `:root`;
  no colour literal survives outside `:root`, the header sits on the canvas,
  and colour carries pipeline meaning only (pine/tide/ochre/rust/moss/fjord).
  Column width is 296px, the header carries the action mark, derived display
  name, `occupied / wip` fraction and occupancy wash, and empty sub-columns
  collapse into the header stepper. **Card faces shipped.** `ui/src/card.js`
  holds the pure card-face vocabulary (`subOf`, `face`, `shortBranch`,
  `hostPath`, `truncate`, `factEntries`) with no DOM or markup; `html.js`
  composes the five faces (`compact`, `hero`, `evidence`, `failed`,
  `awaiting`) and the fact gems (`branch`, `sha`, `url`, `kv`) and no longer
  emits the short UUID or tag pile. Ready and holding cards are compact; doing
  with a live `last_run` is the pine hero with model · step · live elapsed
  (ticked in place, no re-render) and `×n` when `attempt > 1`; done/published
  show the state icon and facts; failed shows rust `outcome · step`, `×n` when
  `attempts > 1` and facts; awaiting shows tide hand + step display name.
  The wire has no column attempt budget and no human action `prompt`, so the
  hero shows `×n` rather than `n of m` and awaiting shows the step name rather
  than the question; `CardRefRun` has no summary either, so a failed card
  degrades to `outcome · step` or the rust mark when there is no run.
  Schibsted Grotesk ships as `font.woff2`, card prose is
  `ui/public/prose.css`, and the Lucide subset (including `link`) is behind
  `icon()` in `ui/src/icons.js`.
- **Column definition popover shipped.** `ui/src/columninfo.js` owns the pure
  body builder (`columnInfoHTML`) and viewport placement (`infoRect`) with no
  DOM, and `ui/src/column.js` holds the new column vocabulary (`typeWord`,
  `typeIcon`, `attemptRungs`, `actionAttempts`). `ui/src/filelinks.js` owns the
  pure workspace path policy (`workspacePath`, `fileHref`, `filePathFromHref`,
  `pathLinkHTML`, `linkifyPaths`, `linkifyProsePaths`, `boardFilePath`) used by
  prompt paths, `run` scripts, prose mentions and the board footer.
  `main.js` keeps the coverage-exempt wiring: the `.cinfo` header button, fixed
  `#col-info` placement, click swap/toggle, outside pointerdown, Escape focus
  return, board scroll close, resize re-placement, re-render sync, and the
  `#file/` click branch that closes the popover before `openFileTab`.
  `columninfo.test.ts` pins every rendered section, omission, escaping, path
  links, footer and geometry branch; `filelinks.test.ts` covers validation,
  encoding, tokenising, protected prose zones and board ids; `column.test.ts`
  covers the vocabulary helpers; `html.test.ts` pins the info button
  (`data-act="col-info"`, `data-col`, `aria-haspopup="dialog"`,
  `aria-expanded`, `aria-label`); `main.test.ts` drives open, swap, Escape,
  outside pointerdown, scroll, resize, board re-render, board switch, a
  popover file link opening the file tab and closing the popover, and an
  invalid `#file/` href opening nothing; `style.test.ts` pins the overlay
  surface, two-column grid, narrow collapse, scrollbar, tokens, gate rails,
  footer, file-link states, button states and reduced-motion rule; and
  `icons.test.ts` pins `info`, `shield-check`, `list-checks` and `arrow-right`.
  Popover prose fields render as DOMPurify-sanitised Markdown through `renderMarkdown`
  with `code` styled from `--well` in `ui/public/style.css`, while structured values
  stay escaped monospace.
- **Agent pool ships as seats, a stepper and an inline notice.**
  `ui/src/seats.js` owns the pool rules (`truncate`, `cardIndex`,
  `seatModel`, `poolStep`, `seatTarget`, `seatCardSummary`, `mergeSeatIndex`)
  and `ui/src/elapsed.js` owns `timedRun`, `elapsedText` and `runElapsedText`
  (live open run, static ended run, null for a missing/unparseable start or unparseable end).
  `ui/src/html.js` renders one seat per slot from the merged board and
  off-board index: `seatModel` uses `runElapsedText`, `.elapsed` is emitted
  whenever a duration is non-empty, and `data-started-at` only marks live open
  runs. `ui/src/main.js` keeps `state.seatCards` separate from
  `state.seatHoverCache` and, for held cards outside the selected board index,
  fetches `GET /cards/{id}` once when first seen (deduped while loading, reused
  across unchanged `(piStatus, logUrl)` signatures and board repaints),
  refreshes when that signature changes, prunes released or now-on-board
  entries, drops stale responses, keeps the previous summary on refresh
  failure and retries failed lookups only on the next agents snapshot. Failed
  lookups never show `#pool-notice`; loading or failed seats fall back to the
  short id. Ready off-board summaries feed `seatsHTML` and `seatDetailSeat`
  through `seatIndex()` but never seed `state.seatHoverCache` or pass as a
  known card. The header carries a − / + stepper that only sends a real pool
  change and a `#pool-notice` span that fades resize failures inline
  (`ui/src/notice.js`) instead of `prompt()` / `alert()`. Held seats widen to
  show the truncated title and column when the pool is four or fewer; the
  compact seat keeps the duration nowrap with no extra margin, and below 900px
  the seats collapse to a `held / slots` count.
- **Seat selection follows card ownership.** `seatTarget(current, card)`
  returns `{switch}` and `{project, board}` for the card's owner, or null
  when `project.name` or `board` is missing. Same-board seats call
  `openCard(id, "log")` without a pre-fetch; cross-board seats reuse the
  seat-hover detail cache (or fetch `GET /cards/{id}`), drop stale results
  via `state.seatNav` and `state.boardEpoch`, pass the unsaved-edit guard,
  call `selectBoard(target)` (which syncs `#board-select` and its stream)
  and open the card log only if that target landed. Failures and ownerless
  cards show `#pool-notice`. Tests: `seats.test.ts` pins `seatTarget`;
  `main.test.ts` locks same-board direct open, cross-board switch-before-open,
  newer-seat and manual-board races, lookup failure, missing owner, and the
  declined unsaved guard.
- **Agent seat hover detail shipped.** `ui/src/seathover.js` owns the pure
  model and markup (`hoverRange`, `selectCardHistory`, `columnStages`,
  `cardStep`, `seatDetailHTML`, `cardProgressHTML`) with an explicit clock, no
  DOM, fetch or storage, and escaped card/report strings. `seatDetailHTML` and
  `cardProgressHTML` share the head, meta, stats and stage helpers so their
  markup cannot drift; card progress renders only `Step` and `Run`. `html.js` gives held seats
  `data-slot`, an aria-label without the UUID (including the seat duration)
  and no native `title`, emits `.elapsed` for static ended runs too, and stamps
  only live open `.elapsed` spans with `data-started-at` from the merged index
  run.
  `main.js` keeps the coverage-exempt wiring: delegated mouse/focus entry on
  `#agents`, lazy `GET /cards/{id}` then `GET /report` with a 15-second cache
  and in-flight dedupe, cache invalidation and in-place refresh on board and
  agents snapshots, focus restoration across `#agents` repaints, a one-second
  in-place elapsed and popover update, placement through `columninfo.js`
  `infoRect`, and dismissal on pointer leave/blur, outside pointerdown,
  Escape before report close (keeping focus), seat click/removal and
  column-info open. Hover/focus never fetches `/runs` or `/logs`, never opens
  a card or tab and never writes storage. Tests: `seathover.test.ts` pins the
  pure stages, fallback, escaping and states; `html.test.ts` pins the seat
  attributes and elapsed stamp; `style.test.ts` pins the overlay surface,
  tabular timings, ochre rework badge and placement outside `#board-shell`;
  and `main.test.ts` drives lazy fetch, request scope, keyboard parity,
  caching/dedupe, dismissal, in-place ticking, snapshot invalidation, focus
  preservation, both failure degradations and seat click.
- **Card-tab progress detail shipped.** `ui/src/html.js` appends the quiet
  `info` button (`data-act="progress"`, `aria-haspopup="dialog"`,
  `aria-expanded="false"`, label/title **Card progress**) after the existing
  card actions on every card state. `ui/public/index.html` places the hidden
  `role="dialog"` `#card-progress` after `#seat-detail` and before
  `#restart-overlay`, outside `#board-shell`; `ui/public/style.css` gives the
  popover a fixed clickable surface and scrollable `.card-progress-body` from
  the linen-and-pine tokens with no motion and no blue links. `main.js` owns
  the coverage-exempt wiring: click toggle, placement through `columninfo.js`
  `infoRect`, resize placement, re-anchor or close across `#d-actions`
  repaints, focus return on Escape, dismissal on outside pointerdown, tab
  switch/close, panel close and board switch, and a one-second in-place
  elapsed tick preserving body scroll without fetching. The loader is shared
  with seat hover (`loadCardDetail`): card progress uses the active tab's
  card, lazily fetches only `/report`, shares the 15-second cache and in-flight
  dedupe, and keeps report failure an error state (`Details unavailable`)
  while hover keeps its ready-with-note fallback; failed reads delete in-flight
  entries instead of becoming cache hits. Tests: `seathover.test.ts` pins the
  card-progress states, escaping, repeated visits and omitted `Pi`;
  `html.test.ts` pins the control on every card state and action order;
  `style.test.ts` pins the overlay tokens, clickability, scroll body,
  placement and open `.cinfo` state; `main.test.ts` drives open/render,
  repeated build visits, toggle and every dismissal path, focus return, stale
  fetch guards, report errors, shared cache and 15-second expiry, resize,
  re-anchor across refresh, the in-place tick and unchanged tab/edit/action
  state.
- **Structural card family links shipped.** `ui/src/family.js` holds the pure
  family vocabulary (`familyWhere`, `familyLabel`, `familyTarget`) with no DOM,
  markup or module state: positions name the column and optional sub-column,
  prefix the board only when it differs from the current board, labels prefer
  the title and fall back to the short id, and `familyTarget` returns
  `{id, board, switch}` or null so one helper owns the board-switch decision.
  `ui/src/html.js` exports `familyChipHTML` and `familyFaceHTML`, and
  `cardHTML` renders the parent chip then the child chips in API order on board
  and Closed faces with escaped summaries and safe `#card/<id>` hrefs, emitting
  no family markup when a card has neither relative. `ui/src/drawer.js` exports
  `familyBlockHTML`, and `#d-family` above `#d-deps` renders the labelled
  Parent and Children rows (cleared when no card is active); `ui/src/main.js`
  passes the current board through faces, closed view and panel, returns early
  for `.family-chip` in the `#board` and `#closed-tab` handlers, and handles
  chips in the delegated document listener through `openFamilyLink`, which
  opens same-board relatives directly and for cross-board relatives runs
  `mayLeave()`, awaits `selectBoard`, verifies `state.boardEpoch === epoch + 1`
  and `state.board === target.board`, then opens the relative's card tab.
  `ui/public/style.css` keeps family chips on existing tokens and wraps long
  rows inside faces and the Family block. Tests: `family.test.ts`,
  `html.test.ts`, `closed.test.ts`, `drawer.test.ts`, `style.test.ts` and
  `main.test.ts` cover the model, escaping, face/closed/panel markup, token
  styling, click precedence, cross-board switch-before-tab, the unsaved-edit
  guard and a superseded switch.
- **100% UI coverage holds.** `ui/test/style.test.ts` asserts the token
  palette, the no-raw-colour scan, the canvas header, the self-hosted font
  and the retargeted rails/spacing decisions; `card.test.ts` exercises the
  face vocabulary and `html.test.ts` pins each face (ready / doing / done /
  failed / awaiting), the cover shell and `coverHTML`; `covers.test.ts`
  exercises `taskGraph`, `taskProgress`, `lastLogLine` and `appendTail`
  including hostile, empty and boundary cases; `diagrams.test.ts` pins the
  quiet cover mode beside the default error box; `icons.test.ts`,
  `prose.test.ts`, the binary-asset handler test and `bundle.test.ts` cover
  the new modules. The hero elapsed tick and the cover/ribbon wiring live in
  coverage-exempt `ui/src/main.js`, with `elapsed.test.ts` and the
  `data-started-at` markup test proving the timer can recompute it without
  a board re-render, and the pure extraction/markup tests proving the cover
  contents.
- **Command palette and keyboard flow shipped; browser dialogs retired.**
  `ui/src/palette.js` owns pure ranking and row markup (`paletteItems`,
  `paletteHTML`), `ui/src/focus.js` owns board traversal and clamping
  (`boardCards`, `columnOrder`, `moveFocus`, `moveColumn`), `ui/src/keys.js`
  owns the one binding table behind both `keyAction` and `shortcutHTML`, and
  `ui/src/confirm.js` owns the delete / restart / discard descriptors and
  dialog body, with delete titled **Delete card**; the palette's delete row
  hints `any column`. `main.js` wires ⌘K / Ctrl-K, `j`/`k`/`h`/`l`/arrows, Enter, `n`,
  `?` and Escape, paints `.card.focus` and scrolls it into view, and runs
  palette actions through the drawer's shared action runner. `guard` in
  `ui/src/edits.js` is async and swappable via `setAsk`; `#d-actions` delete
  and restart open the in-app `#dlg-confirm` dialog instead of native
  `confirm()`, and a failed new-card POST uses `showNotice` on `#notice`
  instead of `alert()`. `palette.test.ts`, `focus.test.ts`, `keys.test.ts`,
  `confirm.test.ts`, `edits.test.ts` and `style.test.ts` pin the behaviour,
  the escape paths and the pine focus rings / overlay plane tokens.
- **Restart and rebuild shipped.** `ui/src/restart.js` owns the pure outage
  state machine and overlay copy (`RESTART_POLL_MS`, `RESTART_TIMEOUT_MS`,
  `startRestart`, `restartStep`, `restartView`); `ui/src/palette.js` and
  `ui/src/confirm.js` carry the action and dangerous confirmation;
  `ui/src/main.js` suppresses socket reconnect notices, stops streams, polls
  health through the outage, reloads once and shows the timeout with the log path
  and manual Reload; `ui/handler.ts` stamps the UI process identity only on
  `POST /api/system/restart` and serves assets with `cache-control: no-store`.
  `restart.test.ts`, `palette.test.ts`, `confirm.test.ts`, `api.test.ts`,
  `main.test.ts`, `handler.test.ts` and `style.test.ts` pin the copy, states,
  handshake and overlay contract.
- **Reload board definitions shipped.** `ui/src/reload.js` owns the pure picker
  and fallback model (`replaceProjectBoards`, `chooseReloadBoard`);
  `ui/src/api.js` owns `reloadProject`; `ui/src/boardpicker.js` owns picker
  markup (`boardPopoverHTML`) with a disabled selector placeholder when no
  boards remain; `ui/src/palette.js`
  owns the `reload-board` row; `ui/src/main.js` pulls and fetches only the current
  project, preserves workspace state on the still-served path via
  `snapshotAndStream()`, closes transient popovers, runs the unsaved-edit guard
  before fallback or the empty state, and shows the inline notice on failure.
  `reload.test.ts`, `api.test.ts`, `palette.test.ts` and `main.test.ts` pin the
  selector replacement, fallback, empty state, preservation and failure paths.
- **Header board picker sizes to its longest label.** `ui/src/boardselect.js` owns the pure label and width model (`boardOptionLabel`, `boardSelectLabels`, `boardSelectWidth`, `BOARD_SELECT_STATUS_PX`); `ui/src/boardpicker.js` renders the trigger and popover HTML from the same `boardOptionLabel`; `ui/src/main.js` routes every board picker update through `renderBoardPicker`, measures each label with a hidden `.board-select-measure` mirror span, sets the inline width from the widest label plus selector chrome including the reserved status cue, and remeasures on `document.fonts.ready`. `header .board-trigger` has no `max-width` cap and is `flex: 0 0 auto`, so the trigger never shrinks or clips; `#chat-model` keeps its own 120px cap. `boardselect.test.ts`, `boardpicker.test.ts`, `main.test.ts` and `style.test.ts` pin the label/width math, wiring, shrink and font-ready remeasure, and the CSS rules.
- **Dependency wait cue and column wait shipped.** `ui/src/boardpicker.js` exports
  `WAITING_DEPS_TEXT` (`Waiting — dependencies unpublished`); `ui/src/html.js` renders
  `.cue.waiting-deps` only on a ready card whose `waiting_to_start` is true and
  `ui/public/style.css` gives `.waiting-deps` the same quiet muted 11px rule as
  `.waiting-frozen`. `ui/src/columninfo.js` reads optional `col.definition.wait` and renders
  the `Wait` section with its escaped `published` field list only when declared, as
  `.ci-sec.ci-wait`; `html.test.ts`, `columninfo.test.ts` and `style.test.ts` pin the cue,
  the definition section and the shared quiet declarations.
- **Board freeze picker, banner and cues shipped.** `ui/src/boardpicker.js` owns the pure
  model and markup (`FROZEN_BANNER_TEXT`, `WAITING_FROZEN_TEXT`, `boardStatus`,
  `boardGroups`, `boardTriggerModel`, `boardTriggerHTML`, `boardPopoverHTML`,
  `boardListFromSnapshot`, `applyFreezeResponse`, `applyBoardSnapshot`, `isBoardFrozen`,
  `freezeActionFor`, `freezeTargetForAction`, `freezeRequestBody`, `readyCardWaiting`):
  grouped project rows, the disabled empty placeholder row, exact banner and waiting copy,
  and freeze/resume payloads (`{project, board}` for one board or `{}` for all).
  `ui/src/boardselect.js` reserves `BOARD_SELECT_STATUS_PX` in the trigger width;
  `ui/src/api.js` owns `freezeBoards` / `resumeBoards`; `ui/src/palette.js` owns the four
  freeze/resume rows after **Toggle navigator** with `board`/`all boards` hints;
  `ui/src/html.js` renders the quiet `Waiting — board frozen` cue only on ready cards in
  frozen agent-action columns; `ui/public/index.html` holds the header `.board-picker`
  trigger plus `#board-popover` and the in-flow `#board-banner`, with token surfaces and
  quiet waiting styles in `ui/public/style.css`. `ui/src/main.js` keeps the coverage-exempt
  wiring: grouped popover rendering through `boardPopoverHTML`, outside pointerdown and
  Escape dismissal, focus restored to the toggled row after a repaint, disabled controls
  while a freeze call is in flight, `POST /api/boards/freeze` and `POST /api/boards/resume`
  body selection, banner and board status updates without disabling board or card controls,
  and server refusals shown in the notice area. `boardpicker.test.ts`,
  `boardselect.test.ts`, `api.test.ts`, `palette.test.ts`, `html.test.ts`,
  `style.test.ts` and `main.test.ts` pin the pure model, exact copy, grouped rows, payloads,
  focus restore, banner visibility, non-blocking controls, refusal notice and waiting cue,
  leaving every module at 100% coverage.
- **Add project shipped.** `ui/src/addproject.js` owns the pure normalisation, validation and
  preflight copy (`normalizeProjectInput`, `projectInputError`, `inspectSummary`,
  `inspectErrorText`, `projectErrorText`, `emptyBoardsHTML`); `ui/src/api.js` owns
  `inspectProject` and `addProject`; `ui/src/palette.js` owns the `add-project` row;
  `ui/src/main.js` owns the dialog preflight/merge/guard flow, sequence-guarded stale
  responses and the palette empty state. `#dlg-add-project` and `.empty` carry non-italic
  copy styled from existing tokens. `addproject.test.ts`, `api.test.ts`, `palette.test.ts`,
  `main.test.ts` and `style.test.ts` pin the copy, forms, blocked preflight states,
  registered shortcut, merge, guard, stale responses and empty state.
- **Project setup wizard shipped.** `ui/src/setupwizard.js` owns the pure wizard model
  (`defaultPreferences`, `preferenceError`, `preferencesPayload`, `prefsFromProposal`,
  `setupStartState`, `nextStep`, `pollDecision`, `needsSetupCopy`, `startErrorText`,
  `pollErrorText`, `applyErrorText`, `finishErrorText`, `safeCompareURL`, `setupTitle`,
  `setupPhaseText`, `setupElapsedText`, `setupActivityStatus`, `setupActivityHTML`,
  `setupBodyHTML`, `setupActionsHTML`, `setupError`, `commandsHTML`, `proposalFilesHTML`)
  with no DOM, fetch, timers, clock or storage; `ui/src/api.js` owns `startSetup`,
  `setupSession`, `cancelSetup`, `applySetup` and `finishSetup`; `#dlg-setup` and `.setup`
  styles live in `ui/public/index.html` and `ui/public/style.css`; `ui/src/main.js` owns the
  add-project hand-off, polling timer, token and stale-response guards, dialog controls,
  focus restore, setup body repaint preserving focused control id and `.setup-activity` scroll
  position, and the `replaceProjectBoards`/`registeredChoice`/`mayLeave()` registration flow.
  `setupwizard.test.ts`, `api.test.ts`, `addproject.test.ts`, `main.test.ts` and
  `style.test.ts` pin the steps, defaults, actions, pending labels, exact `not_merged` copy,
  compare-link safety, escaping, edit/cancel/Escape rules, live phase/elapsed/activity copy,
  quiet threshold, focus/scroll preservation, guard/selector/no-notice rules and token-only
  styles.
- **Dependency threads shipped as an SVG overlay.** `ui/src/html.js` exposes
  `depMatch` and `blocksOf` alongside `depIndex`, and `ui/src/threads.js`
  holds the pure edge and geometry vocabulary (`threadEdges`, `anchors`,
  `threadPath`, `threadsSVG`) with no DOM or measurement. `ui/src/main.js`
  keeps only the coverage-exempt wiring: `paintThreads()` measures the focus
  and visible target cards against `main#board`, creates or reuses the single
  `#threads` SVG child, and redraws on board render, hover/focus, scroll
  (one `requestAnimationFrame`) and resize. `pointer-events: none` keeps
  clicks on cards; end-caps carry the target label in an escaped SVG
  `<title>`. `threads.test.ts` pins edges (depends and blocks, satisfied
  pine vs ochre, prefixes, duplicate refs, unknown/ambiguous refs), anchor
  edges, path clamps and end-cap stacking; `html.test.ts` covers `depMatch`
  and `blocksOf`; `style.test.ts` pins the overlay and thread/end-cap tokens
  and the removal of the old `.card.dep-of`/`.card.blocks` highlight.
- **Project panel and card tabs shipped; studio sheet retired.**
  `ui/src/panel.js` owns the panel model (`panelKey`, `clampWidth` 360px–60%,
  `defaultPanel`, `loadPanel`, `savePanel`), `ui/src/tabs.js` owns the kind
  registry and list operations (`KINDS`, `tabModel`, `tabLabel`, `openTab`,
  `closeTab`, `focusTab`, `reorderTabs`, `restoreTabs`, `tabsToIds`,
  `tabStripHTML`), and `ui/src/zoom.js` owns the board zoom model and control
  markup. `main.js` keeps per-card state in `state.tabs` (card, runs, log
  buffers, unsaved `editText`), keeps one active log socket, restores tabs per
  project after the first board snapshot, and wires the header toggle,
  `⌘\` / `Ctrl-\`, palette rows, drag resize, tab close / middle-click / drag
  reorder, the floating zoom control and the zoom gestures. `ui/src/drawer.js`
  still holds the pure card-face builders (`drawerTitle`, `drawerMeta`,
  `nowStrip`, `tailLines`, `factList`, `runOutcome`, `evidenceHTML`,
  `sections`, `cardViews`, `cardTabs`, `cardTab`, `cardTabsHTML`,
  `cardViewsHTML`); `#card-tabs` and `#card-views` are the dynamic tab hosts
  inside `#card-tab`, `#d-deps` stays above them outside every pane, and only
  the fixed Edit/Log/Raw panes exist in `index.html`; `actionsHTML` renders
  labelled Lucide icon buttons and `metaBits` is gone; `SUB_ICON` in `ui/src/column.js` maps sub-columns to
  state icons. `panel.test.ts` and `tabs.test.ts` pin the new seams,
  `drawer.test.ts` and `style.test.ts` pin the panel structure and the
  retired `#scrim`/sheet.
- **Run picker and timed header shipped.** `ui/src/runs.js` owns the Log
  tab's pure vocabulary (`runState`, `runMark`, `runLabel`, `runPickerHTML`,
  `pickRun`, `formatStamp`, `runHeaderHTML`); `main.js` fetches
  `GET /cards/{id}/runs` in `refreshCard()`, resolves the sticky selection
  with `pickRun`, re-fetches the list on an `end` message so the picker flips
  to the ended state, and repaints the live `#run-head` elapsed on the
  existing tick timer. `ui/test/runs.test.ts` pins the state, mark, label,
  picker, selection, stamp and header branches and `style.test.ts` pins the
  empty collapse, run-state tokens, active row and tabular header elapsed.
- **Run timeline shipped.** `ui/src/transcript.js` owns the Log tab's
  transcript vocabulary (`toolIcon`, `keyArg`, `durationText`, `gutterLabel`,
  `nearBottom`, `exitCodeText`, `entryHTML`, `transcriptHTML`); `entryHTML`
  renders exactly one entry so `main.js` appends per entry and merges a tool
  end onto its start row instead of re-rendering. `ui/src/ansi.js` owns
  chunk-safe `ansiHTML`, carrying open SGR styles and a dangling escape across
  text-log chunks. `main.js` requests `format=transcript`, renders agent runs
  as transcript entries and command/land runs as terminal text, owns the
  thinking/tool-result filters, follow scroll and `jump to live` control, and
  styles `harness:` terminal lines as notes while `#run-head` carries the exit
  code. `ui/test/transcript.test.ts` and `ui/test/ansi.test.ts` cover every
  builder and edge case; `style.test.ts` pins the `.run-*`/`.terminal` tokens,
  the ANSI token classes, the extended no-raw-colour scan and the static
  spinner under reduced motion.
- **Chat tab and turns shipped.** `ui/src/chat.js` owns draft persistence keys,
  slash command parsing (`/new`, `/reset`, `/model`, `/compact`) and completions,
  composer mode (idle send vs busy stop/steer/queue), message body building
  with optional context chips, history navigation (`↑`/`↓`), unread/working
  tab cues (`cue-working`, `cue-replied`), and transcript rendering
  (`chatUserHTML` renders the operator's pine bubble and `chatEntryHTML` remains
  the flat row helper). `ui/src/turns.js` owns the turn model: grouping entries
  into turns and steps (`stepsOf`, `turnsOf`), counts and labels (`summaryText`,
  `groupLabel`, `groupHTML`), quiet Chat turns around the shared reply builder
  (`turnHTML`, `clockTime`, `turnDuration`, `liveElapsed`), the live turn line
  (`liveActivity`, `liveTurnHTML`) and answer actions (`answerCardId`,
  `answerActionsHTML`). `ui/src/session.js` holds the session view model and
  model list helpers. `ui/src/chatmodel.js` owns the header model select's state
  and option markup (`chatModelState`, `chatModelOptionsHTML`), with
  `chatmodel.test.ts`, `main.test.ts` and `style.test.ts` covering the select.
  `ui/src/keys.js` binds `⌘L` / `Ctrl-L` to `focus-chat`,
  and `ui/src/palette.js` exposes "Focus chat". `main.js` wires the persistent
  Chat tab, the selected board's `/ws/session?project=&board=` stream, composer events, history,
  inline slash menu, draft storage in `localStorage` keyed by `(project, board)`, incremental turn updates that preserve
  open folds, the in-place 1 s live elapsed tick, Stop (`/api/session/abort`)
  and Copy/Open card on answers. `chat.test.ts`, `turns.test.ts`,
  `session.test.ts`, `keys.test.ts`, `palette.test.ts` and `tabs.test.ts` pin
  the behaviour at 100% lines and functions. `style.test.ts` pins the pine
  operator bubble's warm-white contract, the specificity win over `.prose`, and
  the AA contrast of its links, code and chips.
- **Board session seat, composer mentions, and card pulses shipped.**
  `ui/src/session.js` adds `sessionSeatState` for the selected board and `ui/src/html.js` renders
  `sessionSeatHTML` with the `sparkles` icon, idle outline, pine working breath, and ochre replied
  dot.
  `ui/src/mentions.js` provides `mentionCandidates`, `mentionToken`, `parseMentions`,
  `contextFromMentions`, and `mentionChipHTML`. `ui/src/links.js` linkifies card IDs
  in assistant text and transcript rows (`linkifyCardIds`), and `ui/src/transcript.js`
  exposes `textTransform` and `toolLinks` hooks. `ui/src/pulse.js` detects harness tool
  touches (`harnessTouch`, `touchesWithin`, `resolveTouch`, `pulseClass`), triggering a
  card pulse or outline under `prefers-reduced-motion: reduce`. Delegated handlers open
  card tabs and file tabs from chips and `#card/` links.
- **Card prose is ours.** `ui/public/prose.css` styles `.prose` in the same
  tokens, replacing `github-markdown-css`; keep DOMPurify + strict Mermaid
  (`ui/src/main.js`). Mermaid on the *board* (thumbnails) uses the same
  chunk and the same sanitiser.
- **Tokens live in CSS custom properties** on `:root`, named by role
  (`--pine`, `--well`), not by Primer (`--bgColor-accent-emphasis`).
- **Lucide** via a bundled subset behind `icon()`, not a CDN, not the whole
  set in RAM; later cards rewire call sites instead of text glyphs.
- **Column width** is 296px, inside the 280–320px range, leaving room for the
  header gauge and the hero card's task-graph cover and log ribbon.
- Light is v1. Dark is a later generation from the same three knobs, not a
  second hand-authored sheet.
- **Files, file tabs, code views and editor chunk shipped.**
  `ui/src/session.js` wraps `/session/*` endpoints (`tree`, `file`, `status`, `diff`, `writeFile`),
  all addressed with both `project` and `board`, and status stream reducers (`statusReduce`, `recheckPaths`). `ui/src/files.js` owns the lazy tree
  vocabulary (`treeNodes`, `toggleExpand`, `setChildren`, `setLoading`, `filtered`, `gitMark`,
  `treeHTML`) and Changes view (`changesHTML`). `ui/src/filetab.js` manages tab modes (`modeFor`,
  `languageFor`, `extOf`, `isRasterImage`, `isPDF`) and the stale/dirty state machine
  (`tabReduce`, `fileTabHTML`), including the inline image and PDF document frames.
  `ui/src/languages.js` holds the pure extension-to-language table (`languageFor`,
  `SUPPORTED_LANGUAGES`) and `ui/src/codemirror-languages.js` maps ids to CodeMirror parsers
  inside the lazy chunk. `ui/src/quickopen.js` provides fuzzy rank and directory walk (`walk`,
  `matchAndSort`, `quickopenHTML`). `ui/src/editor.js` wires CodeMirror 6 loaded lazily via
  on-demand bundle `public/editor.js` (`makeEditor`, `editorSpec`, `editorKind`): formatted source
  files mount read-only and Edit mounts editable, while formatted markdown keeps the rendered view.
  Keyboard shortcuts `⌘P` / `Ctrl-P` (quick-open) and `⌘S` / `Ctrl-S` (save)
  are wired into `ui/src/keys.js`.
- **Project panel shell, Chat, card tabs and Files are shipped.** Conceptual
  and [ADR-0009](adr/0009-project-sessions.md) bind the board session; this document
  binds the chrome (right of the board, tabs, closable, full-size board with
  zoom controls, card tabs retiring the sheet, permanent Chat, Closed and Files tabs).
  `tabs.js`'s `KINDS` registers the chat, closed, card, files and file tab kinds,
  and `panelTabs` builds the strip from the saved ids with Chat, Closed and Files
  pinned ahead of them; the Files tree and status load on first selection. Chat and
  the Files frame read the selected board's `/ws/session?project=<owner/repo>&board=<id>` stream. File
  highlighting has no CDN. The files API must never serve a path outside that board's session
  workspace.
- **Thought bubbles, verb tool rows and Chat turns shipped.** `ui/src/transcript.js`
  exposes `thoughtLong` with `THOUGHT_LINES = 3` / `THOUGHT_CHARS = 180`,
  `toolVerb`, `toolExit` and `entryKeys`: thoughts render as sanitised markdown
  in a `--well` `.thought` bubble, long thoughts expanded by default with an
  explicit **Show less** control and collapsing to the existing
  `-webkit-line-clamp: 3` clamp with **Show more** only after the operator
  collapses them; short thoughts keep no toggle. Tool rows read as Read /
  Edited / Wrote / Searched / Ran with the raw name as fallback, and a shell
  result ending `Command exited with code N` (N ≠ 0) shows an ochre `exit N`
  tag instead of the rust error while real errors stay rust and open. Stable
  `kind`/`at` occurrence keys feed internal `foldOpen` and give each thought,
  tool result, turn work fold and tool group a `data-fold-key`; per-tab `folds`
  Maps capture open/closed `<details>` and thought `aria-expanded` state before
  repaint, so state survives live repaints, filter toggles and Summary/Timeline
  switches and resets with the run or conversation. `ui/src/main.js` delegates
  `data-thought-toggle` (Show less / Show more, `aria-expanded` and the fold map
  write), `data-copy-output` (raw `<pre>` text to the clipboard with the
  app-level `Copied.` notice), `data-stop-session` and `data-copy-answer` from
  the one `#panel-body` listener, so Chat and a card's Log tab share the
  transcript vocabulary. `ui/src/turns.js` renders settled Chat turns with a
  pine operator bubble, quiet Pi header, one folded summary line (an errored
  tool opens it; a non-zero command only adds its count) and answers with Copy
  and, when a card resolves, Open card; live Chat turns stay one activity line
  with elapsed and Stop while expanding shows every step, and `main.js` diffs
  turns incrementally while preserving keyed folds and ticking elapsed in
  place. The Log tab keeps its time gutter and timeline rows as the default,
  gains a per-browser persisted Summary / Timeline toggle (`harness:log-view`)
  whose Summary view renders the run through `replyTurnHTML`, opens the work
  fold while live so streaming reasoning is visible with the activity line and
  elapsed time, keeps Follow/Jump and scroll-up-to-pause unchanged, and hides
  the toggle for command/land terminal runs and Raw.

## Open decisions

- Peek (`Space`) vs only the card tab (today: the card tab). Recommended:
  both, with peek = hero face.
- Command palette: settled — shipped in v1 with card/board/action search,
  focused-card submit/restart/delete, agent-slot resize, Toggle panel and the
  work-area view switch (**Open Report** / **Show board**). Pass/fail stays in
  the card surface, and interrupt waits on an API verb. Open file / focus chat
  join the palette with the session slice.
- **Project panel layout: settled.** Right of the board; everything is a tab
  (Chat permanent, Files, file tabs, code views, card tabs); closable;
  full-size board beside the panel with zoom controls; remembered per project. Chat is not pinned to
  the bottom and not a third column. Split-pane is later.
- Board session chrome: settled as above; wire and runner messages wait on the
  board-session slice (Technical **Open Technical topics**).
- Hero-card covers are **settled**: only `doing` cards lazy-fetch
  `GET /cards/{id}` once and cache it until they leave doing (`ui/src/covers.js`
  extracts the task-graph thumbnail and `n / m` ticked Tasks); a running card
  follows `WS /ws/logs` into a bounded in-place ribbon; quiet Mermaid keeps an
  unparseable cover off the board. (`CardRef.last_run` is settled: the
  snapshot carries the compact run summary.)
- **Pi's output: settled.** Chat groups consecutive same-verb calls, collapses
  a settled turn's work unless a tool errored, omits zero summary parts, and
  keeps the Log tab's gutter/timeline as its default view beside the persisted
  Summary view (one answer-only turn).
- Dark theme: not v1.
- Closed-list density: the pinned panel tab with a filter is settled; revisit
  virtualisation only if a real night's closed list measures slow.

## Sources

- Linear — [Board layout](https://linear.app/docs/board-layout),
  [Display options](https://linear.app/docs/display-options),
  [Brand](https://linear.app/brand),
  [Method](https://linear.app/method/introduction),
  [Press](https://linear.app/now/press),
  [Command menu](https://linear.app/changelog/2019-12-18-new-command-menu),
  [How we redesigned the Linear UI (2024)](https://linear.app/now/how-we-redesigned-the-linear-ui),
  [A calmer interface (2026)](https://linear.app/now/behind-the-latest-design-refresh)
- Atlassian — [Elevation](https://atlassian.design/foundations/elevation),
  [DESIGN.md](https://atlassian.design/DESIGN.md),
  [Tokens](https://atlassian.design/components/tokens/all-tokens),
  [DnD](https://atlassian.design/components/pragmatic-drag-and-drop/design-guidelines/),
  [Jira customize cards](https://support.atlassian.com/jira-software-cloud/docs/customize-cards/),
  [Jira configure columns](https://support.atlassian.com/jira-software-cloud/docs/configure-columns/),
  [Trello card component](https://developer.atlassian.com/cloud/trello/guides/components/card-components/),
  [Trello brand guide](https://www.atlassian.com/blog/trello/the-how-and-why-behind-trellos-visual-brand-guide)
- GitHub — [Projects board layout](https://docs.github.com/en/issues/planning-and-tracking-with-projects/customizing-views-in-your-project/customizing-the-board-layout),
  [Primer color](https://primer.style/product/primitives/color/)
- Plane — [Layouts](https://docs.plane.so/core-concepts/issues/layouts),
  [Display options](https://docs.plane.so/core-concepts/issues/display-options)
- Height — [Product](https://height.app/product) (live fetch failed, Dec 2026)
- monday.com — [Kanban](https://monday.com/features/kanban),
  [Kanban View](https://support.monday.com/hc/en-us/articles/360000661379-The-Kanban-View)
- ClickUp — [Kanban setup](https://help.clickup.com/hc/en-us/articles/40674788220311-Set-up-a-Kanban-board-for-task-tracking)
- Taiga — [Kanban overview](https://community.taiga.io/t/the-5-min-kanban-module-overview/122)
- Superhuman — [Docs identity](https://blog.superhuman.com/docs-new-visual-identity/)
- Lucide — [Design language](https://lucide.dev/contribute/icons/design-principles)
- Scandinavian — [Swedish design (sweden.se)](https://sweden.se/culture/arts-design/swedish-design),
  [Visit Sweden](https://visitsweden.com/what-to-do/design-architecture/design/enduring-appeal-swedish-design/),
  [SI 10 principles](https://ru.sweden.se/kultura/iskusstvo-i-dizajn/shvedskij-dizajn-10-glavnyh-principov),
  [NGV Nordic Cool](https://www.ngv.vic.gov.au/wp-content/uploads/2015/02/NordicCoolLabels-web.pdf)
- Craft / Things — [Pragmatic Engineer on Craft](https://newsletter.pragmaticengineer.com/p/design-first-software-engineering),
  [Cultured Code on Things 3](https://www.tapsmart.com/features/the-classic-app-things/)
- This repo — `ui/public/style.css`, `ui/public/index.html`, `ui/src/html.js`,
  `ui/src/main.js`, `ui/package.json`, `ui/test/style.test.ts`
