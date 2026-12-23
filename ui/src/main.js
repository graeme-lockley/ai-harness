// Web UI for the harness API.
//
// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify (see src/markdown.js) before it reaches
// the DOM, and the on-demand Mermaid chunk runs with securityLevel "strict". `#tab-plan` and
// `#tab-body` are the only markdown sinks; the raw edit textarea shows `c.file` untouched.
import { renderMarkdown } from "./markdown";
import { makeDiagrams } from "./diagrams";
import { actionsHTML, blocksHTML, boardHTML, dependsHTML, depIndex, esc, seatsHTML, short, waitingHTML } from "./html";
import { drawerMeta, drawerTitle, evidenceHTML, nowStrip, planHTML, tailLines } from "./drawer";
import { threadEdges, threadsSVG } from "./threads";
import { cardIndex, poolStep } from "./seats";
import { elapsedText, timedRun } from "./elapsed";
import { api, isStale, saveCard, wsURL } from "./api";
import { guard, setAsk } from "./edits";
import { confirmHTML, confirmSpec } from "./confirm";
import { showNotice } from "./notice";

// Card bodies are agent-written and agents read steerable repo content, so Mermaid is loaded
// only when a card has a diagram, from the fixed /mermaid.js chunk configured with strict
// security.
const renderDiagrams = makeDiagrams(() =>
  import(new URL("/mermaid.js", location.href).href).then((m) => m.default),
);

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
  positions: new Map(), // card id -> "column/sub" for flash on move
  agents: null, // latest agents snapshot
  index: new Map(), // card id -> { title, column, sub_column, last_run }
  tickTimer: null,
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
  paintThreads();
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
  const toOverlay = (r) => ({
    left: r.left - mainRect.left,
    top: r.top - mainRect.top,
    width: r.width,
    height: r.height,
  });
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
  hoverCard = null;
  stopLog();
  state.logText = "";
  $("drawer").hidden = true;
  $("scrim").hidden = true;
  renderBoard();
}

async function refreshCard() {
  const id = state.selected;
  try {
    const card = await api("GET", `/cards/${id}`);
    if (id !== state.selected) return;
    const runChanged = state.card?.last_run?.id !== card.last_run?.id;
    state.card = card;
    renderCard();
    if (state.tab === "log" || timedRun(card)) {
      if (runChanged || !state.logWS) startLog();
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

async function onActionClick(e) {
  const act = e.target.closest("button")?.dataset.act;
  if (!act) return;
  const id = state.selected;
  try {
    switch (act) {
      case "submit": await api("POST", `/cards/${id}/submit`); showMessage("Submitted."); break;
      case "delete":
        if (!(await confirmInApp(confirmSpec("delete", state.card)))) return;
        await api("DELETE", `/cards/${id}`);
        closeCard();
        showMessage("Deleted.");
        return;
      case "pass": case "fail": return answer(act);
      case "restart":
        if (!(await confirmInApp(confirmSpec("restart", state.card)))) return;
        await api("POST", `/cards/${id}/restart`); showMessage("Restarted."); break;
      case "top": case "up": case "down": await api("POST", `/cards/${id}/reorder`, { to: act }); break;
      case "refresh": break;
    }
    await refreshCard();
  } catch (err) {
    showMessage(err.message, true);
  }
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
document.addEventListener("keydown", async (e) => {
  if (e.key === "Escape" && !document.querySelector("dialog[open]") && (await mayLeave())) closeCard();
});

// ---------- log follow ----------

function stopLog() {
  if (state.logWS) { state.logWS.onclose = null; state.logWS.close(); state.logWS = null; }
}

function startLog() {
  stopLog();
  const id = state.selected;
  const pre = $("d-log");
  pre.textContent = "";
  state.logText = "";
  paintLogTail();
  $("log-status").textContent = "connecting…";
  let got = false;
  let ended = false;
  const ws = new WebSocket(wsURL(`/ws/logs?card=${encodeURIComponent(id)}`));
  state.logWS = ws;
  ws.onmessage = (ev) => {
    const msg = JSON.parse(ev.data);
    const tab = $("tab-log");
    const atBottom = tab.scrollHeight - tab.scrollTop - tab.clientHeight < 40;
    if (msg.type === "log") {
      if (!got) $("log-status").textContent = `following run ${short(msg.data.run)} (live)`;
      got = true;
      state.logText += msg.data.text;
      pre.textContent = state.logText;
      paintLogTail();
    } else if (msg.type === "end") {
      ended = true;
      $("log-status").textContent = `run ${short(msg.data.run)} ended: ${msg.data.outcome}`;
    }
    if (atBottom) tab.scrollTop = tab.scrollHeight;
  };
  ws.onclose = async () => {
    state.logWS = null;
    if (got || ended) return;
    try {
      const r = await api("GET", `/logs?card=${encodeURIComponent(id)}`);
      state.logText = r.content;
      pre.textContent = r.content;
      paintLogTail();
      $("log-status").textContent = `run ${short(r.run)} (${r.step})${r.truncated ? " · truncated" : ""}`;
    } catch (err) {
      $("log-status").textContent = err.message;
    }
  };
}

$("log-refresh").addEventListener("click", startLog);

// ---------- new card ----------

$("new-card").addEventListener("click", () => {
  const dlg = $("dlg-new");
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
});

$("board-select").addEventListener("change", async (e) => {
  if (!(await mayLeave())) {
    const idx = state.boards.findIndex((b) => b.project === state.project && b.board === state.board);
    e.target.value = String(Math.max(0, idx));
    return;
  }
  await selectBoard(state.boards[Number(e.target.value)]);
});

state.tickTimer = setInterval(() => { paintAgents(); paintCardElapsed(); }, 1000);
loadBoards().catch((e) => { setConn(false, e.message); $("board").innerHTML = `<p class="message err">${esc(e.message)}</p>`; });
connectAgents();
