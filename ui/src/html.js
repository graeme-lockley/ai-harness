// Pure HTML builders for the board page. They take the state they need as an argument
// instead of closing over the module-level state, so `bun test` can drive them without a DOM.
import { seatModel, truncate } from "./seats";
import { actionMark, displayName, fill, gateSummary, wipText } from "./column";
import { icon } from "./icons";

export const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
export const short = (id) => id.slice(0, 8);

export function where(card) {
  const p = card.position;
  return p.sub_column ? `${p.column} / ${p.sub_column}` : p.column;
}

export function metaBits(card) {
  const bits = [short(card.id), where(card), card.priority, `rev ${card.revision}`];
  if (card.running) bits.push(`running ${card.running}`);
  if (card.awaiting) bits.push(`awaits ${card.awaiting}`);
  if (card.failed) bits.push(`FAILED after ${card.attempts}`);
  return bits.join(" · ");
}

const blocksIndex = new WeakMap();

// depMatch resolves a declared dependency (a full id or unique prefix) against index.
function depMatch(ref, index) {
  if (index.has(ref)) return [ref, index.get(ref)];
  const hits = [];
  for (const [id, entry] of index) if (id.startsWith(ref)) hits.push([id, entry]);
  return hits.length === 1 ? hits[0] : [null, null];
}

// depIndex maps every card on a board, holding columns included, to its title, position and
// whether it is closed, and remembers the reverse blocks edges for blocksHTML. Board cards carry
// no position; their place is the list they sit in.
export function depIndex(board) {
  const index = new Map();
  const cards = [];
  const add = (list, column, sub_column) => {
    for (const c of list || []) {
      cards.push(c);
      index.set(c.id, { title: c.title, position: where({ position: { column, sub_column } }), closed: column === "closed" });
    }
  };
  for (const col of board.columns || []) for (const sub of ["ready", "doing", "done", "published"]) add(col[sub], col.id, sub);
  add(board.draft, "draft");
  add(board.closed, "closed");
  add(board.stranded, "stranded");
  const blocks = new Map();
  for (const c of cards) {
    for (const ref of c.depends_on || []) {
      const [id] = depMatch(ref, index);
      if (!id) continue;
      const list = blocks.get(id) || [];
      if (!list.includes(c.id)) list.push(c.id);
      blocks.set(id, list);
    }
  }
  blocksIndex.set(index, blocks);
  return index;
}

function depChip(ref, index) {
  const [, d] = depMatch(ref, index);
  const cls = d?.closed ? "dep ok" : "dep wait";
  const title = d ? `${d.title} · ${d.position}` : `unknown ${ref}`;
  return `<span class="${cls}" data-dep="${esc(ref)}" title="${esc(title)}">${esc(short(ref))}</span>`;
}

function depItem(ref, index) {
  const [id, d] = depMatch(ref, index);
  if (!d) return `<li class="dep wait" data-id="${esc(ref)}"><span class="unresolved">unknown</span> ${esc(short(ref))}</li>`;
  const cls = d.closed ? "dep ok" : "dep wait";
  return `<li class="${cls}" data-id="${esc(id)}" title="${esc(d.title)} · ${esc(d.position)}">${esc(short(ref))} ${esc(d.title)} <small>${esc(d.position)}</small></li>`;
}

function depList(title, ids, index) {
  if (!ids?.length) return "";
  return `<div class="deps"><strong>${title}</strong><ul>${ids.map((ref) => depItem(ref, index)).join("")}</ul></div>`;
}

// waitingReasons resolves each waiting_on ref against the board index into data, not markup.
// A ref that matches no card (or is ambiguous) is unknown; a resolved card without a title
// falls back to its short id.
export function waitingReasons(card, index) {
  return (card?.waiting_on || []).map((ref) => {
    const [id, d] = depMatch(ref, index);
    if (!d) return { ref, id: null, label: `unknown: ${short(ref)}`, position: "", known: false };
    return { ref, id, label: d.title || short(id), position: d.position, known: true };
  });
}

export function waitTagHTML(card, index) {
  const reasons = waitingReasons(card, index);
  if (!reasons.length) return "";
  const full = reasons.map((r) => (r.known ? `${r.label} · ${r.position}` : r.label)).join("; ");
  const rest = reasons.length > 1 ? ` +${reasons.length - 1}` : "";
  return `<span class="tag wait" tabindex="0" title="waiting on: ${esc(full)}">wait ${reasons.length} · ${esc(reasons[0].label)}${rest}<span class="wait-full">waiting on: ${esc(full)}</span></span>`;
}

export function waitingHTML(card, index) {
  const reasons = waitingReasons(card, index);
  if (!reasons.length) return "";
  const items = reasons.map((r) => {
    if (!r.known) return `<li class="dep wait" data-id="${esc(r.ref)}"><span class="unresolved">${esc(r.label)}</span></li>`;
    return `<li class="dep wait" data-id="${esc(r.id)}" title="${esc(r.label)} · ${esc(r.position)}">${esc(short(r.ref))} ${esc(r.label)} <small>${esc(r.position)}</small></li>`;
  }).join("");
  return `<div class="deps"><strong>Waiting on</strong><ul>${items}</ul></div>`;
}

export function dependsHTML(card, index) {
  return depList("Depends on", card?.depends_on || [], index);
}

export function blocksHTML(card, index) {
  const blocks = blocksIndex.get(index);
  return depList("Blocks", blocks?.get(card.id) || [], index);
}

export function cardHTML(c, where, { selected, positions, index = new Map() }) {
  const prev = positions.get(c.id);
  const moved = prev !== undefined && prev !== where;
  positions.set(c.id, where);
  const cls = ["card"];
  if (c.failed) cls.push("failed");
  else if (c.running) cls.push("running");
  else if (c.awaiting) cls.push("awaiting");
  if (c.id === selected) cls.push("sel");
  if (moved) cls.push("flash");
  const tags = [`<span>${short(c.id)}</span>`];
  if (c.priority === "high") tags.push(`<span class="tag high">high</span>`);
  if (c.failed) tags.push(`<span class="tag fail">failed</span>`);
  if (c.running) tags.push(`<span class="tag run">▶ ${esc(c.running)}</span>`);
  if (c.awaiting) tags.push(`<span class="tag wait">awaits ${esc(c.awaiting)}</span>`);
  const waiting = waitTagHTML(c, index);
  if (waiting) tags.push(waiting);
  for (const ref of c.depends_on || []) tags.push(depChip(ref, index));
  if (c.attempts) tags.push(`<span class="tag">tries ${c.attempts}</span>`);
  return `<div class="${cls.join(" ")}" data-id="${c.id}"><div class="t">${esc(c.title)}</div><div class="m">${tags.join("")}</div></div>`;
}

// The per-state icon table. The header stepper carries the icons and counts; the body shows
// only non-empty groups, in flow order, with their per-state left rail.
const SUB_STATES = {
  ready: { icon: "circle" },
  doing: { icon: "circle-dot" },
  done: { icon: "check" },
  published: { icon: "upload" },
};

function shownStates(col) {
  const subs = ["ready", "doing", "done"];
  if (col.publish !== "keep" || col.published?.length) subs.push("published");
  return subs;
}

export function subHTML(col, sub, ctx) {
  const cards = col[sub] || [];
  if (!cards.length) return "";
  return `<div class="sub sub-${sub}">${listHTML(cards, `${col.id}/${sub}`, ctx)}</div>`;
}

export function listHTML(cards, where, ctx, empty = "nothing here") {
  return cards?.length ? cards.map((c) => cardHTML(c, where, ctx)).join("") : `<div class="empty">${empty}</div>`;
}

export function holdingHTML(name, cards, ctx) {
  return `<div class="column holding"><h2><span>${name}</span><span>${cards?.length || 0}</span></h2>${listHTML(cards, name, ctx)}</div>`;
}

function columnHeadHTML(col, board) {
  const entry = col.id === board.entry ? `<span class="centry" aria-label="entry">${icon("log-in")}</span>` : "";
  const publish = col.publish === "land" ? `<span class="cpub" aria-label="land">${icon("git-merge")}</span>` : "";
  const steps = shownStates(col)
    .map((sub) => {
      const count = col[sub]?.length || 0;
      return `<span class="step step-${sub}" title="${sub} ${count}">${icon(SUB_STATES[sub].icon)}<span class="step-count">${count}</span></span>`;
    })
    .join("");
  const bits = [col.action, col.wip ? `wip ${col.wip}` : "wip ∞", gateSummary(col), col.publish ? `publish: ${col.publish}` : ""].filter(Boolean);
  return `<div class="chead" tabindex="0">${actionMark(col)}<span class="cname">${esc(displayName(col.id))}</span>${entry}${publish}<span class="cwip${col.full ? " limit" : ""}">${esc(wipText(col))}</span><div class="cstep">${steps}</div><div class="cpop" role="tooltip">${esc(bits.join(" · "))}</div></div>`;
}

export function boardHTML(b, ctx) {
  const indexed = { ...ctx, index: ctx.index || depIndex(b) };
  const parts = [holdingHTML("draft", b.draft, indexed)];
  for (const col of b.columns) {
    const subs = shownStates(col);
    const pct = fill(col);
    const style = pct == null ? "" : ` style="--fill: ${pct}%"`;
    parts.push(`<div class="column${col.full ? " at-limit" : ""}"${style}>
      ${columnHeadHTML(col, b)}
      ${subs.map((s) => subHTML(col, s, indexed)).join("")}
    </div>`);
  }
  parts.push(holdingHTML("closed", b.closed, indexed));
  if (b.stranded?.length) parts.push(holdingHTML("stranded", b.stranded, indexed));
  return parts.join("");
}

export function actionsHTML(c) {
  const inDraft = c.position.column === "draft";
  const closed = c.position.column === "closed";
  const btn = (act, label, cls = "") => `<button data-act="${act}" class="${cls}">${label}</button>`;
  const html = [];
  if (inDraft) {
    html.push(btn("submit", "Submit", "primary"));
    html.push(btn("delete", "Delete", "danger"));
  }
  if (c.awaiting) {
    html.push(btn("pass", `Pass (${esc(c.awaiting)})`, "primary"));
    html.push(btn("fail", `Fail (${esc(c.awaiting)})`, "danger"));
  }
  if (c.failed && !inDraft && !closed) html.push(btn("restart", "Restart", "primary"));
  if (!closed) {
    html.push(btn("top", "⇈ Top"), btn("up", "↑ Up"), btn("down", "↓ Down"));
  }
  html.push(btn("refresh", "⟳", "ghost"));
  return html.join("");
}

export function seatsHTML(agents, { index = new Map(), now = Date.now() } = {}) {
  const model = seatModel(agents, { index, now });
  const seats = model.seats
    .map((s) => {
      if (!s.held) {
        return `<button class="seat free" aria-label="slot ${s.i} free">${icon("circle")}</button>`;
      }
      const title = truncate(s.title);
      const bits = [title, s.column, s.elapsed].filter(Boolean);
      const elapsed = s.elapsed ? `<span class="elapsed">${esc(s.elapsed)}</span>` : "";
      return `<button class="seat held ${esc(s.piStatus)}" data-id="${esc(s.cardId)}" title="${esc(bits.join(" · "))}"><span class="seat-title">${esc(title)}</span><span class="seat-where">${esc(s.column)}</span>${elapsed}</button>`;
    })
    .join("");
  const wide = model.slots <= 4 ? ' data-wide="1"' : "";
  return `<span class="seats"${wide}><span class="seats-count">${esc(model.held)} / ${esc(model.slots)}</span>${seats}<button class="pool-step" data-pool="-1" title="Remove seat" aria-label="Remove seat">−</button><button class="pool-step" data-pool="1" title="Add seat" aria-label="Add seat">+</button></span>`;
}
