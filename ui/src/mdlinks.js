// Pure relative Markdown link resolution and heading slugs for file-tab Markdown.
// No DOM: link targets resolve to workspace paths and heading fragments to slugs so
// markdown.js can encode them and main.js can scroll the rendered heading into view.
import { workspaceDir, workspacePath } from "./filelinks.js";

const SCHEME = /^[A-Za-z][A-Za-z0-9+.-]*:/;
const BAD_CHARS = /[\s\x00-\x1f\x7f\\]/;
const INVALID = { kind: "invalid" };
const KEEP = { kind: "keep" };

function slugOf(text) {
  return String(text ?? "")
    .toLowerCase()
    .replace(/[^a-z0-9\s_-]/g, "")
    .replace(/\s+/g, "-")
    .replace(/^-+|-+$/g, "");
}

// headingSlug is the GitHub-style heading id base: lowercased, punctuation stripped,
// whitespace runs collapsed to hyphens, falling back to "section" when nothing remains.
export function headingSlug(text) {
  return slugOf(text) || "section";
}

// uniqueHeadingId returns the slug the first time and appends -1, -2 ... for duplicates.
export function uniqueHeadingId(text, seen) {
  const slug = headingSlug(text);
  if (!seen.has(slug)) {
    seen.set(slug, 0);
    return slug;
  }
  const n = seen.get(slug) + 1;
  seen.set(slug, n);
  return `${slug}-${n}`;
}

// headingIdFromFragment turns a link fragment (with or without a leading #) into the slug
// a rendered heading carries, or null when it cannot form a non-empty slug.
export function headingIdFromFragment(fragment) {
  if (typeof fragment !== "string") return null;
  const raw = fragment.replace(/^#/, "");
  let decoded;
  try {
    decoded = decodeURIComponent(raw);
  } catch {
    return null;
  }
  if (!decoded) return null;
  return slugOf(decoded) || null;
}

// dirAncestors lists the cumulative directory chain for a valid directory path, shallowest
// first. The root and invalid paths have no ancestors.
export function dirAncestors(path) {
  const valid = workspaceDir(path);
  if (!valid) return [];
  const segments = valid.split("/");
  const out = [];
  for (let i = 1; i <= segments.length; i++) out.push(segments.slice(0, i).join("/"));
  return out;
}

function applySegments(baseDir, segments) {
  const stack = baseDir.slice();
  for (const segment of segments) {
    if (!segment) return null;
    if (segment === ".") continue;
    if (segment === "..") {
      if (stack.length === 0) return null;
      stack.pop();
      continue;
    }
    stack.push(segment);
  }
  return stack;
}

// resolveLinkTarget classifies a Markdown href relative to the containing file's path.
// Returns {kind:"keep"} for external/hash-only links, {kind:"invalid"} for anything that
// cannot safely resolve inside the workspace, {kind:"file", path, anchor} or
// {kind:"dir", path}.
export function resolveLinkTarget(href, basePath) {
  if (typeof href !== "string" || !href) return INVALID;
  if (href.startsWith("#")) return KEEP;
  if (SCHEME.test(href)) return KEEP;
  if (!workspacePath(basePath)) return INVALID;
  if (href.startsWith("/")) return INVALID;

  const hashIdx = href.indexOf("#");
  const pathPart = hashIdx === -1 ? href : href.slice(0, hashIdx);
  const fragment = hashIdx === -1 ? null : href.slice(hashIdx + 1);
  if (!pathPart || pathPart.includes("?")) return INVALID;

  let decoded;
  try {
    decoded = decodeURIComponent(pathPart);
  } catch {
    return INVALID;
  }
  if (!decoded || decoded.startsWith("/") || decoded.includes("?") || BAD_CHARS.test(decoded)) {
    return INVALID;
  }

  const isDir = decoded.endsWith("/");
  const body = isDir ? decoded.slice(0, -1) : decoded;
  if (!body) return INVALID;

  const baseDir = basePath.split("/").slice(0, -1);
  const stack = applySegments(baseDir, body.split("/"));
  if (!stack) return INVALID;
  const joined = stack.join("/");

  if (isDir) {
    if (fragment !== null) return INVALID;
    const dir = workspaceDir(joined);
    if (dir === null) return INVALID;
    return { kind: "dir", path: dir };
  }

  const file = workspacePath(joined);
  if (!file) return INVALID;
  let anchor = null;
  if (fragment !== null) {
    anchor = headingIdFromFragment(fragment);
    if (anchor === null) return INVALID;
  }
  return { kind: "file", path: file, anchor };
}
