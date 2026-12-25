// Pure board-zoom model: level clamping, stepping, wheel/pointer anchoring, fit maths,
// per-project storage and control markup. `main.js` only applies the level to the DOM.
import { icon } from "./icons";

export const ZOOM_MIN = 0.5;
export const ZOOM_MAX = 1.5;
export const ZOOM_STEPS = [0.5, 0.75, 1, 1.25, 1.5];
export const BOARD = Object.freeze({ column: 296, gap: 12, pad: 16 });

export function clampZoom(z) {
  const n = Number(z);
  if (!Number.isFinite(n) || n <= 0) return 1;
  return Math.round(Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, n)) * 100) / 100;
}

export function stepZoom(z, dir) {
  const cur = clampZoom(z);
  if (dir > 0) {
    for (const s of ZOOM_STEPS) if (s > cur) return s;
    return ZOOM_MAX;
  }
  for (let i = ZOOM_STEPS.length - 1; i >= 0; i--) if (ZOOM_STEPS[i] < cur) return ZOOM_STEPS[i];
  return ZOOM_MIN;
}

export function wheelZoom(z, deltaY) {
  const cur = clampZoom(z);
  const d = Number(deltaY);
  if (!Number.isFinite(d) || d === 0) return cur;
  return clampZoom(cur * Math.exp(-d * 0.002));
}

export const contentWidth = (columns) =>
  columns * BOARD.column + Math.max(0, columns - 1) * BOARD.gap + 2 * BOARD.pad;

export const fitZoom = (viewport, columns) =>
  Math.min(1, clampZoom(viewport / contentWidth(Math.max(1, columns))));

// anchoredScroll keeps the content point under a pointer fixed across a zoom change.
// `from` is clamped so a zero/missing source level never divides by zero; callers pass the
// target level from clampZoom/step/wheel/fit (the 100%→200% test keeps the raw target).
export function anchoredScroll({ left = 0, top = 0, px = 0, py = 0, from, to } = {}) {
  const f = clampZoom(from);
  const rawTo = Number(to);
  const t = Number.isFinite(rawTo) && rawTo > 0 ? rawTo : 1;
  return {
    left: ((left + px) / f) * t - px,
    top: ((top + py) / f) * t - py,
  };
}

export const zoomKey = (project) => `harness:zoom:${project}`;

export function loadZoom(storage, project) {
  let parsed;
  try {
    parsed = JSON.parse(storage.getItem(zoomKey(project)));
  } catch {
    return 1;
  }
  if (typeof parsed === "number") return clampZoom(parsed);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return 1;
  return typeof parsed.zoom === "number" ? clampZoom(parsed.zoom) : 1;
}

export function saveZoom(storage, project, zoom) {
  const next = { zoom: clampZoom(zoom) };
  let prev;
  try {
    prev = JSON.parse(storage.getItem(zoomKey(project)));
  } catch {
    prev = null;
  }
  if (prev && typeof prev === "object" && !Array.isArray(prev) && prev.navigator && typeof prev.navigator === "object" && !Array.isArray(prev.navigator)) {
    next.navigator = { visible: prev.navigator.visible !== false };
    if (prev.navigator.pinned === true) next.navigator.pinned = true;
  }
  storage.setItem(zoomKey(project), JSON.stringify(next));
}

export const zoomPercent = (z) => `${Math.round(clampZoom(z) * 100)}%`;

export function zoomHTML(z) {
  return (
    `<button data-zoom="out" title="Zoom out" aria-label="Zoom out">${icon("minus")}</button>` +
    `<button data-zoom="reset" title="Reset zoom" aria-label="Reset zoom"><span class="zoom-level">${zoomPercent(z)}</span></button>` +
    `<button data-zoom="in" title="Zoom in" aria-label="Zoom in">${icon("plus")}</button>` +
    `<button data-zoom="fit" title="Fit board" aria-label="Fit board">${icon("maximize")}</button>`
  );
}
