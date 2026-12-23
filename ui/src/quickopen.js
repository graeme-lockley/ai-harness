import { esc } from "./html.js";
import { icon } from "./icons.js";

// rank scores a candidate path against a search query using the textRank convention:
// 0: prefix match on filename
// 1: prefix match on path
// 2: substring match on filename
// 3: substring match on path
// -1: no match
export function rank(path = "", query = "") {
  const p = (path || "").toLowerCase();
  const q = (query || "").trim().toLowerCase();
  if (!q) return 0;
  if (!p) return -1;

  const base = p.split("/").pop() || "";

  if (base.startsWith(q)) return 0;
  if (p.startsWith(q)) return 1;
  if (base.includes(q)) return 2;
  if (p.includes(q)) return 3;
  return -1;
}

// matchAndSort filters and sorts paths by rank, breaking ties alphabetically.
export function matchAndSort(paths = [], query = "") {
  if (!Array.isArray(paths)) return [];
  const scored = [];
  for (const p of paths) {
    if (!p) continue;
    const r = rank(p, query);
    if (r >= 0) {
      scored.push({ path: p, rank: r });
    }
  }
  scored.sort((a, b) => {
    if (a.rank !== b.rank) return a.rank - b.rank;
    return a.path.localeCompare(b.path);
  });
  return scored.map((s) => s.path);
}

// walk performs a bounded BFS traversal through the server tree API, capped at maxFiles.
// treeFn: async (path) => Array<SessionTreeEntry>
export async function walk(treeFn, cap = 200) {
  if (typeof treeFn !== "function" || cap <= 0) return [];
  const files = [];
  const queue = [""];
  const visited = new Set();

  while (queue.length > 0 && files.length < cap) {
    const dir = queue.shift();
    if (visited.has(dir)) continue;
    visited.add(dir);

    let entries;
    try {
      entries = await treeFn(dir);
    } catch {
      continue;
    }
    if (!Array.isArray(entries)) continue;

    for (const e of entries) {
      if (!e || e.name === ".git" || e.path?.startsWith(".git/")) continue;
      if (e.kind === "dir") {
        queue.push(e.path);
      } else {
        files.push(e.path);
        if (files.length >= cap) break;
      }
    }
  }

  return files;
}

// quickopenHTML renders the quick-open results list.
export function quickopenHTML(paths = [], activeIndex = 0) {
  if (!Array.isArray(paths) || paths.length === 0) {
    return `<div class="quickopen-empty">No matching files</div>`;
  }

  const rows = paths.map((p, idx) => {
    const active = idx === activeIndex ? " active" : "";
    const base = p.split("/").pop() || "";
    const dir = p.includes("/") ? p.slice(0, p.lastIndexOf("/")) : "";

    return `<div class="quickopen-row${active}" data-path="${esc(p)}" data-index="${idx}">` +
      `<span class="quickopen-icon">${icon("file", { size: 14 })}</span>` +
      `<span class="quickopen-name">${esc(base)}</span>` +
      (dir ? `<span class="quickopen-dir">${esc(dir)}</span>` : "") +
    `</div>`;
  });

  return `<div class="quickopen-list">${rows.join("")}</div>`;
}
