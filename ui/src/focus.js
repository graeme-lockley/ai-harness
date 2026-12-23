// Board focus traversal. Pure over the board snapshot so j/k/h/l clamping is proved without a
// DOM; `main.js` only applies the `.card.focus` class and scrolls the element into view.

export function boardCards(board) {
  const out = [];
  const add = (list, column, sub_column) => {
    for (const c of list || []) out.push({ id: c.id, title: c.title, column, sub_column });
  };
  add(board?.draft, "draft", null);
  for (const col of board?.columns || []) {
    for (const sub of ["ready", "doing", "done", "published"]) add(col[sub], col.id, sub);
  }
  add(board?.closed, "closed", null);
  add(board?.stranded, "stranded", null);
  return out;
}

export function columnOrder(board) {
  return (board?.columns || []).map((col) => col.id);
}

export function moveFocus(cards, { column = null, cardId = null } = {}, dir) {
  const list = (cards || []).filter((c) => c.column === column);
  if (!list.length) return { column, cardId };
  const at = list.findIndex((c) => c.id === cardId);
  const next = at < 0 ? (dir > 0 ? 0 : list.length - 1) : Math.min(list.length - 1, Math.max(0, at + dir));
  return { column, cardId: list[next].id };
}

export function moveColumn(board, columnId, dir) {
  const order = columnOrder(board);
  if (!order.length) return columnId;
  const at = order.indexOf(columnId);
  if (at < 0) return dir > 0 ? order[0] : order[order.length - 1];
  return order[Math.min(order.length - 1, Math.max(0, at + dir))];
}
