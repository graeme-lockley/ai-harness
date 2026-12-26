// Pure, DOM-free turn model for the Chat tab. It takes the flat transcript entries plus the
// current render options and returns the whole conversation model; `main.js` never groups
// entries itself.
import { formatElapsed } from "./elapsed";
import { depMatch, esc } from "./html";
import { entryHTML, isReplayMarker, keyArg, replyPartsHTML, toolExit, toolVerb } from "./transcript";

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
    if (!entry || isReplayMarker(entry)) continue;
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
    if (!entry || isReplayMarker(entry)) continue;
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
  const o = opts || {};
  const rowOpts = { ...o, showGutter: false };
  if (group?.kind === "tool") {
    const firstKey = o.entryKeys instanceof Map ? o.entryKeys.get(entries[0]) : undefined;
    const foldKey = firstKey ? `group:${firstKey}` : `group:${group.key}`;
    const open = (o.folds instanceof Map && o.folds.has(foldKey) ? o.folds.get(foldKey) === true : groupOpen(group))
      ? " open"
      : "";
    const rows = entries.map((entry) => entryHTML(entry, rowOpts)).join("");
    return `<details class="tool-group" data-fold-key="${esc(foldKey)}"${open}><summary class="tool-group-label">${esc(groupLabel(group))}</summary><div class="tool-group-rows">${rows}</div></details>`;
  }
  return entries.map((entry) => entryHTML(entry, rowOpts)).join("");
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

// turnHTML renders one completed Chat turn: the optional operator bubble around the shared
// answer-only reply builder, with Copy / Open card actions enabled for Chat.
export function turnHTML(turn, opts = {}) {
  if (!turn) return "";
  const {
    userHTML = defaultUserHTML,
    model = "",
    actions = true,
    ...entryOpts
  } = opts || {};
  const bubble = turn.user ? userHTML(turn.user) : "";
  return `<div class="entry turn">${bubble}${replyPartsHTML(turn, { model }, { ...entryOpts, actions })}</div>`;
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

// liveTurnHTML renders an unfinished Chat turn: the operator bubble around the shared reply
// builder with its live activity line and Chat-only Stop control.
export function liveTurnHTML(turn, opts = {}) {
  if (!turn) return "";
  const {
    userHTML = defaultUserHTML,
    model = "",
    now = Date.now(),
    actions = true,
    ...entryOpts
  } = opts || {};
  const bubble = turn.user ? userHTML(turn.user) : "";
  return `<div class="entry turn live">${bubble}${replyPartsHTML(turn, { model }, { ...entryOpts, now, live: true, actions })}</div>`;
}
