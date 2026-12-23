// Web UI for the harness API.
//
// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify (see src/markdown.js) before it reaches
// the DOM, and the on-demand Mermaid chunk runs with securityLevel "strict". `#tab-plan` and
// `#tab-body` are the only markdown sinks; the raw edit textarea shows `c.file` untouched.
import { renderMarkdown } from "./markdown";
import { makeDiagrams } from "./diagrams";
import { actionsHTML, blocksHTML, boardHTML, coverHTML, dependsHTML, depIndex, esc, seatsHTML, short, waitingHTML } from "./html";
import { appendTail, lastLogLine, taskGraph, taskProgress } from "./covers";
import { drawerMeta, drawerTitle, evidenceHTML, nowStrip, planHTML, tailLines } from "./drawer";
import { overlayRect, threadEdges, threadsSVG } from "./threads";
import { cardIndex, poolStep } from "./seats";
import { elapsedText, timedRun } from "./elapsed";
import { api, isStale, saveCard, wsURL } from "./api";
import { guard, setAsk } from "./edits";
import { confirmHTML, confirmSpec } from "./confirm";
import { showNotice } from "./notice";
import { actionTarget, paletteHTML, paletteItems } from "./palette";
import { boardCards, moveColumn, moveFocus } from "./focus";
import { keyAction, shortcutHTML } from "./keys";
import { pickRun, runHeaderHTML, runPickerHTML, runState } from "./runs";
import { ansiHTML } from "./ansi";
import { entryHTML, exitCodeText, logBodyClass, nearBottom } from "./transcript";
import { icon } from "./icons";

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

const state = {
  boards: [], // [{project, board}]
  project: null,
  board: null,
  data: null, // current board snapshot
  seq: 0,
  boardWS: null,
  selected: null, // card id
  card: null, // full card
  tab: "plan",
  editedRevision: null, // revision the edit box was loaded from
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
  logFollow: true,
  runs: [], // the open card's runs, newest first
  runId: null, // selected run in the picker
  positions: new Map(), // card id -> "column/sub" for flash on move
  agents: null, // latest agents snapshot
  index: new Map(), // card id -> { title, column, sub_column, last_run }
  tickTimer: null,
  focus: null, // { column, cardId }
  paletteOpen: false,
  paletteHits: [],
  paletteActive: 0,
  covers: new Map(), // card id -> { graph, progress, ribbon, tail, fetched, ws }
};

let hoverCard = null;

// ---------- board selection + stream ----------

async function loadBoards() {
  const snap = await api("GET", "/boards");
  state.boards = snap.projects.flatMap((p) => p.boards.map((b) => ({ project: p.name, board: b.id })));
  const sel = $("board-select");
  sel.innerHTML = state.boards.map((b, i) => `<option value="${i}">${esc(b.project)} · ${esc(b.board)}</option>`).join("");
  const saved = localStorage.getItem("board");
  const idx = Math.max(0, state.boards.findIndex((b) => `${b.project}/${b.board}` === saved));
  sel.value = String(idx);
  if (state.boards.length) selectBoard(state.boards[idx]);
  else $("board").innerHTML = `<p class="empty">No boards served.</p>`;
}

async function selectBoard({ project, board }) {
  state.project = project;
  state.board = board;
  localStorage.setItem("board", `${project}/${board}`);
  state.positions.clear();
  await snapshotAndStream();
}

let reconnectTimer = null;
async function snapshotAndStream() {
  clearTimeout(reconnectTimer);
  if (state.boardWS) { state.boardWS.onclose = null; state.boardWS.close(); }
  const q = `project=${encodeURIComponent(state.project)}&board=${encodeURIComponent(state.board)}`;
  try {
    const snap = await api("GET", `/boards?${q}`);
    state.seq = snap.seq;
    applyBoard(snap.projects[0]?.boards[0]);
  } catch (e) {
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
  state.data = board;
  state.index = cardIndex(board);
  renderBoard();
  if (state.selected && !state.editing) refreshCard();
}

// ---------- board render ----------

function renderBoard() {
  $("board").innerHTML = boardHTML(state.data, { selected: state.selected, positions: state.positions });
  paintFocus(false);
  syncCovers();
  paintThreads();
}

function paintFocus(scroll = false) {
  const id = state.focus?.cardId;
  for (const el of $("board").querySelectorAll(".card")) {
    const on = !!id && el.dataset.id === id;
    el.classList.toggle("focus", on);
    if (on && scroll) el.scrollIntoView({ block: "nearest" });
  }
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
  const focusId = hoverCard ?? state.selected;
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
  svg.style.width = `${board.scrollWidth}px`;
  svg.style.height = `${board.scrollHeight}px`;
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

$("board").addEventListener("scroll", scheduleThreads);
window.addEventListener("resize", scheduleThreads);

// ---------- agents ----------

function connectAgents() {
  const ws = new WebSocket(wsURL("/ws/agents"));
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.type === "agents") renderAgents(msg.data);
  };
  ws.onclose = () => setTimeout(connectAgents, 2000);
}

function paintAgents() {
  if (!state.agents) return;
  $("agents").innerHTML = seatsHTML(state.agents, { index: state.index, now: Date.now() });
}

function paintCardElapsed() {
  for (const el of document.querySelectorAll("#board .card .elapsed[data-started-at]")) {
    el.textContent = elapsedText({ started_at: el.dataset.startedAt }, Date.now());
  }
}

function paintLogTail() {
  const el = $("d-now").querySelector(".now-log");
  if (el) el.textContent = tailLines(state.logText, 3);
}

function renderAgents(a) {
  state.agents = a;
  paintAgents();
}

$("agents").addEventListener("click", async (e) => {
  const step = e.target.closest("button[data-pool]");
  if (step) {
    const n = poolStep(state.agents.slots, Number(step.dataset.pool));
    if (n === null) return;
    try { await api("PUT", "/agents", { agents: n }); } catch (err) { showNotice($("pool-notice"), err.message); }
    return;
  }
  const s = e.target.closest(".seat[data-id]");
  if (s) openCard(s.dataset.id, "log");
});

// ---------- card drawer ----------

// mayLeave asks before a navigation that would drop unsaved editor text.
async function mayLeave() {
  return await guard({ editing: state.editing, text: $("d-edit").value, saved: state.card?.file });
}

async function openCard(id, tab) {
  if (state.selected && id !== state.selected && !(await mayLeave())) return;
  state.selected = id;
  state.editing = false;
  $("d-reload").hidden = true;
  $("drawer").hidden = false;
  $("scrim").hidden = false;
  showMessage("");
  renderBoard();
  await refreshCard();
  switchTab(tab || state.tab);
}

function closeCard() {
  state.selected = null;
  state.card = null;
  state.runs = [];
  state.runId = null;
  state.logRunId = null;
  hoverCard = null;
  stopLog();
  state.logText = "";
  state.logFormat = "";
  state.logEntries = [];
  state.logToolEls = new Map();
  state.logAnsi = null;
  state.logPendingLine = "";
  $("run-switch").open = false;
  $("run-picker").innerHTML = "";
  $("run-head").innerHTML = "";
  $("drawer").hidden = true;
  $("scrim").hidden = true;
  renderBoard();
}

async function refreshCard() {
  const id = state.selected;
  try {
    const card = await api("GET", `/cards/${id}`);
    if (id !== state.selected) return;
    const runs = await api("GET", `/cards/${id}/runs`);
    if (id !== state.selected) return;
    const runChanged = state.card?.last_run?.id !== card.last_run?.id;
    state.card = card;
    const prevRunId = state.runId;
    state.runs = runs.runs || [];
    renderRuns();
    renderCard();
    const selectionChanged = prevRunId !== state.runId;
    if (state.tab === "log" || timedRun(card)) {
      if (runChanged || selectionChanged || state.logRunId !== state.runId) startLog();
      else if (!state.logWS && runState(selectedRun()) === "live") startLog();
    } else {
      stopLog();
    }
  } catch (e) {
    showMessage(e.message, true);
  }
}

function renderCard() {
  const c = state.card;
  $("d-title").innerHTML = drawerTitle(c);
  $("d-meta").innerHTML = drawerMeta(c);
  const index = depIndex(state.data || {});
  $("d-deps").innerHTML = waitingHTML(c, index) + dependsHTML(c, index) + blocksHTML(c, index);
  $("d-now").innerHTML = nowStrip(c, Date.now());
  $("d-evidence").innerHTML = evidenceHTML(c);
  $("d-plan").innerHTML = planHTML(c.body);
  renderDiagrams($("tab-plan"));
  $("tab-body").innerHTML = renderMarkdown(c.body);
  renderDiagrams($("tab-body"));
  paintLogTail();

  if (!state.editing) {
    $("d-edit").value = c.file;
    state.editedRevision = c.revision;
  }
  const run = c.last_run;
  $("d-raw").textContent = JSON.stringify({ position: c.position, facts: c.facts, last_run: run, notes: c.notes }, null, 2);
  renderActions();
}

function renderActions() {
  $("d-actions").innerHTML = actionsHTML(state.card);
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
  const selected = id === state.selected;
  const titleCard = card || { title: state.index.get(id)?.title || short(id) };
  try {
    switch (act) {
      case "submit":
        await api("POST", `/cards/${id}/submit`);
        if (selected) showMessage("Submitted.");
        break;
      case "delete":
        if (!(await confirmInApp(confirmSpec("delete", titleCard)))) return;
        await api("DELETE", `/cards/${id}`);
        if (selected) {
          closeCard();
          showMessage("Deleted.");
        }
        return;
      case "pass": case "fail":
        if (selected) answer(act);
        return;
      case "restart":
        if (!(await confirmInApp(confirmSpec("restart", titleCard)))) return;
        await api("POST", `/cards/${id}/restart`);
        if (selected) showMessage("Restarted.");
        break;
      case "top": case "up": case "down":
        await api("POST", `/cards/${id}/reorder`, { to: act });
        break;
      case "refresh":
        break;
    }
    if (selected) await refreshCard();
  } catch (err) {
    if (selected) showMessage(err.message, true);
    else showNotice($("notice"), err.message);
  }
}

async function onActionClick(e) {
  const act = e.target.closest("button")?.dataset.act;
  if (!act) return;
  await runAction(act, state.selected, state.card);
}
$("d-actions").addEventListener("click", onActionClick);
$("d-now").addEventListener("click", onActionClick);

$("drawer").addEventListener("click", async (e) => {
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
  const dlg = $("dlg-answer");
  $("ans-title").textContent = `${outcome === "pass" ? "Pass" : "Fail"} ${state.card.awaiting} · ${state.card.title}`;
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
      await api("POST", `/cards/${state.selected}/answer`, body);
      showMessage(`Answered ${outcome}.`);
      await refreshCard();
    } catch (err) {
      showMessage(err.message, true);
    }
  };
  dlg.showModal();
}

$("d-edit").addEventListener("input", () => { state.editing = true; });
$("d-save").addEventListener("click", async () => {
  try {
    const card = await saveCard(state.selected, $("d-edit").value, state.editedRevision);
    state.editing = false;
    $("d-reload").hidden = true;
    showMessage(card?.notes?.length ? `Saved. Discarded: ${card.notes.join("; ")}` : "Saved.");
    await refreshCard();
  } catch (err) {
    showMessage(err.message, true);
    if (isStale(err)) $("d-reload").hidden = false;
  }
});

$("d-reload").addEventListener("click", async () => {
  $("d-reload").hidden = true;
  state.editing = false;
  await refreshCard();
});

function showMessage(text, err = false) {
  const el = $("d-message");
  el.hidden = !text;
  el.textContent = text;
  el.className = `message${err ? " err" : ""}`;
}

document.querySelector(".tabs").addEventListener("click", (e) => {
  const t = e.target.closest("button")?.dataset.tab;
  if (t) switchTab(t);
});

function switchTab(tab) {
  state.tab = tab;
  for (const b of document.querySelectorAll(".tabs button")) b.classList.toggle("active", b.dataset.tab === tab);
  for (const t of ["plan", "body", "edit", "log", "raw"]) $(`tab-${t}`).hidden = t !== tab;
  if (tab === "log") startLog();
  else if (timedRun(state.card)) { if (!state.logWS) startLog(); }
  else stopLog();
}

$("d-close").addEventListener("click", async () => {
  if (!(await mayLeave())) return;
  closeCard();
});
$("scrim").addEventListener("click", async () => {
  if (await mayLeave()) closeCard();
});


// ---------- log follow ----------

function selectedRun() {
  return state.runs.find((r) => r.id === state.runId) || null;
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
  state.runId = pickRun(state.runs, state.runId);
  $("run-picker").innerHTML = runPickerHTML(state.runs, state.runId);
  paintRunHead();
  paintLogControls();
}

// refreshRuns re-reads the list after a followed run ends so the picker and header flip state.
async function refreshRuns() {
  const id = state.selected;
  if (!id) return;
  try {
    const runs = await api("GET", `/cards/${encodeURIComponent(id)}/runs`);
    if (id !== state.selected) return;
    state.runs = runs.runs || [];
    renderRuns();
  } catch {
    /* keep the last snapshot; the log status already names the run */
  }
}

function paintRunElapsed() {
  const el = $("run-head").querySelector(".elapsed[data-started-at]");
  if (el) el.textContent = elapsedText({ started_at: el.dataset.startedAt }, Date.now());
}

function stopLog() {
  if (state.logWS) { state.logWS.onclose = null; state.logWS.close(); state.logWS = null; }
}

function transcriptOpts(run = selectedRun()) {
  return {
    showThinking: state.showThinking,
    showToolResults: state.showToolResults,
    runStartedAt: run?.started_at || "",
  };
}

function setLogFormat(format) {
  state.logFormat = format;
  $("d-log").className = logBodyClass(format);
  for (const f of document.querySelectorAll(".log-filter")) f.hidden = format !== "transcript";
}

function paintLogControls() {
  const log = $("d-log");
  const live = runState(selectedRun()) === "live";
  const atBottom = nearBottom(log.scrollTop, log.scrollHeight, log.clientHeight);
  const follow = $("log-follow");
  follow.hidden = !live;
  follow.setAttribute("aria-pressed", state.logFollow ? "true" : "false");
  follow.classList.toggle("active", state.logFollow);
  $("log-jump").hidden = !(live && !atBottom);
}

function followLog() {
  const log = $("d-log");
  log.scrollTop = log.scrollHeight;
}

function afterAppend() {
  if (state.logFollow) followLog();
  paintLogControls();
}

function rebuildToolEls() {
  const el = $("d-log");
  state.logToolEls = new Map();
  for (const node of el.querySelectorAll("[data-call-id]")) {
    if (node.dataset.callId) state.logToolEls.set(node.dataset.callId, node);
  }
}

// appendEntry adds one transcript entry to the live DOM, merging a tool end onto its open start
// row rather than re-rendering the whole transcript.
function appendEntry(entry, run) {
  if (!entry) return;
  const el = $("d-log");
  if (entry.kind === "tool" && entry.ended_at && entry.call_id) {
    const idx = state.logEntries.findIndex(
      (e) => e.kind === "tool" && e.call_id === entry.call_id && !e.ended_at,
    );
    if (idx >= 0) {
      const start = state.logEntries[idx];
      const merged = { ...start, ...entry, at: start.at };
      state.logEntries[idx] = merged;
      const node = state.logToolEls.get(entry.call_id);
      const html = entryHTML(merged, transcriptOpts(run));
      if (node && html) {
        const tmp = document.createElement("template");
        tmp.innerHTML = html;
        const fresh = tmp.content.firstElementChild;
        if (fresh) {
          node.replaceWith(fresh);
          state.logToolEls.set(entry.call_id, fresh);
        }
      }
      afterAppend();
      return;
    }
  }
  state.logEntries.push(entry);
  if ((entry.kind === "text" || entry.kind === "note" || entry.kind === "stderr") && entry.text) {
    state.logText += (state.logText && !state.logText.endsWith("\n") ? "\n" : "") + entry.text;
    paintLogTail();
  }
  const html = entryHTML(entry, transcriptOpts(run));
  if (!html) return;
  el.insertAdjacentHTML("beforeend", html);
  if (entry.kind === "tool" && entry.call_id) {
    const node = el.lastElementChild;
    if (node) state.logToolEls.set(entry.call_id, node);
  }
  afterAppend();
}

function repaintTranscript() {
  if (state.logFormat !== "transcript") return;
  const el = $("d-log");
  el.innerHTML = state.logEntries.map((entry) => entryHTML(entry, transcriptOpts())).join("");
  rebuildToolEls();
  afterAppend();
}

function renderTerminalLine(line) {
  const out = ansiHTML(line, state.logAnsi);
  state.logAnsi = out.state;
  return line.startsWith("harness:") ? `<span class="terminal-note">${out.html}</span>` : out.html;
}

// feedTerminal renders a text log chunk by chunk; complete lines are emitted so a `harness:`
// prefix can be styled as a quiet note while ANSI state carries across chunks.
function feedTerminal(text, flush = false) {
  const el = $("d-log");
  state.logText += text;
  state.logPendingLine += text;
  let out = "";
  let nl = state.logPendingLine.indexOf("\n");
  while (nl >= 0) {
    const line = state.logPendingLine.slice(0, nl + 1);
    state.logPendingLine = state.logPendingLine.slice(nl + 1);
    out += renderTerminalLine(line);
    nl = state.logPendingLine.indexOf("\n");
  }
  if (flush && state.logPendingLine) {
    out += renderTerminalLine(state.logPendingLine);
    state.logPendingLine = "";
  }
  if (out) el.insertAdjacentHTML("beforeend", out);
  paintLogTail();
  afterAppend();
}

function renderTerminalText(text) {
  setLogFormat("text");
  $("d-log").innerHTML = "";
  state.logText = "";
  state.logAnsi = null;
  state.logPendingLine = "";
  feedTerminal(text || "", true);
}

async function loadRunLog(run) {
  try {
    const r = await api("GET", `/logs?run=${encodeURIComponent(run.id)}&format=transcript`);
    if (state.runId !== run.id) return;
    if (r.format === "transcript") {
      setLogFormat("transcript");
      $("d-log").innerHTML = "";
      state.logText = "";
      state.logEntries = [];
      state.logToolEls = new Map();
      for (const entry of r.entries || []) appendEntry(entry, run);
      $("log-status").textContent = `run ${short(r.run)} (${r.step})`;
    } else {
      renderTerminalText(r.content || "");
      $("log-status").textContent = `run ${short(r.run)} (${r.step})${r.truncated ? " · truncated" : ""}`;
    }
    paintLogTail();
    paintLogControls();
  } catch (err) {
    if (state.runId !== run.id) return;
    $("log-status").textContent = err.message;
    paintLogControls();
  }
}

function startLog() {
  stopLog();
  $("d-log").innerHTML = "";
  setLogFormat("");
  state.logText = "";
  state.logEntries = [];
  state.logToolEls = new Map();
  state.logAnsi = null;
  state.logPendingLine = "";
  state.logFollow = true;
  paintLogTail();
  paintRunHead();
  const run = selectedRun();
  state.logRunId = run?.id ?? null;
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
  state.logWS = ws;
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    if (msg.type === "transcript") {
      if (!got) $("log-status").textContent = `following run ${short(msg.data.run)} (live)`;
      got = true;
      if (state.logFormat !== "transcript") setLogFormat("transcript");
      appendEntry(msg.data.entry, run);
    } else if (msg.type === "log") {
      if (!got) $("log-status").textContent = `following run ${short(msg.data.run)} (live)`;
      got = true;
      if (state.logFormat !== "text") setLogFormat("text");
      feedTerminal(msg.data.text || "");
    } else if (msg.type === "end") {
      ended = true;
      if (state.logFormat === "text") feedTerminal("", true);
      $("log-status").textContent = `run ${short(msg.data.run)} ended: ${msg.data.outcome}`;
      refreshRuns();
    }
    paintLogControls();
  };
  ws.onclose = () => {
    state.logWS = null;
    if (got || ended) return;
    loadRunLog(run);
  };
}

$("run-picker").addEventListener("click", (e) => {
  const btn = e.target.closest("button[data-run]");
  if (!btn) return;
  $("run-switch").open = false;
  state.runId = btn.dataset.run;
  renderRuns();
  startLog();
});

document.addEventListener("click", (e) => {
  const sw = $("run-switch");
  if (sw.open && !sw.contains(e.target)) sw.open = false;
});

$("log-refresh").addEventListener("click", startLog);

$("log-thinking").addEventListener("change", (e) => {
  state.showThinking = e.target.checked;
  repaintTranscript();
});

$("log-tool-results").addEventListener("change", (e) => {
  state.showToolResults = e.target.checked;
  repaintTranscript();
});

$("log-follow").addEventListener("click", () => {
  state.logFollow = !state.logFollow;
  if (state.logFollow) followLog();
  paintLogControls();
});

$("log-jump").addEventListener("click", () => {
  state.logFollow = true;
  followLog();
  paintLogControls();
});

$("d-log").addEventListener("scroll", () => {
  const log = $("d-log");
  if (runState(selectedRun()) === "live") {
    state.logFollow = nearBottom(log.scrollTop, log.scrollHeight, log.clientHeight);
  }
  paintLogControls();
});

// ---------- new card ----------

function openNewCardDialog() {
  const dlg = $("dlg-new");
  dlg.returnValue = "";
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
$("new-card").addEventListener("click", openNewCardDialog);

$("board-select").addEventListener("change", async (e) => {
  if (!(await mayLeave())) {
    const idx = state.boards.findIndex((b) => b.project === state.project && b.board === state.board);
    e.target.value = String(Math.max(0, idx));
    return;
  }
  await selectBoard(state.boards[Number(e.target.value)]);
});

// ---------- command palette and keyboard flow ----------

function paletteSource() {
  return {
    cards: state.index,
    boards: state.boards,
    agents: state.agents,
    focused: state.focus?.cardId || state.selected,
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
    await openCard(item.data.id);
    return;
  }
  if (item.kind === "board") {
    closePalette();
    if (!(await mayLeave())) return;
    await selectBoard(item.data);
    return;
  }
  if (item.kind !== "action") return;
  const target = actionTarget({
    focused: state.focus?.cardId,
    selected: state.selected,
    card: state.card,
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
  }
}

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
  if (document.querySelector("dialog[open]")) return;
  const target = e.target;
  const inField = !!(target && (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName)));
  const mode = state.paletteOpen ? "palette" : inField ? "edit" : "board";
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

  if (action === "escape") {
    if (!$("keys").hidden) {
      $("keys").hidden = true;
      return;
    }
    if ($("run-switch").open) {
      $("run-switch").open = false;
      return;
    }
    if (state.selected && (await mayLeave())) closeCard();
    return;
  }

  if (mode !== "board") return;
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
    case "help":
      e.preventDefault();
      toggleKeys();
      break;
  }
});

$("panel-toggle").innerHTML = icon("panel-left");

state.tickTimer = setInterval(() => { paintAgents(); paintCardElapsed(); paintRunElapsed(); }, 1000);
loadBoards().catch((e) => { setConn(false, e.message); $("board").innerHTML = `<p class="message err">${esc(e.message)}</p>`; });
connectAgents();
