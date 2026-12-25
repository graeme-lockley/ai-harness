import { esc } from "./html.js";
import { icon } from "./icons.js";

// treeState initializes or defaults the directory expansion state map.
export function defaultTreeState() {
  return {
    expanded: {}, // path -> boolean
    children: {}, // path -> Array<SessionTreeEntry>
    loading: {},  // path -> boolean
  };
}

// gitMarkClass maps porcelain codes to a CSS class and label.
// Porcelain codes from GET /session/tree and GET /session/status:
// "??" -> untracked
// "M ", " M", "MM", etc. -> modified
// "A ", " A", "AM" -> added
// "D ", " D" -> deleted
// "R ", " R", "RM" -> renamed
export function gitMark(codes = "") {
  if (!codes) return null;
  const c = codes.trim();
  if (c === "??" || codes.startsWith("?")) {
    return { code: "??", label: "untracked", markClass: "git-untracked" };
  }
  if (codes.includes("A")) {
    return { code: "A", label: "added", markClass: "git-added" };
  }
  if (codes.includes("D")) {
    return { code: "D", label: "deleted", markClass: "git-deleted" };
  }
  if (codes.includes("R")) {
    return { code: "R", label: "renamed", markClass: "git-renamed" };
  }
  if (codes.includes("M")) {
    return { code: "M", label: "modified", markClass: "git-modified" };
  }
  return { code: c || "?", label: "changed", markClass: "git-modified" };
}

// treeNodes sorts and cleans a list of raw entries:
// - drops `.git` entries
// - sorts directories first, then alphabetical by name
// - attaches git mark and ignored indicators
export function treeNodes(entries = []) {
  if (!Array.isArray(entries)) return [];
  const clean = entries.filter((e) => e && e.name !== ".git" && !e.path?.startsWith(".git/"));

  return clean.sort((a, b) => {
    const aDir = a.kind === "dir";
    const bDir = b.kind === "dir";
    if (aDir && !bDir) return -1;
    if (!aDir && bDir) return 1;
    return a.name.localeCompare(b.name);
  });
}

// filtered filters a tree representation against a query string for loaded nodes.
// If query is empty, returns all nodes.
export function filtered(nodes = [], query = "") {
  if (!Array.isArray(nodes)) return [];
  const q = query.trim().toLowerCase();
  if (!q) return nodes;
  return nodes.filter((n) => n && (n.path || n.name || "").toLowerCase().includes(q));
}

// toggleExpand returns a new treeState with the given path toggled.
export function toggleExpand(state = defaultTreeState(), path) {
  const expanded = { ...state.expanded };
  expanded[path] = !expanded[path];
  return {
    ...state,
    expanded,
  };
}

// expandDir returns a new treeState with path expanded without toggling, loading or touching
// children, so opening a directory link never closes an already-expanded directory.
export function expandDir(state = defaultTreeState(), path) {
  return {
    ...state,
    expanded: {
      ...state.expanded,
      [path]: true,
    },
  };
}

// setChildren updates children and clears loading for path.
export function setChildren(state = defaultTreeState(), path, entries = []) {
  return {
    ...state,
    children: {
      ...state.children,
      [path]: treeNodes(entries),
    },
    loading: {
      ...state.loading,
      [path]: false,
    },
  };
}

// setLoading sets loading state for path.
export function setLoading(state = defaultTreeState(), path, isLoading = true) {
  return {
    ...state,
    loading: {
      ...state.loading,
      [path]: isLoading,
    },
  };
}

// treeHTML renders the tree view markup recursively or flat based on loaded children.
// options: { activePath, query }
export function treeHTML(state = defaultTreeState(), rootPath = "", depth = 0, query = "") {
  const children = state.children[rootPath] || [];
  const displayNodes = query ? filtered(children, query) : children;

  if (displayNodes.length === 0) {
    if (depth === 0) {
      return `<div class="tree-empty">${query ? "No matching files" : "No files"}</div>`;
    }
    return "";
  }

  const rows = displayNodes.map((entry) => {
    const isDir = entry.kind === "dir";
    const isExpanded = Boolean(state.expanded[entry.path]);
    const isLoading = Boolean(state.loading[entry.path]);
    const mark = gitMark(entry.git);

    const iconName = isDir
      ? isExpanded ? "chevron-down" : "chevron-right"
      : entry.kind === "symlink" ? "corner-up-right" : "file";

    const markHTML = mark
      ? `<span class="git-mark ${mark.markClass}" title="${mark.label}">${esc(mark.code)}</span>`
      : "";

    const classes = [
      "tree-node",
      isDir ? "tree-dir" : "tree-file",
      entry.ignored ? "tree-ignored ignored" : "",
      entry.kind === "symlink" ? "tree-symlink" : "",
    ].filter(Boolean).join(" ");

    const indent = depth * 16;
    let html = `<div class="${classes}" data-path="${esc(entry.path)}" data-kind="${esc(entry.kind)}" style="padding-left: ${indent}px">` +
      `<span class="tree-icon">${isLoading ? '<span class="spinner" aria-hidden="true"></span>' : icon(iconName, { size: 14 })}</span>` +
      `<span class="tree-name" title="${esc(entry.path)}">${esc(entry.name)}</span>` +
      markHTML +
      `</div>`;

    if (isDir && isExpanded && !query) {
      html += treeHTML(state, entry.path, depth + 1, query);
    }
    return html;
  });

  return rows.join("");
}

// changesState holds status entries and cached diffs.
export function defaultChangesState() {
  return {
    entries: [], // Array<SessionStatusEntry>
    diffs: {},   // path -> { content, truncated }
    loading: {}, // path -> boolean
  };
}

// changesHTML renders the Changes view: list of dirty files with their git status and inline diffs.
export function changesHTML(changes = defaultChangesState()) {
  const entries = changes.entries || [];
  if (entries.length === 0) {
    return `<div class="changes-empty">No uncommitted changes in session workspace</div>`;
  }

  const items = entries.map((entry) => {
    const mark = gitMark(entry.codes);
    const diffData = changes.diffs[entry.path];
    const isLoading = changes.loading[entry.path];

    const markHTML = mark !== null
      ? `<span class="git-mark ${mark.markClass}">${esc(mark.code)}</span>`
      : "";

    let diffHTML = "";
    if (isLoading) {
      diffHTML = `<div class="changes-diff-loading"><span class="spinner" aria-hidden="true"></span> Loading diff…</div>`;
    } else {
      let truncatedNotice = "";
      if (diffData && diffData.truncated) {
        truncatedNotice = `<div class="diff-truncated-notice">Diff truncated at 1 MiB</div>`;
      }
      const content = (diffData && diffData.content) || "(empty)";
      diffHTML = `<pre class="change-diff"><code>${esc(content)}</code></pre>${truncatedNotice}`;
    }

    return `<div class="change-item" data-path="${esc(entry.path)}">` +
      `<div class="change-header" data-path="${esc(entry.path)}">` +
        `<span class="changes-icon">${icon("file", { size: 14 })}</span>` +
        `<span class="change-path" data-path="${esc(entry.path)}">${esc(entry.path)}</span>` +
        (entry.renamed_from ? `<span class="changes-renamed">(renamed from ${esc(entry.renamed_from)})</span>` : "") +
        markHTML +
      `</div>` +
      diffHTML +
    `</div>`;
  });

  return `<div class="changes-list">${items.join("")}</div>`;
}

// filesShellHTML is the Files tab frame: the Tree / Changes toggle, quick open, the tree filter
// and an empty body. It is written once so the filter input keeps focus while the body repaints.
export function filesShellHTML() {
  return `<div class="files-toolbar">` +
      `<div class="files-view-toggle">` +
        `<button type="button" class="files-toggle-btn" data-view="tree">Tree</button>` +
        `<button type="button" class="files-toggle-btn" data-view="changes">Changes</button>` +
      `</div>` +
      `<button type="button" class="files-quickopen-btn ghost" title="Quick open (⌘P)">${icon("file", { size: 14 })}Open</button>` +
    `</div>` +
    `<div class="files-filter-bar"><input class="files-filter-input" type="search" placeholder="Filter files" autocomplete="off" /></div>` +
    `<div class="files-body"></div>`;
}

// filesBodyHTML is the Files tab body for the chosen view.
export function filesBodyHTML({ view = "tree", tree = defaultTreeState(), changes = defaultChangesState(), query = "" } = {}) {
  if (view === "changes") return `<div class="changes-view">${changesHTML(changes)}</div>`;
  return `<div class="files-tree">${treeHTML(tree, "", 0, query)}</div>`;
}
