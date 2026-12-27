// Pure board-reload selector model. `main.js` owns fetch, DOM updates and the unsaved-edit
// guard; these helpers keep `state.boards`, the selector options and fallback choice aligned
// without touching any other project's entries.
import { esc } from "./html";
import { boardOptionLabel } from "./boardselect";

// replaceProjectBoards returns a new selector list with every entry for `project` replaced, at
// the position of its first existing entry (or appended when absent), by `boardIds` in order.
// Every other project's entries and relative order are untouched.
export function replaceProjectBoards(boards, project, boardIds) {
  const list = Array.isArray(boards) ? boards : [];
  const entries = (boardIds ?? []).map((board) => ({ project, board }));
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

// boardOptionsHTML renders the board selector's options from `state.boards`. Index values stay
// aligned with that array; an optional first placeholder is disabled for the empty-project
// case.
export function boardOptionsHTML(boards, placeholder = "") {
  const list = Array.isArray(boards) ? boards : [];
  const head = placeholder ? `<option value="" disabled selected>${esc(placeholder)}</option>` : "";
  return head + list.map((b, i) => `<option value="${i}">${esc(boardOptionLabel(b))}</option>`).join("");
}
