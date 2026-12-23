// Pure panel-chrome model: open/closed, width clamping and per-project persistence.
// `main.js` only applies these values to the DOM and never decides the rule itself.
export const panelKey = (project) => `harness:panel:${project}`;

// clampWidth keeps the panel between 360px and 60% of the viewport; a degenerate
// viewport (zero, missing, unparsable) still yields the 360px floor.
export function clampWidth(w, viewport) {
  const cap = Math.floor((Number(viewport) || 0) * 0.6);
  return Math.max(360, Math.min(Number(w) || 0, cap));
}

export const defaultPanel = () => ({ open: false, width: null, tabIds: [], active: null });

export function loadPanel(storage, project) {
  let parsed;
  try {
    parsed = JSON.parse(storage.getItem(panelKey(project)));
  } catch {
    return defaultPanel();
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return defaultPanel();
  return {
    open: Boolean(parsed.open),
    width: parsed.width ?? null,
    tabIds: Array.isArray(parsed.tabIds) ? parsed.tabIds : [],
    active: parsed.active ?? null,
  };
}

export function savePanel(storage, project, panel) {
  storage.setItem(panelKey(project), JSON.stringify(panel));
}
