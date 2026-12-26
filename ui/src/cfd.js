// Cumulative-flow model for the Report view: daily end-of-local-day occupancy per column,
// derived only from the opening columns and column-changing events in the report history.
import { localCalendar } from "./report";

// Holding columns are not WIP: closed cards have finished and stranded/draft are parked.
export const HOLDING_COLUMNS = new Set(["closed", "stranded", "draft"]);

const dayLabel = (id) => {
  const words = String(id ?? "")
    .split(/[-_\s]+/)
    .filter(Boolean)
    .map((w) => w.charAt(0).toUpperCase() + w.slice(1));
  return `${words.join(" ") || id} (removed)`;
};

const acronym = (word) => {
  const clean = String(word).replace(/[^A-Za-z0-9]/g, "");
  return clean.length >= 2 && clean === clean.toUpperCase() && /[A-Z]/.test(clean);
};

// sentenceLabel lower-cases a column label while preserving acronyms such as QA or WIP.
export function sentenceLabel(label) {
  const words = String(label ?? "").split(/\s+/).filter(Boolean);
  return words
    .map((word) => {
      if (acronym(word)) return word;
      return word.toLowerCase();
    })
    .join(" ");
}

function periodFor(range) {
  switch (range?.preset) {
    case "7d":
      return "this week";
    case "30d":
      return "this month";
    case "90d":
      return "this quarter";
    default:
      return "over this range";
  }
}

// cfdFinding states one WIP finding: an at-least-doubled flow band wins, otherwise the
// largest absolute opening-to-closing move, with ties broken by board order. Without a flow
// move it names the chart instead of inventing a finding about holding columns.
export function cfdFinding(series, period) {
  const cols = Array.isArray(series?.columns) ? series.columns : [];
  let doubled = null;
  let chosen = null;
  let best = 0;
  for (const col of cols) {
    if (HOLDING_COLUMNS.has(col.id)) continue;
    const values = Array.isArray(col.values) ? col.values : [];
    if (!values.length) continue;
    const start = values[0];
    const end = values[values.length - 1];
    const delta = end - start;
    const candidate = { col, start, end, delta };
    if (!doubled && end >= 2 * start && end - start >= 2) doubled = candidate;
    if (chosen === null || Math.abs(delta) > Math.abs(best)) {
      chosen = candidate;
      best = delta;
    }
  }
  const pick = doubled || chosen;
  if (!pick || pick.delta === 0) return "Work in progress by column";
  const label = sentenceLabel(pick.col.label || pick.col.id);
  if (pick === doubled) {
    return label ? `WIP in ${label} doubled ${period}.` : `WIP doubled ${period}.`;
  }
  const subject = label ? `${label} WIP` : "WIP";
  if (pick.delta > 0) return `${subject} rose by ${pick.delta} ${period}.`;
  return `${subject} fell by ${-pick.delta} ${period}.`;
}

function eventTime(at) {
  if (typeof at === "number") return Number.isFinite(at) ? at : NaN;
  const parsed = Date.parse(at);
  return Number.isFinite(parsed) ? parsed : NaN;
}

// cfdSeries computes end-of-local-day occupancy for every day in the half-open range. Columns
// on the current board keep board order; any column seen only in history (a removed column)
// is appended and labelled "(removed)".
export function cfdSeries(history, range, calendar = localCalendar) {
  const cal = calendar || localCalendar;
  const from = cal.startOfDay(range.from);
  const end = cal.startOfDay(range.to);
  const days = [];
  for (let at = from; at < end; at = cal.dayEnd(at)) days.push(at);

  const columns = [];
  const byId = new Map();
  const addColumn = (col) => {
    if (!col?.id || HOLDING_COLUMNS.has(col.id) || byId.has(col.id)) return;
    const built = {
      id: col.id,
      label: col.label || col.id,
      action: col.action ?? null,
      removed: !!col.removed,
      values: [],
    };
    byId.set(col.id, built);
    columns.push(built);
  };
  for (const col of Array.isArray(history?.columns) ? history.columns : []) addColumn(col);

  const opening = history?.opening && typeof history.opening === "object" ? history.opening : {};
  const events = (Array.isArray(history?.events) ? history.events : [])
    .map((event, index) => ({ ...event, at: eventTime(event.at), seq: index }))
    .filter((event) => event.card && event.to && Number.isFinite(event.at))
    .sort((a, b) => a.at - b.at || a.seq - b.seq);

  // Removed columns are discovered from the opening map and events before counting so every
  // occupancy has a band in a stable order.
  for (const card of Object.keys(opening)) addColumn({ id: opening[card], removed: true });
  for (const event of events) {
    addColumn({ id: event.from, removed: true });
    addColumn({ id: event.to, removed: true });
  }
  for (const col of columns) {
    if (!col.removed) continue;
    const source = (Array.isArray(history?.columns) ? history.columns : []).find((c) => c.id === col.id);
    if (source) continue;
    col.label = dayLabel(col.id);
  }

  const eventsByCard = new Map();
  for (const event of events) {
    if (!eventsByCard.has(event.card)) eventsByCard.set(event.card, []);
    eventsByCard.get(event.card).push(event);
  }
  const cards = new Set([...Object.keys(opening), ...eventsByCard.keys()]);
  const occupiedColumns = new Set(columns.map((c) => c.id));

  let maxY = 0;
  const occupiedCards = new Set();
  for (const day of days) {
    const limit = cal.dayEnd(day);
    const counts = new Map(columns.map((c) => [c.id, 0]));
    for (const card of cards) {
      let column = opening[card];
      const cardEvents = eventsByCard.get(card) || [];
      if (!column && cardEvents.length) column = cardEvents[0].from || cardEvents[0].to;
      for (const event of cardEvents) {
        if (event.at < limit) column = event.to;
      }
      if (!column || HOLDING_COLUMNS.has(column) || !occupiedColumns.has(column)) continue;
      counts.set(column, counts.get(column) + 1);
      occupiedCards.add(card);
    }
    let total = 0;
    for (const col of columns) {
      const n = counts.get(col.id) || 0;
      col.values.push(n);
      total += n;
    }
    if (total > maxY) maxY = total;
  }

  const period = periodFor(range);
  const earliestDay = events.length ? cal.startOfDay(events[0].at) : null;
  const series = {
    from,
    to: end,
    days: days.map((day) => cal.dayKey(day)),
    columns,
    maxY,
    n: occupiedCards.size,
    period,
    historyFrom: earliestDay !== null && earliestDay > from ? cal.dayKey(earliestDay) : null,
    finding: "",
  };
  series.finding = cfdFinding(series, period);
  return series;
}
