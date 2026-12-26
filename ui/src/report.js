// The Report view's pure model: local-day range selection, per-project preferences and, in later
// commits, report history adaptation, throughput buckets, headline cells and page markup.
import {
  axisHTML,
  bandScale,
  bars,
  chartFrame,
  crossesYear,
  directLabels,
  emptyHTML,
  formatCount,
  formatDate,
  gridHTML,
  headlineHTML,
  labelWidth,
  legendHTML,
  linearScale,
  outcomeColour,
  rangeControlHTML,
  seriesColour,
  stackedArea,
  tableHTML,
} from "./charts";
import { displayName } from "./column";
import { HOLDING_COLUMNS, cfdSeries } from "./cfd";
import { esc } from "./html";
import { burnupHTML } from "./burnup";
import { cycleHeadline, cycleSectionHTML, cycleSpark } from "./cycletime";
import { flowSVG } from "./flow";
import { retriesHeadlines, retriesSectionHTML, retriesSpark } from "./retries";

export const RANGES = Object.freeze([
  Object.freeze({ id: "7d", days: 7, label: "7d" }),
  Object.freeze({ id: "30d", days: 30, label: "30d" }),
  Object.freeze({ id: "90d", days: 90, label: "90d" }),
  Object.freeze({ id: "all", days: null, label: "All" }),
  Object.freeze({ id: "custom", label: "Custom" }),
]);

const DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

const pad = (n) => String(n).padStart(2, "0");

// localCalendar keeps every day boundary on the browser's local calendar. Adding days rebuilds
// the Date from local components so DST changes produce 23- and 25-hour days.
export const localCalendar = Object.freeze({
  startOfDay(ms) {
    const d = new Date(ms);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate()).getTime();
  },
  addDays(ms, n) {
    const d = new Date(ms);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate() + n, d.getHours(), d.getMinutes(), d.getSeconds(), d.getMilliseconds()).getTime();
  },
  dayKey(ms) {
    const d = new Date(ms);
    return `${d.getFullYear()}-${pad(d.getMonth() + 1)}-${pad(d.getDate())}`;
  },
  dayEnd(ms) {
    const d = new Date(ms);
    return new Date(d.getFullYear(), d.getMonth(), d.getDate() + 1).getTime();
  },
});

function dayOrdinal(ms) {
  const d = new Date(ms);
  return Math.floor(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate()) / 86400000);
}

function parseDay(value, cal = localCalendar) {
  if (typeof value !== "string") return null;
  const m = DAY_RE.exec(value);
  if (!m) return null;
  const year = Number(m[1]);
  const month = Number(m[2]);
  const date = Number(m[3]);
  const probe = new Date(year, month - 1, date);
  if (probe.getFullYear() !== year || probe.getMonth() !== month - 1 || probe.getDate() !== date) return null;
  return cal.startOfDay(probe.getTime());
}

function dayLabel(cal, from, to) {
  const last = cal.addDays(to, -1);
  const a = `${cal.dayKey(from)}T00:00:00Z`;
  const b = `${cal.dayKey(last)}T00:00:00Z`;
  const year = crossesYear(a, b);
  return `${formatDate(a, { year })} – ${formatDate(b, { year })}`;
}

function rangeOf(preset, from, to, cal) {
  return { preset, from, to, days: dayOrdinal(to) - dayOrdinal(from), label: dayLabel(cal, from, to) };
}

function presetRange(rangeID, now, cal) {
  const spec = RANGES.find((r) => r.id === rangeID);
  const today = cal.startOfDay(now);
  const from = cal.addDays(today, -(spec.days - 1));
  const to = cal.addDays(today, 1);
  return rangeOf(rangeID, from, to, cal);
}

function earliestEventDay(history, cal) {
  const events = Array.isArray(history?.events) ? history.events : [];
  let earliest = null;
  for (const event of events) {
    const at = typeof event?.at === "number" ? event.at : Date.parse(event?.at);
    if (!Number.isFinite(at)) continue;
    if (earliest === null || at < earliest) earliest = at;
  }
  return earliest === null ? null : cal.startOfDay(earliest);
}

// defaultRange is the 30-day cap window, clamped forward to the first recorded event when that
// event falls inside the cap. A history that starts before the cap leaves the full 30 days.
function defaultRange(now, cal, history = null) {
  const today = cal.startOfDay(now);
  const to = cal.addDays(today, 1);
  const capFrom = cal.addDays(today, -29);
  const earliest = earliestEventDay(history, cal);
  const from = earliest !== null && earliest > capFrom && earliest < to ? earliest : capFrom;
  return rangeOf("default", from, to, cal);
}

// rangeFor resolves the saved preference to a half-open local-day window [from, to). A missing
// or invalid preference follows recorded history up to 30 days; custom dates that are missing,
// malformed or reversed fall back to that same default window.
export function rangeFor(prefs, now, calendar = localCalendar, history = null) {
  const cal = calendar || localCalendar;
  const raw = prefs?.range;
  const choice = raw === null || raw === undefined ? "default" : RANGES.some((r) => r.id === raw) ? raw : "default";
  if (choice === "custom") {
    const from = parseDay(prefs?.custom?.from, cal);
    const toDay = parseDay(prefs?.custom?.to, cal);
    if (from !== null && toDay !== null && from <= toDay) {
      return rangeOf("custom", from, cal.addDays(toDay, 1), cal);
    }
    return defaultRange(now, cal, history);
  }
  if (choice === "all") {
    const today = cal.startOfDay(now);
    const to = cal.addDays(today, 1);
    const earliest = earliestEventDay(history, cal);
    const from = earliest === null ? cal.addDays(today, -1) : earliest;
    if (earliest !== null && from >= to) return rangeOf("all", today, to, cal);
    return rangeOf("all", from, to, cal);
  }
  if (choice === "default") return defaultRange(now, cal, history);
  return presetRange(choice, now, cal);
}

// previousRange is the equal-length window of local days immediately before range.from.
export function previousRange(range, calendar = localCalendar) {
  const cal = calendar || localCalendar;
  const from = cal.addDays(range.from, -range.days);
  return rangeOf(range.preset, from, range.from, cal);
}

export function reportKey(project) {
  return `harness:report:${project}`;
}

const DEFAULT_PREFS = Object.freeze({ range: null, custom: null, compare: false });

function normalizeCustom(custom) {
  if (!custom || typeof custom !== "object" || Array.isArray(custom)) return null;
  const from = parseDay(custom.from);
  const to = parseDay(custom.to);
  if (from === null || to === null || from > to) return null;
  return { from: custom.from, to: custom.to };
}

// normalizePrefs keeps only valid range, custom and compare fields, defaulting each bad field.
export function normalizeReportPrefs(prefs) {
  if (!prefs || typeof prefs !== "object" || Array.isArray(prefs)) return { ...DEFAULT_PREFS };
  const range = RANGES.some((r) => r.id === prefs.range) ? prefs.range : null;
  const custom = normalizeCustom(prefs.custom);
  const compare = typeof prefs.compare === "boolean" ? prefs.compare : false;
  return { range, custom, compare };
}

export function loadReportPrefs(storage, project) {
  let raw;
  try {
    raw = storage?.getItem(reportKey(project));
  } catch {
    return { ...DEFAULT_PREFS };
  }
  if (!raw) return { ...DEFAULT_PREFS };
  try {
    return normalizeReportPrefs(JSON.parse(raw));
  } catch {
    return { ...DEFAULT_PREFS };
  }
}

export function saveReportPrefs(storage, project, prefs) {
  const normal = normalizeReportPrefs(prefs);
  storage?.setItem(reportKey(project), JSON.stringify(normal));
  return normal;
}

// reportQuery builds the GET /report path for a half-open local-day window, sending the
// boundaries as UTC RFC 3339 instants.
export function reportQuery(project, board, range) {
  const q = new URLSearchParams();
  q.set("project", project);
  q.set("board", board);
  q.set("from", new Date(range.from).toISOString());
  q.set("to", new Date(range.to).toISOString());
  return `/report?${q.toString()}`;
}

// adaptReport turns the wire payload into the report history the CFD and throughput models
// consume. Cards carry opening_column explicitly; a card without it is an error.
export function adaptReport(payload, board = null) {
  if (!payload || typeof payload !== "object" || !Array.isArray(payload.cards)) {
    throw new Error("malformed report response");
  }
  const boardColumns = Array.isArray(board?.columns) ? board.columns : null;
  const columns = [];
  const seen = new Set();
  const addColumn = (col) => {
    if (!col?.id || seen.has(col.id)) return;
    seen.add(col.id);
    columns.push({ id: col.id, label: col.label || displayName(col.id), action: col.action ?? null });
  };
  if (boardColumns) {
    for (const col of boardColumns) addColumn({ id: col.id, label: displayName(col.id), action: col.action ?? null });
  } else {
    for (const id of Array.isArray(payload.columns) ? payload.columns : []) addColumn({ id, label: displayName(id), action: null });
  }
  const opening = {};
  const events = [];
  for (const card of payload.cards) {
    if (typeof card?.opening_column !== "string" || !card.opening_column) {
      throw new Error(`report is missing opening_column for ${card?.id ?? "a card"}`);
    }
    opening[card.id] = card.opening_column;
    for (const event of Array.isArray(card.events) ? card.events : []) {
      if (event?.kind !== "transition" && event?.kind !== "rework") continue;
      if (!event.to) continue;
      events.push({
        at: event.at,
        card: card.id,
        from: event.kind === "rework" ? event.column || "" : event.from || "",
        to: event.to,
        kind: event.kind,
      });
    }
  }
  // Closed is a pipeline destination, not a removed board column; add it when history uses it.
  if ([...Object.values(opening), ...events.map((e) => e.to)].includes("closed") && !seen.has("closed")) {
    addColumn({ id: "closed", label: "Closed", action: null });
  }
  events.sort((a, b) => Date.parse(a.at) - Date.parse(b.at));
  return {
    from: payload.from || "",
    to: payload.to || "",
    columns,
    opening,
    events,
    markers: Array.isArray(payload.markers) ? payload.markers : [],
  };
}

// fetchReport fetches one range's wire report and adapts it against the board snapshot.
export async function fetchReport(project, board, range, { api: requestApi, snapshot = null, ...opts } = {}) {
  if (typeof requestApi !== "function") throw new Error("report fetcher is not configured");
  const payload = await requestApi(project, board, range, opts);
  return adaptReport(payload, snapshot);
}

function localDayLabel(cal, ms, year) {
  return formatDate(`${cal.dayKey(ms)}T00:00:00Z`, { year });
}

// throughputSeries counts transitions to closed in local-day buckets up to 31 days and in
// range-relative 7-day buckets beyond that. Week boundaries follow the range start, not ISO weeks.
export function throughputSeries(history, range, calendar = localCalendar, { bucket } = {}) {
  const cal = calendar || localCalendar;
  const mode = bucket || (range.days <= 31 ? "day" : "week");
  const from = cal.startOfDay(range.from);
  const end = cal.startOfDay(range.to);
  const year = crossesYear(`${cal.dayKey(from)}T00:00:00Z`, `${cal.dayKey(cal.addDays(end, -1))}T00:00:00Z`);
  const buckets = [];
  if (mode === "day") {
    for (let at = from; at < end; at = cal.dayEnd(at)) {
      const next = cal.dayEnd(at);
      buckets.push({ from: at, to: next, label: localDayLabel(cal, at, year), count: 0 });
    }
  } else {
    for (let at = from; at < end; at = cal.addDays(at, 7)) {
      const candidate = cal.addDays(at, 7);
      const next = candidate < end ? candidate : end;
      buckets.push({ from: at, to: next, label: localDayLabel(cal, at, year), count: 0 });
    }
  }
  const events = Array.isArray(history?.events) ? history.events : [];
  for (const event of events) {
    if (event?.to !== "closed") continue;
    if (event.kind && event.kind !== "transition") continue;
    const at = typeof event.at === "number" ? event.at : Date.parse(event.at);
    if (!Number.isFinite(at)) continue;
    for (const bucket of buckets) {
      if (at >= bucket.from && at < bucket.to) {
        bucket.count += 1;
        break;
      }
    }
  }
  const total = buckets.reduce((sum, b) => sum + b.count, 0);
  return { bucket: mode, buckets, total, n: total };
}

function deltaCell(n, prevN, compare) {
  if (!compare) return { delta: null, deltaText: "", text: "", better: null };
  const delta = n - prevN;
  if (delta === 0) return { delta: 0, deltaText: "no change", text: "no change", better: null };
  const text = `${delta > 0 ? "↑" : "↓"} ${formatCount(Math.abs(delta))} vs previous`;
  return { delta, deltaText: text, text, better: delta > 0 };
}

function pendingCell(key, label) {
  return { key, label, n: null, value: "—", spark: [], delta: null, deltaText: "", text: "", better: null, pending: true };
}

function metricCell(key, label, stats, spark) {
  return {
    key,
    label,
    n: stats.n,
    value: stats.display,
    spark: Array.isArray(spark) ? spark : [],
    delta: stats.delta,
    deltaText: stats.deltaText,
    text: stats.deltaText,
    better: stats.better,
    pending: false,
  };
}

// headlineModel lays out the four fixed headline cells: throughput from the range buckets,
// p50 delivery from the cycle-time input and retries/rework from the retries input, each with
// n on the label line and a sparkline of the same metric at bucket resolution.
export function headlineModel({ throughput, previous = null, compare = false, smallN = 5, retries = null, cycle = null } = {}) {
  const series = throughput || { buckets: [], total: 0, n: 0 };
  const n = series.n ?? series.total ?? 0;
  const prevN = previous?.n ?? previous?.total ?? 0;
  const delta = deltaCell(n, prevN, !!compare);
  const empty = n === 0;
  const small = n < smallN;
  const hasCycle = !!cycle && typeof cycle === "object";
  const hasRetries = !!retries && typeof retries === "object";
  const cycleStats = hasCycle ? cycleHeadline(cycle) : null;
  const retryStats = hasRetries ? retriesHeadlines(retries) : null;
  const cells = [
    {
      key: "throughput",
      label: "Throughput",
      n,
      value: formatCount(n),
      pending: false,
      spark: (series.buckets || []).map((b) => b.count),
      ...delta,
    },
    cycleStats
      ? metricCell("p50", "p50 delivery", cycleStats, cycleSpark(cycle).values)
      : pendingCell("p50", "p50 delivery"),
    retryStats
      ? metricCell("retries", "Retries per card", retryStats.retries, retriesSpark(retries, "retries").values)
      : pendingCell("retries", "Retries per card"),
    retryStats
      ? metricCell("rework", "Rework rate", retryStats.rework, retriesSpark(retries, "rework").values)
      : pendingCell("rework", "Rework rate"),
  ];
  return {
    n,
    prevN,
    compare: !!compare,
    empty,
    small,
    note: empty ? "No cards closed in this range" : `n = ${n}`,
    trend: small ? null : `${formatCount(Math.round(n))} cards closed`,
    cells,
  };
}

const CHART_WIDTH = 640;
const CHART_HEIGHT = 220;
const CHART_TOP = 16;
const PLOT_HEIGHT = 168;

const chartWidth = (width) => (typeof width === "number" && Number.isFinite(width) && width > 0 ? width : CHART_WIDTH);

function tickIndices(count, max) {
  if (count <= 0) return [];
  if (count <= max) return Array.from({ length: count }, (_, i) => i);
  const out = [];
  for (let i = 0; i < max; i++) out.push(Math.round((i * (count - 1)) / (max - 1)));
  return [...new Set(out)];
}

function axisTickWidth(max) {
  const text = Number.isInteger(max) ? formatCount(max) : String(Number(max.toPrecision(6)));
  return labelWidth(text);
}

// changedChartWidths compares measured chart container widths and returns only valid widths
// that moved since the previous paint, so resize observers repaint on real changes only.
export function changedChartWidths(previous, measured) {
  const prev = previous && typeof previous === "object" && !Array.isArray(previous) ? previous : {};
  const next = measured && typeof measured === "object" && !Array.isArray(measured) ? measured : {};
  const changed = {};
  for (const [key, raw] of Object.entries(next)) {
    if (typeof raw !== "number" || !Number.isFinite(raw) || raw <= 0) continue;
    const old = prev[key];
    if (typeof old === "number" && Number.isFinite(old) && old > 0 && Math.abs(old - raw) < 0.5) continue;
    changed[key] = raw;
  }
  return changed;
}

function seriesColours(columns) {
  const groups = new Map();
  for (const col of columns) {
    const key = col.action ?? "other";
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(col);
  }
  const colours = new Map();
  for (const group of groups.values()) {
    group.forEach((col, i) => colours.set(col.id, seriesColour(col.action, i, group.length)));
  }
  return colours;
}

function chartTableHTML(columns, rows, caption) {
  return `<details class="chart-table-details"><summary>View as table</summary>${tableHTML({ columns, rows, caption })}</details>`;
}

// cfdChartHTML draws the cumulative flow stack through the shared chart primitives: stacked
// areas, grid, axis, direct right-edge band labels and an optional ghost of the previous range.
export function cfdChartHTML(series, { compare = false, previous = null, label = "", width = CHART_WIDTH } = {}) {
  const days = Array.isArray(series?.days) ? series.days : [];
  const cols = (Array.isArray(series?.columns) ? series.columns : []).filter((col) => !HOLDING_COLUMNS.has(col.id));
  const prev = compare && previous ? previous : null;
  const n = series?.n ?? 0;
  const prevN = previous?.n ?? 0;
  const maxY = Math.max(1, series?.maxY ?? 0, prev?.maxY ?? 0);
  const totalWidth = chartWidth(width);
  const ticks = linearScale([0, maxY], [PLOT_HEIGHT, 0]).ticks(4);
  const left = Math.max(24, Math.ceil(Math.max(0, ...ticks.map(axisTickWidth)) + 16));
  const labelW = Math.max(0, ...cols.map((col) => labelWidth(col.label)));
  const right = Math.max(16, Math.min(Math.ceil(labelW + 16), Math.max(16, totalWidth - left - 40)));
  const plotWidth = Math.max(40, totalWidth - left - right);
  const xScale = linearScale([0, Math.max(1, days.length - 1)], [0, plotWidth]);
  const yScale = linearScale([0, maxY], [PLOT_HEIGHT, 0]);
  const colours = seriesColours(cols);
  const pointsFor = (values) => days.map((_, i) => ({ x: i, y: (values || [])[i] ?? 0 }));
  const currentBands = cols.map((col) => ({ key: col.id, colour: colours.get(col.id), points: pointsFor(col.values) }));
  let ghost = "";
  if (prev) {
    const prevCols = new Map((Array.isArray(prev.columns) ? prev.columns : []).map((col) => [col.id, col]));
    const ghostBands = cols.map((col) => ({
      key: `${col.id}-compare`,
      colour: colours.get(col.id),
      compare: true,
      points: pointsFor(prevCols.get(col.id)?.values),
    }));
    ghost = stackedArea(ghostBands, { xScale, yScale });
  }
  const area = stackedArea(currentBands, { xScale, yScale });
  const grid = gridHTML(ticks, yScale, { width: plotWidth });
  const axis = axisHTML(ticks, yScale, { width: plotWidth });
  let running = 0;
  const labelItems = [];
  for (const col of cols) {
    const values = col.values || [];
    const last = values[values.length - 1] || 0;
    const middle = running + last / 2;
    running += last;
    labelItems.push({ name: col.label, colour: colours.get(col.id), y: yScale.at(middle) });
  }
  const labels = directLabels(labelItems, {
    height: PLOT_HEIGHT,
    minGap: 12,
    right: plotWidth + right - 8,
  });
  const historyFrom = typeof series?.historyFrom === "string" ? series.historyFrom : "";
  const leadNote =
    historyFrom && days.length && historyFrom > (days[0] || "")
      ? `<text class="chart-label chart-lead-note" x="4" y="14" text-anchor="start" fill="var(--muted)">No history before ${esc(formatDate(`${historyFrom}T00:00:00Z`))}</text>`
      : "";
  const year = crossesYear(`${days[0] ?? ""}T00:00:00Z`, `${days[days.length - 1] ?? ""}T00:00:00Z`);
  const dateW = labelWidth(formatDate(`${days[0] ?? ""}T00:00:00Z`, { year }));
  const maxTicks = Math.max(2, Math.floor(plotWidth / Math.max(24, dateW + 18)));
  const xLabels = tickIndices(days.length, maxTicks)
    .map((i) => {
      const day = days[i];
      const anchor = i === 0 ? "start" : i === days.length - 1 ? "end" : "middle";
      const x = xScale.at(i).toFixed(2);
      return `<text class="chart-label" x="${x}" y="${PLOT_HEIGHT + 20}" text-anchor="${anchor}" fill="var(--muted)">${esc(formatDate(`${day}T00:00:00Z`, { year }))}</text>`;
    })
    .join("");
  const body = `<g transform="translate(${left} ${CHART_TOP})">${grid}${axis}${ghost}${area}${labels}${leadNote}${xLabels}</g>`;
  const title = series?.finding || "Cumulative flow";
  const parts = [];
  if (label) parts.push(label);
  parts.push("Cards in each column, end of local day");
  parts.push(`n = ${n}`);
  if (compare) parts.push(`prev n = ${prevN}`);
  const subtitle = parts.join(" · ");
  const legend = legendHTML(
    cols.map((col) => ({ key: col.id, label: col.label, colour: colours.get(col.id) })),
    { stacked: true },
  );
  const rows = days.map((day, i) => [day, ...cols.map((col) => String((col.values || [])[i] ?? 0))]);
  const frame = chartFrame({
    title,
    subtitle,
    ariaLabel: title,
    width: totalWidth,
    height: CHART_HEIGHT,
    body,
  });
  return `<div class="report-chart" data-chart="cfd" data-chart-measure="cfd">${legend}${frame}${chartTableHTML(["Day", ...cols.map((col) => col.label)], rows, title)}</div>`;
}

// throughputChartHTML draws closed-card counts as bars, with the previous range ghosted behind
// when compare is on. Empty and small-n states follow the Charts section of docs/ui-ux.md.
export function throughputChartHTML(series, { compare = false, previous = null, label = "", smallN = 5, width = CHART_WIDTH } = {}) {
  const buckets = Array.isArray(series?.buckets) ? series.buckets : [];
  const prevBuckets = Array.isArray(previous?.buckets) ? previous.buckets : [];
  const n = series?.n ?? series?.total ?? 0;
  const prevN = previous?.n ?? previous?.total ?? 0;
  const small = n < smallN;
  const title = n > 0 && !small ? `${formatCount(n)} cards closed` : "Throughput";
  const parts = [];
  if (label) parts.push(label);
  parts.push(`Cards closed per ${series?.bucket === "week" ? "week" : "day"}`);
  parts.push(`n = ${n}`);
  if (compare) parts.push(`prev n = ${prevN}`);
  const subtitle = parts.join(" · ");
  const totalWidth = chartWidth(width);
  if (n === 0) {
    const empty = `<figure class="chart chart-empty"><figcaption class="chart-title">${esc(title)}</figcaption><p class="chart-subtitle">${esc(subtitle)}</p>${emptyHTML("No cards closed in this range")}</figure>`;
    return `<div class="report-chart" data-chart="throughput" data-chart-measure="throughput">${empty}</div>`;
  }
  const labels = buckets.map((bucket) => bucket.label);
  let maxValue = 1;
  for (const bucket of buckets) {
    const count = Number(bucket.count) || 0;
    if (count > maxValue) maxValue = count;
  }
  if (compare) {
    for (const bucket of prevBuckets) {
      const count = Number(bucket.count) || 0;
      if (count > maxValue) maxValue = count;
    }
  }
  const left = Math.max(24, Math.ceil(axisTickWidth(maxValue) + 16));
  const right = 12;
  const plotWidth = Math.max(40, totalWidth - left - right);
  const band = bandScale(labels, [0, plotWidth], 0.3);
  const yScale = linearScale([0, maxValue], [PLOT_HEIGHT, 0]);
  const ticks = yScale.ticks(4);
  const grid = gridHTML(ticks, yScale, { width: plotWidth });
  const axis = axisHTML(ticks, yScale, { width: plotWidth });
  let ghost = "";
  if (compare) {
    ghost = bars(
      buckets.map((bucket, i) => ({
        label: bucket.label,
        value: Number(prevBuckets[i]?.count) || 0,
        colour: outcomeColour("closed"),
        compare: true,
      })),
      { band, yScale },
    );
  }
  const current = bars(
    buckets.map((bucket) => ({
      label: bucket.label,
      value: Number(bucket.count) || 0,
      colour: outcomeColour("closed"),
    })),
    { band, yScale },
  );
  const bucketW = Math.max(0, ...labels.map((value) => labelWidth(value)));
  const maxTicks = Math.max(2, Math.floor(plotWidth / Math.max(24, bucketW + 18)));
  const xLabels = tickIndices(buckets.length, maxTicks)
    .map((i) => {
      const tick = band.ticks[i];
      const x = (band.at(tick.label) + band.band / 2).toFixed(2);
      return `<text class="chart-label" x="${x}" y="${PLOT_HEIGHT + 20}" text-anchor="middle" fill="var(--muted)">${esc(tick.label)}</text>`;
    })
    .join("");
  const body = `<g transform="translate(${left} ${CHART_TOP})">${grid}${axis}${ghost}${current}${xLabels}</g>`;
  const ariaLabel = `${small ? "Throughput" : `${formatCount(n)} cards closed`}, n = ${n}${compare ? `, prev n = ${prevN}` : ""}`;
  const frame = chartFrame({
    title,
    subtitle,
    ariaLabel,
    width: totalWidth,
    height: CHART_HEIGHT,
    body,
  });
  const rows = buckets.map((bucket) => [bucket.label, String(Number(bucket.count) || 0)]);
  return `<div class="report-chart" data-chart="throughput" data-chart-measure="throughput">${frame}${chartTableHTML(["Date", "Cards closed"], rows, title)}</div>`;
}

export function reportControlsHTML(prefs, range) {
  const row = rangeControlHTML({
    options: RANGES.map((entry) => ({ id: entry.id, label: entry.label })),
    active: prefs.range,
    compare: prefs.compare,
  });
  let custom = "";
  if (prefs.range === "custom") {
    const chosen = normalizeCustom(prefs.custom) || {
      from: localCalendar.dayKey(range.from),
      to: localCalendar.dayKey(localCalendar.addDays(range.to, -1)),
    };
    custom = `<div class="report-custom-range"><label class="report-custom-label">From <input type="date" data-report-custom="from" value="${esc(chosen.from)}" aria-label="From date"></label><label class="report-custom-label">To <input type="date" data-report-custom="to" value="${esc(chosen.to)}" aria-label="To date"></label></div>`;
  }
  return `<div class="report-controls">${row}${custom}</div>`;
}

export function headlineStripHTML(model) {
  const cells = Array.isArray(model?.cells) ? model.cells : [];
  const html = cells
    .map((cell) =>
      headlineHTML({
        label: cell.label,
        n: cell.n ?? null,
        value: cell.value,
        spark: cell.spark,
        delta: cell.deltaText == null ? cell.text || "" : cell.deltaText,
        deltaBetter: cell.better,
        pending: cell.pending,
      }),
    )
    .join("");
  return `<section class="report-headline" aria-label="Headline figures">${html}</section>`;
}

// reportPageModel computes the CFD and throughput series once for the current and (when
// comparing) previous range, plus the four headline cells.
export function reportPageModel({
  history = null,
  previousHistory = null,
  range = null,
  previous = null,
  prefs = null,
  calendar = localCalendar,
  now = Date.now(),
  loading = false,
  error = "",
  smallN = 5,
  clock = "lead",
  retries = null,
  cycle = null,
  flow = null,
  burnupCards = null,
} = {}) {
  const cal = calendar || localCalendar;
  const prefsNorm = normalizeReportPrefs(prefs);
  const window = range || rangeFor(prefsNorm, now, cal, history);
  const previousWindow = previous || previousRange(window, cal);
  const compare = prefsNorm.compare;
  const cfd = history ? cfdSeries(history, window, cal) : null;
  const previousCfd = compare && previousHistory ? cfdSeries(previousHistory, previousWindow, cal) : null;
  const throughput = history ? throughputSeries(history, window, cal) : null;
  const previousThroughput = compare && previousHistory ? throughputSeries(previousHistory, previousWindow, cal) : null;
  const headline = headlineModel({
    throughput: throughput || { buckets: [], total: 0, n: 0 },
    previous: previousThroughput,
    compare,
    smallN,
    retries,
    cycle,
  });
  return {
    prefs: prefsNorm,
    range: window,
    previousRange: previousWindow,
    compare,
    loading: !!loading,
    error: error || "",
    history,
    previousHistory,
    cfd,
    previousCfd,
    throughput,
    previousThroughput,
    headline,
    smallN,
    clock: clock === "delivery" ? "delivery" : "lead",
    retries,
    cycle,
    flow,
    burnupCards,
  };
}

export function reportPageHTML(model, widths = null) {
  const m = model || {};
  const map = widths && typeof widths === "object" ? widths : m.widths && typeof m.widths === "object" ? m.widths : {};
  const prefs = m.prefs || normalizeReportPrefs(null);
  const range = m.range || rangeFor(prefs, Date.now(), localCalendar);
  const controls = reportControlsHTML(prefs, range);
  let content;
  if (m.loading) {
    content = `<p class="report-loading" role="status">Loading report…</p>`;
  } else if (m.error) {
    content = `<div class="report-error" role="alert"><p>${esc(m.error)}</p><button type="button" class="report-retry" data-action="report-retry">Retry</button></div>`;
  } else {
    const cfd = m.cfd;
    const throughput = m.throughput;
    const compare = !!m.compare;
    const previousCfd = m.previousCfd || null;
    const previousThroughput = m.previousThroughput || null;
    const flow = m.flow
      ? `<section class="report-section report-flow" data-report-section="flow">${flowSVG(m.flow, map.flow ?? null)}</section>`
      : "";
    const retries = m.retries ? retriesSectionHTML(m.retries) : "";
    const cycle = m.cycle ? cycleSectionHTML(m.cycle, { clock: m.clock || "lead", widths: map }, map) : "";
    const burnup = m.burnup
      ? `<section class="report-section" data-report-section="burnup">${burnupHTML(m.burnup, map.burnup ?? null)}</section>`
      : "";
    content = `${headlineStripHTML(m.headline)}${flow}<div class="report-grid-2 report-flow-pair"><section class="report-section" data-report-section="cfd">${cfdChartHTML(cfd, { compare, previous: previousCfd, label: range.label, width: map.cfd })}</section><section class="report-section" data-report-section="throughput">${throughputChartHTML(throughput, { compare, previous: previousThroughput, label: range.label, smallN: m.smallN, width: map.throughput })}</section></div>${retries}${cycle}${burnup}`;
  }
  return `<div class="report-body">${controls}${content}</div>`;
}
