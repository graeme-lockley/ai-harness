// Pure, DOM-free vocabulary for rendering an agent run's structured transcript. `main.js`
// injects these strings one entry at a time so a live run appends without a full re-render.
import { formatElapsed } from "./elapsed";
import { esc } from "./html";
import { icon } from "./icons";
import { renderMarkdown } from "./markdown";
import { formatStamp } from "./runs";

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
  const {
    showThinking = true,
    showToolResults = true,
    runStartedAt = "",
    showGutter = true,
    textTransform = (t) => t,
    toolLinks = () => "",
  } = opts || {};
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
    const clamped = thoughtLong(text);
    const toggle = clamped
      ? `<button class="thought-toggle" type="button" data-thought-toggle aria-expanded="false">Show more</button>`
      : "";
    return `<div class="entry thinking">${gutter}<div class="thought"><div class="thought-body prose${clamped ? " clamped" : ""}">${renderMarkdown(text)}</div>${toggle}</div></div>`;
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
      main = `<details class="tool-result"${failed ? " open" : ""}><summary class="tool-row">${row}</summary>${notice}<pre class="tool-output">${esc(text)}</pre><button class="tool-copy" type="button" data-copy-output>Copy</button></details>`;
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
  return entries.map((entry) => entryHTML(entry, opts)).join("");
}
