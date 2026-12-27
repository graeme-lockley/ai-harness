// Pure Closed-tab vocabulary: the panel tab lists every closed card on demand, ranked by the
// same cardRank the palette uses. No DOM and no module state; main.js owns the wiring.
import { cardHTML } from "./html";
import { cardRank } from "./palette";

export function closedCount(board) {
  return (board?.closed || []).length;
}

export function closedRows(cards, query) {
  const list = cards || [];
  const q = String(query ?? "").trim().toLowerCase();
  if (!q) return list;
  const hits = [];
  let order = 0;
  for (const card of list) {
    const rank = cardRank(card?.id, card, q);
    if (rank >= 0) hits.push({ tier: rank, order: order++, card });
  }
  hits.sort((a, b) => a.tier - b.tier || a.order - b.order);
  return hits.map((h) => h.card);
}

export function closedShellHTML() {
  return `<div class="closed-filter-bar"><input class="closed-filter-input" type="search" placeholder="Filter closed cards" autocomplete="off" /></div>` +
    `<div class="closed-body"></div>`;
}

export function closedBodyHTML({ cards = [], query = "", selected = null, positions = new Map(), now, board = "" } = {}) {
  const rows = closedRows(cards, query);
  if (!rows.length) {
    const sentence = cards.length ? "No matches" : "No closed cards";
    return `<div class="empty">${sentence}</div>`;
  }
  return rows.map((c) => cardHTML(c, "closed", { selected, positions, now, board })).join("");
}
