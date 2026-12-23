// Web UI for the harness API.
//
// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify (see src/markdown.js) before it reaches
// the DOM, and Mermaid runs with securityLevel "strict". `#tab-card` is the only markdown
// sink; the raw edit textarea shows `c.file` untouched. There is no UI design document for
// this rule to live in (docs/README.md says UI presentation is outside the docs spine).
import mermaid from "mermaid";
import { renderMarkdown } from "./markdown";
import { actionsHTML, agentsHTML, blocksHTML, boardHTML, dependsHTML, depIndex, esc, metaBits, short } from "./html";
import { api, isStale, saveCard, wsURL } from "./api";

// Card bodies are agent-written and agents read steerable repo content, so Mermaid must not
// wire interactive handlers (click directives) or inject HTML labels.
mermaid.initialize({ startOnLoad: false, securityLevel: "strict" });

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
  tab: "card",
  editedRevision: null, // revision the edit box was loaded from
  logWS: null,
  positions: new Map(), // card id -> "column/sub" for flash on move
  agents: null, // latest agents snapshot
  runs: new Map(), // card id -> last_run for held slots
  tickTimer: null,
};

const seenSlots = new Map(); // slot -> {cardId, piStatus} last fetched for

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
  renderBoard();
  if (state.selected && !state.editing) refreshCard();
}

// ---------- board render ----------

function renderBoard() {
  $("board").innerHTML = boardHTML(state.data, { selected: state.selected, positions: state.positions });
  paintDependencyHighlight(state.selected);
}

function boardCards(board) {
  const cards = [];
  for (const col of board?.columns || []) {
    for (const sub of ["ready", "doing", "done", "published"]) cards.push(...(col[sub] || []));
  }
  cards.push(...(board?.draft || []), ...(board?.closed || []), ...(board?.stranded || []));
  return cards;
}

// paintDependencyHighlight marks the focused card's dependencies (dep-of) and the cards that
// depend on it (blocks) on the board.
function paintDependencyHighlight(id) {
  for (const el of document.querySelectorAll("#board .card")) el.classList.remove("dep-of", "blocks");
  if (!id || !state.data) return;
  const cards = boardCards(state.data);
  const focus = state.card?.id === id ? state.card : cards.find((c) => c.id === id);
  const mark = (cardId, cls) => {
    const el = document.querySelector(`#board .card[data-id="${cardId}"]`);
    if (el) el.classList.add(cls);
  };
  for (const ref of focus?.depends_on || []) {
    const hits = cards.filter((c) => c.id === ref || c.id.startsWith(ref));
    if (hits.length === 1) mark(hits[0].id, "dep-of");
  }
  for (const c of cards) {
    if (c.id !== id && (c.depends_on || []).some((ref) => id === ref || id.startsWith(ref))) mark(c.id, "blocks");
  }
}

$("board").addEventListener("click", (e) => {
  const el = e.target.closest(".card");
  if (el) openCard(el.dataset.id);
});

$("board").addEventListener("mouseover", (e) => {
  const el = e.target.closest(".card");
  if (el && !el.contains(e.relatedTarget)) paintDependencyHighlight(el.dataset.id);
});

$("board").addEventListener("mouseout", (e) => {
  const el = e.target.closest(".card");
  if (el && !el.contains(e.relatedTarget)) paintDependencyHighlight(state.selected);
});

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
  $("agents").innerHTML = agentsHTML(state.agents, { runs: state.runs, now: Date.now() });
}

function renderAgents(a) {
  state.agents = a;
  const held = a.running || [];
  const heldIds = new Set(held.map((r) => r.cardId));
  for (const id of Array.from(state.runs.keys())) {
    if (!heldIds.has(id)) state.runs.delete(id);
  }
  const currentSlots = new Set(held.map((r) => r.slot));
  for (const slot of Array.from(seenSlots.keys())) {
    if (!currentSlots.has(slot)) seenSlots.delete(slot);
  }
  paintAgents();
  for (const r of held) {
    const prev = seenSlots.get(r.slot);
    const changed = !prev || prev.cardId !== r.cardId || prev.piStatus !== r.piStatus;
    seenSlots.set(r.slot, { cardId: r.cardId, piStatus: r.piStatus });
    if (!changed) continue;
    api("GET", `/cards/${r.cardId}`)
      .then((card) => {
        state.runs.set(r.cardId, card?.last_run ?? null);
        paintAgents();
      })
      .catch(() => {
        state.runs.set(r.cardId, null);
        paintAgents();
      });
  }
}

$("agents").addEventListener("click", async (e) => {
  if (e.target.id === "resize") {
    const n = prompt("Agent slots:");
    if (n === null) return;
    try { await api("PUT", "/agents", { agents: Number(n) }); } catch (err) { alert(err.message); }
    return;
  }
  const s = e.target.closest(".slot[data-id]");
  if (s) openCard(s.dataset.id, "log");
});

// ---------- card drawer ----------

async function openCard(id, tab) {
  state.selected = id;
  state.editing = false;
  $("d-reload").hidden = true;
  $("drawer").hidden = false;
  showMessage("");
  renderBoard();
  await refreshCard();
  switchTab(tab || state.tab);
}

function closeCard() {
  state.selected = null;
  state.card = null;
  stopLog();
  $("drawer").hidden = true;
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
    if (state.tab === "log" && runChanged) startLog();
  } catch (e) {
    showMessage(e.message, true);
  }
}

function renderCard() {
  const c = state.card;
  $("d-title").textContent = c.title;
  $("d-meta").textContent = metaBits(c);
  const index = depIndex(state.data || {});
  $("d-deps").innerHTML = dependsHTML(c, index) + blocksHTML(c, index);

  const fm = Object.entries(c.fields || {}).map(([k, v]) => `<tr><td>${esc(k)}</td><td>${esc(typeof v === "string" ? v : JSON.stringify(v))}</td></tr>`);
  const facts = Object.entries(c.facts || {}).map(([k, v]) => `<tr><td>fact: ${esc(k)}</td><td><code>${esc(typeof v === "string" ? v : JSON.stringify(v))}</code></td></tr>`);
  $("tab-card").innerHTML = `<table class="fm">${fm.join("")}${facts.join("")}</table>${renderMarkdown(c.body)}`;
  renderDiagrams($("tab-card"));

  if (!state.editing) {
    $("d-edit").value = c.file;
    state.editedRevision = c.revision;
  }
  const run = c.last_run;
  $("d-raw").textContent = JSON.stringify({ position: c.position, facts: c.facts, last_run: run, notes: c.notes }, null, 2);
  renderActions();
}

// A diagram Mermaid cannot parse shows its error and source instead of Mermaid's error image,
// so the plan stays readable.
async function renderDiagrams(root) {
  const ok = [];
  for (const pre of root.querySelectorAll("pre.mermaid")) {
    const src = pre.textContent;
    try {
      await mermaid.parse(src);
      ok.push(pre);
    } catch (e) {
      const box = document.createElement("div");
      box.className = "mermaid-error";
      const msg = document.createElement("strong");
      msg.textContent = "Diagram does not parse";
      const why = document.createElement("pre");
      why.textContent = String(e?.message || e);
      const code = document.createElement("pre");
      code.textContent = src;
      box.append(msg, why, code);
      pre.replaceWith(box);
    }
  }
  if (ok.length) mermaid.run({ nodes: ok }).catch(() => {});
}

function renderActions() {
  $("d-actions").innerHTML = actionsHTML(state.card);
}

$("d-actions").addEventListener("click", async (e) => {
  const act = e.target.closest("button")?.dataset.act;
  if (!act) return;
  const id = state.selected;
  try {
    switch (act) {
      case "submit": await api("POST", `/cards/${id}/submit`); showMessage("Submitted."); break;
      case "delete":
        if (!confirm("Delete this draft? This cannot be undone.")) return;
        await api("DELETE", `/cards/${id}`);
        closeCard();
        showMessage("Deleted.");
        return;
      case "pass": case "fail": return answer(act);
      case "restart":
        if (!confirm("Restart this card in its column?")) return;
        await api("POST", `/cards/${id}/restart`); showMessage("Restarted."); break;
      case "top": case "up": case "down": await api("POST", `/cards/${id}/reorder`, { to: act }); break;
      case "refresh": break;
    }
    await refreshCard();
  } catch (err) {
    showMessage(err.message, true);
  }
});

function answer(outcome) {
  const dlg = $("dlg-answer");
  $("ans-title").textContent = `${outcome === "pass" ? "Pass" : "Fail"} ${state.card.awaiting} — ${state.card.title}`;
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
  for (const t of ["card", "edit", "log", "raw"]) $(`tab-${t}`).hidden = t !== tab;
  if (tab === "log") startLog(); else stopLog();
}

$("d-close").addEventListener("click", closeCard);
document.addEventListener("keydown", (e) => {
  if (e.key === "Escape" && !document.querySelector("dialog[open]")) closeCard();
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
      pre.textContent += msg.data.text;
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
      pre.textContent = r.content;
      $("log-status").textContent = `run ${short(r.run)} (${r.step})${r.truncated ? " — truncated" : ""}`;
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
      alert(err.message);
    }
  };
  dlg.showModal();
});

$("board-select").addEventListener("change", (e) => selectBoard(state.boards[Number(e.target.value)]));

state.tickTimer = setInterval(paintAgents, 1000);
loadBoards().catch((e) => { setConn(false, e.message); $("board").innerHTML = `<p class="message err">${esc(e.message)}</p>`; });
connectAgents();
