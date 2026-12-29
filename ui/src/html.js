// Pure HTML builders for the board page. They take the state they need as an argument
// instead of closing over the module-level state, so `bun test` can drive them without a DOM.
import { elapsedText, timedRun } from "./elapsed";
import { seatModel, truncate as truncateSeat } from "./seats";
import { actionMark, displayName, fill, gateSummary, wipText } from "./column";
import { face, factEntries, shortBranch, subOf, truncate } from "./card";
import { icon } from "./icons";
import { familyLabel, familyWhere } from "./family";
import { WAITING_DEPS_TEXT, WAITING_FROZEN_TEXT, readyCardWaiting } from "./boardpicker";
export { WAITING_DEPS_TEXT };
import { sessionSeatLabel } from "./session";

export const esc = (s) => String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);
export const short = (id) => id.slice(0, 8);

export function where(card) {
  const p = card.position;
  return p.sub_column ? `${p.column} / ${p.sub_column}` : p.column;
}

// familyChipHTML is the shared clickable chip for face rows and the panel Family block.
export function familyChipHTML(summary, currentBoard = "", kind = "child") {
  const id = esc(summary?.id);
  const board = esc(summary?.board);
  const label = esc(familyLabel(summary));
  const position = familyWhere(summary, currentBoard);
  const small = position ? `<small>${esc(position)}</small>` : "";
  const slug = esc(kind);
  return `<a class="family-chip ${slug}" href="#card/${id}" data-id="${id}" data-board="${board}" data-kind="${slug}" title="Open ${label}"><span class="family-title">${label}</span>${small}</a>`;
}

// familyFaceHTML renders the parent and child chips on a card face in API child order.
export function familyFaceHTML(card, currentBoard = "") {
  const parent = card?.parent;
  const children = Array.isArray(card?.children) ? card.children : [];
  if (!parent && !children.length) return "";
  const chips = [];
  if (parent) chips.push(familyChipHTML(parent, currentBoard, "parent"));
  for (const child of children) chips.push(familyChipHTML(child, currentBoard, "child"));
  return `<div class="family">${chips.join("")}</div>`;
}

const blocksIndex = new WeakMap();

// depMatch resolves a declared dependency (a full id or unique prefix) against index.
export function depMatch(ref, index) {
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

export function waitingHTML(card, index) {
  const reasons = waitingReasons(card, index);
  const reason = card?.waiting_reason || "";
  if (!reasons.length && !reason) return "";
  const items = reasons.map((r) => {
    if (!r.known) return `<li class="dep wait" data-id="${esc(r.ref)}"><span class="unresolved">${esc(r.label)}</span></li>`;
    return `<li class="dep wait" data-id="${esc(r.id)}" title="${esc(r.label)} · ${esc(r.position)}">${esc(short(r.ref))} ${esc(r.label)} <small>${esc(r.position)}</small></li>`;
  }).join("");
  const reasonHTML = reason ? `<p class="dep-reason">${esc(reason)}</p>` : "";
  const listHTML = reasons.length ? `<strong>Waiting on</strong><ul>${items}</ul>` : "";
  return `<div class="deps">${reasonHTML}${listHTML}</div>`;
}

export function dependsHTML(card, index) {
  return depList("Depends on", card?.depends_on || [], index);
}

export function blocksOf(index, id) {
  return blocksIndex.get(index)?.get(id) || [];
}

export function blocksHTML(card, index) {
  return depList("Blocks", blocksOf(index, card.id), index);
}

const SEP = '<span class="sep">·</span>';
const joinBits = (bits) => bits.join(SEP);

export function factMark(entries) {
  return entries
    .map((e) => {
      if (e.kind === "branch") {
        return `<span class="fact branch">${icon("git-branch", { size: 14 })}${esc(shortBranch(e.value))}</span>`;
      }
      if (e.kind === "sha") {
        return `<span class="fact sha" title="${esc(e.value)}">${esc(String(e.value).slice(0, 7))}</span>`;
      }
      if (e.kind === "url") {
        return `<span class="fact url"><a href="${esc(e.value)}" target="_blank" rel="noopener noreferrer">${icon("link", { size: 14 })}${esc(e.host)}${esc(e.path)}</a></span>`;
      }
      return `<span class="fact kv">${esc(e.key)}: ${esc(truncate(e.value))}</span>`;
    })
    .join("");
}

// coverHTML is the inner markup of a doing card's cover: task-graph source for quiet Mermaid,
// checklist progress and the latest log line. The empty shell is collapsed by style.css.
export function coverHTML({ graph, progress, ribbon } = {}) {
  const parts = [];
  if (graph) parts.push(`<pre class="mermaid">${esc(graph)}</pre>`);
  if (progress) parts.push(`<span class="cover-progress">${esc(progress.done)} / ${esc(progress.total)}</span>`);
  if (ribbon) parts.push(`<span class="ribbon">${esc(ribbon)}</span>`);
  return parts.join("");
}

export function cardHTML(c, where, { selected, positions, now = Date.now(), board = "", columnAction, frozen } = {}) {
  const prev = positions.get(c.id);
  const moved = prev !== undefined && prev !== where;
  positions.set(c.id, where);
  const live = timedRun(c);
  const run = c.last_run;
  const sub = subOf(where);
  const f = face(c, sub, live !== null);
  const cls = ["card", `face-${f}`];
  if (f === "failed") cls.push("failed");
  else if (f === "hero") cls.push("running");
  else if (f === "awaiting") cls.push("awaiting");
  if (c.id === selected) cls.push("sel");
  if (moved) cls.push("flash");

  let meta = "";
  if (f === "compact") {
    if (sub === "doing" && run?.outcome === "unavailable") {
      meta = `<span class="state unavailable">${icon("unplug", { size: 14 })}</span><span>Waiting for model</span>`;
    } else if (c.depends_on?.length) {
      meta = `<span class="dep-count" title="${c.depends_on.length} dependencies">${icon("link", { size: 14 })}${c.depends_on.length}</span>`;
    }
  } else if (f === "hero") {
    const bits = [];
    if (run.model) bits.push(`<span class="model">${esc(run.model)}</span>`);
    bits.push(`<span class="step">${esc(displayName(run.step))}</span>`);
    bits.push(
      `<span class="elapsed" data-started-at="${esc(run.started_at)}">${esc(elapsedText(run, now))}</span>`,
    );
    if (run.attempt > 1) bits.push(`<span class="attempt" title="attempt ${run.attempt}">×${run.attempt}</span>`);
    meta = joinBits(bits);
  } else if (f === "awaiting") {
    meta = `<span class="state awaiting">${icon("hand", { size: 14 })}</span><span>${esc(displayName(c.awaiting))}</span>`;
  } else if (f === "evidence") {
    const entries = factEntries(c.facts);
    if (entries.length) {
      const state = sub === "published" ? "published" : "done";
      const stateIcon = state === "published" ? "upload" : "check";
      meta = `<span class="state ${state}">${icon(stateIcon, { size: 14 })}</span>${factMark(entries)}`;
    }
  } else {
    const bits = [`<span class="state failed">${icon("x", { size: 14 })}</span>`];
    if (run) {
      bits.push(`<span class="outcome">${esc(run.outcome)}</span>`);
      bits.push(`<span class="step">${esc(displayName(run.step))}</span>`);
    }
    if (c.attempts > 1) bits.push(`<span class="attempt" title="attempt ${c.attempts}">×${c.attempts}</span>`);
    const gems = factMark(factEntries(c.facts));
    if (gems) bits.push(gems);
    meta = joinBits(bits);
  }
  const metaHTML = meta ? `<div class="m">${meta}</div>` : "";
  const family = familyFaceHTML(c, board);
  const waitCue = readyCardWaiting({ sub, columnAction, frozen })
    ? `<div class="m cue waiting-frozen">${esc(WAITING_FROZEN_TEXT)}</div>`
    : "";
  const depsCue = sub === "ready" && c.waiting_to_start === true
    ? `<div class="m cue waiting-deps">${esc(WAITING_DEPS_TEXT)}</div>`
    : "";
  const cover = sub === "doing" ? `<div class="cover" data-id="${esc(c.id)}"></div>` : "";
  const prio = c.priority === "high" ? '<span class="prio" aria-label="high"></span>' : "";
  return `<div class="${cls.join(" ")}" data-id="${c.id}" tabindex="0"><div class="t">${prio}${esc(c.title)}</div>${metaHTML}${family}${waitCue}${depsCue}${cover}</div>`;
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
  return `<div class="sub sub-${sub}">${listHTML(cards, `${col.id}/${sub}`, { ...ctx, columnAction: col.action })}</div>`;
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
  const info = `<button class="cinfo" data-act="col-info" data-col="${esc(col.id)}" aria-haspopup="dialog" aria-expanded="false" aria-label="Column definition: ${esc(displayName(col.id))}" title="Column definition">${icon("info")}</button>`;
  return `<div class="chead" tabindex="0">${actionMark(col)}<span class="cname">${esc(displayName(col.id))}</span>${entry}${publish}<span class="cwip${col.full ? " limit" : ""}">${esc(wipText(col))}</span>${info}<div class="cstep">${steps}</div><div class="cpop" role="tooltip">${esc(bits.join(" · "))}</div></div>`;
}

export function boardHTML(b, ctx) {
  const parts = [holdingHTML("draft", b.draft, ctx)];
  for (const col of b.columns) {
    const subs = shownStates(col);
    const pct = fill(col);
    const style = pct == null ? "" : ` style="--fill: ${pct}%"`;
    parts.push(`<div class="column${col.full ? " at-limit" : ""}"${style}>
      ${columnHeadHTML(col, b)}
      ${subs.map((s) => subHTML(col, s, ctx)).join("")}
    </div>`);
  }
  if (b.stranded?.length) parts.push(holdingHTML("stranded", b.stranded, ctx));
  return parts.join("");
}

export function actionsHTML(c) {
  const inDraft = c.position.column === "draft";
  const closed = c.position.column === "closed";
  const btn = (act, name, label, cls = "") =>
    `<button data-act="${act}" class="${cls}" title="${label}" aria-label="${label}">${icon(name)}</button>`;
  const html = [];
  if (inDraft) html.push(btn("submit", "send", "Submit", "primary"));
  if (!c.running && c.last_run?.kind !== "land") html.push(btn("delete", "trash-2", "Delete card", "danger"));
  if (c.failed && !inDraft && !closed) html.push(btn("restart", "rotate-ccw", "Restart", "primary"));
  if (!closed) {
    html.push(btn("top", "chevrons-up", "Top"), btn("up", "arrow-up", "Up"), btn("down", "arrow-down", "Down"));
  }
  html.push(btn("refresh", "refresh-cw", "Refresh", "ghost"));
  html.push(
    `<button class="cinfo" data-act="progress" aria-haspopup="dialog" aria-expanded="false" aria-label="Card progress" title="Card progress">${icon("info")}</button>`,
  );
  return html.join("");
}

export function seatsHTML(agents, { index = new Map(), now = Date.now() } = {}) {
  const model = seatModel(agents, { index, now });
  const seats = model.seats
    .map((s) => {
      if (!s.held) {
        return `<button class="seat free" aria-label="slot ${s.i} free">${icon("circle")}</button>`;
      }
      const title = truncateSeat(s.title);
      const bits = [title, s.column, s.elapsed].filter(Boolean);
      const startedAt = timedRun({ last_run: index.get(s.cardId)?.last_run })?.started_at;
      const elapsed = s.elapsed
        ? `<span class="elapsed"${startedAt ? ` data-started-at="${esc(startedAt)}"` : ""}>${esc(s.elapsed)}</span>`
        : "";
      return `<button class="seat held ${esc(s.piStatus)}" data-id="${esc(s.cardId)}" data-slot="${s.i}" aria-label="${esc(bits.join(" · "))}"><span class="seat-title">${esc(title)}</span><span class="seat-where">${esc(s.column)}</span>${elapsed}</button>`;
    })
    .join("");
  const wide = model.slots <= 4 ? ' data-wide="1"' : "";
  return `<span class="seats"${wide}><span class="seats-count">${esc(model.held)} / ${esc(model.slots)}</span>${seats}<button class="pool-step" data-pool="-1" title="Remove seat" aria-label="Remove seat">−</button><button class="pool-step" data-pool="1" title="Add seat" aria-label="Add seat">+</button></span>`;
}

export function sessionSeatHTML(state = "idle", board = "") {
  const valid = state === "working" || state === "replied" ? state : "idle";
  const label = sessionSeatLabel(valid, board);
  return `<button class="session-seat ${valid}" aria-label="${label}" title="${label}">${icon("sparkles")}</button>`;
}

