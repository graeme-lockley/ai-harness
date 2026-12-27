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

export async function sessionStatus(project, opts) {
  return api("GET", `/session?project=${encodeURIComponent(project)}`, undefined, opts);
}

export async function sessionSend(project, body, opts) {
  return api("POST", `/session/messages?project=${encodeURIComponent(project)}`, body, opts);
}

export async function sessionAbort(project, opts) {
  return api("POST", `/session/abort?project=${encodeURIComponent(project)}`, undefined, opts);
}

export async function sessionNew(project, opts) {
  return api("POST", `/session/new?project=${encodeURIComponent(project)}`, undefined, opts);
}

export async function sessionCompact(project, opts) {
  return api("POST", `/session/compact?project=${encodeURIComponent(project)}`, undefined, opts);
}

export async function sessionReset(project, branch, opts) {
  const body = branch !== undefined && branch !== null ? { branch } : undefined;
  return api("POST", `/session/reset?project=${encodeURIComponent(project)}`, body, opts);
}

export async function sessionModel(project, model, opts) {
  return api("PUT", `/session/model?project=${encodeURIComponent(project)}`, { model }, opts);
}

export function isStale(err) {
  return err instanceof Error && err.message.startsWith("stale_revision:");
}

export function wsURL(path, loc = location) {
  return `${loc.protocol === "https:" ? "wss" : "ws"}://${loc.host}${path}`;
}
