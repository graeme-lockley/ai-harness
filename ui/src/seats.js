// Agent pool rules: which seat holds which card, what a seat says and how the stepper moves.
// Pure functions with an explicit clock and board index so `bun test` drives the header
// without a DOM.
import { runElapsedText } from "./elapsed";

const shortId = (id) => String(id ?? "").slice(0, 8);

export function truncate(s, n = 28) {
  const str = String(s ?? "");
  return str.length > n ? `${str.slice(0, n)}…` : str;
}

export function cardIndex(board) {
  const index = new Map();
  const add = (list, column, sub_column) => {
    for (const c of list || []) {
      index.set(c.id, { title: c.title, column, sub_column, last_run: c.last_run ?? null });
    }
  };
  for (const col of board?.columns || []) {
    for (const sub of ["ready", "doing", "done", "published"]) add(col[sub], col.id, sub);
  }
  add(board?.draft, "draft", null);
  add(board?.closed, "closed", null);
  add(board?.stranded, "stranded", null);
  return index;
}

export function seatCardSummary(card) {
  return {
    title: card?.title || "",
    column: card?.position?.column || "",
    sub_column: card?.position?.sub_column ?? null,
    last_run: card?.last_run ?? null,
  };
}

export function mergeSeatIndex(index = new Map(), summaries = new Map()) {
  const merged = new Map(index);
  for (const [id, summary] of summaries) if (!merged.has(id)) merged.set(id, summary);
  return merged;
}

export function seatModel(agents, { index = new Map(), now = Date.now() } = {}) {
  const a = agents || {};
  const byslot = new Map((a.running || []).map((r) => [r.slot, r]));
  const slots = Math.max(0, a.slots || 0);
  const seats = [];
  let heldCount = 0;
  for (let i = 0; i < slots; i++) {
    const r = byslot.get(i);
    if (!r) {
      seats.push({ i, cardId: null, piStatus: null, title: "", column: "", elapsed: null, held: false });
      continue;
    }
    heldCount++;
    const d = index.get(r.cardId);
    const title = d?.title || shortId(r.cardId);
    const column = d ? (d.sub_column ? `${d.column} / ${d.sub_column}` : d.column) : "";
    const elapsed = runElapsedText(d?.last_run, now);
    seats.push({ i, cardId: r.cardId, piStatus: r.piStatus, title, column, elapsed, held: true });
  }
  return { held: a.held ?? heldCount, slots, seats };
}

export function poolStep(slots, delta, { max = 64 } = {}) {
  const n = Math.min(max, Math.max(0, slots + delta));
  return n === slots ? null : n;
}

// seatTarget resolves a card detail's owning project/board against the currently selected pair.
// Cards without an owning project or board cannot be opened by switching boards.
export function seatTarget(current, card) {
  const project = card?.project?.name;
  const board = card?.board;
  if (!project || !board) return null;
  const target = { project, board };
  return { switch: !(current?.project === project && current?.board === board), target };
}
