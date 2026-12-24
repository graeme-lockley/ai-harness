// languages.js is the single source of truth for file extension -> language id.
// It is pure and DOM-free so both the file tab markup and the lazy editor chunk can
// derive from one table without pulling CodeMirror into app.js.

// SUPPORTED_LANGUAGES lists the ids that have a CodeMirror parser. plaintext is
// deliberately absent because it renders unhighlighted.
export const SUPPORTED_LANGUAGES = Object.freeze([
  "javascript",
  "typescript",
  "json",
  "html",
  "css",
  "python",
  "markdown",
  "go",
  "rust",
  "shell",
  "yaml",
  "toml",
  "sql",
  "c",
]);

// languageFor maps a file extension to its canonical language id.
export function languageFor(ext = "") {
  const e = (ext || "").toLowerCase();
  switch (e) {
    case "js":
    case "mjs":
    case "cjs":
      return "javascript";
    case "ts":
    case "mts":
    case "cts":
      return "typescript";
    case "json":
    case "jsonl":
      return "json";
    case "html":
    case "htm":
      return "html";
    case "css":
      return "css";
    case "py":
      return "python";
    case "md":
    case "markdown":
      return "markdown";
    case "go":
      return "go";
    case "rs":
      return "rust";
    case "sh":
    case "bash":
    case "zsh":
      return "shell";
    case "yaml":
    case "yml":
      return "yaml";
    case "toml":
      return "toml";
    case "sql":
      return "sql";
    case "c":
    case "h":
      return "c";
    default:
      return "plaintext";
  }
}
