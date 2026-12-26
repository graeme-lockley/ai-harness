// Pure board-flow model and view for the Report view. The board columns and removed columns
// with in-range events become one baseline row of nodes, forward transitions become ribbons
// and rework events become arcs above them. No DOM, host clock, fetch or hex colours.
import {
  tableHTML,
  formatDuration,
  formatPercent,
  formatCount,
  labelWidth,
  wrapLabel,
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
const NODE_LINE_HEIGHT = 13;
const NODE_TEXT_LEFT = 30;
const NODE_TEXT_PAD = 6;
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
function flowWidth(width) {
  if (typeof width === "number") return Number.isFinite(width) && width > 0 ? width : FLOW_WIDTH;
  if (width && typeof width === "object") {
    const nested = width.width;
    if (typeof nested === "number" && Number.isFinite(nested) && nested > 0) return nested;
  }
  return FLOW_WIDTH;
}

export function flowLayout(model, width = FLOW_WIDTH) {
  const canvasWidth = flowWidth(width);
  const count = model.nodes.length;
  const usable = Math.max(0, canvasWidth - 2 * FLOW_MARGIN_X);
  const cell = count > 0 ? usable / count : usable;
  const nodeWidth = count > 0 ? round2(Math.min(MAX_NODE_WIDTH, Math.max(MIN_NODE_WIDTH, cell * NODE_WIDTH_RATIO))) : 0;
  const textWidth = Math.max(labelWidth("M"), nodeWidth - NODE_TEXT_LEFT - NODE_TEXT_PAD);
  const wrapped = model.nodes.map((node) => wrapLabel(node.label, textWidth));
  const maxLines = Math.max(1, ...wrapped.map((lines) => lines.length));
  const nodeHeight = NODE_HEIGHT + (maxLines - 1) * NODE_LINE_HEIGHT;
  const pairs = [...model.rework].sort(
    (a, b) => model.nodes.findIndex((node) => node.id === a.from) - model.nodes.findIndex((node) => node.id === b.from) ||
      model.nodes.findIndex((node) => node.id === a.to) - model.nodes.findIndex((node) => node.id === b.to),
  );
  const maxRise = pairs.length > 0 ? ARC_RISE + (pairs.length - 1) * ARC_STEP : 0;
  const baseline = FLOW_TOP + maxRise;
  const nodes = model.nodes.map((node, index) => {
    const cx = FLOW_MARGIN_X + cell * (index + 0.5);
    const lines = wrapped[index] && wrapped[index].length ? wrapped[index] : [node.label];
    return {
      ...node,
      x: round2(cx - nodeWidth / 2),
      y: baseline,
      width: nodeWidth,
      height: nodeHeight,
      labelLines: lines,
      lines,
      cx: round2(cx),
      cy: baseline + nodeHeight / 2,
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
    height: baseline + nodeHeight + FLOW_BOTTOM,
    baseline,
    nodeWidth,
    nodeHeight,
    nodes,
    ribbons,
    arcs,
    order: [...ribbons, ...arcs],
  };
}

function flowColours(nodes) {
  const groups = new Map();
  for (const node of nodes) {
    if (!groups.has(node.type)) groups.set(node.type, []);
    groups.get(node.type).push(node);
  }
  const colours = new Map();
  for (const group of groups.values()) {
    group.forEach((node, index) => colours.set(node.id, seriesColour(node.type, index, group.length)));
  }
  return colours;
}

function medianText(ms) {
  return ms === null ? "—" : formatDuration(ms / 1000);
}

function deltaMark(info, format, x, y) {
  if (!info || info.delta === null || info.delta === 0) return "";
  const arrow = info.delta > 0 ? "↑" : "↓";
  return `<text class="flow-delta ${info.tone}" x="${round2(x)}" y="${round2(y)}" text-anchor="end">${arrow} ${esc(format(Math.abs(info.delta)))}</text>`;
}

// flowSVG renders the board-flow figure: ribbons, rework arcs above them, quiet nodes with
// metrics and compare marks, the finding aria-label and a details table of every edge.
export function flowSVG(model, width = FLOW_WIDTH) {
  const canvasWidth = flowWidth(width);
  if (model.forward.length === 0 && model.rework.length === 0) {
    return `<figure class="flow flow-empty" data-chart-measure="flow"><figcaption class="chart-title">Board flow</figcaption><svg class="flow-plot" role="img" aria-label="${esc(model.finding)}" viewBox="0 0 ${canvasWidth} 16"></svg>${emptyHTML(model.finding)}</figure>`;
  }
  const layout = flowLayout(model, canvasWidth);
  const byId = new Map(model.nodes.map((node) => [node.id, node]));
  const colours = flowColours(model.nodes);
  const ribbons = layout.ribbons
    .map((edge) => {
      const title = `${edge.from} → ${edge.to}: ${formatCount(edge.count)} (${formatPercent(edge.share)})`;
      return `<path class="flow-ribbon" d="${edge.d}" fill="${esc(colours.get(edge.from))}" fill-opacity="0.6"><title>${esc(title)}</title></path>`;
    })
    .join("");
  const arcs = layout.arcs
    .map((edge) => {
      const title = `rework ${edge.from} → ${edge.to}: ${formatCount(edge.count)} (${formatPercent(edge.share)})`;
      return `<path class="flow-rework" d="${edge.d}" fill="none" stroke="var(--rust)" stroke-width="2" stroke-linecap="round"><title>${esc(title)}</title></path>`;
    })
    .join("");
  const nodes = layout.nodes
    .map((node) => {
      const iconName = typeIcon(node.type);
      const badge = iconName ? `<g class="flow-node-icon" transform="translate(10 10)">${icon(iconName, { size: 14, cls: "flow-icon" })}</g>` : "";
      const compare = node.compare;
      const label = `${node.label} · ${typeWord(node.type)} · ${formatCount(node.entered)} entered · median ${medianText(node.medianMs)} · retry rate ${formatRate(node.retryRate)} per card`;
      const enteredY = node.height - 42;
      const medianY = node.height - 26;
      const enteredDelta = deltaMark(compare && compare.entered, formatCount, node.width - 8, enteredY);
      const medianDelta = deltaMark(compare && compare.medianMs, (value) => formatDuration(value / 1000), node.width - 8, medianY);
      const name = node.labelLines.length > 1
        ? node.labelLines.map((line, i) => `<tspan x="${NODE_TEXT_LEFT}" y="${20 + i * NODE_LINE_HEIGHT}">${esc(line)}</tspan>`).join("")
        : esc(node.label);
      return `<g id="${esc(flowAnchor(node.id))}" class="flow-node${node.removed ? " flow-node-removed" : ""}" data-flow-col="${esc(node.id)}" tabindex="0" role="button" aria-label="${esc(label)}" transform="translate(${node.x} ${node.y})"><title>${esc(label)}</title><rect class="flow-node-well" x="0" y="0" width="${node.width}" height="${node.height}" rx="10" fill="var(--well)"/>${badge}<text class="flow-node-name" x="${NODE_TEXT_LEFT}" y="20">${name}</text><text class="flow-node-figure" x="10" y="${enteredY}">${esc(formatCount(node.entered))} entered</text><text class="flow-node-figure" x="10" y="${medianY}">med ${esc(medianText(node.medianMs))}</text>${enteredDelta}${medianDelta}</g>`;
    })
    .join("");
  const total = model.forward.reduce((sum, edge) => sum + edge.count, 0) + model.rework.reduce((sum, edge) => sum + edge.count, 0);
  const edgeRows = [...model.forward, ...model.rework].map((edge) => [
    edge.kind || (model.forward.includes(edge) ? "forward" : "rework"),
    byId.get(edge.from).label,
    byId.get(edge.to).label,
    formatCount(edge.count),
    formatPercent(edge.share),
  ]);
  const table = tableHTML({
    columns: ["kind", "from", "to", "count", "share"],
    rows: [...edgeRows, ["total", "", "", formatCount(total), ""]],
    caption: "Board flow edges",
  });
  return `<figure class="flow" data-chart-measure="flow"><figcaption class="chart-title">Board flow</figcaption><p class="chart-subtitle">Forward moves and rework by board column</p><svg class="flow-plot" role="img" aria-label="${esc(model.finding)}" viewBox="0 0 ${layout.width} ${layout.height}">${ribbons}${arcs}${nodes}</svg><details class="flow-table"><summary>Edge table</summary>${table}</details></figure>`;
}
