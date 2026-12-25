// The Report tab's pure model: local-day range selection, per-project preferences and, in later
// commits, report history adaptation, throughput buckets, headline cells and page markup.
import { crossesYear, formatDate } from "./charts";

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
