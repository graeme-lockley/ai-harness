// The UI proxy handler: assets, the /api/* forward and the /ws/* relay to the harness server.
// Kept free of process wiring (Bun.serve, env, the generated bundle) so it can be driven in
// process by ui/test/handler.test.ts; ui/server.ts only wires it up.
import type { Guard } from "./guard";

export type Link = { target: string; up?: WebSocket; queue: (string | Buffer)[] };
export type Assets = Record<string, [string | Uint8Array, string]>; // path -> [body, content-type]
export type Identity = { pid: number; port: number; upstream: string };

// A close code a server may send; 1005/1006 are reserved and never sent on the wire.
export const closeCode = (c: number) => (c === 1005 || c === 1006 || !c ? 1000 : c);

export function makeHandler(
  upstream: string,
  guard: Guard,
  assets: Assets,
  identity: Identity,
): {
  fetch(req: Request, server: Server): Promise<Response | undefined>;
  websocket: WebSocketHandler<Link>;
} {
  return {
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
          const headers: Record<string, string> = {
            "content-type": req.headers.get("content-type") || "application/json",
          };
          if (req.method === "POST" && url.pathname === "/api/system/restart") {
            headers["x-harness-ui-pid"] = String(identity.pid);
            headers["x-harness-ui-port"] = String(identity.port);
            headers["x-harness-ui-addr"] = identity.upstream;
          }
          const res = await fetch(target, { method: req.method, headers, body });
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
        ? new Response(asset[0], {
            headers: { "content-type": asset[1], "cache-control": "no-store" },
          })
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
  };
}
