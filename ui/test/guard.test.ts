import { afterEach, describe, expect, test } from "bun:test";
import { connect } from "node:net";
import { join } from "node:path";
import { makeGuard } from "../guard";

function req(host: string | null, origin?: string): Request {
  const headers: Record<string, string> = {};
  if (host !== null) headers.host = host;
  if (origin !== undefined) headers.origin = origin;
  return new Request("http://127.0.0.1:8742/", { headers });
}

describe("makeGuard", () => {
  const guard = makeGuard(8742, []);

  test("allows loopback hosts on the listen port", () => {
    for (const host of ["127.0.0.1:8742", "localhost:8742", "[::1]:8742", "LOCALHOST:8742"]) {
      expect(guard(req(host))).toBeNull();
    }
  });

  test("allows a port-less host only on port 80", () => {
    const g80 = makeGuard(80, []);
    for (const host of ["localhost", "127.0.0.1", "[::1]"]) expect(g80(req(host))).toBeNull();
    expect(guard(req("localhost"))).toBe("bad_host");
  });

  test("refuses a foreign or malformed host", () => {
    for (const host of [null, "", "evil.example", "evil.example:8742", "127.0.0.1:9999", "localhost:", "[::1", "[::1]x", "[::1]:x", ":8742", "localhost:x"]) {
      expect(guard(req(host))).toBe("bad_host");
    }
  });

  test("allows the UI's origins and a missing origin", () => {
    for (const origin of [
      "http://127.0.0.1:8742",
      "http://localhost:8742",
      "http://[::1]:8742",
      "ws://127.0.0.1:8742",
      "http://LOCALHOST:8742",
    ]) {
      expect(guard(req("127.0.0.1:8742", origin))).toBeNull();
    }
    expect(guard(req("127.0.0.1:8742"))).toBeNull();
    expect(guard(req("127.0.0.1:8742", ""))).toBeNull();
  });

  test("refuses a foreign or malformed origin", () => {
    for (const origin of [
      "https://evil.example",
      "http://127.0.0.1:9999",
      "not an origin",
      "http://",
      "file:///tmp",
      "ftp://ui.example",
      "http://localhost:8742.evil.example",
    ]) {
      expect(guard(req("127.0.0.1:8742", origin))).toBe("bad_origin");
    }
  });

  test("derives the listen port from PORT", () => {
    const g = makeGuard(9000, []);
    expect(g(req("127.0.0.1:9000", "http://127.0.0.1:9000"))).toBeNull();
    expect(g(req("127.0.0.1:8742"))).toBe("bad_host");
  });

  test("extra origins replace the 8742 defaults", () => {
    const g = makeGuard(9000, ["http://127.0.0.1:9999", "https://ui.example", "not an origin"]);
    expect(g(req("127.0.0.1:9000", "http://127.0.0.1:9999"))).toBeNull();
    expect(g(req("127.0.0.1:9000", "https://ui.example"))).toBeNull();
    expect(g(req("127.0.0.1:9000", "http://127.0.0.1:8742"))).toBe("bad_origin");
    expect(g(req("127.0.0.1:9000", "not an origin"))).toBe("bad_origin");
  });
});

// raw sends one HTTP/1.1 request so the test controls Host and Origin exactly.
function raw(
  port: number,
  host: string,
  path: string,
  origin?: string,
): Promise<{ status: number; headers: string; body: string }> {
  return new Promise((resolve, reject) => {
    const sock = connect(port, "127.0.0.1", () => {
      const lines = [`GET ${path} HTTP/1.1`, `Host: ${host}`, "Connection: close"];
      if (origin !== undefined) lines.push(`Origin: ${origin}`);
      sock.write(lines.join("\r\n") + "\r\n\r\n");
    });
    let buf = "";
    sock.on("data", (d) => (buf += d.toString()));
    sock.on("end", () => {
      const [head, ...rest] = buf.split("\r\n\r\n");
      const [statusLine, ...headerLines] = head.split("\r\n");
      resolve({
        status: Number(statusLine.split(" ")[1]),
        headers: headerLines.join("\n"),
        body: rest.join("\r\n\r\n"),
      });
    });
    sock.on("error", reject);
  });
}

const serverPath = join(import.meta.dir, "..", "server.ts");

function freePort(): number {
  const s = Bun.serve({ port: 0, fetch: () => new Response("x") });
  const p = s.port!;
  s.stop(true);
  return p;
}

async function waitFor(port: number): Promise<void> {
  const deadline = Date.now() + 5000;
  while (Date.now() < deadline) {
    try {
      if ((await raw(port, `127.0.0.1:${port}`, "/")).status === 200) return;
    } catch {
      // not listening yet
    }
    await new Promise((r) => setTimeout(r, 25));
  }
  throw new Error("ui server never came up");
}

describe("ui server", () => {
  let proc: ReturnType<typeof Bun.spawn> | undefined;
  afterEach(() => {
    proc?.kill();
    proc = undefined;
  });

  test("refuses a bad Host or Origin before forwarding", async () => {
    let hits = 0;
    const upstream = Bun.serve({
      port: 0,
      fetch() {
        hits++;
        return Response.json({ ok: true });
      },
    });
    const port = freePort();
    proc = Bun.spawn(["bun", serverPath], {
      env: { ...process.env, PORT: String(port), HARNESS_ADDR: `127.0.0.1:${upstream.port}` },
      stdout: "ignore",
      stderr: "ignore",
    });
    try {
      await waitFor(port);
      const allowed = await raw(port, `127.0.0.1:${port}`, "/api/health", "http://127.0.0.1:8742");
      expect(allowed.status).toBe(200);
      expect(hits).toBe(1);

      const badHost = await raw(port, "evil.example", "/api/health");
      expect(badHost.status).toBe(403);
      expect(JSON.parse(badHost.body).error.code).toBe("forbidden_origin");
      expect(hits).toBe(1);

      const badOrigin = await raw(port, `127.0.0.1:${port}`, "/api/health", "https://evil.example");
      expect(badOrigin.status).toBe(403);
      expect(hits).toBe(1);

      const badUpgrade = await raw(port, "evil.example", "/ws/board?project=a/b&board=b&since=0");
      expect(badUpgrade.status).toBe(403);
      expect(hits).toBe(1);

      const mermaid = await raw(port, `127.0.0.1:${port}`, "/mermaid.js");
      expect(mermaid.status).toBe(200);
      expect(mermaid.headers.toLowerCase()).toContain("content-type: text/javascript; charset=utf-8");
      expect(mermaid.body.length).toBeGreaterThan(0);
    } finally {
      upstream.stop(true);
    }
  });
});
