// Pure board-flow model and view for the Report tab. The board columns and removed columns
// with in-range events become one baseline row of nodes, forward transitions become ribbons
// and rework events become arcs above them. No DOM, host clock, fetch or hex colours.
import {
  tableHTML,
  formatDuration,
  formatPercent,
  formatCount,
  seriesColour,
  emptyHTML,
} from "./charts";
import { displayName, typeWord, typeIcon, actionMark } from "./column";
import { esc } from "./html";
import { icon } from "./icons";
import { retriesByColumn } from "./retries";
import { timeByColumn } from "./cycletime";

const HOLDING = new Set(["draft", "stranded"]);
const SEGMENT_KEYS = Object.freeze(["queue", "working", "gate", "publish", "human"]);

function hasColumnMetadata(raw) {
  return !!(raw && typeof raw === "object" && (raw.label || raw.title || raw.action));
}

function actionType(raw) {
  const action = raw && typeof raw === "object" ? raw.action : null;
  if (typeof action === "string" && action) return action.toLowerCase();
  if (action && typeof action === "object" && typeof action.type === "string" && action.type) return action.type.toLowerCase();
  return "coordinator";
}

function hasSeq(event) {
  return event.seq !== undefined && event.seq !== null && event.seq !== "";
}

function pairKey(event) {
  const card = typeof event.card === "string" ? event.card : "";
  if (hasSeq(event)) return `${card}\u0000seq\u0000${event.seq}`;
  return `${card}\u0000at\u0000${typeof event.at === "string" ? event.at : ""}\u0000${event.from || ""}\u0000${event.to || ""}`;
}

function medianOf(segment) {
  if (!segment || typeof segment !== "object" || !segment.n) return null;
  let total = 0;
  let any = false;
  for (const key of SEGMENT_KEYS) {
    const value = segment[key];
    if (typeof value === "number" && Number.isFinite(value) && value >= 0) {
      total += value;
      any = true;
    }
  }
  return any ? total : null;
}

function deltaOf(value, before, higherIsBetter) {
  if (value === null || before === null) return { before, delta: null, tone: "neutral" };
  const delta = value - before;
  const tone = delta === 0 ? "neutral" : (delta > 0) === higherIsBetter ? "moss" : "rust";
  return { before, delta, tone };
}

function formatRate(value) {
  return Number.isFinite(value) ? String(Number(value.toFixed(2))) : "0";
}

function nodeRows(input) {
  const data = input && typeof input === "object" ? input : {};
  const retries = data.retries ? retriesByColumn(data.retries) : [];
  const cycle = data.cycle ? timeByColumn(data.cycle) : [];
  return { retries, cycle };
}

// flowAnchor is the anchor id shared by a flow node and the matching retries/time-per-column
// column wrappers so selecting a node can scroll its detail views into view.
export function flowAnchor(columnId) {
  return `flow-col-${String(columnId ?? "")}`;
}

// flowModel turns the current board columns and in-range events into flow nodes with metrics
// (entered, median time and retry rate), deduped forward edges, rework arcs and a finding.
export function flowModel({ columns = [], events = [], metrics = null, compare = null } = {}) {
  const rawColumns = Array.isArray(columns) ? columns : [];
  const list = Array.isArray(events) ? events.filter((event) => event && typeof event === "object") : [];
  const enteredHolding = new Set();
  const seenRemoved = [];
  const seenIds = new Set();
  const current = [];
  const metadata = new Map();
  for (const raw of rawColumns) {
    const id = typeof raw === "string" ? raw : raw && typeof raw === "object" && typeof raw.id === "string" ? raw.id : "";
    if (!id || id === "closed" || HOLDING.has(id)) continue;
    const removed = !!(raw && typeof raw === "object" && raw.removed);
    if (!metadata.has(id) || !removed) metadata.set(id, { raw, removed });
    if (!removed) current.push(id);
  }
  for (const event of list) {
    const kind = event.kind;
    if (kind !== "transition" && kind !== "rework") continue;
    if (typeof event.to === "string" && HOLDING.has(event.to)) enteredHolding.add(event.to);
    for (const id of [event.from, event.to]) {
      if (typeof id !== "string" || !id || id === "closed" || HOLDING.has(id) || seenIds.has(id)) continue;
      seenIds.add(id);
      const meta = metadata.get(id);
      if (meta && !meta.removed) continue;
      seenRemoved.push(id);
    }
  }

  const nodes = [];
  const byId = new Map();
  const addNode = (id, raw, removed, hasMetadata = true) => {
    if (!id || id === "closed" || byId.has(id)) return;
    let label = displayName(id);
    if (raw && typeof raw === "object") {
      if (typeof raw.label === "string" && raw.label) label = raw.label;
      else if (typeof raw.title === "string" && raw.title) label = raw.title;
      else if (removed && !hasMetadata) label = "Coordinator";
    } else if (removed && !hasMetadata) {
      label = "Coordinator";
    }
    const node = { id, label, type: actionType(raw), removed: !!removed };
    nodes.push(node);
    byId.set(id, node);
  };
  if (enteredHolding.has("draft")) addNode("draft", null, false);
  for (const id of current) {
    const meta = metadata.get(id);
    addNode(id, meta.raw, meta.removed, hasColumnMetadata(meta.raw));
  }
  for (const id of seenRemoved) {
    const meta = metadata.get(id);
    addNode(id, meta ? meta.raw : null, true, !!(meta && hasColumnMetadata(meta.raw)));
  }
  if (enteredHolding.has("stranded")) addNode("stranded", null, false);

  const reworkKeys = new Set();
  for (const event of list) {
    if (event.kind === "rework") reworkKeys.add(pairKey(event));
  }

  const forwardCounts = new Map();
  const reworkCounts = new Map();
  const order = new Map(nodes.map((node, index) => [node.id, index]));
  for (const event of list) {
    const kind = event.kind;
    const from = typeof event.from === "string" ? event.from : "";
    const to = typeof event.to === "string" ? event.to : "";
    if (!byId.has(from) || !byId.has(to)) continue;
    if (kind === "transition") {
      if (reworkKeys.has(pairKey(event))) continue;
      if (!(order.get(from) < order.get(to))) continue;
      const key = `${from}\u0000${to}`;
      forwardCounts.set(key, (forwardCounts.get(key) || 0) + 1);
    } else if (kind === "rework") {
      const key = `${from}\u0000${to}`;
      reworkCounts.set(key, (reworkCounts.get(key) || 0) + 1);
    }
  }

  const unpack = (entry) => {
    const [from, to] = entry[0].split("\u0000");
    return { from, to, count: entry[1] };
  };
  const byOrder = (a, b) => order.get(a.from) - order.get(b.from) || order.get(a.to) - order.get(b.to);
  const forward = [...forwardCounts.entries()].map(unpack).sort(byOrder);
  const rework = [...reworkCounts.entries()].map(unpack).sort(byOrder);
  const totalForward = forward.reduce((sum, edge) => sum + edge.count, 0);
  const totalRework = rework.reduce((sum, edge) => sum + edge.count, 0);
  for (const edge of forward) edge.share = totalForward > 0 ? edge.count / totalForward : 0;
  for (const edge of rework) edge.share = totalRework > 0 ? edge.count / totalRework : 0;
  const maxCount = forward.reduce((max, edge) => Math.max(max, edge.count), 0);

  const { retries, cycle } = nodeRows(metrics);
  const previous = nodeRows(compare);
  for (const node of nodes) {
    const retryRow = retries.find((row) => row.column === node.id);
    const cycleRow = cycle.find((row) => row.id === node.id);
    node.retryRate = retryRow && retryRow.totals ? retryRow.totals.rate : 0;
    node.entered = cycleRow && cycleRow.current ? cycleRow.current.n : 0;
    node.medianMs = medianOf(cycleRow && cycleRow.current);
    if (compare) {
      const previousRetry = previous.retries.find((row) => row.column === node.id);
      const previousCycle = previous.cycle.find((row) => row.id === node.id);
      const beforeRate = previousRetry && previousRetry.totals ? previousRetry.totals.rate : 0;
      const beforeEntered = previousCycle && previousCycle.current ? previousCycle.current.n : 0;
      const beforeMedian = medianOf(previousCycle && previousCycle.current);
      node.compare = {
        entered: deltaOf(node.entered, beforeEntered, true),
        medianMs: deltaOf(node.medianMs, beforeMedian, false),
        retryRate: deltaOf(node.retryRate, beforeRate, false),
      };
    } else {
      node.compare = null;
    }
  }

  let finding = "no moves in this range";
  if (totalForward + totalRework > 0) {
    const parts = [];
    const heaviest = forward.reduce((best, edge) => (!best || edge.count > best.count ? edge : best), null);
    if (heaviest) {
      parts.push(
        `${byId.get(heaviest.from).label} → ${byId.get(heaviest.to).label} is the heaviest forward edge (${formatCount(heaviest.count)} of ${formatCount(totalForward)} forward moves)`,
      );
    }
    const busiest = rework.reduce((best, edge) => (!best || edge.count > best.count ? edge : best), null);
    if (busiest) {
      parts.push(
        `${byId.get(busiest.from).label} → ${byId.get(busiest.to).label} is the busiest rework pair (${formatCount(busiest.count)} of ${formatCount(totalRework)} reworks)`,
      );
    }
    const busiestColumn = nodes.reduce((best, node) => (!best || node.retryRate > best.retryRate ? node : best), null);
    parts.push(`${busiestColumn.label} has the highest retry rate (${formatRate(busiestColumn.retryRate)} retries per card)`);
    finding = parts.join("; ");
  }

  return { nodes, forward, rework, finding, maxCount };
}

const FLOW_WIDTH = 640;
const FLOW_MARGIN_X = 18;
const FLOW_TOP = 16;
const FLOW_BOTTOM = 16;
const NODE_HEIGHT = 84;
const NODE_WIDTH_RATIO = 0.68;
const MIN_NODE_WIDTH = 48;
const MAX_NODE_WIDTH = 132;
const MIN_RIBBON = 2;
const MAX_RIBBON = 16;
const ARC_RISE = 26;
const ARC_STEP = 14;

const round2 = (value) => Math.round(value * 100) / 100;

// flowLayout places nodes evenly on one baseline and returns explicit-forward-first document
// order: closed cubic ribbons between node edges followed by rework arcs arcing above the line.
export function flowLayout(model, width = FLOW_WIDTH) {
  const canvasWidth = Number.isFinite(width) && width > 0 ? width : FLOW_WIDTH;
  const count = model.nodes.length;
  const usable = Math.max(0, canvasWidth - 2 * FLOW_MARGIN_X);
  const cell = count > 0 ? usable / count : usable;
  const nodeWidth = count > 0 ? round2(Math.min(MAX_NODE_WIDTH, Math.max(MIN_NODE_WIDTH, cell * NODE_WIDTH_RATIO))) : 0;
  const pairs = [...model.rework].sort(
    (a, b) => model.nodes.findIndex((node) => node.id === a.from) - model.nodes.findIndex((node) => node.id === b.from) ||
      model.nodes.findIndex((node) => node.id === a.to) - model.nodes.findIndex((node) => node.id === b.to),
  );
  const maxRise = pairs.length > 0 ? ARC_RISE + (pairs.length - 1) * ARC_STEP : 0;
  const baseline = FLOW_TOP + maxRise;
  const nodes = model.nodes.map((node, index) => {
    const cx = FLOW_MARGIN_X + cell * (index + 0.5);
    return {
      ...node,
      x: round2(cx - nodeWidth / 2),
      y: baseline,
      width: nodeWidth,
      height: NODE_HEIGHT,
      cx: round2(cx),
      cy: baseline + NODE_HEIGHT / 2,
    };
  });
  const byId = new Map(nodes.map((node) => [node.id, node]));
  const ribbons = model.forward.map((edge) => {
    const from = byId.get(edge.from);
    const to = byId.get(edge.to);
    const thickness = model.maxCount > 0 ? Math.max(MIN_RIBBON, (edge.count * MAX_RIBBON) / model.maxCount) : MIN_RIBBON;
    const half = thickness / 2;
    const x0 = from.x + from.width;
    const x1 = to.x;
    const y0 = from.y + from.height / 2;
    const y1 = to.y + to.height / 2;
    const mid = (x0 + x1) / 2;
    const d = [
      `M ${round2(x0)} ${round2(y0 - half)}`,
      `C ${round2(mid)} ${round2(y0 - half)} ${round2(mid)} ${round2(y1 - half)} ${round2(x1)} ${round2(y1 - half)}`,
      `L ${round2(x1)} ${round2(y1 + half)}`,
      `C ${round2(mid)} ${round2(y1 + half)} ${round2(mid)} ${round2(y0 + half)} ${round2(x0)} ${round2(y0 + half)}`,
      "Z",
    ].join(" ");
    return { ...edge, kind: "forward", width: round2(thickness), d };
  });
  const arcs = pairs.map((edge, index) => {
    const from = byId.get(edge.from);
    const to = byId.get(edge.to);
    const rise = ARC_RISE + index * ARC_STEP;
    const controlY = round2(baseline - rise);
    const x0 = from.cx;
    const x1 = to.cx;
    const c1 = round2(x0 + (x1 - x0) * 0.25);
    const c2 = round2(x0 + (x1 - x0) * 0.75);
    const d = `M ${round2(x0)} ${round2(from.y)} C ${c1} ${controlY} ${c2} ${controlY} ${round2(x1)} ${round2(to.y)}`;
    return { ...edge, kind: "rework", rise, curvature: rise, controlY, d };
  });
  return {
    width: canvasWidth,
    height: baseline + NODE_HEIGHT + FLOW_BOTTOM,
    baseline,
    nodeWidth,
    nodeHeight: NODE_HEIGHT,
    nodes,
    ribbons,
    arcs,
    order: [...ribbons, ...arcs],
  };
}
