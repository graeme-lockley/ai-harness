// Pure add-project preflight helpers. The dialog, fetch calls and board merge live in
// `main.js`; keeping normalisation, validation and copy here lets `bun test` exercise every
// branch without a DOM or network.

const BLANK_COPY = "Enter a GitHub repository, for example owner/repo.";
const INVALID_URL_COPY = "Use a GitHub repository like owner/repo or https://github.com/owner/repo.";
const MISSING_HARNESS_COPY = "This repository is not an ai-harness project yet: add .ai-harness/harness.yaml on main.";
const INVALID_HARNESS_COPY =
  "This repository's harness.yaml is invalid. Fix .ai-harness/harness.yaml on main and try again.";
const STORE_COPY = "The harness store is unavailable. Check the server and try again.";
const UNKNOWN_PROJECT_COPY = "The project is no longer registered. Reload the board and try again.";

const SEGMENT = /^[A-Za-z0-9._-]+$/;
const SCHEME = /^[A-Za-z][A-Za-z0-9+.-]*:\/\//;

export function normalizeProjectInput(raw) {
  const s = String(raw ?? "").trim();
  if (!s) return "";
  if (SCHEME.test(s)) return s;
  const hosted = /^(?:www\.)?github\.com\/(.+)$/i.exec(s);
  if (hosted) return `https://github.com/${hosted[1]}`;
  if (!s.startsWith("/") && /^[^/]+\/[^/]+\/?$/.test(s)) return `https://github.com/${s}`;
  return s;
}

export function projectInputError(raw) {
  const normalized = normalizeProjectInput(raw);
  if (!normalized) return BLANK_COPY;
  if (/\s/.test(normalized)) return INVALID_URL_COPY;
  const m = /^https:\/\/([^/]+)\/(.*)$/i.exec(normalized);
  if (!m || m[1].toLowerCase() !== "github.com") return INVALID_URL_COPY;
  let path = m[2];
  if (path.endsWith("/")) path = path.slice(0, -1);
  const parts = path.split("/");
  if (parts.length !== 2) return INVALID_URL_COPY;
  const owner = parts[0];
  const repo = parts[1].endsWith(".git") ? parts[1].slice(0, -4) : parts[1];
  if (!SEGMENT.test(owner) || !SEGMENT.test(repo) || repo === "." || repo === "..") return INVALID_URL_COPY;
  return "";
}

export function inspectSummary(inspect) {
  if (!inspect) return "";
  if (!inspect.main) return "This repository has no main branch. Push main and try again.";
  if (inspect.harness === "missing") return MISSING_HARNESS_COPY;
  if (inspect.harness === "invalid") {
    const errors = Array.isArray(inspect.errors) ? inspect.errors : [];
    return `This repository's harness.yaml is invalid: ${errors.length ? errors.join("; ") : "check .ai-harness/harness.yaml on main."}`;
  }
  return "";
}

function parseFailure(codeOrMessage) {
  if (codeOrMessage && typeof codeOrMessage === "object") {
    if (typeof codeOrMessage.code === "string") {
      return { code: codeOrMessage.code, detail: String(codeOrMessage.message ?? "") };
    }
    return parseFailure(typeof codeOrMessage.message === "string" ? codeOrMessage.message : "");
  }
  const text = typeof codeOrMessage === "string" ? codeOrMessage : "";
  const idx = text.indexOf(": ");
  if (idx < 0) return { code: text.trim(), detail: "" };
  return { code: text.slice(0, idx).trim(), detail: text.slice(idx + 2) };
}

function errorText(codeOrMessage, fallback) {
  const { code, detail } = parseFailure(codeOrMessage);
  switch (code) {
    case "invalid_url":
      return INVALID_URL_COPY;
    case "invalid_request":
      return BLANK_COPY;
    case "store_unavailable":
      return STORE_COPY;
    case "not_a_harness_project":
      return MISSING_HARNESS_COPY;
    case "invalid_harness_config":
      return INVALID_HARNESS_COPY;
    case "unknown_project":
      return UNKNOWN_PROJECT_COPY;
    case "git_failed":
      return `Could not reach the repository: ${detail.replace(/^git failed:\s*/, "")}`;
    default:
      return fallback;
  }
}

export function inspectErrorText(codeOrMessage) {
  return errorText(codeOrMessage, "Could not inspect the repository. Check the server log and try again.");
}

export function projectErrorText(codeOrMessage) {
  return errorText(codeOrMessage, "Could not add the project. Check the server log and try again.");
}

export function registeredChoice(project, boards) {
  const name = project?.name;
  if (!name || !Array.isArray(boards) || !boards.length) return null;
  return { project: name, board: boards[0] };
}

export function emptyBoardsHTML() {
  return `<p class="empty">Nothing is served. Add a project from the command palette (⌘K).</p>`;
}
