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

export function isStale(err) {
  return err instanceof Error && err.message.startsWith("stale_revision:");
}

export function wsURL(path, loc = location) {
  return `${loc.protocol === "https:" ? "wss" : "ws"}://${loc.host}${path}`;
}
