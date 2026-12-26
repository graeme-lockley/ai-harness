// Pure cycle-time model for the Report view: normalises report history into UTC ranges,
// computes nearest-rank percentiles, partitions lead time across board columns and builds
// scatter points and the p50 delivery headline. No DOM, host clock, fetch or hex colours.
import {
  chartFrame,
  crossesYear,
  emptyHTML,
  estimateColour,
  formatDate,
  formatDuration,
  horizontalStackedBars,
  labelWidth,
  linearScale,
  plotHTML,
  referenceLine,
  scatter,
  seriesColour,
  tableHTML,
  timeScale,
} from "./charts";
import { displayName } from "./column";
import { esc } from "./html";
import { cardRetries } from "./retries";
import { flowAnchor } from "./flow";

const DAY_MS = 86400000;
const MIN_COMPARE_N = 5;
const DASH = "—";
const HOLDING_COLUMNS = new Set(["draft", "closed", "stranded"]);
const SEGMENT_KEYS = Object.freeze(["queue", "working", "gate", "publish", "human"]);
const ISO_DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;
const PERCENTILE_KEYS = Object.freeze(["p50", "p85", "p95"]);
const SEGMENT_LABELS = Object.freeze({
  queue: "Queueing",
  working: "Working",
  gate: "Gates",
  publish: "Publish",
  human: "Human wait",
});
const SCATTER_LEFT = 44;
const SCATTER_TOP = 14;
const SCATTER_PLOT_WIDTH = 520;
const SCATTER_PLOT_HEIGHT = 168;
const SCATTER_WIDTH = SCATTER_LEFT + SCATTER_PLOT_WIDTH;
const SCATTER_HEIGHT = SCATTER_TOP + SCATTER_PLOT_HEIGHT + 28;
const TIME_LEFT = 8;
const TIME_LABEL_WIDTH = 76;
const TIME_PLOT_WIDTH = 516;
const TIME_TOP = 8;
const TIME_ROW_HEIGHT = 18;
const TIME_ROW_GAP = 8;
const TIME_WIDTH = TIME_LEFT + TIME_LABEL_WIDTH + TIME_PLOT_WIDTH;

function finiteWidth(value) {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : null;
}

function scatterWidth(widths) {
  const direct = finiteWidth(widths);
  if (direct !== null) return direct;
  if (widths && typeof widths === "object") {
    return finiteWidth(widths["cycle-scatter"]) ?? finiteWidth(widths.cycleScatter) ?? finiteWidth(widths.width);
  }
  return null;
}

function msOf(value) {
  if (typeof value === "number") return Number.isFinite(value) ? value : NaN;
  if (value instanceof Date) return value.getTime();
  if (typeof value === "string" && value.trim()) {
    const ms = Date.parse(value);
    return Number.isFinite(ms) ? ms : NaN;
  }
  return NaN;
}

function text(value) {
  if (typeof value === "string") return value;
  if (value === undefined || value === null) return "";
  return String(value);
}

function utcDayStart(value) {
  if (typeof value === "string") {
    const match = ISO_DAY_RE.exec(value.trim());
    if (match) {
      const year = Number(match[1]);
      const month = Number(match[2]);
      const day = Number(match[3]);
      const ms = Date.UTC(year, month - 1, day);
      const d = new Date(ms);
      if (d.getUTCFullYear() === year && d.getUTCMonth() === month - 1 && d.getUTCDate() === day) return ms;
      return null;
    }
  }
  const ms = msOf(value);
  if (!Number.isFinite(ms)) return null;
  const d = new Date(ms);
  if (!Number.isFinite(d.getTime())) return null;
  return Date.UTC(d.getUTCFullYear(), d.getUTCMonth(), d.getUTCDate());
}

function dayKey(ms) {
  const d = new Date(ms);
  const pad = (n) => String(n).padStart(2, "0");
  return `${d.getUTCFullYear()}-${pad(d.getUTCMonth() + 1)}-${pad(d.getUTCDate())}`;
}

function makeRange(fromMs, toMs) {
  const days = Math.max(1, Math.round((toMs - fromMs + 1) / DAY_MS));
  return { from: new Date(fromMs).toISOString(), to: new Date(toMs).toISOString(), fromMs, toMs, days };
}

function parseCycleRange(candidate) {
  if (!candidate || typeof candidate !== "object") return null;
  const rawFrom = candidate.from;
  const rawTo = candidate.to;
  let fromMs = null;
  let toMs = null;
  if (typeof rawFrom === "number" && typeof rawTo === "number" && Number.isFinite(rawFrom) && Number.isFinite(rawTo) && rawTo > rawFrom) {
    const fromDay = utcDayStart(rawFrom);
    const toDay = utcDayStart(rawTo - 1);
    if (fromDay !== null && toDay !== null && toDay >= fromDay) {
      fromMs = fromDay;
      toMs = toDay + DAY_MS - 1;
    }
  } else {
    const fromDay = utcDayStart(rawFrom);
    const toDay = utcDayStart(rawTo);
    if (fromDay !== null && toDay !== null && toDay >= fromDay) {
      fromMs = fromDay;
      toMs = toDay + DAY_MS - 1;
    }
  }
  return fromMs === null ? null : makeRange(fromMs, toMs);
}

function normaliseCycleRange(range, source) {
  const candidate =
    range && typeof range === "object" && (range.from !== undefined || range.to !== undefined)
      ? range
      : source && typeof source === "object" && (source.from !== undefined || source.to !== undefined)
        ? { from: source.from, to: source.to }
        : null;
  return parseCycleRange(candidate) || makeRange(0, DAY_MS - 1);
}

function previousRange(range) {
  const toMs = range.fromMs - 1;
  const fromMs = toMs - range.days * DAY_MS + 1;
  return makeRange(fromMs, toMs);
}

function normaliseBefore(before, current) {
  if (!before || typeof before !== "object") return null;
  const source = before.report && typeof before.report === "object" ? before.report : before;
  const candidate =
    before.range && typeof before.range === "object"
      ? before.range
      : source.from !== undefined || source.to !== undefined
        ? { from: source.from, to: source.to }
        : null;
  const range = parseCycleRange(candidate) || previousRange(current);
  return { source, range };
}

function normaliseAction(action) {
  if (typeof action === "string" && action.trim()) return action.trim().toLowerCase();
  if (action && typeof action === "object" && typeof action.type === "string" && action.type.trim()) {
    return action.type.trim().toLowerCase();
  }
  return null;
}

function normaliseRunKind(kind) {
  const value = typeof kind === "string" ? kind.toLowerCase() : "";
  if (value === "action") return "agent";
  if (value === "publish") return "command";
  return value;
}

function eventDetail(event) {
  if (event && event.detail && typeof event.detail === "object") return event.detail;
  const detail = {};
  if (!event || typeof event !== "object") return detail;
  for (const key of ["from", "from_sub_column", "fromSubColumn", "to", "sub_column", "subColumn", "column", "outcome", "pass"]) {
    if (event[key] !== undefined) detail[key] = event[key];
  }
  return detail;
}

function answerPass(detail) {
  if (detail.pass === true) return true;
  if (detail.pass === false) return false;
  const outcome = typeof detail.outcome === "string" ? detail.outcome.toLowerCase() : "";
  return outcome === "pass";
}

function normaliseEstimate(value) {
  const estimate = typeof value === "string" ? value.trim().toLowerCase() : "";
  return estimate === "s" || estimate === "m" || estimate === "l" ? estimate : "unknown";
}

function releaseStart(transitions, answers) {
  for (const answer of answers) {
    if (answer.column === "release" && answer.pass) return answer.at;
  }
  for (const transition of transitions) {
    if (transition.kind === "transition" && transition.from === "release" && transition.to === "deps") return transition.at;
  }
  return null;
}

function normaliseCard(card) {
  const transitions = [];
  const answers = [];
  for (const event of Array.isArray(card.events) ? card.events : []) {
    if (!event || typeof event !== "object") continue;
    const at = msOf(event.at);
    if (!Number.isFinite(at)) continue;
    const kind = typeof event.kind === "string" ? event.kind.toLowerCase() : "";
    const detail = eventDetail(event);
    if (kind === "transition") {
      transitions.push({
        at,
        from: text(detail.from),
        fromSub: text(detail.from_sub_column ?? detail.fromSubColumn),
        to: text(detail.to),
        sub: text(detail.sub_column ?? detail.subColumn),
        kind: "transition",
      });
    } else if (kind === "rework") {
      transitions.push({
        at,
        from: text(detail.column ?? detail.from),
        fromSub: text(detail.from_sub_column ?? detail.fromSubColumn),
        to: text(detail.to),
        sub: text(detail.sub_column ?? detail.subColumn) || "ready",
        kind: "rework",
      });
    } else if (kind === "answer") {
      answers.push({ at, column: text(detail.column), pass: answerPass(detail) });
    }
  }
  transitions.sort((a, b) => a.at - b.at);
  answers.sort((a, b) => a.at - b.at);
  const runs = [];
  for (const run of Array.isArray(card.runs) ? card.runs : []) {
    if (!run || typeof run !== "object") continue;
    const startedAt = msOf(run.started_at ?? run.startedAt);
    if (!Number.isFinite(startedAt)) continue;
    runs.push({
      column: text(run.column),
      kind: normaliseRunKind(run.kind ?? run.action),
      startedAt,
      endedAt: msOf(run.ended_at ?? run.endedAt),
    });
  }
  const closedTransition = transitions.find((transition) => transition.kind === "transition" && transition.to === "closed");
  const rawClosed = msOf(card.closed_at ?? card.closedAt ?? card.closed);
  const closedAt = closedTransition ? closedTransition.at : Number.isFinite(rawClosed) ? rawClosed : null;
  return {
    id: text(card.id),
    title: text(card.title),
    estimate: normaliseEstimate(card.estimate),
    transitions,
    runs,
    answers,
    releasedAt: releaseStart(transitions, answers),
    closedAt,
  };
}

function normaliseCards(cards) {
  const out = [];
  for (const card of Array.isArray(cards) ? cards : []) {
    if (!card || typeof card !== "object") continue;
    out.push(normaliseCard(card));
  }
  return out;
}

function normaliseColumns(report, cards) {
  const out = [];
  const seen = new Set();
  const add = (id, title, action) => {
    if (typeof id !== "string" || !id || HOLDING_COLUMNS.has(id) || seen.has(id)) return;
    let normalAction = normaliseAction(action);
    if (id === "release") normalAction = "human";
    seen.add(id);
    out.push({ id, title: title || displayName(id), action: normalAction, order: out.length });
  };
  for (const col of Array.isArray(report.columns) ? report.columns : []) {
    if (typeof col === "string") add(col, displayName(col), null);
    else if (col && typeof col === "object" && typeof col.id === "string") {
      add(col.id, col.title || col.label || displayName(col.id), col.action);
    }
  }
  for (const card of cards) {
    for (const transition of card.transitions) {
      add(transition.from, null, null);
      add(transition.to, null, null);
    }
    for (const run of card.runs) add(run.column, null, null);
    for (const answer of card.answers) add(answer.column, null, null);
  }
  return out;
}

function entryColumn(columns) {
  return columns.length ? columns[0].id : "build";
}

function leadStart(card, entry) {
  const first = card.transitions.find(
    (transition) => transition.kind === "transition" && transition.from === "draft" && transition.to === entry && transition.sub === "ready",
  );
  if (first) return first.at;
  const fallback = card.transitions.find((transition) => transition.kind === "transition" && transition.to === entry && transition.sub === "ready");
  return fallback ? fallback.at : null;
}

function leadDuration(card, columns) {
  if (!Number.isFinite(card.closedAt)) return null;
  const start = leadStart(card, entryColumn(columns));
  if (start === null || card.closedAt < start) return null;
  return card.closedAt - start;
}

function deliveryDuration(card) {
  if (!Number.isFinite(card.closedAt) || !Number.isFinite(card.releasedAt) || card.closedAt < card.releasedAt) return null;
  return card.closedAt - card.releasedAt;
}

function cardDuration(card, clock, columns) {
  return clock === "delivery" ? deliveryDuration(card) : leadDuration(card, columns);
}

function rangeBounds(range) {
  if (!range || typeof range !== "object") return { fromMs: 0, toMs: -1 };
  if (Number.isFinite(range.fromMs) && Number.isFinite(range.toMs)) return { fromMs: range.fromMs, toMs: range.toMs };
  if (Number.isFinite(range.from) && Number.isFinite(range.to)) return { fromMs: range.from, toMs: range.to };
  return { fromMs: msOf(range.from), toMs: msOf(range.to) };
}

function closedInRange(cards, range) {
  const bounds = rangeBounds(range);
  return (Array.isArray(cards) ? cards : []).filter(
    (card) => Number.isFinite(card.closedAt) && card.closedAt >= bounds.fromMs && card.closedAt <= bounds.toMs,
  );
}

function durationsFor(cards, range, clock, columns) {
  const out = [];
  for (const card of closedInRange(cards, range)) {
    const duration = cardDuration(card, clock, columns);
    if (duration !== null) out.push(duration);
  }
  return out;
}

// cycleInputs normalises the wire report, selected UTC range, optional before period and
// clock into the shapes consumed by every cycle-time model and view function.
export function cycleInputs(report, range, before = null, opts = {}) {
  const source = report && typeof report === "object" ? report : {};
  const normRange = normaliseCycleRange(range, source);
  const cards = normaliseCards(source.cards);
  const columns = normaliseColumns(source, cards);
  const beforeNorm = normaliseBefore(before, normRange);
  let beforeData = null;
  if (beforeNorm) {
    const beforeCards = normaliseCards(beforeNorm.source.cards);
    beforeData = {
      ...beforeNorm.range,
      range: beforeNorm.range,
      cards: beforeCards,
      columns: normaliseColumns(beforeNorm.source, beforeCards),
    };
  }
  const retries = cardRetries({
    range: { from: normRange.fromMs, to: normRange.toMs + 1, days: normRange.days },
    cards: Array.isArray(source.cards) ? source.cards : [],
  });
  return {
    range: normRange,
    before: beforeData,
    columns,
    cards,
    retries,
    clock: opts.clock === "delivery" ? "delivery" : "lead",
  };
}

// percentiles returns nearest-rank p50, p85 and p95 over finite non-negative durations.
export function percentiles(durations) {
  const values = (Array.isArray(durations) ? durations : [])
    .filter((value) => typeof value === "number" && Number.isFinite(value) && value >= 0)
    .sort((a, b) => a - b);
  const n = values.length;
  if (!n) return { p50: null, p85: null, p95: null, n: 0 };
  const at = (p) => values[Math.min(n, Math.max(1, Math.ceil((p / 100) * n))) - 1];
  return { p50: at(50), p85: at(85), p95: at(95), n };
}

// cyclePercentiles computes current and before percentile rows for the selected clock and
// suppresses deltas when either side has fewer than five closed cards.
export function cyclePercentiles(input, clock = "lead") {
  const data = input && typeof input === "object" ? input : {};
  const selected = clock === "delivery" ? "delivery" : "lead";
  const columns = Array.isArray(data.columns) ? data.columns : [];
  const current = percentiles(durationsFor(data.cards, data.range, selected, columns));
  const before = data.before ? percentiles(durationsFor(data.before.cards, data.before, selected, columns)) : null;
  const compare = !!before;
  const suppressed =
    !compare ||
    current.n === 0 ||
    before.n === 0 ||
    current.n < MIN_COMPARE_N ||
    before.n < MIN_COMPARE_N ||
    current.p50 === null ||
    before.p50 === null;
  return {
    clock: selected,
    current,
    before,
    compare,
    suppressed,
    delta: {
      p50: suppressed ? null : current.p50 - before.p50,
      p85: suppressed ? null : current.p85 - before.p85,
      p95: suppressed ? null : current.p95 - before.p95,
    },
  };
}

function isHuman(col, sub) {
  return col.id === "release" || col.action === "human" || sub === "awaiting";
}

function gateOverlap(runs, column, from, to, total) {
  const intervals = [];
  for (const run of runs) {
    if (run.column !== column || run.kind !== "gate") continue;
    if (!Number.isFinite(run.startedAt)) continue;
    const end = Number.isFinite(run.endedAt) ? run.endedAt : to;
    const startMs = Math.max(from, run.startedAt);
    const endMs = Math.min(to, end);
    if (endMs > startMs) intervals.push([startMs, endMs]);
  }
  if (!intervals.length) return 0;
  intervals.sort((a, b) => a[0] - b[0]);
  let sum = 0;
  let startMs = intervals[0][0];
  let endMs = intervals[0][1];
  for (let i = 1; i < intervals.length; i++) {
    if (intervals[i][0] <= endMs) endMs = Math.max(endMs, intervals[i][1]);
    else {
      sum += endMs - startMs;
      startMs = intervals[i][0];
      endMs = intervals[i][1];
    }
  }
  sum += endMs - startMs;
  return Math.min(total, sum);
}

function emptySegments() {
  return { queue: 0, working: 0, gate: 0, publish: 0, human: 0 };
}

function segmentsForCard(card, columns, range) {
  const bounds = rangeBounds(range);
  if (!Number.isFinite(card.closedAt) || card.closedAt < bounds.fromMs || card.closedAt > bounds.toMs) return null;
  const start = leadStart(card, entryColumn(columns));
  if (start === null || card.closedAt < start) return null;
  const byId = new Map(columns.map((col) => [col.id, col]));
  const timeline = card.transitions.filter((transition) => transition.at >= start && transition.at <= card.closedAt);
  const byColumn = new Map();
  const ensure = (id) => {
    if (!byColumn.has(id)) byColumn.set(id, emptySegments());
    return byColumn.get(id);
  };
  for (let i = 0; i < timeline.length - 1; i++) {
    const current = timeline[i];
    const next = timeline[i + 1];
    const duration = next.at - current.at;
    if (!(duration > 0)) continue;
    const id = current.to;
    const col = byId.get(id) || { id, action: id === "release" ? "human" : null };
    const segments = ensure(id);
    if (isHuman(col, current.sub)) segments.human += duration;
    else if (current.sub === "done") segments.publish += duration;
    else if (current.sub === "ready" || current.sub === "published") segments.queue += duration;
    else if (current.sub === "doing") {
      const gate = gateOverlap(card.runs, id, current.at, next.at, duration);
      if (gate > 0) segments.gate += gate;
      const working = duration - gate;
      if (working > 0) segments.working += working;
    } else segments.queue += duration;
  }
  return byColumn;
}

function collectSegments(cards, columns, range) {
  const byColumn = new Map(columns.map((col) => [col.id, []]));
  for (const card of Array.isArray(cards) ? cards : []) {
    const segments = segmentsForCard(card, columns, range);
    if (!segments) continue;
    for (const [id, seg] of segments) {
      const total = SEGMENT_KEYS.reduce((sum, key) => sum + seg[key], 0);
      if (total <= 0 || !byColumn.has(id)) continue;
      byColumn.get(id).push(seg);
    }
  }
  return byColumn;
}

function medianSegments(list) {
  const row = { n: list.length };
  for (const key of SEGMENT_KEYS) {
    row[key] = list.length ? percentiles(list.map((seg) => seg[key])).p50 : null;
  }
  return row;
}

// timeByColumn returns per-column current/before medians for the five time segments in
// board order, with n counting closed cards that visited each column.
export function timeByColumn(input) {
  const data = input && typeof input === "object" ? input : {};
  const columns = Array.isArray(data.columns) ? data.columns : [];
  const allColumns = columns.map((col) => ({ ...col, id: col && col.id, action: col && col.action }));
  const current = collectSegments(data.cards, allColumns, data.range);
  const before = data.before ? collectSegments(data.before.cards, allColumns, data.before) : null;
  return allColumns.map((col) => ({
    id: col.id,
    title: col.title || displayName(col.id),
    action: col.action ?? null,
    order: col.order ?? 0,
    current: medianSegments(current.get(col.id) || []),
    before: medianSegments(before ? before.get(col.id) || [] : []),
  }));
}

function durationText(ms) {
  return typeof ms === "number" && Number.isFinite(ms) && ms >= 0 ? formatDuration(ms / 1000) : DASH;
}

// scatterPoints returns one point per closed card with the selected clock's cycle time at its
// UTC close date, retries from the shared retry model, and labelled p50/p85 reference lines.
export function scatterPoints(input, clock = "lead") {
  const data = input && typeof input === "object" ? input : {};
  const selected = clock === "delivery" ? "delivery" : "lead";
  const columns = Array.isArray(data.columns) ? data.columns : [];
  const bounds = rangeBounds(data.range);
  const stats = cyclePercentiles(data, selected);
  const points = [];
  for (const card of closedInRange(data.cards, data.range)) {
    const yMs = cardDuration(card, selected, columns);
    if (yMs === null) continue;
    const xMs = utcDayStart(card.closedAt);
    const retries = Number(data.retries && data.retries[card.id]) || 0;
    points.push({
      id: card.id,
      title: card.title,
      closeDate: dayKey(xMs),
      xMs,
      yMs,
      estimate: card.estimate,
      retries,
      size: retries,
    });
  }
  points.sort((a, b) => a.xMs - b.xMs || String(a.id).localeCompare(String(b.id)));
  const references = [];
  if (stats.current.p50 !== null) {
    references.push({ key: "p50", label: `p50 · ${durationText(stats.current.p50)}`, yMs: stats.current.p50 });
  }
  if (stats.current.p85 !== null) {
    references.push({ key: "p85", label: `p85 · ${durationText(stats.current.p85)}`, yMs: stats.current.p85 });
  }
  return { clock: selected, n: points.length, points, references, p50: stats.current.p50, p85: stats.current.p85 };
}

// cycleHeadline fills the p50 delivery headline with its value, n and a delta against the
// before range, suppressing the delta to empty text while keeping n when either side has
// fewer than five cards.
export function cycleHeadline(input) {
  const stats = cyclePercentiles(input, "delivery");
  const value = stats.current.p50;
  const beforeValue = stats.before ? stats.before.p50 : null;
  const n = stats.current.n;
  const beforeN = stats.before ? stats.before.n : 0;
  const suppressed = !stats.compare || n < MIN_COMPARE_N || beforeN < MIN_COMPARE_N || value === null || beforeValue === null;
  let delta = null;
  let deltaText = "";
  let better = null;
  if (!suppressed) {
    delta = value - beforeValue;
    if (delta === 0) deltaText = "no change";
    else {
      deltaText = `${delta > 0 ? "↑" : "↓"} ${durationText(Math.abs(delta))} vs previous`;
      better = delta < 0;
    }
  }
  return {
    value,
    beforeValue,
    n,
    beforeN,
    delta,
    suppressed,
    display: durationText(value),
    deltaText,
    better,
  };
}


// cycleSpark splits the current range into equal sub-windows and returns the nearest-rank p50
// of the selected clock per non-empty window, skipping empty windows; n is the card count.
export function cycleSpark(input, clock = "delivery", buckets = 12) {
  const data = input && typeof input === "object" ? input : {};
  const selected = clock === "delivery" ? "delivery" : "lead";
  const columns = Array.isArray(data.columns) ? data.columns : [];
  const bounds = rangeBounds(data.range);
  const cards = closedInRange(data.cards, data.range);
  if (!cards.length || !Number.isFinite(bounds.fromMs) || !Number.isFinite(bounds.toMs) || bounds.toMs < bounds.fromMs) {
    return { values: [], n: 0 };
  }
  const rawCount = Number(buckets);
  const count = Number.isFinite(rawCount) ? Math.max(1, Math.min(12, Math.trunc(rawCount))) : 12;
  const slots = Array.from({ length: count }, () => []);
  const span = bounds.toMs - bounds.fromMs + 1;
  for (const card of cards) {
    const duration = cardDuration(card, selected, columns);
    if (duration === null || !Number.isFinite(duration)) continue;
    const index = Math.min(count - 1, Math.max(0, Math.floor(((card.closedAt - bounds.fromMs) / span) * count)));
    slots[index].push(duration);
  }
  const values = [];
  let n = 0;
  for (const list of slots) {
    if (!list.length) continue;
    values.push(percentiles(list).p50);
    n += list.length;
  }
  if (!n) return { values: [], n: 0 };
  return { values, n };
}

function normaliseClock(clock, fallback) {
  const candidate = clock === undefined || clock === null ? fallback : clock;
  return candidate === "delivery" ? "delivery" : "lead";
}

function clockLabel(clock) {
  return clock === "delivery" ? "Delivery" : "Lead";
}

function deltaInfo(delta) {
  if (typeof delta !== "number" || !Number.isFinite(delta)) return { text: "", better: null };
  if (delta === 0) return { text: "no change", better: null };
  return {
    text: `${delta > 0 ? "↑" : "↓"} ${durationText(Math.abs(delta))} vs previous`,
    better: delta < 0,
  };
}

function chartTableDetails(columns, rows, caption) {
  return `<details class="chart-table-details"><summary>View as table</summary>${tableHTML({ columns, rows, caption })}</details>`;
}

function percentileFinding(stats, clock) {
  const prefix = `${clockLabel(clock)} time`;
  if (!stats.current.n) return `${prefix} · no closed cards · n = 0`;
  const parts = [
    prefix,
    `p50 ${durationText(stats.current.p50)}`,
    `p85 ${durationText(stats.current.p85)}`,
    `p95 ${durationText(stats.current.p95)}`,
    `n = ${stats.current.n}`,
  ];
  if (stats.compare && stats.before) {
    parts.push(`prev n = ${stats.before.n}`);
    if (!stats.suppressed) parts.push(`p50 ${deltaInfo(stats.delta.p50).text}`);
  }
  return parts.join(" · ");
}

function percentileFigureHTML(key, stats) {
  const value = stats.current[key] === null ? DASH : durationText(stats.current[key]);
  const before = stats.before ? stats.before[key] : null;
  const beforeHtml = stats.compare
    ? `<div class="chart-subtitle" data-before="${esc(key)}">before ${esc(before === null ? DASH : durationText(before))}</div>`
    : "";
  let deltaHtml = "";
  if (stats.compare && !stats.suppressed) {
    const info = deltaInfo(stats.delta[key]);
    const cls = info.better === true ? "better" : info.better === false ? "worse" : "neutral";
    deltaHtml = `<div class="headline-delta ${cls}">${esc(info.text)}</div>`;
  } else if (stats.compare && stats.before) {
    deltaHtml = `<div class="headline-delta neutral">prev n = ${stats.before.n}</div>`;
  }
  return `<div class="headline" data-percentile="${esc(key)}"><div class="headline-label">${esc(key)}</div><div class="headline-value">${esc(value)}</div>${beforeHtml}${deltaHtml}</div>`;
}

// cyclePercentilesHTML renders the p50/p85/p95 large-figure row for the selected clock with
// its compare ghost, delta suppression, finding aria-label and equivalent table disclosure.
export function cyclePercentilesHTML(input, clock = null) {
  const selected = normaliseClock(clock, input && input.clock);
  const stats = cyclePercentiles(input, selected);
  const finding = percentileFinding(stats, selected);
  const compareText = stats.compare && stats.before ? ` · prev n = ${stats.before.n}` : "";
  const subtitle = `${clockLabel(selected)} time · n = ${stats.current.n}${compareText}`;
  const figures =
    stats.current.n === 0
      ? emptyHTML("no closed cards")
      : `<div class="report-cycle-figures">${PERCENTILE_KEYS.map((key) => percentileFigureHTML(key, stats)).join("")}</div>`;
  const rows = PERCENTILE_KEYS.map((key) => {
    let deltaCell = DASH;
    if (stats.compare && !stats.suppressed) deltaCell = deltaInfo(stats.delta[key]).text || DASH;
    const current = stats.current[key] === null ? DASH : durationText(stats.current[key]);
    const before = stats.before && stats.before[key] !== null ? durationText(stats.before[key]) : DASH;
    return [key, current, before, deltaCell, String(stats.current.n), String(stats.before ? stats.before.n : 0)];
  });
  const table = chartTableDetails(["Percentile", "Current", "Before", "Delta", "n", "Prev n"], rows, finding);
  return `<div class="report-chart" data-chart="cycle-percentiles" data-clock-view="${esc(selected)}" role="group" aria-label="${esc(finding)}"><div class="chart"><p class="chart-title">${esc(finding)}</p><p class="chart-subtitle">${esc(subtitle)}</p>${figures}</div>${table}</div>`;
}

function segmentValues(segment) {
  const out = {};
  for (const key of SEGMENT_KEYS) {
    const value = segment && typeof segment === "object" ? segment[key] : null;
    out[key] = typeof value === "number" && Number.isFinite(value) && value >= 0 ? value : 0;
  }
  return out;
}

function timeColumnsWidth(widths) {
  const direct = finiteWidth(widths);
  if (direct !== null) return direct;
  const source = widths && typeof widths === "object" && widths.widths && typeof widths.widths === "object" ? widths.widths : widths;
  if (source && typeof source === "object") {
    return finiteWidth(source["cycle-columns"]) ?? finiteWidth(source.cycleColumns) ?? finiteWidth(source.width);
  }
  return null;
}

function columnSeries(row) {
  return [
    { key: "queue", colour: "var(--well)" },
    { key: "working", colour: seriesColour(row.action, 0, 1) },
    { key: "gate", colour: "var(--fjord)" },
    { key: "publish", colour: "var(--faint)" },
    { key: "human", colour: "var(--ochre)" },
  ];
}

function columnSegmentText(segment, key) {
  if (!segment || !segment.n) return DASH;
  const value = segment[key];
  return typeof value === "number" && Number.isFinite(value) && value >= 0 ? durationText(value) : DASH;
}

function timeTableHTML(rows, compare) {
  const columns = ["Column", ...SEGMENT_KEYS.map((key) => SEGMENT_LABELS[key]), "n"];
  const beforeColumns = compare
    ? [`Prev ${SEGMENT_LABELS.queue}`, `Prev ${SEGMENT_LABELS.working}`, `Prev ${SEGMENT_LABELS.gate}`, `Prev ${SEGMENT_LABELS.publish}`, `Prev ${SEGMENT_LABELS.human}`]
    : [];
  const tableColumns = compare ? [...columns, ...beforeColumns, "Prev n"] : columns;
  const tableRows = rows.map((row) => {
    const currentCells = [row.title, ...SEGMENT_KEYS.map((key) => columnSegmentText(row.current, key)), String(row.current.n)];
    const beforeCells = compare
      ? [...SEGMENT_KEYS.map((key) => columnSegmentText(row.before, key)), String(row.before.n)]
      : [];
    return [...currentCells, ...beforeCells];
  });
  return chartTableDetails(tableColumns, tableRows, "Where the time went");
}

function timeRows(rows, compare) {
  const out = [];
  for (const row of rows) {
    out.push({
      label: row.title,
      key: row.id,
      attrs: {
        id: `${flowAnchor(row.id)}-time`,
        "data-report-col": row.id,
        "data-flow-anchor": flowAnchor(row.id),
      },
      values: segmentValues(row.current),
      note: row.current.n === 0 ? DASH : null,
    });
    if (!compare) continue;
    out.push({
      label: `${row.title} · previous`,
      key: `${row.id}-before`,
      compare: true,
      attrs: { "data-compare-row": row.id },
      values: segmentValues(row.before),
      note: row.before.n === 0 ? DASH : null,
    });
  }
  return out;
}

// timeByColumnHTML renders Where the time went as one horizontal stacked-bar chart with one
// labelled row per column in board order on one shared time scale, compare ghost rows and one
// table disclosure; empty data renders the honest empty state without axes.
export function timeByColumnHTML(input, widths = null) {
  const rows = timeByColumn(input);
  const compare = !!(input && input.before);
  const currentN = rows.length ? Math.max(...rows.map((row) => row.current.n)) : 0;
  const beforeN = compare && rows.length ? Math.max(...rows.map((row) => row.before.n)) : 0;
  const finding = currentN === 0 ? "Where the time went · no closed cards · n = 0" : "Where the time went";
  if (!rows.length) {
    return `<div class="report-chart" data-chart="cycle-columns" data-chart-measure="cycle-columns" role="group" aria-label="${esc(finding)}">${emptyHTML("no closed cards")}</div>`;
  }
  const table = timeTableHTML(rows, compare);
  const subtitle = `Median time per card · queueing, working, gates, publish and human wait · n = ${currentN}${compare ? ` · prev n = ${beforeN}` : ""}`;
  if (currentN === 0) {
    return `<div class="report-chart" data-chart="cycle-columns" data-chart-measure="cycle-columns" role="group" aria-label="${esc(finding)}"><figure class="chart chart-empty"><figcaption class="chart-title">${esc(finding)}</figcaption><p class="chart-subtitle">${esc(subtitle)}</p>${emptyHTML("no closed cards")}</figure>${table}</div>`;
  }
  const dataRows = timeRows(rows, compare);
  const measured = timeColumnsWidth(widths);
  const totalWidth = measured ?? TIME_WIDTH;
  const maxLabel = dataRows.reduce((max, row) => Math.max(max, labelWidth(row.label)), 0);
  const labelMargin = Math.max(TIME_LABEL_WIDTH, Math.ceil(maxLabel) + 12);
  const plotWidth = Math.max(40, totalWidth - TIME_LEFT - labelMargin);
  const rowSeries = columnSeries(rows[0]);
  const body = horizontalStackedBars(dataRows, {
    width: plotWidth,
    rowHeight: TIME_ROW_HEIGHT,
    rowGap: TIME_ROW_GAP,
    left: TIME_LEFT,
    top: TIME_TOP,
    labelWidth: labelMargin,
    series: rowSeries,
    format: (value) => durationText(value),
    idPrefix: "cycle-columns",
  });
  const height = TIME_TOP + dataRows.length * TIME_ROW_HEIGHT + (dataRows.length - 1) * TIME_ROW_GAP + TIME_TOP;
  const frame = chartFrame({ title: finding, subtitle, ariaLabel: finding, width: totalWidth, height, body });
  return `<div class="report-chart" data-chart="cycle-columns" data-chart-measure="cycle-columns" role="group" aria-label="${esc(finding)}">${frame}${table}</div>`;
}

function scatterFinding(points, clock) {
  const prefix = `${clockLabel(clock)} time`;
  if (!points.n) return `${prefix} scatter · no closed cards · n = 0`;
  return `${points.n} cards closed · p50 ${durationText(points.p50)} · p85 ${durationText(points.p85)} · n = ${points.n}`;
}

function scatterTableHTML(points, range, finding) {
  const year = range && crossesYear(range.fromMs, range.toMs);
  const rows = points.points.map((point) => [
    formatDate(point.xMs, { year: !!year }),
    point.title ? `${point.title} (${point.id})` : point.id,
    point.estimate,
    String(point.retries),
    durationText(point.yMs),
  ]);
  return chartTableDetails(["Close date", "Card", "Estimate", "Retries", "Cycle time"], rows, finding);
}

// cycleScatterHTML renders one scatter mark per closed card at its UTC close date and selected
// cycle time, coloured by estimate, sized by retries, with labelled p50/p85 dashed references.
export function cycleScatterHTML(input, clock = null, widths = null) {
  let selectedClock = clock;
  let widthSource = widths;
  if (typeof clock === "number") {
    widthSource = clock;
    selectedClock = null;
  } else if (clock && typeof clock === "object") {
    widthSource = clock.widths ?? clock.width ?? widths;
    selectedClock = clock.clock ?? null;
  }
  const selected = normaliseClock(selectedClock, input && input.clock);
  const points = scatterPoints(input, selected);
  const finding = scatterFinding(points, selected);
  const range = input && input.range ? input.range : null;
  const stats = cyclePercentiles(input, selected);
  const compareText = stats.compare && stats.before ? ` · prev n = ${stats.before.n}` : "";
  const subtitle = `${clockLabel(selected)} time by UTC close date · colour estimate, size retries · n = ${points.n}${compareText}`;
  const table = scatterTableHTML(points, range, finding);
  const measured = scatterWidth(widthSource);
  if (!points.n) {
    return `<div class="report-chart" data-chart="cycle-scatter" data-chart-measure="cycle-scatter" data-clock-view="${esc(selected)}" role="group" aria-label="${esc(finding)}"><figure class="chart"><figcaption class="chart-title">${esc(finding)}</figcaption><p class="chart-subtitle">${esc(subtitle)}</p>${emptyHTML("no closed cards")}</figure>${table}</div>`;
  }
  const fromMs = range && Number.isFinite(range.fromMs) ? range.fromMs : 0;
  const toMs = range && Number.isFinite(range.toMs) ? range.toMs : DAY_MS - 1;
  const maxY = Math.max(1, ...points.points.map((point) => point.yMs), ...points.references.map((ref) => ref.yMs));
  const yScale = linearScale([0, maxY], [SCATTER_PLOT_HEIGHT, 0]);
  const yTicks = yScale.ticks(4);
  const totalWidth = measured ?? SCATTER_WIDTH;
  let left = SCATTER_LEFT;
  let plotWidth = SCATTER_PLOT_WIDTH;
  if (measured !== null) {
    const axisWidth = yTicks.reduce((max, tick) => Math.max(max, labelWidth(durationText(tick))), 0);
    left = Math.max(24, Math.ceil(axisWidth) + 16);
    plotWidth = Math.max(40, totalWidth - left - 12);
  }
  const xScale = timeScale([fromMs, toMs], [0, plotWidth]);
  const marks = scatter(
    points.points.map((point) => ({
      id: point.id,
      x: point.xMs,
      y: point.yMs,
      size: point.retries,
      colour: estimateColour(point.estimate),
    })),
    { xScale, yScale },
  );
  const references = points.references
    .map((ref) => referenceLine({ y: ref.yMs, label: ref.label, scale: yScale, width: plotWidth }))
    .join("");
  const xLabels = xScale.ticks(3).map((tick) => {
    const x = xScale.at(tick);
    const anchor = x <= 0 ? "start" : x >= plotWidth ? "end" : "middle";
    return { x, label: formatDate(tick, { year: !!crossesYear(fromMs, toMs) }), anchor };
  });
  const body = plotHTML({
    left,
    top: SCATTER_TOP,
    width: plotWidth,
    height: SCATTER_PLOT_HEIGHT,
    yTicks,
    yScale,
    marks: `${references}${marks}`,
    xLabels,
    formatTick: (value) => durationText(value),
  });
  const frame = chartFrame({ title: finding, subtitle, ariaLabel: finding, width: totalWidth, height: SCATTER_HEIGHT, body });
  return `<div class="report-chart" data-chart="cycle-scatter" data-chart-measure="cycle-scatter" data-clock-view="${esc(selected)}" role="group" aria-label="${esc(finding)}">${frame}${table}</div>`;
}

function clockToggleHTML(selected) {
  const option = (value, label) => {
    const active = selected === value;
    return `<button type="button" class="chart-range-option${active ? " active" : ""}" data-clock="${esc(value)}" aria-pressed="${active}">${esc(label)}</button>`;
  };
  return `<div class="chart-range" role="group" aria-label="Cycle-time clock">${option("lead", "Lead")}${option("delivery", "Delivery")}</div>`;
}

// cycleSectionHTML composes the Report cycle-time section: clock toggle, percentile row,
// horizontal stacked column time and the cycle-time scatter, each with its table view.
export function cycleSectionHTML(input, opts = {}, widths = null) {
  const clock = normaliseClock(opts && opts.clock, input && input.clock);
  const widthSource = widths ?? (opts && typeof opts === "object" ? opts.widths ?? opts.width ?? null : null);
  return `<section class="report-section" data-report-section="cycle-time"><div class="report-section-label-row"><span class="report-section-label">Cycle time</span>${clockToggleHTML(clock)}</div><div class="report-grid-2 report-cycle-top">${cyclePercentilesHTML(input, clock)}${cycleScatterHTML(input, clock, widthSource)}</div>${timeByColumnHTML(input, widthSource)}</section>`;
}
