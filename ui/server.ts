// Web UI for ai-harness: serves the static page and forwards /api/* and /ws/* to the harness
// server unchanged, so the browser talks to one origin (the harness sends no CORS headers).
import indexHTML from "./public/index.html" with { type: "text" };
import appJS from "./public/app.js" with { type: "text" };
import styleCSS from "./public/style.css" with { type: "text" };
import markdownCSS from "./public/markdown.css" with { type: "text" };
import { makeGuard } from "./guard";

const upstream = process.env.HARNESS_ADDR || "127.0.0.1:8741";
const port = Number(process.env.PORT || 8742);
const guard = makeGuard(port, []);

const assets: Record<string, [string, string]> = {
  "/": [indexHTML, "text/html; charset=utf-8"],
  "/index.html": [indexHTML, "text/html; charset=utf-8"],
  "/app.js": [appJS, "text/javascript; charset=utf-8"],
  "/style.css": [styleCSS, "text/css; charset=utf-8"],
  "/markdown.css": [markdownCSS, "text/css; charset=utf-8"],
};

type Link = { target: string; up?: WebSocket; queue: (string | Buffer)[] };

// A close code a server may send; 1005/1006 are reserved and never sent on the wire.
const closeCode = (c: number) => (c === 1005 || c === 1006 || !c ? 1000 : c);

Bun.serve<Link>({
  port,
  hostname: "127.0.0.1",
  async fetch(req, server) {
    const reason = guard(req);
    if (reason) {
      return Response.json(
        { error: { code: "forbidden_origin", message: "the request's Host or Origin is not allowed" } },
        { status: 403 },
      );
    }
    const url = new URL(req.url);
    if (url.pathname.startsWith("/ws/")) {
      const target = `ws://${upstream}${url.pathname}${url.search}`;
      if (server.upgrade(req, { data: { target, queue: [] } })) return;
      return new Response("websocket upgrade failed", { status: 400 });
    }
    if (url.pathname.startsWith("/api/")) {
      const target = `http://${upstream}${url.pathname.slice(4)}${url.search}`;
      try {
        const body = req.method === "GET" || req.method === "HEAD" ? undefined : await req.arrayBuffer();
        const res = await fetch(target, {
          method: req.method,
          headers: { "content-type": req.headers.get("content-type") || "application/json" },
          body,
        });
        return new Response(res.body, {
          status: res.status,
          headers: { "content-type": res.headers.get("content-type") || "application/json" },
        });
      } catch (e) {
        return Response.json(
          { error: { code: "harness_unreachable", message: `cannot reach ${upstream}: ${e}` } },
          { status: 502 },
        );
      }
    }
    const asset = assets[url.pathname];
    return asset
      ? new Response(asset[0], { headers: { "content-type": asset[1] } })
      : new Response("not found", { status: 404 });
  },
  websocket: {
    open(ws) {
      const up = new WebSocket(ws.data.target);
      ws.data.up = up;
      up.onopen = () => ws.data.queue.splice(0).forEach((m) => up.send(m));
      up.onmessage = (e) => ws.send(typeof e.data === "string" ? e.data : new Uint8Array(e.data as ArrayBuffer));
      up.onclose = (e) => ws.close(closeCode(e.code), e.reason);
      up.onerror = () => ws.close(1011, "upstream error");
    },
    message(ws, msg) {
      const up = ws.data.up;
      if (up && up.readyState === WebSocket.OPEN) up.send(msg);
      else ws.data.queue.push(msg);
    },
    close(ws) {
      ws.data.up?.close();
    },
  },
});

console.log(`harness ui on http://127.0.0.1:${port} -> ${upstream}`);
