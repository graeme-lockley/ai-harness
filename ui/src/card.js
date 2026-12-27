// Pure card-face vocabulary for the board. No DOM and no markup: `ui/src/html.js` composes
// these descriptors into the five faces and the fact gems.

// defaultTemplate is the New card template for a board: idea cards on ideation, story cards elsewhere.
export function defaultTemplate(board) {
  return board === "ideation" ? "idea" : "story";
}

// subOf takes a card's place on the board (`build/doing`, `draft`, `closed`, `stranded`) and
// returns its sub-column, or `""` for a holding column with no sub-column.
export function subOf(where) {
  const s = String(where ?? "");
  const i = s.indexOf("/");
  return i < 0 ? "" : s.slice(i + 1);
}

// face picks the face a card shows. First match wins so a failed card stays failed in any
// sub-column and a live publish in `done` never reads as a hero.
export function face(c, sub, live) {
  if (c?.failed) return "failed";
  if (c?.awaiting) return "awaiting";
  if (sub === "doing" && live) return "hero";
  if (sub === "done" || sub === "published") return "evidence";
  return "compact";
}

// shortBranch is the last non-empty `/` segment of a ref: `feat/x` → `x`, `trailing/` → `trailing`.
export function shortBranch(v) {
  return String(v ?? "").split("/").filter(Boolean).pop() || "";
}

// hostPath parses an absolute http/https URL into its host (port included) and path. Any other
// scheme or an unparseable value is null, which keeps a `javascript:` fact out of an href.
export function hostPath(v) {
  let u;
  try {
    u = new URL(String(v ?? ""));
  } catch {
    return null;
  }
  if (u.protocol !== "http:" && u.protocol !== "https:") return null;
  return { host: u.host, path: u.pathname };
}

export function truncate(v, n = 32) {
  const s = String(v ?? "");
  return s.length > n ? `${s.slice(0, n)}…` : s;
}

// factEntries turns free-form facts into key-sorted render descriptors. A value that parses as
// an http/https URL is a url even when its key is `branch` or `sha`, then branch, then sha,
// then the quiet key/value fallback.
export function factEntries(facts) {
  if (!facts) return [];
  return Object.keys(facts)
    .sort()
    .map((key) => {
      const value = String(facts[key] ?? "");
      const url = hostPath(value);
      if (url) return { kind: "url", key, value, host: url.host, path: url.path };
      if (key === "branch") return { kind: "branch", key, value };
      if (key === "sha") return { kind: "sha", key, value };
      return { kind: "kv", key, value };
    });
}
