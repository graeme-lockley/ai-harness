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
    ticks: (cap = 4) => niceTicks(d0, d1, cap).map(at),
  };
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
