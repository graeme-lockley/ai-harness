// The command palette model. Matching, ranking and row markup are pure: `main.js` only owns
// the input events and dispatch, so `bun test` can drive every result without a DOM.
import { esc, short } from "./html";

const ACTIONS = [
  { id: "focus-chat", label: "Focus chat", hint: "chat" },
  { id: "new-card", label: "New card", hint: "create a card" },
  { id: "submit", label: "Submit focused card", hint: "draft" },
  { id: "restart", label: "Restart focused card", hint: "failed" },
  { id: "delete", label: "Delete focused card", hint: "any column" },
  { id: "resize-pool", label: "Change agent slots", hint: "pool" },
  { id: "toggle-panel", label: "Toggle panel", hint: "panel" },
  { id: "files", label: "Open Files tab", hint: "files" },
  { id: "changes", label: "View Changes", hint: "diff" },
  { id: "open-report", label: "Open Report", hint: "report" },
  { id: "show-board", label: "Show board", hint: "board" },
  { id: "restart-harness", label: "Restart and rebuild harness", hint: "pull, build, restart" },
  { id: "reload-board", label: "Reload board definitions", hint: "pull and reload" },
  { id: "quick-open", label: "Quick open file", hint: "open" },
  { id: "add-project", label: "Add project from GitHub", hint: "owner/repo or URL" },
  { id: "zoom-in", label: "Zoom in", hint: "board" },
  { id: "zoom-out", label: "Zoom out", hint: "board" },
  { id: "zoom-reset", label: "Reset zoom", hint: "board" },
  { id: "zoom-fit", label: "Fit board", hint: "board" },
  { id: "toggle-navigator", label: "Toggle navigator", hint: "minimap" },
  { id: "freeze-board", label: "Freeze this board", hint: "board" },
  { id: "resume-board", label: "Resume this board", hint: "board" },
  { id: "freeze-all-boards", label: "Freeze all boards", hint: "all boards" },
  { id: "resume-all-boards", label: "Resume all boards", hint: "all boards" },
];

const textRank = (text, q) => {
  const t = String(text ?? "").toLowerCase();
  if (t.startsWith(q)) return 0;
  if (t.includes(q)) return 1;
  return -1;
};

export const cardRank = (id, card, q) => {
  const rank = textRank(card?.title, q);
  if (rank >= 0) return rank;
  const full = String(id ?? "").toLowerCase();
  const tiny = short(String(id ?? "")).toLowerCase();
  if (full.startsWith(q) || tiny.startsWith(q) || full.includes(q) || tiny.includes(q)) return 2;
  return -1;
};

const cardItem = (id, card) => {
  const where = card?.column ? (card.sub_column ? `${card.column} / ${card.sub_column}` : card.column) : "";
  const project = typeof card?.project === "string" ? card.project : "";
  const board = typeof card?.board === "string" ? card.board : "";
  const place = [project, board].filter(Boolean).join(" / ");
  const data = { id };
  if (project) data.project = project;
  if (board) data.board = board;
  return {
    id,
    kind: "card",
    label: card?.title || short(id),
    hint: [short(id), where, place].filter(Boolean).join(" · "),
    data,
  };
};

const boardItem = (b) => ({
  id: `${b.project}/${b.board}`,
  kind: "board",
  label: `${b.project} · ${b.board}`,
  hint: "board",
  data: { project: b.project, board: b.board },
});

const actionItem = (a, agents) => ({
  id: a.id,
  kind: "action",
  label: a.label,
  hint: a.id === "resize-pool" && agents?.slots != null ? `${agents.slots} slots` : a.hint,
  data: { action: a.id },
});

// paletteItems ranks card and board matches above actions. A blank query shows every card
// (the focused one first), every board and the action set.
export function paletteItems({ cards, boards, agents, focused } = {}, query = "") {
  const q = String(query ?? "").trim().toLowerCase();
  const entries = cards instanceof Map ? [...cards.entries()] : Object.entries(cards || {});
  const focusedId = typeof focused === "string" ? focused : focused?.id || null;

  if (!q) {
    const cardItems = entries.map(([id, card]) => cardItem(id, card));
    if (focusedId) cardItems.sort((a, b) => Number(b.id === focusedId) - Number(a.id === focusedId));
    return [
      ...cardItems,
      ...(boards || []).map(boardItem),
      ...ACTIONS.map((a) => actionItem(a, agents)),
    ];
  }

  const hits = [];
  let order = 0;
  for (const [id, card] of entries) {
    const rank = cardRank(id, card, q);
    if (rank >= 0) hits.push({ tier: rank, order: order++, item: cardItem(id, card) });
  }
  for (const b of boards || []) {
    const rank = textRank(`${b.project}/${b.board}`, q);
    if (rank >= 0) hits.push({ tier: rank, order: order++, item: boardItem(b) });
  }
  for (const a of ACTIONS) {
    const rank = textRank(`${a.id} ${a.label}`, q);
    if (rank >= 0) hits.push({ tier: 3 + rank, order: order++, item: actionItem(a, agents) });
  }
  hits.sort((a, b) => a.tier - b.tier || a.order - b.order);
  return hits.map((h) => h.item);
}

// actionTarget resolves the card a palette action applies to. The open drawer card only names
// the target when it is that card; otherwise the board index or short id does.
export function actionTarget({ focused = null, selected = null, card = null, index = null } = {}) {
  const id = focused || selected || null;
  if (!id) return { id: null, card: null };
  if (card && card.id === id) return { id, card };
  const title = index?.get?.(id)?.title || short(id);
  return { id, card: { title } };
}

export function paletteHTML(items, active = 0) {
  const list = items || [];
  if (!list.length) return `<div class="palette-empty">No matches</div>`;
  return list
    .map((item, i) => {
      const cls = `palette-item${i === active ? " active" : ""}`;
      const hint = item.hint ? `<span class="palette-hint">${esc(item.hint)}</span>` : "";
      const projectAttr = item.data?.project ? ` data-project="${esc(item.data.project)}"` : "";
      const boardAttr = item.data?.board ? ` data-board="${esc(item.data.board)}"` : "";
      return `<button type="button" class="${cls}" data-kind="${esc(item.kind)}" data-id="${esc(item.id)}" data-index="${i}"${projectAttr}${boardAttr} role="option" aria-selected="${i === active}"><span class="palette-label">${esc(item.label)}</span>${hint}</button>`;
    })
    .join("");
}
