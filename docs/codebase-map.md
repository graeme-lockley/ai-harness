# Codebase map

A curated guide for an agent starting cold. Read this before exploring the tree; read the
design docs it links to for the why. Not generated, not part of the spec spine's authority
order — a working aid kept fresh by `internal/docsguard/codebase_map_test.go`.

**Path convention.** Backticks that start with `api/`, `cmd/`, `internal/`, `runner/`, `ui/`,
`docs/`, `.ai-harness/`, `.pi/` or `scripts/` and contain a `/` are treated as repo-root-relative
paths and stat-checked by the guard. Write real paths, no leading `./`, and never write the
two-word command name (hyphenate it as `harness-server`) — a docs guard rejects the spaced form.

## Contents

- **Owners — Go** — api, cmd/*, internal/*
- **Owners — runner** — runner/src/*.ts
- **Owners — UI** — ui/src/*.js, ui/*.ts
- **Recipes** — common change recipes
- **Traps** — known sharp edges
- **Links** — design docs and references

Use `rg` to find a row instead of reading the whole file.

## Owners — Go

| Path | Owns | Entry points | Tested through | Gotcha |
|---|---|---|---|---|
| `api` | Wire types, params and enums generated from OpenAPI (cards, `/report`, logs, sessions), plus hand-written ID helper | `api.gen.go` types; `api/id.go` `ID` | table-free pure `Valid()` tests | `api/api.gen.go` is generated — edit the spec, then `go generate ./api` |
| `cmd/harness` | CLI client: cards, runs, logs, agents, events, depends, session reads and session verbs | `run` (thin `main` wrapper), session file commands in `main.go`, session verbs in `cmd/harness/session.go` | `httptest` server stubs, injected `osExit`/`getenv`/HTTP client | keep `main` a wrapper so `run` stays 100%-coverable; `session --project` resolves the single project from `/health` for cat/ls/diff |
| `cmd/server` | Process wiring: flags, store, project registry, coordinator, HTTP/WS server, land, session service, session file adapters and the hidden `__restart-updater` mode | `run`, `runMain`, `updaterMode` | injected `deps` struct fakes; `httptest` | test seams exist only via `deps`; no live Pi in tests; the hidden updater mode is dispatched before flag parsing; `sessionfiles.go` is the only place knowing both `sessionws` and `sessionfiles` |
| `internal/agents` | Agent slot pool size N, persistence to `server.yaml`, health view | `New`, `(*Pool).Set`, `Agents` | `SlotLister` stub, package config path | writes through `serverconfig.SaveAgents` |
| `internal/board` | Parses/validates `harness.yaml`, board YAML and column/step semantics | `ParseBoard`, `ParseConfig`, `LoadProject`, `Column` methods | table tests on YAML text | columns carry steps, gates, wip, rework, publish step |
| `internal/boardstream` | Hub pushing board snapshots, agents view, log and transcript tails to WS subscribers | `New`, `(*Hub).Serve`, `ServeAgents`, `ServePush`, `FollowLog`, `FollowTranscript`, `Changed` | `fakeConn` / `logConn` in-process | `Changed` wakes subscribers; slow ones are dropped |
| `internal/buildscript` | Test-only guard that `scripts/build.sh` removes Bun compile temp files from `runner/` and `ui/` on exit | `build_test.go` | copied script under `t.TempDir()` with stub `go` and `bun` | no non-test file: adds no statements to coverage; stubs only, no real Bun, build or network |
| `internal/cardfile` | Card file frontmatter parse/apply/render and reserved fields | `SplitFront`, `Parse`, `Front.Fields`, `Front.FieldsAs`, `Apply`, `Render`, `Reserved` | pure text round-trip tests | reserved frontmatter keys belong to the harness; `FieldsAs` keeps declared text fields as their YAML source text |
| `internal/cards` | Card resource: rows, history, flow, dispatch, publish, pull, restart, logs, workspace binding, agent prompt appendix | `Service` methods `New`/`Move`/`Submit`/`Flow`/`Dispatch`/`Complete`/`Publish`/`Pull`; `appendix`/`cardText` | `stubDefs`, `stubGit`, `stubWorkspaces` | workspace path is `<dir>/<project>/ws<n>` (`filepath.FromSlash(project)`) in `internal/cards/run.go`; the appendix inlines the card (whole file except `build`, which gets its working sections) |
| `internal/coordinator` | Loop moving cards through the board; card, agent, land, publish steps | `New`, `(*Loop).Run`, `NextMove`, `Wake`, `WakeAll` | fake cards/boards/executor; pure `NextMove` table tests | stands cards before everything else; stranded cards retry |
| `internal/depends` | Answers "what is this card waiting on?" from declared `depends_on` refs | `Resolve`, `Declared`, `ListRefs`, `Blocks` | pure table tests over card maps | closed names resolve; cycles and failed deps still wait; `ListRefs` keeps non-text entries as their rendered text |
| `internal/docsguard` | Test-only guards pinning docs, prompts, skills, templates, CLI help and the codebase map | `docs_test.go`, `codebase_map_test.go` | `read`, `assertContains`, `assertAbsent` | no non-test file: adds no statements to coverage; pins sentences, so only add text |
| `internal/gatescript` | Test-only guard pinning `.ai-harness/gates/coverage.sh`, `task-graph.sh`, `has-commits.sh`, `pr-title.sh`, `named-tests.sh`, `runner-test.sh`, `ui-test.sh`, `fixup.sh`, `rebase-before-review.sh` and the build verifiers `gofmt.sh`, `generated.sh`, `facts-sha.sh`: race-in-coverage Go gate, 8-node task graph cap, fetch-only-when-missing has-commits, pr_title Conventional/length gate, Approach named-tests lock gate, install-before-test, mechanical fixup, conflict-aborting pre-review rebase, verifier failures | `gatescript_test.go` | copied scripts under `t.TempDir()` with stub `go`, `bun` and `gofmt`, real git repos for fixup, stub `git` elsewhere | no non-test file: adds no statements to coverage; stubs only, no real Bun, install, test or network |
| `internal/execute` | Runs command and agent steps in card workspaces, off the coordinator loop; stages the card, requirements and review diff/commits under `.harness/` | `New`, `(*Executor).Run`, `prepare`, `stage`, `ChildEnv` | `fakeGit`, `fakeAgents`, stub mirrors | `prepare` clones to `<dir>.clone`, renames into place, excludes `.harness/`, freshens; every run clears `.harness/` output, requirements and review files |
| `internal/gitclient` | Runs the git commands the server needs on project clones and workspaces, including a branch's review diff, commit log and instruction-path history | `Exec` methods `Clone`, `Pull`, `Freshen`, `Status`, `Reset`, `Land`, `Rebase`, `Conflicts`, `IsAncestor`, `Review`, `CommitsTouching` | `internal/testgit` bare repos, real git | `repos/` is pull-only; land runs in the card workspace; `Review` reads `origin/main...HEAD` and `origin/main..HEAD`; `CommitsTouching` reads `refs/heads/main` read-only and re-filters the half-open window in Go |
| `internal/githubrepo` | Parses and normalises GitHub repository URLs and redacts credentials from error text | `Parse`, `Redact`, `RedactText`, `Repo.Name`, `Repo.URL` | pure URL and redaction table tests | error text hides credentials from URL and `@` tokens through shared `RedactText`; owner+repo is the identity |
| `internal/httpserver` | Sync HTTP API (`/boards`, `/cards/*`, `/report`, `/logs`, `/session/*`, `/agents`, `POST /projects/refresh`, `POST /system/restart`), `/ws/*` streams and session stream, guard, error bodies, runner handler mount | `New`, `(*Server).Handler`, `Guard.Allow`, `Set*` setters, `SetSystemRestart`, `RestartRequested`, `SessionService` (REST + `GET /ws/session`) | `httptest` + `stubCards`/`stubLogs`/`stubReporter`/`stubPool`/`stubSessionFiles`/`stubSessions`/`stubRestart` | guard checks Host and Origin; errors carry a code string; restart handshake headers are validated before the service; `raw=1` streams with `nosniff` and forces HTML/SVG to `text/plain` |
| `internal/logging` | Builds the server `*slog.Logger` from level/format and opens the log file | `New`, `OpenFile`, `Discard` | `bytes.Buffer` writers, temp paths | follow Technical **Server logging**; never log credentials or card bodies |
| `internal/project` | Project registry: project rows, mirrors, board/template loading, refresh | `New`, `(*Registry).Register`, `ByName`, `Served`, `Start`, `Refresh`, `Pull`, `Boards`, `Definitions` | `stubGit`, `testgit` repos, temp store | projects only ever have the `serving` state; `redactErr` delegates to `githubrepo.RedactText` |
| `internal/requirements` | Checks a card against its column's `card` gates (fields, sections, checklists) | `For`, `(Requirements).Check`, `CheckAll`, `Section` | pure table tests over fields/body | closed names and resolved values are ignored |
| `internal/report` | Board card history query for a date window: cards, reportable events, runs and instruction markers from the pull-only mirror | `New`, `(*Service).Report`, `attachMarkers`, `markerAreas`, `Mirror`, `MarkerGit` | temp SQLite store, `stubDefinitions`, `stubMirror`, `stubMarkerGit`, query seams | one pass per table; never selects body/summary/log/transcript; malformed timestamps skipped; `markers` degrade to `[]` with redacted `markers_error` and `WARN report markers unavailable` while cards are kept |
| `internal/runner` | Runs agent steps and project sessions: spawns `harness-runner`, serves its WS, writes transcript | `New` (`Hub`), `Run`, `Session`, `ServeHTTP`, transcript writer | `testdata/fakerunner` stand-in, `httptest` | inherited env is stripped before spawning; session runners get no `HARNESS_RUN_ID` |
| `internal/runtime` | Process-local snapshot served by `GET /health` | `New`, `(*Snapshot).Health`, `SetListen`, `SetStore`, `SetAgents`, `SetSessions`, `ProbePi` | stub listers/agents/sessions, temp paths | `PROJECT_HOME`/`SYSTEM_HOME` drive paths |
| `internal/serverconfig` | Reads and updates `$SYSTEM_HOME/server.yaml`: models, agents, session idle | `Load`, `Parse`, `SaveAgents`, `ModelNames`, `Model`, `SessionIdleDuration` | temp files, bad-YAML cases | `server.yaml` is the only writable server config |
| `internal/session` | Project session resource: one live Pi per project, lifecycle, idle exit, transcript replay/stream, slash operations | `New`, `ManagerWorkspaces`, `HubRunner`, `Status`, `Send`, `Watch`, `Abort`, `New`, `Reset`, `SetModel`, `Compact`, `Health`, `EndAll` | fake projects/workspaces/runner/models/cards; package seams for OS and timers | session seat is independent of the agent pool; never-used status does not clone; transcript lives at `runs/<project>/session/session.transcript.jsonl` |
| `internal/sessionfiles` | File-shaped session workspace operations: tree, text/raw reads, atomic writes, status and unified diff | `New`, `(*Service).Tree`, `Read`, `Open`, `Write`, `Status`, `Diff` | fake `Workspaces` over temp dirs, `internal/testgit` repos | every path goes through `Workspaces.Resolve`/`Path`; content and diffs cap at 1 MiB; writes refuse symlinks, `.git` and stale versions |
| `internal/sessionws` | Persistent per-project session workspace: the clone, its status, reset and path confinement | `New`, `(*Manager).Ensure`, `(*Session).Dir`, `Status`, `Reset`, `Resolve` | stub `Projects`/`Git`, `internal/testgit` bare repos | clone lives at `workspaces/<owner>/<repo>/session` and is never a `workspaces` pool row |
| `internal/startscript` | Test-only guard that `scripts/start.sh` starts both binaries, forwards server args and env, and stops both on exit or signal | `start_test.go` | copied script under `t.TempDir()` with stub `harness-server` and `harness-ui` | no non-test file: adds no statements to coverage; stubs only, no real server, UI or ports |
| `internal/store` | Harness SQLite store: open, migrate (goose), `Mutate`, `Seq` | `Open`, `(*Store).Mutate`, `Seq`, `DB`, `Migrated` | temp SQLite files; migration up/down tests | migrations live in `internal/store/migrations` and are embedded via `//go:embed` |
| `internal/systemrestart` | Validates restart handshakes against the source checkout, serialises requests, writes the 0600 handoff spec and runs the detached updater (stop exact PIDs, wait for ports free, pull, build, start server and UI and dial each address until it accepts, clean up fresh children) | `Plan`, `NewService`, `(*Service).Accept`, `LoadSpec`, `Run`, `DefaultUpdaterDeps` | temp source fixtures, injected plan/process/command/clock/port-free/dial/signal seams | only accepts `<root>/bin/harness-server`; hidden `__restart-updater` mode; updater logs redacted timestamped lines to `logs/restart.log` without spec path or server argv; readiness after start is a TCP dial, never a bind check; refuses while a request is in progress |
| `internal/syshome` | Resolves `$SYSTEM_HOME` and its directory layout, including `logs/restart.log` | `Resolve`, `Ensure`, `Layout` accessors (`ServerLog`, `RestartLog`) | pure `getenv` injection, temp dirs | no host env reads inside: inject `getenv`; restart log is distinct from `server.log` |
| `internal/template` | Parses and validates card templates under `.ai-harness/templates` | `Parse`, `LoadDir`, `Template.FieldOrder`, `Template.TextFields` | YAML/markdown text tests, this repo's templates | templates declare sections, fields and checklists |
| `internal/testgit` | Builds local bare git repos and commits for tests | `Bare`, `Commit`, `Write`, `Run` | self-tests with failing `testing.TB` fake | test-only; production code never imports it |
## Owners — runner

| Path | Owns | Entry points | Tested through | Gotcha |
|---|---|---|---|---|
| `runner/src/outcome.ts` | Classifies a Pi assistant error as unavailable (gateway/transport) or stuck | `classifyOutcome` | `runner/test/outcome.test.ts` pure | single match list for transport tokens, HTTP 402/429/502/503/504/529 and billing/quota phrases (`insufficient_balance`, `insufficient balance`, `exceeded your monthly quota`) |
| `runner/src/pi.ts` | Spawns Pi in RPC mode and frames its JSONL stdout | `Lines`, `startPi`, `Pi` | `runner/test/fake-pi.ts` | splits on LF only, never U+2028/2029 |
| `runner/src/protocol.ts` | Runner wire messages from `docs/runner/protocol.yaml` | `envelope`, `parse`, one-shot and session payload types | pure round-trip tests in `runner/test/session.test.ts` | keep in step with the protocol README/AsyncAPI |
| `runner/src/session.ts` | One-shot run and live project session: dial the server, start Pi, forward output, report/stream | `optionsFromEnv`, `runSession`, `sessionOptionsFromEnv`, `runProjectSession`, `entry` | `runner/test/session.test.ts` against `Bun.serve` | token is single-use; session mode never sends `result`; grace period before SIGKILL; board Pi runs use `--no-skills` with one `--skill .pi/skills/<name>` per workspace skill directory except `harness-session` |
| `runner/src/main.ts` | Runner process entry: dispatches one-shot or session mode from env and exits with its code | `main` | not directly (exercised via build/bundle) | thin entry; logic belongs in `session.ts` |
## Owners — UI

| Path | Owns | Entry points | Tested through | Gotcha |
|---|---|---|---|---|
| `ui/src/ansi.js` | ANSI SGR to token classes for log rendering | `ansiHTML` | `bun test` pure | chunk-safe open state |
| `ui/src/api.js` | Browser API client | `api`, `reloadProject` | injectable `fetch`/`origin` against `Bun.serve` | defaults to globals so tests can stub |
| `ui/src/burnup.js` | Report burn-up model and view: UTC day helpers, selected-card union with matched alias, per-project selection storage, daily scope/closed/remaining series, throughput p50/p85 forecast and width-aware charts-only markup that waits for a matched selection | `reportCards`, `dayOf`, `addDays`, `eachDay`, `parseRefs`, `matchRefs`, `selectCards`, `selectionKey`, `normalizeSelection`, `loadSelection`, `saveSelection`, `burnupSeries`, `burnupForecast`, `normalizeView`, `chartModel`, `burnupEditorHTML`, `burnupToggleHTML`, `chartLabel`, `burnupTableHTML`, `burnupHTML` | `ui/test/burnup.test.ts` pure with stub storage | UTC `Date.UTC` day math, never local time; no DOM, fetch, hex literals or raw SVG; charts.js owns marks; `chartModel` and `burnupHTML` accept measured widths and carry `data-chart-measure="burnup"`; `burnupHTML` renders only the editor and one-line hint until `match.matched` is non-empty; selection is per-project `harness:burnup:<project>` |
| `ui/src/card.js` | Pure card-face vocabulary and fact gems | `subOf`, `face`, `factEntries`, `shortBranch`, `truncate` | `bun test` pure | no DOM/markup |
| `ui/src/cfd.js` | Cumulative-flow model: end-of-local-day occupancy bands for flow columns (WIP), removed columns, quiet lead-in and finding sentence | `HOLDING_COLUMNS`, `cfdSeries`, `cfdFinding`, `sentenceLabel` | `ui/test/cfd.test.ts` pure | reads opening columns and events only; `closed`, `stranded` and `draft` never enter bands or findings and the no-move finding falls back to `Work in progress by column`; removed real flow columns are appended and labelled `(removed)`; `historyFrom` records the earliest event day only when it is later than the range start; no DOM or colour |
| `ui/src/charts.js` | Pure chart primitives for report screens: tokens, formatters, measured label sizing, scales, marks, annotation and chart states | `seriesColour`, `outcomeColour`, `estimateColour`, `formatDuration`, `formatDate`, `crossesYear`, `formatPercent`, `formatCount`, `labelWidth`, `wrapLabel`, `niceTicks`, `linearScale`, `timeScale`, `bandScale`, `sharedScale`, `markerLabelFits`, `markers`, marks and chart builders including `plotHTML`, `stackedBars` and `horizontalStackedBars` | `ui/test/charts.test.ts` pure | no DOM, no state, no hex literals; SVG/HTML text escaped through `html.js`; width-aware `chartFrame` and `plotHTML` keep 11px labels at real pixel size; `plotHTML` accepts `markerTrackY` for the merged-marker track and `markers` renders one track, count badges and capped hover details with only the latest label shown when `markerLabelFits` allows it; `horizontalStackedBars` tags row groups with whitelisted attrs, hatches series with token patterns and draws inline labels only when they fit their segment; `headlineHTML` renders optional `n` inside the label line |
| `ui/src/chat.js` | Chat composer, draft persistence, slash command parsing, completion, history and row rendering | `draftKey`, `loadDraft`, `saveDraft`, `parseSlash`, `slashCompletions`, `composerMode`, `messageBody`, `historyPush`, `historyRecall`, `unreadCue`, `chatUserHTML`, `chatEntryHTML`, `truncatedRow` | `bun test` pure | 100% coverage, no DOM |
| `ui/src/chatmodel.js` | Chat header model select state and option markup | `chatModelState`, `chatModelOptionsHTML` | `ui/test/chatmodel.test.ts` pure | 100% coverage, no DOM |
| `ui/src/codemirror-languages.js` | Language id to CodeMirror extension map, including Go, Rust, SQL, C/C++ and stream-parsed shell/YAML/TOML | `extensionForLanguage` | exercised through `editor`/bundle tests | imported only by `ui/src/editor-entry.js` so parser packages stay out of `app.js` |
| `ui/src/closed.js` | Pure Closed panel-tab vocabulary: count, ranked filter, shell and body markup | `closedCount`, `closedRows`, `closedShellHTML`, `closedBodyHTML` | `bun test` pure | reuses `cardRank`; DOM wiring lives in `main.js` |
| `ui/src/cycletime.js` | Report cycle-time model and view: UTC range/before normalisation, nearest-rank lead/delivery percentiles, column-time segments, scatter points, delivery headline, cycle spark, percentile figures, one shared-scale Where-the-time-went horizontal stacked-bar chart with compare ghost rows, and scatter markup | `cycleInputs`, `percentiles`, `cyclePercentiles`, `timeByColumn`, `scatterPoints`, `cycleHeadline`, `cycleSpark`, `cyclePercentilesHTML`, `timeByColumnHTML`, `cycleScatterHTML`, `cycleSectionHTML` | `ui/test/cycletime.test.ts` pure | no DOM, host clock, fetch or hex literals; wall-clock UTC only, open cards excluded, percentiles nearest-rank and never NaN; time segments sum to lead time in board order; draws only through charts.js primitives and reuses retries.js cardRetries; Where the time went shares one scale across labelled rows, carries current-row `data-report-col`/`data-flow-anchor`/id and compare ghost rows without duplicate anchors, and exposes one table; bar/scatter renderers accept measured widths and carry `data-chart-measure="cycle-columns"` and `cycle-scatter` |
| `ui/src/column.js` | Pure column vocabulary for the board header and definition popover | `displayName`, `actionMark`, `fill`, `gateSummary`, `wipText`, `SUB_ICON`, `typeWord`, `typeIcon`, `attemptRungs`, `actionAttempts` | `bun test` pure | no per-board table; attempt ranges mirror the cumulative ladder |
| `ui/src/columninfo.js` | Column definition popover body and viewport placement | `columnInfoHTML`, `infoRect` | `ui/test/columninfo.test.ts` pure | no DOM; reads `col.definition`; prose renders through `renderMarkdown`, path prompts, run scripts and prose path mentions link through `filelinks`; optional board footer links the board definition file; structured values stay escaped mono |
| `ui/src/confirm.js` | In-app confirmation vocabulary | `confirmSpec` | `bun test` pure | `main.js` owns the dialog loop |
| `ui/src/covers.js` | Extraction for the doing-card cover and live log ribbon | cover/status helpers | `bun test` pure | no DOM |
| `ui/src/diagrams.js` | Lazy Mermaid loading and rendering | `makeDiagrams` | injected loader in `bun test` | memoises the library; strict security level |
| `ui/src/drawer.js` | DOM-free builders for the card tab face | card tab string builders | `bun test` pure | `main.js` injects and wires |
| `ui/src/editor.js` | Lazy CodeMirror loading and editor controller seam | `makeEditor`, `editorSpec`, `editorKind` | injected loader in `bun test` | memoises chunk; formatted source mounts read-only; textarea fallback |
| `ui/src/editor-entry.js` | Lazy CodeMirror chunk entry over the shared language map | entry module | exercised via bundle/editor tests | separate chunk so boards/files skipping the editor never load it |
| `ui/src/edits.js` | Unsaved-edit guard and per-tab editor view | `DISCARD`, `dirty`, `guard`, `editView` | `bun test` pure | decision lives here, not in DOM wiring |
| `ui/src/elapsed.js` | Elapsed-time rules and formatting with explicit clock | `timedRun`, `elapsedText`, `formatElapsed` | `bun test` pure | pass the clock, never `Date.now` in logic |
| `ui/src/files.js` | Files-tab tree and Changes-view vocabulary | `treeNodes`, `filtered`, `gitMark`, `treeHTML`, `changesHTML`, `expandDir` | `bun test` pure | lazy expand, non-toggling `expandDir`, porcelain marks, inline diffs |
| `ui/src/filetab.js` | File tab mode selection, state machine and body HTML | `modeFor`, `languageFor`, `isPDF`, `tabReduce`, `fileTabHTML` | `bun test` pure | formatted/raw/diff/edit/image/pdf/binary; the code view is the pre-mount fallback for the read-only editor; `fileTabHTML` renders markdown through `renderMarkdown` (sanitised sink) resolved against the file's path with heading ids; stale & dirty machine |
| `ui/src/filelinks.js` | Workspace path policy, `#file/` and `#dir/` hrefs and path linkification for popover content | `workspacePath`, `workspaceDir`, `fileHref`, `filePathFromHref`, `dirHref`, `dirPathFromHref`, `pathLinkHTML`, `linkifyPaths`, `linkifyProsePaths`, `boardFilePath` | `ui/test/filelinks.test.ts` pure | file paths accept root-level files and reject directories, URLs, schemes, absolute and `..` paths; directory paths allow root `""`; protected zones mirror `linkifyCardIds` |
| `ui/src/focus.js` | Board focus traversal (j/k/h/l clamping) | `boardCards`, focus movement | `bun test` pure | `main.js` only applies classes and scrolls |
| `ui/src/flow.js` | Board flow diagram: width-aware column nodes with wrapped `<tspan>` names and growing wells, entered/median/retry metrics and compare deltas, forward ribbons and rework arcs, SVG marks, tooltips and edge table | `flowModel`, `flowLayout`, `flowSVG`, `flowAnchor` | `ui/test/flow.test.ts` pure | reads columns/events and reuses `retries.js` and `cycletime.js` metrics; chart wrapper carries `data-chart-measure="flow"`; no DOM, no hex literals, draws only through charts.js primitives and tokens |
| `ui/src/html.js` | Pure HTML builders for the board page | `esc`, `short`, `depIndex`, `depMatch`, `blocksOf`, `seatsHTML`, board builders, `actionsHTML` progress info action | `bun test` pure | takes state as arguments; held seats expose `data-slot` and an aria-label without the UUID, drop native `title` in favour of the seat-detail tooltip, and stamp live `.elapsed` spans with `data-started-at` from the index run; every card state gets the `Card progress` info action after the existing actions |
| `ui/src/icons.js` | Bundled Lucide SVG subset | `ICONS`, `icon` | `bun test` snapshot/pure | no CDN, no runtime dependency |
| `ui/src/keys.js` | Keyboard map and `?` overlay table | `keyAction`, binding table | `bun test` pure over event shapes | map and overlay cannot drift; report mode maps Escape to `close-report` and the overlay advertises it |
| `ui/src/languages.js` | Pure extension-to-language table shared by file tabs and the editor chunk | `languageFor`, `SUPPORTED_LANGUAGES` | `bun test` pure | one source of truth; `plaintext` is the fallback and deliberately absent from the supported list |
| `ui/src/links.js` | Card-id linkification across markdown and transcript text | `linkifyCardIds` | `bun test` pure | skips code blocks, inline code, and URLs |
| `ui/src/logview.js` | Log tab Summary / Timeline view preference, toggle markup and body dispatch | `LOG_VIEW_KEY`, `normalizeLogView`, `loadLogView`, `saveLogView`, `logViewToggleHTML`, `logViewBodyHTML` | `bun test` pure with a stub storage | per-browser `harness:log-view`; toggle only for transcript; Summary delegates to `replyTurnHTML` and opens the live work fold |
| `ui/src/main.js` | DOM wiring: sockets, dialogs, events, state, board/report work-area view switch, Report range fetch/cache and model assembly, measured-width charts, resize reflow, retry cause hover/selection and burn-up partial repaint, Retry, 220ms chart morph and tooltip placement, restart confirm/overlay/poll/reload, agent-seat hover detail wiring, and card-tab progress popover wiring (click toggle, shared card+report loader with 15s cache and in-flight dedupe, dismissal/focus return, re-anchor across action repaints, resize placement, 1s elapsed tick and placement via `seathover.js`, `columninfo.js` and `api.js`) | page boot | `bun test` DOM via `ui/test/main.test.ts`; coverage-exempt | keep logic out; put pure rules in sibling modules; charts.js owns marks, report.js owns models/markup and the whole editorial page composition; `needsHistory` gives the default (no saved range) and `all` a wide `/report` request and `loadReportModel` resolves the default window from fetched history with `rangeFor`, while explicit presets request exact windows; report view hides `#board` and shows `#report-view` beside the panel, opened by the palette's `open-report` action and left via `show-board`, Back/Escape, restoring board scroll and zoom; a debounced `ResizeObserver` measures `[data-chart-measure]` and repaints only changed widths via `changedChartWidths` without morphing; a board-layout `ResizeObserver` observes `#board-canvas` and every rendered `.column`, rebuilding the navigator on late cover, diagram or ribbon growth and ignoring updates while Report mode hides the board; retry hover/click swaps only the cause aside and burn-up repaints preserve editor focus; the restart action confirms, posts, suppresses reconnects and polls health through the outage via `restart.js`; per-tab fold Maps are captured from `data-fold-key` before repaint and reset with the run or conversation; seat hover never fetches runs/logs, never opens a card or tab, never writes storage, and keeps keyboard focus across `#agents` repaints; card progress uses the active tab card plus lazy `/report` on the shared 15s cache, closes on outside pointerdown, Escape, tab/panel/board changes and stale-misses, and never fetches runs/logs, changes tabs or writes storage |
| `ui/src/markdown.js` | Sanitised markdown rendering for card bodies, transcripts and the file tab view | `renderMarkdown` | `bun test` pure | DOMPurify every HTML sink; optional `basePath` rewrites relative links to `#file/`/`#dir/` (fragments in `data-anchor`) and `headingIds` emits unique slug ids, default output unchanged; raw textarea shows `c.file` untouched |
| `ui/src/mdlinks.js` | Relative Markdown link resolution and heading slugs for file-tab Markdown | `resolveLinkTarget`, `dirAncestors`, `headingSlug`, `uniqueHeadingId`, `headingIdFromFragment` | `ui/test/mdlinks.test.ts` pure | no DOM; resolves against a base workspace file and rejects escapes |
| `ui/src/mentions.js` | Composer @-mentions matching, parsing and chip rendering | `mentionCandidates`, `mentionToken`, `parseMentions`, `contextFromMentions`, `mentionChipHTML` | `bun test` pure | 100% coverage, no DOM |
| `ui/src/mermaid-entry.js` | Lazy Mermaid chunk entry, strict security level | entry module | exercised via bundle/diagram tests | separate chunk so boards without diagrams skip the library |
| `ui/src/navigator.js` | Board navigator model: pinned visibility decision, shared-record persistence, whole-board geometry, laid-out board measurement, minimap/toggle markup | `NAV_SIZE`, `defaultNavigator`, `loadNavigator`, `saveNavigator`, `navigatorShown`, `toggledNavigator`, `contentBounds`, `laidOutContent`, `fitScale`, `projectRect`, `viewportRect`, `clampScroll`, `clickScroll`, `dragScroll`, `panBy`, `wholeBoardVisible`, `markClass`, `navigatorSVG`, `navigatorToggleHTML` | `bun test` pure with a stub storage | `main.js` only measures rects, sizes `#board-sizer` from `laidOutContent`, paints and assigns scroll; visibility shares `harness:zoom:<project>` with an optional `pinned` explicit-show flag |
| `ui/src/notice.js` | Fading inline notice | `showNotice` | injected timer functions in `bun test` | timer seam only |
| `ui/src/panel.js` | Project panel chrome model: open/closed, width clamp, per-project storage | `panelKey`, `clampWidth`, `loadPanel`, `savePanel` | `bun test` pure with a stub storage | `main.js` only applies the values to the DOM |
| `ui/src/palette.js` | Command palette model, matching and row markup, including the **Open Report** and **Show board** work-area view actions | palette model, row builders | `bun test` pure | `main.js` owns input and dispatch; `open-report` and `show-board` switch the Report view and board without touching the panel |
| `ui/src/pulse.js` | Session tool touch detection and card pulse matching | `harnessTouch`, `touchesWithin`, `resolveTouch`, `pulseClass` | `bun test` pure | respects prefers-reduced-motion |
| `ui/src/reload.js` | Pure board-reload selector model: replace one project's entries, choose a remaining fallback board within that project and render selector options | `replaceProjectBoards`, `chooseReloadBoard`, `boardOptionsHTML` | `ui/test/reload.test.ts` pure | 100% coverage, no DOM; other projects' entries and order stay untouched; placeholder is disabled |
| `ui/src/report.js` | Report view pure model and full editorial page composition: local-day ranges, previous period, per-project preferences, history shaping, throughput buckets, four-tile headline cells with sparks and label-line n, controls, headline, flow hero, paired charts, retries, cycle time and burn-up in reading order, plus width-aware reflow | `localCalendar`, `rangeFor`, `previousRange`, `reportKey`, `loadReportPrefs`, `saveReportPrefs`, `normalizeReportPrefs`, `reportQuery`, `adaptReport`, `fetchReport`, `throughputSeries`, `headlineModel`, `changedChartWidths`, `cfdChartHTML`, `throughputChartHTML`, `reportControlsHTML`, `headlineStripHTML`, `reportPageModel`, `reportPageHTML` | `ui/test/report.test.ts` pure with a stub storage, stub API and explicit clock | range days use local Date components across DST, never millisecond offsets; missing opening_column is an error; default prefs store `range: null`, which `rangeFor` resolves to the first recorded event through today capped at 30 days while explicit 7d/30d/90d/all/custom stay exact; charts.js owns presentation; report.js imports cfd.js plus retries.js/cycletime.js/flow.js/burnup.js for page sections; `cfdChartHTML` filters holding columns and adds the quiet `No history before …` note from `historyFrom`; `reportPageHTML` owns the whole composition with no section heads or duplicate titles; chart wrappers carry `data-chart-measure` for resize reflow |
| `ui/src/restart.js` | Pure restart-outage state machine: waiting for the old server to stop, recovery reload, timeout and blocking copy | `RESTART_POLL_MS`, `RESTART_TIMEOUT_MS`, `startRestart`, `restartStep`, `restartView` | `ui/test/restart.test.ts` pure with explicit clock | `main.js` owns the overlay, health polling and reload; an old server may answer `/health` after the 202, so recovery requires an observed `down` first |
| `ui/src/retries.js` | Report retry model and view: report input normalisation with column action, per-column trailing 7-day retry rates and causes, per-card retry counts, marker filtering and local-day merging, compare ratios, retry/rework headlines and sparks, and one labelled retry chart with a compact cause bar | `reportInputs`, `cardRetries`, `retriesByColumn`, `markersInRange`, `mergeMarkersByDay`, `retriesCompare`, `retriesHeadlines`, `retriesSpark`, `retriesChartHTML`, `retriesCauseBarHTML`, `retriesCompareHTML`, `retriesSectionHTML` | `ui/test/retries.test.ts` pure | no DOM, no host clock, no hex literals; all bucket arithmetic is UTC from explicit range.from/to while `mergeMarkersByDay` groups commits by local day at end-of-day x in stable commit order; restarts and strands stay outside retry rate and cause stack; one chart draws retrying columns on a shared scale with direct labels, dashed compare ghosts, one merged-marker track with capped hover details and one table; all-zero columns render the honest empty state; draws only through charts.js primitives |
| `ui/src/quickopen.js` | Quick-open fuzzy search and capped server tree walk | `rank`, `matchAndSort`, `walk`, `quickopenHTML` | `bun test` pure | textRank ranking, bounded BFS |
| `ui/src/runs.js` | Log tab run picker and timed run header vocabulary | run/picker builders | `bun test` pure | `main.js` owns sockets and timers |
| `ui/src/seathover.js` | Agent-seat hover and card-tab progress detail: card history range/selection, ordered column stages with rework/live markers, current step and popover markup | `hoverRange`, `selectCardHistory`, `columnStages`, `cardStep`, `seatDetailHTML`, `cardProgressHTML` | `ui/test/seathover.test.ts` pure with explicit clock | no DOM, fetch, host clock or storage; shared module-private head/meta/stats/stages helpers keep seat hover and card progress markup aligned, card progress omits the seat `Pi` stat; history failures fall back to a live current-column stage with unknown start; report lag appends an unknown-start live card-position stage |
| `ui/src/seats.js` | Agent pool seat rules, stepper and owning-board resolution | `truncate`, `cardIndex`, `seatModel`, `poolStep`, `seatTarget` | `bun test` pure with injected clock/board | no per-card fetches; `seatTarget` returns the owning `{ project, board }` and whether a switch is needed, or null when the card has no owner |
| `ui/src/session.js` | Session files, status, and health models adapter | `tree`, `file`, `status`, `sessionViewModel`, `sessionModels`, etc. | `bun test` pure with mock fetch | pure adapters and view models for `/session/*` and `/ws/session` |
| `ui/src/tabs.js` | Tab-list model, kind registry and pinned strip markup | `tabModel`, `openTab`, `closeTab`, `closedTab`, `filesTab`, `focusTab`, `reorderTabs`, `restoreTabs`, `panelTabs`, `tabKind`, `tabsToIds`, `tabStripHTML`, `touchMru`, `MRU_LIMIT` | `bun test` pure | `KINDS` registers chat, closed, card, files and file kinds; Chat, Closed and Files are pinned ahead of saved card and file tabs, so stale `report` ids drop; `closeTab`'s optional MRU list picks the most recently viewed open tab before its positional neighbour, `touchMru` maintains that history |
| `ui/src/threads.js` | Dependency-edge SVG geometry for the board overlay | `blocksOf`, edge/overlay helpers | `bun test` pure | `main.js` measures rects |
| `ui/src/transcript.js` | Transcript entry rendering vocabulary and the shared answer-only reply turn builder | entry renderers, `entryKeys`, `replayMarker`, `isReplayMarker`, `replyTurnHTML`, `replyPartsHTML` | `bun test` pure | `main.js` appends incrementally; Chat and Log Summary share `replyTurnHTML`; entries carry stable kind/at keys plus optional `Map` fold overrides; replay notices use `replayMarker()`/`isReplayMarker()` while `entry.truncated` stays the tool-result flag |
| `ui/src/turns.js` | Chat turn model: turn boundaries, step groups, counts, summary/labels, Chat bubbles around the shared reply builder, answer actions and explicit-clock timing | `turnsOf`, `stepsOf`, `answerText`, `summaryText`, `groupLabel`, `groupOpen`, `groupHTML`, `defaultUserHTML`, `turnHTML`, `liveActivity`, `liveTurnHTML`, `answerActionsHTML`, `answerCardId`, `clockTime`, `turnDuration`, `liveElapsed` | `bun test` pure | `main.js` never groups entries; fold keys derive from entry keys and per-tab Maps preserve open/closed state; Chat adds the bubble and actions around `replyTurnHTML`; turn steps use `toolVerb`/`toolExit`; marker contract: both `stepsOf` and `turnsOf` skip only `isReplayMarker(entry)`, keeping a truncated tool entry in its group and turn |
| `ui/src/view.js` | Board/report work-area view state: mode, captured board scroll, enter/leave transitions and per-project persistence | `viewKey`, `defaultView`, `normalizeView`, `loadView`, `saveView`, `enterReport`, `leaveReport`, `enterView`, `leaveView` | `ui/test/view.test.ts` pure with stub storage | board defaults on malformed JSON, bad modes or negative/non-finite scroll; storage errors are swallowed; per-project `harness:view:<project>`; zoom stays in `harness:zoom:<project>` |
| `ui/src/zoom.js` | Board zoom model: clamping, stepping, wheel/pointer anchoring, fit maths, per-project storage and control markup | `clampZoom`, `stepZoom`, `wheelZoom`, `contentWidth`, `fitZoom`, `anchoredScroll`, `zoomKey`, `loadZoom`, `saveZoom`, `zoomPercent`, `zoomHTML` | `bun test` pure with a stub storage | `main.js` only applies the level and wires gestures; per-project `harness:zoom:<project>` |
| `ui/guard.ts` | Host/Origin guard for browser requests to the UI | `Guard` | `ui/test/guard.test.ts` | returns `bad_host` / `bad_origin` or null |
| `ui/handler.ts` | UI proxy: no-store assets, `/api/*` forward with restart handshake identity, `/ws/*` relay | `Link`, `Identity`, handler factory | `ui/test/handler.test.ts` in process | no process wiring here; identity headers are overwritten only on exact `POST /api/system/restart`; every asset carries `cache-control: no-store` |
| `ui/server.ts` | Process wrapper: `Bun.serve`, env, generated bundle | server boot | exempt from coverage — no tests | logic belongs in `handler.ts`/`guard.ts` |

## Recipes

### Add an HTTP path
1. Edit `docs/api/openapi.yaml` first (it is the source of truth), then run `go generate ./api`.
2. Add the handler in `internal/httpserver`, behind `Guard`, with the standard error body.
3. Test it with `httptest` and the `stubCards`/`stubLogs` fakes in the same package.
4. Update `docs/api/README.md`, `docs/technical-design.md` if realisation changed, and this map.

### Start the harness from a checkout
1. Build with `scripts/build.sh`, then run `scripts/start.sh` from any directory; it starts
   `bin/harness-server` with the forwarded arguments and `bin/harness-ui` beside it.
2. `HARNESS_ADDR` (default `127.0.0.1:8741`) is the server address the UI dials; set it to
   match `--listen`, and set `PORT` (default `8742`) for the UI listen port.
3. Ctrl-C, SIGTERM or either process exiting stops the other. The palette restart action
   replaces the supervised pair with detached processes.

### Change the restart planner, updater or hidden mode
1. `internal/systemrestart` owns preconditions (`Plan`), serialisation, spec, log and spawn
   (`Service.Accept`) and the detached updater (`LoadSpec`, `Run`, `DefaultUpdaterDeps`); keep
   process, filesystem, clock, port-free, dial and signal seams injected and tested with temp
   directories and stubs, never real processes.
2. The hidden `__restart-updater <spec>` mode is dispatched before flag parsing in `cmd/server`
   and must stay out of ordinary help/flags; the handoff spec under `$SYSTEM_HOME/logs/` is
   0600 and removed by `LoadSpec` (or on spawn failure).
3. Updater output appends to `$SYSTEM_HOME/logs/restart.log` (not `server.log`) with timestamps
   and `githubrepo.RedactText`; never log the spec path, server argv or environment.
4. Keep `docs/api/openapi.yaml`, `docs/api/README.md`, `docs/technical-design.md` and the
   docsguard pins in step; `POST /system/restart` is a UI-only handshake stamped by the proxy.

### Add a store migration
1. Add numbered up/down SQL in `internal/store/migrations` (`00010_name.sql`), never edit an
   existing one; `internal/store/store.go` embeds them with `//go:embed migrations/*.sql`.
2. Add up/down tests in `internal/store`, including any refusal on non-empty tables.
3. Note the schema change in `docs/technical-design.md` if behaviour changes.

### Add a git verb
1. Add the method to the `Git` interface in `internal/gitclient`, implemented by `Exec`.
2. Build fixtures with `internal/testgit` (`Bare`, `Commit`) and test against real git.
3. Put any wiring in `internal/execute` behind its own `Git` interface, not in `cards`.

### Add a log line
1. Follow **Server logging** in `docs/technical-design.md`: inject `*slog.Logger`, log state
   changes at `INFO` with the standard field names.
2. Never log credentials or card content; assert the records in the test.

### Add a UI module
1. Write a pure module under `ui/src` with no DOM, and its `bun test` in `ui/test`.
2. Wire it only in `ui/src/main.js` (exempt from coverage); keep logic in tested modules.
3. Add a row here; coverage gate requires 100% lines and functions.

### Change a prompt or skill
1. Column prompts under `.ai-harness/prompts` are self-contained: each carries the rules its
   column's agent needs. `.pi/skills` stays the session and human reference.
2. Edit the prompt/skill, then check `internal/docsguard/docs_test.go` — it pins shared
   sentences in both the column prompt and its skill, plus templates and design docs. Add
   text, do not reword pinned sentences; if a shared sentence must change, update both files
   and the guard.
3. Run `go test ./internal/docsguard -count=1`.

## Traps

- **Docs guard pins text.** `internal/docsguard` asserts exact sentences in prompts, skills,
  templates and design docs, and rejects the spaced two-word command form anywhere under `docs/`.
- **Coverage-exempt files.** `ui/src/main.js` and `ui/server.ts` are not coverage-tested; logic
  belongs in tested modules (`ui/handler.ts`, `ui/guard.ts`, `ui/src/api.js`, …).
- **Hidden updater mode.** `harness-server __restart-updater <spec-path>` runs before flag
  parsing; the updater is one-shot and never a second server. It targets only the exact server
  and UI PIDs from the spec (never process names), waits for both ports to be free, pulls,
  builds, starts each detached child, dials its address until it accepts connections and cleans
  up fresh children on failure.
- **Restart log is separate.** `internal/syshome` `RestartLog()` is
  `$SYSTEM_HOME/logs/restart.log`, distinct from `logs/server.log`; the detached updater appends
  timestamped redacted lines there, never server argv, environment, the spec path or credentials.
- **UI assets are no-store.** `ui/handler.ts` sends `cache-control: no-store` on every asset so
  the page reload after a rebuild cannot reuse the old bundle; the proxy stamps UI identity
  headers only on `POST /api/system/restart`.
- **The UI binary embeds its assets.** `scripts/build.sh` builds `bin/harness-ui` with the
  bundled `ui/public` assets embedded; rebuild and restart the UI process to see a change.
- **Agent shells carry `HARNESS_*`.** Also `PROJECT_HOME`/`SYSTEM_HOME`. Scrub with
  `.ai-harness/gates/harness-env.sh` before running tests that spawn child processes.
- **Generated code.** `api/api.gen.go` comes from `docs/api/openapi.yaml` via `go generate ./api`;
  CI fails when it is stale. Hand-written `api/id.go` is not generated.
- **Workspace layout.** Workspaces are `<workspaces>/<owner>/<repo>/ws<n>`; `repos/` is
  pull-only. `execute.prepare` clones to `<dir>.clone` and renames into place.
- **Test-only packages.** `internal/docsguard`, `internal/testgit`, `internal/buildscript`,
  `internal/gatescript` and `internal/startscript` have no production code.

## Links

- [Conceptual design](conceptual-design.md) — domain, invariants, components.
- [Architecture](architecture.md) — deployment, ownership, sync/async boundary.
- [Technical design](technical-design.md) — realisation, store, server logging.
- [API package](api/README.md) — the wire contract (`docs/api/openapi.yaml`, `docs/api/asyncapi.yaml`).
- [Runner protocol](runner/README.md) — runner wire (`docs/runner/protocol.yaml`).
- [Web UI / UX](ui-ux.md) — presentation rules.
- [Docs README](README.md) — authority order and ADRs under `docs/adr/`.
