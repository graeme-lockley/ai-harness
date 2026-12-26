// Pure burn-up model for the Report view: UTC day helpers, selection parsing and matching,
// per-project selection storage, daily series, throughput forecast and chart markup. No DOM,
// fetch or colour literals; charts.js owns every chart mark.
import {
  chartFrame,
  crossesYear,
  directLabels,
  emptyHTML,
  formatCount,
  formatDate,
  labelWidth,
  lineSeries,
  linearScale,
  plotHTML,
  stackedArea,
  tableHTML,
  timeScale,
} from "./charts";
import { esc, short } from "./html";

const PLOT_LEFT = 40;
const PLOT_TOP = 14;
const PLOT_WIDTH = 520;
const PLOT_HEIGHT = 168;
const PLOT_RIGHT = 64;
const CHART_WIDTH = PLOT_LEFT + PLOT_WIDTH + PLOT_RIGHT;
const CHART_HEIGHT = PLOT_TOP + PLOT_HEIGHT + 28;
const ISO_DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

function finiteWidth(value) {
  return typeof value === "number" && Number.isFinite(value) && value > 0 ? value : null;
}

function burnupWidth(value) {
  const direct = finiteWidth(value);
  if (direct !== null) return direct;
  if (value && typeof value === "object") {
    return finiteWidth(value.width) ?? finiteWidth(value.widths?.burnup) ?? finiteWidth(value.burnup);
  }
  return null;
}

function parseDay(value) {
  if (typeof value !== "string" || value.length < 10) return "";
  const head = value.slice(0, 10);
  const match = ISO_DAY_RE.exec(head);
  if (!match) return "";
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const probe = new Date(Date.UTC(year, month - 1, day));
  if (probe.getUTCFullYear() !== year || probe.getUTCMonth() !== month - 1 || probe.getUTCDate() !== day) return "";
  return head;
}

// dayOf keeps only the UTC YYYY-MM-DD prefix of an ISO date or timestamp; invalid input is "".
export function dayOf(value) {
  return parseDay(value);
}

// reportCards adapts GET /report cards to the burn-up shape; closed_at is the last transition
// into closed, reduced to its UTC day, and stays empty while the card is open.
export function reportCards(report) {
  const list = Array.isArray(report?.cards) ? report.cards : [];
  return list.map((card) => {
    let closedAt = "";
    for (const event of Array.isArray(card?.events) ? card.events : []) {
      if (event?.kind !== "transition" || event?.to !== "closed") continue;
      const day = dayOf(event.at);
      if (day) closedAt = day;
    }
    return {
      id: typeof card?.id === "string" ? card.id : "",
      title: typeof card?.title === "string" ? card.title : "",
      created_at: dayOf(card?.created_at),
      closed_at: closedAt,
      estimate: typeof card?.estimate === "string" ? card.estimate : "",
    };
  });
}

// addDays walks the UTC calendar so DST never changes a day count or skips a date.
export function addDays(day, n) {
  const base = parseDay(day);
  if (!base || typeof n !== "number" || !Number.isFinite(n)) return "";
  const [year, month, date] = base.split("-").map(Number);
  const at = new Date(Date.UTC(year, month - 1, date + Math.trunc(n)));
  if (!Number.isFinite(at.getTime())) return "";
  return at.toISOString().slice(0, 10);
}

// eachDay returns every UTC day from and to inclusive, or [] for invalid or inverted bounds.
export function eachDay(from, to) {
  const first = parseDay(from);
  const last = parseDay(to);
  if (!first || !last || first > last) return [];
  const days = [];
  for (let day = first; day && day <= last; day = addDays(day, 1)) days.push(day);
  return days;
}

const EMPTY_SELECTION = Object.freeze({ ids: "", from: "", to: "", title: "" });

export function selectionKey(project) {
  return `harness:burnup:${project}`;
}

// normalizeSelection keeps only the four string fields, defaulting missing or non-strings.
export function normalizeSelection(value) {
  const source = value && typeof value === "object" && !Array.isArray(value) ? value : {};
  const field = (key) => (typeof source[key] === "string" ? source[key] : "");
  return { ids: field("ids"), from: field("from"), to: field("to"), title: field("title") };
}

// parseRefs splits on commas and whitespace, drops empties and dedupes preserving order.
export function parseRefs(text) {
  if (typeof text !== "string") return [];
  const refs = [];
  const seen = new Set();
  for (const piece of text.split(/[\s,]+/)) {
    const ref = piece.trim();
    if (!ref || seen.has(ref)) continue;
    seen.add(ref);
    refs.push(ref);
  }
  return refs;
}

// matchRefs resolves refs case-insensitively: an exact id wins, then a unique prefix; misses
// are unknown and several prefix hits are ambiguous with all matching ids. Ambiguous refs
// contribute no card.
export function matchRefs(cards, refs) {
  const list = Array.isArray(cards) ? cards : [];
  const matched = [];
  const ids = [];
  const unknown = [];
  const ambiguous = [];
  const added = new Set();
  const add = (card) => {
    const id = String(card?.id ?? "");
    if (added.has(id)) return;
    added.add(id);
    matched.push(card);
    ids.push(id);
  };
  for (const raw of Array.isArray(refs) ? refs : []) {
    const ref = String(raw ?? "").trim();
    if (!ref) continue;
    const needle = ref.toLowerCase();
    const exact = list.find((card) => String(card?.id ?? "").toLowerCase() === needle);
    if (exact) {
      add(exact);
      continue;
    }
    const hits = list.filter((card) => String(card?.id ?? "").toLowerCase().startsWith(needle));
    if (hits.length === 1) add(hits[0]);
    else if (hits.length === 0) unknown.push(ref);
    else ambiguous.push({ ref, ids: hits.map((card) => String(card?.id ?? "")) });
  }
  return { matched, ids, unknown, ambiguous };
}

// selectCards takes the union of ref matches, created-day window matches and a case-insensitive
// title substring, keeping report order. An empty title matches none; an absent date window
// imposes no date match.
export function selectCards(cards, selection) {
  const list = Array.isArray(cards) ? cards : [];
  const sel = normalizeSelection(selection);
  const refMatch = matchRefs(list, parseRefs(sel.ids));
  const refIds = new Set(refMatch.ids);
  const fromRaw = sel.from.trim() !== "";
  const toRaw = sel.to.trim() !== "";
  const fromDay = fromRaw ? dayOf(sel.from) : "";
  const toDay = toRaw ? dayOf(sel.to) : "";
  const dateActive = fromRaw || toRaw;
  const dateValid = (!fromRaw || !!fromDay) && (!toRaw || !!toDay) && (!fromRaw || !toRaw || fromDay <= toDay);
  const needle = sel.title.toLowerCase();
  const picked = [];
  for (const card of list) {
    if (!card || typeof card !== "object") continue;
    const byRef = refIds.has(String(card.id ?? ""));
    const created = dayOf(card.created_at);
    const byDate = dateActive && dateValid && !!created && (!fromDay || created >= fromDay) && (!toDay || created <= toDay);
    const byTitle = needle !== "" && String(card.title ?? "").toLowerCase().includes(needle);
    if (byRef || byDate || byTitle) picked.push(card);
  }
  return {
    cards: picked,
    matched: picked,
    ids: picked.map((card) => String(card.id ?? "")),
    matchedRefs: refMatch.matched,
    unknown: refMatch.unknown,
    ambiguous: refMatch.ambiguous,
  };
}

function latestCardDay(cards) {
  let latest = "";
  for (const card of Array.isArray(cards) ? cards : []) {
    for (const value of [card?.created_at, card?.closed_at]) {
      const day = dayOf(value);
      if (day && day > latest) latest = day;
    }
  }
  return latest;
}

function seriesRange(cards, range) {
  if (range === undefined || range === null) {
    const end = latestCardDay(cards) || dayOf(new Date().toISOString());
    return { from: addDays(end, -29), to: end };
  }
  if (typeof range !== "object") return { from: "", to: "" };
  return { from: dayOf(range.from), to: dayOf(range.to) };
}

// burnupSeries counts selected cards in scope (created on or before each day), closed cards
// from their close day and remaining as scope minus closed over an inclusive UTC day range.
export function burnupSeries(cards, selection, range) {
  const { from, to } = seriesRange(cards, range);
  const days = eachDay(from, to);
  if (!days.length) return { days: [] };
  const selected = selectCards(cards, selection).cards;
  const createdDays = selected.map((card) => dayOf(card.created_at));
  const closedDays = selected.map((card) => dayOf(card.closed_at));
  const out = [];
  for (const date of days) {
    let scope = 0;
    let closed = 0;
    let closedToday = 0;
    for (let i = 0; i < selected.length; i++) {
      if (createdDays[i] && createdDays[i] <= date) scope++;
      if (!closedDays[i]) continue;
      if (closedDays[i] <= date) closed++;
      if (closedDays[i] === date) closedToday++;
    }
    out.push({ date, scope, closed, remaining: scope - closed, closedToday });
  }
  return { days: out };
}

const Z85 = 1.036;

// burnupForecast projects p50 and p85 finish dates from the last 14 days of closure throughput.
// It stays hidden until three cards have closed, while work remains and throughput is non-zero.
export function burnupForecast(days) {
  const list = Array.isArray(days) ? days : [];
  if (!list.length) return null;
  const last = list[list.length - 1];
  const closed = Number(last?.closed) || 0;
  const remaining = Number(last?.remaining) || 0;
  if (closed < 3 || remaining <= 0) return null;
  const window = list.slice(-Math.min(14, list.length));
  const recent = window.reduce((sum, day) => sum + (Number(day?.closedToday) || 0), 0);
  const rate = window.length ? recent / window.length : 0;
  if (!(rate > 0)) return null;
  const p50 = addDays(last.date, Math.ceil(remaining / rate));
  const p85 = addDays(last.date, Math.ceil((remaining + Z85 * Math.sqrt(remaining)) / rate));
  return { p50, p85, n: closed, rate, remaining };
}


function shownForecast(days, forecast) {
  if (!forecast || typeof forecast !== "object") return null;
  const last = Array.isArray(days) && days.length ? days[days.length - 1] : null;
  if (!last) return null;
  const closed = Number(last.closed) || 0;
  const n = forecast.n === undefined ? closed : Number(forecast.n) || 0;
  if (closed < 3 || n < 3 || (Number(last.remaining) || 0) <= 0) return null;
  if (!dayOf(forecast.p50) || !dayOf(forecast.p85)) return null;
  return forecast;
}

function dayMs(day) {
  const valid = dayOf(day);
  return valid ? Date.parse(`${valid}T00:00:00Z`) : NaN;
}

function dayPoints(days, key) {
  return days.map((day) => ({ x: dayMs(day?.date), y: Number(day?.[key]) || 0 }));
}

// normalizeView keeps only the burn-down view name; every other value falls back to burn-up.
export function normalizeView(view) {
  return view === "burndown" ? "burndown" : "burnup";
}

// chartModel builds the shared scales once from the full series and draws the selected view's
// marks through charts.js primitives: burn-up scope/closed/forecast or the burn-down remaining line.
export function chartModel(days, forecast, view, width = null) {
  const list = Array.isArray(days) ? days : [];
  const selectedView = normalizeView(view);
  const last = list.length ? list[list.length - 1] : null;
  const from = list.length ? dayOf(list[0]?.date) : "";
  let to = last ? dayOf(last?.date) : "";
  let yMax = 1;
  for (const day of list) {
    const scope = Number(day?.scope);
    if (Number.isFinite(scope) && scope > yMax) yMax = scope;
  }
  const fx = shownForecast(list, forecast);
  if (fx) {
    const p85 = dayOf(fx.p85);
    if (p85 && p85 > to) to = p85;
  }
  const yScale = linearScale([0, yMax], [PLOT_HEIGHT, 0]);
  const ticks = yScale.ticks(4);
  const measured = burnupWidth(width);
  const totalWidth = measured ?? CHART_WIDTH;
  let left = PLOT_LEFT;
  let right = PLOT_RIGHT;
  let plotWidth = PLOT_WIDTH;
  if (measured !== null) {
    const axisWidth = ticks.reduce((max, tick) => Math.max(max, labelWidth(formatCount(tick))), 0);
    left = Math.max(24, Math.ceil(axisWidth) + 16);
    const labelRight = fx ? Math.max(labelWidth(`p50 ${fx.p50}`), labelWidth(`p85 ${fx.p85}`)) + 16 : 12;
    right = Math.max(12, Math.ceil(labelRight));
    plotWidth = Math.max(40, totalWidth - left - right);
  }
  const xScale = timeScale([dayMs(from), dayMs(to)], [0, plotWidth]);
  const year = !!(from && to && crossesYear(dayMs(from), dayMs(to)));
  const xLabels = xScale.ticks(4).map((tick) => {
    const x = xScale.at(tick);
    const anchor = x <= 0 ? "start" : x >= plotWidth ? "end" : "middle";
    return { x, label: formatDate(tick, { year }), anchor };
  });
  let marks = "";
  let series;
  if (selectedView === "burndown") {
    const remaining = dayPoints(list, "remaining");
    marks = lineSeries(remaining, { colour: "var(--rust)" });
    series = { remaining };
  } else {
    const scope = dayPoints(list, "scope");
    const closed = dayPoints(list, "closed");
    const scopeLine = lineSeries(scope, { curve: "step", colour: "var(--muted)", lastDot: false });
    const closedArea = stackedArea([{ key: "closed", colour: "var(--moss)", points: closed }], { xScale, yScale });
    const closedLine = lineSeries(closed, { curve: "step", colour: "var(--moss)" });
    let forecastPoints = [];
    let forecastMarks = "";
    if (fx) {
      const lastScope = Number(last?.scope) || 0;
      const lastClosed = Number(last?.closed) || 0;
      forecastPoints = [
        { x: dayMs(last?.date), y: lastClosed },
        { x: dayMs(fx.p50), y: lastScope },
        { x: dayMs(fx.p85), y: lastScope },
      ];
      const band = stackedArea([{ key: "forecast", colour: "var(--pine-soft)", points: forecastPoints }], { xScale, yScale });
      const line = lineSeries(forecastPoints, { colour: "var(--moss)", compare: true, lastDot: false });
      const labels = directLabels(
        [
          { name: `p50 ${fx.p50}`, colour: "var(--pine)", y: yScale.at(lastScope) },
          { name: `p85 ${fx.p85}`, colour: "var(--moss)", y: yScale.at(lastScope) },
        ],
        { height: PLOT_HEIGHT, minGap: 14, right: plotWidth + right - 8 },
      );
      forecastMarks = `${band}${line}${labels}`;
    }
    marks = `${scopeLine}${closedArea}${closedLine}${forecastMarks}`;
    series = { scope, closed, forecast: forecastPoints };
  }
  return {
    view: selectedView,
    days: list,
    forecast: fx,
    from,
    to,
    yMax,
    width: totalWidth,
    height: CHART_HEIGHT,
    left,
    right,
    plotWidth,
    xScale,
    yScale,
    ticks,
    xLabels,
    marks,
    series,
  };
}

// chartLabel states the finding in text for aria-labels and captions, including the labelled
// forecast estimate and n only when the forecast is shown.
export function chartLabel(daysOrModel, forecastArg, viewArg) {
  let days;
  let forecast;
  let view;
  if (Array.isArray(daysOrModel)) {
    days = daysOrModel;
    forecast = forecastArg;
    view = viewArg;
  } else if (daysOrModel && typeof daysOrModel === "object") {
    days = Array.isArray(daysOrModel.days) ? daysOrModel.days : [];
    forecast = forecastArg === undefined ? daysOrModel.forecast : forecastArg;
    view = viewArg === undefined ? daysOrModel.view : viewArg;
  } else {
    days = [];
    forecast = forecastArg;
    view = viewArg;
  }
  const selectedView = normalizeView(view);
  const last = days.length ? days[days.length - 1] : null;
  if (selectedView === "burndown") {
    const remaining = Number(last?.remaining) || 0;
    return `Burn-down: ${remaining} remaining`;
  }
  const scope = Number(last?.scope) || 0;
  const closed = Number(last?.closed) || 0;
  let label = `Burn-up: ${scope} total, ${closed} closed`;
  const fx = shownForecast(days, forecast);
  if (fx) label += `; forecast p50 ${fx.p50}, p85 ${fx.p85} (estimate, n=${fx.n === undefined ? closed : fx.n})`;
  return label;
}

// burnupEditorHTML renders the selection fields, resolved mono ids with titles and inline
// unknown/ambiguous warnings in the rust warning class.
export function burnupEditorHTML(selection, match = null) {
  const selected = normalizeSelection(selection);
  const source = match && typeof match === "object" ? match : {};
  const cards = Array.isArray(source.cards) ? source.cards : Array.isArray(source.matched) ? source.matched : [];
  const unknown = Array.isArray(source.unknown) ? source.unknown : [];
  const ambiguous = Array.isArray(source.ambiguous) ? source.ambiguous : [];
  const items = cards
    .map((card) => `<li><code>${esc(short(String(card?.id ?? "")))}</code> ${esc(String(card?.title ?? ""))}</li>`)
    .join("");
  const matchedHtml = items ? `<ul class="burnup-matches">${items}</ul>` : "";
  const warnings = [];
  for (const ref of unknown) warnings.push(`unknown: ${String(ref)}`);
  for (const entry of ambiguous) {
    const ids = Array.isArray(entry?.ids) ? entry.ids.map(String).join(", ") : "";
    warnings.push(`ambiguous: ${String(entry?.ref ?? "")} (${ids})`);
  }
  const warnHtml = warnings.length ? `<p class="burnup-warn">${esc(warnings.join(" · "))}</p>` : "";
  return `<div class="burnup-editor"><label class="burnup-field">Card ids <input type="text" data-burnup-ids value="${esc(selected.ids)}" placeholder="short ids, comma or space separated"></label><label class="burnup-field">From <input type="date" data-burnup-from value="${esc(selected.from)}"></label><label class="burnup-field">To <input type="date" data-burnup-to value="${esc(selected.to)}"></label><label class="burnup-field">Title <input type="text" data-burnup-title value="${esc(selected.title)}" placeholder="title contains"></label>${matchedHtml}${warnHtml}</div>`;
}

// burnupToggleHTML renders the segmented burn-up / burn-down view switch.
export function burnupToggleHTML(view) {
  const active = normalizeView(view);
  const option = (value, label) => {
    const on = active === value;
    return `<button type="button" class="chart-range-option burnup-view${on ? " active" : ""}" data-burnup-view="${value}" aria-pressed="${on}">${esc(label)}</button>`;
  };
  return `<div class="chart-range burnup-toggle" role="group" aria-label="Burn-up view">${option("burnup", "Burn-up")}${option("burndown", "Burn-down")}</div>`;
}

// burnupTableHTML exposes the daily scope, closed and remaining series as a details table.
export function burnupTableHTML(days) {
  const list = Array.isArray(days) ? days : [];
  const rows = list.map((day) => [
    String(day?.date ?? ""),
    String(Number(day?.scope) || 0),
    String(Number(day?.closed) || 0),
    String(Number(day?.remaining) || 0),
  ]);
  const table = tableHTML({ columns: ["Date", "Scope", "Closed", "Remaining"], rows }).replace(
    '<table class="chart-table"',
    '<table class="burnup-table"',
  );
  return `<details class="chart-table-details"><summary>View as table</summary>${table}</details>`;
}

// burnupHTML composes the editor, view toggle, finding-labelled chart drawn via charts.js and
// the equivalent table disclosure.
export function burnupHTML(input = {}, widthArg = null) {
  const data = input && typeof input === "object" ? input : {};
  const { days, forecast, selection, match, view } = data;
  const editor = burnupEditorHTML(selection, match);
  if (!match || !Array.isArray(match.matched) || match.matched.length === 0) {
    return `<div class="burnup"><div class="burnup-controls">${editor}</div><p class="burnup-hint">Select cards to draw a burn-up.</p></div>`;
  }
  const list = Array.isArray(days) ? days : [];
  const selectedView = normalizeView(view);
  const width = burnupWidth(widthArg) ?? burnupWidth(data.width) ?? burnupWidth(data.widths);
  const model = chartModel(list, forecast, selectedView, width);
  const label = chartLabel(model);
  const fx = shownForecast(list, forecast);
  let subtitle = selectedView === "burndown" ? "Remaining selected cards by UTC day" : "Scope and closed selected cards by UTC day";
  if (selectedView === "burnup" && fx) subtitle += ` · forecast estimate p50 ${fx.p50}, p85 ${fx.p85}`;
  let chart;
  if (!list.length) {
    chart = `<figure class="chart chart-empty"><figcaption class="chart-title">${esc(label)}</figcaption><p class="chart-subtitle">${esc(subtitle)}</p>${emptyHTML("No cards selected for this range")}</figure>`;
  } else {
    const body = plotHTML({
      left: model.left,
      top: PLOT_TOP,
      width: model.plotWidth,
      height: PLOT_HEIGHT,
      yTicks: model.ticks,
      yScale: model.yScale,
      marks: model.marks,
      xLabels: model.xLabels,
      formatTick: (value) => formatCount(value),
    });
    chart = chartFrame({
      title: label,
      subtitle,
      ariaLabel: label,
      width: model.width,
      height: CHART_HEIGHT,
      body,
    });
  }
  const toggle = burnupToggleHTML(selectedView);
  const table = burnupTableHTML(list);
  return `<div class="burnup"><div class="burnup-controls">${editor}${toggle}</div><div class="report-chart burnup-chart" data-chart="burnup" data-chart-measure="burnup" data-burnup-view="${selectedView}" role="group" aria-label="${esc(label)}">${chart}${table}</div></div>`;
}

// loadSelection reads and normalises a project's selection, returning the empty selection on
// missing or malformed JSON and swallowing disabled storage.
export function loadSelection(project, storage = null) {
  if (!storage) return normalizeSelection(EMPTY_SELECTION);
  let raw;
  try {
    raw = storage.getItem(selectionKey(project));
  } catch {
    return normalizeSelection(EMPTY_SELECTION);
  }
  if (!raw) return normalizeSelection(EMPTY_SELECTION);
  try {
    return normalizeSelection(JSON.parse(raw));
  } catch {
    return normalizeSelection(EMPTY_SELECTION);
  }
}

// saveSelection writes the normalised selection for one project and swallows storage errors.
export function saveSelection(project, selection, storage = null) {
  const normal = normalizeSelection(selection);
  if (!storage) return normal;
  try {
    storage.setItem(selectionKey(project), JSON.stringify(normal));
  } catch {
    /* keep rendering when storage is disabled or full */
  }
  return normal;
}
