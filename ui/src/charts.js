// Pure chart primitives for the report screens described in docs/ui-ux.md. This module has no
// DOM, state or storage: it returns SVG/HTML strings and layout numbers, escaping every piece
// of text through html.js so later report cards share one presentation language.
import { esc } from "./html";

export const THIN_SPACE = "\u2009";
export const COMPARE_OPACITY = 0.35;
export const COMPARE_DASH = "4 3";

const DASH = "—";
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

const finiteNumber = (n) => typeof n === "number" && Number.isFinite(n);
const DEFAULT_CHART_WIDTH = 640;
const DEFAULT_CHART_HEIGHT = 220;
const LABEL_FONT_SIZE = 11;
const LABEL_CHAR_WIDTH = 6.2;
const X_LABEL_GAP = 10;

// labelWidth estimates the rendered width of an 11px chart label in real pixels. Renderers
// use it to reserve margins and thin ticks against the measured chart width.
export function labelWidth(text, { fontSize = LABEL_FONT_SIZE } = {}) {
  const value = String(text ?? "");
  if (!value) return 0;
  const size = finiteNumber(fontSize) && fontSize > 0 ? fontSize : LABEL_FONT_SIZE;
  return Math.ceil(value.length * LABEL_CHAR_WIDTH * (size / LABEL_FONT_SIZE));
}

// wrapLabel breaks a label into lines that each fit maxWidth, keeping every character of a
// long word by splitting it rather than clipping it.
function inlineLabelWidth(text) {
  return labelWidth(text);
}

export function wrapLabel(text, maxWidth, { fontSize = LABEL_FONT_SIZE } = {}) {
  const words = String(text ?? "").trim().split(/\s+/).filter(Boolean);
  if (!words.length) return [];
  const limit = finiteNumber(maxWidth) && maxWidth > 0 ? maxWidth : Infinity;
  const fits = (value) => labelWidth(value, { fontSize }) <= limit;
  const lines = [];
  let line = "";
  for (const word of words) {
    const joined = line ? `${line} ${word}` : word;
    if (fits(joined)) {
      line = joined;
      continue;
    }
    if (line) {
      lines.push(line);
      line = "";
    }
    if (fits(word)) {
      line = word;
      continue;
    }
    let chunk = "";
    for (const ch of word) {
      if (chunk && !fits(chunk + ch)) {
        lines.push(chunk);
        chunk = "";
      }
      chunk += ch;
    }
    line = chunk;
  }
  if (line) lines.push(line);
  return lines;
}

function toDate(input) {
  if (input instanceof Date) return Number.isFinite(input.getTime()) ? input : null;
  if (typeof input === "number") {
    if (!Number.isFinite(input)) return null;
    const d = new Date(input);
    return Number.isFinite(d.getTime()) ? d : null;
  }
  if (typeof input === "string" && input.trim()) {
    const d = new Date(input);
    return Number.isFinite(d.getTime()) ? d : null;
  }
  return null;
}

const OUTCOME_COLOURS = Object.freeze({
  closed: "var(--moss)",
  passed: "var(--moss)",
  stuck: "var(--rust)",
  "gate-failure": "var(--rust)",
  rework: "var(--rust)",
  unavailable: "var(--faint)",
});

const ESTIMATE_COLOURS = Object.freeze({
  s: "var(--chart-pine-3)",
  m: "var(--chart-pine-1)",
  l: "var(--chart-fjord-1)",
  unknown: "var(--muted)",
});

// estimateColour maps the card estimate fact to the Charts categorical tokens; unknown values
// stay stone so an absent estimate never invents a pipeline hue.
export function estimateColour(estimate) {
  const key = typeof estimate === "string" ? estimate.toLowerCase() : "";
  return Object.hasOwn(ESTIMATE_COLOURS, key) ? ESTIMATE_COLOURS[key] : ESTIMATE_COLOURS.unknown;
}

// seriesColour names a palette token, never a literal: several columns of one type walk the
// generated OKLCH lightness ramp and coordinator-only work stays stone.
export function seriesColour(columnType, index = 0, count = 1) {
  const clamped = Math.max(0, Math.min(index, count - 1));
  const step = count <= 1 ? 1 : Math.min(4, 1 + Math.floor((clamped * 3) / (count - 1)));
  const ramp = columnType === "agent" ? "pine" : columnType === "command" ? "fjord" : columnType === "human" ? "ochre" : null;
  return ramp ? `var(--chart-${ramp}-${step})` : "var(--muted)";
}

export function outcomeColour(kind) {
  return Object.hasOwn(OUTCOME_COLOURS, kind) ? OUTCOME_COLOURS[kind] : "var(--muted)";
}

function twoSig(value) {
  if (value === 0) return "0";
  if (value < 10) return String(Number(value.toPrecision(2)));
  const digits = Math.floor(Math.log10(value)) + 1;
  const factor = 10 ** Math.max(0, digits - 2);
  return String(Math.round(value / factor) * factor);
}

export function formatDuration(seconds) {
  if (!finiteNumber(seconds) || seconds < 0) return DASH;
  let value;
  let unit;
  if (seconds < 60) {
    value = seconds;
    unit = "s";
  } else if (seconds < 3600) {
    value = seconds / 60;
    unit = "min";
  } else if (seconds < 86400) {
    value = seconds / 3600;
    unit = "h";
  } else {
    value = seconds / 86400;
    unit = "d";
  }
  return `${twoSig(value)}${THIN_SPACE}${unit}`;
}

export function formatDate(input, { year = false } = {}) {
  const d = toDate(input);
  if (!d) return DASH;
  const base = `${d.getUTCDate()} ${MONTHS[d.getUTCMonth()]}`;
  return year ? `${base} ${d.getUTCFullYear()}` : base;
}

export function crossesYear(a, b) {
  const da = toDate(a);
  const db = toDate(b);
  if (!da || !db) return false;
  return da.getUTCFullYear() !== db.getUTCFullYear();
}

export function formatPercent(ratio) {
  if (!finiteNumber(ratio) || ratio < 0) return DASH;
  const pct = ratio * 100;
  if (pct > 10) return `${Math.round(pct)}%`;
  return `${Number(pct.toFixed(1))}%`;
}

export function formatCount(n) {
  if (!finiteNumber(n)) return DASH;
  const rounded = Math.round(n);
  const sign = rounded < 0 ? "-" : "";
  return sign + String(Math.abs(rounded)).replace(/\B(?=(\d{3})+(?!\d))/g, THIN_SPACE);
}

function niceStep(raw) {
  const magnitude = 10 ** Math.floor(Math.log10(raw));
  const error = raw / magnitude;
  const factor = error >= Math.sqrt(50) ? 10 : error >= Math.sqrt(10) ? 5 : error >= Math.sqrt(2) ? 2 : 1;
  return factor * magnitude;
}

function nextNiceStep(step) {
  const magnitude = 10 ** Math.floor(Math.log10(step) + 1e-12);
  const norm = step / magnitude;
  if (norm < 1.5) return 2 * magnitude;
  if (norm < 3.5) return 5 * magnitude;
  return 10 * magnitude;
}

function ticksAtStep(min, max, step) {
  const first = Math.ceil(min / step - 1e-12);
  const last = Math.floor(max / step + 1e-12);
  const out = [];
  for (let i = first; i <= last; i++) out.push(Number((i * step).toPrecision(12)) + 0);
  return out;
}

export function niceTicks(min, max, cap = 4) {
  if (!finiteNumber(min) || !finiteNumber(max) || min > max) return [];
  if (min === max) return [min];
  const requested = finiteNumber(cap) ? Math.floor(cap) : 4;
  const limit = Math.max(1, Math.min(4, requested));
  if (limit === 1) return [min];
  let step = niceStep((max - min) / (limit - 1));
  let ticks = ticksAtStep(min, max, step);
  while (ticks.length > limit) {
    step = nextNiceStep(step);
    ticks = ticksAtStep(min, max, step);
  }
  if (!ticks.length) return [min, max];
  return ticks;
}

export function linearScale([d0, d1], [r0, r1]) {
  const at = (v) => {
    if (!finiteNumber(d0) || !finiteNumber(d1) || d1 === d0) return r0;
    return r0 + ((v - d0) / (d1 - d0)) * (r1 - r0);
  };
  return {
    at,
    ticks: (cap = 4) => niceTicks(d0, d1, cap),
  };
}

// sharedScale builds one y scale and tick set across small multiples so every column chart
// reads against the same retry-rate max.
export function sharedScale(values, [r0, r1] = [1, 0]) {
  let max = 0;
  for (const value of Array.isArray(values) ? values : []) {
    if (finiteNumber(value) && value > max) max = value;
  }
  const top = max > 0 ? max : 1;
  const scale = linearScale([0, top], [r0, r1]);
  return { max: top, scale, ticks: scale.ticks(4) };
}

const TIME_STEPS = [
  1,
  10,
  100,
  1000,
  5000,
  15000,
  30000,
  60000,
  300000,
  900000,
  1800000,
  3600000,
  10800000,
  21600000,
  43200000,
  86400000,
  172800000,
  259200000,
  604800000,
  1209600000,
  2592000000,
  31536000000,
];

function toMs(value) {
  const d = toDate(value);
  return d ? d.getTime() : NaN;
}

export function timeScale([d0, d1], [r0, r1]) {
  const t0 = toMs(d0);
  const t1 = toMs(d1);
  const at = (value) => {
    if (!Number.isFinite(t0) || !Number.isFinite(t1) || t1 === t0) return r0;
    const t = toMs(value);
    if (!Number.isFinite(t)) return r0;
    return r0 + ((t - t0) / (t1 - t0)) * (r1 - r0);
  };
  return {
    at,
    ticks: (cap = 4) => {
      if (!Number.isFinite(t0) || !Number.isFinite(t1) || t0 > t1) return [];
      if (t0 === t1) return [t0];
      const requested = finiteNumber(cap) ? Math.floor(cap) : 4;
      const limit = Math.max(1, Math.min(4, requested));
      if (limit === 1) return [t0];
      const raw = (t1 - t0) / (limit - 1);
      const step = TIME_STEPS.find((s) => s >= raw);
      if (step === undefined) return niceTicks(t0, t1, limit);
      const first = Math.ceil(t0 / step - 1e-12);
      const last = Math.floor(t1 / step + 1e-12);
      const out = [];
      for (let i = first; i <= last; i++) out.push(i * step + 0);
      return out.length ? out : [t0, t1];
    },
  };
}

export function bandScale(labels, [r0, r1], gap = 0.3) {
  const list = Array.isArray(labels) ? labels : [];
  const n = list.length;
  const step = n ? (r1 - r0) / n : 0;
  const band = step * (1 - gap);
  const index = new Map(list.map((label, i) => [label, i]));
  const at = (label) => {
    const i = index.get(label);
    if (i === undefined) return r0;
    return r0 + i * step + (step - band) / 2;
  };
  const ticks = list.map((label) => ({ label, x: at(label), width: band }));
  return { at, band, step, ticks };
}

const TOKEN_REF = /^var\(--[a-z0-9-]+\)$/i;
const coord = (n) => Number(Number(n).toFixed(2));

function colourToken(colour) {
  return typeof colour === "string" && TOKEN_REF.test(colour) ? colour : "var(--muted)";
}

function isFinitePoint(point) {
  return point && finiteNumber(point.x) && finiteNumber(point.y);
}

function cleanPoints(points) {
  if (!Array.isArray(points)) return [];
  return points.filter(isFinitePoint).slice().sort((a, b) => a.x - b.x);
}

export function monotonePath(points) {
  const sorted = cleanPoints(points);
  const pts = sorted.filter((p, i) => i === 0 || p.x !== sorted[i - 1].x);
  if (!pts.length) return "";
  if (pts.length === 1) return `M ${coord(pts[0].x)} ${coord(pts[0].y)}`;
  if (pts.length === 2) return `M ${coord(pts[0].x)} ${coord(pts[0].y)} L ${coord(pts[1].x)} ${coord(pts[1].y)}`;
  const n = pts.length;
  const dx = [];
  const slope = [];
  for (let i = 0; i < n - 1; i++) {
    dx.push(pts[i + 1].x - pts[i].x);
    slope.push((pts[i + 1].y - pts[i].y) / dx[i]);
  }
  const tangent = new Array(n);
  tangent[0] = slope[0];
  tangent[n - 1] = slope[n - 2];
  for (let i = 1; i < n - 1; i++) {
    if (slope[i - 1] * slope[i] <= 0) {
      tangent[i] = 0;
    } else {
      const w1 = 2 * dx[i] + dx[i - 1];
      const w2 = dx[i] + 2 * dx[i - 1];
      tangent[i] = (w1 + w2) / (w1 / slope[i - 1] + w2 / slope[i]);
    }
  }
  let d = `M ${coord(pts[0].x)} ${coord(pts[0].y)}`;
  for (let i = 0; i < n - 1; i++) {
    const h = dx[i] / 3;
    d += ` C ${coord(pts[i].x + h)} ${coord(pts[i].y + tangent[i] * h)} ${coord(pts[i + 1].x - h)} ${coord(pts[i + 1].y - tangent[i + 1] * h)} ${coord(pts[i + 1].x)} ${coord(pts[i + 1].y)}`;
  }
  return d;
}

export function stepPath(points) {
  const pts = cleanPoints(points);
  if (!pts.length) return "";
  let d = `M ${coord(pts[0].x)} ${coord(pts[0].y)}`;
  for (let i = 1; i < pts.length; i++) d += ` H ${coord(pts[i].x)} V ${coord(pts[i].y)}`;
  return d;
}

export function lineSeries(points, { curve = "monotone", colour, focus = false, compare = false, lastDot = true } = {}) {
  const pts = cleanPoints(points);
  if (!pts.length) return "";
  const stroke = colourToken(colour);
  const d = curve === "step" ? stepPath(pts) : monotonePath(pts);
  const attrs = [
    `class="chart-line${compare ? " chart-line-compare" : ""}"`,
    `d="${d}"`,
    'fill="none"',
    `stroke="${stroke}"`,
    `stroke-width="${focus ? 2 : 1.5}"`,
    'stroke-linecap="round"',
    'stroke-linejoin="round"',
  ];
  if (compare) attrs.push(`stroke-opacity="${COMPARE_OPACITY}"`, `stroke-dasharray="${COMPARE_DASH}"`);
  let out = `<path ${attrs.join(" ")}/>`;
  if (lastDot && !compare) {
    const last = pts[pts.length - 1];
    out += `<circle class="chart-last-dot" cx="${coord(last.x)}" cy="${coord(last.y)}" r="3" fill="${stroke}"/>`;
  }
  return out;
}

export function stackedArea(series, { xScale, yScale } = {}) {
  if (!Array.isArray(series) || !series.length || !xScale || !yScale) return "";
  const bands = series
    .map((s) => ({ ...s, points: cleanPoints(s && s.points) }))
    .filter((s) => s.points.length);
  if (!bands.length) return "";
  const len = Math.min(...bands.map((s) => s.points.length));
  const running = new Array(len).fill(0);
  const previous = new Array(len).fill(0);
  let out = "";
  for (let b = 0; b < bands.length; b++) {
    const band = bands[b];
    const top = [];
    const bottom = [];
    for (let i = 0; i < len; i++) {
      running[i] += band.points[i].y;
      const x = coord(xScale.at(bands[0].points[i].x));
      top.push([x, coord(yScale.at(running[i]))]);
      bottom.push([x, coord(yScale.at(previous[i]))]);
    }
    let d = `M ${top[0][0]} ${top[0][1]}`;
    for (let i = 1; i < len; i++) d += ` L ${top[i][0]} ${top[i][1]}`;
    for (let i = len - 1; i >= 0; i--) d += ` L ${bottom[i][0]} ${bottom[i][1]}`;
    const cls = `chart-area${band.compare ? " chart-area-compare" : ""}`;
    const opacity = band.compare ? COMPARE_OPACITY : 0.85;
    out += `<path class="${cls}" data-key="${esc(band.key)}" d="${d} Z" fill="${colourToken(band.colour)}" fill-opacity="${opacity}"/>`;
    if (b < bands.length - 1) {
      let sep = `M ${top[0][0]} ${top[0][1]}`;
      for (let i = 1; i < len; i++) sep += ` L ${top[i][0]} ${top[i][1]}`;
      out += `<path class="chart-area-separator" d="${sep}" fill="none" stroke="var(--card)" stroke-width="1"/>`;
    }
    for (let i = 0; i < len; i++) previous[i] = running[i];
  }
  return out;
}

export function bars(items, { band, yScale } = {}) {
  if (!Array.isArray(items) || !items.length || !band || !yScale) return "";
  const baseline = yScale.at(0);
  if (!Number.isFinite(baseline)) return "";
  const width = band.band;
  let out = "";
  for (const item of items) {
    if (!item || !finiteNumber(item.value)) continue;
    const x = band.at(item.label);
    const valueY = yScale.at(item.value);
    const top = Math.min(baseline, valueY);
    const bottom = Math.max(baseline, valueY);
    const height = bottom - top;
    if (!Number.isFinite(x) || !Number.isFinite(valueY) || height <= 0 || width <= 0) continue;
    const r = Math.min(2, width / 2, height / 2);
    const x2 = x + width;
    const d = `M ${coord(x)} ${coord(bottom)} L ${coord(x)} ${coord(top + r)} Q ${coord(x)} ${coord(top)} ${coord(x + r)} ${coord(top)} L ${coord(x2 - r)} ${coord(top)} Q ${coord(x2)} ${coord(top)} ${coord(x2)} ${coord(top + r)} L ${coord(x2)} ${coord(bottom)} Z`;
    const cls = `chart-bar${item.compare ? " chart-bar-compare" : ""}`;
    const opacity = item.compare ? ` fill-opacity="${COMPARE_OPACITY}"` : "";
    out += `<path class="${cls}" d="${d}" fill="${colourToken(item.colour)}"${opacity}/>`;
  }
  return out;
}

function hatchDefs(items, idPrefix) {
  let defs = "";
  for (const item of items) {
    if (!item.hatch) continue;
    const colour = colourToken(item.colour);
    defs += `<pattern id="${esc(`${idPrefix}-hatch-${item.key}`)}" patternUnits="userSpaceOnUse" width="6" height="6" patternTransform="rotate(45)"><line x1="0" y1="0" x2="0" y2="6" stroke="${colour}" stroke-width="1.5"/></pattern>`;
  }
  return defs;
}

// stackedBars draws cause segments for each bucket on a shared band and y scale, hatching
// marked series through a token-coloured pattern and never emitting a hex literal.
export function stackedBars(buckets, { band, yScale, series, idPrefix = "stack" } = {}) {
  if (!Array.isArray(buckets) || !buckets.length || !band || !yScale || !Array.isArray(series) || !series.length) return "";
  const baseline = yScale.at(0);
  if (!Number.isFinite(baseline) || !Number.isFinite(band.band) || band.band <= 0) return "";
  const items = series.filter((item) => item && typeof item === "object");
  if (!items.length) return "";
  const defs = hatchDefs(items, idPrefix);
  let marks = "";
  for (const bucket of buckets) {
    if (!bucket || typeof bucket !== "object") continue;
    const x = band.at(bucket.label);
    if (!Number.isFinite(x)) continue;
    let running = 0;
    for (const item of items) {
      const values = bucket.values && typeof bucket.values === "object" ? bucket.values : null;
      const raw = values ? values[item.key] : undefined;
      const value = Number(raw);
      if (!(value > 0)) continue;
      const bottom = yScale.at(running);
      running += value;
      const top = yScale.at(running);
      const y = Math.min(top, bottom);
      const height = Math.abs(bottom - top);
      if (!Number.isFinite(y) || height <= 0) continue;
      const fill = item.hatch ? `url(#${esc(`${idPrefix}-hatch-${item.key}`)})` : colourToken(item.colour);
      const opacity = finiteNumber(item.opacity) ? ` fill-opacity="${item.opacity}"` : "";
      marks += `<rect class="chart-bar chart-bar-cause" data-cause="${esc(item.key)}" x="${coord(x)}" y="${coord(y)}" width="${coord(band.band)}" height="${coord(height)}" fill="${fill}"${opacity}/>`;
    }
  }
  if (!marks) return "";
  return `<g class="chart-stack">${defs ? `<defs>${defs}</defs>` : ""}${marks}</g>`;
}

const ROW_ATTRS = Object.freeze(["id", "data-report-col", "data-flow-anchor", "data-compare-row"]);

function rowAttrs(row) {
  if (!row.attrs || typeof row.attrs !== "object") return "";
  let out = "";
  for (const name of ROW_ATTRS) {
    const value = row.attrs[name];
    if (value === undefined || value === null || value === "") continue;
    out += ` ${name}="${esc(value)}"`;
  }
  return out;
}

// horizontalStackedBars draws one stacked row per item in board order, with optional row
// labels, a token-coloured compare ghost and directly labelled segment durations.
export function horizontalStackedBars(
  rows,
  { width = 480, rowHeight = 18, rowGap = 12, left = 0, top = 0, labelWidth = 0, series = [], format = null, idPrefix = "hstack" } = {},
) {
  if (!Array.isArray(rows) || !rows.length || !finiteNumber(width) || width <= 0 || !finiteNumber(rowHeight) || rowHeight <= 0) return "";
  if (!Array.isArray(series) || !series.length) return "";
  const items = series.filter((item) => item && typeof item === "object");
  if (!items.length) return "";
  let maxTotal = 0;
  for (const row of rows) {
    if (!row || typeof row !== "object") continue;
    let total = 0;
    for (const item of items) {
      const value = Number(row.values && typeof row.values === "object" ? row.values[item.key] : undefined);
      if (finiteNumber(value) && value > 0) total += value;
    }
    if (total > maxTotal) maxTotal = total;
  }
  const plotLeft = left + (finiteNumber(labelWidth) && labelWidth > 0 ? labelWidth : 0);
  const xScale = linearScale([0, maxTotal > 0 ? maxTotal : 1], [plotLeft, plotLeft + width]);
  const defs = hatchDefs(items, idPrefix);
  let out = "";
  let index = 0;
  for (const row of rows) {
    if (!row || typeof row !== "object") continue;
    const y = top + index * (rowHeight + rowGap);
    index++;
    let inner = "";
    if (row.label !== undefined && row.label !== null && row.label !== "") {
      inner += `<text class="chart-label" x="${coord(plotLeft - 8)}" y="${coord(y + rowHeight / 2)}" text-anchor="end" dominant-baseline="middle" fill="var(--muted)">${esc(row.label)}</text>`;
    }
    let running = 0;
    let marks = "";
    for (const item of items) {
      const raw = row.values && typeof row.values === "object" ? row.values[item.key] : undefined;
      const value = Number(raw);
      if (!(value > 0) || !Number.isFinite(value)) continue;
      const x0 = xScale.at(running);
      running += value;
      const x1 = xScale.at(running);
      const segWidth = x1 - x0;
      if (!Number.isFinite(x0) || !(segWidth > 0)) continue;
      const opacity = row.compare ? COMPARE_OPACITY : finiteNumber(item.opacity) ? item.opacity : null;
      const opacityAttr = opacity === null ? "" : ` fill-opacity="${opacity}"`;
      const radius = Math.min(2, segWidth / 2, rowHeight / 2);
      const right = coord(x0 + segWidth);
      const xStart = coord(x0);
      const yTop = coord(y);
      const yBottom = coord(y + rowHeight);
      const path = `M ${xStart} ${yTop} L ${coord(x0 + segWidth - radius)} ${yTop} Q ${right} ${yTop} ${right} ${coord(y + radius)} L ${right} ${coord(y + rowHeight - radius)} Q ${right} ${yBottom} ${coord(x0 + segWidth - radius)} ${yBottom} L ${xStart} ${yBottom} Z`;
      const fill = item.hatch ? `url(#${esc(`${idPrefix}-hatch-${item.key}`)})` : colourToken(item.colour);
      marks += `<path class="chart-bar chart-bar-cause" data-cause="${esc(item.key)}" d="${path}" fill="${fill}"${opacityAttr}/>`;
      if (typeof format === "function") {
        const label = format(value, item.key);
        if (label && inlineLabelWidth(label) + 6 <= segWidth) {
          marks += `<text class="chart-label chart-direct-label" x="${coord(x0 + segWidth / 2)}" y="${coord(y + rowHeight / 2)}" text-anchor="middle" dominant-baseline="middle" fill="var(--ink)">${esc(label)}</text>`;
        }
      }
    }
    if (!marks && row.note) {
      marks = `<text class="chart-label" x="${coord(plotLeft)}" y="${coord(y + rowHeight / 2)}" dominant-baseline="middle" fill="var(--muted)">${esc(row.note)}</text>`;
    }
    inner += marks;
    const keyAttr = row.key !== undefined && row.key !== null && row.key !== "" ? ` data-row="${esc(row.key)}"` : "";
    out += `<g class="chart-hrow"${keyAttr}${rowAttrs(row)}>${inner}</g>`;
  }
  return out ? `<g class="chart-hstack" data-id="${esc(idPrefix)}">${defs ? `<defs>${defs}</defs>` : ""}${out}</g>` : "";
}

const SCATTER_RADII = [2.5, 4, 5.5];

export function scatter(points, { xScale, yScale } = {}) {
  if (!Array.isArray(points) || !points.length || !xScale || !yScale) return "";
  const valid = points.filter(isFinitePoint);
  if (!valid.length) return "";
  let maxSize = 0;
  for (const point of valid) if (finiteNumber(point.size) && point.size > maxSize) maxSize = point.size;
  let out = "";
  for (const point of valid) {
    const cx = xScale.at(point.x);
    const cy = yScale.at(point.y);
    if (!Number.isFinite(cx) || !Number.isFinite(cy)) continue;
    const size = finiteNumber(point.size) ? point.size : 0;
    const ratio = maxSize > 0 ? size / maxSize : 0;
    const r = maxSize <= 0 || size <= 0 ? SCATTER_RADII[0] : ratio > 2 / 3 ? SCATTER_RADII[2] : ratio > 1 / 3 ? SCATTER_RADII[1] : SCATTER_RADII[0];
    const card = point.id !== undefined && point.id !== null && point.id !== "";
    const idAttr = card ? ` tabindex="0" data-card="${esc(point.id)}" data-card-id="${esc(point.id)}"` : "";
    out += `<circle class="chart-scatter" cx="${coord(cx)}" cy="${coord(cy)}" r="${r}" fill="${colourToken(point.colour)}" fill-opacity="0.7" stroke="var(--card)" stroke-width="1"${idAttr}/>`;
  }
  return out;
}

export function referenceLine({ y, label, scale, width } = {}) {
  if (!finiteNumber(y) || !scale || !finiteNumber(width) || width <= 0) return "";
  const py = scale.at(y);
  if (!Number.isFinite(py)) return "";
  return `<line class="chart-reference" x1="0" y1="${coord(py)}" x2="${coord(width)}" y2="${coord(py)}" stroke="var(--muted)" stroke-width="1" stroke-dasharray="4 3"/><text class="chart-label chart-reference-label" x="${coord(width)}" y="${coord(py - 4)}" text-anchor="end" fill="var(--muted)">${esc(label)}</text>`;
}

function xKey(value) {
  if (value instanceof Date) return value.getTime();
  if (typeof value === "number") return value;
  if (typeof value === "string") return Date.parse(value);
  return NaN;
}

const MARKER_LABEL_GAP = 6;
const MARKER_DETAIL_LIMIT = 8;

// markerLabelFits proves a latest-marker label fits inside the plot width and clears the
// previous marker's diamond and count badge when the label sits to the left of its diamond.
export function markerLabelFits(label, { x, width, previousX = null, previousCount = 1 } = {}) {
  const text = typeof label === "string" ? label : "";
  if (!text || !finiteNumber(x) || !finiteNumber(width) || width <= 0) return false;
  const right = x - MARKER_LABEL_GAP;
  const left = right - labelWidth(text);
  if (left < 0 || right > width) return false;
  if (finiteNumber(previousX) && previousX < x) {
    const reach = previousCount > 1 ? MARKER_LABEL_GAP + labelWidth(String(previousCount)) + 3 : 3;
    if (left < previousX + reach + 4) return false;
  }
  return true;
}

export function markers(annotations, { xScale, height, width, latestX, trackY } = {}) {
  if (!Array.isArray(annotations) || !annotations.length || !xScale || !finiteNumber(height) || height <= 0) return "";
  const entries = [];
  for (const ann of annotations) {
    if (!ann) continue;
    const key = xKey(ann.x);
    const x = xScale.at(ann.x);
    if (!Number.isFinite(key) || !Number.isFinite(x)) continue;
    const details = Array.isArray(ann.details) ? ann.details : [];
    const rawCount = Number(ann.count);
    const count = Number.isFinite(rawCount) && rawCount > 0 ? Math.round(rawCount) : Math.max(1, details.length);
    const day = typeof ann.day === "string" && ann.day ? ann.day : formatDate(ann.x);
    const label = typeof ann.label === "string" ? ann.label : "";
    entries.push({ x, key, details, count, day, label });
  }
  if (!entries.length) return "";
  const target = latestX === undefined ? Math.max(...entries.map((entry) => entry.key)) : xKey(latestX);
  let shown = 0;
  let best = Infinity;
  for (let i = 0; i < entries.length; i++) {
    const distance = Math.abs(entries[i].key - target);
    if (distance < best || (distance === best && entries[i].key > entries[shown].key)) {
      best = distance;
      shown = i;
    }
  }
  const plotWidth = finiteNumber(width) && width > 0 ? width : 0;
  const track = finiteNumber(trackY) ? trackY : 0;
  const latest = entries[shown];
  let previous = null;
  for (let i = 0; i < entries.length; i++) {
    if (i === shown || entries[i].x >= latest.x) continue;
    if (!previous || entries[i].x > previous.x) previous = entries[i];
  }
  const showLabel = markerLabelFits(latest.label, {
    x: latest.x,
    width: plotWidth,
    previousX: previous ? previous.x : null,
    previousCount: previous ? previous.count : 1,
  });
  let out = `<line class="chart-marker-track" x1="0" y1="${coord(track)}" x2="${coord(plotWidth)}" y2="${coord(track)}" stroke="var(--hairline)" stroke-width="1"/>`;
  for (let i = 0; i < entries.length; i++) {
    const { x, count, day, details, label } = entries[i];
    const lines = [`${day} · ${count} changes`];
    for (const item of details.slice(0, MARKER_DETAIL_LIMIT)) {
      const subject = item && typeof item.subject === "string" && item.subject.trim() ? item.subject.trim() : "Change";
      const areas = item && Array.isArray(item.areas) ? item.areas.filter(Boolean).join(", ") : "";
      lines.push(areas ? `${subject} · ${areas}` : subject);
    }
    if (details.length > MARKER_DETAIL_LIMIT) lines.push(`+${details.length - MARKER_DETAIL_LIMIT} more`);
    const title = lines.map(esc).join("\n");
    const shownClass = i === shown && showLabel ? " shown" : "";
    const badge =
      count > 1
        ? `<text class="chart-marker-count" x="${coord(x + 6)}" y="${coord(track + 3)}" fill="var(--pine)">${count}</text>`
        : "";
    const labelText = label
      ? `<text class="chart-marker-label" x="${coord(x - MARKER_LABEL_GAP)}" y="${coord(track + 3)}" text-anchor="end" fill="var(--ink)">${esc(label)}</text>`
      : "";
    out += `<g class="chart-marker${shownClass}" tabindex="0"><title>${title}</title><line x1="${coord(x)}" y1="${coord(track)}" x2="${coord(x)}" y2="${coord(height)}" stroke="var(--pine)" stroke-opacity="0.5" stroke-width="1" class="chart-marker-rule"/><path class="chart-marker-diamond" d="M ${coord(x)} ${coord(track - 3)} L ${coord(x + 3)} ${coord(track)} L ${coord(x)} ${coord(track + 3)} L ${coord(x - 3)} ${coord(track)} Z" fill="var(--pine)"/>${badge}${labelText}</g>`;
  }
  return out;
}

// plotHTML assembles a translated plot group from the chart primitives: grid, y axis,
// marks, optional annotation layer and x labels, for single charts and small multiples.
export function plotHTML({
  left = 0,
  top = 0,
  width,
  height,
  yTicks,
  yScale,
  marks = "",
  annotations = null,
  xScale = null,
  latestX,
  markerTrackY,
  xLabels = null,
  formatTick = null,
} = {}) {
  if (!finiteNumber(width) || width <= 0 || !finiteNumber(height) || height <= 0 || !yScale) return "";
  const grid = gridHTML(yTicks, yScale, { width });
  const axis = axisHTML(yTicks, yScale, { width, formatTick });
  const placed = [];
  let labels = "";
  for (const item of Array.isArray(xLabels) ? xLabels : []) {
    if (!item || !finiteNumber(item.x) || typeof item.label !== "string") continue;
    const anchor = item.anchor === "start" || item.anchor === "end" ? item.anchor : "middle";
    const w = labelWidth(item.label);
    const start = anchor === "start" ? item.x : anchor === "end" ? item.x - w : item.x - w / 2;
    const end = start + w;
    if (placed.some(([a, b]) => start < b + X_LABEL_GAP && end + X_LABEL_GAP > a)) continue;
    placed.push([start, end]);
    labels += `<text class="chart-label" x="${coord(item.x)}" y="${coord(height + 20)}" text-anchor="${anchor}" fill="var(--muted)">${esc(item.label)}</text>`;
  }
  const overlay =
    Array.isArray(annotations) && xScale
      ? markers(annotations, { xScale, height, width, latestX, trackY: markerTrackY })
      : "";
  const body = `${grid}${axis}${marks ?? ""}${overlay}${labels}`;
  return `<g transform="translate(${coord(left)} ${coord(top)})">${body}</g>`;
}

export function directLabels(labels, { height, minGap = 14, right } = {}) {
  if (!Array.isArray(labels) || !labels.length || !finiteNumber(height) || height <= 0 || !finiteNumber(minGap) || minGap < 0) return "";
  const valid = labels
    .filter((label) => label && finiteNumber(label.y))
    .map((label) => ({ name: label.name, colour: colourToken(label.colour), y: label.y }));
  if (!valid.length) return "";
  valid.sort((a, b) => a.y - b.y);
  const ys = valid.map((label) => label.y);
  for (let i = 1; i < ys.length; i++) ys[i] = Math.max(ys[i], ys[i - 1] + minGap);
  const overflow = ys[ys.length - 1] - height;
  if (overflow > 0) for (let i = 0; i < ys.length; i++) ys[i] -= overflow;
  const underflow = -ys[0];
  if (underflow > 0) for (let i = 0; i < ys.length; i++) ys[i] += underflow;
  return valid
    .map((label, i) => `<text class="chart-label chart-direct-label" x="${coord(right ?? 0)}" y="${coord(Math.min(height, Math.max(0, ys[i])))}" fill="${label.colour}" text-anchor="end">${esc(label.name)}</text>`)
    .join("");
}

const safeCoord = (n) => (finiteNumber(n) ? coord(n) : 0);

export function chartFrame({ title, subtitle, ariaLabel, width, height, body } = {}) {
  const label = esc(ariaLabel || title || "Chart");
  const w = finiteNumber(width) && width > 0 ? width : DEFAULT_CHART_WIDTH;
  const h = finiteNumber(height) && height > 0 ? height : DEFAULT_CHART_HEIGHT;
  return `<figure class="chart"><figcaption class="chart-title">${esc(title)}</figcaption><p class="chart-subtitle">${esc(subtitle)}</p><svg class="chart-plot" role="img" aria-label="${label}" viewBox="0 0 ${coord(w)} ${coord(h)}" width="${coord(w)}" height="${coord(h)}" tabindex="0">${body ?? ""}</svg></figure>`;
}

export function gridHTML(ticks, yScale, { width, baseline = true } = {}) {
  if (!yScale) return "";
  let out = "";
  const list = Array.isArray(ticks) ? ticks.slice(0, 4) : [];
  for (const tick of list) {
    const y = yScale.at(tick);
    if (!Number.isFinite(y)) continue;
    out += `<line class="chart-grid" x1="0" y1="${coord(y)}" x2="${coord(width)}" y2="${coord(y)}" stroke="var(--hairline)" stroke-width="1"/>`;
  }
  if (baseline) {
    const y = yScale.at(0);
    if (Number.isFinite(y)) {
      out += `<line class="chart-baseline" x1="0" y1="${coord(y)}" x2="${coord(width)}" y2="${coord(y)}" stroke="var(--ink)" stroke-opacity="0.4" stroke-width="1"/>`;
    }
  }
  return out;
}

function axisLabel(value) {
  return Number.isInteger(value) ? formatCount(value) : String(Number(value.toPrecision(6)));
}

export function axisHTML(ticks, yScale, { width, formatTick = null } = {}) {
  if (!yScale) return "";
  const list = Array.isArray(ticks) ? ticks.slice(0, 4) : [];
  let out = "";
  for (const tick of list) {
    if (!finiteNumber(tick)) continue;
    const y = yScale.at(tick);
    if (!Number.isFinite(y)) continue;
    const label = typeof formatTick === "function" ? formatTick(tick) : axisLabel(tick);
    out += `<text class="chart-label" x="-8" y="${coord(y)}" text-anchor="end" dominant-baseline="middle" fill="var(--muted)">${esc(label)}</text>`;
  }
  return out;
}

export function crosshairHTML(x, { height } = {}) {
  if (!finiteNumber(x) || !finiteNumber(height) || height <= 0) return "";
  return `<line class="chart-crosshair" x1="${coord(x)}" y1="0" x2="${coord(x)}" y2="${coord(height)}" stroke="var(--ink)" stroke-opacity="0.25" stroke-width="1"/>`;
}

export function tooltipHTML({ x, y, title, rows } = {}) {
  const list = Array.isArray(rows) ? rows : [];
  const rowHtml = list
    .filter((row) => row && typeof row === "object")
    .map((row) => `<div class="chart-tooltip-row"><span class="chart-tooltip-name" style="color:${colourToken(row.colour)}">${esc(row.name)}</span><span class="chart-tooltip-value">${esc(row.value)}</span></div>`)
    .join("");
  return `<div class="chart-tooltip" role="tooltip" style="left:${safeCoord(x)}px;top:${safeCoord(y)}px"><div class="chart-tooltip-title">${esc(title)}</div>${rowHtml}</div>`;
}

export function legendHTML(series, { stacked = false, always = false } = {}) {
  const list = Array.isArray(series) ? series : [];
  if (!always && (!stacked || list.length <= 5)) return "";
  const items = list
    .map((item) => {
      const colour = colourToken(item && item.colour);
      let style = `background:${colour}`;
      if (item && item.hatch) style = `background:repeating-linear-gradient(45deg, ${colour} 0 1.5px, transparent 1.5px 5px)`;
      else if (item && finiteNumber(item.opacity)) style = `background:${colour};opacity:${item.opacity}`;
      return `<span class="chart-legend-item"><span class="chart-swatch" style="${style}"></span>${esc(item && (item.label ?? item.key))}</span>`;
    })
    .join("");
  return `<div class="chart-legend">${items}</div>`;
}

function sparklineSVG(spark) {
  const values = Array.isArray(spark) ? spark.filter(finiteNumber) : [];
  let d = "";
  if (values.length > 1) {
    const min = Math.min(...values);
    const max = Math.max(...values);
    const span = max - min;
    const points = values.map((value, i) => ({
      x: (i / (values.length - 1)) * 60 + 2,
      y: span === 0 ? 12 : 20 - ((value - min) / span) * 16,
    }));
    d = monotonePath(points);
  }
  return `<svg class="headline-spark" viewBox="0 0 64 24" width="64" height="24" aria-hidden="true"><path d="${d}" fill="none" stroke="var(--chart-pine-1)" stroke-width="1.5" stroke-linecap="round" stroke-linejoin="round"/></svg>`;
}

export function headlineHTML({ label, n = null, value, spark, delta, deltaBetter, pending = false } = {}) {
  const labelText = n !== null && finiteNumber(Number(n)) ? `${label} · n = ${formatCount(n)}` : String(label ?? "");
  const text = String(delta ?? "").trim();
  let deltaHtml = "";
  if (text) {
    let arrow;
    let deltaText;
    if (/^[↑↓]/.test(text)) {
      arrow = text[0];
      deltaText = text.slice(1).trim();
    } else if (text === "no change" || text.startsWith("n = ")) {
      arrow = "";
      deltaText = text;
    } else {
      arrow = text.startsWith("-") ? "↓" : "↑";
      deltaText = text.replace(/^[+-]\s*/, "");
    }
    const deltaClass = deltaBetter === true ? "better" : deltaBetter === false ? "worse" : "neutral";
    deltaHtml = `<div class="headline-delta ${deltaClass}">${arrow ? `${arrow} ` : ""}${esc(deltaText)}</div>`;
  }
  const cls = `headline${pending ? " headline-pending" : ""}`;
  return `<div class="${cls}"><div class="headline-label">${esc(labelText)}</div><div class="headline-value">${esc(value)}</div>${pending ? "" : sparklineSVG(spark)}${deltaHtml}</div>`;
}

export function emptyHTML(message = "No cards closed in this range") {
  return `<p class="chart-empty">${esc(message)}</p>`;
}

export function tableHTML({ columns, rows, caption } = {}) {
  const cols = Array.isArray(columns) ? columns : [];
  const head = `<thead><tr>${cols.map((column) => `<th>${esc(column)}</th>`).join("")}</tr></thead>`;
  const body = (Array.isArray(rows) ? rows : [])
    .filter((row) => Array.isArray(row))
    .map((row) => `<tr>${row.map((cell) => `<td>${esc(cell)}</td>`).join("")}</tr>`)
    .join("");
  const cap = caption ? `<caption>${esc(caption)}</caption>` : "";
  return `<table class="chart-table">${cap}${head}<tbody>${body}</tbody></table>`;
}

export function rangeControlHTML({ options, active, compare = false } = {}) {
  const list = Array.isArray(options) ? options : [];
  const items = list
    .map((option) => {
      const value = option && typeof option === "object" ? option.id : option;
      const label = option && typeof option === "object" ? option.label : option;
      const isActive = String(value) === String(active);
      return `<button type="button" class="chart-range-option${isActive ? " active" : ""}" data-range="${esc(value)}" aria-pressed="${isActive}">${esc(label)}</button>`;
    })
    .join("");
  const toggleClass = `chart-range-compare${compare ? " active" : ""}`;
  return `<div class="chart-range" role="group" aria-label="Range">${items}<button type="button" class="${toggleClass}" aria-pressed="${compare}">Compare with previous period</button></div>`;
}
