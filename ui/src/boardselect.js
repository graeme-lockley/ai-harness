// Pure header board selector model: shared option label, option label list and width math.
// `main.js` owns the hidden mirror measurement and DOM writes so this module stays DOM-free.

export const BOARD_SELECT_MIN_PX = 120;
export const BOARD_SELECT_ARROW_PX = 24;
export const BOARD_SELECT_STATUS_PX = 72;

export function boardOptionLabel(board) {
  return `${board.project} · ${board.board}`;
}

export function boardSelectLabels(boards, placeholder = "") {
  const list = Array.isArray(boards) ? boards : [];
  const labels = list.map(boardOptionLabel);
  return placeholder ? [placeholder, ...labels] : labels;
}

export function boardSelectWidth({ widths = [], chrome = 0, min = 0 } = {}) {
  const valid = widths.filter((w) => Number.isFinite(w) && w > 0);
  const widest = valid.length ? Math.max(...valid) : 0;
  return Math.ceil(Math.max(min, widest) + chrome);
}
