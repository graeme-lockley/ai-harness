// Drives the real page wiring (src/main.js) against public/index.html with a stubbed API and
// WebSocket, so a merge that breaks the project panel fails here instead of in the browser.
import { afterAll, beforeAll, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

const PROJECT = "acme/tools";
const ID = "9b41c6e2-336a-4f5a-911d-4df84063e656";
const CARD = {
  id: ID,
  title: "Talk to the project session",
  board: "build",
  template: "story",
  priority: "normal",
  position: { column: "closed", sub_column: "" },
  facts: {},
  fields: {},
  notes: [],
  waiting_on: [],
  body: "## Scope\n\nChat.\n",
  file: "---\nid: x\n---\n",
  revision: 1,
};
const BOARD = { id: "build", entry: "plan", columns: [], draft: [], closed: [{ id: ID, title: CARD.title, priority: "normal" }], stranded: [] };

const requests: string[] = [];
const sockets: string[] = [];
const route = (path: string): unknown => {
  if (path === "/api/boards") return { projects: [{ name: PROJECT, boards: [{ id: "build" }] }] };
  if (path.startsWith("/api/boards?")) return { seq: 1, projects: [{ name: PROJECT, boards: [BOARD] }] };
  if (path === "/api/health") return { models: ["fast", "reasoning"], agents: { slots: 1, held: 0, running: [] } };
  if (path === `/api/cards/${ID}`) return CARD;
  if (path === `/api/cards/${ID}/runs`) return { runs: [] };
  if (path.startsWith("/api/session/tree")) return { entries: [{ name: "go.mod", path: "go.mod", kind: "file", size: 9, git: ".M", ignored: false }] };
  if (path.startsWith("/api/session/status")) return { entries: [{ path: "go.mod", codes: ".M", renamed_from: "" }] };
  if (path.startsWith("/api/session/file")) return { path: "go.mod", size: 9, version: "v1", binary: false, truncated: false, content: "module x\n" };
  if (path.startsWith("/api/session/diff")) return { content: "+module x", truncated: false };
  if (path.startsWith("/api/session")) return { project: PROJECT, live: false, files: [] };
  return null;
};

class FakeSocket {
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  constructor(url: string) {
    sockets.push(new URL(url).pathname);
  }
  send() {}
  close() {}
}

const saved = { fetch: globalThis.fetch, WebSocket: globalThis.WebSocket };
const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 5));
};
const $ = (id: string) => document.getElementById(id)!;
const selected = () => [...document.querySelectorAll("#tabstrip .tab-item")].filter((t) => t.getAttribute("aria-selected") === "true").map((t) => (t as HTMLElement).dataset.id);
const shown = () => ["chat-tab", "card-tab", "files-tab", "file-tab"].filter((id) => !$(id).hidden);
const clickTab = async (id: string) => {
  (document.querySelector(`#tabstrip .tab-item[data-id="${id}"]`) as HTMLElement).click();
  await settle();
};

beforeAll(async () => {
  (window as any).happyDOM.setURL("http://localhost:8742/");
  const html = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");
  document.body.innerHTML = html
    .slice(html.indexOf("<body"), html.lastIndexOf("</body>"))
    .replace(/^<body[^>]*>/, "")
    .replace(/<script[\s\S]*?<\/script>/g, "");
  localStorage.clear();
  localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
  globalThis.fetch = (async (input: string) => {
    const path = new URL(input, "http://localhost:8742").pathname + (String(input).includes("?") ? `?${String(input).split("?")[1]}` : "");
    requests.push(path);
    const body = route(path);
    return body === null ? new Response("not found", { status: 404 }) : Response.json(body);
  }) as typeof fetch;
  (globalThis as any).WebSocket = FakeSocket;
  await import("../src/main.js");
  await settle();
});

afterAll(() => {
  globalThis.fetch = saved.fetch;
  globalThis.WebSocket = saved.WebSocket;
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("project panel wiring", () => {
  test("a saved open panel with no active tab reopens on Chat", () => {
    expect($("panel").hidden).toBe(false);
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
  });

  test("the session stream is opened once", () => {
    expect(sockets.filter((p) => p === "/ws/session")).toHaveLength(1);
  });

  test("clicking a card opens its tab and shows the card, not Chat", async () => {
    (document.querySelector(`#board .card[data-id="${ID}"]`) as HTMLElement).click();
    await settle();
    expect(selected()).toEqual([ID]);
    expect(shown()).toEqual(["card-tab"]);
    expect($("d-title").textContent).toContain(CARD.title);
  });

  test("clicking the Chat tab shows Chat and never fetches a card called chat", async () => {
    await clickTab("chat");
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
    expect(requests.some((r) => r.startsWith("/api/cards/chat"))).toBe(false);
    expect($("d-message").hidden).toBe(true);
  });

  test("the palette opens a Files tab that joins the strip and survives a card switch", async () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = "Open Files";
    input.dispatchEvent(new Event("input"));
    const item = [...document.querySelectorAll("#palette-list .palette-item")].find((b) => b.textContent!.includes("Open Files tab")) as HTMLElement;
    item.click();
    await settle();
    expect(selected()).toEqual(["files"]);
    expect(shown()).toEqual(["files-tab"]);
    expect($("files-tab").querySelector('.tree-node[data-path="go.mod"] .git-mark.git-modified')).not.toBeNull();

    (document.querySelector('#files-tab .files-toggle-btn[data-view="changes"]') as HTMLElement).click();
    await settle();
    expect($("files-tab").querySelector(".change-diff")!.textContent).toBe("+module x");
    expect(requests.some((r) => r.startsWith("/api/session/diff"))).toBe(true);
    (document.querySelector('#files-tab .files-toggle-btn[data-view="tree"]') as HTMLElement).click();
    await settle();

    await clickTab(ID);
    expect(shown()).toEqual(["card-tab"]);
    await clickTab("files");
    expect(shown()).toEqual(["files-tab"]);
    const ids = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    expect(ids).toEqual(["chat", ID, "files"]);
    expect(JSON.parse(localStorage.getItem(`harness:panel:${PROJECT}`)!).tabIds).toEqual(["chat", ID, "files"]);
  });

  test("clicking a file in the tree opens it in a file tab", async () => {
    (document.querySelector('#files-tab .tree-node[data-path="go.mod"]') as HTMLElement).click();
    await settle();
    expect(selected()).toEqual(["go.mod"]);
    expect(shown()).toEqual(["file-tab"]);
    expect($("file-tab").textContent).toContain("module x");
    await clickTab("files");
  });

  test("closing and reopening the panel keeps the active tab", async () => {
    $("panel-toggle").click();
    expect($("panel").hidden).toBe(true);
    $("panel-toggle").click();
    await settle();
    expect(selected()).toEqual(["files"]);
    expect(shown()).toEqual(["files-tab"]);
  });
});
