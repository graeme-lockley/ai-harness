// Pure board/report view state: which work area is showing and the board scroll position
// captured when the report opens. Per-project persistence only; main.js applies it to the DOM.
export const VIEW_MODES = Object.freeze(["board", "report"]);

export const viewKey = (project) => `harness:view:${project}`;

export const defaultView = () => ({ mode: "board", scroll: { left: 0, top: 0 } });

// normalizeView keeps only the board/report mode and non-negative finite board scroll; any
// malformed record falls back to the board defaults.
export function normalizeView(view) {
  if (!view || typeof view !== "object" || Array.isArray(view)) return defaultView();
  if (!VIEW_MODES.includes(view.mode)) return defaultView();
  const scroll = view.scroll;
  if (!scroll || typeof scroll !== "object" || Array.isArray(scroll)) return defaultView();
  const left = Number(scroll.left);
  const top = Number(scroll.top);
  if (!Number.isFinite(left) || left < 0 || !Number.isFinite(top) || top < 0) return defaultView();
  return { mode: view.mode, scroll: { left, top } };
}

function scrollOf(value, fallback = { left: 0, top: 0 }) {
  if (!value || typeof value !== "object" || Array.isArray(value)) return { ...fallback };
  const left = Number(value.left);
  const top = Number(value.top);
  return {
    left: Number.isFinite(left) && left >= 0 ? left : fallback.left,
    top: Number.isFinite(top) && top >= 0 ? top : fallback.top,
  };
}

// loadView reads one project's saved view; missing or throwing storage and malformed JSON are
// harmless and yield the board defaults.
export function loadView(storage, project) {
  if (!storage) return defaultView();
  let raw;
  try {
    raw = storage.getItem(viewKey(project));
  } catch {
    return defaultView();
  }
  if (!raw) return defaultView();
  try {
    return normalizeView(JSON.parse(raw));
  } catch {
    return defaultView();
  }
}

// saveView writes the normalised view and swallows disabled or full storage.
export function saveView(storage, project, view) {
  const normal = normalizeView(view);
  if (!storage) return normal;
  try {
    storage.setItem(viewKey(project), JSON.stringify(normal));
  } catch {
    /* keep the UI responsive when storage is unavailable */
  }
  return normal;
}

// enterReport switches to the report while capturing the board's current scroll position.
export function enterReport(view, scroll = null) {
  const base = normalizeView(view);
  const position = scroll === null || scroll === undefined ? base.scroll : scrollOf(scroll, base.scroll);
  return { mode: "report", scroll: { ...position } };
}

// leaveReport returns to the board with the scroll position captured on entry.
export function leaveReport(view) {
  const base = normalizeView(view);
  return { mode: "board", scroll: { ...base.scroll } };
}

export function enterView(view, mode, scroll = null) {
  if (mode === "report") return enterReport(view, scroll);
  const base = normalizeView(view);
  const position = scroll === null || scroll === undefined ? base.scroll : scrollOf(scroll, base.scroll);
  return { mode: "board", scroll: { ...position } };
}

export const leaveView = (view) => leaveReport(view);
