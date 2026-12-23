import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { api, isStale, saveCard, wsURL } from "../src/api";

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
