// Pure builder for the column definition popover body. No DOM and no measurement: main.js
// owns the overlay element, placement and event wiring; tests drive this module directly.
import { esc } from "./html";
import { actionAttempts, attemptRungs, displayName, typeIcon, typeWord, wipText } from "./column";
import { icon } from "./icons";
import { renderMarkdown } from "./markdown";
import {
  boardFilePath,
  fileHref,
  linkifyPaths,
  linkifyProsePaths,
  pathLinkHTML,
} from "./filelinks";

const REQUIRED_LISTS = ["header", "fields", "sections", "checklists", "closed", "resolved"];

function definitionOf(col) {
  const d = col.definition ?? {};
  return {
    description: d.description || "",
    action: d.action || null,
    gates: d.gates || [],
    publish: d.publish || null,
    rework: d.rework || null,
    wait: d.wait || null,
    next: d.next || [],
  };
}

const kvHTML = (label, value) =>
  `<div class="ci-kv">${esc(label)} <span class="ci-mono">${esc(value)}</span></div>`;
const kvRaw = (label, valueHTML) => `<div class="ci-kv">${esc(label)} ${valueHTML}</div>`;

const proseHTML = (value) => renderMarkdown(linkifyProsePaths(String(value)));
const proseBlock = (cls, value) => `<div class="${cls} ci-prose">${proseHTML(value)}</div>`;
const isPathRef = (value) => {
  const trimmed = String(value).trim();
  return /^\S+$/.test(trimmed) && (trimmed.includes("/") || /\.\w+$/.test(trimmed));
};
const promptHTML = (label, value) => {
  if (!isPathRef(value)) {
    return `<div class="ci-prompt"><span class="ci-prompt-label">${esc(label)}</span><div class="ci-prose">${proseHTML(value)}</div></div>`;
  }
  const anchor = pathLinkHTML(value);
  return kvRaw(label, `<span class="ci-mono">${anchor ?? esc(value)}</span>`);
};
const runHTML = (value) => `<span class="ci-mono">${linkifyPaths(value)}</span>`;

function actionHTML(a) {
  if (!a) return "";
  const type = a.type || "";
  const ic = typeIcon(type);
  const parts = [
    `<h3 class="ci-h ci-ic-${esc(type)}">${ic ? icon(ic) : ""}${esc(typeWord(type))}</h3>`,
  ];
  if (a.description) parts.push(proseBlock("ci-lead", a.description));
  if (a.prompt) parts.push(promptHTML("prompt", a.prompt));
  if (type === "agent") {
    if (a.budget) parts.push(kvHTML("budget", a.budget));
    if (a.timeout) parts.push(kvHTML("timeout", a.timeout));
    parts.push(kvHTML("attempts", actionAttempts(a)));
    const rungs = attemptRungs(a);
    if (rungs.length) {
      const items = rungs.map(
        (r) =>
          `<li>attempts ${esc(r.range)} → <span class="ci-model">${esc(r.model)}</span>${
            r.description ? proseBlock("ci-rung-desc", r.description) : ""
          }</li>`,
      );
      parts.push(`<ol class="ci-ladder">${items.join("")}</ol>`);
    }
  } else if (type === "command") {
    if (a.run) parts.push(kvRaw("run", runHTML(a.run)));
    if (a.timeout) parts.push(kvHTML("timeout", a.timeout));
  }
  return `<section class="ci-sec ci-action">${parts.join("")}</section>`;
}

function publishHTML(p) {
  if (!p) return "";
  const type = p.type || "";
  const ic = type === "land" ? icon("git-merge") : "";
  const parts = [`<h3 class="ci-h ci-ic-ink">${ic}Publish ${esc(typeWord(type))}</h3>`];
  if (p.description) parts.push(proseBlock("ci-lead", p.description));
  if (p.run) parts.push(kvRaw("run", runHTML(p.run)));
  if (p.timeout) parts.push(kvHTML("timeout", p.timeout));
  if (p.prompt) parts.push(promptHTML("prompt", p.prompt));
  return `<section class="ci-sec ci-publish">${parts.join("")}</section>`;
}

function reworkHTML(r) {
  if (!r) return "";
  return `<section class="ci-sec ci-rework"><h3 class="ci-h ci-ic-ink">${icon("rotate-ccw")}Rework</h3><div class="ci-kv">${esc(displayName(r.column))} <span class="ci-mono">limit ${esc(r.limit)}</span></div></section>`;
}

function waitHTML(w) {
  if (!w) return "";
  const published = Array.isArray(w.published) ? w.published : [];
  const rows = published.length ? `<div class="ci-kv">published: <span class="ci-mono">${esc(published.join(", "))}</span></div>` : "";
  return `<section class="ci-sec ci-wait"><h3 class="ci-h ci-ic-ink">${icon("circle")}Wait</h3>${rows}</section>`;
}

function nextHTML(rows) {
  if (!rows.length) return "";
  const items = rows
    .map(
      (n) =>
        `<li>${esc(displayName(n.column))}${n.when ? ` <code class="ci-when">${esc(n.when)}</code>` : ""}</li>`,
    )
    .join("");
  return `<section class="ci-sec ci-next"><h3 class="ci-h ci-ic-ink">${icon("arrow-right")}Next</h3><ul class="ci-next">${items}</ul></section>`;
}

function requireHTML(req) {
  const rows = [];
  for (const key of REQUIRED_LISTS) {
    const list = req?.[key] || [];
    if (list.length) rows.push(`<div class="ci-kv">${key}: ${esc(list.join(", "))}</div>`);
  }
  return rows.join("");
}

function gateHTML(g) {
  const type = g.type || "";
  const ic = typeIcon(type);
  const head = [];
  if (ic) head.push(icon(ic, { size: 14 }));
  head.push(`<span class="ci-gate-id">${esc(g.id)}</span>`);
  head.push(`<span class="ci-gate-type">${esc(typeWord(type))}</span>`);
  if (g.timeout) head.push(`<span class="ci-gate-time">timeout ${esc(g.timeout)}</span>`);
  const desc = g.description ? proseBlock("ci-gate-desc", g.description) : "";
  const detail = [];
  if (type === "command") {
    if (g.run) detail.push(kvRaw("run", runHTML(g.run)));
  } else if (type === "card") {
    detail.push(requireHTML(g.require));
  } else if (type === "human") {
    if (g.prompt) detail.push(promptHTML("prompt", g.prompt));
  } else if (type === "llm") {
    if (g.model) detail.push(kvHTML("model", g.model));
    if (g.prompt) detail.push(promptHTML("prompt", g.prompt));
  }
  return `<li class="ci-gate ci-gate-${esc(type)}"><div class="ci-gate-head">${head.join("")}</div>${desc}${detail.join("")}</li>`;
}

function gatesHTML(gates) {
  const body = gates.length
    ? `<ul class="ci-gates">${gates.map(gateHTML).join("")}</ul>`
    : `<p class="ci-none">no gates</p>`;
  return `<section class="ci-sec ci-gates"><h3 class="ci-h ci-ic-ink">${icon("shield-check")}Gates</h3>${body}</section>`;
}

function footerHTML(board) {
  const file = boardFilePath(board);
  if (!file) return "";
  const href = fileHref(file);
  return `<div class="ci-foot"><a class="ci-file ci-file-link" href="${esc(href)}" title="${esc(file)}">${esc(file)}</a></div>`;
}

export function columnInfoHTML(col, { entry = false, board = "" } = {}) {
  const d = definitionOf(col);
  const marks = [];
  if (entry) marks.push(`<span class="ci-mark" aria-label="entry">${icon("log-in")}</span>`);
  if (col.publish === "land") marks.push(`<span class="ci-mark" aria-label="land">${icon("git-merge")}</span>`);
  const desc = d.description ? proseBlock("ci-desc", d.description) : "";
  const head = `<div class="ci-head"><div class="ci-title"><span class="ci-name">${esc(displayName(col.id))}</span>${marks.join("")}<span class="ci-wip${col.full ? " limit" : ""}">${esc(wipText(col))}</span></div>${desc}</div>`;
  const rail = [
    actionHTML(d.action),
    publishHTML(d.publish),
    reworkHTML(d.rework),
    waitHTML(d.wait),
    nextHTML(d.next),
  ]
    .filter(Boolean)
    .join("");
  const main = gatesHTML(d.gates);
  return `${head}<div class="ci-body"><div class="ci-rail">${rail}</div><div class="ci-main">${main}</div></div>${footerHTML(board)}`;
}

// infoRect keeps the fixed popover inside the viewport: shrink to the 16px gutters on narrow
// screens, flip inward at the right edge, clamp to the gutter bounds, then choose the roomier
// side (preferring below when it clears minHeight).
export function infoRect(anchor, view, { width = 760, gutter = 16, gap = 6, minHeight = 200 } = {}) {
  const w = Math.min(width, view.width - gutter * 2);
  let left = anchor.left;
  if (left + w > view.width - gutter) left = anchor.right - w;
  left = Math.max(gutter, Math.min(left, view.width - gutter - w));
  const below = view.height - (anchor.bottom + gap) - gutter;
  const above = anchor.top - gap - gutter;
  const fitsBelow = below >= minHeight || below >= above;
  const maxHeight = Math.max(minHeight, fitsBelow ? below : above);
  const top = fitsBelow ? anchor.bottom + gap : Math.max(gutter, anchor.top - gap - maxHeight);
  return { left, top, width: w, maxHeight };
}
