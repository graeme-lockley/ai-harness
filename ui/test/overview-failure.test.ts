// Boots the real page wiring (src/main.js) with the overview snapshot endpoint failing, so the
// load error path is asserted and the wordmark's retry keeps exactly one snapshot fetch and one
// aggregate push stream.
import { afterAll, beforeAll, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const $ = (id: string) => document.getElementById(id)!;
const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 5));
};

const requests: string[] = [];
const sockets: string[] = [];
class FakeSocket {
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  url: string;
  constructor(url: string) {
    this.url = url;
    sockets.push(url);
  }
  send() {}
  close() {}
}

let overviewCalls = 0;
let failOverview = true;
const overviewFixture = {
  seq: 4,
  thresholds: { moved_seconds: 600, stalled_seconds: 900, silent_seconds: 3600 },
  seats: { used: 0, agents: 1, projects: 1 },
  health: [],
  attention: [],
  projects: [
    {
      id: "proj",
      name: "acme/tools",
      url: "https://github.com/acme/tools",
      throughput: { closed_today: 0, days: [] },
      boards: [
        {
          id: "build",
          name: "build",
          project: "acme/tools",
          frozen: false,
          empty: true,
          activity: "silent",
          last_activity_at: "",
          oldest_in_flow: null,
          columns: [],
          cards: [],
          seams: [],
        },
      ],
    },
  ],
};

const savedFetch = globalThis.fetch;
const savedWS = globalThis.WebSocket;

beforeAll(async () => {
  (window as any).happyDOM.setURL("http://localhost:8742/");
  const html = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");
  document.body.innerHTML = html
    .slice(html.indexOf("<body"), html.lastIndexOf("</body>"))
    .replace(/^<body[^>]*>/, "")
    .replace(/<script[\s\S]*?<\/script>/g, "");
  localStorage.clear();
  globalThis.fetch = (async (input: string) => {
    const path = new URL(input, "http://localhost:8742").pathname;
    requests.push(path);
    if (path === "/api/overview") {
      overviewCalls++;
      if (failOverview) {
        return Response.json({ error: { code: "overview_failed", message: "overview offline" } }, { status: 500 });
      }
      return Response.json(overviewFixture);
    }
    if (path === "/api/boards") return Response.json({ projects: [] });
    return new Response("not found", { status: 404 });
  }) as typeof fetch;
  (globalThis as any).WebSocket = FakeSocket;
  await import("../src/main.js");
  await settle();
});

afterAll(() => {
  globalThis.fetch = savedFetch;
  globalThis.WebSocket = savedWS;
  document.body.innerHTML = "";
  localStorage.clear();
});

test("a failed overview snapshot renders its error and the wordmark retries the single fetch", async () => {
  expect(overviewCalls).toBe(1);
  expect(sockets).toEqual([expect.stringContaining("/ws/agents")]);
  expect($("overview-content").querySelector(".ov-state.ov-error")?.textContent).toContain("overview_failed: overview offline");
  expect(($("wordmark") as HTMLButtonElement).getAttribute("aria-label")).toBe("Open overview");

  failOverview = false;
  const button = $("wordmark") as HTMLButtonElement;
  button.click();
  await settle();
  expect(overviewCalls).toBe(2);
  expect($("overview-view").hidden).toBe(false);
  expect($("overview-content").querySelector(".ov-state.ov-error")).toBeNull();
  expect($("overview-content").querySelector('.ov-estate[data-seq="4"]')).not.toBeNull();
  const overviewSockets = () => sockets.filter((u) => new URL(u).pathname === "/ws/overview");
  expect(overviewSockets()).toHaveLength(1);
  expect(new URL(overviewSockets()[0]).searchParams.get("since")).toBe("4");
  expect(button.getAttribute("aria-label")).toBe("Back to board");

  button.click();
  await settle();
  button.click();
  await settle();
  expect(overviewCalls).toBe(2);
  expect(overviewSockets()).toHaveLength(1);
  expect($("overview-view").hidden).toBe(false);
});
