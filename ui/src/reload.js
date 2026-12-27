// Pure board-reload selector model. `main.js` owns fetch, DOM updates and the unsaved-edit
// guard; these helpers keep `state.boards`, the selector options and fallback choice aligned
// without touching any other project's entries.
// replaceProjectBoards returns a new picker list with every entry for `project` replaced, at
// the position of its first existing entry (or appended when absent), by `boardIds` in order.
// String ids are fresh boards (frozen by default); `{id, frozen}` objects keep their status.
// Every other project's entries and relative order are untouched.
export function replaceProjectBoards(boards, project, boardIds) {
  const list = Array.isArray(boards) ? boards : [];
  const entries = (boardIds ?? []).map((board) =>
    typeof board === "string"
      ? { project, board, frozen: true }
      : { project, board: board?.id ?? "", frozen: board?.frozen !== false },
  );
  const first = list.findIndex((b) => b.project === project);
  if (first < 0) return [...list, ...entries];
  const before = list.slice(0, first).filter((b) => b.project !== project);
  const after = list.slice(first).filter((b) => b.project !== project);
  return [...before, ...entries, ...after];
}

// chooseReloadBoard picks the board to show after a reload using only `project`'s entries:
// keep the current board while it is still served, else the saved `project/board` if it is
// another remaining board, else the first remaining board, else null when none remain.
export function chooseReloadBoard(boards, { project, board, saved } = {}) {
  const entries = (Array.isArray(boards) ? boards : [])
    .filter((b) => b && b.project === project)
    .map((b) => ({ project: b.project, board: b.board }));
  if (entries.some((b) => b.board === board)) return { project, board };
  if (saved) {
    const hit = entries.find((b) => `${b.project}/${b.board}` === saved);
    if (hit) return hit;
  }
  return entries.length ? entries[0] : null;
}

