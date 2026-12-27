import { api } from "./api.js";

// tree returns the SessionTree for a project, board and relative directory path.
export async function tree(project, board, path = "", opts) {
  const q = new URLSearchParams({ project, board, path });
  return api("GET", `/session/tree?${q.toString()}`, null, opts);
}

// file returns the SessionFile for a project, board and relative file path,
// or the raw URL when raw: true is requested.
export async function file(project, board, path, { raw = false, ...opts } = {}) {
  const q = new URLSearchParams({ project, board, path });
  if (raw) {
    q.set("raw", "1");
  }
  return api("GET", `/session/file?${q.toString()}`, null, opts);
}

// rawFileURL returns the URL string for raw file retrieval.
export function rawFileURL(project, board, path, origin = "") {
  const q = new URLSearchParams({ project, board, path, raw: "1" });
  return `${origin}/api/session/file?${q.toString()}`;
}

// status returns the SessionStatus for a project and board.
export async function status(project, board, opts) {
  const q = new URLSearchParams({ project, board });
  return api("GET", `/session/status?${q.toString()}`, null, opts);
}

// diff returns the SessionDiff for a project, board and optional relative path.
export async function diff(project, board, path = "", opts) {
  const q = new URLSearchParams({ project, board, path });
  return api("GET", `/session/diff?${q.toString()}`, null, opts);
}

// writeFile sends PUT /session/file { content, base_version }.
export async function writeFile(project, board, path, content, baseVersion = "", opts) {
  const q = new URLSearchParams({ project, board, path });
  return api("PUT", `/session/file?${q.toString()}`, {
    content,
    base_version: baseVersion,
  }, opts);
}

// streamEntry unwraps a WS /ws/session entry message's data, { entry, truncated? }, into the
// transcript entry and whether earlier entries were dropped before it.
export function streamEntry(data) {
  return { entry: data?.entry ?? null, truncated: Boolean(data?.truncated) };
}

// statusReduce handles WS /ws/session status messages into a compact state.
// Status messages have format { type: "status", ts, data: ProjectSessionStatus }
// where data contains { live, model, branch, files: [...], dirty, ... }.
// Non-status messages or unknown types are ignored, returning prev.
export function statusReduce(prev = null, msg = null) {
  if (!msg || msg.type !== "status" || !msg.data) {
    return prev;
  }
  const s = msg.data;
  const porcelain = Array.isArray(s.files)
    ? s.files.map((f) => ({
        path: f.path || "",
        codes: f.codes || "",
        renamed_from: f.renamed_from || "",
      }))
    : [];
  return {
    live: Boolean(s.live),
    model: s.model || "",
    branch: s.branch || "",
    porcelain,
  };
}

// recheckPaths filters openPaths to only those that appear in porcelain dirty entries.
export function recheckPaths(openPaths = [], porcelain = []) {
  if (!Array.isArray(openPaths) || !Array.isArray(porcelain) || porcelain.length === 0) {
    return [];
  }
  const dirtySet = new Set(
    porcelain.map((p) => (typeof p === "string" ? p : p?.path)).filter(Boolean)
  );
  return openPaths.filter((path) => dirtySet.has(path));
}
// View models for project session status and health models.
export function sessionViewModel(status) {
  if (!status || typeof status !== "object") {
    return {
      model: "",
      branch: "",
      dirty: 0,
      live: false,
      busy: false,
      context: null,
      startedAt: null,
      lastActivity: null,
    };
  }

  let context = null;
  if (status.context && typeof status.context === "object") {
    context = {
      tokens: Number(status.context.tokens) || 0,
      limit: Number(status.context.limit) || 0,
      percent: typeof status.context.percent === "number" ? status.context.percent : 0,
    };
  }

  return {
    model: typeof status.model === "string" ? status.model : "",
    branch: typeof status.branch === "string" ? status.branch : "",
    dirty: Number(status.dirty) || 0,
    live: Boolean(status.live),
    busy: Boolean(status.busy),
    context,
    startedAt: status.started_at ? String(status.started_at) : null,
    lastActivity: status.last_activity ? String(status.last_activity) : null,
  };
}

export function sessionModels(health) {
  if (!health || !Array.isArray(health.models)) {
    return [];
  }
  return [...health.models];
}

// sessionSeatState computes the session seat indicator state:
// "idle" | "working" | "replied"
// - not live -> idle
// - busy -> working
// - live && !busy && replied && !seen -> replied
// - else idle
export function sessionSeatState({ live = false, busy = false, replied = false, seen = false } = {}) {
  if (!live) return "idle";
  if (busy) return "working";
  if (replied && !seen) return "replied";
  return "idle";
}

// sessionBoardLabel names the active board as "<project> · <board>".
export function sessionBoardLabel(project, board) {
  return [project, board].filter(Boolean).join(" · ");
}

// sessionSeatLabel names the session seat state and the active board.
export function sessionSeatLabel(state = "idle", board = "") {
  const verb = state === "working" ? "working" : state === "replied" ? "replied" : "idle";
  const label = `Session ${verb}`;
  return board ? `${label} · ${board}` : label;
}

