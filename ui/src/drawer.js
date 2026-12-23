// Pure, DOM-free builders for the card drawer studio sheet. `main.js` injects the strings
// these return and owns the sockets, clipboard and dialog wiring.
import { elapsedText, timedRun } from "./elapsed";
import { factEntries } from "./card";
import { displayName, SUB_ICON } from "./column";
import { esc } from "./html";
import { icon } from "./icons";
import { renderMarkdown } from "./markdown";

const SEP = '<span class="sep">·</span>';
const joinBits = (bits) => bits.join(SEP);

export function drawerTitle(c) {
  const prio = c?.priority === "high" ? '<span class="prio" aria-label="high"></span>' : "";
  return `${prio}${esc(c?.title)}`;
}

export function drawerMeta(c) {
  const p = c?.position || {};
  const bits = [];
  if (p.column) bits.push(`<span class="d-col">${esc(displayName(p.column))}</span>`);
  if (p.sub_column) {
    const mark = SUB_ICON[p.sub_column] ? icon(SUB_ICON[p.sub_column], { size: 12 }) : "";
    bits.push(`<span class="d-sub">${mark}${esc(displayName(p.sub_column))}</span>`);
  }
  if (c?.template) bits.push(`<span class="d-template">${esc(c.template)}</span>`);
  const id = `<button class="copy-id" data-copy="${esc(c?.id)}" title="Copy id" aria-label="Copy id">${icon("copy", { size: 12 })}<span>${esc(c?.id)}</span></button>`;
  return `${bits.length ? `${joinBits(bits)}${SEP}` : ""}${id}`;
}

// tailLines keeps the last n lines of a log for the now strip; an empty log stays empty.
export function tailLines(text, n = 3) {
  const s = String(text ?? "");
  if (!s) return "";
  const lines = s.endsWith("\n") ? s.slice(0, -1).split("\n") : s.split("\n");
  return lines.slice(-n).join("\n");
}

export function nowStrip(c, now = Date.now()) {
  if (!c || c.failed) return "";
  const run = timedRun(c);
  if (run || c.running) {
    const bits = [];
    if (run?.step) bits.push(`<span class="step">${esc(displayName(run.step))}</span>`);
    if (run?.model) bits.push(`<span class="model">${esc(run.model)}</span>`);
    const elapsed = elapsedText(run, now);
    if (elapsed !== null) {
      bits.push(`<span class="elapsed" data-started-at="${esc(run.started_at)}">${esc(elapsed)}</span>`);
    }
    const meta = bits.length ? `<div class="now-meta">${joinBits(bits)}</div>` : "";
    return `<div class="now-strip running">${meta}<pre class="now-log" aria-live="polite"></pre></div>`;
  }
  if (c.awaiting) {
    const mark = `<span class="state awaiting">${icon("hand", { size: 16 })}</span>`;
    const name = `<span class="now-step">${esc(displayName(c.awaiting))}</span>`;
    const pass = `<button data-act="pass" class="primary" title="Pass" aria-label="Pass">${icon("check", { size: 14 })}</button>`;
    const fail = `<button data-act="fail" class="danger" title="Fail" aria-label="Fail">${icon("x", { size: 14 })}</button>`;
    return `<div class="now-strip awaiting">${mark}${name}${pass}${fail}</div>`;
  }
  return "";
}

export function factList(facts) {
  const entries = factEntries(facts);
  if (!entries.length) return "";
  const rows = entries
    .map((e) => {
      let dd;
      if (e.kind === "branch") {
        dd = `<span class="fact branch" data-copy="${esc(e.value)}">${icon("git-branch", { size: 14 })}${esc(e.value)}</span>`;
      } else if (e.kind === "sha") {
        dd = `<code class="fact sha" data-copy="${esc(e.value)}">${esc(e.value)}</code>`;
      } else if (e.kind === "url") {
        dd = `<a class="fact url" href="${esc(e.value)}" target="_blank" rel="noopener noreferrer">${icon("link", { size: 14 })}${esc(e.value)}</a>`;
      } else {
        dd = `<span class="fact kv">${esc(e.key)}: ${esc(e.value)}</span>`;
      }
      return `<div class="fact-row"><dt>${esc(e.key)}</dt><dd>${dd}</dd></div>`;
    })
    .join("");
  return `<dl class="facts">${rows}</dl>`;
}

export function runOutcome(c) {
  const outcome = c?.last_run?.outcome;
  if (outcome === "ok") return `<span class="outcome ok">${icon("check", { size: 14 })}${esc(outcome)}</span>`;
  if (outcome === "stuck" || outcome === "interrupted") {
    return `<span class="outcome bad">${icon("x", { size: 14 })}${esc(outcome)}</span>`;
  }
  return "";
}

export function evidenceHTML(c) {
  const facts = factList(c?.facts);
  const outcome = runOutcome(c);
  const attempts = c?.attempts > 1 ? `<span class="attempt" title="attempt ${c.attempts}">×${c.attempts}</span>` : "";
  const body = [facts, outcome, attempts].filter(Boolean).join("");
  return body ? `<div class="evidence">${body}</div>` : "";
}

// sections splits a card body on level-two headings and drops the preamble before the first.
export function sections(body) {
  const out = [];
  let current = null;
  for (const line of String(body ?? "").split("\n")) {
    if (line.startsWith("## ")) {
      current = { heading: line.slice(3).trim(), markdown: "" };
      out.push(current);
    } else if (current) {
      current.markdown += `${line}\n`;
    }
  }
  for (const s of out) s.markdown = s.markdown.trimEnd();
  return out;
}

const PLAN_HEADINGS = ["Task graph", "Tasks", "Acceptance criteria", "Risks"];

export function planHTML(body) {
  const byHeading = new Map(sections(body).map((s) => [s.heading, s.markdown]));
  const parts = [];
  for (const heading of PLAN_HEADINGS) {
    const md = byHeading.get(heading);
    if (!md) continue;
    parts.push(`<section class="plan-section"><h2>${esc(heading)}</h2>${renderMarkdown(md)}</section>`);
  }
  if (!parts.length) return `<div class="empty">This card has no plan sections yet.</div>`;
  return `<div class="plan">${parts.join("")}</div>`;
}
