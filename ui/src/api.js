// The harness API client. The fetch and location dependencies default to the globals so
// tests can point them at a Bun.serve stub instead of a live harness.
export async function api(method, path, body, { fetch: doFetch = fetch, origin = "" } = {}) {
  const res = await doFetch(`${origin}/api${path}`, {
    method,
    headers: body ? { "content-type": "application/json" } : {},
    body: body ? JSON.stringify(body) : undefined,
  });
  const text = await res.text();
  let json = null;
  try {
    json = text ? JSON.parse(text) : null;
  } catch {
    /* plain text */
  }
  if (!res.ok) {
    const e = json?.error;
    throw new Error(e ? `${e.code}: ${e.message}` : `${res.status} ${text}`);
  }
  return json;
}

export async function saveCard(ref, content, revision, opts) {
  const body = { content };
  if (revision !== undefined && revision !== null) body.revision = revision;
  return api("PUT", `/cards/${ref}/content`, body, opts);
}

export async function report(project, board, range, opts) {
  const q = new URLSearchParams({
    project,
    board,
    from: new Date(range.from).toISOString(),
    to: new Date(range.to).toISOString(),
  });
  return api("GET", `/report?${q.toString()}`, undefined, opts);
}

// overview fetches the single estate-wide overview snapshot.
export async function overview(opts) {
  return api("GET", "/overview", undefined, opts);
}

export async function health(opts) {
  return api("GET", "/health", undefined, opts);
}

export async function restartSystem(opts) {
  return api("POST", "/system/restart", undefined, opts);
}

export async function reloadProject(project, opts) {
  return api("POST", `/projects/refresh?project=${encodeURIComponent(project)}`, undefined, opts);
}

export async function freezeBoards(body, opts) {
  return api("POST", "/boards/freeze", body, opts);
}

export async function resumeBoards(body, opts) {
  return api("POST", "/boards/resume", body, opts);
}

export async function inspectProject(url, opts) {
  return api("POST", "/projects/inspect", { url }, opts);
}

export async function addProject(url, opts) {
  return api("POST", "/projects", { url }, opts);
}

export async function startSetup(payload, opts) {
  return api("POST", "/projects/setup", payload, opts);
}

export async function setupSession(id, opts) {
  return api("GET", `/projects/setup/${encodeURIComponent(id)}`, undefined, opts);
}

export async function cancelSetup(id, opts) {
  return api("DELETE", `/projects/setup/${encodeURIComponent(id)}`, undefined, opts);
}

export async function applySetup(id, opts) {
  return api("POST", `/projects/setup/${encodeURIComponent(id)}/apply`, undefined, opts);
}

export async function finishSetup(id, opts) {
  return api("POST", `/projects/setup/${encodeURIComponent(id)}/finish`, undefined, opts);
}

const sessionQuery = (project, board) => new URLSearchParams({ project, board }).toString();

export async function sessionStatus(project, board, opts) {
  return api("GET", `/session?${sessionQuery(project, board)}`, undefined, opts);
}

export async function sessionSend(project, board, body, opts) {
  return api("POST", `/session/messages?${sessionQuery(project, board)}`, body, opts);
}

export async function sessionAbort(project, board, opts) {
  return api("POST", `/session/abort?${sessionQuery(project, board)}`, undefined, opts);
}

export async function sessionNew(project, board, opts) {
  return api("POST", `/session/new?${sessionQuery(project, board)}`, undefined, opts);
}

export async function sessionCompact(project, board, opts) {
  return api("POST", `/session/compact?${sessionQuery(project, board)}`, undefined, opts);
}

export async function sessionReset(project, board, branch, opts) {
  const body = branch !== undefined && branch !== null ? { branch } : undefined;
  return api("POST", `/session/reset?${sessionQuery(project, board)}`, body, opts);
}

export async function sessionModel(project, board, model, opts) {
  return api("PUT", `/session/model?${sessionQuery(project, board)}`, { model }, opts);
}

export function isStale(err) {
  return err instanceof Error && err.message.startsWith("stale_revision:");
}

export function wsURL(path, loc = location) {
  return `${loc.protocol === "https:" ? "wss" : "ws"}://${loc.host}${path}`;
}
