// The guard decides whether a browser-originated request to the UI may be served: the UI
// listens on loopback and forwards to the harness without the browser's Origin, so it has to
// make the Host and Origin check itself. Returns null when allowed, else bad_host or bad_origin.

export type Guard = (req: Request) => string | null;

const hostKey = (host: string, port: number | string) => `${host.toLowerCase()}:${port}`;

function hostKeyOf(raw: string): string | null {
  if (raw === "") return null;
  if (raw.startsWith("[")) {
    const end = raw.indexOf("]");
    if (end < 0) return null;
    const host = raw.slice(0, end + 1);
    const rest = raw.slice(end + 1);
    if (rest === "") return hostKey(host, 80);
    if (!rest.startsWith(":")) return null;
    const port = rest.slice(1);
    return /^\d+$/.test(port) ? hostKey(host, port) : null;
  }
  const i = raw.indexOf(":");
  if (i < 0) return hostKey(raw, 80);
  const host = raw.slice(0, i);
  const port = raw.slice(i + 1);
  if (host === "" || !/^\d+$/.test(port)) return null;
  return hostKey(host, port);
}

function defaultPort(scheme: string): string | null {
  if (scheme === "http" || scheme === "ws") return "80";
  if (scheme === "https" || scheme === "wss") return "443";
  return null;
}

function originKey(raw: string): string | null {
  let u: URL;
  try {
    u = new URL(raw);
  } catch {
    return null;
  }
  if (u.hostname === "") return null;
  const scheme = u.protocol.slice(0, -1).toLowerCase();
  const port = u.port || defaultPort(scheme);
  if (!port) return null;
  return `${scheme}://${u.hostname.toLowerCase()}:${port}`;
}

export function makeGuard(port: number, extra: string[]): Guard {
  const hosts = new Set<string>();
  const origins = new Set<string>();
  for (const h of ["127.0.0.1", "localhost", "[::1]"]) {
    const key = hostKey(h, port);
    hosts.add(key);
    origins.add(`http://${key}`);
    origins.add(`ws://${key}`);
  }
  if (extra.length === 0) {
    for (const h of ["127.0.0.1", "localhost", "[::1]"]) origins.add(`http://${hostKey(h, 8742)}`);
  }
  for (const raw of extra) {
    const o = originKey(raw);
    if (o) origins.add(o);
  }
  return (req) => {
    const host = req.headers.get("host");
    const key = host === null ? null : hostKeyOf(host);
    if (key === null || !hosts.has(key)) return "bad_host";
    const origin = req.headers.get("origin");
    if (origin === null || origin === "") return null;
    const o = originKey(origin);
    if (o === null || !origins.has(o)) return "bad_origin";
    return null;
  };
}
