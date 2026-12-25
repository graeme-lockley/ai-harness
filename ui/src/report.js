// The Report tab's pure model: local-day range selection, per-project preferences and, in later
// commits, report history adaptation, throughput buckets, headline cells and page markup.
import { crossesYear, formatCount, formatDate } from "./charts";
import { displayName } from "./column";

export const RANGES = Object.freeze([
  Object.freeze({ id: "7d", days: 7, label: "7d" }),
  Object.freeze({ id: "30d", days: 30, label: "30d" }),
  Object.freeze({ id: "90d", days: 90, label: "90d" }),
  Object.freeze({ id: "all", days: null, label: "All" }),
  Object.freeze({ id: "custom", label: "Custom" }),
]);

const DEFAULT_RANGE = "30d";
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

// rangeFor resolves the saved preference to a half-open local-day window [from, to). Custom
// dates that are missing, malformed or reversed fall back to the default 30-day window.
export function rangeFor(prefs, now, calendar = localCalendar, history = null) {
  const cal = calendar || localCalendar;
  const choice = RANGES.some((r) => r.id === prefs?.range) ? prefs.range : DEFAULT_RANGE;
  if (choice === "custom") {
    const from = parseDay(prefs?.custom?.from, cal);
    const toDay = parseDay(prefs?.custom?.to, cal);
    if (from !== null && toDay !== null && from <= toDay) {
      return rangeOf("custom", from, cal.addDays(toDay, 1), cal);
    }
    return presetRange(DEFAULT_RANGE, now, cal);
  }
  if (choice === "all") {
    const today = cal.startOfDay(now);
    const to = cal.addDays(today, 1);
    const earliest = earliestEventDay(history, cal);
    const from = earliest === null ? cal.addDays(today, -1) : earliest;
    if (earliest !== null && from >= to) return rangeOf("all", today, to, cal);
    return rangeOf("all", from, to, cal);
  }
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

const DEFAULT_PREFS = Object.freeze({ range: DEFAULT_RANGE, custom: null, compare: false });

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
  const range = RANGES.some((r) => r.id === prefs.range) ? prefs.range : DEFAULT_RANGE;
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

const PENDING_CELLS = Object.freeze([
  Object.freeze({ key: "p50", label: "p50 delivery time", value: "—", pending: true }),
  Object.freeze({ key: "retries", label: "Retries per card", value: "—", pending: true }),
  Object.freeze({ key: "rework", label: "Rework rate", value: "—", pending: true }),
]);

function deltaCell(n, prevN, compare) {
  if (!compare) return { delta: null, text: "", better: null };
  const delta = n - prevN;
  if (delta === 0) return { delta: 0, text: "no change", better: null };
  return {
    delta,
    text: `${delta > 0 ? "↑" : "↓"} ${formatCount(Math.abs(delta))} vs previous`,
    better: delta > 0,
  };
}

// headlineModel lays out the four fixed headline cells. Throughput is computed from the
// current range and, when compare is on, carries the previous range's own count.
export function headlineModel({ throughput, previous = null, compare = false, smallN = 5 } = {}) {
  const series = throughput || { buckets: [], total: 0, n: 0 };
  const n = series.n ?? series.total ?? 0;
  const prevN = previous?.n ?? previous?.total ?? 0;
  const delta = deltaCell(n, prevN, !!compare);
  const empty = n === 0;
  const small = n < smallN;
  return {
    n,
    prevN,
    compare: !!compare,
    empty,
    small,
    note: empty ? "No cards closed in this range" : `n = ${n}`,
    trend: small ? null : `${formatCount(Math.round(n))} cards closed`,
    cells: [
      {
        key: "throughput",
        label: "Throughput",
        value: formatCount(n),
        pending: false,
        spark: (series.buckets || []).map((b) => b.count),
        ...delta,
      },
      ...PENDING_CELLS.map((cell) => ({ ...cell })),
    ],
  };
}
