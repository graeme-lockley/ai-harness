// Pure workspace path policy and linkification for the column definition popover.
// No DOM: validation, href encoding, tokenising and Markdown injection live behind this seam.
import { esc } from "./html.js";

const SEGMENT = /^[A-Za-z0-9_.@+-]+$/;
const SCHEME = /^[A-Za-z][A-Za-z0-9+.-]*:/;
const BAD_CHARS = /[\s\x00-\x1f\x7f\\]/;
const BOARD_ID = /^[A-Za-z0-9][A-Za-z0-9_-]*$/;
const URL_ZONE = /https?:\/\/\S+/g;
const PROSE_ZONES = /(```[\s\S]*?```|~~~[\s\S]*?~~~|`+[^`]+`+|\[[^\]]*\]\([^)]*\)|https?:\/\/[^\s<)]+)/g;
const CANDIDATE = /[\w.@+/:-]+/g;
const TRAILING = /[.,;:]$/;

// workspacePath is the single path rule: a workspace-relative file path with no traversal,
// scheme, whitespace or directory shape. Returns the input unchanged or null.
export function workspacePath(raw) {
  if (typeof raw !== "string" || !raw) return null;
  if (raw !== raw.trim()) return null;
  if (BAD_CHARS.test(raw)) return null;
  if (raw.startsWith("/") || raw.startsWith("~")) return null;
  if (SCHEME.test(raw)) return null;
  const segments = raw.split("/");
  for (const segment of segments) {
    if (!segment || segment === "." || segment === "..") return null;
    if (!SEGMENT.test(segment)) return null;
  }
  const last = segments[segments.length - 1];
  if (last.indexOf(".") <= 0) return null;
  return raw;
}

// workspaceDir validates a workspace-relative directory path (including the root "").
export function workspaceDir(raw) {
  if (typeof raw !== "string") return null;
  if (raw === "") return "";
  if (raw !== raw.trim()) return null;
  if (BAD_CHARS.test(raw)) return null;
  if (raw.startsWith("/") || raw.startsWith("~")) return null;
  if (SCHEME.test(raw)) return null;
  if (raw.endsWith("/")) return null;
  const segments = raw.split("/");
  for (const segment of segments) {
    if (!segment || segment === "." || segment === "..") return null;
    if (!SEGMENT.test(segment)) return null;
  }
  return raw;
}

export function fileHref(path) {
  const valid = workspacePath(path);
  if (!valid) return null;
  return `#file/${valid.split("/").map(encodeURIComponent).join("/")}`;
}

export function dirHref(path) {
  const valid = workspaceDir(path);
  if (valid === null) return null;
  if (valid === "") return "#dir/";
  return `#dir/${valid.split("/").map(encodeURIComponent).join("/")}`;
}

export function dirPathFromHref(href) {
  if (typeof href !== "string" || !href.startsWith("#dir/")) return null;
  const rest = href.slice("#dir/".length);
  if (rest === "") return workspaceDir("");
  const decoded = [];
  for (const part of rest.split("/")) {
    try {
      decoded.push(decodeURIComponent(part));
    } catch {
      return null;
    }
  }
  return workspaceDir(decoded.join("/"));
}

export function filePathFromHref(href) {
  if (typeof href !== "string" || !href.startsWith("#file/")) return null;
  const parts = href.slice("#file/".length).split("/");
  const decoded = [];
  for (const part of parts) {
    try {
      decoded.push(decodeURIComponent(part));
    } catch {
      return null;
    }
  }
  return workspacePath(decoded.join("/"));
}

export function pathLinkHTML(raw, label = raw) {
  const href = fileHref(raw);
  if (!href) return null;
  return `<a class="ci-file-link" href="${esc(href)}" title="${esc(raw)}">${esc(label)}</a>`;
}

function splitProtected(text, pattern) {
  const parts = [];
  let last = 0;
  let match;
  pattern.lastIndex = 0;
  while ((match = pattern.exec(text)) !== null) {
    if (match.index > last) parts.push({ text: text.slice(last, match.index), protected: false });
    parts.push({ text: match[0], protected: true });
    last = match.index + match[0].length;
  }
  if (last < text.length) parts.push({ text: text.slice(last), protected: false });
  return parts;
}

// linkifyCandidates is the shared token scan: candidate shape, trailing-punctuation trim and
// workspacePath validation sit here so run commands and Markdown prose share boundaries.
function linkifyCandidates(text, onPath, plain) {
  let out = "";
  let last = 0;
  CANDIDATE.lastIndex = 0;
  let match;
  while ((match = CANDIDATE.exec(text)) !== null) {
    out += plain(text.slice(last, match.index));
    let token = match[0];
    let tail = "";
    while (TRAILING.test(token)) {
      tail = token.slice(-1) + tail;
      token = token.slice(0, -1);
    }
    out += workspacePath(token) ? onPath(token) + plain(tail) : plain(token + tail);
    last = match.index + match[0].length;
  }
  out += plain(text.slice(last));
  return out;
}

function linkify(text, zones, onPath, plain) {
  return splitProtected(text, zones)
    .map((part) => (part.protected ? plain(part.text) : linkifyCandidates(part.text, onPath, plain)))
    .join("");
}

export function linkifyPaths(text) {
  const input = String(text ?? "");
  return linkify(input, URL_ZONE, (path) => pathLinkHTML(path), esc);
}

export function linkifyProsePaths(md) {
  const input = String(md ?? "");
  return linkify(input, PROSE_ZONES, (path) => `[${path}](${fileHref(path)})`, (s) => s);
}

export function boardFilePath(board) {
  if (typeof board !== "string" || !BOARD_ID.test(board)) return null;
  return `.ai-harness/boards/${board}.board.yaml`;
}
