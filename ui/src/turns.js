// Pure, DOM-free turn model for the Chat tab. It takes the flat transcript entries plus the
// current render options and returns the whole conversation model; `main.js` never groups
// entries itself.
import { formatElapsed } from "./elapsed";
import { toolExit, toolVerb } from "./transcript";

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
