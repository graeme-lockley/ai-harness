// Web UI for the harness API.
//
// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify (see src/markdown.js) before it reaches
// the DOM, and the on-demand Mermaid chunk runs with securityLevel "strict". `#card-views`
// and the file tab markdown view are the markdown sinks; the raw edit textarea shows
// `c.file` untouched.
import { makeDiagrams } from "./diagrams";
import { actionsHTML, blocksHTML, boardHTML, coverHTML, dependsHTML, depIndex, esc, seatsHTML, sessionSeatHTML, short, waitingHTML } from "./html";
import { columnInfoHTML, infoRect } from "./columninfo";
import { displayName } from "./column";
import { appendTail, lastLogLine, taskGraph, taskProgress } from "./covers";
import { cardTab, cardTabsHTML, cardViewsHTML, drawerMeta, drawerTitle, evidenceHTML, familyBlockHTML, nowStrip, tailLines } from "./drawer";
import { overlayRect, threadEdges, threadsSVG } from "./threads";
import { defaultTemplate } from "./card";
import { cardIndex, mergeSeatIndex, poolStep, seatCardSummary, seatModel, seatTarget } from "./seats";
import { elapsedText, timedRun } from "./elapsed";
import { cardProgressHTML, hoverRange, seatDetailHTML } from "./seathover";
import { addProject, api, applySetup, cancelSetup, finishSetup, freezeBoards, health, inspectProject, isStale, overview as overviewApi, reloadProject, report as reportApi, restartSystem, resumeBoards, saveCard, sessionAbort, sessionCompact, sessionModel, sessionNew, sessionReset, sessionSend, sessionStatus, setupSession, startSetup, wsURL } from "./api";
import { editView, guard, setAsk } from "./edits";
import { confirmHTML, confirmSpec } from "./confirm";
import { RESTART_POLL_MS, RESTART_TIMEOUT_MS, restartStep, restartView, startRestart } from "./restart";
import { showNotice } from "./notice";
import { actionTarget, paletteHTML, paletteItems } from "./palette";
import { chooseReloadBoard, replaceProjectBoards } from "./reload";
import { boardSelectLabels, boardSelectWidth, BOARD_SELECT_MIN_PX, BOARD_SELECT_ARROW_PX, BOARD_SELECT_STATUS_PX } from "./boardselect";
import { FROZEN_BANNER_TEXT, applyBoardSnapshot, applyFreezeResponse, boardListFromSnapshot, boardPopoverHTML, boardTriggerHTML, boardTriggerModel, freezeActionFor, freezeRequestBody, freezeTargetForAction, isBoardFrozen } from "./boardpicker";
import { emptyBoardsHTML, inspectErrorText, inspectSummary, normalizeProjectInput, projectErrorText, projectInputError, registeredChoice } from "./addproject";
import { nextStep, preferenceError, preferencesPayload, setupActionsHTML, setupBodyHTML, setupError, setupStartState, setupTitle } from "./setupwizard";
import { boardCards, moveColumn, moveFocus } from "./focus";
import { keyAction, shortcutHTML } from "./keys";
import { pickRun, runHeaderHTML, runPickerHTML, runState } from "./runs";
import { ansiHTML } from "./ansi";
import { entryHTML, exitCodeText, isReplayMarker, logBodyClass, nearBottom, replayMarker } from "./transcript";
import { icon } from "./icons";
import { familyTarget } from "./family";
import { clampWidth, defaultPanel, loadPanel, savePanel } from "./panel";
import { anchoredScroll, clampZoom, fitZoom, loadZoom, saveZoom, stepZoom, wheelZoom, zoomHTML } from "./zoom";
import { defaultView, enterReport, leaveReport, loadView, saveView } from "./view";
import { NAV_SIZE, clampScroll, clickScroll, defaultNavigator, dragScroll, laidOutContent, loadNavigator, navigatorSVG, navigatorShown, navigatorToggleHTML, panBy, saveNavigator, toggledNavigator, viewportRect, wholeBoardVisible } from "./navigator";
import { CLOSED_ID, closeTab as closeTabModel, openTab, panelTabs, reorderTabs, restoreTabs, tabKind, tabModel, tabStripHTML, tabsToIds, touchMru } from "./tabs";
import { closedBodyHTML, closedCount, closedShellHTML } from "./closed";
import { defaultTreeState, expandDir, toggleExpand, setChildren, setLoading, defaultChangesState, filesBodyHTML, filesShellHTML } from "./files";
import { defaultTabState, extOf, fileTabHTML, isRasterImage, languageFor, modeFor, tabReduce } from "./filetab";
import { matchAndSort, quickopenHTML, rank, walk } from "./quickopen";
import { makeEditor, editorKind } from "./editor";
import { tree as apiTree, file as apiFile, diff as apiDiff, writeFile as apiWriteFile, status as apiStatus, statusReduce, recheckPaths } from "./session";
import { chatUserHTML, composerMode, historyPush, historyRecall, loadDraft, messageBody, parseSlash, saveDraft, slashCompletions, truncatedRow, unreadCue } from "./chat";
import { chatModelOptionsHTML, chatModelState } from "./chatmodel";
import { liveElapsed, liveTurnHTML, turnHTML, turnsOf } from "./turns";
import { linkifyCardIds } from "./links";
import { dirPathFromHref, filePathFromHref } from "./filelinks";
import { dirAncestors } from "./mdlinks";
import { loadLogView, logViewBodyHTML, logViewToggleHTML, saveLogView } from "./logview";
import { sessionBoardLabel, sessionModels, sessionSeatState, sessionViewModel, streamEntry } from "./session";
import { contextFromMentions, mentionCandidates, mentionChipHTML, mentionToken, parseMentions } from "./mentions";
import { harnessTouch, pulseClass, resolveTouch, touchesWithin } from "./pulse";
import { crosshairHTML, seriesColour, tooltipHTML } from "./charts";
import { adaptReport, changedChartWidths, loadReportPrefs, localCalendar, previousRange, rangeFor, reportPageHTML, reportPageModel, saveReportPrefs } from "./report";
import { reportInputs, retriesByColumn, retriesCauseBarHTML } from "./retries";
import { cycleInputs } from "./cycletime";
import { flowAnchor, flowModel } from "./flow";
import { burnupForecast, burnupHTML, burnupSeries, loadSelection, normalizeSelection, normalizeView, reportCards, saveSelection, selectCards } from "./burnup";
import { columnPopoverHTML, estateBoards, estateCards, normalizeOverview, overviewCardIndex, overviewCardTarget, overviewHash, overviewShellHTML, parseOverviewHash, peekHTML, peekModel, resolveOverviewOrigin, wordmarkGlyphHTML, wordmarkModel } from "./overview";

// Card bodies are agent-written and agents read steerable repo content, so Mermaid is loaded
// only when a card has a diagram, from the fixed /mermaid.js chunk configured with strict
// security.
const loadMermaid = () =>
  import(new URL("/mermaid.js", location.href).href).then((m) => m.default);
const renderDiagrams = makeDiagrams(loadMermaid);
// Covers fail quietly: an unparseable task graph disappears instead of painting the drawer's
// error box on the board.
const renderCoverDiagrams = makeDiagrams(loadMermaid, { quiet: true });

const $ = (id) => document.getElementById(id);
let logView = loadLogView(localStorage);

const state = {
  boards: [], // [{project, board, frozen}]
  project: null,
  board: null,
  data: null, // current board snapshot
  seq: 0,
  boardWS: null,
  agentsWS: null,
  agentsReconnectTimer: null,
  restarting: false,
  restart: null,
  restartReloaded: false,
  restartPollTimer: null,
  restartTimeoutTimer: null,
  panel: defaultPanel(), // { open, width, tabIds, active }
  zoom: 1,
  view: defaultView(), // { mode: "board" | "report", scroll: { left, top } }
  overview: {
    open: false,
    origin: null, // { project, board } captured when entering overview
    snapshot: null,
    seq: 0,
    ws: null,
    reconnectTimer: null,
    loading: false,
    error: "",
    peek: null,
    column: null, // { key, project, board, column, button } | null
    connected: false,
  },
  navigator: defaultNavigator(), // { visible, pinned }
  navigatorShown: false, // last painted toggle state
  tabs: new Map(), // card id -> per-tab state
  activeTab: null, // card id
  mru: [], // recently activated tab ids, newest first
  tab: null, // shared card view / Edit / Log / Raw sub-tab, not persisted
  positions: new Map(), // card id -> "column/sub" for flash on move
  agents: null, // latest agents snapshot
  index: new Map(), // card id -> { title, column, sub_column, last_run }
  tickTimer: null,
  focus: null, // { column, cardId }
  paletteOpen: false,
  boardPopoverOpen: false,
  freezeBusy: false,
  openInfo: null, // { column: "<col id>" } | null
  seatHover: null, // { kind, slot, cardId, anchor, hover, focus, status, card, report, knownCard } | null
  seatHoverCache: new Map(), // cardId -> { at, card, report, promise }
  seatCards: new Map(), // cardId -> { status, summary, sig, promise } for off-board seats
  seatNav: 0, // held-seat activation and explicit board changes win over stale seat lookups
  cardProgress: null, // { cardId, card, anchor, status, report, reportFailed } | null
  boardEpoch: 0, // bumped by selectBoard so a stale seat lookup drops its planned switch
  paletteHits: [],
  paletteActive: 0,
  covers: new Map(), // card id -> { graph, progress, ribbon, tail, fetched, ws }

  // Session files state
  sessionWS: null,
  sessionStatus: { live: false, model: "", branch: "", porcelain: [] },
  treeState: defaultTreeState(),
  changesState: defaultChangesState(),
  fileTabs: new Map(), // path -> defaultTabState
  activeEditors: new Map(), // path -> editorController
  closedQuery: "",
  closedPositions: new Map(), // closed card id -> "column/sub" for flash on move
  quickopenOpen: false,
  quickopenPaths: [],
  quickopenHits: [],
  quickopenActive: 0,
  chat: {
    ws: null,
    status: null,
    entries: [],
    toolEls: new Map(),
    turnEls: [],
    folds: new Map(),
    follow: true,
    showThinking: true,
    showToolResults: true,
    models: [],
    history: [],
    historyCursor: -1,
    queueMode: false,
    cue: null, // "working" | "replied" | null
    contextChip: null, // { card: string } | null
    slashMatches: [],
    slashActive: 0,
    mentionMatches: [],
    mentionActive: 0,
    reconnectTimer: null,
  },
  sessionTouches: [], // bounded recent tool touches: [{ verb, ref, at }]
  lastKnownCardIds: new Set(),

  // Report view state
  report: {
    prefs: { range: "30d", custom: null, compare: false },
    cache: new Map(), // report key -> reportPageModel
    histories: new Map(), // window key -> adapted history
    key: null,
    range: null,
    loading: false,
    error: "",
    inflightKey: null,
    seq: 0,
    view: null,
    pendingAnimate: false,
    morphFrom: null,
    lastRequest: null,
    clock: "lead",
    retryColumn: null,
    retryHover: null,
    causeColumn: null,
  },
  burnup: { ids: "", from: "", to: "", title: "" },
  burnupView: "burnup",
};

const loadEditor = () =>
  import(new URL("/editor.js", location.href).href).then((m) => m.default || m);
const editorManager = makeEditor(loadEditor);

let hoverCard = null;
let pendingRestore = null;
let restoringAgentsFocus = false;
const SEAT_HOVER_TTL = 15000;

// newTabState carries the per-card copy of the card face state: card, runs, log buffers and
// the unsaved editor buffer. Only the active tab ever holds a live log socket.
function newTabState(id) {
  return {
    id,
    title: "",
    card: null,
    runs: [],
    runId: null,
    logWS: null,
    logText: "",
    logFormat: "", // "transcript" | "text"
    logEntries: [], // transcript entries, kept for filter re-renders
    logToolEls: new Map(), // call_id -> open tool element for pairing start/end entries
    logAnsi: null, // SGR state carried across terminal chunks
    logPendingLine: "", // partial terminal line buffered for harness-note styling
    logRunId: null, // run whose log is loaded
    showThinking: true,
    showToolResults: true,
    folds: new Map(),
    logFollow: true,
    editing: false,
    editedRevision: null, // revision the edit box was loaded from
    editText: null, // unsaved textarea buffer
    stale: false, // save was refused because the file changed on disk
  };
}

// ---------- board selection + stream ----------

let lastBoardSelect = { sel: null, labels: [] };
let boardPickerPlaceholder = "";
let pendingBoardFocus = null;

function sizeBoardSelect(sel, labels) {
  const parent = sel.parentElement;
  if (!parent) return;
  let mirror = parent.querySelector(".board-select-measure");
  if (!mirror) {
    mirror = document.createElement("span");
    mirror.className = "board-select-measure";
    mirror.setAttribute("aria-hidden", "true");
    parent.appendChild(mirror);
  }
  const computed = getComputedStyle(sel);
  if (computed.font) mirror.style.font = computed.font;
  else {
    mirror.style.fontFamily = computed.fontFamily || "";
    mirror.style.fontSize = computed.fontSize || "";
    mirror.style.fontWeight = computed.fontWeight || "";
    mirror.style.fontStyle = computed.fontStyle || "";
  }
  mirror.style.letterSpacing = computed.letterSpacing || "";
  const px = (value) => {
    const n = parseFloat(value);
    return Number.isFinite(n) ? n : 0;
  };
  const chrome =
    px(computed.paddingLeft) +
    px(computed.paddingRight) +
    px(computed.borderLeftWidth) +
    px(computed.borderRightWidth) +
    BOARD_SELECT_ARROW_PX +
    BOARD_SELECT_STATUS_PX;
  const widths = labels.map((label) => {
    mirror.textContent = label;
    return mirror.getBoundingClientRect().width;
  });
  mirror.textContent = "";
  if (!widths.some((w) => Number.isFinite(w) && w > 0)) {
    sel.style.width = "";
    return;
  }
  sel.style.width = `${boardSelectWidth({ widths, chrome, min: BOARD_SELECT_MIN_PX })}px`;
}

function findPopoverControl({ project = "", board = "", action = null }, pop) {
  const buttons = pop ? Array.from(pop.querySelectorAll("button")) : [];
  const sameRow = (b) => b.dataset.project === project && b.dataset.board === board;
  if (action) {
    const exact = buttons.find((b) => sameRow(b) && b.dataset.action === action);
    if (exact) return exact;
    const toggle = buttons.find((b) => sameRow(b) && b.classList.contains("board-row-toggle"));
    if (toggle) return toggle;
  }
  const enabled = buttons.filter((b) => !b.disabled);
  let control = enabled.find((b) => sameRow(b) && b.classList.contains("board-row-select")) || null;
  if (!control) control = enabled.find((b) => sameRow(b) && b.classList.contains("board-row-toggle")) || null;
  if (!control) control = enabled.find((b) => sameRow(b)) || null;
  if (!control && !project && !board) control = enabled[0] || null;
  return control;
}

function renderBoardPicker(placeholder) {
  const sel = $("board-select");
  if (!sel) return;
  const effective = placeholder === undefined ? (state.boards.length ? "" : boardPickerPlaceholder) : placeholder;
  boardPickerPlaceholder = effective;
  const pop = $("board-popover");
  const active = document.activeElement;
  let focusKey = null;
  if (state.boardPopoverOpen && active && pop?.contains(active)) {
    focusKey = {
      project: active.dataset?.project ?? "",
      board: active.dataset?.board ?? "",
      action: active.dataset?.action ?? null,
    };
    pendingBoardFocus = focusKey;
  } else if (!state.boardPopoverOpen) {
    pendingBoardFocus = null;
  } else if (active && active !== document.body) {
    pendingBoardFocus = null;
  }
  const model = boardTriggerModel(state.boards, { project: state.project ?? "", board: state.board ?? "", placeholder: effective });
  sel.innerHTML = boardTriggerHTML(model);
  sel.setAttribute("aria-expanded", String(state.boardPopoverOpen));
  if (pop) {
    pop.hidden = !state.boardPopoverOpen;
    pop.innerHTML = boardPopoverHTML(state.boards, { project: state.project ?? "", board: state.board ?? "", placeholder: effective, busy: state.freezeBusy });
  }
  const labels = boardSelectLabels(state.boards, effective);
  lastBoardSelect = { sel, labels };
  sizeBoardSelect(sel, labels);
  if (document.fonts?.ready) {
    document.fonts.ready
      .then(() => {
        if (lastBoardSelect?.sel === sel && $("board-select") === sel && sel.isConnected) {
          sizeBoardSelect(sel, lastBoardSelect.labels);
        }
      })
      .catch(() => {});
  }
  if (state.boardPopoverOpen && pendingBoardFocus) {
    const next = findPopoverControl(pendingBoardFocus, pop);
    if (next && !next.disabled) {
      next.focus?.();
      pendingBoardFocus = null;
    }
  } else if (focusKey) {
    (sel || $("board-select"))?.focus?.();
  }
}

function openBoardPopover() {
  state.boardPopoverOpen = true;
  renderBoardPicker();
  const pop = $("board-popover");
  const current = findPopoverControl({ project: state.project ?? "", board: state.board ?? "" }, pop);
  const fallback = pop?.querySelector("button:not([disabled])") || $("board-select");
  (current || fallback)?.focus?.();
}

function closeBoardPopover({ focus = false } = {}) {
  if (state.boardPopoverOpen) {
    state.boardPopoverOpen = false;
    renderBoardPicker();
  }
  if (focus) $("board-select")?.focus?.();
}

function toggleBoardPopover() {
  if (state.boardPopoverOpen) closeBoardPopover({ focus: true });
  else openBoardPopover();
}

async function submitFreeze(kind, target) {
  if (state.freezeBusy) return;
  state.freezeBusy = true;
  renderBoardPicker();
  try {
    const body = freezeRequestBody(target);
    const response = kind === "freeze" ? await freezeBoards(body) : await resumeBoards(body);
    state.boards = applyFreezeResponse(state.boards, response);
    if (state.data) {
      state.data = { ...state.data, frozen: isBoardFrozen(state.boards, state.project, state.board, state.data.frozen === true) };
    }
    renderBoardPicker();
    if (state.data) renderBoard();
  } catch (err) {
    showNotice($("notice"), err?.message ?? String(err));
  } finally {
    state.freezeBusy = false;
    renderBoardPicker();
  }
}

async function loadBoards() {
  const snap = await api("GET", "/boards");
  state.boards = boardListFromSnapshot(snap);
  renderBoardPicker();
  const route = parseOverviewHash(location.hash);
  const saved = localStorage.getItem("board");
  if (route) {
    const origin = resolveOverviewOrigin(route, state.boards, saved);
    if (origin) {
      await selectBoard(origin, { preserveOverviewHash: true });
      openOverview({ push: false, origin });
    } else if (state.boards.length) {
      await selectBoard(state.boards[0]);
    } else {
      $("board-canvas").innerHTML = emptyBoardsHTML();
    }
    return;
  }
  const idx = Math.max(0, state.boards.findIndex((b) => `${b.project}/${b.board}` === saved));
  if (state.boards.length) selectBoard(state.boards[idx]);
  else $("board-canvas").innerHTML = emptyBoardsHTML();
}

async function selectBoard({ project, board }, opts = {}) {
  if (state.overview.open) {
    state.overview.open = false;
    state.overview.origin = null;
  }
  if (!opts.preserveOverviewHash && parseOverviewHash(location.hash)) {
    history.replaceState(null, "", location.pathname + location.search);
  }
  state.boardEpoch++;
  state.project = project;
  state.board = board;
  state.boardPopoverOpen = false;
  renderBoardPicker();
  closeColumnInfo();
  closeCardProgress();
  localStorage.setItem("board", `${project}/${board}`);
  state.positions.clear();
  stopLog(activeState());
  state.tabs = new Map();
  state.fileTabs = new Map();
  state.treeState = defaultTreeState();
  state.changesState = defaultChangesState();
  state.sessionStatus = { live: false, model: "", branch: "", porcelain: [] };
  state.sessionTouches = [];
  resetChatState();
  state.activeEditors.clear();
  state.closedQuery = "";
  state.closedPositions = new Map();
  state.report = freshReportState(project);
  state.burnup = loadSelection(project, localStorage);
  state.burnupView = "burnup";
  state.activeTab = null;
  state.mru = [];
  state.tab = null;
  const savedPanel = loadPanel(localStorage, project);
  const migratedReport = savedPanel.active === "report";
  if (migratedReport) savedPanel.active = "chat";
  state.panel = savedPanel;
  state.navigator = loadNavigator(localStorage, project);
  state.view = loadView(localStorage, project);
  if (migratedReport && !isReportMode()) {
    state.view = enterReport(state.view, state.view.scroll);
    saveView(localStorage, project, state.view);
  }
  applyZoom(loadZoom(localStorage, project), null, false);
  pendingRestore = { ids: state.panel.tabIds, active: state.panel.active };
  $("card-tab").hidden = true;
  $("files-tab").hidden = true;
  $("file-tab").hidden = true;
  $("chat-tab").hidden = true;
  $("closed-tab").hidden = true;
  $("closed-tab").innerHTML = "";
  stopReportResize();
  $("report-content").innerHTML = "";
  // Restore draft for this project
  const input = $("chat-input");
  if (input) input.value = loadDraft(project, board, localStorage);
  renderChatContextChips();
  renderStrip();
  syncPanelChrome();
  applyViewMode({ restoreBoardScroll: true });
  syncBoardExtent();
  if (isReportMode()) renderReportTab();
  connectChatSocket();
  fetchModels();
  await snapshotAndStream();
}

async function fetchModels() {
  try {
    const h = await health();
    state.chat.models = sessionModels(h);
  } catch {
    state.chat.models = [];
  }
  paintChatModelSelect();
}

let reconnectTimer = null;
async function snapshotAndStream() {
  clearTimeout(reconnectTimer);
  if (state.restarting) return;
  if (state.boardWS) { state.boardWS.onclose = null; state.boardWS.close(); }
  const q = `project=${encodeURIComponent(state.project)}&board=${encodeURIComponent(state.board)}`;
  try {
    const snap = await api("GET", `/boards?${q}`);
    if (state.restarting) return;
    state.seq = snap.seq;
    applyBoard(snap.projects[0]?.boards[0]);
  } catch (e) {
    if (state.restarting) return;
    setConn(false, e.message);
    reconnectTimer = setTimeout(snapshotAndStream, 3000);
    return;
  }
  const ws = new WebSocket(wsURL(`/ws/board?${q}&since=${state.seq}`));
  state.boardWS = ws;
  ws.onopen = () => setConn(true);
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.type !== "board") return;
    state.seq = msg.seq;
    applyBoard(msg.data.board);
  };
  ws.onclose = () => {
    if (state.restarting) return;
    setConn(false, "board stream closed; reconnecting");
    reconnectTimer = setTimeout(snapshotAndStream, 1500);
  };
}

function setConn(ok, why = "") {
  const el = $("conn");
  el.className = `pill ${ok ? "ok" : "bad"}`;
  el.textContent = ok ? "live" : "offline";
  el.title = why;
}

function applyBoard(board) {
  if (!board) return;
  state.boards = applyBoardSnapshot(state.boards, state.project, state.board, board);
  const prevIds = state.lastKnownCardIds;
  state.data = board;
  state.index = cardIndex(board);
  state.seatHoverCache.clear();
  ensureSeatCards(false);
  const currentIds = new Set(state.index.keys());
  state.lastKnownCardIds = currentIds;

  if (pendingRestore) restoreProjectTabs();
  renderBoardPicker();
  renderBoard();
  renderStrip();
  paintAgents();
  refreshSeatHover();
  refreshCardProgress();
  if (isClosedTab(state.activeTab)) renderClosedTab();
  if (state.activeTab && activeState()) refreshCard();

  // Detect card pulses from session tool touches
  triggerSessionPulses(prevIds, currentIds);
}

function triggerSessionPulses(prevIds, currentIds) {
  if (!state.sessionTouches.length) return;
  const now = Date.now();
  const recent = touchesWithin(state.sessionTouches, now, { windowMs: 5000 });
  if (!recent.length) return;

  const targetIds = new Set();
  const reducedMotion = window.matchMedia("(prefers-reduced-motion: reduce)").matches;
  const cls = pulseClass(reducedMotion);

  for (const touch of recent) {
    if (touch.verb === "card new") {
      for (const id of currentIds) {
        if (!prevIds.has(id)) targetIds.add(id);
      }
    } else {
      const resolved = resolveTouch(touch, state.index);
      if (resolved) targetIds.add(resolved);
    }
  }

  for (const id of targetIds) {
    const cardEl = document.querySelector(`#board .card[data-id="${id}"]`);
    if (cardEl) {
      cardEl.classList.remove("pulse", "pulse-outline");
      void cardEl.offsetWidth; // force reflow
      cardEl.classList.add(cls);
      setTimeout(() => {
        cardEl.classList.remove(cls);
      }, 1500);
    }
  }
}

function restoreProjectTabs() {
  const { ids, active } = pendingRestore;
  pendingRestore = null;
  const card = (id) => state.index.get(id) && { kind: "card", title: state.index.get(id).title };
  const r = restoreTabs(ids, active, card, { closed: closedCount(state.data) });
  state.tabs = new Map();
  for (const tab of r.tabs) {
    if (tab.kind !== "card") continue;
    const t = newTabState(tab.id);
    t.title = tab.title;
    state.tabs.set(tab.id, t);
  }
  state.panel.tabIds = tabsToIds(r.tabs);
  state.activeTab = r.active;
  state.mru = touchMru([], r.active);
  state.panel.active = r.active;
  renderActiveTab();
  if (state.panel.open && activeState()) refreshCard();
  if (state.activeTab === "files") loadInitialTree();
}

// ---------- column info popover ----------

function columnById(id) {
  return (state.data?.columns || []).find((c) => c.id === id) || null;
}

function infoBtn(id) {
  for (const btn of $("board").querySelectorAll('[data-act="col-info"]')) {
    if (btn.dataset.col === id) return btn;
  }
  return null;
}

function placeColumnInfo(btn) {
  const el = $("col-info");
  if (!el || !btn) return;
  const rect = infoRect(btn.getBoundingClientRect(), { width: window.innerWidth, height: window.innerHeight });
  el.style.left = `${rect.left}px`;
  el.style.top = `${rect.top}px`;
  el.style.width = `${rect.width}px`;
  el.style.maxHeight = `${rect.maxHeight}px`;
}

function paintColumnInfo(col) {
  const el = $("col-info");
  if (!el) return;
  el.innerHTML = columnInfoHTML(col, { entry: col.id === state.data?.entry, board: state.board });
}

function openColumnInfo(id, btn) {
  const col = columnById(id);
  const el = $("col-info");
  if (!col || !btn || !el) return;
  dismissSeatHover();
  paintColumnInfo(col);
  el.hidden = false;
  state.openInfo = { column: id };
  btn.setAttribute("aria-expanded", "true");
  placeColumnInfo(btn);
}

function closeColumnInfo({ focus } = {}) {
  if (!state.openInfo) return;
  const id = state.openInfo.column;
  const el = $("col-info");
  if (el) {
    el.hidden = true;
    el.innerHTML = "";
  }
  state.openInfo = null;
  const btn = infoBtn(id);
  if (btn) {
    btn.setAttribute("aria-expanded", "false");
    if (focus) btn.focus();
  }
}

function toggleColumnInfo(id, btn) {
  if (state.openInfo?.column === id) {
    closeColumnInfo();
    return;
  }
  closeColumnInfo();
  openColumnInfo(id, btn);
}

function syncColumnInfo() {
  if (!state.openInfo) return;
  const col = columnById(state.openInfo.column);
  const btn = infoBtn(state.openInfo.column);
  if (!col || !btn) {
    closeColumnInfo();
    return;
  }
  paintColumnInfo(col);
  btn.setAttribute("aria-expanded", "true");
  const el = $("col-info");
  if (el) el.hidden = false;
  placeColumnInfo(btn);
}

// ---------- board render ----------

function boardContentSize() {
  const canvas = $("board-canvas");
  const board = $("board");
  return laidOutContent({
    canvasWidth: canvas.offsetWidth,
    canvasHeight: canvas.offsetHeight,
    zoom: state.zoom,
    clientWidth: board.clientWidth,
    clientHeight: board.clientHeight,
  });
}

function syncBoardExtent() {
  const board = $("board");
  const content = boardContentSize();
  const sizer = $("board-sizer");
  sizer.style.width = `${content.width}px`;
  sizer.style.height = `${content.height}px`;
  const next = clampScroll(
    { left: board.scrollLeft, top: board.scrollTop },
    content,
    { width: board.clientWidth, height: board.clientHeight },
  );
  board.scrollLeft = next.left;
  board.scrollTop = next.top;
}

function renderBoard() {
  const frozen = isBoardFrozen(state.boards, state.project, state.board, state.data?.frozen === true);
  const banner = $("board-banner");
  if (banner) {
    banner.hidden = !frozen;
    banner.textContent = frozen ? FROZEN_BANNER_TEXT : "";
  }
  $("board-canvas").innerHTML = boardHTML(state.data, { selected: state.activeTab, positions: state.positions, board: state.board, frozen });
  observeBoardLayout();
  syncBoardExtent();
  paintFocus(false);
  syncCovers();
  paintThreads();
  scheduleNavigator(true);
  syncColumnInfo();
}

function paintFocus(scroll = false) {
  const id = state.focus?.cardId;
  for (const el of $("board").querySelectorAll(".card")) {
    const on = !!id && el.dataset.id === id;
    el.classList.toggle("focus", on);
    if (on && scroll) el.scrollIntoView({ block: "nearest" });
  }
  renderChatContextChips();
}

function moveFocusBy(dir) {
  const cards = boardCards(state.data || {});
  if (!cards.length) return;
  const cursor = state.focus || { column: cards[0].column, cardId: null };
  state.focus = moveFocus(cards, cursor, dir);
  paintFocus(true);
}

function moveColumnBy(dir) {
  const board = state.data || {};
  const cards = boardCards(board);
  const col = moveColumn(board, state.focus?.column || null, dir);
  if (col == null) return;
  const inCol = cards.filter((c) => c.column === col);
  const cardId = inCol.length ? (dir > 0 ? inCol[0].id : inCol[inCol.length - 1].id) : null;
  state.focus = { column: col, cardId };
  paintFocus(true);
}

// ---------- doing-card covers and live ribbons ----------

function doingCards() {
  const out = new Map();
  for (const col of state.data?.columns || []) {
    for (const c of col.doing || []) out.set(c.id, c);
  }
  return out;
}

function coverShell(id) {
  for (const el of document.querySelectorAll("#board .cover")) {
    if (el.dataset.id === id) return el;
  }
  return null;
}

function stopRibbon(entry) {
  if (!entry.ws) return;
  entry.ws.onclose = null;
  entry.ws.onmessage = null;
  entry.ws.close();
  entry.ws = null;
}

function paintCover(id) {
  const entry = state.covers.get(id);
  const el = coverShell(id);
  if (!entry || !el) return;
  el.innerHTML = coverHTML({ graph: entry.graph, progress: entry.progress, ribbon: entry.ribbon });
  if (entry.graph) renderCoverDiagrams(el);
}

// paintRibbon updates the latest log line in place so a chunk never re-renders the board or
// re-runs Mermaid on the graph above it.
function paintRibbon(id) {
  const entry = state.covers.get(id);
  const el = coverShell(id);
  if (!entry || !el) return;
  let span = el.querySelector(".ribbon");
  if (!entry.ribbon) {
    if (span) span.remove();
    return;
  }
  if (!span) {
    span = document.createElement("span");
    span.className = "ribbon";
    el.appendChild(span);
  }
  span.textContent = entry.ribbon;
}

async function loadCover(id) {
  try {
    const card = await api("GET", `/cards/${id}`);
    const entry = state.covers.get(id);
    if (!entry) return;
    entry.graph = taskGraph(card.body);
    entry.progress = taskProgress(card.body);
    paintCover(id);
  } catch {
    /* a cover is best-effort; leave the shell empty */
  }
}

function startRibbon(id) {
  const entry = state.covers.get(id);
  if (!entry || entry.ws) return;
  const ws = new WebSocket(wsURL(`/ws/logs?card=${encodeURIComponent(id)}`));
  entry.ws = ws;
  ws.onmessage = (ev) => {
    if (!state.covers.has(id)) return;
    const msg = JSON.parse(ev.data);
    if (msg.type === "log") {
      entry.tail = appendTail(entry.tail, msg.data.text);
      const line = lastLogLine(entry.tail);
      if (line !== null && line !== entry.ribbon) {
        entry.ribbon = line;
        paintRibbon(id);
      }
    } else if (msg.type === "end") {
      if (entry.ws === ws) {
        ws.onclose = null;
        ws.close();
        entry.ws = null;
      }
    }
  };
  ws.onclose = () => {
    if (entry.ws === ws) entry.ws = null;
  };
}

// syncCovers diffs the previous doing set against the snapshot after a board render. Leaving
// doing closes the ribbon stream and drops the cache; entering doing fetches the body once and
// follows a running log. Re-renders re-apply the cache into the fresh shells.
function syncCovers() {
  const doing = doingCards();
  for (const [id, entry] of state.covers) {
    if (!doing.has(id)) {
      stopRibbon(entry);
      state.covers.delete(id);
    }
  }
  for (const [id, c] of doing) {
    let entry = state.covers.get(id);
    if (!entry) {
      entry = { graph: null, progress: null, ribbon: "", tail: "", fetched: false, ws: null };
      state.covers.set(id, entry);
    }
    if (c.failed) {
      stopRibbon(entry);
    } else {
      if (!entry.fetched) {
        entry.fetched = true;
        loadCover(id);
      }
      if (c.running) startRibbon(id);
      else stopRibbon(entry);
    }
    paintCover(id);
  }
}

// paintThreads draws the focus card's dependency threads in a viewport overlay on main#board.
// Geometry and markup live in threads.js; here we only measure rects and trim to the visible box.
function paintThreads() {
  const board = $("board");
  let svg = document.getElementById("threads");
  const focusId = hoverCard ?? state.activeTab;
  if (!state.data || !focusId) {
    if (svg) svg.innerHTML = "";
    return;
  }
  const edges = threadEdges(state.data, focusId);
  const cardEls = new Map();
  for (const el of board.querySelectorAll(".card")) cardEls.set(el.dataset.id, el);
  const focusEl = cardEls.get(focusId);
  if (!edges.length || !focusEl) {
    if (svg) svg.innerHTML = "";
    return;
  }
  if (!svg) {
    svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
    svg.id = "threads";
    board.appendChild(svg);
  }
  const mainRect = board.getBoundingClientRect();
  const scroll = { left: board.scrollLeft, top: board.scrollTop };
  const toOverlay = (r) => overlayRect(r, mainRect, scroll);
  const focusRect = toOverlay(focusEl.getBoundingClientRect());
  const rects = new Map();
  for (const e of edges) {
    if (e.id == null) continue;
    const el = cardEls.get(e.id);
    if (!el) continue;
    const r = el.getBoundingClientRect();
    if (r.right <= mainRect.left || r.left >= mainRect.right || r.bottom <= mainRect.top || r.top >= mainRect.bottom) continue;
    rects.set(e.id, toOverlay(r));
  }
  const content = boardContentSize();
  svg.style.width = `${content.width}px`;
  svg.style.height = `${content.height}px`;
  svg.innerHTML = threadsSVG(edges, focusRect, rects);
}

let threadFrame = null;
function scheduleThreads() {
  if (threadFrame !== null) return;
  threadFrame = requestAnimationFrame(() => {
    threadFrame = null;
    paintThreads();
  });
}

$("board").addEventListener("click", (e) => {
  if (e.target.closest(".family-chip")) return;
  const info = e.target.closest('[data-act="col-info"]');
  if (info) {
    toggleColumnInfo(info.dataset.col, info);
    e.stopPropagation();
    return;
  }
  const el = e.target.closest(".card");
  if (el) openCard(el.dataset.id);
});

$("closed-tab").addEventListener("input", (e) => {
  const el = e.target.closest(".closed-filter-input");
  if (!el) return;
  state.closedQuery = el.value;
  renderClosedTab();
});

$("closed-tab").addEventListener("click", (e) => {
  if (e.target.closest(".family-chip")) return;
  const el = e.target.closest(".card");
  if (el) openCard(el.dataset.id);
});

$("board").addEventListener("mouseover", (e) => {
  const el = e.target.closest(".card");
  if (el && !el.contains(e.relatedTarget)) {
    hoverCard = el.dataset.id;
    paintThreads();
  }
});

$("board").addEventListener("mouseout", (e) => {
  const el = e.target.closest(".card");
  if (el && !el.contains(e.relatedTarget)) {
    hoverCard = null;
    paintThreads();
  }
});

$("board").addEventListener("focusin", (e) => {
  const el = e.target.closest(".card");
  if (el) {
    hoverCard = el.dataset.id;
    paintThreads();
  }
});

$("board").addEventListener("focusout", (e) => {
  const el = e.target.closest(".card");
  if (el && !el.contains(e.relatedTarget)) {
    hoverCard = null;
    paintThreads();
  }
});

$("board").addEventListener("scroll", () => {
  scheduleThreads();
  scheduleNavigator();
  if (state.openInfo) closeColumnInfo();
});
window.addEventListener("resize", () => {
  scheduleThreads();
  scheduleNavigator(true);
  if (state.panel.open) applyPanelWidth();
  if (state.openInfo) placeColumnInfo(infoBtn(state.openInfo.column));
  if (state.overview.column) placeOverviewColumn(state.overview.column.button);
  if (state.seatHover) placeSeatDetail();
  if (state.cardProgress) placeCardProgress();
});
document.addEventListener("pointerdown", (e) => {
  const target = e.target;
  const closest = (selector) => target && typeof target.closest === "function" ? target.closest(selector) : null;
  if (state.boardPopoverOpen && !closest(".board-picker")) {
    const pop = $("board-popover");
    const active = document.activeElement;
    const focusInside = !!(active && (pop?.contains(active) || active === $("board-select")));
    closeBoardPopover({ focus: focusInside });
  }
  if (state.seatHover) {
    if (state.seatHover.kind === "overview-progress") {
      const onRow = closest(".ov-progress .ov-progress-card");
      if (!onRow) dismissSeatHover();
    } else {
      const onSeat = closest(".seat.held[data-id]");
      if (!onSeat) dismissSeatHover();
    }
  }
  if (state.cardProgress && !closest("#card-progress") && !closest('[data-act="progress"]')) closeCardProgress();
  if (state.overview.column && !closest("#overview-col-pop") && !closest("button.ov-strip-col")) closeOverviewColumn();
  if (!state.openInfo) return;
  if (closest("#col-info") || closest('[data-act="col-info"]')) return;
  closeColumnInfo();
});

// ---------- agents ----------

function connectAgents() {
  clearTimeout(state.agentsReconnectTimer);
  if (state.restarting) return;
  const ws = new WebSocket(wsURL("/ws/agents"));
  state.agentsWS = ws;
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.type === "agents") renderAgents(msg.data);
  };
  ws.onclose = () => {
    if (state.agentsWS === ws) state.agentsWS = null;
    if (state.restarting) return;
    state.agentsReconnectTimer = setTimeout(connectAgents, 2000);
  };
}

function paintAgents() {
  const agents = $("agents");
  if (state.agents && agents) {
    const active = document.activeElement;
    let focusSelector = null;
    let focusIndex = -1;
    if (active && agents.contains(active)) {
      focusIndex = Array.from(agents.querySelectorAll("button")).indexOf(active);
      if (active.dataset?.slot !== undefined) focusSelector = `.seat[data-slot="${active.dataset.slot}"]`;
      else if (active.dataset?.pool !== undefined) focusSelector = `[data-pool="${active.dataset.pool}"]`;
    }
    restoringAgentsFocus = true;
    try {
      agents.innerHTML = seatsHTML(state.agents, { index: seatIndex(), now: Date.now() });
      const next =
        (focusSelector ? agents.querySelector(focusSelector) : null) ||
        (focusIndex >= 0 ? Array.from(agents.querySelectorAll("button"))[focusIndex] : null);
      if (next) next.focus();
    } finally {
      restoringAgentsFocus = false;
    }
    syncSeatHover();
  }
  paintSessionSeat();
}

function seatEl(slot, cardId) {
  const agents = $("agents");
  if (!agents) return null;
  for (const el of agents.querySelectorAll(".seat.held[data-id]")) {
    if (Number(el.dataset.slot) === slot && el.dataset.id === cardId) return el;
  }
  return null;
}

function seatIndex() {
  const summaries = new Map();
  for (const [id, entry] of state.seatCards) if (entry.summary) summaries.set(id, entry.summary);
  return mergeSeatIndex(state.index, summaries);
}

function ensureSeatCards(retryErrors) {
  const running = new Map((state.agents?.running || []).map((r) => [r.cardId, r]));
  for (const id of [...state.seatCards.keys()]) {
    if (!running.has(id) || state.index.has(id)) state.seatCards.delete(id);
  }
  for (const [cardId, slot] of running) {
    if (!cardId || state.index.has(cardId)) continue;
    const previous = state.seatCards.get(cardId);
    if (previous?.status === "loading" || previous?.promise) continue;
    const sig = `${slot.piStatus ?? ""}\u0000${slot.logUrl || ""}`;
    if (previous?.status === "ready" && previous.sig === sig) continue;
    if (previous?.status === "error" && !retryErrors) continue;
    const entry = { status: "loading", summary: previous?.summary ?? null, sig, promise: null };
    state.seatCards.set(cardId, entry);
    entry.promise = api("GET", `/cards/${encodeURIComponent(cardId)}`).then(
      (card) => {
        if (state.seatCards.get(cardId) !== entry) return;
        if (!(state.agents?.running || []).some((r) => r.cardId === cardId)) return;
        entry.summary = seatCardSummary(card);
        entry.status = "ready";
        entry.promise = null;
        paintAgents();
        const hover = state.seatHover;
        if (hover && hover.cardId === cardId && hover.status !== "ready") paintSeatDetail();
      },
      () => {
        if (state.seatCards.get(cardId) !== entry) return;
        entry.status = "error";
        entry.promise = null;
      },
    );
  }
}

function seatDetailSeat(slot, cardId) {
  const index = seatIndex();
  const model = seatModel(state.agents, { index, now: Date.now() });
  const found = model.seats.find((s) => s.i === slot && s.cardId === cardId);
  if (found) return found;
  return {
    i: slot,
    cardId,
    piStatus: "",
    title: index.get(cardId)?.title || short(cardId),
    column: "",
    elapsed: null,
    held: true,
  };
}

function seatHoverAnchor(hover) {
  if (!hover) return null;
  if (hover.kind === "overview-progress") {
    if (!isOverviewMode()) return null;
    const host = $("overview-content");
    if (!host) return null;
    for (const el of host.querySelectorAll(".ov-progress .ov-progress-card")) {
      if (el.dataset.id === hover.cardId && el.isConnected) return el;
    }
    return null;
  }
  return seatEl(hover.slot, hover.cardId);
}

function overviewProgressSeat(cardId, knownCard) {
  const model = seatModel(state.agents, { index: state.index, now: Date.now() });
  const found = model.seats.find((s) => s.cardId === cardId);
  const title = knownCard?.title || short(cardId);
  if (found) return { ...found, title };
  return {
    i: 0,
    cardId,
    piStatus: "",
    title,
    column: knownCard?.column || "",
    elapsed: null,
    held: false,
  };
}

function isCurrentSeatHover(kind, slot, cardId) {
  const hover = state.seatHover;
  if (!hover) return false;
  if (kind === "overview-progress") return hover.kind === "overview-progress" && hover.cardId === cardId;
  return (hover.kind || "seat") === "seat" && hover.slot === slot && hover.cardId === cardId;
}

function placeSeatDetail() {
  const el = $("seat-detail");
  const hover = state.seatHover;
  if (!el || !hover) return;
  const anchor = seatHoverAnchor(hover) || hover.anchor;
  if (!anchor) return;
  hover.anchor = anchor;
  const rect = infoRect(
    anchor.getBoundingClientRect(),
    { width: window.innerWidth, height: window.innerHeight },
    { width: 320, minHeight: 120 },
  );
  el.style.left = `${rect.left}px`;
  el.style.top = `${rect.top}px`;
  el.style.width = `${rect.width}px`;
  el.style.maxHeight = `${rect.maxHeight}px`;
}

function paintSeatDetail() {
  const el = $("seat-detail");
  const hover = state.seatHover;
  if (!el) return;
  if (!hover) {
    el.hidden = true;
    el.innerHTML = "";
    return;
  }
  const seat = hover.kind === "overview-progress"
    ? overviewProgressSeat(hover.cardId, hover.knownCard)
    : seatDetailSeat(hover.slot, hover.cardId);
  el.innerHTML = seatDetailHTML({
    slot: hover.slot,
    seat,
    card: hover.card,
    report: hover.report,
    now: Date.now(),
    status: hover.status,
  });
  el.hidden = false;
  placeSeatDetail();
}

function dismissSeatHover() {
  const hover = state.seatHover;
  if (!hover) return;
  const anchor = seatHoverAnchor(hover);
  if (anchor) anchor.removeAttribute("aria-describedby");
  if (hover.anchor && hover.anchor !== anchor) hover.anchor.removeAttribute("aria-describedby");
  state.seatHover = null;
  const el = $("seat-detail");
  if (el) {
    el.hidden = true;
    el.innerHTML = "";
  }
}

function dismissOverviewSeatHover() {
  if (state.seatHover?.kind === "overview-progress") dismissSeatHover();
}

function syncSeatHover() {
  const hover = state.seatHover;
  if (!hover) return;
  const anchor = seatHoverAnchor(hover);
  if (!anchor) {
    dismissSeatHover();
    return;
  }
  hover.anchor = anchor;
  anchor.setAttribute("aria-describedby", "seat-detail");
  placeSeatDetail();
}

function loadCardDetail(cardId, knownCard = null) {
  const now = Date.now();
  const existing = state.seatHoverCache.get(cardId);
  if (existing?.promise) return existing.promise;
  if (existing && now - existing.at < SEAT_HOVER_TTL) return Promise.resolve(existing);
  const promise = (async () => {
    const card = knownCard || (await api("GET", `/cards/${encodeURIComponent(cardId)}`));
    let report = null;
    let reportFailed = false;
    const range = hoverRange(card, Date.now());
    if (range && card?.project?.name && card?.board) {
      try {
        report = await reportApi(card.project.name, card.board, { from: range.from, to: range.to });
      } catch {
        report = null;
        reportFailed = true;
      }
    }
    return { card, report, reportFailed };
  })();
  const pending = { at: 0, card: knownCard, report: null, promise };
  state.seatHoverCache.set(cardId, pending);
  promise.then(
    (result) => {
      if (state.seatHoverCache.get(cardId) !== pending) return;
      if (result.reportFailed) state.seatHoverCache.delete(cardId);
      else state.seatHoverCache.set(cardId, { at: Date.now(), card: result.card, report: result.report, promise: null });
    },
    () => {
      if (state.seatHoverCache.get(cardId) === pending) state.seatHoverCache.delete(cardId);
    },
  );
  return promise;
}

function loadSeatDetail(cardId) {
  return loadCardDetail(cardId);
}

async function seatCardDetail(cardId) {
  const cached = state.seatHoverCache.get(cardId);
  if (cached?.promise) return (await cached.promise).card;
  if (cached?.card && Date.now() - cached.at < SEAT_HOVER_TTL) return cached.card;
  return await api("GET", `/cards/${encodeURIComponent(cardId)}`);
}

async function loadSeatHover(kind, slot, cardId) {
  try {
    const entry = await loadSeatDetail(cardId);
    if (!isCurrentSeatHover(kind, slot, cardId)) return;
    const hover = state.seatHover;
    hover.status = "ready";
    hover.card = entry.card;
    hover.report = entry.report;
    paintSeatDetail();
  } catch {
    if (!isCurrentSeatHover(kind, slot, cardId)) return;
    const hover = state.seatHover;
    hover.status = "error";
    hover.card = null;
    hover.report = null;
    paintSeatDetail();
  }
}

function refreshSeatHover() {
  const hover = state.seatHover;
  if (!hover) return;
  syncSeatHover();
  if (state.seatHover !== hover) return;
  void loadSeatHover(hover.kind || "seat", hover.slot, hover.cardId);
}

function openSeatHover(slot, cardId, anchor, source) {
  if (!anchor) return;
  const current = state.seatHover;
  if (current && (current.kind || "seat") === "seat" && current.slot === slot && current.cardId === cardId) {
    if (source === "hover") current.hover = true;
    if (source === "focus") current.focus = true;
    current.anchor = anchor;
    anchor.setAttribute("aria-describedby", "seat-detail");
    return;
  }
  if (current) dismissSeatHover();
  closeColumnInfo();
  state.seatHover = {
    kind: "seat",
    slot,
    cardId,
    anchor,
    hover: source === "hover",
    focus: source === "focus",
    status: "loading",
    card: null,
    report: null,
  };
  anchor.setAttribute("aria-describedby", "seat-detail");
  paintSeatDetail();
  void loadSeatHover("seat", slot, cardId);
}

function openOverviewProgressHover(cardId, knownCard, anchor, source) {
  if (!anchor) return;
  hideOverviewPeek();
  const current = state.seatHover;
  if (current && current.kind === "overview-progress" && current.cardId === cardId) {
    if (source === "hover") current.hover = true;
    if (source === "focus") current.focus = true;
    current.anchor = anchor;
    current.knownCard = knownCard;
    anchor.setAttribute("aria-describedby", "seat-detail");
    return;
  }
  if (current) dismissSeatHover();
  closeColumnInfo();
  closeOverviewColumn();
  state.seatHover = {
    kind: "overview-progress",
    slot: 0,
    cardId,
    knownCard,
    anchor,
    hover: source === "hover",
    focus: source === "focus",
    status: "loading",
    card: null,
    report: null,
  };
  anchor.setAttribute("aria-describedby", "seat-detail");
  paintSeatDetail();
  void loadSeatHover("overview-progress", 0, cardId);
}

function leaveSeatHover(slot, cardId, source) {
  const hover = state.seatHover;
  if (!hover || (hover.kind || "seat") !== "seat" || hover.slot !== slot || hover.cardId !== cardId) return;
  if (source === "hover") hover.hover = false;
  else hover.focus = false;
  if (!hover.hover && !hover.focus) dismissSeatHover();
}

function leaveOverviewProgressHover(cardId, source) {
  const hover = state.seatHover;
  if (!hover || hover.kind !== "overview-progress" || hover.cardId !== cardId) return;
  if (source === "hover") hover.hover = false;
  else hover.focus = false;
  if (!hover.hover && !hover.focus) dismissSeatHover();
}

function paintSeatElapsed() {
  const now = Date.now();
  for (const el of document.querySelectorAll("#agents .seat .elapsed[data-started-at]")) {
    el.textContent = elapsedText({ started_at: el.dataset.startedAt }, now);
  }
}

function paintSeatHoverTick() {
  if (state.seatHover) paintSeatDetail();
}

function progressBtn() {
  return $("d-actions")?.querySelector('button[data-act="progress"]') || null;
}

function placeCardProgress() {
  const el = $("card-progress");
  const progress = state.cardProgress;
  if (!el || !progress || !progress.anchor) return;
  const rect = infoRect(
    progress.anchor.getBoundingClientRect(),
    { width: window.innerWidth, height: window.innerHeight },
    { width: 360, minHeight: 140 },
  );
  el.style.left = `${rect.left}px`;
  el.style.top = `${rect.top}px`;
  el.style.width = `${rect.width}px`;
  el.style.maxHeight = `${rect.maxHeight}px`;
}

function paintCardProgress() {
  const el = $("card-progress");
  const progress = state.cardProgress;
  if (!el) return;
  if (!progress) {
    el.hidden = true;
    el.innerHTML = "";
    return;
  }
  const prevScroll = el.querySelector(".card-progress-body")?.scrollTop ?? 0;
  el.innerHTML = cardProgressHTML({
    card: progress.card,
    report: progress.report,
    now: Date.now(),
    status: progress.status,
  });
  el.hidden = false;
  const body = el.querySelector(".card-progress-body");
  if (body) body.scrollTop = prevScroll;
  placeCardProgress();
}

function closeCardProgress({ focus } = {}) {
  const progress = state.cardProgress;
  if (!progress) return;
  state.cardProgress = null;
  const el = $("card-progress");
  if (el) {
    el.hidden = true;
    el.innerHTML = "";
  }
  const current = progressBtn();
  if (progress.anchor) progress.anchor.setAttribute("aria-expanded", "false");
  if (current && current !== progress.anchor) current.setAttribute("aria-expanded", "false");
  if (focus) (current || progress.anchor)?.focus();
}

function syncCardProgress() {
  const progress = state.cardProgress;
  if (!progress) return;
  if (state.activeTab !== progress.cardId) {
    closeCardProgress();
    return;
  }
  const btn = progressBtn();
  if (!btn) {
    closeCardProgress();
    return;
  }
  if (progress.anchor && progress.anchor !== btn) progress.anchor.setAttribute("aria-expanded", "false");
  progress.anchor = btn;
  btn.setAttribute("aria-expanded", "true");
  placeCardProgress();
}

async function loadCardProgress(progress) {
  const current = () => state.cardProgress === progress && state.activeTab === progress.cardId;
  try {
    const entry = await loadCardDetail(progress.cardId, progress.card);
    if (!current()) return;
    progress.card = entry.card || progress.card;
    progress.report = entry.report;
    progress.reportFailed = !!entry.reportFailed;
    progress.status = entry.reportFailed ? "error" : "ready";
    paintCardProgress();
  } catch {
    if (!current()) return;
    progress.report = null;
    progress.reportFailed = true;
    progress.status = "error";
    paintCardProgress();
  }
}

function refreshCardProgress() {
  const progress = state.cardProgress;
  if (!progress) return;
  if (state.activeTab !== progress.cardId) {
    closeCardProgress();
    return;
  }
  syncCardProgress();
  if (state.cardProgress !== progress) return;
  void loadCardProgress(progress);
}

function openCardProgress(btn) {
  const cardId = state.activeTab;
  const card = activeState()?.card;
  if (!cardId || !card || !btn) return;
  closeColumnInfo();
  dismissSeatHover();
  const progress = {
    cardId,
    card,
    anchor: btn,
    status: "loading",
    report: null,
    reportFailed: false,
  };
  state.cardProgress = progress;
  btn.setAttribute("aria-expanded", "true");
  paintCardProgress();
  void loadCardProgress(progress);
}

function toggleCardProgress(btn) {
  if (state.cardProgress?.cardId === state.activeTab) {
    closeCardProgress();
    return;
  }
  if (state.cardProgress) closeCardProgress();
  openCardProgress(btn);
}

function paintCardProgressTick() {
  if (state.cardProgress?.status === "ready") paintCardProgress();
}

function paintSessionSeat() {
  const container = $("session-seat-container");
  if (!container) return;
  const status = state.chat.status;
  const live = !!(status && status.live);
  const busy = !!(status && status.busy);
  const replied = state.chat.cue === "replied";
  const seen = state.panel.open && state.activeTab === "chat";
  const seatState = sessionSeatState({ live, busy, replied, seen });
  container.innerHTML = sessionSeatHTML(seatState, state.board);
}

$("session-seat-container")?.addEventListener("click", (e) => {
  const btn = e.target.closest(".session-seat");
  if (btn) {
    focusChat();
  }
});

function paintCardElapsed() {
  for (const el of document.querySelectorAll("#board .card .elapsed[data-started-at]")) {
    el.textContent = elapsedText({ started_at: el.dataset.startedAt }, Date.now());
  }
}

function paintLogTail() {
  const el = $("d-now").querySelector(".now-log");
  if (el) el.textContent = tailLines(activeState()?.logText ?? "", 3);
}

function renderAgents(a) {
  state.agents = a;
  state.seatHoverCache.clear();
  ensureSeatCards(true);
  paintAgents();
  refreshSeatHover();
  refreshCardProgress();
}

$("agents").addEventListener("mouseover", (e) => {
  const el = e.target.closest(".seat.held[data-id]");
  if (el && !el.contains(e.relatedTarget)) openSeatHover(Number(el.dataset.slot), el.dataset.id, el, "hover");
});
$("agents").addEventListener("mouseout", (e) => {
  const el = e.target.closest(".seat.held[data-id]");
  if (el && !el.contains(e.relatedTarget)) leaveSeatHover(Number(el.dataset.slot), el.dataset.id, "hover");
});
$("agents").addEventListener("focusin", (e) => {
  if (restoringAgentsFocus) return;
  const el = e.target.closest(".seat.held[data-id]");
  if (el) openSeatHover(Number(el.dataset.slot), el.dataset.id, el, "focus");
});
$("agents").addEventListener("focusout", (e) => {
  if (restoringAgentsFocus) return;
  const el = e.target.closest(".seat.held[data-id]");
  if (el && !el.contains(e.relatedTarget)) leaveSeatHover(Number(el.dataset.slot), el.dataset.id, "focus");
});
$("agents").addEventListener("click", async (e) => {
  const step = e.target.closest("button[data-pool]");
  if (step) {
    const n = poolStep(state.agents.slots, Number(step.dataset.pool));
    if (n === null) return;
    try { await api("PUT", "/agents", { agents: n }); } catch (err) { showNotice($("pool-notice"), err.message); }
    return;
  }
  const s = e.target.closest(".seat[data-id]");
  if (!s) return;
  dismissSeatHover();
  const nav = ++state.seatNav;
  const id = s.dataset.id;
  if (state.index.has(id)) {
    await openCard(id, "log");
    return;
  }
  const epoch = state.boardEpoch;
  let card;
  try {
    card = await seatCardDetail(id);
  } catch (err) {
    if (nav === state.seatNav) showNotice($("pool-notice"), err.message);
    return;
  }
  if (nav !== state.seatNav || state.boardEpoch !== epoch) return;
  const resolved = seatTarget({ project: state.project, board: state.board }, card);
  if (!resolved) {
    if (nav === state.seatNav) showNotice($("pool-notice"), "card has no owning board");
    return;
  }
  if (!resolved.switch) {
    await openCard(id, "log");
    return;
  }
  if (!(await mayLeave())) return;
  if (nav !== state.seatNav || state.boardEpoch !== epoch) return;
  try {
    await selectBoard(resolved.target);
  } catch (err) {
    if (nav === state.seatNav) showNotice($("pool-notice"), err.message);
    return;
  }
  if (nav !== state.seatNav) return;
  if (state.project !== resolved.target.project || state.board !== resolved.target.board) return;
  await openCard(id, "log");
});

// ---------- project panel and card tabs ----------

function isFilesTab(id) {
  return id === "files";
}

function isClosedTab(id) {
  return id === CLOSED_ID;
}

function isFileTab(id) {
  return !!id && id !== "files" && state.fileTabs.has(id);
}

function activeState() {
  return state.tabs.get(state.activeTab) || null;
}

function tabModels() {
  return panelTabs(
    state.panel.tabIds,
    (id) => {
      if (state.fileTabs.has(id)) return { kind: "file" };
      const t = state.tabs.get(id);
      return t ? { kind: "card", title: t.title || state.index.get(id)?.title || "" } : null;
    },
    { closed: closedCount(state.data) },
  );
}

function tabCues() {
  const cues = {};
  if (state.activeTab !== "chat" && state.chat.cue) {
    cues["chat"] = state.chat.cue;
  }
  return cues;
}

function isReportMode() {
  return state.view?.mode === "report";
}

function isOverviewMode() {
  return state.overview.open === true;
}

function renderWordmark() {
  const button = $("wordmark");
  if (!button) return;
  const model = wordmarkModel({ overviewOpen: isOverviewMode(), snapshot: state.overview.snapshot });
  button.setAttribute("aria-label", model.ariaLabel);
  button.setAttribute("aria-pressed", String(model.ariaPressed));
  const dest = $("wordmark-dest");
  if (dest) dest.textContent = model.destination;
  const glyph = $("wordmark-glyph");
  if (glyph) glyph.innerHTML = wordmarkGlyphHTML(model.glyph);
}

function hideOverviewPeek() {
  const host = $("overview-peek");
  if (host) {
    host.hidden = true;
    host.innerHTML = "";
  }
  state.overview.peek = null;
}

function positionOverviewPeek(row) {
  const host = $("overview-peek");
  if (!host || !row) return;
  const rect = row.getBoundingClientRect();
  const tip = host.getBoundingClientRect();
  const gap = 8;
  const vw = window.innerWidth || 0;
  const vh = window.innerHeight || 0;
  let left = rect.left;
  let top = rect.bottom + gap;
  if (vw > 0 && tip.width > 0 && left + tip.width > vw - gap) {
    left = Math.max(gap, vw - tip.width - gap);
  }
  if (vh > 0 && tip.height > 0 && top + tip.height > vh - gap) {
    top = Math.max(gap, rect.top - tip.height - gap);
  }
  host.style.left = `${Math.round(Math.max(0, left))}px`;
  host.style.top = `${Math.round(Math.max(0, top))}px`;
}

function showOverviewPeek(row) {
  dismissOverviewSeatHover();
  if (!row || !isOverviewMode()) return hideOverviewPeek();
  const card = overviewCardIndex(state.overview.snapshot).get(row.dataset.id);
  if (!card) return hideOverviewPeek();
  const html = peekHTML(peekModel(card));
  const host = $("overview-peek");
  if (!host || !html) return hideOverviewPeek();
  host.innerHTML = html;
  host.hidden = false;
  state.overview.peek = { id: card.id };
  positionOverviewPeek(row);
}

function findOverviewColumn(projectLink, boardId, columnId) {
  const snapshot = state.overview.snapshot;
  for (const project of snapshot?.projects || []) {
    if ((project.name || project.id) !== projectLink) continue;
    for (const board of project.boards || []) {
      if ((board.id || board.name) !== boardId) continue;
      const column = (board.columns || []).find((col) => col.id === columnId);
      if (column) return { board, column };
    }
  }
  return null;
}

function placeOverviewColumn(btn) {
  const host = $("overview-col-pop");
  if (!host || !btn) return;
  const rect = infoRect(
    btn.getBoundingClientRect(),
    { width: window.innerWidth, height: window.innerHeight },
    { width: 380, gutter: 16, gap: 0, minHeight: 120 },
  );
  host.style.left = `${rect.left}px`;
  host.style.top = `${rect.top}px`;
  host.style.width = `${rect.width}px`;
  host.style.maxHeight = `${rect.maxHeight}px`;
}

function openOverviewColumn(btn) {
  if (!btn || !isOverviewMode()) return;
  dismissOverviewSeatHover();
  const host = $("overview-col-pop");
  const project = btn.dataset.project || "";
  const boardId = btn.dataset.board || "";
  const columnId = btn.dataset.column || "";
  const found = findOverviewColumn(project, boardId, columnId);
  if (!host || !found) {
    closeOverviewColumn();
    return;
  }
  const html = columnPopoverHTML(found.board, found.column);
  if (!html) {
    closeOverviewColumn();
    return;
  }
  const key = `${project}\u0000${boardId}\u0000${columnId}`;
  if (state.overview.column?.key === key) {
    placeOverviewColumn(btn);
    return;
  }
  closeOverviewColumn();
  hideOverviewPeek();
  host.innerHTML = html;
  host.setAttribute("aria-label", `Cards in ${displayName(found.column.id)}`);
  host.hidden = false;
  btn.setAttribute("aria-expanded", "true");
  state.overview.column = { key, project, board: boardId, column: columnId, button: btn };
  placeOverviewColumn(btn);
}

let suppressOverviewColumnFocus = false;

function closeOverviewColumn({ focus } = {}) {
  const current = state.overview.column;
  const host = $("overview-col-pop");
  if (host) {
    host.hidden = true;
    host.innerHTML = "";
    host.removeAttribute("aria-label");
  }
  if (!current) return;
  state.overview.column = null;
  if (!current.button) return;
  current.button.setAttribute("aria-expanded", "false");
  if (focus && current.button.isConnected) {
    suppressOverviewColumnFocus = true;
    try {
      current.button.focus();
    } finally {
      suppressOverviewColumnFocus = false;
    }
  }
}

function keepOverviewColumnOpen(related) {
  const current = state.overview.column;
  if (!related || !current) return false;
  const host = $("overview-col-pop");
  if (host && (host === related || host.contains(related))) return true;
  return Boolean(current.button && current.button.contains(related));
}

function renderOverview() {
  closeOverviewColumn();
  dismissOverviewSeatHover();
  renderWordmark();
  hideOverviewPeek();
  const host = $("overview-content");
  if (!host) return;
  host.innerHTML = overviewShellHTML({
    snapshot: state.overview.snapshot,
    loading: state.overview.loading,
    error: state.overview.error,
    now: Date.now(),
    streamDisconnected: Boolean(state.overview.snapshot) && !state.overview.connected,
  });
}

function sameBoardRoute(a, b) {
  return !!a && !!b && a.project === b.project && a.board === b.board;
}

function openOverview({ push = true, origin = null } = {}) {
  closeOverviewColumn();
  const current = state.project && state.board ? { project: state.project, board: state.board } : null;
  const routeOrigin = origin || state.overview.origin || current;
  if (isReportMode()) {
    state.view = leaveReport(state.view);
    saveView(localStorage, state.project, state.view);
    hideReportTooltip();
    stopReportResize();
  }
  state.overview.origin = routeOrigin;
  state.overview.open = true;
  if (push && routeOrigin) {
    history.pushState({ overview: true, origin: routeOrigin }, "", overviewHash(routeOrigin));
  }
  applyViewMode();
  renderOverview();
  // A failed boot snapshot leaves nothing to render; retry the single fetch when the surface opens.
  if (!state.overview.snapshot && !state.overview.loading) void loadOverview();
}

function leaveOverview() {
  if (!isOverviewMode()) return;
  closeOverviewColumn();
  dismissOverviewSeatHover();
  const origin = state.overview.origin;
  state.overview.open = false;
  state.overview.origin = null;
  if (parseOverviewHash(location.hash)) {
    history.replaceState(null, "", location.pathname + location.search);
  }
  applyViewMode({ restoreBoardScroll: true });
  if (origin && !sameBoardRoute(origin, { project: state.project, board: state.board })) {
    void selectBoard(origin);
  }
}

function onOverviewPopState() {
  closeOverviewColumn();
  dismissOverviewSeatHover();
  const route = parseOverviewHash(location.hash);
  if (route) {
    if (!isOverviewMode()) {
      const kept = sameBoardRoute(state.overview.origin, route) ? state.overview.origin : null;
      const origin = kept || resolveOverviewOrigin(route, state.boards, localStorage.getItem("board")) || route;
      openOverview({ push: false, origin });
    }
    return;
  }
  if (isOverviewMode()) {
    const origin = state.overview.origin;
    state.overview.open = false;
    state.overview.origin = null;
    applyViewMode({ restoreBoardScroll: true });
    if (origin && !sameBoardRoute(origin, { project: state.project, board: state.board })) {
      void selectBoard(origin);
    }
  }
}

async function loadOverview() {
  if (state.overview.snapshot || state.overview.loading) return;
  state.overview.loading = true;
  state.overview.error = "";
  renderOverview();
  try {
    const snapshot = normalizeOverview(await overviewApi());
    state.overview.snapshot = snapshot;
    state.overview.seq = snapshot.seq;
    state.overview.error = "";
    renderOverview();
    connectOverviewStream();
  } catch (err) {
    state.overview.error = err?.message ?? String(err);
  } finally {
    state.overview.loading = false;
    renderOverview();
  }
}

function connectOverviewStream() {
  clearTimeout(state.overview.reconnectTimer);
  state.overview.reconnectTimer = null;
  if (state.restarting) return;
  const old = state.overview.ws;
  if (old) {
    old.onopen = null;
    old.onmessage = null;
    old.onclose = null;
    old.close();
  }
  const ws = new WebSocket(wsURL(`/ws/overview?since=${state.overview.seq}`));
  state.overview.ws = ws;
  ws.onopen = () => {
    if (state.overview.ws !== ws) return;
    state.overview.connected = true;
    renderOverview();
  };
  ws.onmessage = (ev) => {
    if (state.overview.ws !== ws) return;
    let msg;
    try {
      msg = JSON.parse(ev.data);
    } catch {
      return;
    }
    if (!msg || msg.type !== "overview") return;
    const snapshot = normalizeOverview(msg.data);
    state.overview.snapshot = snapshot;
    state.overview.seq = snapshot.seq || msg.seq || state.overview.seq;
    state.overview.connected = true;
    renderOverview();
  };
  ws.onclose = () => {
    if (state.overview.ws !== ws) return;
    state.overview.ws = null;
    state.overview.connected = false;
    renderOverview();
    if (state.restarting) return;
    state.overview.reconnectTimer = setTimeout(connectOverviewStream, 1500);
  };
}

function boardScrollPosition() {
  const board = $("board");
  return { left: board.scrollLeft || 0, top: board.scrollTop || 0 };
}

function renderStrip() {
  $("tabstrip").innerHTML = tabStripHTML(tabModels(), state.activeTab, tabCues());
}

function applyViewMode({ restoreBoardScroll = false } = {}) {
  const overview = isOverviewMode();
  if (!overview) {
    closeOverviewColumn();
    dismissOverviewSeatHover();
  }
  const report = !overview && isReportMode();
  $("overview-view").hidden = !overview;
  $("report-view").hidden = !report;
  $("board").hidden = overview || report;
  $("zoom").hidden = overview || report;
  if (overview || report) {
    $("navigator").hidden = true;
    $("navigator").innerHTML = "";
  } else {
    $("navigator").hidden = !state.navigatorShown;
    if (restoreBoardScroll) {
      const board = $("board");
      board.scrollLeft = state.view.scroll.left;
      board.scrollTop = state.view.scroll.top;
    }
    const zoom = state.project ? loadZoom(localStorage, state.project) : state.zoom;
    applyZoom(zoom, null, false);
    scheduleNavigator(true);
  }
  renderStrip();
  renderWordmark();
}

function applyPanelWidth() {
  const w = clampWidth(state.panel.width ?? 480, window.innerWidth);
  $("panel").style.width = `${w}px`;
}

function syncPanelChrome() {
  $("panel").hidden = !state.panel.open;
  if (state.panel.open) applyPanelWidth();
  scheduleNavigator(true);
}

// ---------- board zoom ----------

function boardCentre() {
  const board = $("board");
  const rect = board.getBoundingClientRect();
  return { x: rect.left + board.clientWidth / 2, y: rect.top + board.clientHeight / 2 };
}

function paintZoom(shown = navigatorView().shown) {
  state.navigatorShown = shown;
  $("zoom").innerHTML = zoomHTML(state.zoom) + navigatorToggleHTML(shown);
}

function applyZoom(next, point = null, persist = true) {
  const from = state.zoom;
  const to = clampZoom(next);
  let anchor = null;
  if (point && to !== from) {
    const board = $("board");
    const rect = board.getBoundingClientRect();
    anchor = {
      left: board.scrollLeft,
      top: board.scrollTop,
      px: point.x - rect.left,
      py: point.y - rect.top,
    };
  }
  state.zoom = to;
  $("board").style.setProperty("--board-zoom", String(to));
  if (anchor) {
    const board = $("board");
    const { left, top } = anchoredScroll({ ...anchor, from, to });
    board.scrollLeft = left;
    board.scrollTop = top;
  }
  paintZoom();
  if (persist && state.project) saveZoom(localStorage, state.project, to);
  if (to !== from) {
    scheduleThreads();
    scheduleNavigator(true);
  }
  syncBoardExtent();
}

function zoomCommand(action) {
  const board = $("board");
  const point = boardCentre();
  switch (action) {
    case "zoom-out":
      applyZoom(stepZoom(state.zoom, -1), point);
      break;
    case "zoom-in":
      applyZoom(stepZoom(state.zoom, 1), point);
      break;
    case "zoom-reset":
      applyZoom(1, point);
      break;
    case "zoom-fit":
      applyZoom(fitZoom(board.clientWidth, $("board-canvas").querySelectorAll(".column").length), point);
      break;
  }
}

$("zoom").addEventListener("click", (e) => {
  const navBtn = e.target.closest("button[data-nav='toggle']");
  if (navBtn) {
    toggleNavigator();
    return;
  }
  const btn = e.target.closest("button[data-zoom]");
  if (!btn) return;
  zoomCommand(`zoom-${btn.dataset.zoom}`);
});

$("board").addEventListener(
  "wheel",
  (e) => {
    if (!e.ctrlKey && !e.metaKey) return;
    e.preventDefault();
    applyZoom(wheelZoom(state.zoom, e.deltaY), { x: e.clientX, y: e.clientY });
  },
  { passive: false },
);

// ---------- board navigator ----------

function navigatorBox() {
  return { left: 0, top: 0, ...NAV_SIZE };
}

function navigatorView() {
  const board = $("board");
  const content = boardContentSize();
  const viewport = { left: board.scrollLeft, top: board.scrollTop, width: board.clientWidth, height: board.clientHeight };
  const context = { hasData: Boolean(state.data), wholeVisible: wholeBoardVisible(content, viewport) };
  return { content, viewport, context, shown: navigatorShown(state.navigator, context) };
}

function toggleNavigator() {
  const view = navigatorView();
  state.navigator = toggledNavigator(state.navigator, view.context);
  if (state.project) saveNavigator(localStorage, state.project, state.navigator);
  paintZoom();
  rebuildNavigator();
}

function rebuildNavigator() {
  const nav = $("navigator");
  if (isOverviewMode() || isReportMode()) {
    nav.hidden = true;
    nav.innerHTML = "";
    return;
  }
  const view = navigatorView();
  if (state.navigatorShown !== view.shown) paintZoom(view.shown);
  if (!view.shown) {
    nav.hidden = true;
    nav.innerHTML = "";
    return;
  }
  const board = $("board");
  const mainRect = board.getBoundingClientRect();
  const scroll = { left: board.scrollLeft, top: board.scrollTop };
  const toOverlay = (r) => overlayRect(r, mainRect, scroll);
  const columns = [...board.querySelectorAll(".column")].map((el, index) => {
    const cname = el.querySelector(".cname")?.textContent?.trim();
    return {
      id: cname || index,
      holding: el.classList.contains("holding"),
      rect: toOverlay(el.getBoundingClientRect()),
    };
  });
  const cards = [...board.querySelectorAll(".card")].map((el) => ({
    id: el.dataset.id,
    classes: el.className,
    rect: toOverlay(el.getBoundingClientRect()),
  }));
  nav.innerHTML = navigatorSVG({ columns, cards, content: view.content, box: navigatorBox(), viewport: view.viewport });
  nav.hidden = false;
}

function paintNavigatorViewport() {
  const viewportEl = $("navigator").querySelector(".nav-viewport");
  if (!viewportEl) return;
  const board = $("board");
  const content = boardContentSize();
  const viewport = { left: board.scrollLeft, top: board.scrollTop, width: board.clientWidth, height: board.clientHeight };
  const rect = viewportRect(viewport, content, navigatorBox());
  viewportEl.setAttribute("x", String(rect.left));
  viewportEl.setAttribute("y", String(rect.top));
  viewportEl.setAttribute("width", String(rect.width));
  viewportEl.setAttribute("height", String(rect.height));
}

function setBoardScroll(next) {
  const board = $("board");
  board.scrollLeft = next.left;
  board.scrollTop = next.top;
  scheduleNavigator();
}

let navDrag = null;
let navDragMoved = false;
$("navigator").addEventListener("pointerdown", (ev) => {
  if (!ev.target.closest?.(".nav-viewport")) return;
  navDrag = { pointerId: ev.pointerId, x: ev.clientX, y: ev.clientY };
  navDragMoved = false;
  ev.target.closest(".nav-viewport").setPointerCapture?.(ev.pointerId);
  ev.preventDefault();
});
window.addEventListener("pointermove", (ev) => {
  if (!navDrag || ev.pointerId !== navDrag.pointerId) return;
  const board = $("board");
  const box = navigatorBox();
  const content = boardContentSize();
  const viewport = { left: board.scrollLeft, top: board.scrollTop, width: board.clientWidth, height: board.clientHeight };
  const delta = { x: ev.clientX - navDrag.x, y: ev.clientY - navDrag.y };
  if (delta.x || delta.y) navDragMoved = true;
  const next = dragScroll(delta, box, content, viewport, { left: board.scrollLeft, top: board.scrollTop });
  navDrag.x = ev.clientX;
  navDrag.y = ev.clientY;
  setBoardScroll(next);
  ev.preventDefault();
});
const endNavDrag = (ev) => {
  if (!navDrag || ev.pointerId !== navDrag.pointerId) return;
  $("navigator").querySelector(".nav-viewport")?.releasePointerCapture?.(ev.pointerId);
  navDrag = null;
};
window.addEventListener("pointerup", endNavDrag);
window.addEventListener("pointercancel", (ev) => {
  if (!navDrag || ev.pointerId !== navDrag.pointerId) return;
  navDragMoved = false;
  endNavDrag(ev);
});
$("navigator").addEventListener("click", (ev) => {
  if (navDragMoved) {
    navDragMoved = false;
    return;
  }
  const board = $("board");
  const rect = $("navigator").getBoundingClientRect();
  const box = navigatorBox();
  const content = boardContentSize();
  const viewport = { left: board.scrollLeft, top: board.scrollTop, width: board.clientWidth, height: board.clientHeight };
  const next = clickScroll({ x: ev.clientX - rect.left, y: ev.clientY - rect.top }, box, content, viewport);
  setBoardScroll(next);
});
const NAV_PAN_KEYS = { ArrowLeft: "left", ArrowRight: "right", ArrowUp: "up", ArrowDown: "down" };
$("navigator").addEventListener("keydown", (ev) => {
  const dir = NAV_PAN_KEYS[ev.key];
  if (!dir) return;
  ev.preventDefault();
  ev.stopPropagation();
  const board = $("board");
  const content = boardContentSize();
  const viewport = { left: board.scrollLeft, top: board.scrollTop, width: board.clientWidth, height: board.clientHeight };
  const next = panBy(dir, { left: board.scrollLeft, top: board.scrollTop }, viewport, content);
  setBoardScroll(next);
});

let boardResizeObserver = null;

function observeBoardLayout() {
  if (typeof ResizeObserver === "undefined") return;
  if (boardResizeObserver) boardResizeObserver.disconnect();
  boardResizeObserver = new ResizeObserver(() => {
    if (isReportMode() || isOverviewMode()) return;
    syncBoardExtent();
    scheduleNavigator(true);
  });
  const canvas = $("board-canvas");
  boardResizeObserver.observe(canvas);
  for (const col of canvas.querySelectorAll(".column")) boardResizeObserver.observe(col);
}

let navigatorFrame = null;
let navigatorRebuild = false;
function scheduleNavigator(rebuild = false) {
  if (rebuild) navigatorRebuild = true;
  if (navigatorFrame !== null) return;
  navigatorFrame = requestAnimationFrame(() => {
    navigatorFrame = null;
    const shouldRebuild = navigatorRebuild;
    navigatorRebuild = false;
    if (shouldRebuild) rebuildNavigator();
    else paintNavigatorViewport();
  });
}

function persistPanel() {
  if (!state.project) return;
  state.panel.tabIds = tabsToIds(tabModels());
  state.panel.active = state.activeTab;
  savePanel(localStorage, state.project, state.panel);
}

function renderActiveTab() {
  const activeId = state.activeTab;
  $("card-tab").hidden = true;
  $("chat-tab").hidden = true;
  $("files-tab").hidden = true;
  $("file-tab").hidden = true;
  $("closed-tab").hidden = true;

  if (!activeId) {
    renderStrip();
    return;
  }

  if (isClosedTab(activeId)) {
    $("closed-tab").hidden = false;
    renderStrip();
    renderClosedTab();
    return;
  }

  if (isFilesTab(activeId)) {
    $("files-tab").hidden = false;
    renderStrip();
    renderFilesTab();
    return;
  }

  if (isFileTab(activeId)) {
    $("file-tab").hidden = false;
    renderStrip();
    renderFileTab(activeId);
    return;
  }

  const isChat = state.activeTab === "chat";
  $("chat-tab").hidden = !isChat;
  const t = activeState();
  $("card-tab").hidden = isChat || !t;
  renderStrip();
  if (isChat) {
    state.chat.cue = null;
    paintSessionSeat();
    renderStrip();
    paintChatControls();
    if (state.chat.follow) followChat();
    return;
  }
  if (!t) return;
  state.tab = cardTab(t.card, state.tab);
  renderRuns();
  renderCard();
  if (state.panel.open) switchTab(state.tab);
}

function rememberEdit(t) {
  if (t?.editing) t.editText = $("d-edit").value;
}

// activateTab saves the outgoing tab's buffer, stops its socket, then renders the incoming
// tab and restarts its socket only when its sub-tab is Log or its card has a live run.
function activateTab(toId) {
  const prevId = state.activeTab;
  const prev = activeState();
  if (prevId !== toId) closeCardProgress();
  if (prev && prevId !== toId) {
    rememberEdit(prev);
    stopLog(prev);
  }
  if (prevId && prevId !== toId && isFileTab(prevId)) destroyFileEditor(prevId);
  state.activeTab = toId ?? null;
  state.mru = touchMru(state.mru, toId);
  state.panel.active = state.activeTab;
  $("run-switch").open = false;

  renderActiveTab();
  const next = activeState();
  $("card-tab").hidden = !next;
  if (!next) {
    showMessage("");
    renderStrip();
    persistPanel();
    return;
  }
  let refreshing;
  if (prevId !== toId) {
    showMessage("");
    $("d-reload").hidden = !next.stale;
    renderStrip();
    renderRuns();
    renderCard();
    refreshing = refreshCard();
  }
  state.tab = cardTab(next.card, state.tab);
  if (state.panel.open) switchTab(state.tab);
  persistPanel();
  return refreshing;
}

// ---------- Session Files, Tree, File Tabs, Quick Open ----------

// applySessionFiles folds a session stream message into the Files view and refreshes open
// file tabs whose git status changed.
async function applySessionFiles(msg) {
  const next = statusReduce(state.sessionStatus, msg);
  if (next === state.sessionStatus) return;
  state.sessionStatus = next;
  setChanges(next.porcelain);

  const openPaths = Array.from(state.fileTabs.keys());
  for (const p of recheckPaths(next.porcelain, openPaths)) {
    const tab = state.fileTabs.get(p);
    if (!tab) continue;
    try {
      const disk = await apiFile(state.project, state.board, p);
      state.fileTabs.set(p, tabReduce(tab, { type: "version-fetched", file: disk }));
      if (state.activeTab === p) renderFileTab(p);
      renderStrip();
    } catch {}
  }
}

async function loadInitialTree() {
  if (!state.project) return;
  try {
    const [treeRes, statRes] = await Promise.all([
      apiTree(state.project, state.board, ""),
      apiStatus(state.project, state.board).catch(() => ({ entries: [] })),
    ]);
    state.treeState = setChildren(state.treeState, "", treeRes?.entries || []);
    setChanges(statRes?.entries);
  } catch (err) {
    state.treeState = { ...state.treeState, error: err.message };
    if (state.activeTab === "files") renderFilesTab();
  }
}

// setChanges replaces the Changes entries, keeping the diffs of paths still dirty, and fetches
// the missing diffs while the Changes view is showing.
function setChanges(entries) {
  const list = entries || [];
  const keep = new Set(list.map((e) => e.path));
  const diffs = Object.fromEntries(Object.entries(state.changesState.diffs).filter(([p]) => keep.has(p)));
  state.changesState = { ...state.changesState, entries: list, diffs };
  if (state.changesState.active) loadDiffs();
  if (state.activeTab === "files") renderFilesTab();
}

async function loadDiffs() {
  const { entries, diffs, loading } = state.changesState;
  const missing = entries.filter((e) => !diffs[e.path] && !loading[e.path]).map((e) => e.path);
  if (!missing.length) return;
  for (const p of missing) state.changesState.loading[p] = true;
  if (state.activeTab === "files") renderFilesTab();
  await Promise.all(missing.map(async (p) => {
    try {
      const d = await apiDiff(state.project, state.board, p);
      state.changesState.diffs[p] = { content: d?.content || "", truncated: Boolean(d?.truncated) };
    } catch (err) {
      state.changesState.diffs[p] = { content: err.message, truncated: false };
    }
    state.changesState.loading[p] = false;
  }));
  if (state.activeTab === "files") renderFilesTab();
}

function renderClosedTab() {
  const el = $("closed-tab");
  if (!el.querySelector(".closed-body")) el.innerHTML = closedShellHTML();
  el.querySelector(".closed-body").innerHTML = closedBodyHTML({
    cards: state.data?.closed || [],
    query: state.closedQuery,
    selected: state.activeTab,
    positions: state.closedPositions,
    board: state.board,
  });
}

// openClosedTab shows the pinned Closed tab in the panel without re-opening the board's
// closed holding column.
function openClosedTab() {
  closeReport();
  state.panel.open = true;
  syncPanelChrome();
  activateTab(CLOSED_ID);
}

// ---------- report view ----------

function freshReportState(project) {
  return {
    prefs: loadReportPrefs(localStorage, project),
    cache: new Map(),
    histories: new Map(),
    key: null,
    range: null,
    loading: false,
    error: "",
    inflightKey: null,
    seq: 0,
    view: null,
    pendingAnimate: false,
    morphFrom: null,
    lastRequest: null,
    clock: "lead",
    retryColumn: null,
    retryHover: null,
    causeColumn: null,
    widths: {},
  };
}

function reportModelKey(prefs) {
  const custom = prefs.custom;
  return [state.project, state.board, prefs.range, custom?.from ?? "", custom?.to ?? "", prefs.compare ? "1" : "0"].join("|");
}

function reportWindowKey(range) {
  return `${range.from}:${range.to}`;
}

// needsHistory is true when the range depends on the server's earliest recorded event: the
// default choice (no explicit range) and All.
function needsHistory(prefs) {
  return !prefs.range || prefs.range === "all";
}

// reportRequestRange resolves the window to ask the server for. Ranges that depend on history
// need a wide window so the server's earliest event can replace the provisional day; explicit
// presets are exact.
function reportRequestRange(prefs, now) {
  if (needsHistory(prefs)) {
    const today = localCalendar.startOfDay(now);
    return {
      preset: prefs.range || "default",
      from: localCalendar.startOfDay(0),
      to: localCalendar.addDays(today, 1),
      days: 0,
      label: "",
    };
  }
  return rangeFor(prefs, now, localCalendar);
}

function captureReportGeometry(el) {
  const map = new Map();
  if (!el || typeof el.querySelectorAll !== "function") return map;
  for (const area of el.querySelectorAll(".chart-area[data-key]")) {
    map.set(`area:${area.getAttribute("data-key")}`, area.getAttribute("d"));
  }
  let i = 0;
  for (const bar of el.querySelectorAll(".chart-bar")) {
    map.set(`bar:${i++}`, bar.getAttribute("d"));
  }
  return map;
}

// animateReportGeometry interpolates numeric path coordinates over 220ms; reduced motion
// leaves the final frame immediately. The marks themselves still come from charts.js.
const REPORT_MORPH_MS = 220;
function animateReportGeometry(el, before) {
  if (!before || !before.size || typeof el.querySelectorAll !== "function") return;
  if (typeof window.matchMedia === "function" && window.matchMedia("(prefers-reduced-motion: reduce)").matches) return;
  const numeric = /-?\d+(?:\.\d+)?/g;
  const animate = (node, fromD) => {
    const toD = node.getAttribute("d");
    if (!fromD || !toD || fromD === toD) return;
    const fromNums = fromD.match(numeric) || [];
    const toNums = toD.match(numeric) || [];
    if (fromNums.length !== toNums.length) return;
    if (typeof requestAnimationFrame !== "function") return;
    const start = typeof performance !== "undefined" && typeof performance.now === "function" ? performance.now() : Date.now();
    const tick = (ts) => {
      const at = typeof ts === "number" ? ts : Date.now();
      const t = Math.min(1, Math.max(0, (at - start) / REPORT_MORPH_MS));
      const eased = t * t * (3 - 2 * t);
      let index = 0;
      node.setAttribute(
        "d",
        toD.replace(numeric, () => {
          const a = Number(fromNums[index] ?? 0);
          const b = Number(toNums[index] ?? 0);
          index++;
          return String(Number((a + (b - a) * eased).toFixed(2)));
        }),
      );
      if (t < 1) requestAnimationFrame(tick);
      else node.setAttribute("d", toD);
    };
    requestAnimationFrame(tick);
  };
  for (const area of el.querySelectorAll(".chart-area[data-key]")) {
    animate(area, before.get(`area:${area.getAttribute("data-key")}`));
  }
  let i = 0;
  for (const bar of el.querySelectorAll(".chart-bar")) {
    animate(bar, before.get(`bar:${i++}`));
  }
}

function reportHistoryInput(history, previousHistory, range, previousWindow, compare) {
  const report = history?.raw || history;
  const before = compare && previousHistory ? { report: previousHistory.raw || previousHistory, range: previousWindow } : null;
  return reportInputs(report, range, before);
}

function reportCycleInput(history, previousHistory, range, previousWindow, compare) {
  const report = history?.raw || history;
  const before = compare && previousHistory ? { report: previousHistory.raw || previousHistory, range: previousWindow } : null;
  return cycleInputs(report, range, before);
}

function reportFlowInput(history, previousHistory, range, previousWindow, compare, prepared = null) {
  const report = history?.raw || history;
  const before = compare && previousHistory ? { report: previousHistory.raw || previousHistory, range: previousWindow } : null;
  const events = Array.isArray(history?.events)
    ? history.events.map((event) => ({
        card: event.card,
        seq: event.seq,
        at: event.at,
        kind: event.kind,
        from: event.from,
        to: event.to,
        sub: event.sub,
        fromSub: event.fromSub,
      }))
    : [];
  const metrics = prepared
    ? { retries: prepared.retries, cycle: prepared.cycle }
    : { retries: reportInputs(report, range), cycle: cycleInputs(report, range) };
  return {
    columns: Array.isArray(history?.columns) ? history.columns : [],
    events,
    metrics,
    compare: before
      ? { retries: reportInputs(before.report, before.range), cycle: cycleInputs(before.report, before.range) }
      : null,
  };
}

function reportBurnupRange(view) {
  const range = view?.range;
  if (!range || !Number.isFinite(range.from) || !Number.isFinite(range.to)) return undefined;
  return {
    from: localCalendar.dayKey(range.from),
    to: localCalendar.dayKey(localCalendar.addDays(range.to, -1)),
  };
}

function burnupViewData(view) {
  const cards = Array.isArray(view?.burnupCards) ? view.burnupCards : [];
  const selection = normalizeSelection(state.burnup);
  const match = selectCards(cards, selection);
  const series = burnupSeries(cards, selection, reportBurnupRange(view));
  const days = series.days;
  return { days, forecast: burnupForecast(days), selection, match, view: state.burnupView };
}

function paintBurnupParts() {
  const view = state.report.view;
  if (!view) return;
  const root = $("report-view").querySelector(".burnup");
  if (!root) return;
  const temp = document.createElement("div");
  temp.innerHTML = burnupHTML(burnupViewData(view), state.report.widths?.burnup ?? null);
  const next = temp.querySelector(".burnup");
  if (!next) return;
  const editor = root.querySelector(".burnup-editor");
  const nextEditor = next.querySelector(".burnup-editor");
  if (editor && nextEditor) {
    for (const child of [...editor.children]) {
      if (!child.classList.contains("burnup-field")) child.remove();
    }
    for (const child of [...nextEditor.children]) {
      if (!child.classList.contains("burnup-field")) editor.appendChild(child);
    }
  }
  const controls = root.querySelector(".burnup-controls");
  for (const old of [...root.querySelectorAll(".burnup-toggle, .burnup-chart, .burnup-hint")]) old.remove();
  const nextToggle = next.querySelector(".burnup-toggle");
  if (controls && nextToggle) controls.appendChild(nextToggle);
  const nextChart = next.querySelector(".burnup-chart");
  if (nextChart) root.appendChild(nextChart);
  const nextHint = next.querySelector(".burnup-hint");
  if (nextHint) root.appendChild(nextHint);
  observeReportCharts();
}

function reportHTMLWithSections(view, clock = "lead", widths = null) {
  const widthMap = widths && typeof widths === "object" ? widths : null;
  if (view && !view.loading && !view.error) {
    return reportPageHTML({ ...view, clock, burnup: burnupViewData(view) }, widthMap);
  }
  return reportPageHTML(view, widthMap);
}

async function fetchReportHistory(range) {
  const payload = await reportApi(state.project, state.board, range);
  const history = adaptReport(payload, state.data);
  history.raw = payload;
  history.burnupCards = reportCards(payload);
  return history;
}

let reportResizeObserver = null;
let reportResizeTimer = null;
let reportResizePending = null;
const REPORT_RESIZE_DEBOUNCE_MS = 20;

function stopReportResize() {
  if (reportResizeObserver) reportResizeObserver.disconnect();
  reportResizeObserver = null;
  clearTimeout(reportResizeTimer);
  reportResizeTimer = null;
  reportResizePending = null;
}

function chartElementWidth(el, entry = null) {
  const fromEntry = entry?.contentRect?.width;
  if (typeof fromEntry === "number" && Number.isFinite(fromEntry) && fromEntry > 0) return fromEntry;
  const rect = typeof el.getBoundingClientRect === "function" ? el.getBoundingClientRect() : null;
  const width = rect && Number.isFinite(rect.width) ? rect.width : el.clientWidth;
  return typeof width === "number" && Number.isFinite(width) && width > 0 ? width : 0;
}

function onReportChartsResized(entries = []) {
  const root = $("report-view");
  if (!root || root.hidden) return;
  const byTarget = new Map((entries || []).map((entry) => [entry.target, entry]));
  const measured = { ...state.report.widths };
  for (const el of root.querySelectorAll("[data-chart-measure]")) {
    const key = el.dataset.chartMeasure;
    if (!key) continue;
    const width = chartElementWidth(el, byTarget.get(el));
    if (width > 0) measured[key] = width;
  }
  if (!Object.keys(changedChartWidths(state.report.widths, measured)).length) return;
  reportResizePending = measured;
  clearTimeout(reportResizeTimer);
  reportResizeTimer = setTimeout(() => {
    reportResizeTimer = null;
    const widths = reportResizePending;
    reportResizePending = null;
    if (!widths || !isReportMode()) return;
    state.report.widths = widths;
    paintReport({ animate: false });
  }, REPORT_RESIZE_DEBOUNCE_MS);
}

function observeReportCharts() {
  if (typeof ResizeObserver === "undefined") return;
  if (!reportResizeObserver) {
    reportResizeObserver = new ResizeObserver((entries) => onReportChartsResized(entries));
  } else {
    reportResizeObserver.disconnect();
  }
  const root = $("report-view");
  if (!root || root.hidden) return;
  for (const el of root.querySelectorAll("[data-chart-measure]")) reportResizeObserver.observe(el);
}

function retriesDefaultColumn(view) {
  const columns = view && view.retries ? retriesByColumn(view.retries) : [];
  if (!columns.length) return null;
  return columns.reduce((best, col) => (col.totals.rate > best.totals.rate ? col : best), columns[0]).column;
}

function syncRetryColumn(view) {
  if (!state.report.retryColumn) return;
  const columns = view && view.retries ? retriesByColumn(view.retries) : [];
  if (!columns.some((col) => col.column === state.report.retryColumn)) state.report.retryColumn = null;
}

function showRetriesCause(id = null) {
  const view = state.report.view;
  if (!view || !view.retries) return;
  const chosen = id || state.report.retryColumn || retriesDefaultColumn(view);
  if (!chosen) return;
  const root = $("report-view");
  for (const series of root.querySelectorAll("[data-series-col]")) {
    series.classList.toggle("selected", series.getAttribute("data-series-col") === chosen);
  }
  if (state.report.causeColumn === chosen) return;
  const current = root.querySelector(".report-retries-cause");
  const html = retriesCauseBarHTML(view.retries, chosen);
  if (current && html) {
    const holder = document.createElement("div");
    holder.innerHTML = html;
    const fresh = holder.firstElementChild;
    if (fresh) current.replaceWith(fresh);
  }
  state.report.causeColumn = chosen;
}

function paintReport({ animate = false, from = null } = {}) {
  const el = $("report-content");
  const view = state.report.view || reportPageModel({ prefs: state.report.prefs, loading: true });
  syncRetryColumn(view);
  const before = animate ? from || captureReportGeometry($("report-view")) : null;
  el.innerHTML = reportHTMLWithSections(view, state.report.clock, state.report.widths);
  state.report.causeColumn = null;
  state.report.retryHover = null;
  if (!view.loading && !view.error && view.retries) showRetriesCause(state.report.retryColumn || null);
  if (before) animateReportGeometry($("report-view"), before);
  observeReportCharts();
}

async function loadReportModel(rep, seq, key, prefs, now, requestRange, force) {
  try {
    const historyKey = reportWindowKey(requestRange);
    let history = rep.histories.get(historyKey);
    if (!history || force) {
      history = await fetchReportHistory(requestRange);
      if (rep !== state.report || seq !== rep.seq) return;
      rep.histories.set(historyKey, history);
    }
    const resolvedRange = needsHistory(prefs) ? rangeFor(prefs, now, localCalendar, history) : requestRange;
    const previousWindow = previousRange(resolvedRange, localCalendar);
    let previousHistory = null;
    if (prefs.compare) {
      const prevKey = reportWindowKey(previousWindow);
      previousHistory = rep.histories.get(prevKey) || null;
      if (!previousHistory || force) {
        previousHistory = await fetchReportHistory(previousWindow);
        if (rep !== state.report || seq !== rep.seq) return;
        rep.histories.set(prevKey, previousHistory);
      }
    }
    const retries = reportHistoryInput(history, previousHistory, resolvedRange, previousWindow, prefs.compare);
    const cycle = reportCycleInput(history, previousHistory, resolvedRange, previousWindow, prefs.compare);
    const flow = flowModel(reportFlowInput(history, previousHistory, resolvedRange, previousWindow, prefs.compare, { retries, cycle }));
    const model = reportPageModel({
      prefs,
      history,
      previousHistory,
      range: resolvedRange,
      previous: previousWindow,
      now,
      loading: false,
      error: "",
      clock: state.report.clock,
      retries,
      cycle,
      flow,
      burnupCards: history.burnupCards || [],
    });
    rep.cache.set(key, model);
    rep.key = key;
    rep.range = resolvedRange;
    rep.loading = false;
    rep.error = "";
    rep.inflightKey = null;
    rep.view = model;
    const animate = rep.pendingAnimate;
    const from = rep.morphFrom;
    rep.pendingAnimate = false;
    rep.morphFrom = null;
    paintReport({ animate, from });
  } catch (err) {
    if (rep !== state.report || seq !== rep.seq) return;
    const failedRange = rep.range || requestRange;
    rep.key = key;
    rep.loading = false;
    rep.inflightKey = null;
    rep.error = err instanceof Error ? err.message : String(err);
    rep.view = reportPageModel({ prefs, range: failedRange, now, loading: false, error: rep.error });
    rep.pendingAnimate = false;
    rep.morphFrom = null;
    paintReport();
  }
}

function ensureReport({ force = false, animate = false, from = null } = {}) {
  const rep = state.report;
  if (!state.project || !state.board) return;
  const prefs = rep.prefs;
  const key = reportModelKey(prefs);
  if (!force) {
    const cached = rep.cache.get(key);
    if (cached) {
      rep.key = key;
      rep.range = cached.range;
      rep.loading = false;
      rep.error = "";
      rep.inflightKey = null;
      rep.view = cached;
      const morph = animate || rep.pendingAnimate;
      const fromGeometry = animate ? from || captureReportGeometry($("report-view")) : rep.morphFrom;
      rep.pendingAnimate = false;
      rep.morphFrom = null;
      paintReport({ animate: morph, from: fromGeometry });
      return;
    }
  }
  if (!force && rep.loading && rep.inflightKey === key) {
    if (animate) {
      rep.pendingAnimate = true;
      rep.morphFrom = from || captureReportGeometry($("report-view"));
    }
    paintReport();
    return;
  }
  const seq = ++rep.seq;
  const retry = force && rep.error && rep.lastRequest && rep.lastRequest.key === key;
  const now = retry ? rep.lastRequest.now : Date.now();
  const requestRange = retry ? rep.lastRequest.requestRange : reportRequestRange(prefs, now);
  rep.lastRequest = { key, now, requestRange };
  if (animate) {
    rep.pendingAnimate = true;
    rep.morphFrom = from || captureReportGeometry($("report-view"));
  }
  rep.key = key;
  rep.range = requestRange;
  rep.loading = true;
  rep.error = "";
  rep.inflightKey = key;
  rep.view = reportPageModel({ prefs, range: requestRange, now, loading: true });
  paintReport();
  void loadReportModel(rep, seq, key, prefs, now, requestRange, force);
}

function renderReportTab(opts = {}) {
  ensureReport(opts);
}

function openReportTab() {
  if (!isReportMode()) {
    state.view = enterReport(state.view, boardScrollPosition());
    if (state.project) saveView(localStorage, state.project, state.view);
    applyViewMode();
  }
  renderReportTab();
}

function closeReport() {
  if (!isReportMode()) return;
  state.view = leaveReport(state.view);
  if (state.project) saveView(localStorage, state.project, state.view);
  hideReportTooltip();
  stopReportResize();
  applyViewMode({ restoreBoardScroll: true });
}

function setReportPrefs(next, opts = {}) {
  if (!state.project) return;
  state.report.prefs = saveReportPrefs(localStorage, state.project, next);
  if (isReportMode()) renderReportTab({ animate: true, ...opts });
}

// Report chart hover/focus: main only locates the index and positions the charts.js tooltip.
function reportColourMap(columns) {
  const groups = new Map();
  for (const col of columns || []) {
    const key = col.action ?? "other";
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(col);
  }
  const map = new Map();
  for (const group of groups.values()) {
    group.forEach((col, i) => map.set(col.id, seriesColour(col.action, i, group.length)));
  }
  return map;
}

function reportTooltipAt(plot, clientX, clientY) {
  const model = state.report.view;
  const chartEl = plot.closest ? plot.closest(".report-chart") : null;
  const chart = chartEl?.dataset?.chart;
  if (!model || !chart) {
    hideReportTooltip();
    return;
  }
  const rect = plot.getBoundingClientRect ? plot.getBoundingClientRect() : null;
  if (!rect || !rect.width) {
    hideReportTooltip();
    return;
  }
  const viewX = ((clientX - rect.left) / rect.width) * 640;
  const localX = Math.max(0, Math.min(500, viewX - 44));
  const el = $("report-view");
  const box = el.getBoundingClientRect ? el.getBoundingClientRect() : { left: 0, top: 0 };
  let title = "";
  let rows = [];
  const height = 168;
  if (chart === "cfd") {
    const cfd = model.cfd;
    const days = cfd?.days || [];
    if (!days.length) {
      hideReportTooltip();
      return;
    }
    const index = Math.max(0, Math.min(days.length - 1, Math.round((localX / 500) * (days.length - 1))));
    title = days[index];
    const colours = reportColourMap(cfd.columns);
    rows = (cfd.columns || []).map((col) => ({
      name: col.label,
      value: String((col.values || [])[index] ?? 0),
      colour: colours.get(col.id),
    }));
  } else {
    const series = model.throughput;
    const buckets = series?.buckets || [];
    if (!buckets.length) {
      hideReportTooltip();
      return;
    }
    const index = Math.max(0, Math.min(buckets.length - 1, Math.round((localX / 500) * (buckets.length - 1))));
    title = buckets[index].label;
    rows = [
      { name: "Cards closed", value: String(buckets[index].count ?? 0), colour: "var(--moss)" },
    ];
  }
  let anchor = el.querySelector(".report-tooltip-anchor");
  if (!anchor) {
    anchor = document.createElement("div");
    anchor.className = "report-tooltip-anchor";
    el.appendChild(anchor);
  }
  anchor.innerHTML = tooltipHTML({
    x: clientX - box.left + (el.scrollLeft || 0) + 12,
    y: clientY - box.top + (el.scrollTop || 0) + 12,
    title,
    rows,
  });
  let layer = plot.querySelector(".report-crosshair-layer");
  if (!layer && plot.appendChild) {
    layer = document.createElementNS("http://www.w3.org/2000/svg", "g");
    layer.setAttribute("class", "report-crosshair-layer");
    layer.setAttribute("transform", "translate(44 16)");
    plot.appendChild(layer);
  }
  if (layer) layer.innerHTML = crosshairHTML(localX, { height });
}

function hideReportTooltip() {
  const el = $("report-view");
  if (!el) return;
  const anchor = el.querySelector(".report-tooltip-anchor");
  if (anchor) anchor.remove();
  for (const layer of el.querySelectorAll(".report-crosshair-layer")) layer.remove();
}

function focusReportColumn(id) {
  if (!id) return;
  const el = $("report-view");
  const anchor = flowAnchor(id);
  for (const old of el.querySelectorAll("[data-report-col].focus")) old.classList.remove("focus");
  for (const target of el.querySelectorAll("[data-report-col]")) {
    if (target.getAttribute("data-flow-anchor") !== anchor && target.getAttribute("data-report-col") !== id) continue;
    target.classList.add("focus");
    target.scrollIntoView({ block: "nearest" });
  }
}

$("report-view").addEventListener("click", (e) => {
  const back = e.target.closest("[data-action='back-to-board']");
  if (back) {
    closeReport();
    return;
  }
  const retry = e.target.closest("[data-action='report-retry']");
  if (retry) {
    ensureReport({ force: true });
    return;
  }
  const option = e.target.closest(".chart-range-option[data-range]");
  if (option) {
    const range = option.dataset.range;
    if (state.report.prefs.range === range) return;
    setReportPrefs({ ...state.report.prefs, range });
    return;
  }
  const compare = e.target.closest(".chart-range-compare");
  if (compare) {
    setReportPrefs({ ...state.report.prefs, compare: !state.report.prefs.compare });
    return;
  }
  const clockButton = e.target.closest("[data-clock]");
  if (clockButton) {
    const clock = clockButton.dataset.clock === "delivery" ? "delivery" : "lead";
    if (state.report.clock === clock) return;
    state.report.clock = clock;
    hideReportTooltip();
    paintReport();
    return;
  }
  const burnupViewButton = e.target.closest("button[data-burnup-view]");
  if (burnupViewButton) {
    const next = normalizeView(burnupViewButton.dataset.burnupView);
    if (state.burnupView !== next) {
      state.burnupView = next;
      paintBurnupParts();
    }
    return;
  }
  const flowNode = e.target.closest("[data-flow-col]");
  if (flowNode) {
    focusReportColumn(flowNode.getAttribute("data-flow-col") || "");
    return;
  }
  const retrySeries = e.target.closest("[data-series-col]");
  if (retrySeries) {
    const id = retrySeries.getAttribute("data-series-col") || "";
    if (id) {
      state.report.retryColumn = id;
      state.report.retryHover = null;
      showRetriesCause(id);
    }
    return;
  }
  const point = e.target.closest("[data-card]");
  if (point) {
    const id = point.getAttribute("data-card") || point.getAttribute("data-card-id") || "";
    if (id) openCard(id);
  }
});

function onReportCustomInput(e) {
  const input = e.target.closest ? e.target.closest("[data-report-custom]") : null;
  if (!input) return;
  const which = input.dataset.reportCustom;
  const current = state.report.prefs;
  const range = state.report.view?.range || rangeFor(current, Date.now(), localCalendar);
  const base = current.custom || {
    from: localCalendar.dayKey(range.from),
    to: localCalendar.dayKey(localCalendar.addDays(range.to, -1)),
  };
  setReportPrefs({ ...current, range: "custom", custom: { ...base, [which]: input.value } });
}

$("report-view").addEventListener("keydown", (e) => {
  if (e.key !== "Enter") return;
  const flowNode = e.target.closest ? e.target.closest("[data-flow-col]") : null;
  if (!flowNode) return;
  e.preventDefault();
  focusReportColumn(flowNode.getAttribute("data-flow-col") || "");
});

function onBurnupInput(e) {
  const input = e.target.closest ? e.target.closest("[data-burnup-ids], [data-burnup-from], [data-burnup-to], [data-burnup-title]") : null;
  if (!input) return;
  const attr = ["data-burnup-ids", "data-burnup-from", "data-burnup-to", "data-burnup-title"].find((name) => input.hasAttribute(name));
  if (!attr) return;
  const key = attr.slice("data-burnup-".length);
  state.burnup = saveSelection(state.project, { ...state.burnup, [key]: input.value }, localStorage);
  paintBurnupParts();
}

$("report-view").addEventListener("input", onReportCustomInput);
$("report-view").addEventListener("change", onReportCustomInput);
$("report-view").addEventListener("input", onBurnupInput);
$("report-view").addEventListener("change", onBurnupInput);
function onReportRetryPointer(e) {
  const series = e.target && e.target.closest ? e.target.closest("[data-series-col]") : null;
  if (series) {
    const id = series.getAttribute("data-series-col") || "";
    if (id) {
      state.report.retryHover = id;
      showRetriesCause(id);
    }
    return;
  }
  if (state.report.retryHover) {
    state.report.retryHover = null;
    showRetriesCause(state.report.retryColumn || null);
  }
}

function leaveReportPointer() {
  hideReportTooltip();
  if (state.report.retryHover) {
    state.report.retryHover = null;
    showRetriesCause(state.report.retryColumn || null);
  }
}

$("report-view").addEventListener("pointermove", (e) => {
  const plot = e.target.closest ? e.target.closest(".chart-plot") : null;
  if (plot) reportTooltipAt(plot, e.clientX, e.clientY);
  else hideReportTooltip();
  onReportRetryPointer(e);
});
$("report-view").addEventListener("pointerleave", leaveReportPointer);
$("report-view").addEventListener("mouseleave", leaveReportPointer);
$("report-view").addEventListener("focusin", (e) => {
  const plot = e.target.closest ? e.target.closest(".chart-plot") : null;
  if (!plot) return;
  const rect = plot.getBoundingClientRect ? plot.getBoundingClientRect() : null;
  if (rect && rect.width) reportTooltipAt(plot, rect.right - 52, rect.top + 32);
});
$("report-view").addEventListener("focusout", hideReportTooltip);

async function openFilesTab() {
  closeReport();
  state.panel.open = true;
  if (!state.panel.tabIds.includes("files")) {
    state.panel.tabIds.push("files");
  }
  syncPanelChrome();
  activateTab("files");
  if (!state.treeState.children[""]) await loadInitialTree();
  if (state.changesState.active) loadDiffs();
}

// openDirTab shows the Files tree, clears a hidden filter or Changes view, loads and expands
// every ancestor down to dirPath, and reveals its row. A failed ancestor fetch records the
// tree error, clears loading and stops without throwing.
async function openDirTab(dirPath) {
  state.treeState = { ...state.treeState, filter: "" };
  state.changesState = { ...state.changesState, active: false };
  const filter = $("files-tab").querySelector(".files-filter-input");
  if (filter) filter.value = "";
  await openFilesTab();
  for (const dir of dirAncestors(dirPath)) {
    if (!state.treeState.children[dir]) {
      state.treeState = setLoading(state.treeState, dir, true);
      renderFilesTab();
      try {
        const res = await apiTree(state.project, state.board, dir);
        state.treeState = setChildren(state.treeState, dir, res?.entries || []);
      } catch (err) {
        state.treeState = { ...state.treeState, error: err.message };
        state.treeState = setLoading(state.treeState, dir, false);
        renderFilesTab();
        return;
      }
    }
    state.treeState = expandDir(state.treeState, dir);
  }
  renderFilesTab();
  if (!dirPath) return;
  for (const row of $("files-tab").querySelectorAll(".tree-node")) {
    if (row.dataset.path === dirPath) {
      row.scrollIntoView({ block: "nearest" });
      break;
    }
  }
}

async function openFileTab(filePath) {
  closeReport();
  if (!filePath) return;
  state.panel.open = true;
  if (!state.fileTabs.has(filePath)) {
    const s = defaultTabState(filePath);
    state.fileTabs.set(filePath, s);
    try {
      const f = await apiFile(state.project, state.board, filePath);
      state.fileTabs.set(filePath, tabReduce(s, { type: "open", file: f }));
    } catch (err) {
      state.fileTabs.set(filePath, { ...s, error: err.message });
    }
  }
  if (!state.panel.tabIds.includes(filePath)) {
    state.panel.tabIds.push(filePath);
  }
  syncPanelChrome();
  activateTab(filePath);
}

function destroyFileEditor(filePath) {
  const ed = state.activeEditors.get(filePath);
  if (ed) {
    ed.destroy();
    state.activeEditors.delete(filePath);
  }
}

async function closeFileTab(filePath, force = false) {
  const tab = state.fileTabs.get(filePath);
  if (!tab) return;
  if (!force && tab.dirty) {
    const ok = await confirmInApp(confirmSpec("discard"));
    if (!ok) return;
  }
  destroyFileEditor(filePath);
  const list = tabModels();
  state.fileTabs.delete(filePath);
  const r = closeTabModel(list, filePath, state.activeTab, state.mru);
  state.panel.tabIds = tabsToIds(r.tabs);
  if (filePath === state.activeTab) {
    activateTab(r.active ?? "chat");
  } else {
    state.panel.active = state.activeTab;
    renderStrip();
    persistPanel();
  }
}

async function saveActiveFile() {
  const p = state.activeTab;
  if (!isFileTab(p)) return;
  const tab = state.fileTabs.get(p);
  if (!tab || !tab.dirty) return;

  const ed = state.activeEditors.get(p);
  const content = ed ? ed.getValue() : (tab.editText ?? tab.file?.content ?? "");

  try {
    const res = await apiWriteFile(state.project, state.board, p, content, tab.baseVersion);
    state.fileTabs.set(p, tabReduce(tab, { type: "saved", version: res.version }));
    renderFileTab(p);
    renderStrip();
    showMessage("Saved.");
  } catch (err) {
    if (err.status === 409 || err.message?.includes("stale_file") || err.message?.includes("stale")) {
      state.fileTabs.set(p, tabReduce(tab, { type: "stale" }));
      renderFileTab(p);
      renderStrip();
      showMessage("File changed on disk.", true);
    } else {
      showMessage(err.message, true);
    }
  }
}

function renderFilesTab() {
  const el = $("files-tab");
  if (!el.querySelector(".files-body")) el.innerHTML = filesShellHTML();
  const view = state.changesState.active ? "changes" : "tree";
  for (const b of el.querySelectorAll(".files-toggle-btn")) b.classList.toggle("active", b.dataset.view === view);
  el.querySelector(".files-filter-bar").hidden = view !== "tree";
  el.querySelector(".files-body").innerHTML = filesBodyHTML({
    view,
    tree: state.treeState,
    changes: state.changesState,
    query: state.treeState.filter || "",
  });
}

// revealHeading scrolls the rendered file-tab heading with the given id into view after the
// active tab body has settled, so both fresh opens and already-open tabs find it.
function revealHeading(anchor) {
  if (!anchor) return;
  queueMicrotask(() => {
    const view = $("file-tab").querySelector(".filetab-markdown-view");
    if (!view) return;
    for (const el of view.querySelectorAll("[id]")) {
      if (el.id === anchor) {
        el.scrollIntoView({ block: "start" });
        return;
      }
    }
  });
}

async function renderFileTab(filePath) {
  const el = $("file-tab");
  if (!el) return;
  destroyFileEditor(filePath);
  const tab = state.fileTabs.get(filePath);
  if (!tab) {
    el.innerHTML = `<div class="filetab-empty">No file loaded</div>`;
    return;
  }
  el.innerHTML = fileTabHTML(tab, state.project, state.board);
  renderDiagrams(el);

  const mode = modeFor(tab.file || {}, { userMode: tab.userMode, dirty: tab.dirty });
  const kind = editorKind(mode, tab.file?.path || filePath);
  if (!kind) return;
  const selector = kind === "edit" ? ".filetab-editor-container" : ".filetab-code-view";
  const container = el.querySelector(selector);
  if (!container) return;
  const ed = await editorManager.open(
    container,
    kind === "edit"
      ? {
          file: tab.file,
          onUpdate: (newVal) => {
            state.fileTabs.set(filePath, tabReduce(tab, { type: "edited", text: newVal }));
            renderStrip();
          },
        }
      : {
          file: tab.file,
          readOnly: true,
        }
  );
  if (!container.isConnected || state.activeTab !== filePath || !state.fileTabs.has(filePath)) {
    ed.destroy();
    return;
  }
  state.activeEditors.set(filePath, ed);
}

async function openQuickopen() {
  state.quickopenOpen = true;
  state.quickopenActive = 0;
  $("quickopen-modal").hidden = false;
  const input = $("quickopen-input");
  input.value = "";
  input.focus();

  if (!state.quickopenPaths.length && state.project) {
    try {
      state.quickopenPaths = await walk((dir) => apiTree(state.project, state.board, dir).then((r) => r.entries || []));
    } catch {}
  }
  renderQuickopen();
}

function closeQuickopen() {
  state.quickopenOpen = false;
  state.quickopenHits = [];
  $("quickopen-modal").hidden = true;
}

function renderQuickopen() {
  const query = $("quickopen-input").value;
  const hits = matchAndSort(state.quickopenPaths, query);
  state.quickopenHits = hits;
  if (state.quickopenActive >= hits.length) state.quickopenActive = Math.max(0, hits.length - 1);
  $("quickopen-list").innerHTML = quickopenHTML(hits, state.quickopenActive);
}

function moveQuickopenActive(dir) {
  const hits = state.quickopenHits || [];
  if (!hits.length) return;
  state.quickopenActive = (state.quickopenActive + dir + hits.length) % hits.length;
  $("quickopen-list").innerHTML = quickopenHTML(hits, state.quickopenActive);
}

async function chooseQuickopenHit(filePath) {
  if (!filePath) return;
  closeQuickopen();
  await openFileTab(filePath);
}

$("quickopen-input").addEventListener("input", () => {
  state.quickopenActive = 0;
  renderQuickopen();
});

$("quickopen-list").addEventListener("click", async (e) => {
  const row = e.target.closest(".quickopen-row");
  if (!row) return;
  const p = row.dataset.path;
  await chooseQuickopenHit(p);
});

$("files-tab").addEventListener("click", async (e) => {
  const node = e.target.closest(".tree-node");
  if (node) {
    const p = node.dataset.path;
    const kind = node.dataset.kind;
    if (kind === "dir") {
      if (state.treeState.expanded[p] || state.treeState.children[p]) {
        state.treeState = toggleExpand(state.treeState, p);
        renderFilesTab();
      } else {
        state.treeState = setLoading(state.treeState, p, true);
        renderFilesTab();
        try {
          const res = await apiTree(state.project, state.board, p);
          state.treeState = setChildren(state.treeState, p, res?.entries || []);
          state.treeState = toggleExpand(state.treeState, p);
        } catch (err) {
          state.treeState = { ...state.treeState, error: err.message };
        } finally {
          state.treeState = setLoading(state.treeState, p, false);
          renderFilesTab();
        }
      }
      return;
    }
    await openFileTab(p);
    return;
  }

  const btn = e.target.closest(".files-toggle-btn");
  if (btn) {
    state.changesState.active = btn.dataset.view === "changes";
    renderFilesTab();
    if (state.changesState.active) loadDiffs();
    return;
  }

  const qoBtn = e.target.closest(".files-quickopen-btn");
  if (qoBtn) {
    await openQuickopen();
    return;
  }

  const changePath = e.target.closest(".change-path");
  if (changePath) {
    await openFileTab(changePath.dataset.path);
    return;
  }
});

$("files-tab").addEventListener("input", (e) => {
  const filter = e.target.closest(".files-filter-input");
  if (filter) {
    state.treeState = { ...state.treeState, filter: filter.value };
    renderFilesTab();
  }
});

$("file-tab").addEventListener("click", async (e) => {
  const p = state.activeTab;
  if (!isFileTab(p)) return;
  const tab = state.fileTabs.get(p);
  if (!tab) return;

  const modeBtn = e.target.closest(".filetab-mode-btn");
  if (modeBtn) {
    const m = modeBtn.dataset.mode;
    state.fileTabs.set(p, tabReduce(tab, { type: "set-mode", mode: m }));
    renderFileTab(p);
    return;
  }

  const reloadBtn = e.target.closest(".filetab-reload-btn");
  if (reloadBtn) {
    try {
      const disk = await apiFile(state.project, state.board, p);
      state.fileTabs.set(p, tabReduce(tab, { type: "reload", file: disk }));
      renderFileTab(p);
      renderStrip();
    } catch (err) {
      showMessage(err.message, true);
    }
    return;
  }

  const compareBtn = e.target.closest(".filetab-compare-btn");
  if (compareBtn) {
    try {
      const res = await apiDiff(state.project, state.board, p);
      state.fileTabs.set(p, tabReduce(tab, { type: "compare", diff: res?.diff || "" }));
      renderFileTab(p);
    } catch (err) {
      showMessage(err.message, true);
    }
    return;
  }
});

function togglePanel() {
  state.panel.open = !state.panel.open;
  syncPanelChrome();
  if (state.panel.open) {
    state.activeTab ??= "chat";
    state.mru = touchMru(state.mru, state.activeTab);
    renderActiveTab();
    const t = activeState();
    if (t && !t.card) refreshCard();
  } else {
    closeCardProgress();
    stopLog(activeState());
  }
  persistPanel();
}

// openFamilyLink follows a chip to a relative, switching boards first when it lives elsewhere.
// A later board selection supersedes the awaited switch, so check the epoch before opening.
async function openFamilyLink(id, board) {
  const target = familyTarget(state.board, { id, board });
  if (!target) return;
  if (!target.switch) {
    await openCard(target.id);
    return;
  }
  if (!(await mayLeave())) return;
  const epoch = state.boardEpoch;
  await selectBoard({ project: state.project, board: target.board });
  if (state.boardEpoch !== epoch + 1 || state.board !== target.board) return;
  await openCard(target.id);
}

async function openCard(id, sub) {
  if (!id) return;
  closeReport();
  if (sub) state.tab = sub;
  state.panel.open = true;
  state.panel.tabIds = tabsToIds(tabModels());
  let t = state.tabs.get(id);
  const isNew = !t;
  if (!t) {
    t = newTabState(id);
    t.title = state.index.get(id)?.title || "";
    state.tabs.set(id, t);
    const r = openTab(tabModels(), tabModel(id, "card", t.title));
    state.panel.tabIds = tabsToIds(r.tabs);
  }
  syncPanelChrome();
  const refreshing = activateTab(id);
  if (isNew || !t.card) await (refreshing || refreshCard());
  persistPanel();
}

async function closeCardTab(id, force = false) {
  const t = state.tabs.get(id);
  if (!t) return;
  if (!force && !(await mayLeave(t))) return;
  rememberEdit(t);
  stopLog(t);
  const list = tabModels();
  state.tabs.delete(id);
  const r = closeTabModel(list, id, state.activeTab, state.mru);
  state.panel.tabIds = tabsToIds(r.tabs);
  if (id === state.activeTab) {
    activateTab(r.active);
  } else {
    state.panel.active = state.activeTab;
    renderStrip();
    persistPanel();
  }
}

function reorderTab(id, to) {
  const list = tabModels();
  const from = list.findIndex((t) => t.id === id);
  if (from < 0) return;
  state.panel.tabIds = tabsToIds(reorderTabs(list, from, to));
  renderStrip();
  persistPanel();
}

$("tabstrip").addEventListener("click", async (e) => {
  const close = e.target.closest("[data-close]");
  if (close) {
    const id = close.dataset.close;
    if (id === "files") {
      const list = tabModels();
      const r = closeTabModel(list, id, state.activeTab, state.mru);
      state.panel.tabIds = tabsToIds(r.tabs);
      if (id === state.activeTab) activateTab(r.active);
      else { renderStrip(); persistPanel(); }
      return;
    }
    if (state.fileTabs.has(id)) {
      await closeFileTab(id);
      return;
    }
    await closeCardTab(id);
    return;
  }
  const item = e.target.closest(".tab-item");
  if (!item) return;
  const id = item.dataset.id;
  const kind = tabKind(tabModels(), id);
  if (kind === "chat") focusChat();
  else if (kind === "closed") await openClosedTab();
  else if (kind === "files") await openFilesTab();
  else if (kind === "file") await openFileTab(id);
  else if (kind === "card") await openCard(id);
});

$("tabstrip").addEventListener("auxclick", async (e) => {
  if (e.button !== 1) return;
  const item = e.target.closest(".tab-item");
  if (!item) return;
  e.preventDefault();
  await closeCardTab(item.dataset.id);
});

let dragTabId = null;
$("tabstrip").addEventListener("dragstart", (e) => {
  const item = e.target.closest(".tab-item");
  if (!item) return;
  dragTabId = item.dataset.id;
  e.dataTransfer?.setData("text/plain", dragTabId);
});
$("tabstrip").addEventListener("dragover", (e) => {
  if (dragTabId) e.preventDefault();
});
$("tabstrip").addEventListener("drop", (e) => {
  if (!dragTabId) return;
  e.preventDefault();
  const item = e.target.closest(".tab-item");
  const to = item ? tabModels().findIndex((t) => t.id === item.dataset.id) : state.panel.tabIds.length - 1;
  reorderTab(dragTabId, to);
  dragTabId = null;
});
$("tabstrip").addEventListener("dragend", () => { dragTabId = null; });

$("panel-toggle").addEventListener("click", togglePanel);
$("wordmark").addEventListener("click", () => {
  if (isOverviewMode()) leaveOverview();
  else openOverview();
});

async function drillToBoard(target) {
  if (!isOverviewMode() || !target?.project || !target?.board) return;
  if (!(await mayLeave())) return;
  if (!isOverviewMode()) return;
  history.pushState({ board: true }, "", location.pathname + location.search);
  const epoch = state.boardEpoch;
  try {
    await selectBoard({ project: target.project, board: target.board });
  } catch (err) {
    showNotice($("notice"), err?.message ?? String(err));
    return;
  }
  if (state.boardEpoch !== epoch + 1) return;
}

async function drillToCard(target) {
  if (!target?.project || !target?.board || !target?.id) return;
  const fromOverview = isOverviewMode();
  if (!fromOverview && sameBoardRoute(target, { project: state.project, board: state.board })) {
    await openCard(target.id);
    return;
  }
  if (!(await mayLeave())) return;
  if (fromOverview && !isOverviewMode()) return;
  if (fromOverview) history.pushState({ board: true }, "", location.pathname + location.search);
  const epoch = state.boardEpoch;
  try {
    await selectBoard({ project: target.project, board: target.board });
  } catch (err) {
    showNotice($("notice"), err?.message ?? String(err));
    return;
  }
  if (state.boardEpoch !== epoch + 1 || state.project !== target.project || state.board !== target.board) return;
  await openCard(target.id);
}

// Persistent progress rows peek; popover rows sit outside .ov-progress and never match.
const overviewPeekLink = (target) => target?.closest?.(".ov-attention-link, .ov-progress .ov-progress-card") || null;
const overviewProgressRow = (target) => target?.closest?.(".ov-progress .ov-progress-card") || null;
const overviewViewEl = $("overview-view");
const overviewColumnPopEl = $("overview-col-pop");
const overviewColumnBtn = (target) => target?.closest?.("button.ov-strip-col") || null;
const overviewRowCard = (row) => overviewCardIndex(state.overview.snapshot).get(row.dataset.id);
overviewViewEl.addEventListener("pointerenter", (e) => {
  const cell = overviewColumnBtn(e.target);
  if (cell) openOverviewColumn(cell);
  const row = overviewProgressRow(e.target);
  if (row && e.target === row) {
    const card = overviewRowCard(row);
    if (card?.verb === "running") openOverviewProgressHover(row.dataset.id, card, row, "hover");
    else showOverviewPeek(row);
    return;
  }
  const link = overviewPeekLink(e.target);
  if (link && e.target === link) showOverviewPeek(link);
}, true);
overviewViewEl.addEventListener("pointerleave", (e) => {
  const row = overviewProgressRow(e.target);
  if (row && e.target === row) {
    const card = overviewRowCard(row);
    if (card?.verb === "running") leaveOverviewProgressHover(row.dataset.id, "hover");
    else hideOverviewPeek();
  } else {
    const link = overviewPeekLink(e.target);
    if (link && e.target === link) hideOverviewPeek();
  }
  if (state.overview.column && !keepOverviewColumnOpen(e.relatedTarget)) closeOverviewColumn();
}, true);
overviewViewEl.addEventListener("focusin", (e) => {
  const cell = overviewColumnBtn(e.target);
  if (cell && !suppressOverviewColumnFocus) openOverviewColumn(cell);
  const row = overviewProgressRow(e.target);
  if (row) {
    const card = overviewRowCard(row);
    if (card?.verb === "running") openOverviewProgressHover(row.dataset.id, card, row, "focus");
    else showOverviewPeek(row);
    return;
  }
  const link = overviewPeekLink(e.target);
  if (link) showOverviewPeek(link);
});
overviewViewEl.addEventListener("focusout", (e) => {
  const row = overviewProgressRow(e.target);
  if (row) {
    const card = overviewRowCard(row);
    if (card?.verb === "running") {
      if (!(e.relatedTarget && row.contains(e.relatedTarget))) leaveOverviewProgressHover(row.dataset.id, "focus");
    } else if (!(e.relatedTarget && row.contains(e.relatedTarget))) {
      hideOverviewPeek();
    }
  } else {
    const link = overviewPeekLink(e.target);
    if (link && !(e.relatedTarget && link.contains(e.relatedTarget))) hideOverviewPeek();
  }
  if (state.overview.column && !keepOverviewColumnOpen(e.relatedTarget)) closeOverviewColumn();
});
overviewColumnPopEl.addEventListener("pointerenter", () => {
  if (state.overview.column) hideOverviewPeek();
});
overviewColumnPopEl.addEventListener("pointerleave", (e) => {
  if (state.overview.column && !keepOverviewColumnOpen(e.relatedTarget)) closeOverviewColumn();
});
overviewColumnPopEl.addEventListener("focusin", () => {
  if (state.overview.column) hideOverviewPeek();
});
overviewColumnPopEl.addEventListener("focusout", (e) => {
  if (state.overview.column && !keepOverviewColumnOpen(e.relatedTarget)) closeOverviewColumn();
});

async function onOverviewClick(e) {
  dismissOverviewSeatHover();
  const cell = overviewColumnBtn(e.target);
  if (cell) {
    e.preventDefault();
    e.stopPropagation();
    openOverviewColumn(cell);
    return;
  }
  const boardLink = e.target.closest(".ov-board-link");
  if (boardLink) {
    e.preventDefault();
    e.stopPropagation();
    closeOverviewColumn();
    await drillToBoard({ project: boardLink.dataset.project || "", board: boardLink.dataset.board || "" });
    return;
  }
  const cardLink = e.target.closest(".ov-attention-link, .ov-progress-card");
  if (cardLink) {
    e.preventDefault();
    e.stopPropagation();
    closeOverviewColumn();
    await drillToCard({
      project: cardLink.dataset.project || "",
      board: cardLink.dataset.board || "",
      id: cardLink.dataset.id || "",
    });
    return;
  }
}
overviewViewEl.addEventListener("click", onOverviewClick);
overviewColumnPopEl.addEventListener("click", onOverviewClick);

$("panel-resize").addEventListener("pointerdown", (e) => {
  const move = (ev) => {
    state.panel.width = clampWidth(window.innerWidth - ev.clientX, window.innerWidth);
    applyPanelWidth();
    scheduleNavigator(true);
  };
  const up = () => {
    window.removeEventListener("pointermove", move);
    window.removeEventListener("pointerup", up);
    persistPanel();
  };
  window.addEventListener("pointermove", move);
  window.addEventListener("pointerup", up);
  e.preventDefault();
});

// ---------- card tab ----------

// mayLeave asks before a navigation that would drop unsaved editor text.
async function mayLeave(t = activeState()) {
  if (!t) return true;
  return await guard({ editing: t.editing, text: t.editText ?? "", saved: t.card?.file });
}

async function refreshCard() {
  const id = state.activeTab;
  const t = activeState();
  if (!id || !t) return;
  try {
    const card = await api("GET", `/cards/${id}`);
    if (id !== state.activeTab || activeState() !== t) return;
    const runs = await api("GET", `/cards/${id}/runs`);
    if (id !== state.activeTab || activeState() !== t) return;
    const runChanged = t.card?.last_run?.id !== card.last_run?.id;
    t.card = card;
    t.title = card.title;
    state.tab = cardTab(card, state.tab);
    const prevRunId = t.runId;
    t.runs = runs.runs || [];
    renderRuns();
    renderCard();
    renderStrip();
    const selectionChanged = prevRunId !== t.runId;
    if (state.tab === "log" || timedRun(card)) {
      if (runChanged || selectionChanged || t.logRunId !== t.runId) startLog();
      else if (!t.logWS && runState(selectedRun()) === "live") startLog();
    } else {
      stopLog(t);
    }
  } catch (e) {
    if (id === state.activeTab) showMessage(e.message, true);
  }
}

function renderCard() {
  const t = activeState();
  const c = t?.card;
  if (!c) {
    $("d-title").innerHTML = "";
    $("d-meta").innerHTML = "";
    $("d-family").innerHTML = "";
    $("d-deps").innerHTML = "";
    $("d-now").innerHTML = "";
    $("d-evidence").innerHTML = "";
    $("d-actions").innerHTML = "";
    $("card-tabs").innerHTML = "";
    $("card-views").innerHTML = "";
    $("d-raw").textContent = "";
    $("d-edit").value = t?.editText ?? "";
    $("run-picker").innerHTML = "";
    $("run-head").innerHTML = "";
    syncCardProgress();
    return;
  }
  $("d-title").innerHTML = drawerTitle(c);
  $("d-meta").innerHTML = drawerMeta(c);
  $("d-family").innerHTML = familyBlockHTML(c, state.board);
  const index = depIndex(state.data || {});
  $("d-deps").innerHTML = waitingHTML(c, index) + dependsHTML(c, index) + blocksHTML(c, index);
  $("d-now").innerHTML = nowStrip(c, Date.now());
  $("d-evidence").innerHTML = evidenceHTML(c);
  const active = cardTab(c, state.tab);
  $("card-tabs").innerHTML = cardTabsHTML(c, active);
  $("card-views").innerHTML = cardViewsHTML(c);
  paintLogTail();

  const edit = editView(t, c);
  if ($("d-edit").value !== edit.value) $("d-edit").value = edit.value;
  t.editedRevision = edit.revision;
  const run = c.last_run;
  $("d-raw").textContent = JSON.stringify({ position: c.position, facts: c.facts, last_run: run, notes: c.notes }, null, 2);
  renderActions();
  switchTab(active);
}

function renderActions() {
  const t = activeState();
  $("d-actions").innerHTML = t?.card ? actionsHTML(t.card) : "";
  syncCardProgress();
}

function confirmInApp(spec) {
  const dlg = $("dlg-confirm");
  $("confirm-form").innerHTML = confirmHTML(spec);
  dlg.returnValue = "";
  return new Promise((resolve) => {
    dlg.onclose = () => resolve(dlg.returnValue === "ok");
    dlg.showModal();
  });
}
setAsk(() => confirmInApp(confirmSpec("discard")));

async function runAction(act, id, card) {
  if (!id) return;
  const isActive = id === state.activeTab;
  const titleCard = card || { title: state.index.get(id)?.title || short(id) };
  try {
    switch (act) {
      case "submit":
        await api("POST", `/cards/${id}/submit`);
        if (isActive) showMessage("Submitted.");
        break;
      case "delete":
        if (!(await confirmInApp(confirmSpec("delete", titleCard)))) return;
        await api("DELETE", `/cards/${id}`);
        if (state.tabs.has(id)) await closeCardTab(id, true);
        if (isActive) showMessage("Deleted.");
        return;
      case "pass": case "fail":
        if (isActive) answer(act);
        return;
      case "restart":
        if (!(await confirmInApp(confirmSpec("restart", titleCard)))) return;
        await api("POST", `/cards/${id}/restart`);
        if (isActive) showMessage("Restarted.");
        break;
      case "top": case "up": case "down":
        await api("POST", `/cards/${id}/reorder`, { to: act });
        break;
      case "refresh":
        break;
    }
    if (isActive) await refreshCard();
  } catch (err) {
    if (isActive) showMessage(err.message, true);
    else showNotice($("notice"), err.message);
  }
}

async function onActionClick(e) {
  const btn = e.target.closest("button");
  const act = btn?.dataset.act;
  if (!act) return;
  if (act === "progress") {
    toggleCardProgress(btn);
    return;
  }
  await runAction(act, state.activeTab, activeState()?.card);
}
$("d-actions").addEventListener("click", onActionClick);
$("d-now").addEventListener("click", onActionClick);

$("panel-body").addEventListener("click", async (e) => {
  const stop = e.target.closest("[data-stop-session]");
  if (stop) {
    e.preventDefault();
    try {
      await sessionAbort(state.project, state.board);
    } catch (err) {
      showChatError(err.message);
    }
    return;
  }
  const thought = e.target.closest("[data-thought-toggle]");
  if (thought) {
    const body = thought.parentElement?.querySelector(".thought-body");
    if (body) {
      const open = body.classList.toggle("clamped") === false;
      thought.textContent = open ? "Show less" : "Show more";
      thought.setAttribute("aria-expanded", String(open));
      const key = thought.getAttribute("data-fold-key");
      const folds = thought.closest("#chat-transcript") ? state.chat.folds : activeState()?.folds;
      if (key && folds instanceof Map) folds.set(key, open);
    }
    return;
  }
  const outCopy = e.target.closest("[data-copy-output]");
  if (outCopy) {
    try {
      const raw = outCopy.closest(".tool-result")?.querySelector(".tool-output")?.textContent ?? "";
      await navigator.clipboard.writeText(raw);
      showNotice($("notice"), "Copied.");
    } catch (err) {
      showNotice($("notice"), err.message);
    }
    return;
  }
  const answerCopy = e.target.closest("[data-copy-answer]");
  if (answerCopy) {
    try {
      await navigator.clipboard.writeText(answerCopy.dataset.copyAnswer || "");
      showNotice($("notice"), "Copied.");
    } catch (err) {
      showNotice($("notice"), err.message);
    }
    return;
  }
  const copy = e.target.closest("[data-copy]");
  if (!copy) return;
  try {
    await navigator.clipboard.writeText(copy.dataset.copy || "");
    showMessage("Copied.");
  } catch (err) {
    showMessage(err.message, true);
  }
});

function answer(outcome) {
  const t = activeState();
  if (!t?.card) return;
  const id = state.activeTab;
  const dlg = $("dlg-answer");
  $("ans-title").textContent = `${outcome === "pass" ? "Pass" : "Fail"} ${t.card.awaiting} · ${t.card.title}`;
  $("ans-note").value = "";
  $("ans-facts").value = "";
  dlg.onclose = async () => {
    if (dlg.returnValue !== "ok") return;
    const facts = {};
    for (const line of $("ans-facts").value.split("\n")) {
      const i = line.indexOf("=");
      if (i > 0) facts[line.slice(0, i).trim()] = line.slice(i + 1).trim();
    }
    const body = { outcome, note: $("ans-note").value };
    if (Object.keys(facts).length) body.facts = facts;
    try {
      await api("POST", `/cards/${id}/answer`, body);
      if (id === state.activeTab) showMessage(`Answered ${outcome}.`);
      if (id === state.activeTab) await refreshCard();
    } catch (err) {
      if (id === state.activeTab) showMessage(err.message, true);
    }
  };
  dlg.showModal();
}

$("d-edit").addEventListener("input", () => {
  const t = activeState();
  if (!t) return;
  t.editing = true;
  t.editText = $("d-edit").value;
});
$("d-save").addEventListener("click", async () => {
  const t = activeState();
  if (!t) return;
  try {
    const card = await saveCard(state.activeTab, $("d-edit").value, t.editedRevision);
    t.editing = false;
    t.editText = null;
    t.stale = false;
    $("d-reload").hidden = true;
    showMessage(card?.notes?.length ? `Saved. Discarded: ${card.notes.join("; ")}` : "Saved.");
    await refreshCard();
  } catch (err) {
    showMessage(err.message, true);
    if (isStale(err)) {
      t.stale = true;
      $("d-reload").hidden = false;
    }
  }
});

$("d-reload").addEventListener("click", async () => {
  const t = activeState();
  if (t) {
    t.editing = false;
    t.editText = null;
    t.stale = false;
  }
  $("d-reload").hidden = true;
  await refreshCard();
});

function showMessage(text, err = false) {
  const el = $("d-message");
  el.hidden = !text;
  el.textContent = text;
  el.className = `message${err ? " err" : ""}`;
}

$("card-tabs").addEventListener("click", (e) => {
  const t = e.target.closest("button")?.dataset.tab;
  if (t) switchTab(t);
});

function switchTab(tab) {
  const t = activeState();
  const next = t?.card ? cardTab(t.card, tab) : tab;
  state.tab = next;
  for (const b of document.querySelectorAll("#card-tabs button")) b.classList.toggle("active", b.dataset.tab === next);
  for (const pane of document.querySelectorAll("#card-tab .tab")) pane.hidden = pane.dataset.tab !== next;
  if (!t) return;
  renderDiagrams($("card-views"));
  if (next === "log") startLog();
  else if (timedRun(t.card)) { if (!t.logWS) startLog(); }
  else stopLog(t);
}

// ---------- log follow ----------

function selectedRun() {
  const t = activeState();
  if (!t) return null;
  return t.runs.find((r) => r.id === t.runId) || null;
}

function paintRunHead() {
  const run = selectedRun();
  const exit = exitCodeText(run);
  const exitHTML = exit
    ? `<div class="run-exit"><span class="exit ${run.exit_code === 0 ? "ok" : "bad"}">${esc(exit)}</span></div>`
    : "";
  $("run-head").innerHTML = runHeaderHTML(run, Date.now()) + exitHTML;
}

function renderRuns() {
  const t = activeState();
  if (!t) return;
  t.runId = pickRun(t.runs, t.runId);
  $("run-picker").innerHTML = runPickerHTML(t.runs, t.runId);
  paintRunHead();
  paintLogControls();
}

// refreshRuns re-reads the list after a followed run ends so the picker and header flip state.
async function refreshRuns() {
  const id = state.activeTab;
  const t = activeState();
  if (!id || !t) return;
  try {
    const runs = await api("GET", `/cards/${encodeURIComponent(id)}/runs`);
    if (id !== state.activeTab || activeState() !== t) return;
    t.runs = runs.runs || [];
    renderRuns();
    repaintTranscript();
  } catch {
    /* keep the last snapshot; the log status already names the run */
  }
}

function paintRunElapsed() {
  const el = $("run-head")?.querySelector(".elapsed[data-started-at]");
  if (el) el.textContent = elapsedText({ started_at: el.dataset.startedAt }, Date.now());
}

function stopLog(t = activeState()) {
  if (t?.logWS) {
    t.logWS.onclose = null;
    t.logWS.onmessage = null;
    t.logWS.close();
    t.logWS = null;
  }
}

function transcriptOpts(run = selectedRun(), t = activeState()) {
  return {
    showThinking: t?.showThinking ?? true,
    showToolResults: t?.showToolResults ?? true,
    runStartedAt: run?.started_at || "",
    folds: t?.folds instanceof Map ? t.folds : new Map(),
  };
}

function setLogFormat(t, format) {
  t.logFormat = format;
  $("d-log").className = logBodyClass(format);
  for (const f of document.querySelectorAll(".log-filter")) f.hidden = format !== "transcript";
  const toggle = logViewToggleHTML(logView, format);
  const view = $("log-view");
  view.innerHTML = toggle;
  view.hidden = !toggle;
}

function paintLogControls() {
  const t = activeState();
  if (!t) return;
  const log = $("d-log");
  const live = runState(selectedRun()) === "live";
  const atBottom = nearBottom(log.scrollTop, log.scrollHeight, log.clientHeight);
  const follow = $("log-follow");
  follow.hidden = !live;
  follow.setAttribute("aria-pressed", t.logFollow ? "true" : "false");
  follow.classList.toggle("active", t.logFollow);
  $("log-jump").hidden = !(live && !atBottom);
}

function followLog() {
  const log = $("d-log");
  log.scrollTop = log.scrollHeight;
}

function afterAppend() {
  const t = activeState();
  if (t?.logFollow) followLog();
  paintLogControls();
}

function rebuildToolEls(t) {
  const el = $("d-log");
  t.logToolEls = new Map();
  for (const node of el.querySelectorAll("[data-call-id]")) {
    if (node.dataset.callId) t.logToolEls.set(node.dataset.callId, node);
  }
}

// appendEntry adds one transcript entry to the live DOM, merging a tool end onto its open start
// row rather than re-rendering the whole transcript.
function appendEntry(entry, run, render = true) {
  const t = activeState();
  if (!entry || !t) return;
  const el = $("d-log");
  if (entry.kind === "tool" && entry.ended_at && entry.call_id) {
    const idx = t.logEntries.findIndex(
      (e) => e.kind === "tool" && e.call_id === entry.call_id && !e.ended_at,
    );
    if (idx >= 0) {
      const start = t.logEntries[idx];
      const merged = { ...start, ...entry, at: start.at };
      t.logEntries[idx] = merged;
      if (render && logView === "summary" && t.logFormat === "transcript") {
        repaintTranscript();
        return;
      }
      const node = t.logToolEls.get(entry.call_id);
      const html = entryHTML(merged, transcriptOpts(run, t));
      if (node && html) {
        const tmp = document.createElement("template");
        tmp.innerHTML = html;
        const fresh = tmp.content.firstElementChild;
        if (fresh) {
          node.replaceWith(fresh);
          t.logToolEls.set(entry.call_id, fresh);
        }
      }
      afterAppend();
      return;
    }
  }
  t.logEntries.push(entry);
  if ((entry.kind === "text" || entry.kind === "note" || entry.kind === "stderr") && entry.text) {
    t.logText += (t.logText && !t.logText.endsWith("\n") ? "\n" : "") + entry.text;
    paintLogTail();
  }
  if (!render) return;
  if (logView === "summary" && t.logFormat === "transcript") {
    repaintTranscript();
    return;
  }
  const html = entryHTML(entry, transcriptOpts(run, t));
  if (!html) return;
  el.insertAdjacentHTML("beforeend", html);
  if (entry.kind === "tool" && entry.call_id) {
    const node = el.lastElementChild;
    if (node) t.logToolEls.set(entry.call_id, node);
  }
  afterAppend();
}

function captureFolds(root, folds) {
  if (!root || !(folds instanceof Map)) return;
  for (const d of root.querySelectorAll("details[data-fold-key]")) {
    const key = d.getAttribute("data-fold-key");
    if (key) folds.set(key, d.open === true);
  }
  for (const t of root.querySelectorAll("[data-thought-toggle][data-fold-key]")) {
    const key = t.getAttribute("data-fold-key");
    if (key) folds.set(key, t.getAttribute("aria-expanded") === "true");
  }
}

function repaintTranscript() {
  const t = activeState();
  if (!t || t.logFormat !== "transcript") return;
  const el = $("d-log");
  const run = selectedRun();
  captureFolds(el, t.folds);
  el.innerHTML = logViewBodyHTML(logView, t.logEntries, run, transcriptOpts(run, t));
  rebuildToolEls(t);
  afterAppend();
}

function renderTerminalLine(t, line) {
  const out = ansiHTML(line, t.logAnsi);
  t.logAnsi = out.state;
  return line.startsWith("harness:") ? `<span class="terminal-note">${out.html}</span>` : out.html;
}

// feedTerminal renders a text log chunk by chunk; complete lines are emitted so a `harness:`
// prefix can be styled as a quiet note while ANSI state carries across chunks.
function feedTerminal(text, flush = false) {
  const t = activeState();
  if (!t) return;
  const el = $("d-log");
  t.logText += text;
  t.logPendingLine += text;
  let out = "";
  let nl = t.logPendingLine.indexOf("\n");
  while (nl >= 0) {
    const line = t.logPendingLine.slice(0, nl + 1);
    t.logPendingLine = t.logPendingLine.slice(nl + 1);
    out += renderTerminalLine(t, line);
    nl = t.logPendingLine.indexOf("\n");
  }
  if (flush && t.logPendingLine) {
    out += renderTerminalLine(t, t.logPendingLine);
    t.logPendingLine = "";
  }
  if (out) el.insertAdjacentHTML("beforeend", out);
  paintLogTail();
  afterAppend();
}

function renderTerminalText(text) {
  const t = activeState();
  if (!t) return;
  setLogFormat(t, "text");
  $("d-log").innerHTML = "";
  t.logText = "";
  t.logAnsi = null;
  t.logPendingLine = "";
  feedTerminal(text || "", true);
}

async function loadRunLog(run) {
  const t = activeState();
  if (!t) return;
  try {
    const r = await api("GET", `/logs?run=${encodeURIComponent(run.id)}&format=transcript`);
    if (activeState() !== t || t.runId !== run.id) return;
    if (r.format === "transcript") {
      setLogFormat(t, "transcript");
      $("d-log").innerHTML = "";
      t.logText = "";
      t.logEntries = [];
      t.logToolEls = new Map();
      for (const entry of r.entries || []) appendEntry(entry, run, false);
      repaintTranscript();
      $("log-status").textContent = `run ${short(r.run)} (${r.step})`;
    } else {
      renderTerminalText(r.content || "");
      $("log-status").textContent = `run ${short(r.run)} (${r.step})${r.truncated ? " · truncated" : ""}`;
    }
    paintLogTail();
    paintLogControls();
  } catch (err) {
    if (activeState() !== t || t.runId !== run.id) return;
    $("log-status").textContent = err.message;
    paintLogControls();
  }
}

function startLog() {
  const t = activeState();
  if (!t) return;
  stopLog(t);
  $("d-log").innerHTML = "";
  setLogFormat(t, "");
  t.logText = "";
  t.logEntries = [];
  t.logToolEls = new Map();
  t.folds = new Map();
  t.logAnsi = null;
  t.logPendingLine = "";
  t.logFollow = true;
  paintLogTail();
  paintRunHead();
  const run = selectedRun();
  t.logRunId = run?.id ?? null;
  paintLogControls();
  if (!run) {
    $("log-status").textContent = "";
    return;
  }
  $("log-status").textContent = "connecting…";
  if (runState(run) !== "live") {
    loadRunLog(run);
    return;
  }
  let got = false;
  let ended = false;
  const ws = new WebSocket(wsURL(`/ws/logs?run=${encodeURIComponent(run.id)}&format=transcript`));
  t.logWS = ws;
  ws.onmessage = (ev) => {
    if (activeState() !== t) return;
    const msg = JSON.parse(ev.data);
    if (msg.type === "transcript") {
      if (!got) $("log-status").textContent = `following run ${short(msg.data.run)} (live)`;
      got = true;
      if (t.logFormat !== "transcript") setLogFormat(t, "transcript");
      appendEntry(msg.data.entry, run);
    } else if (msg.type === "log") {
      if (!got) $("log-status").textContent = `following run ${short(msg.data.run)} (live)`;
      got = true;
      if (t.logFormat !== "text") setLogFormat(t, "text");
      feedTerminal(msg.data.text || "");
    } else if (msg.type === "end") {
      ended = true;
      if (t.logFormat === "text") feedTerminal("", true);
      $("log-status").textContent = `run ${short(msg.data.run)} ended: ${msg.data.outcome}`;
      refreshRuns();
    }
    paintLogControls();
  };
  ws.onclose = () => {
    if (t.logWS === ws) t.logWS = null;
    if (got || ended) return;
    loadRunLog(run);
  };
}

$("run-picker").addEventListener("click", (e) => {
  const btn = e.target.closest("button[data-run]");
  if (!btn) return;
  const t = activeState();
  if (!t) return;
  $("run-switch").open = false;
  t.runId = btn.dataset.run;
  renderRuns();
  startLog();
});

document.addEventListener("click", (e) => {
  const sw = $("run-switch");
  if (sw.open && !sw.contains(e.target)) sw.open = false;
});

$("log-refresh").addEventListener("click", startLog);

$("log-thinking").addEventListener("change", (e) => {
  const t = activeState();
  if (!t) return;
  t.showThinking = e.target.checked;
  repaintTranscript();
});

$("log-tool-results").addEventListener("change", (e) => {
  const t = activeState();
  if (!t) return;
  t.showToolResults = e.target.checked;
  repaintTranscript();
});

$("log-view").addEventListener("click", (e) => {
  const btn = e.target.closest("button[data-log-view]");
  if (!btn) return;
  const t = activeState();
  if (!t || t.logFormat !== "transcript") return;
  const next = btn.dataset.logView === "summary" ? "summary" : "timeline";
  if (next === logView) return;
  logView = next;
  saveLogView(logView, localStorage);
  $("log-view").innerHTML = logViewToggleHTML(logView, t.logFormat);
  repaintTranscript();
});

$("log-follow").addEventListener("click", () => {
  const t = activeState();
  if (!t) return;
  t.logFollow = !t.logFollow;
  if (t.logFollow) followLog();
  paintLogControls();
});

$("log-jump").addEventListener("click", () => {
  const t = activeState();
  if (!t) return;
  t.logFollow = true;
  followLog();
  paintLogControls();
});

$("d-log").addEventListener("scroll", () => {
  const t = activeState();
  if (!t) return;
  const log = $("d-log");
  if (runState(selectedRun()) === "live") {
    t.logFollow = nearBottom(log.scrollTop, log.scrollHeight, log.clientHeight);
  }
  paintLogControls();
});

function focusChat() {
  closeReport();
  state.panel.open = true;
  syncPanelChrome();
  activateTab("chat");
  persistPanel();
  $("chat-input")?.focus();
}

// ---------- chat tab and session stream ----------

function chatTranscriptOpts() {
  const cardIndex = state.index;
  const status = state.chat.status || {};
  return {
    showThinking: state.chat.showThinking,
    showToolResults: state.chat.showToolResults,
    folds: state.chat.folds instanceof Map ? state.chat.folds : new Map(),
    cardIndex,
    model: status.model || "",
    userHTML: (entry) => chatUserHTML(entry?.text ?? "", cardIndex),
    textTransform: (raw) => linkifyCardIds(raw, cardIndex),
    toolLinks: (toolEntry) => {
      const touch = harnessTouch(toolEntry);
      if (!touch) return "";
      const resolved = resolveTouch(touch, cardIndex);
      const target = resolved || touch.ref;
      if (!target) return "";
      return `<a class="tool-card-link" href="#card/${esc(target)}" title="Open card">${esc(short(target))}</a>`;
    },
  };
}

function followChat() {
  const el = $("chat-transcript");
  if (el) el.scrollTop = el.scrollHeight;
}

function paintChatControls() {
  const el = $("chat-transcript");
  if (!el) return;
  const atBottom = nearBottom(el.scrollTop, el.scrollHeight, el.clientHeight);
  const follow = $("chat-follow");
  if (follow) {
    follow.setAttribute("aria-pressed", state.chat.follow ? "true" : "false");
    follow.classList.toggle("active", state.chat.follow);
  }
  const jump = $("chat-jump");
  if (jump) {
    jump.hidden = atBottom;
  }
}

function rebuildChatToolEls() {
  const el = $("chat-transcript");
  state.chat.toolEls = new Map();
  if (!el) return;
  for (const node of el.querySelectorAll("[data-call-id]")) {
    if (node.dataset.callId) state.chat.toolEls.set(node.dataset.callId, node);
  }
}

function chatTurnIsLive(turn, index, turns) {
  return state.chat.status?.busy === true && index === turns.length - 1 && Boolean(turn) && !turn.settled && !turn.endAt;
}

function renderChatTurn(turn, live = false) {
  const opts = chatTranscriptOpts();
  return live ? liveTurnHTML(turn, opts) : turnHTML(turn, opts);
}

function isLiveIndex(index, turns) {
  return chatTurnIsLive(turns[index], index, turns);
}

function repaintChatTranscript() {
  const el = $("chat-transcript");
  if (!el) return;
  captureFolds(el, state.chat.folds);
  const notices = state.chat.entries.filter(isReplayMarker).map(truncatedRow).join("");
  const turns = turnsOf(state.chat.entries, { showThinking: state.chat.showThinking });
  el.innerHTML = notices + turns.map((turn, i) => renderChatTurn(turn, isLiveIndex(i, turns))).join("");
  state.chat.turnEls = [...el.querySelectorAll(":scope > .entry.turn")];
  rebuildChatToolEls();
  if (state.chat.follow) followChat();
  paintChatControls();
}

function replaceChatTurn(index, turn, live = false) {
  const old = state.chat.turnEls[index];
  if (!old) return;
  captureFolds(old, state.chat.folds);
  const tmp = document.createElement("template");
  tmp.innerHTML = renderChatTurn(turn, live);
  const fresh = tmp.content.firstElementChild;
  if (!fresh || fresh.outerHTML === old.outerHTML) return;
  old.replaceWith(fresh);
  state.chat.turnEls[index] = fresh;
}

function appendChatTurn(turn, live = false) {
  const el = $("chat-transcript");
  if (!el) return;
  const html = renderChatTurn(turn, live);
  if (!html) return;
  el.insertAdjacentHTML("beforeend", html);
  const node = el.lastElementChild;
  if (node) state.chat.turnEls.push(node);
}

function syncChatTurns(previousCount) {
  const turns = turnsOf(state.chat.entries, { showThinking: state.chat.showThinking });
  if (turns.length < previousCount) {
    repaintChatTranscript();
    return;
  }
  if (turns.length > previousCount) {
    if (previousCount > 0) replaceChatTurn(previousCount - 1, turns[previousCount - 1], false);
    for (let i = previousCount; i < turns.length; i++) appendChatTurn(turns[i], isLiveIndex(i, turns));
    return;
  }
  if (turns.length > 0) {
    const i = turns.length - 1;
    replaceChatTurn(i, turns[i], isLiveIndex(i, turns));
  }
}

function refreshChatLive() {
  const turns = turnsOf(state.chat.entries, { showThinking: state.chat.showThinking });
  if (!turns.length || state.chat.turnEls.length !== turns.length) return;
  const i = turns.length - 1;
  replaceChatTurn(i, turns[i], isLiveIndex(i, turns));
}

function appendChatEntry(entry) {
  const el = $("chat-transcript");
  if (!entry || !el) return;
  if (isReplayMarker(entry)) {
    state.chat.entries.push(entry);
    el.insertAdjacentHTML("beforeend", truncatedRow());
    if (state.chat.follow) followChat();
    paintChatControls();
    return;
  }
  const previousCount = state.chat.turnEls.length;

  if (entry.kind === "tool" && entry.ended_at && entry.call_id) {
    const idx = state.chat.entries.findIndex(
      (e) => e.kind === "tool" && e.call_id === entry.call_id && !e.ended_at,
    );
    if (idx >= 0) {
      const start = state.chat.entries[idx];
      state.chat.entries[idx] = { ...start, ...entry, at: start.at };
      syncChatTurns(previousCount);
      rebuildChatToolEls();
      if (state.chat.follow) followChat();
      paintChatControls();
      return;
    }
  }

  if (entry.kind === "tool") {
    const touch = harnessTouch(entry);
    if (touch) {
      const at = entry.at || Date.now();
      state.sessionTouches.push({ ...touch, at });
      if (state.sessionTouches.length > 50) {
        state.sessionTouches.shift();
      }
    }
  }

  state.chat.entries.push(entry);
  syncChatTurns(previousCount);
  rebuildChatToolEls();

  if (entry.kind === "text" && state.activeTab !== "chat") {
    state.chat.cue = "replied";
    renderStrip();
  }

  if (state.chat.follow) followChat();
  paintChatControls();
}

function paintChatModelSelect(vm = sessionViewModel(state.chat.status)) {
  const modelEl = $("chat-model");
  if (!modelEl) return;
  const m = chatModelState(state.chat.models, vm.model);
  const key = m.options.map((o) => o.value).join("\n");
  if (modelEl.dataset.options !== key) {
    modelEl.innerHTML = chatModelOptionsHTML(m.options);
    modelEl.dataset.options = key;
  }
  modelEl.hidden = m.hidden;
  modelEl.disabled = m.hidden;
  if (modelEl.value !== m.value) {
    modelEl.value = m.value;
  }
}

function renderChatStatus(rawStatus) {
  state.chat.status = rawStatus;
  const vm = sessionViewModel(rawStatus);
  paintChatModelSelect(vm);

  const branchEl = $("chat-branch");
  if (branchEl) {
    branchEl.textContent = vm.branch || "";
    branchEl.hidden = !vm.branch;
  }

  const dirtyEl = $("chat-dirty");
  if (dirtyEl) {
    dirtyEl.textContent = vm.dirty > 0 ? `+${vm.dirty} dirty` : "clean";
  }

  const ctxEl = $("chat-context");
  if (ctxEl) {
    if (vm.context && vm.context.tokens > 0) {
      const pct = Math.round(vm.context.percent * 100);
      ctxEl.textContent = `${vm.context.tokens.toLocaleString()} tok (${pct}%)`;
      ctxEl.hidden = false;
    } else {
      ctxEl.hidden = true;
    }
  }

  const connEl = $("chat-conn");
  if (connEl) {
    connEl.className = `pill ${vm.live ? "ok" : "bad"}`;
    connEl.textContent = vm.live ? (vm.busy ? "busy" : "live") : "offline";
  }

  // Update cue if Pi is busy and Chat is not active
  if (state.activeTab !== "chat") {
    if (vm.busy) {
      state.chat.cue = "working";
      renderStrip();
    } else if (state.chat.cue === "working") {
      state.chat.cue = "replied";
      renderStrip();
    }
  } else {
    state.chat.cue = null;
  }
  paintSessionSeat();

  // Composer buttons and mode
  updateComposerButtons(vm.busy);
  refreshChatLive();
}

function updateComposerButtons(busy) {
  const mode = composerMode(busy);
  const sendBtn = $("chat-send");
  const queueToggle = $("chat-queue-toggle");

  if (!sendBtn || !queueToggle) return;

  if (mode.primary === "stop") {
    sendBtn.textContent = "Stop";
    sendBtn.classList.add("danger");
    queueToggle.hidden = false;
    queueToggle.setAttribute("aria-pressed", state.chat.queueMode ? "true" : "false");
    queueToggle.classList.toggle("active", state.chat.queueMode);
  } else {
    sendBtn.textContent = "Send";
    sendBtn.classList.remove("danger");
    queueToggle.hidden = true;
  }
}

function setChatConn(ok, why = "") {
  const el = $("chat-conn");
  if (el) {
    el.className = `pill ${ok ? "ok" : "bad"}`;
    el.textContent = ok ? (state.chat.status?.busy ? "busy" : "live") : "offline";
    el.title = why;
  }
}

function resetChatState() {
  state.chat.entries = [];
  state.chat.toolEls = new Map();
  state.chat.turnEls = [];
  state.chat.folds = new Map();
  state.chat.status = null;
  state.chat.cue = null;
  state.chat.history = [];
  state.chat.historyCursor = -1;
  state.chat.contextChip = null;
  const transcript = $("chat-transcript");
  if (transcript) transcript.innerHTML = "";
  showChatError("");
  const boardEl = $("chat-board");
  if (boardEl) boardEl.textContent = sessionBoardLabel(state.project, state.board);
  const branchEl = $("chat-branch");
  if (branchEl) {
    branchEl.textContent = "";
    branchEl.hidden = true;
  }
  const dirtyEl = $("chat-dirty");
  if (dirtyEl) dirtyEl.textContent = "";
  const ctxEl = $("chat-context");
  if (ctxEl) {
    ctxEl.textContent = "";
    ctxEl.hidden = true;
  }
  setChatConn(false);
  updateComposerButtons(false);
  paintChatControls();
  paintSessionSeat();
}

function connectChatSocket() {
  clearTimeout(state.chat.reconnectTimer);
  if (state.chat.ws) {
    const old = state.chat.ws;
    old.onopen = null;
    old.onmessage = null;
    old.onclose = null;
    old.close();
    state.chat.ws = null;
  }
  if (!state.project || !state.board || state.restarting) return;

  const query = new URLSearchParams({ project: state.project, board: state.board }).toString();
  const url = wsURL(`/ws/session?${query}`);
  const ws = new WebSocket(url);
  state.chat.ws = ws;

  ws.onopen = () => {
    if (state.chat.ws !== ws) return;
    // Every connect replays the bounded transcript, so start the view empty.
    state.chat.entries = [];
    state.chat.toolEls.clear();
    state.chat.turnEls = [];
    state.chat.folds = new Map();
    $("chat-transcript").innerHTML = "";
    setChatConn(true);
  };

  ws.onmessage = (ev) => {
    if (state.chat.ws !== ws) return;
    let msg;
    try {
      msg = JSON.parse(ev.data);
    } catch {
      return;
    }
    if (msg.type === "status") renderChatStatus(msg.data);
    else if (msg.type === "entry") {
      const { entry, truncated } = streamEntry(msg.data);
      if (truncated) appendChatEntry(replayMarker());
      appendChatEntry(entry);
    }
    applySessionFiles(msg);
  };

  ws.onclose = () => {
    if (state.chat.ws !== ws) return;
    state.chat.ws = null;
    if (state.restarting) return;
    setChatConn(false, "session socket closed; reconnecting");
    state.chat.reconnectTimer = setTimeout(connectChatSocket, 2000);
  };
}

function renderChatContextChips() {
  const el = $("chat-context-chips");
  if (!el) return;
  // If no manual context chip was selected, default to currently focused/active card
  const cardId = state.chat.contextChip?.card ?? state.focus?.cardId ?? (state.activeTab !== "chat" ? state.activeTab : null);
  if (cardId && state.index.has(cardId)) {
    const info = state.index.get(cardId);
    el.innerHTML = `
      <div class="chat-context-chip" data-card="${esc(cardId)}">
        <span class="chat-chip-label">Card: ${esc(info?.title || short(cardId))}</span>
        <button class="chat-chip-remove" type="button" aria-label="Remove card context">×</button>
      </div>`;
    el.hidden = false;
  } else {
    el.innerHTML = "";
    el.hidden = true;
  }
}

function showChatError(msg) {
  const el = $("chat-error");
  if (!el) return;
  if (!msg) {
    el.hidden = true;
    el.textContent = "";
  } else {
    el.textContent = msg;
    el.hidden = false;
  }
}

function renderSlashMenu() {
  const el = $("chat-slash-menu");
  if (!el) return;
  const isMention = state.chat.mentionMatches && state.chat.mentionMatches.length > 0;
  const hits = isMention ? state.chat.mentionMatches : state.chat.slashMatches || [];
  const activeIdx = isMention ? state.chat.mentionActive : state.chat.slashActive;

  if (!hits.length) {
    el.hidden = true;
    el.innerHTML = "";
    return;
  }
  el.hidden = false;
  el.innerHTML = hits
    .map(
      (item, i) => `
      <div class="slash-item ${i === activeIdx ? "active" : ""}" data-index="${i}">
        <span class="slash-name">${esc(item.name || item.label)}</span>
        <span class="slash-desc">${esc(item.description || item.sub || "")}</span>
      </div>`,
    )
    .join("");
}

function hideSlashMenu() {
  state.chat.slashMatches = [];
  state.chat.slashActive = 0;
  state.chat.mentionMatches = [];
  state.chat.mentionActive = 0;
  renderSlashMenu();
}

async function sendChatMessage() {
  const input = $("chat-input");
  if (!input) return;
  const raw = input.value;
  const text = raw.trim();

  // If in stop mode and user clicked stop button (or text is empty while busy)
  if (state.chat.status?.busy && !text) {
    try {
      await sessionAbort(state.project, state.board);
    } catch (e) {
      showChatError(e.message);
    }
    return;
  }

  if (!text) return;

  // Slash command check
  const slash = parseSlash(text);
  if (slash) {
    if (slash.unknown) {
      showChatError(`Unknown command: /${slash.unknown}. Try /new, /reset, /model, /compact`);
      return;
    }

    try {
      showChatError("");
      if (slash.command === "new") {
        await sessionNew(state.project, state.board);
        state.chat.entries = [];
        state.chat.turnEls = [];
        state.chat.toolEls.clear();
        state.chat.folds = new Map();
        const el = $("chat-transcript");
        if (el) el.innerHTML = "";
      } else if (slash.command === "compact") {
        await sessionCompact(state.project, state.board);
      } else if (slash.command === "reset") {
        const dirty = state.chat.status?.dirty || 0;
        const msg = dirty > 0 ? `Reset session workspace? You have ${dirty} uncommitted change(s).` : "Reset session workspace?";
        if (!window.confirm(msg)) return;
        await sessionReset(state.project, state.board, slash.arg || undefined);
      } else if (slash.command === "model") {
        if (!slash.arg) {
          showChatError("Usage: /model <name>");
          return;
        }
        await sessionModel(state.project, state.board, slash.arg);
      }
      input.value = "";
      saveDraft(state.project, state.board, "", localStorage);
      hideSlashMenu();
      return;
    } catch (e) {
      showChatError(e.message);
      return;
    }
  }

  // Regular user message
  const mode = state.chat.status?.busy ? (state.chat.queueMode ? "queue" : "steer") : undefined;
  const cardId = state.chat.contextChip?.card ?? state.focus?.cardId ?? (state.activeTab !== "chat" ? state.activeTab : null);
  const mentionContext = contextFromMentions(parseMentions(text));
  const context = {
    ...(cardId ? { card: cardId } : {}),
    ...mentionContext,
  };
  const body = messageBody(text, { mode, context: Object.keys(context).length ? context : undefined });

  try {
    showChatError("");
    await sessionSend(state.project, state.board, body);
    // Update history
    state.chat.history = historyPush(state.chat.history, text);
    state.chat.historyCursor = state.chat.history.length;
    // Clear composer and draft
    input.value = "";
    saveDraft(state.project, state.board, "", localStorage);
    hideSlashMenu();
  } catch (e) {
    showChatError(e.message);
  }
}

// Wire Chat event listeners
function wireChat() {
  const input = $("chat-input");
  const sendBtn = $("chat-send");
  const queueToggle = $("chat-queue-toggle");
  const slashMenu = $("chat-slash-menu");
  const chips = $("chat-context-chips");
  const followBtn = $("chat-follow");
  const jumpBtn = $("chat-jump");
  const transcriptEl = $("chat-transcript");
  const modelEl = $("chat-model");

  if (modelEl) {
    modelEl.addEventListener("change", async () => {
      try {
        showChatError("");
        const status = await sessionModel(state.project, state.board, modelEl.value);
        renderChatStatus(status);
      } catch (e) {
        showChatError(e.message);
        paintChatModelSelect();
      }
    });
  }

  if (input) {
    input.addEventListener("input", () => {
      saveDraft(state.project, state.board, input.value, localStorage);
      showChatError("");
      const val = input.value;
      const cursorPos = input.selectionStart || val.length;
      const textBefore = val.slice(0, cursorPos);
      const atIdx = textBefore.lastIndexOf("@");

      if (val.startsWith("/")) {
        state.chat.mentionMatches = [];
        state.chat.slashMatches = slashCompletions(val, state.chat.models);
        state.chat.slashActive = 0;
        renderSlashMenu();
      } else if (atIdx >= 0 && (atIdx === 0 || /\s/.test(textBefore[atIdx - 1]))) {
        state.chat.slashMatches = [];
        const query = textBefore.slice(atIdx + 1);
        if (!/\s/.test(query)) {
          const files = state.quickopenPaths.length ? state.quickopenPaths : Array.from(state.fileTabs.keys());
          state.chat.mentionMatches = mentionCandidates({ cards: state.index, files }, query);
          state.chat.mentionActive = 0;
          renderSlashMenu();
        } else {
          hideSlashMenu();
        }
      } else {
        hideSlashMenu();
      }
    });

    input.addEventListener("keydown", (e) => {
      const isMention = !slashMenu.hidden && state.chat.mentionMatches.length > 0;
      const isSlash = !slashMenu.hidden && state.chat.slashMatches.length > 0;

      // Mention / Slash menu navigation
      if (isMention || isSlash) {
        const matchesLen = isMention ? state.chat.mentionMatches.length : state.chat.slashMatches.length;
        if (e.key === "ArrowDown") {
          e.preventDefault();
          if (isMention) state.chat.mentionActive = (state.chat.mentionActive + 1) % matchesLen;
          else state.chat.slashActive = (state.chat.slashActive + 1) % matchesLen;
          renderSlashMenu();
          return;
        }
        if (e.key === "ArrowUp") {
          e.preventDefault();
          if (isMention) state.chat.mentionActive = (state.chat.mentionActive - 1 + matchesLen) % matchesLen;
          else state.chat.slashActive = (state.chat.slashActive - 1 + matchesLen) % matchesLen;
          renderSlashMenu();
          return;
        }
        if (e.key === "Enter" || e.key === "Tab") {
          e.preventDefault();
          if (isMention) {
            const chosen = state.chat.mentionMatches[state.chat.mentionActive];
            if (chosen) {
              const cursorPos = input.selectionStart || input.value.length;
              const textBefore = input.value.slice(0, cursorPos);
              const atIdx = textBefore.lastIndexOf("@");
              const token = mentionToken(chosen.kind, chosen.ref);
              input.value = input.value.slice(0, atIdx) + token + " " + input.value.slice(cursorPos);
              hideSlashMenu();
            }
          } else {
            const chosen = state.chat.slashMatches[state.chat.slashActive];
            if (chosen) {
              input.value = chosen.name + " ";
              hideSlashMenu();
            }
          }
          return;
        }
        if (e.key === "Escape") {
          e.preventDefault();
          hideSlashMenu();
          return;
        }
      }

      // History recall on ArrowUp / ArrowDown when empty
      if (e.key === "ArrowUp" && !input.value.trim()) {
        e.preventDefault();
        const nextCursor = state.chat.historyCursor - 1;
        const res = historyRecall(state.chat.history, nextCursor);
        if (res.text) {
          state.chat.historyCursor = res.cursor;
          input.value = res.text;
        }
        return;
      }
      if (e.key === "ArrowDown" && state.chat.historyCursor >= 0 && state.chat.historyCursor < state.chat.history.length) {
        e.preventDefault();
        const nextCursor = state.chat.historyCursor + 1;
        if (nextCursor >= state.chat.history.length) {
          state.chat.historyCursor = state.chat.history.length;
          input.value = "";
        } else {
          const res = historyRecall(state.chat.history, nextCursor);
          state.chat.historyCursor = res.cursor;
          input.value = res.text;
        }
        return;
      }

      // Send on Enter (Shift-Enter for newline)
      if (e.key === "Enter" && !e.shiftKey) {
        e.preventDefault();
        sendChatMessage();
      }
    });
  }

  if (slashMenu) {
    slashMenu.addEventListener("click", (e) => {
      const item = e.target.closest(".slash-item");
      if (!item) return;
      const idx = Number(item.dataset.index);
      if (state.chat.mentionMatches.length > 0) {
        const chosen = state.chat.mentionMatches[idx];
        if (chosen && input) {
          const cursorPos = input.selectionStart || input.value.length;
          const textBefore = input.value.slice(0, cursorPos);
          const atIdx = textBefore.lastIndexOf("@");
          const token = mentionToken(chosen.kind, chosen.ref);
          input.value = input.value.slice(0, atIdx) + token + " " + input.value.slice(cursorPos);
          hideSlashMenu();
          input.focus();
        }
      } else {
        const chosen = state.chat.slashMatches[idx];
        if (chosen && input) {
          input.value = chosen.name + " ";
          hideSlashMenu();
          input.focus();
        }
      }
    });
  }

  if (sendBtn) {
    sendBtn.addEventListener("click", () => {
      sendChatMessage();
    });
  }

  if (queueToggle) {
    queueToggle.addEventListener("click", () => {
      state.chat.queueMode = !state.chat.queueMode;
      updateComposerButtons(state.chat.status?.busy);
    });
  }

  if (chips) {
    chips.addEventListener("click", (e) => {
      if (e.target.closest(".chat-chip-remove")) {
        state.chat.contextChip = { card: null };
        renderChatContextChips();
      }
    });
  }

  if (followBtn) {
    followBtn.addEventListener("click", () => {
      state.chat.follow = !state.chat.follow;
      if (state.chat.follow) followChat();
      paintChatControls();
    });
  }

  if (jumpBtn) {
    jumpBtn.addEventListener("click", () => {
      state.chat.follow = true;
      followChat();
      paintChatControls();
    });
  }

  if (transcriptEl) {
    transcriptEl.addEventListener("scroll", () => {
      state.chat.follow = nearBottom(transcriptEl.scrollTop, transcriptEl.scrollHeight, transcriptEl.clientHeight);
      paintChatControls();
    });
  }

  const thinkingCheckbox = $("chat-thinking");
  if (thinkingCheckbox) {
    thinkingCheckbox.addEventListener("change", (e) => {
      state.chat.showThinking = e.target.checked;
      repaintChatTranscript();
    });
  }

  const toolResultsCheckbox = $("chat-tool-results");
  if (toolResultsCheckbox) {
    toolResultsCheckbox.addEventListener("change", (e) => {
      state.chat.showToolResults = e.target.checked;
      repaintChatTranscript();
    });
  }
}

// ---------- board selection + stream ----------

function openNewCardDialog() {
  const dlg = $("dlg-new");
  dlg.returnValue = "";
  $("new-template").value = defaultTemplate(state.board);
  dlg.onclose = async () => {
    if (dlg.returnValue !== "ok") return;
    const body = { project: state.project, board: state.board, template: $("new-template").value.trim() || "story" };
    const content = $("new-content").value;
    if (content.trim()) body.content = content;
    if ($("new-submit").checked) body.submit = true;
    try {
      const card = await api("POST", "/cards", body);
      $("new-content").value = "";
      openCard(card.id, "edit");
    } catch (err) {
      showNotice($("notice"), err.message);
    }
  };
  dlg.showModal();
}

let addProjectBusy = false;
let addProjectSeq = 0;
let setupState = null;
let setupReturnFocus = null;
let setupPollTimer = null;
const SETUP_POLL_MS = 500;

function clearSetupPoll() {
  if (setupPollTimer !== null) {
    clearTimeout(setupPollTimer);
    setupPollTimer = null;
  }
}

function resetSetupDom() {
  $("setup-title").textContent = "";
  $("setup-body").innerHTML = "";
  $("setup-error").innerHTML = "";
  $("setup-error").hidden = true;
  $("setup-actions").innerHTML = "";
}

function restoreSetupFocus() {
  const fallback = $("board-select");
  const target = setupReturnFocus && setupReturnFocus !== document.body && setupReturnFocus.isConnected ? setupReturnFocus : fallback;
  target?.focus?.();
}

function renderSetup({ focus = "auto" } = {}) {
  const s = setupState;
  if (!s || s.closed) return;
  $("setup-title").textContent = setupTitle(s);
  const focusedId = document.activeElement?.id ?? "";
  const oldWell = $("setup-body").querySelector(".setup-activity");
  const oldScrollTop = oldWell?.scrollTop ?? 0;
  const pinned = !oldWell || oldWell.scrollHeight - oldScrollTop - oldWell.clientHeight <= 1;
  $("setup-body").innerHTML = setupBodyHTML(s, Date.now());
  const err = $("setup-error");
  err.innerHTML = setupError(s);
  err.hidden = !s.error;
  $("setup-actions").innerHTML = setupActionsHTML(s);
  const well = $("setup-body").querySelector(".setup-activity");
  if (well) well.scrollTop = pinned ? well.scrollHeight : oldScrollTop;
  if (focus === "none") {
    if (focusedId) document.getElementById(focusedId)?.focus();
    return;
  }
  if (focus === "error" || (focus === "auto" && s.error)) {
    err.focus();
    return;
  }
  if (focus === "board" || (focus === "auto" && s.step === "prompts")) {
    $("setup-board")?.focus();
    return;
  }
  $("setup-title")?.focus();
}

function openSetupWizard(inspect) {
  clearSetupPoll();
  const active = document.activeElement;
  const insideDialog = active?.closest?.("dialog");
  setupReturnFocus = active && active !== document.body && !insideDialog && active.isConnected ? active : $("board-select");
  setupState = setupStartState(inspect, 0);
  const dlg = $("dlg-setup");
  if (!dlg.open) dlg.showModal();
  renderSetup();
}

function closeSetupWizard({ skipCancel = false, restoreFocus = true } = {}) {
  clearSetupPoll();
  const s = setupState;
  if (s && !s.closed) setupState = nextStep(s, { type: "close" });
  const id = s?.sessionId || s?.session?.id || "";
  const dlg = $("dlg-setup");
  if (dlg.open) dlg.close();
  resetSetupDom();
  if (restoreFocus) restoreSetupFocus();
  setupReturnFocus = null;
  if (!skipCancel && s && !s.closed && id) {
    void cancelSetup(id).catch(() => {});
  }
}

function backToAddProject() {
  const s = setupState;
  const url = s?.url ?? "";
  clearSetupPoll();
  if (s && !s.closed) setupState = nextStep(s, { type: "close" });
  const dlg = $("dlg-setup");
  if (dlg.open) dlg.close();
  resetSetupDom();
  setupReturnFocus = null;
  openAddProjectDialog();
  $("add-project-url").value = url;
  $("add-project-url").focus();
}

function backToSetupNeeds() {
  if (!setupState || setupState.closed) return;
  clearSetupPoll();
  setupState = {
    ...setupState,
    step: "needs",
    sessionId: "",
    session: null,
    pending: "",
    error: "",
    cancelSessionId: "",
    token: setupState.token + 1,
  };
  renderSetup();
}

function setupPreferencesFromForm() {
  const board = $("setup-board");
  const integration = $("setup-integration");
  const commands = {};
  for (const key of ["test", "build", "lint", "format"]) {
    const el = $("setup-body").querySelector(`[data-command="${key}"]`);
    if (el) commands[key] = el.value;
  }
  const base = setupState?.prefs ?? {};
  return {
    board: board ? board.value : base.board ?? "",
    integration: integration ? integration.value : base.integration ?? "",
    commands: Object.keys(commands).length ? commands : base.commands ?? {},
  };
}

function scheduleSetupPoll() {
  clearSetupPoll();
  const s = setupState;
  if (!s || s.closed || s.step !== "inspecting" || !s.sessionId || s.pending || s.error) return;
  setupPollTimer = setTimeout(() => {
    setupPollTimer = null;
    void pollSetup();
  }, SETUP_POLL_MS);
}

async function pollSetup() {
  clearSetupPoll();
  const active = setupState;
  if (!active || active.closed || active.step !== "inspecting" || !active.sessionId || active.pending || active.error) return;
  const token = active.token;
  try {
    const session = await setupSession(active.sessionId);
    if (setupState !== active || active.closed || active.token !== token || active.pending) return;
    const previousStep = active.step;
    const polled = nextStep(active, { type: "polled", token, session, sessionId: active.sessionId });
    setupState = polled;
    renderSetup({ focus: polled.step === previousStep && !polled.error ? "none" : "auto" });
    if (polled.step === "inspecting" && !polled.error) scheduleSetupPoll();
  } catch (err) {
    if (setupState !== active || active.closed || active.token !== token || active.pending) return;
    setupState = nextStep(active, { type: "poll_failed", token, error: err, sessionId: active.sessionId });
    renderSetup({ focus: "error" });
  }
}

async function submitSetupPreferences() {
  const activeBase = setupState;
  if (!activeBase || activeBase.closed || activeBase.pending || activeBase.step !== "prompts") return;
  const prefs = setupPreferencesFromForm();
  const validation = preferenceError(prefs);
  if (validation) {
    setupState = { ...activeBase, prefs, error: validation };
    renderSetup({ focus: "error" });
    return;
  }
  const starting = nextStep({ ...activeBase, prefs }, { type: "starting" });
  setupState = starting;
  renderSetup();
  const token = starting.token;
  try {
    const session = await startSetup({ url: starting.url, preferences: preferencesPayload(prefs) });
    if (setupState !== starting || starting.closed || starting.token !== token) return;
    const sessionId = String(session?.id ?? "");
    let next = nextStep(starting, { type: "started", token, session, sessionId });
    if (next.step === "inspecting") {
      next = nextStep(next, { type: "polled", token: next.token, session, sessionId });
    }
    setupState = next;
    renderSetup();
    if (next.step === "inspecting" && !next.error) void pollSetup();
  } catch (err) {
    if (setupState !== starting || starting.closed || starting.token !== token) return;
    setupState = nextStep(starting, { type: "start_failed", token, error: err });
    renderSetup({ focus: "error" });
  }
}

async function cancelSetupFromDialog() {
  const active = setupState;
  if (!active || active.closed || active.pending) return;
  clearSetupPoll();
  const next = nextStep(active, { type: "cancel_request" });
  setupState = next;
  renderSetup();
  const id = next.sessionId || next.session?.id || next.cancelSessionId || "";
  try {
    if (id) await cancelSetup(id);
  } catch {
    // Cancel is best-effort; close anyway.
  }
  if (setupState !== next) return;
  closeSetupWizard({ skipCancel: true });
}

function editSetupPrompts() {
  const active = setupState;
  if (!active || active.closed || active.pending) return;
  if (active.step !== "inspecting" && active.step !== "review") return;
  clearSetupPoll();
  const next = nextStep(active, { type: "edit" });
  setupState = next;
  renderSetup();
  const oldId = next.cancelSessionId || active.sessionId || active.session?.id || "";
  if (oldId) void cancelSetup(oldId).catch(() => {});
}

async function applySetupProposal() {
  const active = setupState;
  if (!active || active.closed || active.pending || active.step !== "review") return;
  clearSetupPoll();
  const applying = nextStep(active, { type: "applying" });
  setupState = applying;
  renderSetup();
  const token = applying.token;
  const id = applying.sessionId || applying.session?.id || "";
  try {
    const result = await applySetup(id);
    if (setupState !== applying || applying.closed || applying.token !== token) return;
    const session = { ...(applying.session ?? {}), ...result, state: "applied" };
    const next = nextStep(applying, { type: "applied", token, result, session, sessionId: applying.sessionId });
    setupState = next;
    renderSetup();
  } catch (err) {
    if (setupState !== applying || applying.closed || applying.token !== token) return;
    setupState = nextStep(applying, { type: "apply_failed", token, error: err });
    renderSetup({ focus: "error" });
  }
}

async function mergeSetupProject(project) {
  const name = project?.name;
  if (!name) return;
  const boards = Array.isArray(project.boards) ? project.boards : [];
  const nextBoards = replaceProjectBoards(state.boards, name, boards);
  state.boards = nextBoards;
  renderBoardPicker(nextBoards.length ? "" : `No boards served for ${name}.`);
  if (name === state.project && boards.includes(state.board)) {
    closeColumnInfo();
    closeCardProgress();
    await snapshotAndStream();
    return;
  }
  const choice = registeredChoice(project, boards);
  if (!choice) return;
  if (!(await mayLeave())) return;
  state.seatNav++;
  await selectBoard(choice);
}

async function finishSetupAndRegister() {
  const active = setupState;
  if (!active || active.closed || active.pending || active.step !== "applied") return;
  clearSetupPoll();
  const checking = nextStep(active, { type: "finish" });
  setupState = checking;
  renderSetup();
  const token = checking.token;
  const id = checking.sessionId || checking.session?.id || "";
  try {
    const project = await finishSetup(id);
    if (setupState !== checking || checking.closed || checking.token !== token) return;
    setupState = nextStep(checking, { type: "registered", token });
    closeSetupWizard({ skipCancel: true });
    await mergeSetupProject(project);
  } catch (err) {
    if (setupState !== checking || checking.closed || checking.token !== token) return;
    setupState = nextStep(checking, { type: "finish_failed", token, error: err });
    renderSetup({ focus: "error" });
  }
}

async function runSetupAction(action) {
  const s = setupState;
  if (!s || s.closed || s.pending) return;
  switch (action) {
    case "back":
      if (s.step === "needs") backToAddProject();
      else if (s.step === "prompts") backToSetupNeeds();
      return;
    case "start":
      if (s.step !== "needs") return;
      setupState = nextStep(s, { type: "start" });
      renderSetup();
      return;
    case "submit":
      await submitSetupPreferences();
      return;
    case "cancel":
      await cancelSetupFromDialog();
      return;
    case "edit":
      editSetupPrompts();
      return;
    case "close":
      closeSetupWizard();
      return;
    case "retry":
      if (s.step !== "inspecting") return;
      setupState = nextStep(s, { type: "retry_poll" });
      renderSetup();
      void pollSetup();
      return;
    case "apply":
      await applySetupProposal();
      return;
    case "check":
      await finishSetupAndRegister();
      return;
    default:
      return;
  }
}

function finishAddProjectPending() {
  addProjectBusy = false;
  $("add-project-url").disabled = false;
  $("add-project-cancel").disabled = false;
  const cont = $("add-project-continue");
  cont.disabled = false;
  cont.textContent = "Continue";
}

function resetAddProjectState() {
  addProjectSeq++;
  finishAddProjectPending();
}

function showAddProjectError(text) {
  const el = $("add-project-error");
  el.textContent = text || "";
  el.hidden = !text;
}

function openAddProjectDialog() {
  const dlg = $("dlg-add-project");
  resetAddProjectState();
  const input = $("add-project-url");
  input.value = "";
  showAddProjectError("");
  dlg.returnValue = "";
  dlg.showModal();
  input.focus();
}

function closeAddProjectDialog() {
  resetAddProjectState();
  showAddProjectError("");
  const dlg = $("dlg-add-project");
  if (dlg.open) dlg.close();
}

async function mergeAddedProject(project) {
  const name = project?.name;
  if (!name) return;
  const boards = Array.isArray(project.boards) ? project.boards : [];
  const nextBoards = replaceProjectBoards(state.boards, name, boards);
  state.boards = nextBoards;
  renderBoardPicker();
  if (name === state.project && boards.includes(state.board)) {
    closeColumnInfo();
    closeCardProgress();
    await snapshotAndStream();
    return;
  }
  const choice = registeredChoice(project, boards);
  if (!choice) return;
  if (!(await mayLeave())) return;
  state.seatNav++;
  await selectBoard(choice);
}

$("add-project-form").addEventListener("submit", async (e) => {
  e.preventDefault();
  if (addProjectBusy) return;
  const raw = $("add-project-url").value;
  const inputError = projectInputError(raw);
  if (inputError) {
    showAddProjectError(inputError);
    $("add-project-url").focus();
    return;
  }
  const normalized = normalizeProjectInput(raw);
  const seq = addProjectSeq;
  addProjectBusy = true;
  $("add-project-url").disabled = true;
  $("add-project-cancel").disabled = true;
  const cont = $("add-project-continue");
  cont.disabled = true;
  cont.textContent = "Checking…";
  showAddProjectError("");
  let inspect;
  try {
    inspect = await inspectProject(normalized);
  } catch (err) {
    if (seq !== addProjectSeq) return;
    finishAddProjectPending();
    showAddProjectError(inspectErrorText(err));
    $("add-project-url").focus();
    return;
  }
  if (seq !== addProjectSeq) return;
  const needsSetup = inspect && inspect.main === true && (inspect.harness === "missing" || inspect.harness === "invalid");
  if (needsSetup) {
    finishAddProjectPending();
    closeAddProjectDialog();
    openSetupWizard(inspect);
    return;
  }
  const blocked = inspectSummary(inspect);
  if (blocked) {
    finishAddProjectPending();
    showAddProjectError(blocked);
    $("add-project-url").focus();
    return;
  }
  let project;
  if (inspect.registered && inspect.project) {
    project = inspect.project;
  } else {
    cont.textContent = "Adding…";
    try {
      project = await addProject(normalized);
    } catch (err) {
      if (seq !== addProjectSeq) return;
      finishAddProjectPending();
      showAddProjectError(projectErrorText(err));
      $("add-project-url").focus();
      return;
    }
    if (seq !== addProjectSeq) return;
  }
  closeAddProjectDialog();
  await mergeAddedProject(project);
});

$("add-project-cancel").addEventListener("click", () => {
  if (addProjectBusy) return;
  closeAddProjectDialog();
});

$("dlg-add-project").addEventListener("cancel", (e) => {
  if (addProjectBusy) {
    e.preventDefault();
    return;
  }
  resetAddProjectState();
});

$("dlg-add-project").addEventListener("close", () => {
  resetAddProjectState();
});

$("setup-form").addEventListener("submit", (e) => {
  e.preventDefault();
  if (setupState?.step === "prompts") void submitSetupPreferences();
});

$("setup-actions").addEventListener("click", (e) => {
  const btn = e.target.closest("button[data-action]");
  if (!btn || btn.disabled) return;
  void runSetupAction(btn.dataset.action);
});

$("dlg-setup").addEventListener("cancel", (e) => {
  e.preventDefault();
  if (setupState?.pending) return;
  closeSetupWizard();
});

$("dlg-setup").addEventListener("keydown", (e) => {
  if (e.key !== "Escape") return;
  e.preventDefault();
  if (setupState?.pending) return;
  closeSetupWizard();
});

$("dlg-setup").addEventListener("close", () => {
  clearSetupPoll();
  const s = setupState;
  if (s && !s.closed) {
    setupState = nextStep(s, { type: "close" });
    const id = s.sessionId || s.session?.id || "";
    if (id) void cancelSetup(id).catch(() => {});
    resetSetupDom();
    restoreSetupFocus();
    setupReturnFocus = null;
  }
});

$("board-select").addEventListener("click", () => {
  toggleBoardPopover();
});

$("board-popover").addEventListener("click", async (e) => {
  const btn = e.target.closest("button");
  if (!btn || btn.disabled) return;
  if (btn.classList.contains("board-row-select")) {
    const target = { project: btn.dataset.project, board: btn.dataset.board };
    closeBoardPopover();
    state.seatNav++;
    if (!(await mayLeave())) {
      $("board-select")?.focus?.();
      return;
    }
    await selectBoard(target);
    $("board-select")?.focus?.();
    return;
  }
  const action = btn.dataset.action || "";
  if (action === "freeze-all" || action === "resume-all") {
    await submitFreeze(action === "freeze-all" ? "freeze" : "resume", { all: true });
    return;
  }
  if (action === "freeze" || action === "resume") {
    await submitFreeze(action, { project: btn.dataset.project, board: btn.dataset.board });
  }
});

// ---------- command palette and keyboard flow ----------

function paletteSource() {
  const cards = new Map();
  if (state.overview.snapshot) {
    for (const [id, card] of estateCards(state.overview.snapshot)) cards.set(id, card);
  }
  for (const [id, card] of state.index || []) {
    cards.set(id, { ...card, project: card.project || state.project, board: card.board || state.board });
  }
  const estate = state.overview.snapshot ? estateBoards(state.overview.snapshot) : [];
  return {
    cards,
    boards: estate.length ? estate : state.boards,
    agents: state.agents,
    focused: state.focus?.cardId || state.activeTab,
  };
}

function renderPalette() {
  const hits = paletteItems(paletteSource(), $("palette-input").value);
  state.paletteHits = hits;
  if (state.paletteActive >= hits.length) state.paletteActive = Math.max(0, hits.length - 1);
  $("palette-list").innerHTML = paletteHTML(hits, state.paletteActive);
}

function openPalette() {
  state.paletteOpen = true;
  state.paletteActive = 0;
  $("palette").hidden = false;
  $("palette-list").hidden = false;
  $("palette-slots").hidden = true;
  const input = $("palette-input");
  input.value = "";
  renderPalette();
  input.focus();
}

function closePalette() {
  state.paletteOpen = false;
  state.paletteHits = [];
  $("palette").hidden = true;
}

function movePaletteActive(dir) {
  const hits = state.paletteHits || [];
  if (!hits.length) return;
  state.paletteActive = (state.paletteActive + dir + hits.length) % hits.length;
  $("palette-list").innerHTML = paletteHTML(hits, state.paletteActive);
}

function showPaletteSlots() {
  $("palette-list").hidden = true;
  const form = $("palette-slots");
  form.hidden = false;
  const input = $("palette-slots-input");
  input.value = String(state.agents?.slots ?? 0);
  input.focus();
}

async function choosePaletteItem(item) {
  if (!item) return;
  if (item.kind === "card") {
    closePalette();
    const target = overviewCardTarget(item.data);
    const crossBoard = target.project && target.board && !sameBoardRoute(target, { project: state.project, board: state.board });
    if (isOverviewMode() || crossBoard) {
      await drillToCard({ project: target.project, board: target.board, id: target.id || item.data.id });
      return;
    }
    await openCard(item.data.id);
    return;
  }
  if (item.kind === "board") {
    closePalette();
    if (isOverviewMode()) {
      await drillToBoard(item.data);
      return;
    }
    state.seatNav++;
    if (!(await mayLeave())) return;
    await selectBoard(item.data);
    return;
  }
  if (item.kind !== "action") return;
  const target = actionTarget({
    focused: state.focus?.cardId,
    selected: state.activeTab,
    card: activeState()?.card,
    index: state.index,
  });
  switch (item.data.action) {
    case "new-card":
      closePalette();
      openNewCardDialog();
      return;
    case "submit":
      closePalette();
      await runAction("submit", target.id, target.card);
      return;
    case "restart":
      closePalette();
      await runAction("restart", target.id, target.card);
      return;
    case "delete":
      closePalette();
      await runAction("delete", target.id, target.card);
      return;
    case "resize-pool":
      showPaletteSlots();
      return;
    case "toggle-panel":
      closePalette();
      togglePanel();
      return;
    case "files":
      closePalette();
      await openFilesTab();
      return;
    case "changes":
      closePalette();
      state.changesState.active = true;
      await openFilesTab();
      return;
    case "open-report":
      closePalette();
      openReportTab();
      return;
    case "show-board":
      closePalette();
      closeReport();
      return;
    case "restart-harness":
      closePalette();
      if (!(await confirmInApp(confirmSpec("restart-harness")))) return;
      try {
        const accepted = await restartSystem();
        beginRestart(accepted?.log || "");
      } catch (err) {
        showNotice($("notice"), err.message);
      }
      return;
    case "reload-board": {
      closePalette();
      const project = state.project;
      let snap;
      try {
        await reloadProject(project);
        snap = await api("GET", `/boards?project=${encodeURIComponent(project)}`);
      } catch (err) {
        showNotice($("notice"), err.message);
        return;
      }
      const boardIds = (snap.projects || [])
        .filter((p) => p.name === project)
        .flatMap((p) => (p.boards || []).map((b) => ({ id: b.id, frozen: b.frozen })));
      const nextBoards = replaceProjectBoards(state.boards, project, boardIds);
      const choice = chooseReloadBoard(nextBoards, { project, board: state.board, saved: localStorage.getItem("board") });
      if (choice && choice.project === project && choice.board === state.board) {
        state.boards = nextBoards;
        renderBoardPicker();
        closeColumnInfo();
        closeCardProgress();
        await snapshotAndStream();
        return;
      }
      if (!(await mayLeave())) return;
      state.boards = nextBoards;
      if (choice) {
        await selectBoard(choice);
        return;
      }
      clearTimeout(reconnectTimer);
      if (state.boardWS) {
        const ws = state.boardWS;
        state.boardWS = null;
        ws.onclose = null;
        ws.onerror = null;
        ws.onmessage = null;
        ws.close();
      }
      state.project = project;
      state.board = "";
      renderBoardPicker(`No boards served for ${project}.`);
      closeColumnInfo();
      closeCardProgress();
      $("board-canvas").innerHTML = `<p class="empty">No boards served for ${esc(project)}.</p>`;
      return;
    }
    case "quick-open":
      closePalette();
      await openQuickopen();
      return;
    case "add-project":
      closePalette();
      openAddProjectDialog();
      return;
    case "focus-chat":
      closePalette();
      focusChat();
      return;
    case "zoom-in":
    case "zoom-out":
    case "zoom-reset":
    case "zoom-fit":
      closePalette();
      zoomCommand(item.data.action);
      return;
    case "toggle-navigator":
      closePalette();
      toggleNavigator();
      return;
    case "freeze-board":
    case "resume-board":
    case "freeze-all-boards":
    case "resume-all-boards": {
      closePalette();
      const kind = freezeActionFor(item.data.action);
      const target = freezeTargetForAction(item.data.action, { project: state.project, board: state.board });
      if (kind && target) await submitFreeze(kind, target);
      return;
    }
  }
}

// ---------- restart outage overlay and health polling ----------

function stopStreamsForRestart() {
  clearTimeout(reconnectTimer);
  clearTimeout(state.chat.reconnectTimer);
  clearTimeout(state.agentsReconnectTimer);
  clearTimeout(state.overview.reconnectTimer);
  state.overview.reconnectTimer = null;
  state.overview.connected = false;
  const close = (ws) => {
    if (!ws) return null;
    ws.onclose = null;
    ws.onerror = null;
    ws.onmessage = null;
    ws.close();
    return null;
  };
  state.boardWS = close(state.boardWS);
  state.agentsWS = close(state.agentsWS);
  state.chat.ws = close(state.chat.ws);
  state.overview.ws = close(state.overview.ws);
}

function renderRestartOverlay(view) {
  const overlay = $("restart-overlay");
  if (!overlay) return;
  $("restart-title").textContent = view.title;
  $("restart-detail").textContent = view.detail;
  $("restart-log").textContent = view.log || "";
  const reload = $("restart-reload");
  reload.hidden = !view.action;
  reload.textContent = view.action || "Reload";
  overlay.hidden = false;
}

function reloadLocationOnce() {
  if (state.restartReloaded) return;
  state.restartReloaded = true;
  location.reload();
}

function scheduleRestartPoll() {
  clearTimeout(state.restartPollTimer);
  if (!state.restart || state.restart.phase === "reload" || state.restart.phase === "timed-out") return;
  state.restartPollTimer = setTimeout(pollRestartHealth, RESTART_POLL_MS);
}

async function pollRestartHealth() {
  if (!state.restarting || !state.restart) return;
  let observed = "down";
  try {
    await health();
    observed = "up";
  } catch {
    observed = "down";
  }
  if (!state.restarting || !state.restart) return;
  const next = restartStep(state.restart, observed, Date.now());
  state.restart = next;
  renderRestartOverlay(restartView(next));
  if (next.phase === "reload") {
    clearTimeout(state.restartTimeoutTimer);
    reloadLocationOnce();
    return;
  }
  if (next.phase === "timed-out") {
    clearTimeout(state.restartTimeoutTimer);
    return;
  }
  scheduleRestartPoll();
}

function restartTimedOut() {
  if (!state.restart || state.restart.phase === "reload" || state.restart.phase === "timed-out") return;
  const next = restartStep(state.restart, "down", state.restart.deadline);
  state.restart = next;
  renderRestartOverlay(restartView(next));
  clearTimeout(state.restartPollTimer);
}

function beginRestart(log) {
  state.restarting = true;
  state.restartReloaded = false;
  clearTimeout(state.restartPollTimer);
  clearTimeout(state.restartTimeoutTimer);
  stopStreamsForRestart();
  state.restart = startRestart(log || "", Date.now());
  renderRestartOverlay(restartView(state.restart));
  scheduleRestartPoll();
  state.restartTimeoutTimer = setTimeout(restartTimedOut, RESTART_TIMEOUT_MS);
}

$("restart-reload").addEventListener("click", reloadLocationOnce);

function toggleKeys() {
  const el = $("keys");
  if (el.hidden) {
    el.innerHTML = shortcutHTML();
    el.hidden = false;
  } else {
    el.hidden = true;
  }
}

$("palette-input").addEventListener("input", () => {
  state.paletteActive = 0;
  renderPalette();
});

$("palette-list").addEventListener("click", async (e) => {
  const btn = e.target.closest(".palette-item");
  if (!btn) return;
  const item = state.paletteHits[Number(btn.dataset.index)];
  await choosePaletteItem(item);
});

$("palette-slots").addEventListener("submit", async (e) => {
  e.preventDefault();
  const raw = Number($("palette-slots-input").value);
  const n = Math.min(64, Math.max(0, Number.isFinite(raw) ? Math.trunc(raw) : 0));
  try {
    await api("PUT", "/agents", { agents: n });
    closePalette();
  } catch (err) {
    showNotice($("pool-notice"), err.message);
  }
});

document.addEventListener("keydown", async (e) => {
  if (!$("restart-overlay").hidden || document.querySelector("dialog[open]")) return;
  if (state.boardPopoverOpen && e.key === "Escape") {
    e.preventDefault();
    closeBoardPopover({ focus: true });
    return;
  }
  const target = e.target;
  const inField = !!(target && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)));
  const mode = state.paletteOpen ? "palette" : isOverviewMode() ? "overview" : isReportMode() ? "report" : inField ? "edit" : "board";
  const action = keyAction(e, { mode });
  if (!action) return;

  if (action === "palette") {
    e.preventDefault();
    if (state.paletteOpen) closePalette();
    else openPalette();
    return;
  }

  if (mode === "palette") {
    if (action === "next") {
      e.preventDefault();
      movePaletteActive(1);
    } else if (action === "prev") {
      e.preventDefault();
      movePaletteActive(-1);
    } else if (action === "open" && $("palette-slots").hidden) {
      e.preventDefault();
      await choosePaletteItem(state.paletteHits[state.paletteActive]);
    } else if (action === "escape") {
      e.preventDefault();
      closePalette();
    }
    return;
  }

  if (action === "toggle-panel") {
    e.preventDefault();
    togglePanel();
    return;
  }

  if (action === "quick-open") {
    e.preventDefault();
    if (state.quickopenOpen) closeQuickopen();
    else await openQuickopen();
    return;
  }

  if (action === "save") {
    e.preventDefault();
    await saveActiveFile();
    return;
  }

  if (state.quickopenOpen) {
    if (action === "next" || e.key === "ArrowDown") {
      e.preventDefault();
      moveQuickopenActive(1);
    } else if (action === "prev" || e.key === "ArrowUp") {
      e.preventDefault();
      moveQuickopenActive(-1);
    } else if (action === "open" || e.key === "Enter") {
      e.preventDefault();
      await chooseQuickopenHit(state.quickopenHits[state.quickopenActive]);
    } else if (action === "escape" || action === "close-report" || action === "close-overview" || e.key === "Escape") {
      e.preventDefault();
      closeQuickopen();
    }
    return;
  }

  if (action === "close-overview") {
    if (state.overview.column) {
      e.preventDefault();
      closeOverviewColumn({ focus: true });
      return;
    }
    if (state.seatHover) {
      e.preventDefault();
      dismissSeatHover();
      return;
    }
    if (state.openInfo) {
      closeColumnInfo({ focus: true });
      return;
    }
    if (state.cardProgress) {
      e.preventDefault();
      closeCardProgress({ focus: true });
      return;
    }
    if (!$("keys").hidden) {
      $("keys").hidden = true;
      return;
    }
    if ($("run-switch").open) {
      $("run-switch").open = false;
      return;
    }
    e.preventDefault();
    leaveOverview();
    return;
  }

  if (action === "close-report") {
    if (state.seatHover) {
      e.preventDefault();
      dismissSeatHover();
      return;
    }
    if (state.openInfo) {
      closeColumnInfo({ focus: true });
      return;
    }
    if (state.cardProgress) {
      e.preventDefault();
      closeCardProgress({ focus: true });
      return;
    }
    if (!$("keys").hidden) {
      $("keys").hidden = true;
      return;
    }
    if ($("run-switch").open) {
      $("run-switch").open = false;
      return;
    }
    e.preventDefault();
    closeReport();
    return;
  }

  if (action === "focus-chat") {
    e.preventDefault();
    focusChat();
    return;
  }

  if (action === "escape") {
    if (state.seatHover) {
      e.preventDefault();
      dismissSeatHover();
      return;
    }
    if (state.openInfo) {
      closeColumnInfo({ focus: true });
      return;
    }
    if (state.cardProgress) {
      e.preventDefault();
      closeCardProgress({ focus: true });
      return;
    }
    if (!$("keys").hidden) {
      $("keys").hidden = true;
      return;
    }
    if (state.quickopenOpen) {
      closeQuickopen();
      return;
    }
    if ($("run-switch").open) {
      $("run-switch").open = false;
      return;
    }
    return;
  }

  if (mode === "report" && ["next", "prev", "next-column", "prev-column", "open"].includes(action)) return;
  if (mode === "edit") return;
  switch (action) {
    case "next":
      e.preventDefault();
      moveFocusBy(1);
      break;
    case "prev":
      e.preventDefault();
      moveFocusBy(-1);
      break;
    case "next-column":
      e.preventDefault();
      moveColumnBy(1);
      break;
    case "prev-column":
      e.preventDefault();
      moveColumnBy(-1);
      break;
    case "open":
      if (state.focus?.cardId) {
        e.preventDefault();
        await openCard(state.focus.cardId);
      }
      break;
    case "new-card":
      e.preventDefault();
      openNewCardDialog();
      break;
    case "zoom-in":
      e.preventDefault();
      zoomCommand("zoom-in");
      break;
    case "zoom-out":
      e.preventDefault();
      zoomCommand("zoom-out");
      break;
    case "zoom-reset":
      e.preventDefault();
      zoomCommand("zoom-reset");
      break;
    case "help":
      e.preventDefault();
      toggleKeys();
      break;
  }
});

$("panel-toggle").innerHTML = icon("panel-left");

// Delegated click handler for links and chips opening cards and files
document.addEventListener("click", async (e) => {
  const dirLink = e.target.closest('a[href^="#dir/"]');
  if (dirLink) {
    e.preventDefault();
    const dir = dirPathFromHref(dirLink.getAttribute("href") || "");
    if (dir !== null) {
      closeColumnInfo();
      await openDirTab(dir);
    }
    return;
  }

  const fileLink = e.target.closest('a[href^="#file/"]');
  if (fileLink) {
    e.preventDefault();
    const path = filePathFromHref(fileLink.getAttribute("href") || "");
    if (path) {
      closeColumnInfo();
      const anchor = fileLink.getAttribute("data-anchor") || "";
      await openFileTab(path);
      revealHeading(anchor);
    }
    return;
  }

  const familyChip = e.target.closest(".family-chip");
  if (familyChip) {
    e.preventDefault();
    const href = familyChip.getAttribute("href") || "";
    const id = familyChip.dataset.id || href.replace(/^#card\//, "");
    const board = familyChip.dataset.board || "";
    await openFamilyLink(id, board);
    return;
  }

  const cardLink = e.target.closest('a[href^="#card/"], .mention-chip.card, .tool-card-link');
  if (cardLink) {
    e.preventDefault();
    const href = cardLink.getAttribute("href") || "";
    const id = cardLink.dataset.id || href.replace(/^#card\//, "");
    if (id) {
      await openCard(id);
    }
    return;
  }

  const fileChip = e.target.closest(".mention-chip.file");
  if (fileChip) {
    e.preventDefault();
    const path = fileChip.dataset.path;
    if (path) {
      await openFileTab(path);
    }
    return;
  }
});

wireChat();
paintZoom();

function paintChatElapsed() {
  const el = document.querySelector("#chat-transcript .turn-live-elapsed");
  if (!el) return;
  const turns = turnsOf(state.chat.entries, { showThinking: state.chat.showThinking });
  const turn = turns[turns.length - 1];
  if (!turn) return;
  const text = liveElapsed(turn, Date.now());
  if (text && el.textContent !== text) el.textContent = text;
}

function paintLogElapsed() {
  if (logView !== "summary") return;
  const t = activeState();
  const run = selectedRun();
  if (!t || !run || t.logFormat !== "transcript" || runState(run) !== "live") return;
  const el = document.querySelector("#d-log .turn-live-elapsed");
  if (!el) return;
  const text = liveElapsed({ startAt: run.started_at }, Date.now());
  if (text && el.textContent !== text) el.textContent = text;
}

window.addEventListener("popstate", onOverviewPopState);
state.tickTimer = setInterval(() => { paintSeatElapsed(); paintSeatHoverTick(); paintCardProgressTick(); paintCardElapsed(); paintRunElapsed(); paintLogElapsed(); paintChatElapsed(); }, 1000);
loadBoards().catch((e) => { setConn(false, e.message); $("board-canvas").innerHTML = `<p class="message err">${esc(e.message)}</p>`; });
loadOverview();
connectAgents();
