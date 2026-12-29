// Elapsed-time rules for the agents header. Pure functions with no DOM and an explicit
// clock, so `bun test` can pin which run is timed and how its age reads.
import { short } from "./html";

export function timedRun(card) {
  if (!card || !card.last_run) return null;
  if (typeof card.last_run.ended_at === "string" && card.last_run.ended_at !== "") return null;
  return card.last_run;
}

export function formatElapsed(ms) {
  const total = Math.max(0, Math.floor(ms / 1000));
  if (total < 60) return `${total}s`;
  const s = total % 60;
  const m = Math.floor(total / 60);
  if (total < 3600) return `${m}m ${String(s).padStart(2, "0")}s`;
  const h = Math.floor(total / 3600);
  return `${h}h ${String(m % 60).padStart(2, "0")}m`;
}

export function elapsedText(run, now) {
  if (!run) return null;
  const started = Date.parse(run.started_at);
  if (Number.isNaN(started)) return null;
  return formatElapsed(now - started);
}

export function runElapsedText(run, now) {
  if (!run) return null;
  const started = Date.parse(run.started_at);
  if (Number.isNaN(started)) return null;
  const rawEnd = run.ended_at;
  const hasEnd = rawEnd !== undefined && rawEnd !== null && rawEnd !== "";
  if (hasEnd) {
    const ended = Date.parse(rawEnd);
    if (Number.isNaN(ended)) return null;
    return formatElapsed(Math.max(0, ended - started));
  }
  return formatElapsed(now - started);
}

export function runTitle(cardId, run) {
  if (!run) return short(cardId);
  const where = [run.column, run.step].filter(Boolean).join(" / ");
  return [cardId, where, run.model].filter(Boolean).join(" · ");
}
