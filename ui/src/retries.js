// Pure retry model for the Report view: normalises report history, counts entries and retries
// per column with trailing 7-day windows, filters change markers and builds retry headlines.
// All time arithmetic is UTC from explicit range boundaries; there is no DOM or host clock.
import {
  bandScale,
  chartFrame,
  crossesYear,
  directLabels,
  emptyHTML,
  formatCount,
  formatDate,
  formatPercent,
  horizontalStackedBars,
  legendHTML,
  lineSeries,
  outcomeColour,
  plotHTML,
  seriesColour,
  sharedScale,
  tableHTML,
} from "./charts";
import { displayName } from "./column";
import { esc } from "./html";
import { flowAnchor } from "./flow";
import { localCalendar } from "./report";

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
const CHART_WIDTH = 720;
const CHART_HEIGHT = 240;
const CHART_LEFT = 52;
const CHART_TOP = 32;
const CHART_PLOT_WIDTH = 572;
const CHART_PLOT_HEIGHT = 180;
const MARKER_TRACK_Y = -12;
const CAUSE_WIDTH = 200;
const CAUSE_HEIGHT = 20;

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
        out.push({ id: col, title: displayName(col), action: null });
      }
    } else if (col && typeof col === "object" && typeof col.id === "string" && col.id && !seen.has(col.id)) {
      seen.add(col.id);
      out.push({
        id: col.id,
        title: col.title || col.label || displayName(col.id),
        action: typeof col.action === "string" && col.action ? col.action : null,
      });
    }
  }
  return out;
}

function reportColumns(report, cards) {
  const out = [];
  const seen = new Set();
  const add = (id, title, action = null) => {
    if (typeof id !== "string" || !id || HOLDING_COLUMNS.has(id) || seen.has(id)) return;
    seen.add(id);
    out.push({ id, title: title || displayName(id), action: typeof action === "string" && action ? action : null });
  };
  for (const col of Array.isArray(report.columns) ? report.columns : []) {
    if (typeof col === "string") add(col);
    else if (col && typeof col === "object") add(col.id, col.title || col.label, col.action);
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
      action: col.action,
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
  let deltaText = "";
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

// retriesSpark returns the per-bucket retry (or rework) rate per entering card, skipping
// buckets with no entries, so headline sparklines reuse the per-card retry definition.
export function retriesSpark(input, kind = "retries") {
  const selectedKind = kind === "rework" ? "rework" : "retries";
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = normaliseColumns(data.columns);
  const cards = normaliseCards(data.cards);
  if (!cards.length || !columns.length) return { kind: selectedKind, values: [], n: 0 };
  const current = new Set(columns.map((col) => col.id));
  const items = scanCards(cards);
  const values = [];
  for (const frame of bucketWindows(range)) {
    const entered = new Set();
    for (const entry of items.entries) {
      if (entry.at >= frame.from && entry.at < frame.to && current.has(entry.column)) entered.add(entry.card);
    }
    if (!entered.size) continue;
    let retries = 0;
    for (const retry of items.retries) {
      if (retry.at < frame.from || retry.at >= frame.to) continue;
      if (selectedKind === "rework" && retry.cause !== "rework") continue;
      retries += 1;
    }
    values.push(retries / entered.size);
  }
  return { kind: selectedKind, values, n: values.length };
}

export { CAUSE_KEYS };

function formatRatio(value) {
  return String(Number(value.toFixed(2)));
}

function chartTableHTML(columns, rows, caption) {
  return `<details class="chart-table-details"><summary>View as table</summary>${tableHTML({ columns, rows, caption })}</details>`;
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

// mergeMarkersByDay groups filtered markers by local day, preserving commit order within
// each day (sorted by timestamp, stable) and returning end-of-day x positions sorted by day.
export function mergeMarkersByDay(markers, calendar = localCalendar) {
  const cal = calendar || localCalendar;
  const grouped = new Map();
  const sorted = (Array.isArray(markers) ? markers : [])
    .map((marker, index) => ({ marker, index, at: msOf(marker?.at) }))
    .filter((entry) => entry.marker && typeof entry.marker === "object" && Number.isFinite(entry.at))
    .sort((a, b) => a.at - b.at || a.index - b.index);
  for (const { marker, at } of sorted) {
    const dayStart = cal.startOfDay(at);
    const day = cal.dayKey(dayStart);
    if (!grouped.has(day)) grouped.set(day, { day, dayStart, items: [] });
    grouped.get(day).items.push({
      subject: typeof marker.subject === "string" ? marker.subject : "",
      areas: Array.isArray(marker.areas) ? marker.areas.slice() : [],
    });
  }
  return [...grouped.values()]
    .sort((a, b) => a.day.localeCompare(b.day))
    .map((group) => ({
      day: group.day,
      x: cal.dayEnd(group.dayStart),
      count: group.items.length,
      items: group.items,
    }));
}

function truncateSubject(subject) {
  const text = String(subject ?? "").trim() || "Change";
  return text.length > 18 ? `${text.slice(0, 18)}…` : text;
}

function markerOverlay(markers, buckets, band) {
  const xScale = markerScale(buckets, band);
  const days = mergeMarkersByDay(markers);
  const latest = days.length - 1;
  const annotations = days.map((entry, index) => {
    const annotation = {
      x: entry.x,
      day: formatDate(`${entry.day}T00:00:00Z`),
      count: entry.count,
      details: entry.items,
    };
    if (index === latest) {
      const last = entry.items[entry.items.length - 1];
      annotation.label = truncateSubject(last.subject);
    }
    return annotation;
  });
  return { annotations, xScale };
}

function activeColours(columns) {
  const groups = new Map();
  for (const col of columns) {
    const key = col.action ?? "other";
    if (!groups.has(key)) groups.set(key, []);
    groups.get(key).push(col);
  }
  const colours = new Map();
  for (const group of groups.values()) {
    group.forEach((col, index) => colours.set(col.column, seriesColour(col.action, index, group.length)));
  }
  return colours;
}

function idleLine(columns) {
  if (!columns.length) return "";
  return `<p class="report-retries-idle">No retries: ${esc(columns.map((col) => col.title || displayName(col.column)).join(", "))}</p>`;
}

function retriesBeforeColumns(data) {
  if (!data.before || typeof data.before !== "object") return new Map();
  const before = retriesByColumn({
    columns: Array.isArray(data.columns) ? data.columns : [],
    cards: Array.isArray(data.before.cards) ? data.before.cards : [],
    range: data.before.range,
  });
  return new Map(before.map((col) => [col.column, col]));
}

function retriesBarsHTML(active, colours, beforeByColumn, shared, band, markers) {
  const overlay = markerOverlay(markers, active[0].buckets, band);
  let marks = "";
  const labels = [];
  for (const col of active) {
    const colour = colours.get(col.column) || seriesColour(col.action, 0, 1);
    const points = col.buckets.map((bucket, index) => ({
      x: band.at(bucket.label) + band.band / 2,
      y: shared.scale.at(bucket.rate),
    })).filter((point) => Number.isFinite(point.x) && Number.isFinite(point.y));
    const before = beforeByColumn.get(col.column);
    let ghost = "";
    if (before) {
      const count = Math.min(col.buckets.length, before.buckets.length);
      const ghostPoints = [];
      for (let i = 0; i < count; i++) {
        const bucket = before.buckets[i];
        const x = band.at(col.buckets[i].label) + band.band / 2;
        const y = shared.scale.at(bucket.rate);
        if (Number.isFinite(x) && Number.isFinite(y)) ghostPoints.push({ x, y });
      }
      ghost = lineSeries(ghostPoints, { colour, compare: true, lastDot: false });
    }
    const line = lineSeries(points, { colour });
    if (points.length) labels.push({ name: col.title || displayName(col.column), colour, y: points[points.length - 1].y });
    const anchor = flowAnchor(col.column);
    marks += `<g class="chart-series" data-series-col="${esc(col.column)}" data-retry-column="${esc(col.column)}" data-report-col="${esc(col.column)}" data-flow-anchor="${esc(anchor)}" id="${esc(anchor)}-retries">${ghost}${line}</g>`;
  }
  const direct = directLabels(labels, { height: CHART_PLOT_HEIGHT, minGap: 14, right: CHART_PLOT_WIDTH + 8 });
  return { marks: marks + direct, overlay };
}

function retriesTableHTML(active, beforeByColumn, hasBefore) {
  const columns = ["Column", "Bucket", "n", "Retries", "Rate"];
  if (hasBefore) columns.push("Previous");
  columns.push("Stuck", "Gate", "Rework", "Unavailable");
  const rows = [];
  for (const col of active) {
    const before = beforeByColumn.get(col.column);
    for (let i = 0; i < col.buckets.length; i++) {
      const bucket = col.buckets[i];
      const row = [
        col.title || displayName(col.column),
        bucket.label,
        String(bucket.entries),
        String(bucket.retries),
        formatRate(bucket.rate),
      ];
      if (hasBefore) row.push(before && before.buckets[i] ? formatRate(before.buckets[i].rate) : "—");
      row.push(
        String(bucket.causes.stuck),
        String(bucket.causes.gate),
        String(bucket.causes.rework),
        String(bucket.causes.unavailable),
      );
      rows.push(row);
    }
  }
  return chartTableHTML(columns, rows, "Retries by column");
}

// retriesCauseBarHTML renders the compact cause split for one column, defaulting to the
// worst retrying column in board order.
export function retriesCauseBarHTML(input, columnId = null) {
  const data = input && typeof input === "object" ? input : {};
  const columns = retriesByColumn(data);
  if (!columns.length) return "";
  let chosen = columnId ? columns.find((col) => col.column === columnId) : null;
  if (!chosen) {
    chosen = columns.reduce((best, col) => (col.totals.rate > best.totals.rate ? col : best), columns[0]);
  }
  const title = chosen.title || displayName(chosen.column);
  const row = { key: `cause:${chosen.column}`, values: { ...chosen.causes } };
  const bars = horizontalStackedBars([row], {
    width: CAUSE_WIDTH,
    rowHeight: 16,
    rowGap: 0,
    top: 2,
    series: CAUSE_SERIES,
    format: (value) => formatCount(value),
    idPrefix: `retries-cause-${chosen.column}`,
  });
  const legend = legendHTML(CAUSE_SERIES, { stacked: true, always: true });
  return `<aside class="report-retries-cause" data-retries-cause><p class="chart-cause-label">Causes · ${esc(title)}</p>${legend}<svg class="chart-plot" role="img" aria-label="Retries causes for ${esc(title)}" viewBox="0 0 ${CAUSE_WIDTH} ${CAUSE_HEIGHT}" width="${CAUSE_WIDTH}" height="${CAUSE_HEIGHT}" tabindex="0">${bars}</svg></aside>`;
}

// retriesChartHTML renders one labelled line chart for every column that had a retry in
// the range on a shared rate scale, with dashed compare ghosts and a companion cause bar.
export function retriesChartHTML(input) {
  const data = input && typeof input === "object" ? input : {};
  const range = normaliseRange(data.range);
  const columns = retriesByColumn(data);
  const active = columns.filter((col) => col.totals.retries > 0);
  const idle = columns.filter((col) => col.totals.retries === 0);
  const notice = data.markersError
    ? `<p class="report-retries-markers-error" role="status">Markers unavailable · ${esc(data.markersError)}</p>`
    : "";
  if (!active.length) {
    const empty = `<figure class="chart chart-empty"><figcaption class="chart-title">No retries in this range</figcaption>${emptyHTML("No retries in this range")}</figure>`;
    return `${notice}${empty}${idleLine(idle)}`;
  }
  const markers = data.markersError ? [] : markersInRange(Array.isArray(data.markers) ? data.markers : [], range);
  const beforeByColumn = retriesBeforeColumns(data);
  const rates = [];
  for (const col of active) {
    for (const bucket of col.buckets) rates.push(bucket.rate);
    const before = beforeByColumn.get(col.column);
    if (before) for (const bucket of before.buckets) rates.push(bucket.rate);
  }
  const shared = sharedScale(rates, [CHART_PLOT_HEIGHT, 0]);
  const labels = active[0].buckets.map((bucket) => bucket.label);
  const band = bandScale(labels, [0, CHART_PLOT_WIDTH], 0.3);
  const colours = activeColours(active);
  const { marks, overlay } = retriesBarsHTML(active, colours, beforeByColumn, shared, band, markers);
  const heads = retriesHeadlines(data).retries;
  const subtitleParts = [
    range.days > 90 ? "weekly, trailing 7 days" : "daily, trailing 7 days",
    `n = ${heads.n}`,
  ];
  if (data.before) subtitleParts.push(`prev n = ${heads.beforeN}`);
  const maxTicks = Math.max(2, Math.floor(CHART_PLOT_WIDTH / 80));
  const xLabels = sampleIndices(active[0].buckets.length, maxTicks).map((index) => ({
    x: band.at(labels[index]) + band.band / 2,
    label: labels[index],
    anchor: "middle",
  }));
  const body = plotHTML({
    left: CHART_LEFT,
    top: CHART_TOP,
    width: CHART_PLOT_WIDTH,
    height: CHART_PLOT_HEIGHT,
    yTicks: shared.ticks,
    yScale: shared.scale,
    marks,
    annotations: overlay.annotations,
    xScale: overlay.xScale,
    markerTrackY: MARKER_TRACK_Y,
    xLabels,
  });
  const frame = chartFrame({
    title: "Retries by column",
    subtitle: subtitleParts.join(" · "),
    ariaLabel: "Retries by column",
    width: CHART_WIDTH,
    height: CHART_HEIGHT,
    body,
  });
  const table = retriesTableHTML(active, beforeByColumn, !!data.before);
  const cause = retriesCauseBarHTML(data);
  return `${notice}<div class="report-retries-main"><div class="report-retries-chart">${frame}${table}</div>${cause}</div>${idleLine(idle)}`;
}

function sampleIndices(count, max) {
  if (count <= max) return Array.from({ length: count }, (_, i) => i);
  const out = [];
  for (let i = 0; i < max; i++) out.push(Math.round((i * (count - 1)) / (max - 1)));
  return [...new Set(out)];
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

// retriesSectionHTML composes the Report retries section around one labelled chart, optional
// migration footnote, compare strip, cause aside and separate restart/strand footer counts.
export function retriesSectionHTML(input) {
  const data = input && typeof input === "object" ? input : {};
  const footnote = data.approximateBefore
    ? `<p class="report-retries-footnote">Before ${esc(data.approximateBefore)} gateway failures were recorded as agent stuck.</p>`
    : "";
  return `<section class="report-section" data-report-section="retries">${footnote}${retriesChartHTML(data)}${retriesCompareHTML(data)}${retriesFooterHTML(data)}</section>`;
}
