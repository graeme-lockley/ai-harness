// Pure header board picker model: status cues, grouped rows, freeze/resume targets and
// payloads. `main.js` owns DOM events and state writes so this module stays DOM-free.
import { boardOptionLabel } from "./boardselect";

export const FROZEN_BANNER_TEXT = "Frozen — no new agent work starts. Command and human steps still run.";
export const WAITING_FROZEN_TEXT = "Waiting — board frozen";
export const WAITING_DEPS_TEXT = "Waiting — dependencies unpublished";

const esc = (s) =>
  String(s ?? "").replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" })[c]);

const boardObjects = (boards) =>
  Array.isArray(boards) ? boards.filter((b) => b && typeof b === "object") : [];

const normalizeBoard = (board) => ({
  project: board?.project ?? "",
  board: board?.board ?? "",
  frozen: board?.frozen !== false,
});

export function boardStatus(frozen) {
  const on = frozen === true;
  return { frozen: on, cue: on ? "⏸ Frozen" : "● Active" };
}

export function boardGroups(boards) {
  const byProject = new Map();
  for (const raw of boardObjects(boards)) {
    const b = normalizeBoard(raw);
    let group = byProject.get(b.project);
    if (!group) {
      group = { project: b.project, boards: [] };
      byProject.set(b.project, group);
    }
    group.boards.push(b);
  }
  return [...byProject.values()];
}

export function boardTriggerModel(boards, opts = {}) {
  const { project = "", board = "", placeholder = "" } = opts || {};
  const list = boardObjects(boards).map(normalizeBoard);
  if (!list.length) return { label: placeholder, status: "" };
  const hit = list.find((b) => b.project === project && b.board === board);
  if (!hit) return placeholder ? { label: placeholder, status: "" } : { label: boardOptionLabel({ project, board }), status: "" };
  return { label: boardOptionLabel(hit), status: boardStatus(hit.frozen).cue };
}

export function boardTriggerHTML(model) {
  const m = model || {};
  const status = m.status ? `<span class="board-status">${esc(m.status)}</span>` : "";
  return `<span class="board-label">${esc(m.label ?? "")}</span>${status}<span class="board-caret" aria-hidden="true">▾</span>`;
}

export function boardPopoverHTML(boards, opts = {}) {
  const { project = "", board = "", placeholder = "", busy = false } = opts || {};
  const list = boardObjects(boards);
  const disabled = busy ? " disabled" : "";
  if (!list.length) {
    return `<div class="board-row board-row-empty"><button type="button" class="board-row-select" disabled>${esc(placeholder)}</button></div>`;
  }
  const head = placeholder
    ? `<div class="board-row board-row-empty"><button type="button" class="board-row-select" disabled>${esc(placeholder)}</button></div>`
    : "";
  const sections = boardGroups(list)
    .map((group) => {
      const rows = group.boards
        .map((b) => {
          const current = b.project === project && b.board === board;
          const cue = boardStatus(b.frozen).cue;
          const action = b.frozen ? "resume" : "freeze";
          const label = b.frozen ? "Resume" : "Freeze";
          const currentClass = current ? " current" : "";
          const currentAttr = current ? ' aria-current="true"' : "";
          return `<div class="board-row${currentClass}"><button type="button" class="board-row-select${currentClass}" data-project="${esc(b.project)}" data-board="${esc(b.board)}"${currentAttr}><span class="board-row-label">${esc(boardOptionLabel(b))}</span><span class="board-status">${esc(cue)}</span></button><button type="button" class="board-row-toggle" data-action="${action}" data-project="${esc(b.project)}" data-board="${esc(b.board)}" aria-label="${label} ${esc(boardOptionLabel(b))}"${disabled}>${label}</button></div>`;
        })
        .join("");
      return `<div class="board-group" role="group" aria-label="${esc(group.project)}"><div class="board-group-head">${esc(group.project)}</div>${rows}</div>`;
    })
    .join("");
  return `${head}${sections}<div class="board-popover-footer"><button type="button" class="board-bulk" data-action="freeze-all"${disabled}>Freeze all boards</button><button type="button" class="board-bulk" data-action="resume-all"${disabled}>Resume all boards</button></div>`;
}

export function boardListFromSnapshot(snapshot) {
  const projects = Array.isArray(snapshot?.projects) ? snapshot.projects : [];
  const out = [];
  for (const p of projects) {
    if (!p || typeof p !== "object") continue;
    const boards = Array.isArray(p.boards) ? p.boards : [];
    for (const b of boards) {
      if (!b || typeof b !== "object") continue;
      out.push({ project: p.name ?? "", board: b.id ?? "", frozen: b.frozen !== false });
    }
  }
  return out;
}

export function applyFreezeResponse(boards, response) {
  const list = Array.isArray(boards) ? boards.map(normalizeBoard) : [];
  const updates = Array.isArray(response?.boards) ? response.boards : null;
  if (!updates) return list;
  return list.map((b) => {
    const hit = updates.find(
      (u) => u && typeof u === "object" && u.project === b.project && u.board === b.board && typeof u.frozen === "boolean",
    );
    return hit ? { ...b, frozen: hit.frozen } : b;
  });
}

export function applyBoardSnapshot(boards, project, board, snapshot) {
  const list = Array.isArray(boards) ? boards.map(normalizeBoard) : [];
  if (!snapshot || typeof snapshot !== "object" || typeof snapshot.frozen !== "boolean") return list;
  return list.map((b) => (b.project === project && b.board === board ? { ...b, frozen: snapshot.frozen } : b));
}

export function isBoardFrozen(boards, project, board, fallback = false) {
  const list = Array.isArray(boards) ? boards : [];
  const hit = list.find((b) => b && b.project === project && b.board === board);
  return hit && typeof hit.frozen === "boolean" ? hit.frozen : fallback;
}

export function freezeActionFor(actionId) {
  switch (actionId) {
    case "freeze-board":
    case "freeze-all-boards":
      return "freeze";
    case "resume-board":
    case "resume-all-boards":
      return "resume";
    default:
      return null;
  }
}

export function freezeTargetForAction(actionId, opts = {}) {
  const { project = "", board = "" } = opts || {};
  if (actionId === "freeze-all-boards" || actionId === "resume-all-boards") return { all: true };
  if (actionId !== "freeze-board" && actionId !== "resume-board") return null;
  if (!project || !board) return null;
  return { project, board };
}

export function freezeRequestBody(target) {
  if (!target || target.all === true) return {};
  if (target.project && target.board) return { project: target.project, board: target.board };
  return {};
}

export function readyCardWaiting(opts = {}) {
  const { sub, columnAction, frozen } = opts || {};
  return sub === "ready" && columnAction === "agent" && frozen === true;
}
