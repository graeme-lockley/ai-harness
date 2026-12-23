// Pure, DOM-free vocabulary for the Log tab's run picker and timed run header. `main.js`
// injects these strings and owns the sockets, selection and timers.
import { displayName } from "./column";
import { elapsedText } from "./elapsed";
import { esc } from "./html";
import { icon } from "./icons";

const SEP = '<span class="sep">·</span>';
const joinBits = (bits) => bits.join(SEP);

// runState classifies a run for the picker mark: in flight, ok, bad, unavailable or no mark.
export function runState(run) {
  if (!run) return "";
  if (!run.ended_at) return "live";
  if (run.outcome === "ok") return "ok";
  if (run.outcome === "stuck" || run.outcome === "interrupted") return "bad";
  if (run.outcome === "unavailable") return "unavailable";
  return "";
}

const MARKS = {
  live: { icon: "circle-dot", label: "in flight" },
  ok: { icon: "check", label: "ok" },
  unavailable: { icon: "unplug", label: "unavailable" },
};

// runMark returns the styled state mark for a run: circle-dot pine while live, check moss when
// ok, unplug when the model could not serve it, x rust when stuck or interrupted. The class is
// the token hook, never a colour literal.
export function runMark(run) {
  const state = runState(run);
  if (!state) return "";
  const mark = MARKS[state] ?? { icon: "x", label: String(run.outcome ?? "") };
  return `<span class="run-state ${state}" title="${esc(mark.label)}" aria-label="${esc(mark.label)}">${icon(mark.icon, { size: 14 })}</span>`;
}

// runLabel is the escaped text part of a picker row: column · step [· kind] · attempt N.
// Kind is shown only when it differs from step so an action run stays Build · Action.
export function runLabel(run) {
  const bits = [esc(displayName(run.column)), esc(displayName(run.step))];
  if (run.kind && run.kind !== run.step) bits.push(esc(displayName(run.kind)));
  bits.push(`attempt ${esc(run.attempt)}`);
  return bits.join(" · ");
}

export function runPickerHTML(runs, selectedId) {
  if (!runs?.length) return `<p class="empty">This card has not run yet.</p>`;
  return runs
    .map((run) => {
      const active = run.id === selectedId;
      const cls = active ? "run active" : "run";
      return `<button class="${cls}" data-run="${esc(run.id)}" aria-pressed="${active ? "true" : "false"}">${runMark(run)}${runLabel(run)}</button>`;
    })
    .join("");
}

// pickRun is the sticky-selection rule: keep the operator's choice while it exists, else the
// run in flight, else the latest, else nothing.
export function pickRun(runs, selectedId) {
  if (!runs?.length) return null;
  if (selectedId && runs.some((r) => r.id === selectedId)) return selectedId;
  const live = runs.find((r) => runState(r) === "live");
  return live ? live.id : runs[0].id;
}

// formatStamp prints a Date as local YYYY-MM-DD HH:MM:SS from its local fields, "" when invalid.
export function formatStamp(date) {
  if (!(date instanceof Date) || Number.isNaN(date.getTime())) return "";
  const pad = (n, w = 2) => String(n).padStart(w, "0");
  return `${pad(date.getFullYear(), 4)}-${pad(date.getMonth() + 1)}-${pad(date.getDate())} ${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}`;
}

// runHeaderHTML is the inner markup of #run-head: column · step, model (agent runs), ×attempt
// past 1, started stamp; then a ticking elapsed while live, or ended stamp, duration and mark.
export function runHeaderHTML(run, now = Date.now()) {
  if (!run) return "";
  const live = runState(run) === "live";
  const bits = [`<span class="step">${esc(displayName(run.column))} · ${esc(displayName(run.step))}</span>`];
  if (run.model) bits.push(`<span class="model">${esc(run.model)}</span>`);
  if (run.attempt > 1) bits.push(`<span class="attempt" title="attempt ${esc(run.attempt)}">×${esc(run.attempt)}</span>`);
  bits.push(`<span class="started">started ${esc(formatStamp(new Date(Date.parse(run.started_at))))}</span>`);
  if (live) {
    bits.push(`<span class="elapsed" data-started-at="${esc(run.started_at)}">${esc(elapsedText(run, now))}</span>`);
  } else {
    const ended = Date.parse(run.ended_at);
    bits.push(`<span class="ended">ended ${esc(formatStamp(new Date(ended)))} · took ${esc(elapsedText(run, ended))}</span>`);
    const mark = runMark(run);
    if (mark) bits.push(mark);
  }
  return `<div class="run-meta">${joinBits(bits)}</div>`;
}
