// Pure column vocabulary for the board header. No DOM: `ui/src/html.js` composes these strings.
import { icon } from "./icons";

// displayName turns a column id into the label the board shows (`build` → Build, `menard-lang`
// → Menard Lang) without a per-board table.
export const displayName = (id) =>
  String(id ?? "")
    .split(/[-_]/)
    .filter(Boolean)
    .map((word) => word[0].toUpperCase() + word.slice(1))
    .join(" ");

const SUB_COLUMNS = ["ready", "doing", "done", "published"];

// SUB_ICON is the shared state mark for each sub-column: the board stepper, the drawer meta
// line and any future plan header read the same map.
export const SUB_ICON = Object.freeze({
  ready: "circle",
  doing: "circle-dot",
  done: "check",
  published: "upload",
});

// occupancy is the same sum internal/httpserver/boards.go toColumn feeds to Column.Open for
// `full`: all four sub-columns count against WIP.
export const occupancy = (col) => SUB_COLUMNS.reduce((n, sub) => n + (col[sub]?.length || 0), 0);

export const wipText = (col) => `${occupancy(col)} / ${col.wip || "∞"}`;

export const fill = (col) =>
  col.wip ? Math.min(100, Math.round((occupancy(col) / col.wip) * 100)) : null;

export const ACTION_ICON = Object.freeze({
  agent: "sparkles",
  human: "hand",
  command: "terminal",
});

export const actionMark = (col) => {
  const name = ACTION_ICON[col.action];
  if (!name) return "";
  return `<span class="cact" aria-label="${col.action}">${icon(name)}</span>`;
};

export const gateSummary = (col) => {
  const gates = col.gates || [];
  return gates.length ? `gates ${gates.length}: ${gates.join(", ")}` : "no gates";
};

export const TYPE_WORD = Object.freeze({
  agent: "Agent",
  human: "Human",
  command: "Command",
  card: "Card",
  llm: "LLM",
  keep: "Keep",
  land: "Land",
  coordinator: "Coordinator",
});

export const typeWord = (type) => (Object.hasOwn(TYPE_WORD, type) ? TYPE_WORD[type] : displayName(type));

export const TYPE_ICON = Object.freeze({
  agent: "sparkles",
  human: "hand",
  command: "terminal",
  card: "list-checks",
  llm: "sparkles",
  land: "git-merge",
  coordinator: "circle-dot",
});

export const typeIcon = (type) => (Object.hasOwn(TYPE_ICON, type) ? TYPE_ICON[type] : "");

// attemptRungs mirrors internal/board/flow.go's cumulative escalation ladder: each rung takes
// max(attempts, 1) attempts and continues from the previous rung's last attempt.
export const attemptRungs = (action) => {
  const rungs = [];
  let next = 1;
  for (const r of action?.escalation || []) {
    const attempts = Math.max(r.attempts || 0, 1);
    const from = next;
    const to = next + attempts - 1;
    rungs.push({
      from,
      to,
      range: from === to ? String(from) : `${from}–${to}`,
      model: r.model || "",
      description: r.description || "",
    });
    next = to + 1;
  }
  return rungs;
};

export const actionAttempts = (action) => {
  const rungs = attemptRungs(action);
  if (rungs.length) return rungs[rungs.length - 1].to;
  return action?.attempts > 0 ? action.attempts : 1;
};
