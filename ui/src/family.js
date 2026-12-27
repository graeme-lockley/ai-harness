// Pure structural family vocabulary: position text, chip labels and board-switch decisions.
// No DOM, markup or module state; `ui/src/html.js` and `main.js` consume these helpers.

const text = (v) => (v == null ? "" : String(v));

// familyWhere renders a family summary's position, prefixing its board only when it differs
// from the board the chip is rendered on. Missing fields read as "" rather than undefined.
export function familyWhere(summary, currentBoard = "") {
  const s = summary && typeof summary === "object" ? summary : {};
  const column = text(s.column);
  const sub = text(s.sub_column);
  const position = sub ? (column ? `${column} / ${sub}` : sub) : column;
  const board = text(s.board);
  if (currentBoard && board && board !== currentBoard) return position ? `${board} · ${position}` : board;
  return position;
}

// familyLabel prefers a trimmed title and falls back to the first eight id characters.
export function familyLabel(summary) {
  const s = summary && typeof summary === "object" ? summary : {};
  const title = text(s.title).trim();
  if (title) return title;
  return text(s.id).trim().slice(0, 8);
}

// familyTarget is the single decision about whether a chip navigation needs to switch board.
// Missing ids or boards make a summary unusable.
export function familyTarget(currentBoard = "", summary) {
  const s = summary && typeof summary === "object" ? summary : {};
  const id = text(s.id);
  const board = text(s.board);
  if (!id || !board) return null;
  return { id, board, switch: board !== currentBoard };
}
