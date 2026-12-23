// Pure dependency-edge and SVG geometry for the board overlay. No DOM and no measurement:
// main.js measures rects and hands them in overlay coordinates, tests drive the same functions.
import { blocksOf, depIndex, depMatch, esc, short } from "./html";

const SUBS = ["ready", "doing", "done", "published"];

function findCard(board, id) {
  for (const col of board?.columns || []) {
    for (const sub of SUBS) {
      const card = (col[sub] || []).find((c) => c.id === id);
      if (card) return card;
    }
  }
  for (const list of [board?.draft, board?.closed, board?.stranded]) {
    const card = (list || []).find((c) => c.id === id);
    if (card) return card;
  }
  return null;
}

// threadEdges returns the focus card's declared dependencies and the cards that depend on it.
// satisfied is the dependency's closed state, so pine means "satisfied" for both directions.
export function threadEdges(board, focusId) {
  const index = depIndex(board);
  const focus = findCard(board, focusId);
  if (!focus) return [];
  const edges = [];
  const seen = new Set();
  for (const ref of focus.depends_on || []) {
    const [id, entry] = depMatch(ref, index);
    const key = id ?? `ref:${ref}`;
    if (seen.has(key)) continue;
    seen.add(key);
    edges.push({
      kind: "depends",
      ref,
      id,
      title: entry ? `${entry.title} · ${entry.position}` : `unknown ${short(ref)}`,
      satisfied: entry?.closed === true,
    });
  }
  const focusClosed = index.get(focusId)?.closed === true;
  for (const blockerId of blocksOf(index, focusId)) {
    const blocker = index.get(blockerId);
    edges.push({
      kind: "blocks",
      ref: blockerId,
      id: blockerId,
      title: `${blocker.title} · ${blocker.position}`,
      satisfied: focusClosed,
    });
  }
  return edges;
}

// overlayRect maps a viewport-space rect into the board's scrolled coordinate space, so
// threads are drawn where the cards actually are, regardless of scrollLeft/scrollTop.
export function overlayRect(r, origin, scroll) {
  return {
    left: r.left - origin.left + scroll.left,
    top: r.top - origin.top + scroll.top,
    width: r.width,
    height: r.height,
  };
}

// anchors picks the facing edge midpoints: left/right when the cards are more side-by-side
// than stacked, otherwise bottom/top.
export function anchors(a, b) {
  const ax = a.left + a.width / 2;
  const ay = a.top + a.height / 2;
  const bx = b.left + b.width / 2;
  const by = b.top + b.height / 2;
  if (Math.abs(bx - ax) >= Math.abs(by - ay)) {
    return ax <= bx
      ? [{ x: a.left + a.width, y: ay }, { x: b.left, y: by }]
      : [{ x: a.left, y: ay }, { x: b.left + b.width, y: by }];
  }
  return ay <= by
    ? [{ x: ax, y: a.top + a.height }, { x: bx, y: b.top }]
    : [{ x: ax, y: a.top }, { x: bx, y: b.top + b.height }];
}

// threadPath draws a horizontal cubic between two anchor points, clamped so short and long
// gaps both stay readable.
export function threadPath(a, b) {
  const offset = Math.max(24, Math.min(80, Math.abs(b.x - a.x) / 2));
  const dir = b.x >= a.x ? 1 : -1;
  const c1 = a.x + dir * offset;
  const c2 = b.x - dir * offset;
  return `M ${a.x} ${a.y} C ${c1} ${a.y} ${c2} ${b.y} ${b.x} ${b.y}`;
}

// threadsSVG renders visible edges as bezier paths and everything else as stacked end-caps on
// the focus card's right edge, each carrying its label in an SVG title.
export function threadsSVG(edges, focus, rects) {
  if (!edges.length) return "";
  const cls = (e) => (e.satisfied ? "pine" : "ochre");
  const visible = (e) => e.id != null && rects.has(e.id);
  const endCount = edges.filter((e) => !visible(e)).length;
  const x = focus.left + focus.width;
  const midY = focus.top + focus.height / 2;
  let endIndex = 0;
  return edges
    .map((e) => {
      if (visible(e)) {
        const [a, b] = anchors(focus, rects.get(e.id));
        return `<path class="thread ${cls(e)}" d="${threadPath(a, b)}"/>`;
      }
      const y = midY + (endIndex - (endCount - 1) / 2) * 8;
      endIndex += 1;
      return `<g class="endcap ${cls(e)}"><title>${esc(e.title)}</title><path d="M ${x} ${y} L ${x + 12} ${y}"/><circle cx="${x + 12}" cy="${y}" r="2.5"/></g>`;
    })
    .join("");
}
