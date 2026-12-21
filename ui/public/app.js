// Web UI for the harness API.
//
// Card markdown rule: card bodies are agent-written and agents read steerable repo content,
// so any HTML derived from markdown is sanitised with DOMPurify (see PURIFY) before it reaches
// the DOM, and Mermaid runs with securityLevel "strict". `#tab-card` is the only markdown
// sink; the raw edit textarea shows `c.file` untouched. There is no UI design document for
// this rule to live in (docs/README.md says UI presentation is outside the docs spine).
import { marked } from "https://cdn.jsdelivr.net/npm/marked@12/lib/marked.esm.js";
// Card bodies are agent-written and agents read steerable repo content, so rendered markdown
// must be sanitised before it reaches the DOM. Pinned to a major like marked and mermaid.
import DOMPurify from "https://cdn.jsdelivr.net/npm/dompurify@3/dist/purify.es.mjs";
import mermaid from "https://cdn.jsdelivr.net/npm/mermaid@10/dist/mermaid.esm.min.mjs";

// Card bodies are agent-written and agents read steerable repo content, so Mermaid must not
// wire interactive handlers (click directives) or inject HTML labels.
mermaid.initialize({ startOnLoad: false, securityLevel: "strict" });

const $ = (id) => document.getElementById(id);
const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
const short = (id) => id.slice(0, 8);
// Sanitiser policy for rendered card markdown, in one place. `class` is listed explicitly
// because the Mermaid renderer override emits `<pre class="mermaid">` and `mermaid.run`
// selects it via `#tab-card pre.mermaid`.
const PURIFY = {
  USE_PROFILES: { html: true },
  ADD_ATTR: ["class"],
  FORBID_TAGS: ["style", "form", "iframe", "object", "embed"],
  FORBID_ATTR: ["style"],
};
const wsURL = (path) => `${location.protocol === "https:" ? "wss" : "ws"}://${location.host}${path}`;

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
  logWS: null,
  positions: new Map(), // card id -> "column/sub" for flash on move
};

async function api(method, path, body) {
  const res = await fetch(`/api${path}`, {
    method,
    headers: body ? { "content-type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try { json = text ? JSON.parse(text) : null; } catch { /* plain text */ }
  if (!res.ok) {
    const e = json?.error;
    throw new Error(e ? `${e.code}: ${e.message}` : `${res.status} ${text}`);
  }
  return json;
}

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

function cardHTML(c, where) {
  const prev = state.positions.get(c.id);
  const moved = prev !== undefined && prev !== where;
  state.positions.set(c.id, where);
  const cls = ["card"];
  if (c.failed) cls.push("failed");
  else if (c.running) cls.push("running");
  else if (c.awaiting) cls.push("awaiting");
  if (c.id === state.selected) cls.push("sel");
  if (moved) cls.push("flash");
  const tags = [`<span>${short(c.id)}</span>`];
  if (c.priority === "high") tags.push(`<span class="tag high">high</span>`);
  if (c.failed) tags.push(`<span class="tag fail">failed</span>`);
  if (c.running) tags.push(`<span class="tag run">▶ ${esc(c.running)}</span>`);
  if (c.awaiting) tags.push(`<span class="tag wait">awaits ${esc(c.awaiting)}</span>`);
  if (c.attempts) tags.push(`<span class="tag">tries ${c.attempts}</span>`);
  return `<div class="${cls.join(" ")}" data-id="${c.id}"><div class="t">${esc(c.title)}</div><div class="m">${tags.join("")}</div></div>`;
}

function listHTML(cards, where) {
  return cards?.length ? cards.map((c) => cardHTML(c, where)).join("") : `<div class="empty">—</div>`;
}

function holdingHTML(name, cards) {
  return `<div class="column holding"><h2><span>${name}</span><span>${cards?.length || 0}</span></h2>${listHTML(cards, name)}</div>`;
}

function renderBoard() {
  const b = state.data;
  const parts = [holdingHTML("draft", b.draft)];
  for (const col of b.columns) {
    const subs = ["ready", "doing", "done"];
    if (col.publish !== "keep" || col.published?.length) subs.push("published");
    const count = subs.reduce((n, s) => n + (col[s]?.length || 0), 0);
    const meta = [col.action, col.wip ? `wip ${col.wip}` : "wip ∞", col.gates?.length ? `gates: ${col.gates.join(", ")}` : "", col.publish ? `publish: ${col.publish}` : ""]
      .filter(Boolean).join(" · ");
    parts.push(`<div class="column${col.full ? " full" : ""}">
      <h2><span>${esc(col.id)}${col.id === b.entry ? " ⤵" : ""}</span><span>${count}</span></h2>
      <div class="cmeta">${esc(meta)}</div>
      ${subs.map((s) => `<div class="sub"><div class="sub-name">${s}</div>${listHTML(col[s], `${col.id}/${s}`)}</div>`).join("")}
    </div>`);
  }
  parts.push(holdingHTML("closed", b.closed));
  if (b.stranded?.length) parts.push(holdingHTML("stranded", b.stranded));
  $("board").innerHTML = parts.join("");
}

$("board").addEventListener("click", (e) => {
  const el = e.target.closest(".card");
  if (el) openCard(el.dataset.id);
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

function renderAgents(a) {
  const byslot = new Map((a.running || []).map((r) => [r.slot, r]));
  const slots = [];
  for (let i = 0; i < a.slots; i++) {
    const r = byslot.get(i);
    slots.push(r
      ? `<span class="slot ${esc(r.piStatus)}" data-id="${esc(r.cardId)}" title="${esc(r.cardId)}">#${i} ${short(r.cardId || "")} ${esc(r.piStatus)}</span>`
      : `<span class="slot" title="free">#${i} free</span>`);
  }
  $("agents").innerHTML = `agents ${a.held}/${a.slots} <button class="ghost" id="resize" title="Resize pool" style="color:#fff;padding:0 4px">⚙</button> ${slots.join("")}`;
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

function where(card) {
  const p = card.position;
  return p.sub_column ? `${p.column} / ${p.sub_column}` : p.column;
}

function renderCard() {
  const c = state.card;
  $("d-title").textContent = c.title;
  const bits = [short(c.id), where(c), c.priority, `rev ${c.revision}`];
  if (c.running) bits.push(`running ${c.running}`);
  if (c.awaiting) bits.push(`awaits ${c.awaiting}`);
  if (c.failed) bits.push(`FAILED after ${c.attempts}`);
  $("d-meta").textContent = bits.join(" · ");

  const fm = Object.entries(c.fields || {}).map(([k, v]) => `<tr><td>${esc(k)}</td><td>${esc(typeof v === "string" ? v : JSON.stringify(v))}</td></tr>`);
  const facts = Object.entries(c.facts || {}).map(([k, v]) => `<tr><td>fact: ${esc(k)}</td><td><code>${esc(typeof v === "string" ? v : JSON.stringify(v))}</code></td></tr>`);
  $("tab-card").innerHTML = `<table class="fm">${fm.join("")}${facts.join("")}</table>${renderMarkdown(c.body)}`;
  renderDiagrams($("tab-card"));

  if (!state.editing) $("d-edit").value = c.file;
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

function renderMarkdown(md) {
  const renderer = new marked.Renderer();
  const code = renderer.code.bind(renderer);
  renderer.code = (src, lang, escaped) => lang === "mermaid" ? `<pre class="mermaid">${esc(src)}</pre>` : code(src, lang, escaped);
  return DOMPurify.sanitize(marked.parse(md || "", { renderer, gfm: true }), PURIFY);
}

function renderActions() {
  const c = state.card;
  const inDraft = c.position.column === "draft";
  const closed = c.position.column === "closed";
  const btn = (act, label, cls = "", on = true) => `<button data-act="${act}" class="${cls}" ${on ? "" : "disabled"}>${label}</button>`;
  const html = [];
  if (inDraft) html.push(btn("submit", "Submit", "primary"));
  if (c.awaiting) {
    html.push(btn("pass", `Pass (${esc(c.awaiting)})`, "primary"));
    html.push(btn("fail", `Fail (${esc(c.awaiting)})`, "danger"));
  }
  if (!inDraft && !closed) html.push(btn("restart", "Restart", c.failed ? "primary" : ""));
  if (!closed) {
    html.push(btn("top", "⇈ Top"), btn("up", "↑ Up"), btn("down", "↓ Down"));
  }
  html.push(btn("refresh", "⟳", "ghost"));
  $("d-actions").innerHTML = html.join("");
}

$("d-actions").addEventListener("click", async (e) => {
  const act = e.target.closest("button")?.dataset.act;
  if (!act) return;
  const id = state.selected;
  try {
    switch (act) {
      case "submit": await api("POST", `/cards/${id}/submit`); showMessage("Submitted."); break;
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
    const card = await api("PUT", `/cards/${state.selected}/content`, { content: $("d-edit").value });
    state.editing = false;
    showMessage(card?.notes?.length ? `Saved. Discarded: ${card.notes.join("; ")}` : "Saved.");
    await refreshCard();
  } catch (err) {
    showMessage(err.message, true);
  }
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

loadBoards().catch((e) => { setConn(false, e.message); $("board").innerHTML = `<p class="message err">${esc(e.message)}</p>`; });
connectAgents();
