// Pure board-navigator model: persistence in the shared zoom record, whole-board geometry in
// board content coordinates, and the minimap/toggle markup. `main.js` measures the DOM.
import { esc } from "./html";
import { icon } from "./icons";
import { loadZoom, zoomKey } from "./zoom";

export const NAV_SIZE = Object.freeze({ width: 200, height: 140 });

export const defaultNavigator = () => ({ visible: true, pinned: false });

export function loadNavigator(storage, project) {
  let parsed;
  try {
    parsed = JSON.parse(storage.getItem(zoomKey(project)));
  } catch {
    return defaultNavigator();
  }
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return defaultNavigator();
  const nav = parsed.navigator;
  if (!nav || typeof nav !== "object" || Array.isArray(nav) || typeof nav.visible !== "boolean") {
    return defaultNavigator();
  }
  return { visible: nav.visible, pinned: nav.pinned === true };
}

export function saveNavigator(storage, project, nav) {
  const navigator = { visible: Boolean(nav?.visible) };
  if (nav?.pinned === true) navigator.pinned = true;
  storage.setItem(
    zoomKey(project),
    JSON.stringify({
      zoom: loadZoom(storage, project),
      navigator,
    }),
  );
}

export function navigatorShown(nav, { hasData = true, wholeVisible = false } = {}) {
  if (!hasData || !nav || nav.visible !== true) return false;
  return nav.pinned === true || !wholeVisible;
}

export function toggledNavigator(nav, context) {
  if (navigatorShown(nav, context)) return { visible: false, pinned: false };
  return { visible: true, pinned: true };
}

export function contentBounds(size) {
  return {
    left: 0,
    top: 0,
    width: Math.max(0, Number(size?.width) || 0),
    height: Math.max(0, Number(size?.height) || 0),
  };
}

const finiteSize = (value) => {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? n : 0;
};

const finiteZoom = (value) => {
  const n = Number(value);
  return Number.isFinite(n) && n > 0 ? n : 1;
};

export function laidOutContent({ canvasWidth, canvasHeight, zoom, clientWidth, clientHeight } = {}) {
  const z = finiteZoom(zoom);
  const cw = finiteSize(clientWidth);
  const ch = finiteSize(clientHeight);
  return contentBounds({
    width: Math.max(cw, finiteSize(canvasWidth) * z),
    height: Math.max(ch, finiteSize(canvasHeight) * z),
  });
}

export function fitScale(content, box) {
  const cw = Number(content?.width);
  const ch = Number(content?.height);
  const bw = Number(box?.width);
  const bh = Number(box?.height);
  if (![cw, ch, bw, bh].every((n) => Number.isFinite(n) && n > 0)) return 0;
  return Math.min(bw / cw, bh / ch);
}

export function projectRect(rect, content, box) {
  const scale = fitScale(content, box);
  return {
    left: box.left + (rect.left - content.left) * scale,
    top: box.top + (rect.top - content.top) * scale,
    width: rect.width * scale,
    height: rect.height * scale,
  };
}

export function viewportRect(viewport, content, box) {
  const right = content.left + content.width;
  const bottom = content.top + content.height;
  const rawLeft = Number(viewport?.left) || 0;
  const rawTop = Number(viewport?.top) || 0;
  const rawWidth = Math.max(0, Number(viewport?.width) || 0);
  const rawHeight = Math.max(0, Number(viewport?.height) || 0);
  const left = Math.min(Math.max(rawLeft, content.left), right);
  const top = Math.min(Math.max(rawTop, content.top), bottom);
  const width = Math.max(0, Math.min(rawLeft + rawWidth, right) - left);
  const height = Math.max(0, Math.min(rawTop + rawHeight, bottom) - top);
  return projectRect({ left, top, width, height }, content, box);
}

const clampAxis = (value, max) => {
  const n = Number(value);
  if (!Number.isFinite(n) || n < 0) return 0;
  return Math.min(n, max);
};

export function clampScroll(target, content, viewport) {
  const maxLeft = Math.max(0, (Number(content?.width) || 0) - (Number(viewport?.width) || 0));
  const maxTop = Math.max(0, (Number(content?.height) || 0) - (Number(viewport?.height) || 0));
  return {
    left: clampAxis(target?.left, maxLeft),
    top: clampAxis(target?.top, maxTop),
  };
}

export function clickScroll(point, box, content, viewport) {
  const scale = fitScale(content, box);
  if (scale === 0) return { left: 0, top: 0 };
  const x = content.left + ((Number(point?.x) || 0) - box.left) / scale;
  const y = content.top + ((Number(point?.y) || 0) - box.top) / scale;
  return clampScroll(
    {
      left: x - (Number(viewport?.width) || 0) / 2,
      top: y - (Number(viewport?.height) || 0) / 2,
    },
    content,
    viewport,
  );
}

export function dragScroll(delta, box, content, viewport, current) {
  const scale = fitScale(content, box);
  if (scale === 0) return clampScroll(current, content, viewport);
  const dx = Number(delta?.x) || 0;
  const dy = Number(delta?.y) || 0;
  return clampScroll(
    {
      left: (Number(current?.left) || 0) + dx / scale,
      top: (Number(current?.top) || 0) + dy / scale,
    },
    content,
    viewport,
  );
}

export function panBy(dir, current, viewport, content, step = 0.5) {
  const width = Number(viewport?.width) || 0;
  const height = Number(viewport?.height) || 0;
  const left = Number(current?.left) || 0;
  const top = Number(current?.top) || 0;
  switch (dir) {
    case "right":
      return clampScroll({ left: left + width * step, top }, content, viewport);
    case "left":
      return clampScroll({ left: left - width * step, top }, content, viewport);
    case "down":
      return clampScroll({ left, top: top + height * step }, content, viewport);
    case "up":
      return clampScroll({ left, top: top - height * step }, content, viewport);
    default:
      return clampScroll({ left, top }, content, viewport);
  }
}

export function wholeBoardVisible(content, viewport, epsilon = 1) {
  return (
    (Number(content?.width) || 0) <= (Number(viewport?.width) || 0) + epsilon &&
    (Number(content?.height) || 0) <= (Number(viewport?.height) || 0) + epsilon
  );
}

export function markClass(className) {
  const parts = String(className ?? "").split(/\s+/);
  if (parts.includes("failed")) return "failed";
  if (parts.includes("awaiting")) return "awaiting";
  if (parts.includes("running")) return "running";
  return "";
}

const rectAttrs = (rect) =>
  `x="${rect.left}" y="${rect.top}" width="${rect.width}" height="${rect.height}"`;

export function navigatorSVG({ columns = [], cards = [], content, box, viewport }) {
  const columnRects = columns
    .map((col) => {
      const cls = col.holding ? "nav-col holding" : "nav-col";
      const r = projectRect(col.rect, content, box);
      return `<rect class="${cls}" data-col="${esc(col.id)}" ${rectAttrs(r)}/>`;
    })
    .join("");
  const cardRects = cards
    .map((card) => {
      const state = markClass(card.classes);
      const cls = state ? `nav-card ${state}` : "nav-card";
      const r = projectRect(card.rect, content, box);
      const mark = {
        left: r.left,
        top: r.top,
        width: Math.max(1, r.width),
        height: Math.max(1, r.height),
      };
      return `<rect class="${cls}" data-id="${esc(card.id)}" ${rectAttrs(mark)}/>`;
    })
    .join("");
  const view = viewportRect(viewport, content, box);
  return (
    `<svg xmlns="http://www.w3.org/2000/svg" class="nav-map" viewBox="0 0 ${box.width} ${box.height}">` +
    `${columnRects}${cardRects}<rect class="nav-viewport" ${rectAttrs(view)}/></svg>`
  );
}

export function navigatorToggleHTML(visible) {
  const label = visible ? "Hide navigator" : "Show navigator";
  return (
    `<button data-nav="toggle" title="${label}" aria-label="${label}" aria-pressed="${visible ? "true" : "false"}">` +
    `${icon("map")}</button>`
  );
}
