import { afterEach, describe, expect, test } from "bun:test";
import type { Guard } from "../guard";
import { closeCode, makeHandler, type Assets, type Identity, type Link } from "../handler";

const assets: Assets = {
  "/": ["<h1>home</h1>", "text/html; charset=utf-8"],
  "/app.js": ["console.log('hi')", "text/javascript; charset=utf-8"],
};

const servers: { stop(force?: boolean): void }[] = [];
const sockets: WebSocket[] = [];

afterEach(() => {
  for (const ws of sockets.splice(0)) {
    try {
      ws.close();
    } catch {
      // already closed
    }
  }
  for (const s of servers.splice(0)) s.stop(true);
});

const defaultIdentity: Identity = { pid: 4321, port: 8742, upstream: "127.0.0.1:8741" };

function startUI(
  upstream: string,
  guard: Guard = () => null,
  table: Assets = assets,
  identity: Identity = defaultIdentity,
) {
  const server = Bun.serve({
    port: 0,
    hostname: "127.0.0.1",
    ...makeHandler(upstream, guard, table, identity),
  });
  servers.push(server);
  return server;
}

function startUpstream(fetch: (req: Request) => Response | Promise<Response>): string {
  const server = Bun.serve({ port: 0, hostname: "127.0.0.1", fetch });
  servers.push(server);
  return `127.0.0.1:${server.port}`;
}

function closedPort(): number {
  const s = Bun.serve({ port: 0, hostname: "127.0.0.1", fetch: () => new Response("x") });
  const p = s.port!;
  s.stop(true);
  return p;
}

function openSocket(url: string): Promise<WebSocket> {
  return new Promise((resolve, reject) => {
    const ws = new WebSocket(url);
    sockets.push(ws);
    ws.onopen = () => resolve(ws);
    ws.onerror = () => reject(new Error("websocket failed to open"));
  });
}

function nextMessage(ws: WebSocket): Promise<string | Uint8Array> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("timed out waiting for a frame")), 3000);
    ws.addEventListener(
      "message",
      (e) => {
        clearTimeout(timer);
        resolve(typeof e.data === "string" ? e.data : new Uint8Array(e.data));
      },
      { once: true },
    );
  });
}

function nextClose(ws: WebSocket): Promise<{ code: number; reason: string }> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("timed out waiting for close")), 3000);
    ws.addEventListener(
      "close",
      (e) => {
        clearTimeout(timer);
        resolve({ code: e.code, reason: e.reason });
      },
      { once: true },
    );
  });
}

describe("ui handler", () => {
  test("serves each asset with its content type", async () => {
    const ui = startUI("127.0.0.1:1");
    const home = await fetch(`http://127.0.0.1:${ui.port}/`);
    expect(home.status).toBe(200);
    expect(home.headers.get("content-type")).toBe("text/html; charset=utf-8");
    expect(await home.text()).toBe("<h1>home</h1>");

    const app = await fetch(`http://127.0.0.1:${ui.port}/app.js`);
    expect(app.status).toBe(200);
    expect(app.headers.get("content-type")).toBe("text/javascript; charset=utf-8");
    expect(await app.text()).toBe("console.log('hi')");
  });

  test("serves assets with cache-control no-store", async () => {
    const bytes = new Uint8Array([1, 2, 3]);
    const ui = startUI("127.0.0.1:1", () => null, {
      ...assets,
      "/font.woff2": [bytes, "font/woff2"],
      "/style.css": ["body{}", "text/css; charset=utf-8"],
    });
    for (const path of ["/", "/app.js", "/style.css", "/font.woff2"]) {
      const res = await fetch(`http://127.0.0.1:${ui.port}${path}`);
      expect(res.status).toBe(200);
      expect(res.headers.get("cache-control")).toBe("no-store");
    }
    const missing = await fetch(`http://127.0.0.1:${ui.port}/missing`);
    expect(missing.status).toBe(404);
    expect(missing.headers.get("cache-control")).toBeNull();
  });

  test("serves the mermaid chunk", async () => {
    const ui = startUI("127.0.0.1:1", () => null, {
      "/mermaid.js": ["mermaid()", "text/javascript; charset=utf-8"],
    });
    const res = await fetch(`http://127.0.0.1:${ui.port}/mermaid.js`);
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toBe("text/javascript; charset=utf-8");
    expect(await res.text()).toBe("mermaid()");
  });

  test("serves a binary asset byte-for-byte with its content type", async () => {
    const bytes = new Uint8Array([0, 1, 2, 127, 128, 255, 10, 13]);
    const ui = startUI("127.0.0.1:1", () => null, { "/font.woff2": [bytes, "font/woff2"] });
    const res = await fetch(`http://127.0.0.1:${ui.port}/font.woff2`);
    expect(res.status).toBe(200);
    expect(res.headers.get("content-type")).toBe("font/woff2");
    expect(new Uint8Array(await res.arrayBuffer())).toEqual(bytes);
  });

  test("returns 404 for an unknown path", async () => {
    const ui = startUI("127.0.0.1:1");
    const res = await fetch(`http://127.0.0.1:${ui.port}/nope`);
    expect(res.status).toBe(404);
    expect(await res.text()).toBe("not found");
  });

  test("returns 403 forbidden_origin when the guard refuses, without reaching upstream", async () => {
    let hits = 0;
    const upstream = startUpstream(() => {
      hits++;
      return Response.json({ ok: true });
    });
    const ui = startUI(upstream, () => "bad_origin");
    const res = await fetch(`http://127.0.0.1:${ui.port}/api/health`);
    expect(res.status).toBe(403);
    expect((await res.json()).error.code).toBe("forbidden_origin");
    expect(hits).toBe(0);
  });

  test("forwards /api/* with the prefix stripped, keeping method, query and body", async () => {
    const seen: { method: string; path: string; search: string; type: string | null; body: string }[] = [];
    const upstream = startUpstream(async (req) => {
      const url = new URL(req.url);
      seen.push({
        method: req.method,
        path: url.pathname,
        search: url.search,
        type: req.headers.get("content-type"),
        body: await req.text(),
      });
      return Response.json({ ok: true });
    });
    const ui = startUI(upstream);

    const post = await fetch(`http://127.0.0.1:${ui.port}/api/boards/x?a=1&b=2`, {
      method: "POST",
      headers: { "content-type": "application/json" },
      body: '{"x":1}',
    });
    expect(post.status).toBe(200);
    expect(await post.json()).toEqual({ ok: true });

    await fetch(`http://127.0.0.1:${ui.port}/api/health`);

    expect(seen[0]).toEqual({
      method: "POST",
      path: "/boards/x",
      search: "?a=1&b=2",
      type: "application/json",
      body: '{"x":1}',
    });
    expect(seen[1]).toEqual({
      method: "GET",
      path: "/health",
      search: "",
      type: "application/json",
      body: "",
    });
  });

  test("stamps the UI process identity on POST /system/restart and strips browser values", async () => {
    let seen: Record<string, string | null> = {};
    const upstream = startUpstream(async (req) => {
      seen = {
        pid: req.headers.get("x-harness-ui-pid"),
        port: req.headers.get("x-harness-ui-port"),
        addr: req.headers.get("x-harness-ui-addr"),
        type: req.headers.get("content-type"),
        method: req.method,
        path: new URL(req.url).pathname,
        body: await req.text(),
      };
      return Response.json({ status: "restarting", log: "/tmp/restart.log" }, { status: 202 });
    });
    const ui = startUI(upstream, () => null, assets, {
      pid: 98765,
      port: 9123,
      upstream: "127.0.0.1:8123",
    });
    const res = await fetch(`http://127.0.0.1:${ui.port}/api/system/restart`, {
      method: "POST",
      headers: {
        "content-type": "application/json",
        "x-harness-ui-pid": "1",
        "x-harness-ui-port": "2",
        "x-harness-ui-addr": "10.0.0.1:3",
      },
      body: "{}",
    });
    expect(res.status).toBe(202);
    expect(await res.json()).toEqual({ status: "restarting", log: "/tmp/restart.log" });
    expect(seen).toEqual({
      pid: "98765",
      port: "9123",
      addr: "127.0.0.1:8123",
      type: "application/json",
      method: "POST",
      path: "/system/restart",
      body: "{}",
    });
  });

  test("leaves the UI process headers off every other API forward", async () => {
    const seen: Record<string, string | null>[] = [];
    const upstream = startUpstream((req) => {
      seen.push({
        pid: req.headers.get("x-harness-ui-pid"),
        port: req.headers.get("x-harness-ui-port"),
        addr: req.headers.get("x-harness-ui-addr"),
        type: req.headers.get("content-type"),
        method: req.method,
        path: new URL(req.url).pathname,
      });
      return Response.json({ ok: true });
    });
    const ui = startUI(upstream, () => null, assets, {
      pid: 98765,
      port: 9123,
      upstream: "127.0.0.1:8123",
    });
    const browserHeaders = {
      "x-harness-ui-pid": "1",
      "x-harness-ui-port": "2",
      "x-harness-ui-addr": "10.0.0.1:3",
    };
    await fetch(`http://127.0.0.1:${ui.port}/api/health`, { headers: browserHeaders });
    await fetch(`http://127.0.0.1:${ui.port}/api/cards`, {
      method: "POST",
      headers: { ...browserHeaders, "content-type": "application/json" },
      body: "{}",
    });
    await fetch(`http://127.0.0.1:${ui.port}/api/system/restart/extra`, {
      method: "POST",
      headers: browserHeaders,
      body: "{}",
    });
    expect(seen).toEqual([
      {
        pid: null,
        port: null,
        addr: null,
        type: "application/json",
        method: "GET",
        path: "/health",
      },
      {
        pid: null,
        port: null,
        addr: null,
        type: "application/json",
        method: "POST",
        path: "/cards",
      },
      {
        pid: null,
        port: null,
        addr: null,
        type: "application/json",
        method: "POST",
        path: "/system/restart/extra",
      },
    ]);
  });

  test("passes the upstream status and content-type through", async () => {
    const upstream = startUpstream(
      () => new Response("created", { status: 201, headers: { "content-type": "text/plain" } }),
    );
    const ui = startUI(upstream);
    const res = await fetch(`http://127.0.0.1:${ui.port}/api/cards`);
    expect(res.status).toBe(201);
    expect(res.headers.get("content-type")).toBe("text/plain");
    expect(await res.text()).toBe("created");
  });

  test("defaults the content-type to application/json when upstream sends none", async () => {
    const upstream = startUpstream(() => new Response(null, { status: 204 }));
    const ui = startUI(upstream);
    const res = await fetch(`http://127.0.0.1:${ui.port}/api/cards`);
    expect(res.status).toBe(204);
    expect(res.headers.get("content-type")).toBe("application/json");
  });

  test("returns 502 harness_unreachable when upstream is down", async () => {
    const ui = startUI(`127.0.0.1:${closedPort()}`);
    const res = await fetch(`http://127.0.0.1:${ui.port}/api/health`);
    expect(res.status).toBe(502);
    const body = await res.json();
    expect(body.error.code).toBe("harness_unreachable");
    expect(body.error.message).toContain("cannot reach");
  });

  test("returns 400 when the websocket upgrade fails", async () => {
    const ui = startUI("127.0.0.1:1");
    const res = await fetch(`http://127.0.0.1:${ui.port}/ws/board`);
    expect(res.status).toBe(400);
    expect(await res.text()).toBe("websocket upgrade failed");
  });

  test("relays websocket frames in both directions", async () => {
    const upstreamServer = Bun.serve({
      port: 0,
      hostname: "127.0.0.1",
      fetch(req, server) {
        if (server.upgrade(req, { data: {} })) return;
        return new Response("no", { status: 400 });
      },
      websocket: {
        open(ws) {
          ws.send("welcome");
        },
        message(ws, msg) {
          ws.send(typeof msg === "string" ? `echo:${msg}` : msg);
        },
      },
    });
    servers.push(upstreamServer);
    const ui = startUI(`127.0.0.1:${upstreamServer.port}`);

    const ws = await openSocket(`ws://127.0.0.1:${ui.port}/ws/board?project=a/b`);
    expect(await nextMessage(ws)).toBe("welcome");

    const text = nextMessage(ws);
    ws.send("ping");
    expect(await text).toBe("echo:ping");

    const binary = nextMessage(ws);
    ws.send(new Uint8Array([1, 2, 3]));
    expect(Array.from(await binary)).toEqual([1, 2, 3]);
  });

  test("queues client messages sent before upstream opens and flushes them on open", async () => {
    const received: string[] = [];
    const upstreamServer = Bun.serve({
      port: 0,
      hostname: "127.0.0.1",
      async fetch(req, server) {
        // Delay the upstream handshake so the client's frame lands while the relay's
        // upstream socket is still CONNECTING.
        await Bun.sleep(75);
        if (server.upgrade(req, { data: {} })) return;
        return new Response("no", { status: 400 });
      },
      websocket: {
        message(ws, msg) {
          received.push(String(msg));
          ws.send(`echo:${msg}`);
        },
      },
    });
    servers.push(upstreamServer);
    const ui = startUI(`127.0.0.1:${upstreamServer.port}`);

    const ws = await openSocket(`ws://127.0.0.1:${ui.port}/ws/board`);
    const reply = nextMessage(ws);
    ws.send("early");
    expect(await reply).toBe("echo:early");
    expect(received).toEqual(["early"]);
  });

  test("maps the upstream close code", async () => {
    const upstreamServer = Bun.serve({
      port: 0,
      hostname: "127.0.0.1",
      fetch(req, server) {
        if (server.upgrade(req, { data: {} })) return;
        return new Response("no", { status: 400 });
      },
      websocket: {
        message(ws) {
          ws.close(4001, "done");
        },
      },
    });
    servers.push(upstreamServer);
    const ui = startUI(`127.0.0.1:${upstreamServer.port}`);

    const ws = await openSocket(`ws://127.0.0.1:${ui.port}/ws/board`);
    const closed = nextClose(ws);
    ws.send("go");
    expect(await closed).toEqual({ code: 4001, reason: "done" });

    expect(closeCode(1005)).toBe(1000);
    expect(closeCode(1006)).toBe(1000);
    expect(closeCode(0)).toBe(1000);
    expect(closeCode(1000)).toBe(1000);
    expect(closeCode(4001)).toBe(4001);
  });

  test("closes the client with 1011 when the upstream socket errors", async () => {
    // A plain HTTP server refuses the WebSocket handshake, firing the upstream socket's error.
    const upstream = startUpstream(() => new Response("not a websocket", { status: 404 }));
    const ui = startUI(upstream);
    const ws = await openSocket(`ws://127.0.0.1:${ui.port}/ws/board`);
    expect(await nextClose(ws)).toEqual({ code: 1011, reason: "upstream error" });
  });

  test("closes upstream when the client disconnects", async () => {
    let resolveUpstreamClosed: () => void;
    const upstreamClosed = new Promise<void>((resolve) => {
      resolveUpstreamClosed = resolve;
    });
    const upstreamServer = Bun.serve({
      port: 0,
      hostname: "127.0.0.1",
      fetch(req, server) {
        if (server.upgrade(req, { data: {} })) return;
        return new Response("no", { status: 400 });
      },
      websocket: {
        close() {
          resolveUpstreamClosed();
        },
      },
    });
    servers.push(upstreamServer);
    const ui = startUI(`127.0.0.1:${upstreamServer.port}`);

    const ws = await openSocket(`ws://127.0.0.1:${ui.port}/ws/board`);
    ws.close();
    await upstreamClosed;
  });

  test("queues into a non-open upstream and tolerates a missing upstream on close", () => {
    const handler = makeHandler("127.0.0.1:1", () => null, assets);
    const sent: unknown[] = [];
    const data: Link = {
      target: "ws://127.0.0.1:1/ws/board",
      up: { readyState: WebSocket.CLOSED, send: (m: unknown) => sent.push(m) } as unknown as WebSocket,
      queue: [],
    };
    handler.websocket.message({ data, send: () => {} } as unknown as Parameters<typeof handler.websocket.message>[0], "queued");
    expect(data.queue).toEqual(["queued"]);
    expect(sent).toEqual([]);

    const empty: Link = { target: "ws://127.0.0.1:1/ws/board", queue: [] };
    expect(() => handler.websocket.close({ data: empty } as unknown as Parameters<typeof handler.websocket.close>[0])).not.toThrow();
  });
});
