import { esc } from "./html.js";
import { renderMarkdown } from "./markdown.js";
import { rawFileURL } from "./session.js";

// RASTER_EXTS represents images that can be rendered inline safely via <img>.
const RASTER_EXTS = new Set(["png", "jpg", "jpeg", "gif", "webp", "bmp", "ico"]);

// PDF_EXTS represents documents rendered inline as a PDF frame.
const PDF_EXTS = new Set(["pdf"]);

// MARKDOWN_EXTS represents markdown documents.
const MARKDOWN_EXTS = new Set(["md", "markdown"]);

// extOf extracts lowercase file extension without dot.
export function extOf(path = "") {
  const base = (path || "").split("/").pop() || "";
  const dot = base.lastIndexOf(".");
  if (dot === -1 || dot === 0) return "";
  return base.slice(dot + 1).toLowerCase();
}

// isRasterImage checks if path has a raster image extension.
export function isRasterImage(path = "") {
  return RASTER_EXTS.has(extOf(path));
}

// isPDF checks if path has a PDF extension.
export function isPDF(path = "") {
  return PDF_EXTS.has(extOf(path));
}

// languageFor maps file extensions to CodeMirror / editor language identifiers.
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
      return "json";
    case "html":
    case "htm":
      return "html";
    case "css":
      return "css";
    case "py":
      return "python";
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
    case "md":
    case "markdown":
      return "markdown";
    default:
      return "plaintext";
  }
}

// modeFor determines the active display mode for a file:
// returns "formatted" | "image" | "pdf" | "binary" | "raw" | "diff" | "edit"
// file: { path, size, binary, truncated, content, version }
// opts: { userMode, dirty }
export function modeFor(file = {}, { userMode = null, dirty = false } = {}) {
  const path = file.path || "";
  const isBinary = Boolean(file.binary);
  const isTruncated = Boolean(file.truncated);

  if (isBinary) {
    if (isRasterImage(path)) return "image";
    if (isPDF(path)) return "pdf";
    return "binary";
  }

  if (userMode === "diff" && dirty) {
    return "diff";
  }

  if (userMode === "edit") {
    // Truncated files are read-only and cannot be edited
    if (isTruncated) return "raw";
    return "edit";
  }

  if (userMode === "raw") {
    return "raw";
  }

  if (userMode === "formatted") {
    return "formatted";
  }

  // Default mode selection:
  const ext = extOf(path);
  if (MARKDOWN_EXTS.has(ext)) {
    return "formatted";
  }

  // Code or plain text defaults to formatted view (syntax-highlighted or formatted)
  return "formatted";
}

// defaultTabState creates the state machine for a single file tab.
export function defaultTabState(path = "") {
  return {
    path,
    file: null,          // SessionFile { path, size, version, binary, truncated, content }
    userMode: null,      // "formatted" | "raw" | "diff" | "edit" | null (auto)
    dirty: false,
    editText: null,      // string buffer when modified
    baseVersion: "",     // version when opened / last saved
    stale: false,        // disk changed while user has uncommitted edits
    diffText: "",        // unified diff when in diff mode or comparing stale
    loading: false,
    error: null,
  };
}

// tabReduce implements the pure state machine for file tabs over actions:
// - "open": file loaded from server
// - "edited": user edited text in editor
// - "saved": save successful, new version received
// - "stale": server returned 409 stale_file
// - "status-changed": porcelain changed
// - "version-fetched": disk version compared
// - "reload": discard user edits, reload disk version
// - "compare": show diff of user edits vs disk
// - "set-mode": switch sub-mode (formatted, raw, diff, edit)
export function tabReduce(state = defaultTabState(), action = {}) {
  switch (action.type) {
    case "open": {
      const f = action.file || {};
      return {
        ...state,
        file: f,
        baseVersion: f.version || "",
        editText: f.content || "",
        dirty: false,
        stale: false,
        loading: false,
        error: null,
      };
    }

    case "edited": {
      const text = action.text ?? "";
      const original = (state.file && state.file.content) || "";
      const isDirty = text !== original;
      return {
        ...state,
        editText: text,
        dirty: isDirty,
      };
    }

    case "saved": {
      const newVersion = action.version || "";
      const newContent = state.editText ?? (state.file ? state.file.content : "");
      return {
        ...state,
        file: state.file ? { ...state.file, version: newVersion, content: newContent } : null,
        baseVersion: newVersion,
        dirty: false,
        stale: false,
        loading: false,
        error: null,
      };
    }

    case "stale": {
      return {
        ...state,
        stale: true,
        loading: false,
      };
    }

    case "status-changed": {
      // open tabs learn status changed - signals caller to fetch disk version
      return {
        ...state,
      };
    }

    case "version-fetched": {
      const diskFile = action.file;
      if (!diskFile) return state;

      if (!state.dirty) {
        // Clean tab: silently reload disk version
        return {
          ...state,
          file: diskFile,
          baseVersion: diskFile.version || "",
          editText: diskFile.content || "",
          stale: false,
          error: null,
        };
      }

      // Dirty tab: if disk version differs from our baseVersion, mark stale!
      if (diskFile.version && diskFile.version !== state.baseVersion) {
        return {
          ...state,
          stale: true,
        };
      }

      return state;
    }

    case "reload": {
      // Discard user edits, reload given disk file or reset editText to file.content
      const diskFile = action.file || state.file;
      const content = diskFile ? diskFile.content : "";
      return {
        ...state,
        file: diskFile,
        baseVersion: diskFile ? diskFile.version : "",
        editText: content,
        dirty: false,
        stale: false,
        diffText: "",
      };
    }

    case "compare": {
      return {
        ...state,
        userMode: "diff",
        diffText: action.diff || "",
      };
    }

    case "set-mode": {
      return {
        ...state,
        userMode: action.mode || null,
      };
    }

    default:
      return state;
  }
}

// fileTabHTML renders the body of a file tab based on its state and calculated mode.
export function fileTabHTML(state = defaultTabState(), project = "") {
  const f = state.file;
  if (!f) {
    return `<div class="filetab-empty">No file loaded</div>`;
  }

  const mode = modeFor(f, { userMode: state.userMode, dirty: state.dirty });
  const ext = extOf(f.path);
  const lang = languageFor(ext);

  // Sub-tab / mode switcher bar
  const modes = [];
  if (!f.binary) {
    modes.push({ id: "formatted", label: "Formatted" });
    modes.push({ id: "raw", label: "Raw" });
    if (!f.truncated) {
      modes.push({ id: "edit", label: "Edit" });
    }
    if (state.dirty || state.stale || mode === "diff") {
      modes.push({ id: "diff", label: "Diff" });
    }
  }

  const modeButtons = modes.map((m) => {
    const active = m.id === mode ? " active" : "";
    return `<button type="button" class="filetab-mode-btn${active}" data-mode="${m.id}">${m.label}</button>`;
  }).join("");

  const modeBar = modes.length > 1
    ? `<div class="filetab-modes">${modeButtons}</div>`
    : "";

  // Conflict / stale banner
  let conflictBanner = "";
  if (state.stale) {
    conflictBanner = `<div class="filetab-conflict-banner">` +
      `<span>This file changed on disk.</span>` +
      `<div class="filetab-conflict-actions">` +
        `<button type="button" class="btn btn-sm filetab-reload-btn">Reload</button>` +
        `<button type="button" class="btn btn-sm filetab-compare-btn">Compare</button>` +
      `</div>` +
    `</div>`;
  }

  // Truncation banner
  let truncatedBanner = "";
  if (f.truncated) {
    truncatedBanner = `<div class="filetab-truncated-notice">File is larger than 1 MiB and truncated. Read-only.</div>`;
  }

  let bodyHTML = "";
  switch (mode) {
    case "image": {
      const src = rawFileURL(project, f.path);
      bodyHTML = `<div class="filetab-image-view"><img src="${esc(src)}" alt="${esc(f.path)}" /></div>`;
      break;
    }

    case "pdf": {
      const src = rawFileURL(project, f.path);
      bodyHTML = `<div class="filetab-pdf-view">` +
        `<iframe class="filetab-pdf-frame" src="${esc(src)}" title="${esc(f.path)}"></iframe>` +
      `</div>`;
      break;
    }

    case "binary": {
      const src = rawFileURL(project, f.path);
      bodyHTML = `<div class="filetab-binary-view">` +
        `<p>Binary file (${f.size} bytes)</p>` +
        `<a href="${esc(src)}" download class="btn btn-sm">Download raw file</a>` +
      `</div>`;
      break;
    }

    case "diff": {
      const diffContent = state.diffText || "(no diff)";
      bodyHTML = `<div class="filetab-diff-view"><pre class="diff-content"><code>${esc(diffContent)}</code></pre></div>`;
      break;
    }

    case "edit": {
      const val = state.editText ?? f.content ?? "";
      bodyHTML = `<div class="filetab-editor-container" data-lang="${esc(lang)}">` +
        `<textarea class="filetab-fallback-editor" spellcheck="false">${esc(val)}</textarea>` +
      `</div>`;
      break;
    }

    case "raw": {
      bodyHTML = `<div class="filetab-raw-view"><pre><code>${esc(f.content || "")}</code></pre></div>`;
      break;
    }

    case "formatted":
    default: {
      if (MARKDOWN_EXTS.has(ext)) {
        bodyHTML = `<div class="filetab-markdown-view prose markdown-body" data-markdown="true">${renderMarkdown(f.content || "")}</div>`;
      } else {
        bodyHTML = `<div class="filetab-code-view" data-lang="${esc(lang)}"><pre><code>${esc(f.content || "")}</code></pre></div>`;
      }
      break;
    }
  }

  return `<div class="filetab-body" data-path="${esc(f.path)}">` +
    conflictBanner +
    truncatedBanner +
    modeBar +
    `<div class="filetab-content">${bodyHTML}</div>` +
  `</div>`;
}
