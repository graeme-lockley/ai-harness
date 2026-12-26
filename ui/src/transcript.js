// Pure, DOM-free vocabulary for rendering an agent run's structured transcript. `main.js`
// injects these strings one entry at a time so a live run appends without a full re-render.
import { formatElapsed } from "./elapsed";
import { esc } from "./html";
import { icon } from "./icons";
import { renderMarkdown } from "./markdown";
import { formatStamp, runMark } from "./runs";
import {
  answerActionsHTML,
  answerText,
  clockTime,
  groupHTML,
  liveActivity,
  liveElapsed,
  summaryText,
  turnDuration,
  turnsOf,
} from "./turns";

const TOOL_ICONS = {
  bash: "terminal",
  shell: "terminal",
  command: "terminal",
  terminal: "terminal",
  read: "log-in",
  write: "send",
  edit: "send",
  write_file: "send",
  edit_file: "send",
  grep: "terminal",
  find: "terminal",
  ls: "terminal",
  list: "terminal",
  web_fetch: "link",
  webfetch: "link",
  fetch: "link",
  browser: "link",
  task: "check",
  todo: "check",
};

const TOOL_VERBS = {
  read: "Read",
  read_file: "Read",
  edit: "Edited",
  edit_file: "Edited",
  write: "Wrote",
  write_file: "Wrote",
  grep: "Searched",
  find: "Searched",
  search: "Searched",
  bash: "Ran",
  shell: "Ran",
  command: "Ran",
  terminal: "Ran",
};

// replayMarker is the synthetic entry shape for a wire replay that dropped earlier entries;
// it stays distinct from a tool entry's `truncated` flag for a capped result.
export function replayMarker() {
  return { replayGap: true };
}

// isReplayMarker is the single replay-notice check shared by Chat, the turn model and Summary.
export function isReplayMarker(entry) {
  return entry?.replayGap === true;
}

// toolVerb labels a tool row as the verb the agent performed, falling back to the raw name.
export function toolVerb(name) {
  const key = String(name ?? "").toLowerCase();
  return TOOL_VERBS[key] || String(name ?? "") || "tool";
}

const EXIT_SUFFIX = /(?:^|\n\n)Command exited with code (\d+)\s*$/;

const SHELL_TOOLS = new Set(["bash", "shell", "command", "terminal"]);

// toolExit extracts Pi's trailing non-zero shell exit code from a failed tool result, or
// returns null when the tool is not a shell, the result is a real error, or the exit is zero.
export function toolExit(entry) {
  if (!entry || entry.error !== true) return null;
  if (!SHELL_TOOLS.has(String(entry.name ?? "").toLowerCase())) return null;
  const result = typeof entry.result === "string" ? entry.result : "";
  const m = EXIT_SUFFIX.exec(result);
  if (!m) return null;
  const code = Number(m[1]);
  return code === 0 ? null : code;
}

// toolIcon maps a Pi tool name to a bundled Lucide mark; unknown tools get the terminal glyph.
export function toolIcon(name) {
  const key = String(name ?? "").toLowerCase();
  return icon(TOOL_ICONS[key] || "terminal", { size: 14 });
}

const ARG_KEYS = ["command", "path", "file_path", "pattern", "url"];

const WORKSPACE_PREFIX = /\S*\/workspaces\/[^/\s]+\/[^/\s]+\/(?:ws\d+|session)\//g;

// relPath shortens absolute paths inside a harness workspace to paths relative to its clone.
export function relPath(text) {
  return String(text ?? "").replace(WORKSPACE_PREFIX, "");
}

// keyArg picks the one argument a compact tool row shows: a familiar path/command key first,
// then the first non-empty string value, else nothing.
export function keyArg(args) {
  if (!args || typeof args !== "object") return "";
  for (const key of ARG_KEYS) {
    if (typeof args[key] === "string" && args[key] !== "") return relPath(args[key]);
  }
  for (const value of Object.values(args)) {
    if (typeof value === "string" && value !== "") return relPath(value);
  }
  return "";
}

const EMPTY_COUNTS = { steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 };

function replyDuration(turn, meta) {
  if (meta.started_at && meta.ended_at) {
    const start = Date.parse(meta.started_at);
    const end = Date.parse(meta.ended_at);
    if (!Number.isNaN(start) && !Number.isNaN(end)) return formatElapsed(end - start);
  }
  return turnDuration(turn);
}

function replyHeaderHTML(turn, meta, model) {
  const bits = [`<span class="turn-mark">π</span>`];
  if (model) bits.push(`<span class="turn-model">${esc(model)}</span>`);
  const startedAt = meta.started_at || turn?.startAt;
  const clock = clockTime(startedAt);
  if (clock) {
    const exact = formatStamp(new Date(Date.parse(startedAt)));
    bits.push(`<span class="turn-time" title="${esc(exact)}">${esc(clock)}</span>`);
  }
  const duration = replyDuration(turn, meta);
  if (duration) bits.push(`<span class="turn-duration">${esc(duration)}</span>`);
  if (meta.ended_at && meta.outcome) {
    bits.push(`<span class="turn-outcome">${esc(meta.outcome)}</span>`);
    const mark = runMark(meta);
    if (mark) bits.push(mark);
  }
  if (turn?.aborted) bits.push(`<span class="turn-aborted">aborted</span>`);
  return `<div class="turn-head">${bits.join(` <span class="turn-sep">·</span> `)}</div>`;
}

function emptyReplyTurn(meta) {
  return {
    index: 0,
    user: null,
    entries: [],
    settled: null,
    groups: [],
    counts: { ...EMPTY_COUNTS },
    startAt: meta.started_at || "",
    replyStartAt: null,
    endAt: null,
    aborted: false,
    hasToolError: false,
    answerText: "",
  };
}

function replyTurnOf(entries, meta, showThinking) {
  const list = Array.isArray(entries)
    ? entries.filter((entry) => entry && !isReplayMarker(entry) && entry.kind !== "user")
    : [];
  const settled = [...list].reverse().find((entry) => entry.kind === "settled") || null;
  const replies = list.filter((entry) => entry.kind !== "settled");
  const firstReply = replies[0] || null;
  const turn = turnsOf(replies, { showThinking })[0] || emptyReplyTurn(meta);
  if (settled) {
    const last = turn.entries[turn.entries.length - 1];
    turn.settled = settled;
    turn.aborted = settled.aborted === true;
    turn.endAt = settled.at ?? last?.at ?? null;
  }
  if (meta.started_at) turn.startAt = meta.started_at;
  // Anchor the turn fold to the first raw reply so hiding thoughts does not rekey it.
  turn.foldAnchor = firstReply;
  return turn;
}

// replyPartsHTML is the single answer-only turn renderer shared by Chat and the Log Summary
// view: quiet header, folded or live work steps and answer text, with no operator bubble.
export function replyPartsHTML(turn, meta = {}, opts = {}) {
  const m = meta || {};
  const o = opts || {};
  const {
    userHTML,
    model: optModel = "",
    now = Date.now(),
    live = false,
    actions = false,
    openLiveWork = false,
    ...rest
  } = o;
  const showThinking = rest.showThinking ?? true;
  const showToolResults = rest.showToolResults ?? true;
  const turnEntries = Array.isArray(turn?.entries) ? turn.entries : [];
  const keys = rest.entryKeys instanceof Map ? rest.entryKeys : entryKeys([turn?.user, ...turnEntries].filter(Boolean));
  const rowOpts = { ...rest, entryKeys: keys, showThinking, showToolResults, showGutter: false };
  const model = m.model || optModel;
  const head = replyHeaderHTML(turn || {}, m, model);
  const summary = summaryText(turn?.counts);
  const groups = Array.isArray(turn?.groups) ? turn.groups : [];
  const first = turn?.user || turn?.foldAnchor || turnEntries[0] || null;
  const firstKey = first ? keys.get(first) : null;
  const turnKey = `turn:${firstKey || `turn-${turn?.index ?? 0}`}`;
  const defaultOpen = turn?.hasToolError === true || (live && openLiveWork === true);
  const expanded = foldOpen(rowOpts.folds, turnKey, defaultOpen) ? " open" : "";
  const steps = groups.map((group) => groupHTML(group, rowOpts)).join("");
  let body = "";
  if (live) {
    const elapsed = liveElapsed(turn, now);
    const elapsedHTML = elapsed
      ? ` <span class="turn-sep">·</span> <span class="turn-live-elapsed">${esc(elapsed)}</span>`
      : "";
    const stop = actions ? `<button class="ghost turn-stop" type="button" data-stop-session>Stop</button>` : "";
    body = `<div class="turn-live-row"><details class="turn-live-steps" data-turn-work data-fold-key="${esc(turnKey)}"${expanded}><summary class="turn-live-line"><span class="turn-live-dot" aria-hidden="true"></span><span class="turn-live-activity">${esc(liveActivity(turn))}</span>${elapsedHTML}</summary><div class="turn-steps">${steps}</div></details>${stop}</div>`;
  } else if (summary) {
    body = `<details class="turn-work" data-turn-work data-fold-key="${esc(turnKey)}"${expanded}><summary class="turn-summary">${esc(summary)}</summary><div class="turn-steps">${steps}</div></details>`;
  }
  const answers = Array.isArray(turn?.entries)
    ? turn.entries
        .filter((entry) => entry?.kind === "text")
        .map((entry) => entryHTML(entry, rowOpts))
        .join("")
    : "";
  const actionHTML = actions ? answerActionsHTML(answerText(turn), rowOpts.cardIndex) : "";
  const answer = answers ? `<div class="turn-answer${live ? " streaming" : ""}">${answers}${actionHTML}</div>` : "";
  return `<div class="turn-reply">${head}${body}${answer}</div>`;
}

// replyTurnHTML renders an agent run as one Chat-style answer turn without a user bubble.
// `meta` accepts a run-shaped object (model, started_at, ended_at, outcome); Log passes the
// selected run and opts.actions defaults to false so Chat-only Copy / Open card chrome stays out.
export function replyTurnHTML(entries, meta = {}, opts = {}) {
  const m = meta || {};
  const o = opts || {};
  const showThinking = o.showThinking ?? true;
  const turn = replyTurnOf(entries, m, showThinking);
  const live = o.live === true;
  const keys = o.entryKeys instanceof Map ? o.entryKeys : entryKeys(entries);
  const cls = `entry turn${live ? " live" : ""}`;
  return `<div class="${cls}">${replyPartsHTML(turn, m, { ...o, entryKeys: keys, live, actions: o.actions === true })}</div>`;
}

// logBodyClass is #d-log's class for a log format: a transcript timeline or terminal text.
export function logBodyClass(format) {
  if (format === "transcript") return "log-body transcript";
  if (format === "text") return "log-body terminal";
  return "log-body";
}

// durationText formats a finished tool call's span with formatElapsed; empty while running.
export function durationText(started_at, ended_at) {
  if (!ended_at) return "";
  const start = Date.parse(started_at);
  const end = Date.parse(ended_at);
  if (Number.isNaN(start) || Number.isNaN(end)) return "";
  return formatElapsed(end - start);
}

// gutterLabel is the offset from the run's start shown in the time gutter, or null when either
// timestamp cannot be parsed.
export function gutterLabel(at, startedAt) {
  const when = Date.parse(at);
  const start = Date.parse(startedAt);
  if (Number.isNaN(when) || Number.isNaN(start)) return null;
  return `+${formatElapsed(when - start)}`;
}

export const THOUGHT_LINES = 3;
export const THOUGHT_CHARS = 180;

// thoughtLong decides whether a thought needs a Show more toggle: more than three non-blank
// lines or more than 180 characters (about three lines in the panel).
export function thoughtLong(text) {
  const s = String(text ?? "");
  const lines = s.split("\n").filter((line) => line.trim() !== "").length;
  return lines > THOUGHT_LINES || s.length > THOUGHT_CHARS;
}

// entryKeys maps each object entry to a stable key from kind, at and duplicate order. Appending
// entries never rekeys earlier ones; a merged tool end keeps the start's kind, at and position.
export function entryKeys(entries) {
  const keys = new Map();
  if (!Array.isArray(entries)) return keys;
  const seen = new Map();
  for (const entry of entries) {
    if (!entry || typeof entry !== "object") continue;
    const base = `${entry.kind ?? ""}:${entry.at ?? ""}`;
    const n = seen.get(base) ?? 0;
    seen.set(base, n + 1);
    keys.set(entry, `${base}#${n}`);
  }
  return keys;
}

// foldOpen reads a per-entry fold override from a Map keyed by stable key; only a Map with the
// key overrides the caller's default, so absent or foreign state leaves the default in place.
function foldOpen(folds, key, fallback) {
  if (!(folds instanceof Map) || !folds.has(key)) return fallback;
  return folds.get(key) === true;
}

// nearBottom is the follow threshold: within one short control of the bottom counts as pinned.
export function nearBottom(scrollTop, scrollHeight, clientHeight) {
  return scrollHeight - scrollTop - clientHeight < 40;
}

// exitCodeText is the header's command/land exit code, or empty when the run has none.
export function exitCodeText(run) {
  if (!run || run.exit_code === null || run.exit_code === undefined || run.exit_code === "") return "";
  return `exit ${run.exit_code}`;
}

function gutterHTML(entry, runStartedAt) {
  const at = Date.parse(entry?.at);
  if (Number.isNaN(at)) return "";
  const label = gutterLabel(entry.at, runStartedAt) ?? formatStamp(new Date(at));
  return `<span class="gutter" title="${esc(formatStamp(new Date(at)))}">${esc(label)}</span>`;
}

function systemRow(kind, label, text, entry, runStartedAt, showGutter) {
  const body = text ? `<span class="sys-text">${esc(text)}</span>` : "";
  const gutter = showGutter ? gutterHTML(entry, runStartedAt) : "";
  return `<div class="entry system ${esc(kind)}">${gutter}<div class="entry-main"><span class="sys-label">${esc(label)}</span>${body}</div></div>`;
}

// entryHTML renders exactly one transcript entry. Filters hide thinking or tool results;
// `runStartedAt` anchors the time gutter and `opts` mirrors main.js's filter state.
export function entryHTML(entry, opts = {}) {
  if (!entry || !entry.kind) return "";
  const o = opts || {};
  const {
    showThinking = true,
    showToolResults = true,
    runStartedAt = "",
    showGutter = true,
    textTransform = (t) => t,
    toolLinks = () => "",
    folds = null,
  } = o;
  const keys = o.entryKeys instanceof Map ? o.entryKeys : entryKeys([entry]);
  const gutter = showGutter ? gutterHTML(entry, runStartedAt) : "";
  const kind = entry.kind;

  if (kind === "text") {
    const rawText = String(entry.text || "");
    const transformed = typeof textTransform === "function" ? textTransform(rawText) : rawText;
    return `<div class="entry text">${gutter}<div class="entry-main prose">${renderMarkdown(transformed)}</div></div>`;
  }

  if (kind === "thinking") {
    if (!showThinking) return "";
    const text = String(entry.text ?? "").trim();
    if (!text) return "";
    const collapsible = thoughtLong(text);
    const key = `thought:${keys.get(entry)}`;
    const expanded = foldOpen(folds, key, true);
    const collapsed = collapsible && !expanded;
    const toggle = collapsible
      ? `<button class="thought-toggle" type="button" data-thought-toggle data-fold-key="${esc(key)}" aria-expanded="${expanded ? "true" : "false"}">${expanded ? "Show less" : "Show more"}</button>`
      : "";
    return `<div class="entry thinking">${gutter}<div class="thought"><div class="thought-body prose${collapsed ? " clamped" : ""}">${renderMarkdown(text)}</div>${toggle}</div></div>`;
  }

  if (kind === "tool") {
    const running = !entry.ended_at;
    const exit = toolExit(entry);
    const failed = entry.error === true && exit === null;
    const name = String(entry.name ?? "");
    const arg = keyArg(entry.args);
    const duration = durationText(entry.started_at, entry.ended_at);
    const bits = [toolIcon(name), `<span class="tool-name">${esc(toolVerb(name))}</span>`];
    bits.push(`<span class="tool-arg" title="${esc(arg)}">${esc(arg)}</span>`);
    const extraLinks = typeof toolLinks === "function" ? toolLinks(entry) : "";
    if (extraLinks) bits.push(extraLinks);
    if (duration) bits.push(`<span class="tool-duration">${esc(duration)}</span>`);
    if (running) bits.push(`<span class="spinner" title="running" aria-label="running"></span>`);
    else if (exit !== null) bits.push(`<span class="tool-state exit" title="Command exited with code ${exit}">exit ${exit}</span>`);
    else bits.push(`<span class="tool-state ${failed ? "bad" : "ok"}">${icon(failed ? "x" : "check", { size: 12 })}</span>`);

    const row = bits.join("");
    let main = `<div class="tool-row">${row}</div>`;
    if (showToolResults && !running) {
      const text = String(entry.result ?? "");
      const notice = entry.truncated ? `<p class="truncation">Result truncated.</p>` : "";
      const foldKey = `tool:${entry.call_id || keys.get(entry)}`;
      const open = foldOpen(folds, foldKey, failed) ? " open" : "";
      main = `<details class="tool-result" data-fold-key="${esc(foldKey)}"${open}><summary class="tool-row">${row}</summary>${notice}<pre class="tool-output">${esc(text)}</pre><button class="tool-copy" type="button" data-copy-output>Copy</button></details>`;
    }
    const cls = ["entry", "tool", running ? "running" : exit !== null ? "exited" : failed ? "failed" : "ok"].join(" ");
    const callAttr = entry.call_id ? ` data-call-id="${esc(entry.call_id)}"` : "";
    return `<div class="${cls}"${callAttr}>${gutter}<div class="entry-main">${main}</div></div>`;
  }

  if (kind === "retry") {
    const progress = [entry.attempt, entry.max_attempts].filter((v) => v !== undefined && v !== null && v !== "").join("/");
    const text = [progress, entry.message].filter(Boolean).join(" · ");
    return systemRow(kind, kind, text, entry, runStartedAt, showGutter);
  }

  if (kind === "error") {
    const text = entry.message ?? entry.text ?? "";
    return systemRow(kind, kind, String(text), entry, runStartedAt, showGutter);
  }

  if (kind === "settled") {
    return systemRow(kind, kind, entry.aborted ? "aborted" : "", entry, runStartedAt, showGutter);
  }

  if (kind === "stderr" || kind === "note") {
    return systemRow(kind, kind, String(entry.text ?? ""), entry, runStartedAt, showGutter);
  }

  return "";
}

// transcriptHTML renders a static list of entries through the same single-entry builder.
export function transcriptHTML(entries, opts = {}) {
  if (!Array.isArray(entries) || !entries.length) return "";
  const o = opts || {};
  const entryOpts = o.entryKeys instanceof Map ? o : { ...o, entryKeys: entryKeys(entries) };
  return entries.map((entry) => entryHTML(entry, entryOpts)).join("");
}
