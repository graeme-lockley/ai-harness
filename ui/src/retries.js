// Pure retry model for the Report tab: normalises report history, counts entries and retries
// per column with trailing 7-day windows, filters change markers and builds retry headlines.
// All time arithmetic is UTC from explicit range boundaries; there is no DOM or host clock.
import {
  bandScale,
  chartFrame,
  crossesYear,
  emptyHTML,
  formatCount,
  formatDate,
  formatPercent,
  labelWidth,
  legendHTML,
  outcomeColour,
  plotHTML,
  sharedScale,
  stackedBars,
  tableHTML,
} from "./charts";
import { displayName } from "./column";
import { esc } from "./html";
import { flowAnchor } from "./flow";

const DAY_MS = 86400000;
const MIN_COMPARE_N = 5;
const MIGRATION_10 = "2026-12-23";
const MIGRATION_10_MS = Date.parse(`${MIGRATION_10}T00:00:00Z`);
const HOLDING_COLUMNS = new Set(["draft", "closed", "stranded"]);
const CAUSE_KEYS = Object.freeze(["stuck", "gate", "rework", "unavailable"]);
const CAUSE_SERIES = Object.freeze([
  Object.freeze({ key: "stuck", label: "Agent stuck", colour: outcomeColour("stuck") }),
  Object.freeze({ key: "gate", label: "Gate failure", colour: outcomeColour("gate-failure"), opacity: 0.6 }),
  Object.freeze({ key: "rework", label: "Rework", colour: outcomeColour("rework"), hatch: true }),
  Object.freeze({ key: "unavailable", label: "Unavailable", colour: outcomeColour("unavailable") }),
]);
const CHANGE_AREAS = Object.freeze([".ai-harness/", ".pi/skills/", "AGENTS.md"]);
const MINI_WIDTH = 360;
const MINI_HEIGHT = 220;
const MINI_LEFT = 40;
const MINI_TOP = 16;
const MINI_PLOT_WIDTH = 300;
const MINI_PLOT_HEIGHT = 160;

function emptyCauses() {
  return { stuck: 0, gate: 0, rework: 0, unavailable: 0 };
}

function addCause(causes, key) {
  causes[key] += 1;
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

function normaliseRange(range) {
  const raw = range && typeof range === "object" ? range : {};
  let from = msOf(raw.from);
  let to = msOf(raw.to);
  let days = Number(raw.days);
  if (!Number.isFinite(from) || !Number.isFinite(to) || to <= from) {
    from = 0;
    to = DAY_MS;
    days = 1;
  } else if (!Number.isFinite(days) || days <= 0) {
    days = Math.max(1, Math.round((to - from) / DAY_MS));
  }
  return {
    ...raw,
    preset: typeof raw.preset === "string" ? raw.preset : "",
    from,
    to,
    days,
    label: typeof raw.label === "string" ? raw.label : "",
  };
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
  for (const key of ["from", "from_sub_column", "to", "sub_column", "column", "step", "outcome", "note", "count", "pass"]) {
    if (event[key] !== undefined) detail[key] = event[key];
  }
  return detail;
}

function normaliseEvent(event) {
  if (!event || typeof event !== "object") return null;
  return {
    at: event.at,
    kind: typeof event.kind === "string" ? event.kind : "",
    detail: eventDetail(event),
  };
}

function normaliseRun(run) {
  if (!run || typeof run !== "object") return null;
  return {
    column: typeof run.column === "string" ? run.column : "",
    step: typeof run.step === "string" ? run.step : "",
    kind: normaliseRunKind(run.kind),
    attempt: Number(run.attempt) || 0,
    started_at: run.started_at ?? "",
    outcome: typeof run.outcome === "string" ? run.outcome : "",
  };
}

function normaliseCards(cards) {
  const out = [];
  for (const card of Array.isArray(cards) ? cards : []) {
    if (!card || typeof card !== "object") continue;
    out.push({
      id: typeof card.id === "string" ? card.id : String(card.id ?? ""),
      runs: (Array.isArray(card.runs) ? card.runs : []).map(normaliseRun).filter(Boolean),
      events: (Array.isArray(card.events) ? card.events : []).map(normaliseEvent).filter(Boolean),
    });
  }
  return out;
}

function normaliseColumns(columns) {
  const out = [];
  const seen = new Set();
  for (const col of Array.isArray(columns) ? columns : []) {
    if (typeof col === "string") {
      if (col && !seen.has(col)) {
        seen.add(col);
        out.push({ id: col, title: displayName(col) });
      }
    } else if (col && typeof col === "object" && typeof col.id === "string" && col.id && !seen.has(col.id)) {
      seen.add(col.id);
      out.push({ id: col.id, title: col.title || col.label || displayName(col.id) });
    }
  }
  return out;
}

function reportColumns(report, cards) {
  const out = [];
  const seen = new Set();
  const add = (id, title) => {
    if (typeof id !== "string" || !id || HOLDING_COLUMNS.has(id) || seen.has(id)) return;
    seen.add(id);
    out.push({ id, title: title || displayName(id) });
  };
  for (const col of Array.isArray(report.columns) ? report.columns : []) {
    if (typeof col === "string") add(col);
    else if (col && typeof col === "object") add(col.id, col.title || col.label);
  }
  for (const card of cards) {
    for (const run of card.runs) add(run.column);
    for (const event of card.events) {
      const detail = event.detail;
      if (event.kind === "transition" || event.kind === "rework") add(detail.to);
      else if (event.kind === "restart") add(detail.column);
    }
  }
  return out;
}

function normaliseArea(area) {
  if (typeof area !== "string") return null;
  const value = area.trim();
  if (value === ".ai-harness" || value === ".ai-harness/") return ".ai-harness/";
  if (value === ".pi/skills" || value === ".pi/skills/") return ".pi/skills/";
  if (value === "AGENTS.md") return "AGENTS.md";
  return null;
}

function markerAreas(marker) {
  const raw = Array.isArray(marker.areas) ? marker.areas : Array.isArray(marker.paths) ? marker.paths : [];
  const seen = new Set();
  for (const area of raw) {
    const normal = normaliseArea(area);
    if (normal) seen.add(normal);
  }
  return CHANGE_AREAS.filter((area) => seen.has(area));
}

// markersInRange keeps only commits inside the half-open range that touch one of the three
// change areas, canonicalising store paths to the trailing-slash areas used by the view.
export function markersInRange(markers, range) {
  const r = normaliseRange(range);
  const out = [];
  for (const marker of Array.isArray(markers) ? markers : []) {
    if (!marker || typeof marker !== "object") continue;
    const atMs = msOf(marker.at);
    if (!Number.isFinite(atMs) || atMs < r.from || atMs >= r.to) continue;
    const areas = markerAreas(marker);
    if (!areas.length) continue;
    out.push({
      at: marker.at,
      subject: typeof marker.subject === "string" ? marker.subject : "",
      areas,
    });
  }
  return out;
}

function normaliseBefore(before, current) {
  if (!before || typeof before !== "object") return null;
  const source = before.report && typeof before.report === "object" ? before.report : before;
  const candidate = before.range && typeof before.range === "object" ? before.range : source;
  const fromMs = msOf(candidate.from);
  const toMs = msOf(candidate.to);
  const range =
    Number.isFinite(fromMs) && Number.isFinite(toMs) && toMs > fromMs
      ? normaliseRange({ ...candidate, days: candidate.days || current.days })
      : normaliseRange({
          from: current.from - current.days * DAY_MS,
          to: current.from,
          days: current.days,
          preset: current.preset,
          label: "",
        });
  return { range, cards: normaliseCards(source.cards) };
}

// reportInputs normalises the wire report, the explicit range and an optional previous
// period into the card/run/event shapes consumed by the retry model and view.
export function reportInputs(report, range, before = null) {
  const source = report && typeof report === "object" ? report : {};
  const candidateRange =
    range && typeof range === "object" ? range : source.from || source.to ? { from: source.from, to: source.to } : range;
  const normalRange = normaliseRange(candidateRange);
  const cards = normaliseCards(source.cards);
  const columns = reportColumns(source, cards);
  const markers = markersInRange(Array.isArray(source.markers) ? source.markers : [], normalRange);
  const snakeError = typeof source.markers_error === "string" ? source.markers_error : "";
  const camelError = typeof source.markersError === "string" ? source.markersError : "";
  const markersError = snakeError || camelError;
  return {
    range: normalRange,
    columns,
    cards,
    markers,
    markersError,
    before: normaliseBefore(before, normalRange),
    approximateBefore: normalRange.from < MIGRATION_10_MS ? MIGRATION_10 : null,
  };
}

function retryRunCause(run, kind) {
  if (kind !== "agent" && kind !== "command" && kind !== "gate") return null;
  if (run.step === "publish") return null;
  if (!(Number(run.attempt) > 1)) return null;
  if (run.outcome === "ok") return null;
  if (run.outcome === "unavailable") return "unavailable";
  if (kind === "agent" && run.outcome === "stuck") return "stuck";
  return "gate";
}

function scanCards(cards) {
  const entries = [];
  const retries = [];
  const restarts = [];
  const strands = [];
  for (const card of cards) {
    for (const event of card.events) {
      const at = msOf(event.at);
      if (!Number.isFinite(at)) continue;
      const detail = event.detail;
      if (event.kind === "transition" && detail.to && detail.sub_column === "ready") {
        entries.push({ card: card.id, column: detail.to, at });
      }
      if (event.kind === "rework" && detail.to) {
        retries.push({ card: card.id, column: detail.to, at, cause: "rework" });
      }
      if (event.kind === "restart") {
        restarts.push({ card: card.id, column: typeof detail.column === "string" ? detail.column : "", at });
      }
      if (event.kind === "transition" && detail.to === "stranded") {
        strands.push({ card: card.id, column: typeof detail.from === "string" ? detail.from : "", at });
      }
    }
    for (const run of card.runs) {
      const kind = normaliseRunKind(run.kind);
      const cause = retryRunCause(run, kind);
      if (!cause) continue;
      const at = msOf(run.started_at);
      if (!Number.isFinite(at)) continue;
      retries.push({ card: card.id, column: run.column, at, cause });
    }
  }
  return { entries, retries, restarts, strands };
}

function emptyColumnCounts() {
  return { entries: 0, retries: 0, causes: emptyCauses(), restarts: 0, strands: 0 };
}

function inRange(at, range) {
  return at >= range.from && at < range.to;
}

function summariseItems(items, columns, range) {
  const byCol = new Map(columns.map((col) => [col.id, emptyColumnCounts()]));
  const global = { entries: 0, retries: 0, causes: emptyCauses(), restarts: 0, strands: 0, enteringCards: new Set() };
  for (const entry of items.entries) {
    if (!inRange(entry.at, range)) continue;
    global.entries += 1;
    global.enteringCards.add(entry.card);
    const col = byCol.get(entry.column);
    if (col) col.entries += 1;
  }
  for (const retry of items.retries) {
    if (!inRange(retry.at, range)) continue;
    global.retries += 1;
    addCause(global.causes, retry.cause);
    const col = byCol.get(retry.column);
    if (col) {
      col.retries += 1;
      addCause(col.causes, retry.cause);
    }
  }
  for (const restart of items.restarts) {
    if (!inRange(restart.at, range)) continue;
    global.restarts += 1;
    const col = byCol.get(restart.column);
    if (col) col.restarts += 1;
  }
  for (const strand of items.strands) {
    if (!inRange(strand.at, range)) continue;
    global.strands += 1;
    const col = byCol.get(strand.column);
    if (col) col.strands += 1;
  }
  return { byCol, global };
}

function summariseCards(cards, columns, range) {
  return summariseItems(scanCards(cards), columns, range);
}

function rateOf(retries, entries) {
  return entries > 0 ? retries / entries : 0;
}

function bucketWindows(range) {
  const weekly = range.days > 90;
  const stepDays = weekly ? 7 : 1;
  const count = weekly ? Math.ceil(range.days / 7) : range.days;
  const year = crossesYear(range.from, range.to - 1);
  const frames = [];
  for (let i = 0; i < count; i++) {
    const sampleEnd = i === count - 1 ? range.to : range.from + (i + 1) * stepDays * DAY_MS;
    const to = Math.min(range.to, sampleEnd);
    frames.push({ from: to - 7 * DAY_MS, to, label: formatDate(to - 1, { year }) });
  }
  return frames;
}

// cardRetries counts in-range retries per card id using the same run/event classification as
// the column retry chart so scatter point sizes cannot drift from the retry definition.
export function cardRetries(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const cards = normaliseCards(data.cards);
  const counts = {};
  for (const card of cards) counts[card.id] = 0;
  for (const retry of scanCards(cards).retries) {
    if (!inRange(retry.at, range)) continue;
    counts[retry.card] = (counts[retry.card] || 0) + 1;
  }
  return counts;
}

// retriesByColumn returns one model per column with trailing 7-day bucket rates and cause
// counts, plus range totals; restarts and strands stay outside retries as separate counts.
export function retriesByColumn(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = normaliseColumns(data.columns);
  const items = scanCards(Array.isArray(data.cards) ? data.cards : []);
  const summary = summariseItems(items, columns, range);
  const frames = bucketWindows(range);
  return columns.map((col) => {
    const stats = summary.byCol.get(col.id) || emptyColumnCounts();
    const colEntries = items.entries.filter((entry) => entry.column === col.id);
    const colRetries = items.retries.filter((retry) => retry.column === col.id);
    const buckets = frames.map((frame) => {
      let entries = 0;
      for (const entry of colEntries) if (entry.at >= frame.from && entry.at < frame.to) entries += 1;
      let retries = 0;
      const causes = emptyCauses();
      for (const retry of colRetries) {
        if (retry.at < frame.from || retry.at >= frame.to) continue;
        retries += 1;
        addCause(causes, retry.cause);
      }
      return {
        from: frame.from,
        to: frame.to,
        label: frame.label,
        entries,
        n: entries,
        retries,
        rate: rateOf(retries, entries),
        causes,
      };
    });
    return {
      column: col.id,
      title: col.title || displayName(col.id),
      entries: stats.entries,
      n: stats.entries,
      buckets,
      causes: { ...stats.causes },
      totals: {
        entries: stats.entries,
        retries: stats.retries,
        rate: rateOf(stats.retries, stats.entries),
        restarts: stats.restarts,
        strands: stats.strands,
      },
      restarts: stats.restarts,
      strands: stats.strands,
    };
  });
}

// retriesCompare compares current and previous-period rates per column; ratio is emitted only
// when both sides have at least five entering cards and the previous rate is positive.
export function retriesCompare(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = normaliseColumns(data.columns);
  const current = summariseCards(Array.isArray(data.cards) ? data.cards : [], columns, range);
  const before = data.before ? summariseCards(Array.isArray(data.before.cards) ? data.before.cards : [], columns, normaliseRange(data.before.range)) : null;
  return columns.map((col) => {
    const cur = current.byCol.get(col.id) || emptyColumnCounts();
    const prev = before ? before.byCol.get(col.id) || emptyColumnCounts() : emptyColumnCounts();
    const currentRate = rateOf(cur.retries, cur.entries);
    const beforeRate = rateOf(prev.retries, prev.entries);
    let ratio = null;
    if (before && cur.entries >= MIN_COMPARE_N && prev.entries >= MIN_COMPARE_N && beforeRate > 0) {
      ratio = currentRate / beforeRate;
    }
    return {
      column: col.id,
      title: col.title || displayName(col.id),
      current: { rate: currentRate, n: cur.entries },
      before: { rate: beforeRate, n: prev.entries },
      ratio,
    };
  });
}

function formatRate(value) {
  if (!Number.isFinite(value) || value <= 0) return "0";
  return String(Number(value.toFixed(2)));
}

function headlineEntry(value, beforeValue, n, beforeN, hasBefore, kind) {
  const suppressed = !hasBefore || n < MIN_COMPARE_N || beforeN < MIN_COMPARE_N;
  const delta = suppressed ? null : value - beforeValue;
  const display = kind === "rework" ? formatPercent(value) : formatRate(value);
  let deltaText = `n = ${n}`;
  let better = null;
  if (delta !== null) {
    if (delta === 0) {
      deltaText = "no change";
    } else {
      const absolute = kind === "rework" ? formatPercent(Math.abs(delta)) : formatRate(Math.abs(delta));
      deltaText = `${delta > 0 ? "↑" : "↓"} ${absolute} vs previous`;
      better = delta < 0;
    }
  }
  return {
    value,
    delta,
    n,
    beforeValue: hasBefore ? beforeValue : null,
    beforeN,
    suppressed,
    display,
    deltaText,
    better,
  };
}

// retriesHeadlines returns the two headline metrics: retries per entering card and rework
// rate per entering card. Deltas are suppressed when either side has fewer than five cards.
export function retriesHeadlines(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = normaliseColumns(data.columns);
  const current = summariseCards(Array.isArray(data.cards) ? data.cards : [], columns, range);
  const before = data.before
    ? summariseCards(Array.isArray(data.before.cards) ? data.before.cards : [], columns, normaliseRange(data.before.range))
    : null;
  const n = current.global.enteringCards.size;
  const rework = current.global.causes.rework;
  const retries = current.global.retries;
  const beforeN = before ? before.global.enteringCards.size : 0;
  const beforeRetries = before ? before.global.retries : 0;
  const beforeRework = before ? before.global.causes.rework : 0;
  const retriesValue = rateOf(retries, n);
  const reworkValue = rateOf(rework, n);
  const beforeRetriesValue = rateOf(beforeRetries, beforeN);
  const beforeReworkValue = rateOf(beforeRework, beforeN);
  return {
    retries: headlineEntry(retriesValue, beforeRetriesValue, n, beforeN, !!before, "retries"),
    rework: headlineEntry(reworkValue, beforeReworkValue, n, beforeN, !!before, "rework"),
  };
}

export { CAUSE_KEYS };

function sampleIndices(count, max) {
  if (count <= max) return Array.from({ length: count }, (_, i) => i);
  const out = [];
  for (let i = 0; i < max; i++) out.push(Math.round((i * (count - 1)) / (max - 1)));
  return [...new Set(out)];
}

function finiteWidth(value) {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : null;
}

function widthForColumn(widths, column) {
  const direct = finiteWidth(widths);
  if (direct !== null) return direct;
  if (widths && typeof widths === "object") {
    return finiteWidth(widths[`retries:${column}`]) ?? finiteWidth(widths.retries) ?? finiteWidth(widths.width);
  }
  return null;
}

function formatRatio(value) {
  return String(Number(value.toFixed(2)));
}

function chartTableHTML(columns, rows, caption) {
  return `<details class="chart-table-details"><summary>View as table</summary>${tableHTML({ columns, rows, caption })}</details>`;
}

function retryFinding(col, compareRow) {
  const title = col.title || displayName(col.column);
  const rate = formatRate(col.totals.rate);
  if (compareRow && compareRow.ratio !== null) {
    const direction = col.totals.rate < compareRow.before.rate ? "down from" : col.totals.rate > compareRow.before.rate ? "up from" : "level with";
    return `${title} · ${rate} retries per card, ${direction} ${formatRate(compareRow.before.rate)}`;
  }
  return `${title} · ${rate} retries per card (n=${col.totals.entries})`;
}

function markerScale(buckets, band) {
  const times = buckets.map((bucket) => bucket.to);
  const xs = buckets.map((bucket) => band.at(bucket.label) + band.band / 2);
  const at = (value) => {
    const ms = msOf(value);
    if (ms <= times[0]) return xs[0];
    let i = 1;
    while (i < times.length - 1 && ms > times[i]) i += 1;
    const span = times[i] - times[i - 1];
    return xs[i - 1] + ((ms - times[i - 1]) / span) * (xs[i] - xs[i - 1]);
  };
  return { at };
}

function markerOverlay(markers, buckets, band) {
  const xScale = markerScale(buckets, band);
  const annotations = markers.map((marker) => ({
    x: msOf(marker.at),
    label: marker.subject || "Change",
    detail: marker.areas.join(", "),
  }));
  return { annotations, xScale };
}

function retriesMiniHTML(col, input, shared, compareRow, markers, width = null) {
  const title = col.title || displayName(col.column);
  const finding = retryFinding(col, compareRow);
  const parts = ["Retries per card", input.range.days > 90 ? "weekly, trailing 7 days" : "daily, trailing 7 days", `n = ${col.totals.entries}`];
  if (compareRow && input.before) parts.push(`prev n = ${compareRow.before.n}`);
  const subtitle = parts.join(" · ");
  const measured = finiteWidth(width);
  const totalWidth = measured ?? MINI_WIDTH;
  let left = MINI_LEFT;
  let right = MINI_WIDTH - MINI_LEFT - MINI_PLOT_WIDTH;
  let plotWidth = MINI_PLOT_WIDTH;
  if (measured !== null) {
    const axisWidth = shared.ticks.reduce((max, tick) => Math.max(max, labelWidth(String(Number(tick.toPrecision(6))))), 0);
    left = Math.max(24, Math.ceil(axisWidth) + 16);
    right = 12;
    plotWidth = Math.max(40, totalWidth - left - right);
  }
  const labels = col.buckets.map((bucket) => bucket.label);
  const band = bandScale(labels, [0, plotWidth], 0.3);
  // Stack each cause's share of entries so the segments sum to the bucket's retry rate and
  // share the rate scale across columns; buckets with no entries contribute an empty stack.
  const bars = col.buckets.map((bucket) => {
    const factor = rateOf(1, bucket.entries);
    return {
      label: bucket.label,
      values: {
        stuck: bucket.causes.stuck * factor,
        gate: bucket.causes.gate * factor,
        rework: bucket.causes.rework * factor,
        unavailable: bucket.causes.unavailable * factor,
      },
    };
  });
  const marks = stackedBars(bars, {
    band,
    yScale: shared.scale,
    series: CAUSE_SERIES,
    idPrefix: `retries-${col.column}`,
  });
  const bucketWidth = labels.reduce((max, label) => Math.max(max, labelWidth(label)), labelWidth("M"));
  const maxTicks = measured === null ? 3 : Math.max(2, Math.floor(plotWidth / Math.max(24, bucketWidth + 18)));
  const xLabels = sampleIndices(col.buckets.length, maxTicks).map((index) => {
    const tick = band.ticks[index];
    return { x: band.at(tick.label) + band.band / 2, label: tick.label, anchor: "middle" };
  });
  const overlay = markerOverlay(markers, col.buckets, band);
  const body = plotHTML({
    left,
    top: MINI_TOP,
    width: plotWidth,
    height: MINI_PLOT_HEIGHT,
    yTicks: shared.ticks,
    yScale: shared.scale,
    marks,
    annotations: overlay.annotations,
    xScale: overlay.xScale,
    xLabels,
  });
  const frame = chartFrame({
    title: finding,
    subtitle,
    ariaLabel: finding,
    width: totalWidth,
    height: MINI_HEIGHT,
    body,
  });
  const rows = col.buckets.map((bucket) => [
    bucket.label,
    String(bucket.entries),
    String(bucket.retries),
    String(bucket.causes.stuck),
    String(bucket.causes.gate),
    String(bucket.causes.rework),
    String(bucket.causes.unavailable),
  ]);
  const table = chartTableHTML(["Bucket", "Entries", "Retries", "Stuck", "Gate", "Rework", "Unavailable"], rows, title);
  return `<div class="report-retries-chart" id="${esc(flowAnchor(col.column))}-retries" data-report-col="${esc(col.column)}" data-flow-anchor="${esc(flowAnchor(col.column))}" data-retry-column="${esc(col.column)}" data-y-max="${shared.max}" data-chart-measure="retries:${esc(col.column)}">${frame}${table}</div>`;
}

// retriesSmallMultiplesHTML renders one mini chart per column on a shared y scale, with
// change markers passed through the chart annotation primitive and a table view each.
export function retriesSmallMultiplesHTML(input, widths = null) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = retriesByColumn(data);
  const compareRows = new Map(retriesCompare(data).map((row) => [row.column, row]));
  const notice = data.markersError
    ? `<p class="report-retries-markers-error" role="status">Markers unavailable · ${esc(data.markersError)}</p>`
    : "";
  if (!columns.length) return `${notice}${emptyHTML("No columns in this range")}`;
  const markers = data.markersError ? [] : markersInRange(Array.isArray(data.markers) ? data.markers : [], range);
  const rates = [];
  for (const col of columns) for (const bucket of col.buckets) rates.push(bucket.rate);
  const shared = sharedScale(rates, [MINI_PLOT_HEIGHT, 0]);
  const charts = columns
    .map((col) => retriesMiniHTML(col, { range, before: data.before }, shared, compareRows.get(col.column), markers, widthForColumn(widths, col.column)))
    .join("");
  return `${notice}<div class="report-retries-grid" style="display:grid;grid-template-columns:repeat(auto-fit,minmax(280px,1fr));gap:var(--space-4)">${charts}</div>`;
}

// retriesCompareHTML renders the compare strip only when a previous period is present, showing
// both n values and a ratio only where both sides meet the minimum card count.
export function retriesCompareHTML(input) {
  const data = input && typeof input === "object" ? input : {};
  if (!data.before) return "";
  const rows = retriesCompare(data);
  if (!rows.length) return "";
  const tableRows = rows.map((row) => [
    row.title,
    `${formatRate(row.current.rate)} (n=${row.current.n})`,
    `${formatRate(row.before.rate)} (n=${row.before.n})`,
    row.ratio === null ? "—" : `${formatRatio(row.ratio)}×`,
  ]);
  return `<div class="report-retries-compare" data-retries-compare><h4 class="report-subsection-title">Compare with previous period</h4>${tableHTML({
    columns: ["Column", "Current", "Previous", "Ratio"],
    rows: tableRows,
    caption: "Retry rate compare",
  })}</div>`;
}

function retriesFooterHTML(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = normaliseColumns(data.columns);
  const summary = summariseCards(Array.isArray(data.cards) ? data.cards : [], columns, range);
  return `<p class="report-retries-footer">Restarts ${formatCount(summary.global.restarts)} · Strands ${formatCount(summary.global.strands)}</p>`;
}

// retriesSectionHTML composes the Report retries section: optional migration footnote, cause
// key, small multiples with markers, compare strip and separate restart/strand footer counts.
export function retriesSectionHTML(input, widths = null) {
  const data = input && typeof input === "object" ? input : {};
  const footnote = data.approximateBefore
    ? `<p class="report-retries-footnote">Before ${esc(data.approximateBefore)} gateway failures were recorded as agent stuck.</p>`
    : "";
  const legend = legendHTML(CAUSE_SERIES, { stacked: true, always: true });
  return `<section class="report-section" data-report-section="retries"><div class="report-section-head"><h3 class="report-section-title">Retries by column</h3><span class="report-section-meta">Retries per card entering a column</span></div>${footnote}${legend}${retriesSmallMultiplesHTML(data, widths)}${retriesCompareHTML(data)}${retriesFooterHTML(data)}</section>`;
}
