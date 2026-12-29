import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import {
  addProject,
  api,
  applySetup,
  cancelSetup,
  finishSetup,
  freezeBoards,
  health,
  inspectProject,
  isStale,
  overview,
  reloadProject,
  report,
  resumeBoards,
  restartSystem,
  saveCard,
  sessionAbort,
  sessionCompact,
  sessionModel,
  sessionNew,
  sessionReset,
  sessionSend,
  sessionStatus,
  setupSession,
  startSetup,
  wsURL,
} from "../src/api";

let server: ReturnType<typeof Bun.serve>;
let origin: string;

beforeAll(() => {
  server = Bun.serve({
    port: 0,
    hostname: "127.0.0.1",
    async fetch(req) {
      const url = new URL(req.url);
      if (url.pathname === "/api/cards" && req.method === "POST") {
        return new Response(
          JSON.stringify({ type: req.headers.get("content-type"), body: await req.json() }),
          { headers: { "content-type": "application/json" } },
        );
      }
      if (url.pathname === "/api/cards/74b3/content" && req.method === "PUT") {
        return new Response(JSON.stringify(await req.json()), { headers: { "content-type": "application/json" } });
      }
      if (url.pathname === "/api/cards/stale/content" && req.method === "PUT") {
        return new Response(JSON.stringify({ error: { code: "stale_revision", message: "card changed" } }), {
          status: 409,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/boards") {
        return new Response(JSON.stringify({ boards: [] }), { headers: { "content-type": "application/json" } });
      }
      if ((url.pathname === "/api/boards/freeze" || url.pathname === "/api/boards/resume") && req.method === "POST") {
        return new Response(JSON.stringify({ path: url.pathname, method: req.method, body: await req.json() }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/projects/refresh" && req.method === "POST") {
        return new Response(JSON.stringify({ project: url.searchParams.get("project"), method: req.method }), {
          headers: { "content-type": "application/json" },
        });
      }
      if ((url.pathname === "/api/projects/inspect" || url.pathname === "/api/projects") && req.method === "POST") {
        return new Response(JSON.stringify({ path: url.pathname, method: req.method, body: await req.json() }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/projects/setup" && req.method === "POST") {
        return new Response(JSON.stringify({ path: url.pathname, method: req.method, body: await req.json() }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname.startsWith("/api/projects/setup/") && ["GET", "DELETE", "POST"].includes(req.method)) {
        const text = await req.text();
        return new Response(
          JSON.stringify({ path: url.pathname, method: req.method, body: text ? JSON.parse(text) : null }),
          { headers: { "content-type": "application/json" } },
        );
      }
      if (url.pathname === "/api/system/restart" && req.method === "POST") {
        return new Response(JSON.stringify({ status: "restarting", log: "/tmp/restart.log", method: req.method }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/health" && req.method === "GET") {
        return new Response(JSON.stringify({ status: "ok", models: ["fast"] }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session" && req.method === "GET") {
        return new Response(JSON.stringify({ project: url.searchParams.get("project"), board: url.searchParams.get("board"), live: false }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/messages" && req.method === "POST") {
        return new Response(JSON.stringify({ project: url.searchParams.get("project"), board: url.searchParams.get("board"), body: await req.json() }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/abort" && req.method === "POST") {
        return new Response(JSON.stringify({ aborted: true, project: url.searchParams.get("project"), board: url.searchParams.get("board") }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/new" && req.method === "POST") {
        return new Response(JSON.stringify({ newSession: true, project: url.searchParams.get("project"), board: url.searchParams.get("board") }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/compact" && req.method === "POST") {
        return new Response(JSON.stringify({ compacted: true, project: url.searchParams.get("project"), board: url.searchParams.get("board") }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/reset" && req.method === "POST") {
        const text = await req.text();
        const body = text ? JSON.parse(text) : null;
        return new Response(JSON.stringify({ reset: true, project: url.searchParams.get("project"), board: url.searchParams.get("board"), body }), {
          status: 202,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/session/model" && req.method === "PUT") {
        return new Response(JSON.stringify({ model: (await req.json()).model, project: url.searchParams.get("project"), board: url.searchParams.get("board") }), {
          status: 200,
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/report" && req.method === "GET") {
        return new Response(JSON.stringify({
          project: url.searchParams.get("project"),
          board: url.searchParams.get("board"),
          from: url.searchParams.get("from"),
          to: url.searchParams.get("to"),
        }), { headers: { "content-type": "application/json" } });
      }
      if (url.pathname === "/api/overview" && req.method === "GET") {
        return new Response(JSON.stringify({ path: url.pathname, method: req.method }), {
          headers: { "content-type": "application/json" },
        });
      }
      if (url.pathname === "/api/missing") {
        return new Response(JSON.stringify({ error: { code: "not_found", message: "no such card" } }), { status: 404 });
      }
      if (url.pathname === "/api/plain") {
        return new Response("upstream down", { status: 502 });
      }
      if (url.pathname === "/api/text") {
        return new Response("not json", { status: 200 });
      }
      if (url.pathname === "/api/empty") {
        return new Response("", { status: 200 });
      }
      return new Response("nope", { status: 404 });
    },
  });
  origin = `http://127.0.0.1:${server.port}`;
});

afterAll(() => {
  server.stop(true);
});

describe("api", () => {
  test("a JSON body round-trips with the JSON content type", async () => {
    const result = await api("POST", "/cards", { title: "0b38756c" }, { origin });
    expect(result).toEqual({ type: "application/json", body: { title: "0b38756c" } });
  });

  test("a body-less GET returns the parsed JSON response", async () => {
    const result = await api("GET", "/boards", undefined, { origin });
    expect(result).toEqual({ boards: [] });
  });

  test("an {error:{code,message}} error becomes code: message", async () => {
    await expect(api("GET", "/missing", undefined, { origin })).rejects.toThrow("not_found: no such card");
  });

  test("a plain-text failure keeps the status and the text", async () => {
    await expect(api("GET", "/plain", undefined, { origin })).rejects.toThrow("502 upstream down");
  });

  test("a non-JSON success body and an empty body both return null", async () => {
    expect(await api("GET", "/text", undefined, { origin })).toBeNull();
    expect(await api("GET", "/empty", undefined, { origin })).toBeNull();
  });
});

describe("saveCard", () => {
  test("sends content and revision", async () => {
    expect(await saveCard("74b3", "new body", 2, { origin })).toEqual({ content: "new body", revision: 2 });
  });

  test("omits revision when it is undefined or null", async () => {
    expect(await saveCard("74b3", "new body", undefined, { origin })).toEqual({ content: "new body" });
    expect(await saveCard("74b3", "new body", null, { origin })).toEqual({ content: "new body" });
  });

  test("a stale refusal rejects and isStale detects it", async () => {
    let err: unknown;
    try {
      await saveCard("stale", "new body", 1, { origin });
    } catch (e) {
      err = e;
    }
    expect(err).toBeInstanceOf(Error);
    expect((err as Error).message).toBe("stale_revision: card changed");
    expect(isStale(err)).toBe(true);
  });

  test("isStale is false for another error and for a non-Error value", () => {
    expect(isStale(new Error("running: busy"))).toBe(false);
    expect(isStale("stale_revision: card changed")).toBe(false);
    expect(isStale(null)).toBe(false);
  });
});

describe("wsURL", () => {
  test("http locations become ws and https locations become wss", () => {
    expect(wsURL("/ws/boards", { protocol: "http:", host: "127.0.0.1:8742" })).toBe("ws://127.0.0.1:8742/ws/boards");
    expect(wsURL("/ws/logs?card=1", { protocol: "https:", host: "harness.example" })).toBe("wss://harness.example/ws/logs?card=1");
  });
});

describe("session api wrappers", () => {
  test("health() fetches /health", async () => {
    const res = await health({ origin });
    expect(res).toEqual({ status: "ok", models: ["fast"] });
  });

  test("restartSystem() posts /system/restart", async () => {
    const res = await restartSystem({ origin });
    expect(res).toEqual({ status: "restarting", log: "/tmp/restart.log", method: "POST" });
  });

  test("reloadProject posts to the project refresh endpoint with an encoded project", async () => {
    const res = await reloadProject("acme/tools & more", { origin });
    expect(res).toEqual({ project: "acme/tools & more", method: "POST" });
  });

  test("inspectProject and addProject post canonical urls", async () => {
    expect(await inspectProject("https://github.com/acme/tools", { origin })).toEqual({
      path: "/api/projects/inspect",
      method: "POST",
      body: { url: "https://github.com/acme/tools" },
    });
    expect(await addProject("https://github.com/acme/tools", { origin })).toEqual({
      path: "/api/projects",
      method: "POST",
      body: { url: "https://github.com/acme/tools" },
    });
  });

  test("setup helpers post the payload and encode session ids", async () => {
    const payload = { url: "https://github.com/acme/tools", preferences: { branch: "main", integration: "branch" } };
    expect(await startSetup(payload, { origin })).toEqual({
      path: "/api/projects/setup",
      method: "POST",
      body: payload,
    });
    expect(await setupSession("a/b c", { origin })).toEqual({
      path: "/api/projects/setup/a%2Fb%20c",
      method: "GET",
      body: null,
    });
    expect(await cancelSetup("a/b c", { origin })).toEqual({
      path: "/api/projects/setup/a%2Fb%20c",
      method: "DELETE",
      body: null,
    });
    expect(await applySetup("a/b c", { origin })).toEqual({
      path: "/api/projects/setup/a%2Fb%20c/apply",
      method: "POST",
      body: null,
    });
    expect(await finishSetup("a/b c", { origin })).toEqual({
      path: "/api/projects/setup/a%2Fb%20c/finish",
      method: "POST",
      body: null,
    });
  });

  test("freezeBoards posts the target body to /boards/freeze", async () => {
    expect(await freezeBoards({ project: "acme/tools", board: "build" }, { origin })).toEqual({
      path: "/api/boards/freeze",
      method: "POST",
      body: { project: "acme/tools", board: "build" },
    });
  });

  test("resumeBoards posts the target body to /boards/resume", async () => {
    expect(await resumeBoards({}, { origin })).toEqual({
      path: "/api/boards/resume",
      method: "POST",
      body: {},
    });
  });

  test("report() fetches /report with project, board and RFC 3339 window", async () => {
    const from = new Date(2026, 2, 1).getTime();
    const to = new Date(2026, 2, 8).getTime();
    const res = await report("acme/tools", "build", { from, to }, { origin });
    expect(res).toEqual({
      project: "acme/tools",
      board: "build",
      from: new Date(from).toISOString(),
      to: new Date(to).toISOString(),
    });
  });

  test("overview() fetches /overview", async () => {
    expect(await overview({ origin })).toEqual({ path: "/api/overview", method: "GET" });
  });

  test("sessionStatus() fetches /session?project=&board=", async () => {
    const res = await sessionStatus("acme/tools", "build", { origin });
    expect(res).toEqual({ project: "acme/tools", board: "build", live: false });
  });

  test("sessionSend() posts /session/messages?project=&board=", async () => {
    const res = await sessionSend("acme/tools", "build", { text: "hello" }, { origin });
    expect(res).toEqual({ project: "acme/tools", board: "build", body: { text: "hello" } });
  });

  test("sessionAbort() posts /session/abort?project=&board=", async () => {
    const res = await sessionAbort("acme/tools", "build", { origin });
    expect(res).toEqual({ aborted: true, project: "acme/tools", board: "build" });
  });

  test("sessionNew() posts /session/new?project=&board=", async () => {
    const res = await sessionNew("acme/tools", "build", { origin });
    expect(res).toEqual({ newSession: true, project: "acme/tools", board: "build" });
  });

  test("sessionCompact() posts /session/compact?project=&board=", async () => {
    const res = await sessionCompact("acme/tools", "build", { origin });
    expect(res).toEqual({ compacted: true, project: "acme/tools", board: "build" });
  });

  test("sessionReset() posts /session/reset?project=&board= with or without branch", async () => {
    let res = await sessionReset("acme/tools", "build", undefined, { origin });
    expect(res).toEqual({ reset: true, project: "acme/tools", board: "build", body: null });

    res = await sessionReset("acme/tools", "build", "main", { origin });
    expect(res).toEqual({ reset: true, project: "acme/tools", board: "build", body: { branch: "main" } });
  });

  test("sessionModel() puts /session/model?project=&board=", async () => {
    const res = await sessionModel("acme/tools", "build", "reasoning", { origin });
    expect(res).toEqual({ model: "reasoning", project: "acme/tools", board: "build" });
  });

  test("session helpers encode board ids with path separators", async () => {
    const seen: string[] = [];
    const fakeFetch = async (url: string) => {
      seen.push(url);
      return Response.json({ project: "acme/tools", board: "team/review" });
    };
    await sessionStatus("acme/tools", "team/review", { fetch: fakeFetch as any, origin: "http://test" });
    await sessionReset("acme/tools", "team/review", undefined, { fetch: fakeFetch as any, origin: "http://test" });
    expect(seen).toEqual([
      "http://test/api/session?project=acme%2Ftools&board=team%2Freview",
      "http://test/api/session/reset?project=acme%2Ftools&board=team%2Freview",
    ]);
  });
});

