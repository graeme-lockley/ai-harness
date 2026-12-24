// Pure, DOM-free turn model for the Chat tab. It takes the flat transcript entries plus the
// current render options and returns the whole conversation model; `main.js` never groups
// entries itself.
import { formatElapsed } from "./elapsed";
import { depMatch, esc } from "./html";
import { formatStamp } from "./runs";
import { entryHTML, keyArg, toolExit, toolVerb } from "./transcript";

const SYSTEM_KINDS = new Set(["error", "retry", "stderr", "note"]);
const NOUNS = {
  Read: "file",
  Ran: "command",
  Searched: "pattern",
};

// stepsOf groups consecutive same-verb tool rows, keeps each thought as one step, and keeps
// each system entry as its own step. The stable key lets the DOM adapter preserve <details>.
export function stepsOf(entries) {
  const groups = [];
  if (!Array.isArray(entries)) return groups;
  for (const entry of entries) {
    if (!entry || entry.truncated) continue;
    if (entry.kind === "thinking") {
      groups.push({ key: `thinking-${groups.length}`, kind: "thinking", verb: "", entries: [entry] });
      continue;
    }
    if (entry.kind === "tool") {
      const verb = toolVerb(entry.name);
      const last = groups[groups.length - 1];
      if (last && last.kind === "tool" && last.verb === verb) {
        last.entries.push(entry);
      } else {
        groups.push({ key: `tool-${groups.length}-${verb}`, kind: "tool", verb, entries: [entry] });
      }
      continue;
    }
    if (SYSTEM_KINDS.has(entry.kind)) {
      groups.push({ key: `${entry.kind}-${groups.length}`, kind: entry.kind, verb: "", entries: [entry] });
    }
  }
  return groups;
}

function countGroups(groups) {
  const counts = { steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 };
  let hasToolError = false;
  for (const group of groups) {
    counts.steps += group.entries.length;
    if (group.kind !== "tool") continue;
    for (const entry of group.entries) {
      const verb = toolVerb(entry.name);
      if (verb === "Read") counts.filesRead += 1;
      if (verb === "Ran") counts.commandsRun += 1;
      const exit = toolExit(entry);
      if (exit !== null) {
        counts.exitsNonZero += 1;
      } else if (entry.error === true) {
        hasToolError = true;
      }
    }
  }
  return { counts, hasToolError };
}

export function answerText(turn) {
  const entries = Array.isArray(turn) ? turn : turn?.entries;
  if (!Array.isArray(entries)) return "";
  return entries
    .filter((entry) => entry && entry.kind === "text")
    .map((entry) => String(entry.text ?? ""))
    .join("\n\n");
}

export function turnsOf(entries, { showThinking = true } = {}) {
  const turns = [];
  if (!Array.isArray(entries)) return turns;

  let open = null;
  const finalize = (turn, settled, superseded) => {
    const replies = turn.entries;
    const last = replies[replies.length - 1];
    if (settled) {
      turn.settled = settled;
      turn.aborted = settled.aborted === true;
      turn.endAt = settled.at ?? last?.at ?? null;
    } else {
      turn.settled = null;
      turn.aborted = false;
      turn.endAt = superseded ? last?.at ?? turn.user?.at ?? null : null;
    }
    turn.replyStartAt = replies[0]?.at ?? null;
    turn.startAt = turn.user?.at ?? replies[0]?.at ?? "";
    turn.groups = stepsOf(replies);
    const { counts, hasToolError } = countGroups(turn.groups);
    turn.counts = counts;
    turn.hasToolError = hasToolError;
    turn.answerText = answerText(replies);
    turns.push(turn);
  };

  for (const entry of entries) {
    if (!entry || entry.truncated) continue;
    if (entry.kind === "thinking" && !showThinking) continue;
    if (entry.kind === "user") {
      if (open) finalize(open, null, true);
      open = {
        index: turns.length,
        user: entry,
        entries: [],
        settled: null,
        groups: [],
        counts: { steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 },
        startAt: entry.at ?? "",
        replyStartAt: null,
        endAt: null,
        aborted: false,
        hasToolError: false,
        answerText: "",
      };
      continue;
    }
    if (entry.kind === "settled") {
      if (!open) continue;
      finalize(open, entry, false);
      open = null;
      continue;
    }
    if (!open) {
      open = {
        index: turns.length,
        user: null,
        entries: [],
        settled: null,
        groups: [],
        counts: { steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 },
        startAt: entry.at ?? "",
        replyStartAt: null,
        endAt: null,
        aborted: false,
        hasToolError: false,
        answerText: "",
      };
    }
    open.entries.push(entry);
  }
  if (open) finalize(open, null, false);
  return turns;
}

export function summaryText(counts = {}) {
  const steps = Number(counts?.steps) || 0;
  if (steps <= 0) return "";
  const bits = [`Worked through ${steps} ${steps === 1 ? "step" : "steps"}`];
  const files = Number(counts.filesRead) || 0;
  if (files > 0) bits.push(`read ${files} ${files === 1 ? "file" : "files"}`);
  const commands = Number(counts.commandsRun) || 0;
  if (commands > 0) bits.push(`ran ${commands} ${commands === 1 ? "command" : "commands"}`);
  const exits = Number(counts.exitsNonZero) || 0;
  if (exits > 0) bits.push(`${exits} exited non-zero`);
  return bits.join(" · ");
}

export function groupLabel(group) {
  const entries = Array.isArray(group?.entries) ? group.entries : [];
  const n = entries.length;
  const verb = group?.verb || "tool";
  const noun = NOUNS[verb];
  if (noun) return `${verb} ${n} ${noun}${n === 1 ? "" : "s"}`;
  return `${verb} ${n} ${n === 1 ? "call" : "calls"}`;
}

export function clockTime(at) {
  const ms = at instanceof Date ? at.getTime() : typeof at === "number" ? at : Date.parse(String(at ?? ""));
  if (Number.isNaN(ms)) return "";
  const d = new Date(ms);
  return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
}

export function turnDuration(turn) {
  const start = Date.parse(turn?.replyStartAt);
  const endAt = turn?.settled?.at || turn?.endAt;
  const end = Date.parse(endAt);
  if (Number.isNaN(start) || Number.isNaN(end)) return "";
  return formatElapsed(end - start);
}

export function liveElapsed(turn, now) {
  const start = Date.parse(turn?.startAt);
  const nowMs = now instanceof Date ? now.getTime() : typeof now === "string" ? Date.parse(now) : Number(now);
  if (Number.isNaN(start) || !Number.isFinite(nowMs)) return "";
  return formatElapsed(nowMs - start);
}

function defaultUserHTML(entry) {
  const lines = String(entry?.text ?? "").split("\n").map(esc).join("<br>");
  return `<div class="entry chat-user"><div class="chat-bubble prose">${lines}</div></div>`;
}

function groupOpen(group) {
  if (group?.kind !== "tool") return false;
  return (group.entries || []).some((entry) => entry?.error === true && toolExit(entry) === null);
}

// groupHTML renders one step group: a thought row, a system row, or an expandable group of
// consecutive same-verb calls (opened when one of those calls is a real error, not an exit).
export function groupHTML(group, opts = {}) {
  const entries = Array.isArray(group?.entries) ? group.entries : [];
  const rowOpts = { ...opts, showGutter: false };
  if (group?.kind === "tool") {
    const open = groupOpen(group) ? " open" : "";
    const rows = entries.map((entry) => entryHTML(entry, rowOpts)).join("");
    return `<details class="tool-group"${open}><summary class="tool-group-label">${esc(groupLabel(group))}</summary><div class="tool-group-rows">${rows}</div></details>`;
  }
  return entries.map((entry) => entryHTML(entry, rowOpts)).join("");
}

function headerHTML(turn, model) {
  const bits = [`<span class="turn-mark">π</span>`];
  if (model) bits.push(`<span class="turn-model">${esc(model)}</span>`);
  const clock = clockTime(turn?.startAt);
  if (clock) {
    const exact = formatStamp(new Date(Date.parse(turn.startAt)));
    bits.push(`<span class="turn-time" title="${esc(exact)}">${esc(clock)}</span>`);
  }
  const duration = turnDuration(turn);
  if (duration) bits.push(`<span class="turn-duration">${esc(duration)}</span>`);
  if (turn?.aborted) bits.push(`<span class="turn-aborted">aborted</span>`);
  return `<div class="turn-head">${bits.join(` <span class="turn-sep">·</span> `)}</div>`;
}

// answerCardId finds the first card id or unique prefix named in an answer that resolves in the
// board index, so the answer can offer Open card without guessing.
export function answerCardId(md, index = new Map()) {
  const text = String(md ?? "");
  const re = /\b([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12})?|[0-9a-fA-F]{8,32})\b/g;
  for (const match of text.matchAll(re)) {
    const [resolved] = depMatch(match[1], index);
    if (resolved) return resolved;
  }
  return "";
}

// answerActionsHTML renders an answer's Copy action and, when the answer names a known card,
// its Open card link.
export function answerActionsHTML(text, cardIndex = new Map()) {
  const raw = String(text ?? "");
  if (!raw) return "";
  const cardId = answerCardId(raw, cardIndex);
  const open = cardId
    ? ` <a class="answer-open-card" href="#card/${esc(cardId)}" data-id="${esc(cardId)}">Open card</a>`
    : "";
  return `<div class="answer-actions"><button class="answer-copy" type="button" data-copy-answer="${esc(raw)}">Copy</button>${open}</div>`;
}

// turnHTML renders one completed turn: optional operator bubble, a quiet Pi header, folded work
// with its summary, and the answer below. All transcript rows drop the time gutter.
export function turnHTML(turn, opts = {}) {
  if (!turn) return "";
  const {
    userHTML = defaultUserHTML,
    model = "",
    ...entryOpts
  } = opts || {};
  const bubble = turn.user ? userHTML(turn.user) : "";
  const head = headerHTML(turn, model);
  const summary = summaryText(turn.counts);
  const groups = Array.isArray(turn.groups) ? turn.groups : [];
  const expanded = turn.hasToolError ? " open" : "";
  const work = summary
    ? `<details class="turn-work"${expanded}><summary class="turn-summary">${esc(summary)}</summary><div class="turn-steps">${groups.map((group) => groupHTML(group, entryOpts)).join("")}</div></details>`
    : "";
  const answers = Array.isArray(turn.entries)
    ? turn.entries
        .filter((entry) => entry?.kind === "text")
        .map((entry) => entryHTML(entry, { ...entryOpts, showGutter: false }))
        .join("")
    : "";
  const actions = answerActionsHTML(answerText(turn), entryOpts.cardIndex);
  const answer = answers ? `<div class="turn-answer">${answers}${actions}</div>` : "";
  return `<div class="entry turn">${bubble}<div class="turn-reply">${head}${work}${answer}</div></div>`;
}

// liveActivity names what the live turn is doing right now for its single activity line.
export function liveActivity(turn) {
  const entries = Array.isArray(turn?.entries) ? turn.entries : [];
  const last = entries[entries.length - 1];
  if (last?.kind === "tool" && !last.ended_at) {
    const arg = keyArg(last.args);
    return `Running ${arg || last.name || "tool"}`;
  }
  return "Thinking";
}

// liveTurnHTML renders an unfinished turn while Pi works: one current-activity line with
// elapsed time and Stop, all streamed steps folded inside it, and streaming answer text below.
export function liveTurnHTML(turn, opts = {}) {
  if (!turn) return "";
  const {
    userHTML = defaultUserHTML,
    model = "",
    now = Date.now(),
    ...entryOpts
  } = opts || {};
  const bubble = turn.user ? userHTML(turn.user) : "";
  const head = headerHTML(turn, model);
  const elapsed = liveElapsed(turn, now);
  const elapsedHTML = elapsed
    ? ` <span class="turn-sep">·</span> <span class="turn-live-elapsed">${esc(elapsed)}</span>`
    : "";
  const live = `<div class="turn-live-row"><details class="turn-live-steps"><summary class="turn-live-line"><span class="turn-live-dot" aria-hidden="true"></span><span class="turn-live-activity">${esc(liveActivity(turn))}</span>${elapsedHTML}</summary><div class="turn-steps">${(Array.isArray(turn.groups) ? turn.groups : []).map((group) => groupHTML(group, entryOpts)).join("")}</div></details><button class="ghost turn-stop" type="button" data-stop-session>Stop</button></div>`;
  const answers = Array.isArray(turn.entries)
    ? turn.entries
        .filter((entry) => entry?.kind === "text")
        .map((entry) => entryHTML(entry, { ...entryOpts, showGutter: false }))
        .join("")
    : "";
  const actions = answerActionsHTML(answerText(turn), entryOpts.cardIndex);
  const answer = answers ? `<div class="turn-answer streaming">${answers}${actions}</div>` : "";
  return `<div class="entry turn live">${bubble}<div class="turn-reply">${head}${live}${answer}</div></div>`;
}
