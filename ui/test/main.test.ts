// Drives the real page wiring (src/main.js) against public/index.html with a stubbed API and
// WebSocket, so a merge that breaks the project panel fails here instead of in the browser.
import { afterAll, beforeAll, describe, expect, jest, mock, test } from "bun:test";
import { readFileSync } from "node:fs";
import { emptyBoardsHTML } from "../src/addproject";
import { BOARD_SELECT_ARROW_PX, BOARD_SELECT_MIN_PX, BOARD_SELECT_STATUS_PX, boardSelectWidth } from "../src/boardselect";

const PROJECT = "acme/tools";
const ID = "9b41c6e2-336a-4f5a-911d-4df84063e656";
const ACTIVE = "386573dd-aaaa-bbbb-cccc-000000000001";
const cardFixture = (id: string, title: string, column: string, sub_column = "") => ({
  id,
  title,
  board: "build",
  template: "story",
  priority: "normal",
  position: { column, sub_column },
  facts: {},
  fields: {},
  notes: [],
  waiting_on: [],
  body: "## Scope\n\nChat.\n",
  file: "---\nid: x\n---\n",
  revision: 1,
});
const CARD = cardFixture(ID, "Talk to the project session", "closed");
const ACTIVE_CARD = cardFixture(ACTIVE, "Build the Closed tab", "build", "ready");
const CROSS = "7b2e1a9c-1111-4222-8333-944455556666";
const baseCrossCard = () => ({
  ...cardFixture(CROSS, "Cross-board seat card", "build", "ready"),
  project: { name: PROJECT },
  board: "review",
});
let crossCard = baseCrossCard();
let crossCardFailure: string | null = null;
let crossCardGate: Promise<void> | null = null;
let activeCard = ACTIVE_CARD;
let cardGate: Promise<void> | null = null;
let cardFailure: string | null = null;
let boardGate: Promise<void> | null = null;
let boardGateStarted: (() => void) | null = null;
let treeFailureDir: string | null = null;
let saveReply: { status: number; error: { code: string; message: string } } | null = null;
const saveRequests: { content: string; revision?: number }[] = [];
const ACTIVE_REF = { id: ACTIVE, title: ACTIVE_CARD.title, priority: "normal" };
const BUILD_DEFINITION = {
  description: "Build the card on its branch. See docs/ui-ux.md.",
  action: {
    type: "agent",
    description: "Run the build agent.",
    prompt: "prompts/build.md",
    timeout: "60m",
    escalation: [{ attempts: 1, model: "fast" }],
  },
  gates: [{ id: "build-tests", type: "command", description: "The tests pass.", run: "go test ./...", timeout: "5m" }],
  publish: { type: "keep" },
  rework: { column: "build", limit: 1 },
  next: [{ column: "review" }],
};
const REVIEW_DEFINITION = {
  description: "Review the card.",
  action: { type: "human", prompt: "Review the diff." },
  gates: [{ id: "review-shape", type: "card", description: "The card is complete.", require: { fields: ["title"] } }],
  next: [{ column: "build" }],
};
const BOARD = {
  id: "build",
  entry: "build",
  columns: [
    {
      id: "build",
      action: "agent",
      wip: 2,
      gates: ["build-tests"],
      publish: "keep",
      full: false,
      ready: [ACTIVE_REF],
      doing: [],
      done: [],
      published: [],
      definition: BUILD_DEFINITION,
    },
    {
      id: "review",
      action: "human",
      wip: 2,
      gates: ["review-shape"],
      publish: "keep",
      full: false,
      ready: [],
      doing: [],
      done: [],
      published: [],
      definition: REVIEW_DEFINITION,
    },
  ],
  draft: [],
  closed: [{ id: ID, title: CARD.title, priority: "normal" }],
  stranded: [],
};

const requests: string[] = [];
const reportRequests: string[] = [];
let reportFailure: string | null = null;
let reportPayload: ((url: URL) => unknown) | null = null;
const overviewRequests: string[] = [];
let overviewBootFailure = true;
const overviewFixture = (overrides: Record<string, unknown> = {}) => ({
  seq: 1,
  thresholds: { moved_seconds: 600, stalled_seconds: 900, silent_seconds: 3600 },
  seats: { used: 0, agents: 1, projects: 1 },
  health: [],
  attention: [],
  projects: [
    {
      id: "proj",
      name: PROJECT,
      url: "https://github.com/acme/tools",
      throughput: { closed_today: 0, days: [] },
      boards: [
        {
          id: "build",
          name: "build",
          project: PROJECT,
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
  ...overrides,
});
let restartFailure: string | null = null;
const restartRequests: string[] = [];
let refreshFailure: string | null = null;
const refreshRequests: string[] = [];
let reloadedBoards: { project: string; ids: string[] } | null = null;
const freezeRequests: { path: string; body: Record<string, unknown> }[] = [];
let freezeFailure: { status: number; code: string; message: string } | null = null;
let freezeReply: ((body: Record<string, unknown>, path: string) => unknown) | null = null;
let freezeGate: Promise<void> | null = null;
let inspectFailure: { status: number; code: string; message: string } | null = null;
let addFailure: { status: number; code: string; message: string } | null = null;
let inspectGate: Promise<void> | null = null;
let addGate: Promise<void> | null = null;
let inspectPayload: ((url: string) => unknown) | null = null;
let addPayload: ((url: string) => unknown) | null = null;
const inspectRequests: string[] = [];
const addRequests: string[] = [];
let setupStartReply: ((body: any) => unknown) | null = null;
let setupSessionReply: ((id: string) => unknown) | null = null;
let setupApplyReply: ((id: string) => unknown) | null = null;
let setupFinishReply: ((id: string) => unknown) | null = null;
let setupSessionPlan: unknown[] = [];
let setupStartFailure: { status: number; code: string; message: string } | null = null;
let setupSessionFailure: { status: number; code: string; message: string } | null = null;
let setupCancelFailure: { status: number; code: string; message: string } | null = null;
let setupApplyFailure: { status: number; code: string; message: string } | null = null;
let setupFinishFailure: { status: number; code: string; message: string } | null = null;
let setupStartGate: Promise<void> | null = null;
let setupSessionGate: Promise<void> | null = null;
let setupApplyGate: Promise<void> | null = null;
let setupFinishGate: Promise<void> | null = null;
const setupRequests: string[] = [];
const setupStartBodies: any[] = [];
const setupSessionRequests: string[] = [];
const setupCancelRequests: string[] = [];
const setupApplyRequests: string[] = [];
const setupFinishRequests: string[] = [];
const healthPlan: string[] = [];
const healthRequests: string[] = [];
let reloadCalls = 0;
let savedReload: unknown;
const modelRequests: { path: string; method: string; body: unknown }[] = [];
let healthModels = ["fast", "reasoning"];
let modelFailure: string | null = null;
const sockets: string[] = [];
const copied: string[] = [];
let activeRuns: unknown[] = [];
let closedRuns: unknown[] = [];
let abortFailure: string | null = null;
let savedClipboard: PropertyDescriptor | undefined;
const route = (path: string): unknown => {
  if (path === "/api/boards") return { projects: [{ name: PROJECT, boards: [{ id: "build", frozen: false }, { id: "review", frozen: false }] }] };
  if (path.startsWith("/api/boards?")) {
    if (reloadedBoards) {
      const url = new URL(path, "http://localhost:8742");
      const project = url.searchParams.get("project") || PROJECT;
      const wanted = url.searchParams.get("board");
      const ids = reloadedBoards.project === project ? reloadedBoards.ids : [];
      const boards = ids.map((id) => ({ ...BOARD, id, frozen: false }));
      if (wanted) {
        const hit = boards.find((b) => b.id === wanted);
        return { seq: 1, projects: [{ name: project, boards: hit ? [hit] : boards.slice(0, 1) }] };
      }
      return { seq: 1, projects: [{ name: project, boards }] };
    }
    return { seq: 1, projects: [{ name: PROJECT, boards: [{ ...BOARD, frozen: false }] }] };
  }
  if (path === "/api/health") return { models: healthModels, agents: { slots: 1, held: 0, running: [] } };
  if (path === `/api/cards/${ID}`) return CARD;
  if (path === `/api/cards/${ID}/runs`) return { runs: closedRuns };
  if (path === `/api/cards/${ACTIVE}`) return activeCard;
  if (path === `/api/cards/${ACTIVE}/runs`) return { runs: activeRuns };
  if (path === `/api/cards/${CROSS}`) return crossCard;
  if (path === `/api/cards/${CROSS}/runs`) return { runs: [] };
  if (path.startsWith("/api/logs?run=log-run-1")) {
    return {
      format: "transcript",
      run: "log-run-1",
      step: "build",
      entries: [
        { at: "2026-12-24T04:02:01Z", kind: "thinking", text: "**looking** around" },
        {
          at: "2026-12-24T04:02:03Z",
          kind: "tool",
          call_id: "log-call-1",
          name: "bash",
          args: { command: "grep nope" },
          started_at: "2026-12-24T04:02:03Z",
          ended_at: "2026-12-24T04:02:04Z",
          result: "no match\n\nCommand exited with code 1",
          error: true,
        },
        { at: "2026-12-24T04:02:05Z", kind: "text", text: "Done." },
        { at: "2026-12-24T04:02:06Z", kind: "settled" },
      ],
    };
  }
  if (path.startsWith("/api/logs?run=log-text-1")) {
    return { format: "text", run: "log-text-1", step: "land", content: "landing card\n" };
  }
  if (path.startsWith("/api/session/tree")) {
    const dir = new URLSearchParams(path.split("?")[1] || "").get("path") || "";
    const trees: Record<string, unknown[]> = {
      "": [
        { name: "go.mod", path: "go.mod", kind: "file", size: 9, git: ".M", ignored: false },
        { name: "README.md", path: "README.md", kind: "file", size: 12, git: "", ignored: false },
        { name: "docs", path: "docs", kind: "dir", size: 0, git: "", ignored: false },
      ],
      docs: [
        { name: "README.md", path: "docs/README.md", kind: "file", size: 100, git: "", ignored: false },
        { name: "adr", path: "docs/adr", kind: "dir", size: 0, git: "", ignored: false },
        { name: "api", path: "docs/api", kind: "dir", size: 0, git: "", ignored: false },
      ],
      "docs/adr": [
        { name: "0009-project-sessions.md", path: "docs/adr/0009-project-sessions.md", kind: "file", size: 40, git: "", ignored: false },
      ],
      "docs/api": [
        { name: "README.md", path: "docs/api/README.md", kind: "file", size: 20, git: "", ignored: false },
      ],
    };
    return { entries: trees[dir] || [] };
  }
  if (path.startsWith("/api/session/status")) return { entries: [{ path: "go.mod", codes: ".M", renamed_from: "" }] };
  if (path.startsWith("/api/session/file")) {
    const filePath = new URLSearchParams(path.split("?")[1] || "").get("path");
    if (filePath === "README.md") {
      return {
        path: "README.md",
        size: 36,
        version: "v1",
        binary: false,
        truncated: false,
        content: "# Title\n\n[docs](docs/README.md)\n\n```mermaid\ngraph TD\n  A-->B\n```\n",
      };
    }
    if (filePath === "docs/README.md") {
      return {
        path: "docs/README.md",
        size: 100,
        version: "v1",
        binary: false,
        truncated: false,
        content:
          "# Docs Guide\n\n## Where the API is designed\n\n" +
          "[adr](adr/0009-project-sessions.md) [root](../README.md) [api](api/README.md) " +
          "[self heading](README.md#where-the-api-is-designed) " +
          "[adr heading](adr/0009-project-sessions.md#adr-9) " +
          "[api dir](api/) [external](https://example.com/a.md)\n",
      };
    }
    if (filePath === "docs/adr/0009-project-sessions.md") {
      return {
        path: "docs/adr/0009-project-sessions.md",
        size: 40,
        version: "v1",
        binary: false,
        truncated: false,
        content: "# ADR 9\n\n[ux](../ui-ux.md)\n",
      };
    }
    if (filePath === "docs/ui-ux.md") {
      return { path: "docs/ui-ux.md", size: 30, version: "v1", binary: false, truncated: false, content: "# UI UX\n" };
    }
    if (filePath === "docs/api/README.md") {
      return { path: "docs/api/README.md", size: 20, version: "v1", binary: false, truncated: false, content: "# API\n" };
    }
    return { path: "go.mod", size: 9, version: "v1", binary: false, truncated: false, content: "module x\n" };
  }
  if (path.startsWith("/api/session/diff")) return { content: "+module x", truncated: false };
  if (path.startsWith("/api/session")) return { project: PROJECT, live: false, files: [] };
  return null;
};

const live: FakeSocket[] = [];
class FakeSocket {
  onopen: (() => void) | null = null;
  onmessage: ((ev: { data: string }) => void) | null = null;
  onclose: (() => void) | null = null;
  path: string;
  url: string;
  constructor(url: string) {
    this.url = url;
    this.path = new URL(url).pathname;
    sockets.push(this.path);
    live.push(this);
  }
  push(msg: unknown) {
    this.onmessage?.({ data: JSON.stringify(msg) });
  }
  send() {}
  closed = false;
  close() { this.closed = true; }
}

type FakeEditorRecord = {
  container: HTMLElement;
  opts: any;
  mounted: HTMLElement;
  destroyCalls: number;
  controller: any;
};
const createdEditors: FakeEditorRecord[] = [];
let delayNextEditor = false;
let pendingEditor: { resolve: () => void } | null = null;
const fakeEditorChunk = {
  createEditor: (container: HTMLElement, opts: any) => {
    const mounted = document.createElement("div");
    mounted.className = "cm-editor";
    const content = document.createElement("div");
    content.className = "cm-content";
    content.textContent = opts.content;
    mounted.appendChild(content);
    container.appendChild(mounted);
    const record: FakeEditorRecord = { container, opts, mounted, destroyCalls: 0, controller: null };
    const controller = {
      getValue: () => content.textContent || "",
      setValue: (val: string) => { content.textContent = val; },
      setReadOnly: () => {},
      focus: () => {},
      destroy: () => {
        record.destroyCalls++;
        mounted.remove();
      },
      search: () => {},
    };
    record.controller = controller;
    createdEditors.push(record);
    if (delayNextEditor) {
      delayNextEditor = false;
      return new Promise((resolve) => {
        pendingEditor = { resolve: () => resolve(controller) };
      });
    }
    return controller;
  },
};

const saved = { fetch: globalThis.fetch, WebSocket: globalThis.WebSocket };
const boardSelectMeasureWidths = new Map<string, number>();
const savedGetBoundingClientRect = HTMLElement.prototype.getBoundingClientRect;
const boardSelectMeasureRect = function (this: HTMLElement) {
  if (this.classList?.contains("board-select-measure")) {
    const width = boardSelectMeasureWidths.get(this.textContent ?? "") ?? 0;
    return { width, left: 0, top: 0, right: width, bottom: 0, height: 0, x: 0, y: 0, toJSON: () => ({}) } as DOMRect;
  }
  return savedGetBoundingClientRect.call(this);
};
let initialBoardSelectWidth = "";
const settle = async () => {
  for (let i = 0; i < 5; i++) await new Promise((r) => setTimeout(r, 5));
};
const $ = (id: string) => document.getElementById(id)!;
const boardTrigger = () => $("board-select") as HTMLButtonElement;
const boardLabel = () => $("board-select").querySelector(".board-label")?.textContent ?? "";
const boardStatus = () => $("board-select").querySelector(".board-status")?.textContent ?? "";
const pickerRows = () => [...document.querySelectorAll("#board-popover .board-row-select")] as HTMLElement[];
const boardOptionTexts = () => [...document.querySelectorAll("#board-popover .board-row-select .board-row-label")].map((el) => el.textContent ?? "");
const chooseBoard = async (project: string, board: string) => {
  if ($("board-popover").hidden) boardTrigger().click();
  const row = pickerRows().find((r) => r.dataset.project === project && r.dataset.board === board);
  if (!row) throw new Error(`board row missing: ${project}/${board}`);
  row.click();
  await settle();
};
const selected = () => [...document.querySelectorAll("#tabstrip .tab-item")].filter((t) => t.getAttribute("aria-selected") === "true").map((t) => (t as HTMLElement).dataset.id);
const shown = () => ["chat-tab", "card-tab", "files-tab", "file-tab", "closed-tab", "report-view", "overview-view"].filter((id) => !$(id).hidden);
const clickTab = async (id: string) => {
  (document.querySelector(`#tabstrip .tab-item[data-id="${id}"]`) as HTMLElement).click();
  await settle();
};
const clickPaletteAction = async (query: string, id: string) => {
  document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
  const input = $("palette-input") as HTMLInputElement;
  input.value = query;
  input.dispatchEvent(new Event("input"));
  const row = document.querySelector(`#palette-list .palette-item[data-id="${id}"]`) as HTMLElement;
  row.click();
  await settle();
};
const closeTabById = async (id: string) => {
  (document.querySelector(`#tabstrip .tab-item[data-id="${id}"] .tab-close`) as HTMLElement).click();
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
  localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
  savedReload = Object.getOwnPropertyDescriptor(window.location, "reload")?.value;
  Object.defineProperty(window.location, "reload", {
    value: () => { reloadCalls++; },
    configurable: true,
  });
  globalThis.fetch = (async (input: string, init?: RequestInit) => {
    const path = new URL(input, "http://localhost:8742").pathname + (String(input).includes("?") ? `?${String(input).split("?")[1]}` : "");
    requests.push(path);
    if (path.startsWith("/api/boards?") && boardGate) {
      const gate = boardGate;
      boardGate = null;
      boardGateStarted?.();
      await gate;
    }
    if (path === "/api/overview") {
      overviewRequests.push(path);
      if (overviewBootFailure) {
        overviewBootFailure = false;
        return Response.json({ error: { code: "overview_failed", message: "overview offline" } }, { status: 500 });
      }
      return Response.json(overviewFixture());
    }
    if (path.startsWith("/api/report?")) {
      reportRequests.push(path);
      if (reportFailure) {
        return Response.json({ error: { code: "report_failed", message: reportFailure } }, { status: 500 });
      }
      const url = new URL(path, "http://localhost:8742");
      if (reportPayload) return Response.json(reportPayload(url));
      return Response.json({
        from: url.searchParams.get("from"),
        to: url.searchParams.get("to"),
        columns: ["build", "review", "closed"],
        markers: [],
        markers_error: "",
        cards: [],
      });
    }
    if (path === "/api/health") {
      healthRequests.push(path);
      const next = healthPlan.length ? healthPlan.shift() : "up";
      if (next === "down") {
        return Response.json({ error: { code: "health_down", message: "harness stopping" } }, { status: 503 });
      }
    }
    if (path === "/api/projects/setup" && init?.method === "POST") {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      setupRequests.push(`POST ${path}`);
      setupStartBodies.push(body);
      if (setupStartGate) await setupStartGate;
      if (setupStartFailure) {
        return Response.json({ error: { code: setupStartFailure.code, message: setupStartFailure.message } }, { status: setupStartFailure.status });
      }
      return Response.json(setupStartReply ? setupStartReply(body) : { id: "setup-1", state: "running" }, { status: 202 });
    }
    const setupMatch = path.match(/^\/api\/projects\/setup\/([^/]+)(?:\/(apply|finish))?$/);
    if (setupMatch) {
      const id = decodeURIComponent(setupMatch[1]);
      const op = setupMatch[2] || "";
      if (!op && init?.method === "GET") {
        setupRequests.push(`GET ${path}`);
        setupSessionRequests.push(id);
        if (setupSessionGate) await setupSessionGate;
        if (setupSessionFailure) {
          return Response.json({ error: { code: setupSessionFailure.code, message: setupSessionFailure.message } }, { status: setupSessionFailure.status });
        }
        if (setupSessionPlan.length) return Response.json(setupSessionPlan.shift());
        return Response.json(setupSessionReply ? setupSessionReply(id) : { id, state: "running" });
      }
      if (!op && init?.method === "DELETE") {
        setupRequests.push(`DELETE ${path}`);
        setupCancelRequests.push(id);
        if (setupCancelFailure) {
          return Response.json({ error: { code: setupCancelFailure.code, message: setupCancelFailure.message } }, { status: setupCancelFailure.status });
        }
        return new Response(null, { status: 204 });
      }
      if (op === "apply" && init?.method === "POST") {
        setupRequests.push(`POST ${path}`);
        setupApplyRequests.push(id);
        if (setupApplyGate) await setupApplyGate;
        if (setupApplyFailure) {
          return Response.json({ error: { code: setupApplyFailure.code, message: setupApplyFailure.message } }, { status: setupApplyFailure.status });
        }
        return Response.json(
          setupApplyReply
            ? setupApplyReply(id)
            : {
                branch: `harness-setup-${id}`,
                commit: "abc123",
                compare_url: `https://github.com/acme/tools/compare/main...harness-setup-${id}?expand=1`,
              },
        );
      }
      if (op === "finish" && init?.method === "POST") {
        setupRequests.push(`POST ${path}`);
        setupFinishRequests.push(id);
        if (setupFinishGate) await setupFinishGate;
        if (setupFinishFailure) {
          return Response.json({ error: { code: setupFinishFailure.code, message: setupFinishFailure.message } }, { status: setupFinishFailure.status });
        }
        return Response.json(setupFinishReply ? setupFinishReply(id) : { name: "acme/setup", boards: ["build", "review"] });
      }
    }
    if (path === "/api/projects/inspect" && init?.method === "POST") {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      inspectRequests.push(body.url);
      if (inspectGate) await inspectGate;
      if (inspectFailure) {
        return Response.json({ error: { code: inspectFailure.code, message: inspectFailure.message } }, { status: inspectFailure.status });
      }
      const url = String(body.url ?? "");
      const name = url.replace(/^https:\/\/github\.com\//, "").replace(/\.git$/, "").replace(/\/$/, "");
      return Response.json(
        inspectPayload
          ? inspectPayload(url)
          : { url, name, registered: false, main: true, harness: "valid", errors: [] },
      );
    }
    if (path === "/api/projects" && init?.method === "POST") {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      addRequests.push(body.url);
      if (addGate) await addGate;
      if (addFailure) {
        return Response.json({ error: { code: addFailure.code, message: addFailure.message } }, { status: addFailure.status });
      }
      const url = String(body.url ?? "");
      const name = url.replace(/^https:\/\/github\.com\//, "").replace(/\.git$/, "").replace(/\/$/, "");
      return Response.json(addPayload ? addPayload(url) : { name, boards: ["build", "review"] });
    }
    if (path.startsWith("/api/projects/refresh?")) {
      refreshRequests.push(`${init?.method || "GET"} ${path}`);
      if (init?.method !== "POST") return Response.json({ error: { code: "bad_method", message: "POST required" } }, { status: 405 });
      if (refreshFailure) {
        return Response.json({ error: { code: "git_failed", message: refreshFailure } }, { status: 502 });
      }
      return new Response(null, { status: 204 });
    }
    if (path === "/api/system/restart") {
      restartRequests.push(`${init?.method || "GET"} ${path}`);
      if (init?.method !== "POST") return Response.json({ error: { code: "bad_method", message: "POST required" } }, { status: 405 });
      if (restartFailure) {
        return Response.json({ error: { code: "restart_in_progress", message: restartFailure } }, { status: 409 });
      }
      return Response.json({ status: "restarting", log: "/tmp/restart.log" }, { status: 202 });
    }
    if ((path === "/api/boards/freeze" || path === "/api/boards/resume") && init?.method === "POST") {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      freezeRequests.push({ path, body });
      if (freezeGate) await freezeGate;
      if (freezeFailure) {
        return Response.json({ error: { code: freezeFailure.code, message: freezeFailure.message } }, { status: freezeFailure.status });
      }
      if (freezeReply) return Response.json(freezeReply(body, path));
      const frozen = path.endsWith("/freeze");
      const updates =
        body.project && body.board
          ? [{ project: body.project, board: body.board, frozen }]
          : [
              { project: PROJECT, board: "build", frozen },
              { project: PROJECT, board: "review", frozen },
            ];
      return Response.json({ boards: updates });
    }
    if (abortFailure && path.startsWith("/api/session/abort")) {
      return Response.json({ error: { code: "abort_failed", message: abortFailure } }, { status: 500 });
    }
    if (treeFailureDir !== null && path.startsWith("/api/session/tree")) {
      const dir = new URLSearchParams(path.split("?")[1] || "").get("path") || "";
      if (dir === treeFailureDir) {
        return Response.json({ error: { code: "tree_failed", message: "tree offline" } }, { status: 500 });
      }
    }
    if (path === `/api/cards/${ACTIVE}`) {
      if (cardGate) await cardGate;
      if (cardFailure) {
        return Response.json({ error: { code: "card_failed", message: cardFailure } }, { status: 500 });
      }
    }
    if (path === `/api/cards/${CROSS}`) {
      if (crossCardGate) await crossCardGate;
      if (crossCardFailure) {
        return Response.json({ error: { code: "card_failed", message: crossCardFailure } }, { status: 500 });
      }
    }
    if (init?.method === "PUT" && path === `/api/cards/${ACTIVE}/content`) {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      saveRequests.push(body);
      if (saveReply) return Response.json({ error: saveReply.error }, { status: saveReply.status });
      return Response.json(activeCard);
    }
    if (init?.method === "PUT" && path.startsWith("/api/session/model?")) {
      const body = init.body ? JSON.parse(String(init.body)) : {};
      modelRequests.push({ path, method: init.method, body });
      if (modelFailure) {
        return Response.json({ error: { code: "model_failed", message: modelFailure } }, { status: 500 });
      }
      return Response.json({
        project: PROJECT,
        live: true,
        busy: false,
        model: body.model,
        branch: "main",
        dirty: 0,
        files: [],
      });
    }
    const body = route(path);
    return body === null ? new Response("not found", { status: 404 }) : Response.json(body);
  }) as typeof fetch;
  (globalThis as any).WebSocket = FakeSocket;
  savedClipboard = Object.getOwnPropertyDescriptor(globalThis.navigator, "clipboard");
  Object.defineProperty(globalThis.navigator, "clipboard", {
    value: { writeText: async (t: string) => { copied.push(t); } },
    configurable: true,
  });
  mock.module(new URL("/editor.js", location.href).href, () => ({ default: fakeEditorChunk }));
  const bootSelect = $("board-select") as HTMLButtonElement;
  bootSelect.style.padding = "4px 6px";
  bootSelect.style.border = "1px solid black";
  boardSelectMeasureWidths.set(`${PROJECT} · build`, 260);
  boardSelectMeasureWidths.set(`${PROJECT} · review`, 250);
  HTMLElement.prototype.getBoundingClientRect = boardSelectMeasureRect as typeof HTMLElement.prototype.getBoundingClientRect;
  await import("../src/main.js");
  await settle();
  initialBoardSelectWidth = ($("board-select") as HTMLButtonElement).style.width;
  HTMLElement.prototype.getBoundingClientRect = savedGetBoundingClientRect;
  boardSelectMeasureWidths.clear();
});

afterAll(() => {
  HTMLElement.prototype.getBoundingClientRect = savedGetBoundingClientRect;
  if (savedReload !== undefined) {
    Object.defineProperty(window.location, "reload", { value: savedReload, configurable: true });
  }
  globalThis.fetch = saved.fetch;
  globalThis.WebSocket = saved.WebSocket;
  if (savedClipboard) Object.defineProperty(globalThis.navigator, "clipboard", savedClipboard);
  else delete (globalThis.navigator as any).clipboard;
  document.body.innerHTML = "";
  localStorage.clear();
});

describe("project panel wiring", () => {
  test("a saved open panel with no active tab reopens on Chat", () => {
    expect($("panel").hidden).toBe(false);
    expect($("board").classList.contains("compact")).toBe(false);
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
  });

  test("the strip shows Chat, Closed and Files pinned with no saved files id", () => {
    expect(requests.filter((r) => r.startsWith("/api/session/tree"))).toHaveLength(0);
    const items = [...document.querySelectorAll("#tabstrip .tab-item")] as HTMLElement[];
    expect(items.map((t) => t.dataset.id)).toEqual(["chat", "closed", "files"]);
    const files = items.find((t) => t.dataset.id === "files")!;
    expect(files.classList.contains("pinned")).toBe(true);
    expect(files.querySelector(".tab-close")).toBeNull();
    expect(files.getAttribute("draggable")).toBe("false");
  });

  test("the session stream is opened once", () => {
    expect(sockets.filter((p) => p === "/ws/session")).toHaveLength(1);
  });

  test("the session stream connects with the active project and board", () => {
    const ws = live.filter((s) => s.path === "/ws/session").at(-1)!;
    const url = new URL(ws.url);
    expect(url.pathname).toBe("/ws/session");
    expect(url.searchParams.get("project")).toBe(PROJECT);
    expect(url.searchParams.get("board")).toBe("build");
    expect(ws.url).toContain("project=acme%2Ftools&board=build");
  });

  test("the board renders cards inside #board-canvas while #board stays the scroll container", () => {
    expect($("board").querySelector(":scope > #board-sizer")).not.toBeNull();
    expect($("board-sizer").querySelector(":scope > #board-canvas")).not.toBeNull();
    expect($("board").querySelector(":scope > #board-canvas")).toBeNull();
    expect($("board-canvas").querySelectorAll(".card").length).toBe(1);
    expect($("board-canvas").querySelector(`.card[data-id="${ID}"]`)).toBeNull();
    expect($("board").querySelector(":scope > .card")).toBeNull();
  });

  test("Chat renders the stream's wire entries and starts over on reconnect", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const status = { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] };
    ws.push({ type: "status", ts: "2026-12-24T04:02:00Z", data: status });
    ws.push({ type: "entry", ts: "2026-12-24T04:02:00Z", data: { entry: { at: "2026-12-24T04:01:00Z", kind: "user", text: "old" }, truncated: true } });
    ws.push({ type: "entry", ts: "2026-12-24T04:02:01Z", data: { entry: { at: "2026-12-24T04:02:01Z", kind: "text", text: "Hello from Pi" } } });
    await settle();
    expect($("chat-conn").textContent).toBe("busy");
    expect($("chat-transcript").textContent).toContain("Hello from Pi");
    const rows = $("chat-transcript").children;
    expect(rows).toHaveLength(2);
    expect(rows[0].classList.contains("chat-truncated")).toBe(true);
    expect(rows[1].classList.contains("turn")).toBe(true);
    expect(rows[1].querySelector(".chat-user")!.textContent).toContain("old");

    ws.onopen?.();
    ws.push({ type: "entry", ts: "2026-12-24T04:02:01Z", data: { entry: { at: "2026-12-24T04:02:01Z", kind: "text", text: "Hello from Pi" } } });
    await settle();
    expect($("chat-transcript").textContent!.match(/Hello from Pi/g)).toHaveLength(1);
  });

  test("Chat keeps one replay notice and truncated tool rows in their turns across filter toggles", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const status = { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] };
    ws.push({ type: "status", ts: "2026-12-24T04:04:00Z", data: status });
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:04:00Z",
      data: { entry: { at: "2026-12-24T04:04:00Z", kind: "thinking", text: "replayed thought" }, truncated: true },
    });
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:04:01Z",
      data: {
        entry: {
          at: "2026-12-24T04:04:01Z",
          kind: "tool",
          call_id: "capped-call-1",
          name: "bash",
          args: { command: "cat big.log" },
          started_at: "2026-12-24T04:04:01Z",
        },
      },
    });
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:04:02Z",
      data: {
        entry: {
          at: "2026-12-24T04:04:02Z",
          kind: "tool",
          call_id: "capped-call-1",
          name: "bash",
          ended_at: "2026-12-24T04:04:02Z",
          result: "capped output",
          truncated: true,
          error: false,
        },
      },
    });
    await settle();

    const transcript = $("chat-transcript");
    const notices = () => transcript.querySelectorAll(":scope > .chat-truncated");
    const firstIsNotice = () => transcript.firstElementChild!.classList.contains("chat-truncated");
    const turn = () => transcript.querySelector(":scope > .entry.turn")!;
    expect(notices()).toHaveLength(1);
    expect(firstIsNotice()).toBe(true);
    expect(turn().querySelector(".tool-group-label")!.textContent).toBe("Ran 1 command");
    expect(turn().querySelector(".tool-result")!.textContent).toContain("Result truncated.");

    const thinking = $("chat-thinking") as HTMLInputElement;
    const toolResults = $("chat-tool-results") as HTMLInputElement;
    thinking.checked = false;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(notices()).toHaveLength(1);
    expect(firstIsNotice()).toBe(true);
    expect(turn().textContent).not.toContain("replayed thought");
    expect(turn().querySelector(".tool-group-label")!.textContent).toBe("Ran 1 command");
    thinking.checked = true;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(notices()).toHaveLength(1);
    expect(firstIsNotice()).toBe(true);
    expect(turn().textContent).toContain("replayed thought");

    toolResults.checked = false;
    toolResults.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(notices()).toHaveLength(1);
    expect(firstIsNotice()).toBe(true);
    expect(turn().querySelector(".tool-group-label")!.textContent).toBe("Ran 1 command");
    expect(turn().textContent).not.toContain("Result truncated.");
    toolResults.checked = true;
    toolResults.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(notices()).toHaveLength(1);
    expect(firstIsNotice()).toBe(true);
    expect(turn().querySelector(".tool-result")!.textContent).toContain("Result truncated.");
  });

  test("long thoughts render expanded in Chat and collapse to an explicit Show more", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:02:02Z",
      data: {
        entry: {
          at: "2026-12-24T04:02:02Z",
          kind: "thinking",
          text: "**first** line\nsecond line\nthird line\nfourth line",
        },
      },
    });
    await settle();
    const bubble = $("chat-transcript").querySelector(".thought-body")!;
    expect(bubble.className).toBe("thought-body prose");
    const toggle = $("chat-transcript").querySelector(".thought-toggle") as HTMLButtonElement;
    expect(toggle.textContent).toBe("Show less");
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
    expect(toggle.getAttribute("data-fold-key")).toBe("thought:thinking:2026-12-24T04:02:02Z#0");
    expect(bubble.innerHTML).toContain("<strong>first</strong>");

    toggle.click();
    expect(bubble.className).toBe("thought-body prose clamped");
    expect(toggle.textContent).toBe("Show more");
    expect(toggle.getAttribute("aria-expanded")).toBe("false");

    toggle.click();
    expect(bubble.className).toBe("thought-body prose");
    expect(toggle.textContent).toBe("Show less");
    expect(toggle.getAttribute("aria-expanded")).toBe("true");
  });

  test("a user-collapsed thought stays collapsed across live Chat repaints", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const at = "2026-12-24T04:20:00Z";
    ws.push({ type: "status", ts: at, data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: at, data: { entry: { at, kind: "user", text: "watch this", mode: "prompt" } } });
    ws.push({
      type: "entry",
      ts: at,
      data: {
        entry: {
          at: "2026-12-24T04:20:01Z",
          kind: "thinking",
          text: "line one\nline two\nline three\nline four",
        },
      },
    });
    ws.push({ type: "entry", ts: at, data: { entry: { at: "2026-12-24T04:20:02Z", kind: "tool", call_id: "chat-fold-1", name: "bash", args: { command: "ls" }, started_at: "2026-12-24T04:20:02Z" } } });
    ws.push({ type: "entry", ts: at, data: { entry: { at: "2026-12-24T04:20:03Z", kind: "tool", call_id: "chat-fold-1", name: "bash", ended_at: "2026-12-24T04:20:03Z", result: "ok", error: false } } });
    ws.push({ type: "entry", ts: at, data: { entry: { at: "2026-12-24T04:20:04Z", kind: "text", text: "streaming" } } });
    await settle();

    let turn = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    const oldTurn = turn;
    const toggle = () => turn.querySelector(".thought-toggle") as HTMLButtonElement;
    expect(toggle().textContent).toBe("Show less");
    toggle().click();
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(toggle().textContent).toBe("Show more");
    const liveSteps = turn.querySelector(".turn-live-steps") as HTMLDetailsElement;
    expect(liveSteps.open).toBe(false);
    liveSteps.open = true;
    const group = turn.querySelector("details.tool-group") as HTMLDetailsElement;
    group.open = true;
    const result = turn.querySelector("details.tool-result") as HTMLDetailsElement;
    result.open = true;

    ws.push({ type: "entry", ts: at, data: { entry: { at: "2026-12-24T04:20:05Z", kind: "text", text: "more streaming" } } });
    await settle();
    turn = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn).not.toBe(oldTurn);
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(toggle().textContent).toBe("Show more");
    expect(toggle().getAttribute("aria-expanded")).toBe("false");
    expect(toggle().getAttribute("data-fold-key")).toBe("thought:thinking:2026-12-24T04:20:01Z#0");
    expect((turn.querySelector(".turn-live-steps") as HTMLDetailsElement).open).toBe(true);
    expect((turn.querySelector("details.tool-group") as HTMLDetailsElement).open).toBe(true);
    expect((turn.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);

    const thinking = $("chat-thinking") as HTMLInputElement;
    thinking.checked = false;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect($("chat-transcript").querySelector(".thought")).toBeNull();
    expect(($("chat-transcript").querySelector(".turn-live-steps") as HTMLDetailsElement).open).toBe(true);
    thinking.checked = true;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    turn = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(toggle().textContent).toBe("Show more");
    expect((turn.querySelector(".turn-live-steps") as HTMLDetailsElement).open).toBe(true);
    expect((turn.querySelector("details.tool-group") as HTMLDetailsElement).open).toBe(true);
    expect((turn.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);
  });

  test("a tool result's Copy button writes the raw output and shows the notice in Chat", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:02:03Z",
      data: {
        entry: {
          at: "2026-12-24T04:02:03Z",
          kind: "tool",
          call_id: "chat-copy-1",
          name: "bash",
          args: { command: "grep nope" },
          started_at: "2026-12-24T04:02:03Z",
          ended_at: "2026-12-24T04:02:04Z",
          result: "no match\n\nCommand exited with code 1",
          error: true,
        },
      },
    });
    await settle();
    const row = $("chat-transcript").querySelector(".entry.tool")!;
    expect(row.className).toContain("exited");
    expect(row.querySelector(".tool-state.exit")!.textContent).toBe("exit 1");
    copied.length = 0;
    (row.querySelector("[data-copy-output]") as HTMLButtonElement).click();
    await settle();
    expect(copied).toEqual(["no match\n\nCommand exited with code 1"]);
    expect($("notice").textContent).toBe("Copied.");
    expect($("notice").hidden).toBe(false);
  });

  test("a card's Log tab renders the exit tag and copies the raw output", async () => {
    activeRuns = [
      {
        id: "log-run-1",
        column: "build",
        step: "build",
        attempt: 1,
        started_at: "2026-12-24T04:02:00Z",
        ended_at: "2026-12-24T04:02:10Z",
        outcome: "ok",
      },
    ];
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    const log = $("d-log");
    expect(log.querySelector(".tool-state.exit")!.textContent).toBe("exit 1");
    expect(log.textContent).toContain("no match");
    copied.length = 0;
    (log.querySelector("[data-copy-output]") as HTMLButtonElement).click();
    await settle();
    expect(copied).toEqual(["no match\n\nCommand exited with code 1"]);
    expect($("notice").textContent).toBe("Copied.");
    activeRuns = [];
    await clickTab("chat");
  });

  test("the Log toggle switches between Timeline and Summary and persists the view", async () => {
    activeRuns = [
      {
        id: "log-run-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:02:00Z",
        ended_at: "2026-12-24T04:02:10Z",
        outcome: "ok",
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    const view = $("log-view");
    const log = $("d-log");
    expect(localStorage.getItem("harness:log-view")).toBeNull();
    expect(view.hidden).toBe(false);
    expect(view.querySelector('[data-log-view="timeline"]')!.getAttribute("aria-pressed")).toBe("true");
    expect(view.querySelector('[data-log-view="summary"]')!.getAttribute("aria-pressed")).toBe("false");
    expect(log.querySelectorAll(".gutter").length).toBeGreaterThan(0);
    expect(log.querySelector(".entry.turn")).toBeNull();

    (view.querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();
    expect(localStorage.getItem("harness:log-view")).toBe("summary");
    expect($("log-view").querySelector('[data-log-view="summary"]')!.getAttribute("aria-pressed")).toBe("true");
    const turn = $("d-log").querySelector(".entry.turn") as HTMLElement;
    expect(turn).not.toBeNull();
    expect(turn.querySelector(".chat-user")).toBeNull();
    expect(turn.querySelector(".turn-model")!.textContent).toBe("reasoning");
    expect(turn.querySelector(".turn-time")).not.toBeNull();
    expect(turn.querySelector(".turn-duration")).not.toBeNull();
    expect(turn.querySelector(".turn-outcome")!.textContent).toBe("ok");
    expect(turn.querySelector(".turn-outcome")!.parentElement!.querySelector(".run-state.ok")).not.toBeNull();
    const work = turn.querySelector("details[data-turn-work]") as HTMLDetailsElement;
    expect(work.open).toBe(false);
    expect(turn.querySelector(".turn-summary")!.textContent).toContain("Worked through");
    expect(turn.querySelector(".gutter")).toBeNull();
    expect(turn.querySelector(".turn-answer")!.textContent).toContain("Done.");
    expect(turn.querySelector(".turn-reply")!.children[0].className).toBe("turn-head");
    expect(turn.querySelector(".answer-copy")).toBeNull();
    work.open = true;
    expect(work.querySelector(".thought-body")!.textContent).toContain("looking");
    expect(work.querySelector(".tool-name")!.textContent).toBe("Ran");
    expect(work.querySelector(".entry.tool")!.textContent).toContain("grep nope");

    const thinking = $("log-thinking") as HTMLInputElement;
    thinking.checked = false;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect($("d-log").querySelector(".thought")).toBeNull();
    expect(localStorage.getItem("harness:log-view")).toBe("summary");
    expect(($("d-log").querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);
    thinking.checked = true;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect($("d-log").querySelector(".thought-body")!.textContent).toContain("looking");

    ($("log-view").querySelector('[data-log-view="timeline"]') as HTMLButtonElement).click();
    await settle();
    expect(localStorage.getItem("harness:log-view")).toBe("timeline");
    expect($("log-view").querySelector('[data-log-view="timeline"]')!.getAttribute("aria-pressed")).toBe("true");
    expect($("d-log").querySelector(".gutter")).not.toBeNull();
    expect($("d-log").querySelector(".entry.turn")).toBeNull();
    await clickTab("chat");
  });

  test("a second card reuses the persisted Log view", async () => {
    activeRuns = [
      {
        id: "log-run-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:02:00Z",
        ended_at: "2026-12-24T04:02:10Z",
        outcome: "ok",
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    ($("log-view").querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();
    expect(localStorage.getItem("harness:log-view")).toBe("summary");
    await closeTabById(ACTIVE);

    closedRuns = [
      {
        id: "log-run-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:02:00Z",
        ended_at: "2026-12-24T04:02:10Z",
        outcome: "ok",
      },
    ];
    await clickTab("closed");
    ($("closed-tab").querySelector(`.card[data-id="${ID}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    expect($("log-view").hidden).toBe(false);
    expect($("log-view").querySelector('[data-log-view="summary"]')!.getAttribute("aria-pressed")).toBe("true");
    expect($("d-log").querySelector(".entry.turn")).not.toBeNull();

    ($("log-view").querySelector('[data-log-view="timeline"]') as HTMLButtonElement).click();
    await settle();
    expect(localStorage.getItem("harness:log-view")).toBe("timeline");
    expect($("d-log").querySelector(".gutter")).not.toBeNull();
    closedRuns = [];
    activeRuns = [];
    await closeTabById(ID);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    await clickTab("chat");
  });

  test("Summary follows a live run as entries stream and its elapsed ticks", async () => {
    activeRuns = [
      {
        id: "log-live-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:00:00Z",
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    const ws = live.filter((s) => s.path === "/ws/logs").at(-1)!;
    const entry = (at: string, value: Record<string, unknown>) =>
      ws.push({ type: "transcript", ts: at, data: { run: "log-live-1", entry: { at, ...value } } });

    entry("2026-12-24T04:00:01Z", { kind: "thinking", text: "plan the stream" });
    await settle();
    expect($("d-log").querySelector(".entry.thinking")).not.toBeNull();
    expect($("d-log").querySelector(".gutter")).not.toBeNull();

    ($("log-view").querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();
    let turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn).not.toBeNull();
    expect(turn.querySelector(".turn-live-activity")!.textContent).toBe("Thinking");
    const elapsed = turn.querySelector(".turn-live-elapsed") as HTMLElement;
    expect(elapsed).not.toBeNull();
    expect(turn.querySelector(".turn-live-steps")).not.toBeNull();
    expect(turn.querySelector(".turn-answer")).toBeNull();
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);

    entry("2026-12-24T04:00:02Z", {
      kind: "tool",
      call_id: "live-log-1",
      name: "bash",
      args: { command: "go test ./..." },
      started_at: "2026-12-24T04:00:02Z",
    });
    await settle();
    turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn.querySelector(".turn-live-activity")!.textContent).toBe("Running go test ./...");
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);

    entry("2026-12-24T04:00:03Z", { kind: "text", text: "partial **answer**" });
    await settle();
    turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn.querySelector(".turn-answer.streaming")!.textContent).toContain("partial answer");
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);
    expect(turn.querySelector(".tool-name")!.textContent).toBe("Ran");

    elapsed.textContent = "stale";
    await new Promise((r) => setTimeout(r, 1100));
    expect($("d-log").querySelector(".turn-live-elapsed")!.textContent).not.toBe("stale");
    expect($("d-log").querySelectorAll(".entry.turn.live")).toHaveLength(1);

    entry("2026-12-24T04:00:04Z", {
      kind: "tool",
      call_id: "live-log-1",
      name: "bash",
      args: { command: "go test ./..." },
      started_at: "2026-12-24T04:00:02Z",
      ended_at: "2026-12-24T04:00:04Z",
      result: "ok",
      error: false,
    });
    await settle();
    turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn.querySelector(".tool-state.ok")).not.toBeNull();
    expect(turn.querySelector(".turn-live-activity")!.textContent).toBe("Thinking");

    const logEl = $("d-log");
    for (const [key, value] of Object.entries({ scrollHeight: 1000, clientHeight: 200 })) {
      Object.defineProperty(logEl, key, { value, configurable: true });
    }
    logEl.scrollTop = 0;
    logEl.dispatchEvent(new Event("scroll"));
    expect($("log-jump").hidden).toBe(false);
    ($("log-jump") as HTMLElement).click();
    expect($("log-follow").getAttribute("aria-pressed")).toBe("true");
    expect(logEl.scrollTop).toBe(1000);
    expect($("log-jump").hidden).toBe(true);
    logEl.scrollTop = 0;
    logEl.dispatchEvent(new Event("scroll"));
    expect($("log-jump").hidden).toBe(false);
    ($("log-follow") as HTMLElement).click();
    expect(logEl.scrollTop).toBe(1000);
    logEl.scrollTop = 0;
    entry("2026-12-24T04:00:05Z", { kind: "text", text: "followed line" });
    await settle();
    expect(logEl.scrollTop).toBe(1000);

    activeRuns = [
      {
        id: "log-live-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:00:00Z",
        ended_at: "2026-12-24T04:00:10Z",
        outcome: "ok",
      },
    ];
    ws.push({ type: "end", ts: "2026-12-24T04:00:10Z", data: { run: "log-live-1", outcome: "ok" } });
    await settle();
    turn = $("d-log").querySelector(".entry.turn") as HTMLElement;
    expect(turn.className).not.toContain("live");
    expect(turn.querySelector(".turn-outcome")!.textContent).toBe("ok");
    expect(turn.querySelector(".turn-duration")).not.toBeNull();
    expect(turn.querySelector(".turn-live-activity")).toBeNull();
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);

    ($("log-view").querySelector('[data-log-view="timeline"]') as HTMLButtonElement).click();
    await settle();
    expect($("d-log").querySelector(".gutter")).not.toBeNull();
    expect($("d-log").querySelector(".tool-state.ok")).not.toBeNull();
    expect($("d-log").querySelector(".entry.turn")).toBeNull();
    entry("2026-12-24T04:00:06Z", { kind: "thinking", text: "after the tool" });
    await settle();
    expect($("d-log").querySelectorAll(".entry.thinking")).toHaveLength(2);
    delete (logEl as any).scrollHeight;
    delete (logEl as any).clientHeight;
    activeRuns = [];
    await clickTab("chat");
  });

  test("opens the live Summary work fold so streaming reasoning is visible", async () => {
    activeRuns = [
      {
        id: "log-live-open-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:10:00Z",
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    const ws = live.filter((s) => s.path === "/ws/logs").at(-1)!;
    const entry = (at: string, value: Record<string, unknown>) =>
      ws.push({ type: "transcript", ts: at, data: { run: "log-live-open-1", entry: { at, ...value } } });

    entry("2026-12-24T04:10:01Z", { kind: "thinking", text: "reasoning line one\nreasoning line two\nreasoning line three\nreasoning line four" });
    entry("2026-12-24T04:10:02Z", { kind: "text", text: "streaming answer" });
    await settle();
    ($("log-view").querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();

    let turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn).not.toBeNull();
    expect(turn.querySelector(".turn-live-activity")!.textContent).toBe("Thinking");
    expect(turn.querySelector(".turn-live-elapsed")).not.toBeNull();
    const work = turn.querySelector("details[data-turn-work]") as HTMLDetailsElement;
    expect(work.open).toBe(true);
    const thought = turn.querySelector(".thought-body")!;
    expect(thought.className).toBe("thought-body prose");
    expect(thought.textContent).toContain("reasoning line one");
    expect(turn.querySelector(".thought-toggle")!.textContent).toBe("Show less");

    work.open = false;
    entry("2026-12-24T04:10:03Z", { kind: "thinking", text: "more reasoning" });
    await settle();
    turn = $("d-log").querySelector(".entry.turn.live") as HTMLElement;
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(false);
    expect(turn.querySelector(".thought-body")!.textContent).toContain("reasoning line one");

    activeRuns = [];
    await clickTab("chat");
  });

  test("a collapsed Log thought and open work fold survive live repaints, filters and view toggles", async () => {
    activeRuns = [
      {
        id: "log-fold-1",
        column: "build",
        step: "build",
        attempt: 1,
        model: "reasoning",
        started_at: "2026-12-24T04:30:00Z",
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    const ws = live.filter((s) => s.path === "/ws/logs").at(-1)!;
    const entry = (at: string, value: Record<string, unknown>) =>
      ws.push({ type: "transcript", ts: at, data: { run: "log-fold-1", entry: { at, ...value } } });

    entry("2026-12-24T04:30:01Z", { kind: "thinking", text: "line one\nline two\nline three\nline four" });
    entry("2026-12-24T04:30:02Z", { kind: "tool", call_id: "log-fold-tool", name: "bash", args: { command: "go test" }, started_at: "2026-12-24T04:30:02Z" });
    entry("2026-12-24T04:30:03Z", { kind: "tool", call_id: "log-fold-tool", name: "bash", ended_at: "2026-12-24T04:30:03Z", result: "ok", error: false });
    await settle();

    const log = $("d-log");
    const thought = () => log.querySelector(".thought-toggle") as HTMLButtonElement;
    expect(log.querySelector(".thought-body")!.className).toBe("thought-body prose");
    thought().click();
    expect(log.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(thought().textContent).toBe("Show more");
    const timelineResult = log.querySelector("details.tool-result") as HTMLDetailsElement;
    expect(timelineResult.open).toBe(false);
    timelineResult.open = true;

    ($("log-view").querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();
    let turn = log.querySelector(".entry.turn.live") as HTMLElement;
    expect(turn).not.toBeNull();
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(turn.querySelector(".thought-toggle")!.textContent).toBe("Show more");
    expect((turn.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);
    const work = turn.querySelector("details[data-turn-work]") as HTMLDetailsElement;
    work.open = true;

    entry("2026-12-24T04:30:04Z", { kind: "thinking", text: "another thought" });
    entry("2026-12-24T04:30:05Z", { kind: "text", text: "still going" });
    await settle();
    turn = log.querySelector(".entry.turn.live") as HTMLElement;
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);
    expect((turn.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);

    const thinking = $("log-thinking") as HTMLInputElement;
    thinking.checked = false;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(log.querySelector(".thought")).toBeNull();
    expect((log.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);
    expect((log.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);
    thinking.checked = true;
    thinking.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    expect(log.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect((log.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);

    ($("log-view").querySelector('[data-log-view="timeline"]') as HTMLButtonElement).click();
    await settle();
    expect(log.querySelector(".entry.turn")).toBeNull();
    expect(log.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect(log.querySelector(".thought-toggle")!.textContent).toBe("Show more");
    expect((log.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);

    entry("2026-12-24T04:30:06Z", { kind: "thinking", text: "third thought" });
    await settle();
    expect(log.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect((log.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);

    ($("log-view").querySelector('[data-log-view="summary"]') as HTMLButtonElement).click();
    await settle();
    turn = log.querySelector(".entry.turn.live") as HTMLElement;
    expect((turn.querySelector("details[data-turn-work]") as HTMLDetailsElement).open).toBe(true);
    expect(turn.querySelector(".thought-body")!.className).toBe("thought-body prose clamped");
    expect((turn.querySelector("details.tool-result") as HTMLDetailsElement).open).toBe(true);

    activeRuns = [];
    await clickTab("chat");
  });

  test("terminal command and land runs hide the Log toggle", async () => {
    activeRuns = [
      {
        id: "log-text-1",
        column: "land",
        step: "land",
        attempt: 1,
        started_at: "2026-12-24T04:02:00Z",
        ended_at: "2026-12-24T04:02:10Z",
        outcome: "ok",
        exit_code: 0,
      },
    ];
    await closeTabById(ACTIVE);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="log"]') as HTMLElement).click();
    await settle();
    expect($("d-log").className).toBe("log-body terminal");
    expect($("d-log").textContent).toContain("landing card");
    expect($("log-view").hidden).toBe(true);
    expect($("log-view").innerHTML).toBe("");
    expect((($("log-thinking") as HTMLElement).closest(".log-filter") as HTMLElement).hidden).toBe(true);
    activeRuns = [];
    await clickTab("chat");
  });

  test("Chat renders operator messages only from the stream", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    const bubbles = () => $("chat-transcript").querySelectorAll(".chat-user");
    const before = bubbles().length;
    const input = $("chat-input") as HTMLTextAreaElement;
    input.value = "hello operator";
    $("chat-send").click();
    await settle();
    // Sending does not append locally: the bubble waits for the streamed entry.
    expect(input.value).toBe("");
    expect(bubbles().length).toBe(before);
    ws.push({ type: "entry", ts: "2026-12-24T04:03:00Z", data: { entry: { at: "2026-12-24T04:03:00Z", kind: "user", text: "hello operator", mode: "prompt" } } });
    await settle();
    expect(bubbles().length).toBe(before + 1);
    expect(bubbles()[before].textContent).toContain("hello operator");
    // A reconnect replays the same entry and still renders it once.
    ws.onopen?.();
    ws.push({ type: "entry", ts: "2026-12-24T04:03:01Z", data: { entry: { at: "2026-12-24T04:03:01Z", kind: "user", text: "hello operator", mode: "prompt" } } });
    await settle();
    expect(bubbles().length).toBe(1);
    expect(bubbles()[0].textContent).toContain("hello operator");
  });

  test("streamed entries append turns incrementally and fold settled work", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    ws.push({ type: "status", ts: "2026-12-24T04:10:00Z", data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: "2026-12-24T04:10:00Z", data: { entry: { at: "2026-12-24T04:10:00Z", kind: "user", text: "run the tests", mode: "prompt" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:10:01Z", data: { entry: { at: "2026-12-24T04:10:01Z", kind: "tool", call_id: "turn-call-1", name: "bash", args: { command: "go test ./..." }, started_at: "2026-12-24T04:10:01Z" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:10:02Z", data: { entry: { at: "2026-12-24T04:10:02Z", kind: "tool", call_id: "turn-call-1", name: "bash", ended_at: "2026-12-24T04:10:02Z", result: "ok", error: false } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:10:03Z", data: { entry: { at: "2026-12-24T04:10:03Z", kind: "text", text: "All green" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:10:04Z", data: { entry: { at: "2026-12-24T04:10:04Z", kind: "settled", aborted: false } } });
    await settle();
    const turns = () => $("chat-transcript").querySelectorAll(":scope > .entry.turn");
    expect(turns()).toHaveLength(1);
    const first = turns()[0];
    expect(first.querySelector(".chat-bubble")!.textContent).toBe("run the tests");
    expect(first.querySelector(".turn-summary")!.textContent).toBe("Worked through 1 step · ran 1 command");
    expect(first.querySelector(".turn-work")!.hasAttribute("open")).toBe(false);
    expect(first.querySelector(".turn-answer")!.textContent).toContain("All green");
    expect(first.querySelector(".tool-group-label")!.textContent).toBe("Ran 1 command");
    expect(first.querySelector(".turn-head")!.textContent).toContain("reasoning");
    expect(first.querySelector(".turn-head")!.textContent).toContain("3s");

    ws.push({ type: "entry", ts: "2026-12-24T04:11:00Z", data: { entry: { at: "2026-12-24T04:11:00Z", kind: "user", text: "next", mode: "prompt" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:11:01Z", data: { entry: { at: "2026-12-24T04:11:01Z", kind: "text", text: "Done" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:11:02Z", data: { entry: { at: "2026-12-24T04:11:02Z", kind: "settled", aborted: true } } });
    await settle();
    expect(turns()).toHaveLength(2);
    expect(turns()[0]).toBe(first);
    expect(turns()[1].querySelector(".turn-aborted")!.textContent).toBe("aborted");
    expect(turns()[1].querySelector(".turn-answer")!.textContent).toContain("Done");
  });

  test("a live turn line updates elapsed on the tick, expands every step and Stop posts abort", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const started = new Date(Date.now() - 90_000).toISOString();
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "user", text: "watch the log", mode: "prompt" } } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "thinking", text: "read first" } } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "tool", call_id: "live-call-1", name: "bash", args: { command: "harness logs 4f8496df -f" }, started_at: started } } });
    await settle();

    const turn = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    expect(turn).not.toBeNull();
    expect(turn.querySelector(".turn-live-activity")!.textContent).toBe("Running harness logs 4f8496df -f");
    const elapsed = turn.querySelector(".turn-live-elapsed") as HTMLElement;
    expect(elapsed.textContent).toMatch(/^1m \d\ds$/);
    expect(turn.querySelector(".turn-live-steps")!.hasAttribute("open")).toBe(false);

    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "text", text: "streaming answer" } } });
    await settle();
    const liveEl = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    const replyChildren = [...liveEl.querySelector(".turn-reply")!.children].map((el) => el.className);
    expect(replyChildren).toEqual(["turn-head", "turn-live-row", "turn-answer streaming"]);
    expect(liveEl.querySelector(".turn-answer")!.textContent).toContain("streaming answer");
    const elapsedNode = liveEl.querySelector(".turn-live-elapsed") as HTMLElement;

    (liveEl.querySelector(".turn-live-steps") as HTMLDetailsElement).open = true;
    expect(liveEl.querySelector(".turn-steps .thought-body")!.textContent).toContain("read first");
    expect(liveEl.querySelector(".turn-steps .entry.tool")!.textContent).toContain("harness logs 4f8496df -f");

    elapsedNode.textContent = "stale";
    await new Promise((r) => setTimeout(r, 1100));
    expect($("chat-transcript").querySelector(".turn-live-elapsed")).toBe(elapsedNode);
    expect(elapsedNode.textContent).not.toBe("stale");
    expect($("chat-transcript").querySelector(".entry.turn.live")).toBe(liveEl);

    const before = requests.length;
    (liveEl.querySelector("[data-stop-session]") as HTMLButtonElement).click();
    await settle();
    expect(requests.slice(before).some((r) => r.startsWith("/api/session/abort?project="))).toBe(true);

    ws.push({ type: "entry", ts: started, data: { entry: { at: new Date().toISOString(), kind: "settled", aborted: true } } });
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    await settle();
    expect($("chat-transcript").querySelector(".entry.turn.live")).toBeNull();
    expect($("chat-transcript").querySelector(".turn-aborted")!.textContent).toBe("aborted");
  });

  test("an answer offers Copy of its raw prose and Open card when it names a card", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const raw = `Card ${ACTIVE} is stuck because the navigator overflowed.`;
    ws.push({ type: "status", ts: "2026-12-24T04:12:00Z", data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: "2026-12-24T04:12:00Z", data: { entry: { at: "2026-12-24T04:12:00Z", kind: "user", text: "why is it stuck?", mode: "prompt" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:12:01Z", data: { entry: { at: "2026-12-24T04:12:01Z", kind: "text", text: raw } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:12:02Z", data: { entry: { at: "2026-12-24T04:12:02Z", kind: "settled" } } });
    await settle();

    const answer = $("chat-transcript").querySelector(".turn-answer")!;
    const copy = answer.querySelector("[data-copy-answer]") as HTMLButtonElement;
    expect(copy.textContent).toBe("Copy");
    const open = answer.querySelector(".answer-open-card") as HTMLAnchorElement;
    expect(open.textContent).toBe("Open card");
    expect(open.getAttribute("href")).toBe(`#card/${ACTIVE}`);

    copied.length = 0;
    copy.click();
    await settle();
    expect(copied).toEqual([raw]);
    expect($("notice").textContent).toBe("Copied.");

    open.click();
    await settle();
    expect(selected()).toEqual([ACTIVE]);
    await clickTab("chat");
  });

  test("Chat reports Copy failures visibly for answers and tool output", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    ws.push({ type: "status", ts: "2026-12-24T04:13:00Z", data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: "2026-12-24T04:13:00Z", data: { entry: { at: "2026-12-24T04:13:00Z", kind: "user", text: "copy failures", mode: "prompt" } } });
    ws.push({
      type: "entry",
      ts: "2026-12-24T04:13:01Z",
      data: {
        entry: {
          at: "2026-12-24T04:13:01Z",
          kind: "tool",
          call_id: "copy-fail-1",
          name: "bash",
          args: { command: "ls" },
          started_at: "2026-12-24T04:13:01Z",
          ended_at: "2026-12-24T04:13:02Z",
          result: "out",
          error: false,
        },
      },
    });
    ws.push({ type: "entry", ts: "2026-12-24T04:13:02Z", data: { entry: { at: "2026-12-24T04:13:02Z", kind: "text", text: "answer body" } } });
    ws.push({ type: "entry", ts: "2026-12-24T04:13:03Z", data: { entry: { at: "2026-12-24T04:13:03Z", kind: "settled" } } });
    await settle();
    const clipboard = globalThis.navigator.clipboard as { writeText: (t: string) => Promise<void> };
    const original = clipboard.writeText;
    let message = "clipboard unavailable";
    clipboard.writeText = async () => {
      throw new Error(message);
    };
    try {
      ($("chat-transcript").querySelector("[data-copy-answer]") as HTMLButtonElement).click();
      await settle();
      expect($("notice").textContent).toBe("clipboard unavailable");
      expect($("notice").hidden).toBe(false);

      message = "clipboard denied";
      ($("chat-transcript").querySelector("[data-copy-output]") as HTMLButtonElement).click();
      await settle();
      expect($("notice").textContent).toBe("clipboard denied");
      expect($("notice").hidden).toBe(false);
    } finally {
      clipboard.writeText = original;
    }
  });

  test("Stop reports a failed abort in Chat", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const started = new Date(Date.now() - 5000).toISOString();
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "user", text: "stop me", mode: "prompt" } } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "thinking", text: "working" } } });
    await settle();
    const before = requests.length;
    abortFailure = "cannot abort session";
    try {
      ($("chat-transcript").querySelector("[data-stop-session]") as HTMLButtonElement).click();
      await settle();
    } finally {
      abortFailure = null;
    }
    expect(requests.slice(before).some((r) => r.startsWith("/api/session/abort?project="))).toBe(true);
    expect($("chat-error").textContent).toBe("abort_failed: cannot abort session");
    expect($("chat-error").hidden).toBe(false);
    ws.push({ type: "entry", ts: started, data: { entry: { at: new Date().toISOString(), kind: "settled", aborted: true } } });
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    await settle();
  });

  test("replayed entries become a live turn once busy status arrives", async () => {
    const ws = live.find((s) => s.path === "/ws/session")!;
    ws.onopen?.();
    const started = new Date(Date.now() - 10_000).toISOString();
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "user", text: "reload mid-turn", mode: "prompt" } } });
    ws.push({ type: "entry", ts: started, data: { entry: { at: started, kind: "tool", call_id: "replay-call-1", name: "read", args: { path: "docs/ui-ux.md" }, started_at: started } } });
    await settle();
    expect($("chat-transcript").querySelector(".entry.turn.live")).toBeNull();
    expect($("chat-transcript").querySelector(".chat-bubble")!.textContent).toBe("reload mid-turn");

    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    await settle();
    const liveEl = $("chat-transcript").querySelector(".entry.turn.live") as HTMLElement;
    expect(liveEl).not.toBeNull();
    expect(liveEl.querySelector(".chat-bubble")!.textContent).toBe("reload mid-turn");
    expect(liveEl.querySelector(".turn-live-activity")!.textContent).toBe("Running docs/ui-ux.md");
    expect(liveEl.querySelector("[data-stop-session]")).not.toBeNull();

    ws.push({ type: "entry", ts: started, data: { entry: { at: new Date().toISOString(), kind: "settled", aborted: false } } });
    ws.push({ type: "status", ts: started, data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
    await settle();
    expect($("chat-transcript").querySelector(".entry.turn.live")).toBeNull();
  });

  test("clicking a card opens its tab and shows the card, not Chat", async () => {
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    expect(selected()).toEqual([ACTIVE]);
    expect(shown()).toEqual(["card-tab"]);
    expect($("d-title").textContent).toContain(ACTIVE_CARD.title);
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

    await clickTab(ACTIVE);
    expect(shown()).toEqual(["card-tab"]);
    await clickTab("files");
    expect(shown()).toEqual(["files-tab"]);
    const ids = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    expect(ids).toEqual(["chat", "closed", "files", ACTIVE]);
    expect(JSON.parse(localStorage.getItem(`harness:panel:${PROJECT}`)!).tabIds).toEqual(["chat", "closed", "files", ACTIVE]);
  });

  test("opening Files fetches the session tree once and switching tabs does not refetch it", async () => {
    const treeCalls = () => requests.filter((r) => r.startsWith("/api/session/tree")).length;
    // Start from Chat on a freshly selected board so no tree is loaded yet and this test
    // owns its own 0 -> 1 fetch transition.
    await clickTab("chat");
    await chooseBoard(PROJECT, "build");
    const before = treeCalls();
    await clickTab("files");
    expect(treeCalls()).toBe(before + 1);
    await clickTab("chat");
    await clickTab(ACTIVE);
    await clickTab("files");
    expect(treeCalls()).toBe(before + 1);
  });

  test("clicking a file in the tree opens it in a file tab", async () => {
    (document.querySelector('#files-tab .tree-node[data-path="go.mod"]') as HTMLElement).click();
    await settle();
    expect(selected()).toEqual(["go.mod"]);
    expect(shown()).toEqual(["file-tab"]);
    const view = $("file-tab").querySelector(".filetab-code-view")!;
    expect(view).not.toBeNull();
    expect(view.querySelector("pre > code")).toBeNull();
    expect(view.querySelector(".cm-content")!.textContent).toContain("module x");
    expect(createdEditors.at(-1)!.opts.readOnly).toBe(true);
    expect(createdEditors.at(-1)!.opts.onUpdate).toBeNull();
    expect($("file-tab").querySelector(".filetab-code-view pre.mermaid")).toBeNull();
    expect($("file-tab").querySelector(".mermaid-error")).toBeNull();
    await clickTab("files");
  });

  test("opening a markdown file renders markdown and hooks its diagram sink", async () => {
    (document.querySelector('#files-tab .tree-node[data-path="README.md"]') as HTMLElement).click();
    await settle();
    await settle();
    expect(selected()).toEqual(["README.md"]);
    const view = $("file-tab").querySelector(".filetab-markdown-view")!;
    expect(view.querySelector("h1")!.textContent).toBe("Title");
    expect(view.textContent).not.toContain("# Title");
    expect($("file-tab").querySelector("pre.mermaid")).toBeNull();
    expect($("file-tab").querySelector(".mermaid-error")).not.toBeNull();
    await clickTab("files");
  });

  test("a board switch with Chat active fetches no tree and the first Files click fetches it", async () => {
    const treeCalls = () => requests.filter((r) => r.startsWith("/api/session/tree")).length;
    await clickTab("chat");
    const before = treeCalls();
    await chooseBoard(PROJECT, "build");
    expect(selected()).toEqual(["chat"]);
    expect(treeCalls()).toBe(before);
    await clickTab("files");
    expect(treeCalls()).toBe(before + 1);
  });

  test("a board switch whose restored active tab is Files loads the tree once and renders the Files body", async () => {
    const treeCalls = () => requests.filter((r) => r.startsWith("/api/session/tree")).length;
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: "files" }));
    const before = treeCalls();
    await chooseBoard(PROJECT, "build");
    expect(treeCalls()).toBe(before + 1);
    expect(selected()).toEqual(["files"]);
    expect(shown()).toEqual(["files-tab"]);
    expect($("files-tab").querySelector('.tree-node[data-path="go.mod"] .git-mark.git-modified')).not.toBeNull();
  });

  test("board switch keeps session file requests on the new board", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await chooseBoard(PROJECT, "review");
    try {
      requests.length = 0;
      await clickTab("files");
      const params = (r: string) => new URLSearchParams(r.split("?")[1] || "");
      const has = (prefix: string) => requests.some((r) => r.startsWith(prefix) && params(r).get("board") === "review");
      expect(has("/api/session/tree?")).toBe(true);
      expect(has("/api/session/status?")).toBe(true);

      requests.length = 0;
      (document.querySelector('#files-tab .tree-node[data-path="go.mod"]') as HTMLElement).click();
      await settle();
      expect(has("/api/session/file?")).toBe(true);
      expect(params(requests.find((r) => r.startsWith("/api/session/file?"))!).get("path")).toBe("go.mod");

      requests.length = 0;
      (document.querySelector('#files-tab .files-toggle-btn[data-view="changes"]') as HTMLElement).click();
      await settle();
      expect(has("/api/session/diff?")).toBe(true);

      requests.length = 0;
      await clickTab("go.mod");
      ($("file-tab").querySelector('.filetab-mode-btn[data-mode="edit"]') as HTMLElement).click();
      await settle();
      createdEditors.at(-1)!.opts.onUpdate("module y");
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "s", metaKey: true, bubbles: true, cancelable: true }));
      await settle();
      expect(has("/api/session/file?")).toBe(true);
      expect(requests.some((r) => r.startsWith("/api/session/file?") && params(r).get("board") === "review")).toBe(true);
    } finally {
      await closeLeftoverTabs();
      await chooseBoard(PROJECT, "build");
      await clickTab("files");
    }
  });

  test("closing and reopening the panel keeps the active tab", async () => {
    $("panel-toggle").click();
    expect($("panel").hidden).toBe(true);
    $("panel-toggle").click();
    await settle();
    expect(selected()).toEqual(["files"]);
    expect(shown()).toEqual(["files-tab"]);
  });

  const tabIdsInStrip = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
  const closeLeftoverTabs = async () => {
    for (const id of tabIdsInStrip()) {
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
  };
  const storedPanel = () => JSON.parse(localStorage.getItem(`harness:panel:${PROJECT}`)!);

  test("closing the active file tab shows a real tab instead of a blank panel", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await clickTab("files");
    (document.querySelector('#files-tab .tree-node[data-path="go.mod"]') as HTMLElement).click();
    await settle();
    expect(selected()).toEqual(["go.mod"]);
    await closeTabById("go.mod");
    expect(selected()).toEqual(["files"]);
    expect(shown()).toEqual(["files-tab"]);
    expect(tabIdsInStrip()).not.toContain("go.mod");
    expect(storedPanel().tabIds).not.toContain("go.mod");
    expect(storedPanel().active).not.toBe("go.mod");
    await clickTab("chat");
  });

  const openTreeFile = async (path: string) => {
    await clickTab("files");
    (document.querySelector(`#files-tab .tree-node[data-path="${path}"]`) as HTMLElement).click();
    await settle();
  };

  test("source file tabs mount a read-only formatted editor, switch to edit, and clean up", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openTreeFile("go.mod");
    expect(selected()).toEqual(["go.mod"]);
    const codeView = $("file-tab").querySelector(".filetab-code-view")!;
    expect(codeView).not.toBeNull();
    expect(codeView.querySelector("pre > code")).toBeNull();
    expect(codeView.querySelector(".cm-editor")).not.toBeNull();
    expect(codeView.querySelector(".cm-content")!.textContent).toContain("module x");
    const formattedOpen = createdEditors.at(-1)!;
    expect(formattedOpen.opts.readOnly).toBe(true);
    expect(formattedOpen.opts.onUpdate).toBeNull();

    ($("file-tab").querySelector('.filetab-mode-btn[data-mode="edit"]') as HTMLElement).click();
    await settle();
    const editContainer = $("file-tab").querySelector(".filetab-editor-container")!;
    expect(editContainer).not.toBeNull();
    expect(editContainer.querySelector(".cm-editor")).not.toBeNull();
    expect(editContainer.querySelector("textarea")).toBeNull();
    const editOpen = createdEditors.at(-1)!;
    expect(editOpen.opts.readOnly).toBe(false);
    expect(typeof editOpen.opts.onUpdate).toBe("function");

    ($("file-tab").querySelector('.filetab-mode-btn[data-mode="raw"]') as HTMLElement).click();
    await settle();
    expect($("file-tab").querySelector(".filetab-code-view")).toBeNull();
    expect($("file-tab").querySelector(".filetab-editor-container")).toBeNull();
    expect($("file-tab").textContent).toContain("module x");

    ($("file-tab").querySelector('.filetab-mode-btn[data-mode="formatted"]') as HTMLElement).click();
    await settle();
    expect($("file-tab").querySelector(".filetab-code-view")).not.toBeNull();
    await clickTab("chat");
    expect($("file-tab").querySelector(".filetab-code-view .cm-editor, .filetab-code-view textarea")).toBeNull();
    await clickTab("go.mod");
    await settle();
    expect($("file-tab").querySelector(".filetab-code-view .cm-editor, .filetab-code-view textarea")).not.toBeNull();
    await closeTabById("go.mod");
    expect(tabIdsInStrip()).not.toContain("go.mod");
    expect(shown()).not.toContain("file-tab");
    await clickTab("chat");
  });

  test("a stale formatted open is destroyed and dropped after its container is replaced", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    const before = createdEditors.length;
    delayNextEditor = true;
    await openTreeFile("go.mod");
    expect(createdEditors.length).toBe(before + 1);
    const pending = pendingEditor;
    expect(pending).not.toBeNull();
    ($("file-tab").querySelector('.filetab-mode-btn[data-mode="raw"]') as HTMLElement).click();
    await settle();
    expect($("file-tab").querySelector(".filetab-code-view")).toBeNull();
    pending!.resolve();
    pendingEditor = null;
    await settle();
    const stale = createdEditors[before];
    expect(stale.destroyCalls).toBe(1);
    expect($("file-tab").querySelector(".cm-editor")).toBeNull();
    await closeTabById("go.mod");
    expect(stale.destroyCalls).toBe(1);
    await clickTab("chat");
  });

  test("a stale formatted open is destroyed and dropped after its tab closes", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    const before = createdEditors.length;
    delayNextEditor = true;
    await openTreeFile("go.mod");
    expect(createdEditors.length).toBe(before + 1);
    const pending = pendingEditor;
    expect(pending).not.toBeNull();
    await closeTabById("go.mod");
    expect(selected()).toEqual(["files"]);
    expect(shown()).not.toContain("file-tab");
    pending!.resolve();
    pendingEditor = null;
    await settle();
    const stale = createdEditors[before];
    expect(stale.destroyCalls).toBe(1);
    expect($("file-tab").querySelector(".cm-editor")).toBeNull();
    await clickTab("chat");
  });

  test("closing the active file tab returns to the most recently viewed tab", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openTreeFile("go.mod");
    expect(selected()).toEqual(["go.mod"]);
    await clickTab("chat");
    await clickTab("go.mod");
    await closeTabById("go.mod");
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
    expect(storedPanel().active).toBe("chat");
    expect(storedPanel().tabIds).not.toContain("go.mod");
  });

  test("closing the second of two file tabs returns to the previously viewed file", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openTreeFile("go.mod");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "p", metaKey: true, bubbles: true }));
    await settle();
    const input = $("quickopen-input") as HTMLInputElement;
    input.value = "README";
    input.dispatchEvent(new Event("input"));
    await settle();
    (document.querySelector('#quickopen-list .quickopen-row[data-path="README.md"]') as HTMLElement).click();
    await settle();
    expect(selected()).toEqual(["README.md"]);
    await closeTabById("README.md");
    expect(selected()).toEqual(["go.mod"]);
    expect(shown()).toEqual(["file-tab"]);
    expect(tabIdsInStrip()).toContain("go.mod");
    expect(tabIdsInStrip()).not.toContain("README.md");
    await closeLeftoverTabs();
    await clickTab("chat");
  });

  test("closing a background file tab keeps the active tab and drops it from storage", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openTreeFile("go.mod");
    await clickTab("chat");
    await closeTabById("go.mod");
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
    expect(tabIdsInStrip()).not.toContain("go.mod");
    expect(storedPanel().tabIds).not.toContain("go.mod");
    expect(storedPanel().active).toBe("chat");
  });

  test("closing an active card tab returns to the most recently viewed tab", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    expect(selected()).toEqual([ACTIVE]);
    await clickTab("chat");
    await clickTab(ACTIVE);
    await closeTabById(ACTIVE);
    expect(selected()).toEqual(["chat"]);
    expect(shown()).toEqual(["chat-tab"]);
    await clickTab("chat");
  });

  test("switching back to a background card tab refreshes it once and shows the awaiting strip", async () => {
    const cardCalls = () => requests.filter((r) => r === `/api/cards/${ACTIVE}`).length;
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    const tabsInStrip = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    let resolveGate = () => {};
    try {
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
      activeCard = { ...ACTIVE_CARD, position: { column: "plan", sub_column: "doing" } };
      const beforeOpen = cardCalls();
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      expect(cardCalls()).toBe(beforeOpen + 1);
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");
      expect($("d-now").querySelector(".now-strip.awaiting")).toBeNull();

      await clickTab("chat");
      activeCard = { ...ACTIVE_CARD, position: { column: "release", sub_column: "doing" }, awaiting: "release" };
      const releaseBoard = {
        ...BOARD,
        columns: [
          { ...BOARD.columns[0], ready: [], doing: [] },
          { id: "release", action: "human", wip: 1, gates: [], publish: "land", full: false, ready: [], doing: [{ ...ACTIVE_REF, awaiting: "release" }], done: [], published: [] },
        ],
      };
      boardWS.push({ type: "board", seq: 6, data: { board: releaseBoard } });
      await settle();
      expect(selected()).toEqual(["chat"]);

      cardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      const beforeSwitch = cardCalls();
      await clickTab(ACTIVE);
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");
      expect($("d-now").querySelector(".now-strip.awaiting")).toBeNull();
      expect(cardCalls()).toBe(beforeSwitch + 1);

      cardGate = null;
      resolveGate();
      await settle();
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Release");
      const strip = $("d-now").querySelector(".now-strip.awaiting");
      expect(strip).not.toBeNull();
      expect(strip!.querySelector('[data-act="pass"]')).not.toBeNull();
      expect(strip!.querySelector('[data-act="fail"]')).not.toBeNull();
      expect(cardCalls()).toBe(beforeSwitch + 1);
    } finally {
      cardGate = null;
      resolveGate();
      cardFailure = null;
      activeCard = ACTIVE_CARD;
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
      boardWS.push({ type: "board", seq: 7, data: { board: BOARD } });
      await settle();
    }
  });

  test("a failed card refresh on activation keeps the cached card and reports the error", async () => {
    const tabsInStrip = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    try {
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
      activeCard = { ...ACTIVE_CARD, position: { column: "plan", sub_column: "doing" } };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");

      await clickTab("chat");
      cardFailure = "card refresh offline";
      activeCard = { ...ACTIVE_CARD, title: "Changed while away", position: { column: "release", sub_column: "doing" }, awaiting: "release" };
      await clickTab(ACTIVE);
      expect($("d-title").textContent).toContain(ACTIVE_CARD.title);
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");
      expect($("d-now").querySelector(".now-strip.awaiting")).toBeNull();
      expect($("d-message").hidden).toBe(false);
      expect($("d-message").textContent).toContain("card refresh offline");
      expect($("d-message").className).toContain("err");
    } finally {
      cardFailure = null;
      cardGate = null;
      activeCard = ACTIVE_CARD;
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
    }
  });

  test("a card refresh resolved after leaving the tab is discarded", async () => {
    const tabsInStrip = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    let resolveGate = () => {};
    try {
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
      activeCard = { ...ACTIVE_CARD, position: { column: "plan", sub_column: "doing" } };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      await clickTab("chat");

      cardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      activeCard = { ...ACTIVE_CARD, position: { column: "release", sub_column: "doing" }, awaiting: "release" };
      await clickTab(ACTIVE);
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");
      await clickTab("chat");
      cardGate = null;
      resolveGate();
      await settle();
      expect(selected()).toEqual(["chat"]);
      expect(shown()).toEqual(["chat-tab"]);
      expect($("d-title").textContent).toContain(ACTIVE_CARD.title);
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Plan");
      expect($("d-now").querySelector(".now-strip.awaiting")).toBeNull();
    } finally {
      cardGate = null;
      resolveGate();
      cardFailure = null;
      activeCard = ACTIVE_CARD;
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
    }
  });

  test("a cardless background card tab fetches once when a close fallback activates it", async () => {
    const cardCalls = () => requests.filter((r) => r === `/api/cards/${ACTIVE}`).length;
    const panelKey = `harness:panel:${PROJECT}`;
    const savedPanel = localStorage.getItem(panelKey);
    const tabsInStrip = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    try {
      const before = cardCalls();
      localStorage.setItem(panelKey, JSON.stringify({ open: true, width: null, tabIds: ["chat", ACTIVE, ID], active: ID }));
      await chooseBoard(PROJECT, "build");
      expect(selected()).toEqual([ID]);
      expect(cardCalls()).toBe(before);

      await closeTabById(ID);
      expect(selected()).toEqual([ACTIVE]);
      expect(cardCalls()).toBe(before + 1);
      expect($("d-title").textContent).toContain(ACTIVE_CARD.title);
    } finally {
      cardGate = null;
      cardFailure = null;
      activeCard = ACTIVE_CARD;
      if (tabsInStrip().includes(ACTIVE)) await closeTabById(ACTIVE);
      await clickTab("chat");
      if (savedPanel) localStorage.setItem(panelKey, savedPanel);
    }
  });

  const resetCardFixtures = async (boardWS: FakeSocket) => {
    cardGate = null;
    cardFailure = null;
    saveReply = null;
    activeCard = ACTIVE_CARD;
    saveRequests.length = 0;
    (document.querySelector("#card-tabs button") as HTMLElement)?.click();
    const strip = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    if (strip.includes(ACTIVE) && selected().includes(ACTIVE)) {
      $("d-reload").click();
      await settle();
    }
    if (strip.includes(ACTIVE)) await closeTabById(ACTIVE);
    await clickTab("chat");
    boardWS.push({ type: "board", seq: 30, data: { board: BOARD } });
    await settle();
  };

  const openActiveForDraft = async () => {
    const edit = $("d-edit") as HTMLTextAreaElement;
    const strip = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    if (strip.includes(ACTIVE)) await closeTabById(ACTIVE);
    await clickTab("chat");
    activeCard = { ...ACTIVE_CARD, position: { column: "plan", sub_column: "doing" } };
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
    edit.value = "my unsaved draft";
    edit.dispatchEvent(new Event("input"));
    edit.focus();
    edit.setSelectionRange(2, 5);
    return edit;
  };

  test("a board push refreshes the active card tab while an unsaved draft exists", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    const cardCalls = () => requests.filter((r) => r === `/api/cards/${ACTIVE}`).length;
    try {
      const edit = await openActiveForDraft();
      activeCard = {
        ...ACTIVE_CARD,
        title: "Advanced to review",
        position: { column: "release", sub_column: "doing" },
        awaiting: "review",
        revision: 2,
        body: "## Scope\n\nFresh body.\n",
        file: "---\nid: x\nrevision: 2\n---\n",
      };
      const before = cardCalls();
      boardWS.push({ type: "board", seq: 21, data: { board: BOARD } });
      await settle();
      expect(cardCalls()).toBe(before + 1);
      expect($("d-title").textContent).toContain("Advanced to review");
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Release");
      const strip = $("d-now").querySelector(".now-strip.awaiting");
      expect(strip).not.toBeNull();
      expect(strip!.querySelector('[data-act="pass"]')).not.toBeNull();
      expect(strip!.querySelector('[data-act="fail"]')).not.toBeNull();
      expect(edit.value).toBe("my unsaved draft");
      expect(document.activeElement).toBe(edit);
      expect(edit.selectionStart).toBe(2);
      expect(edit.selectionEnd).toBe(5);
    } finally {
      await resetCardFixtures(boardWS);
    }
  });

  test("a delayed refresh does not overwrite text typed while it is in flight", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    let resolveGate = () => {};
    try {
      const edit = await openActiveForDraft();
      cardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      activeCard = {
        ...ACTIVE_CARD,
        title: "Advanced while typing",
        position: { column: "release", sub_column: "doing" },
        awaiting: "review",
        revision: 2,
        file: "---\nid: x\nrevision: 2\n---\n",
      };
      boardWS.push({ type: "board", seq: 22, data: { board: BOARD } });
      await settle();
      edit.value = "my unsaved draft plus more";
      edit.dispatchEvent(new Event("input"));
      edit.setSelectionRange(4, 9);
      expect($("d-title").textContent).toContain(ACTIVE_CARD.title);
      cardGate = null;
      resolveGate();
      await settle();
      expect(edit.value).toBe("my unsaved draft plus more");
      expect($("d-title").textContent).toContain("Advanced while typing");
      expect($("d-meta").querySelector(".d-col")!.textContent).toBe("Release");
      expect(document.activeElement).toBe(edit);
      expect(edit.selectionStart).toBe(4);
      expect(edit.selectionEnd).toBe(9);
    } finally {
      cardGate = null;
      resolveGate();
      await resetCardFixtures(boardWS);
    }
  });

  test("switching Edit to the first card view shows the fresh card and switching back restores the draft", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      const edit = await openActiveForDraft();
      activeCard = {
        ...ACTIVE_CARD,
        title: "Fresh card title",
        position: { column: "release", sub_column: "doing" },
        awaiting: "review",
        revision: 2,
        body: "## Tasks\n\nFresh body text.\n",
        file: "---\nid: x\nrevision: 2\n---\n",
      };
      boardWS.push({ type: "board", seq: 23, data: { board: BOARD } });
      await settle();
      (document.querySelector("#card-tabs button") as HTMLElement).click();
      const firstPane = $("card-views").querySelector("#tab-card") as HTMLElement;
      expect(firstPane.hidden).toBe(false);
      expect($("tab-edit").hidden).toBe(true);
      expect(firstPane.textContent).toContain("Fresh body text.");
      expect($("d-title").textContent).toContain("Fresh card title");
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      expect($("tab-edit").hidden).toBe(false);
      expect(edit.value).toBe("my unsaved draft");
    } finally {
      await resetCardFixtures(boardWS);
    }
  });

  const cardTabButtons = () => [...document.querySelectorAll("#card-tabs button")] as HTMLButtonElement[];
  const cardPane = (id: string) => document.getElementById(id) as HTMLElement | null;

  test("renders one tab per template view with only its named sections in order", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        depends_on: [ID],
        body: "## Tasks\n\nTask text.\n\n## Scope\n\nScope text.\n\n## Checks\n\nCheck text.\n\n## Extra\n\nExtra text.\n",
        template_views: [
          { id: "plan", label: "Plan", sections: ["Scope", "Tasks"] },
          { id: "review", label: "Review", sections: ["Checks"] },
        ],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      expect(cardTabButtons().map((b) => b.textContent)).toEqual(["Plan", "Review", "Edit", "Log", "Raw"]);
      expect(cardTabButtons().map((b) => b.dataset.tab)).toEqual(["view-0", "view-1", "edit", "log", "raw"]);
      expect(cardTabButtons()[0].classList.contains("active")).toBe(true);
      expect(cardPane("tab-view-0")!.hidden).toBe(false);
      expect(cardPane("tab-view-1")!.hidden).toBe(true);
      const first = cardPane("tab-view-0")!.textContent!;
      expect(first.indexOf("Scope text.")).toBeLessThan(first.indexOf("Task text."));
      expect(first).not.toContain("Check text.");
      expect(first).not.toContain("Extra text.");
      expect($("d-deps").textContent!.trim().length).toBeGreaterThan(0);
      cardTabButtons()[1].click();
      await settle();
      expect(cardTabButtons()[1].classList.contains("active")).toBe(true);
      expect(cardPane("tab-view-0")!.hidden).toBe(true);
      expect(cardPane("tab-view-1")!.hidden).toBe(false);
      expect(cardPane("tab-view-1")!.textContent).toContain("Check text.");
      expect(cardPane("tab-view-1")!.textContent).not.toContain("Scope text.");
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("falls back to one Card tab with every body section when template_views is absent", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        body: "## Second\n\nSecond body.\n\n## First\n\nFirst body.\n\n## Third\n\nThird body.\n",
        template_views: undefined,
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      expect(cardTabButtons().map((b) => b.textContent)).toEqual(["Card", "Edit", "Log", "Raw"]);
      expect(cardTabButtons().map((b) => b.dataset.tab)).toEqual(["card", "edit", "log", "raw"]);
      expect(cardTabButtons()[0].classList.contains("active")).toBe(true);
      const pane = cardPane("tab-card")!;
      expect(pane.hidden).toBe(false);
      const text = pane.textContent!;
      expect(text.indexOf("Second body.")).toBeLessThan(text.indexOf("First body."));
      expect(text.indexOf("First body.")).toBeLessThan(text.indexOf("Third body."));
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("keeps the dependency block above the dynamic card tabs", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        depends_on: [ID],
        template_views: [{ label: "Plan", sections: ["Scope"] }],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      const deps = $("d-deps");
      const nav = $("card-tabs");
      const views = $("card-views");
      expect(deps.compareDocumentPosition(nav) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(nav.compareDocumentPosition(views) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(deps.closest(".tab")).toBeNull();
      expect(deps.hidden).toBe(false);
      for (const tab of ["view-0", "edit", "log", "raw"]) {
        (document.querySelector(`#card-tabs button[data-tab="${tab}"]`) as HTMLElement).click();
        await settle();
        expect(deps.hidden).toBe(false);
        expect(deps.textContent!.trim().length).toBeGreaterThan(0);
      }
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("renders diagrams inside the active template view container", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        body: "## Diagram\n\n```mermaid\nflowchart TD\n  A --> B\n```\n",
        template_views: [{ label: "Diagram", sections: ["Diagram"] }],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      await settle();
      await settle();
      const pane = cardPane("tab-view-0")!;
      expect(pane).not.toBeNull();
      expect($("card-views").contains(pane)).toBe(true);
      expect(pane.hidden).toBe(false);
      expect(pane.querySelector("pre.mermaid, .mermaid-error")).not.toBeNull();
      expect(pane.textContent).toContain("flowchart TD");
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("a drawer diagram renders only once its view tab is visible", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        body: "## Plan\n\n```mermaid\nflowchart TD\n  A --> B\n```\n\n## Review\n\n```mermaid\nflowchart TD\n  C --> D\n```\n",
        template_views: [
          { label: "Plan", sections: ["Plan"] },
          { label: "Review", sections: ["Review"] },
        ],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      await settle();
      await settle();
      const plan = cardPane("tab-view-0")!;
      const review = cardPane("tab-view-1")!;
      expect(plan.hidden).toBe(false);
      expect(review.hidden).toBe(true);
      expect(plan.querySelector(".mermaid-error")).not.toBeNull();
      expect(plan.querySelectorAll(".mermaid-error")).toHaveLength(1);
      expect(review.querySelector("pre.mermaid")).not.toBeNull();
      expect(review.querySelector(".mermaid-error")).toBeNull();

      cardTabButtons()[1].click();
      await settle();
      await settle();
      await settle();
      expect(plan.hidden).toBe(true);
      expect(review.hidden).toBe(false);
      expect(review.querySelector(".mermaid-error")).not.toBeNull();
      expect(review.querySelectorAll(".mermaid-error")).toHaveLength(1);
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("stale saved card tab falls back to the first view on refresh", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      activeCard = {
        ...ACTIVE_CARD,
        body: "## First\n\nFirst body.\n\n## Second\n\nSecond body.\n",
        template_views: [
          { label: "First", sections: ["First"] },
          { label: "Second", sections: ["Second"] },
        ],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      cardTabButtons()[1].click();
      await settle();
      expect(cardTabButtons()[1].classList.contains("active")).toBe(true);
      expect(cardPane("tab-view-1")!.hidden).toBe(false);
      activeCard = {
        ...activeCard,
        body: "## A\n\nAlpha.\n\n## B\n\nBeta.\n",
        template_views: [{ label: "Only", sections: ["A"] }],
      };
      boardWS.push({ type: "board", seq: 101, data: { board: BOARD } });
      await settle();
      expect(cardTabButtons().map((b) => b.textContent)).toEqual(["Only", "Edit", "Log", "Raw"]);
      expect(cardTabButtons().map((b) => b.dataset.tab)).toEqual(["view-0", "edit", "log", "raw"]);
      expect(cardTabButtons()[0].classList.contains("active")).toBe(true);
      expect(cardPane("tab-view-0")!.hidden).toBe(false);
      expect(cardPane("tab-view-1")).toBeNull();
      expect(cardPane("tab-view-0")!.textContent).toContain("Alpha.");
      expect(cardPane("tab-view-0")!.textContent).not.toContain("Beta.");
    } finally {
      activeCard = ACTIVE_CARD;
      await resetCardFixtures(boardWS);
    }
  });

  test("Save after a refresh while editing sends the pinned revision and reports a stale file", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      const edit = await openActiveForDraft();
      activeCard = {
        ...ACTIVE_CARD,
        title: "Moved on",
        position: { column: "release", sub_column: "doing" },
        awaiting: "review",
        revision: 2,
        file: "---\nid: x\nrevision: 2\n---\n",
      };
      boardWS.push({ type: "board", seq: 24, data: { board: BOARD } });
      await settle();

      $("d-save").click();
      await settle();
      expect(saveRequests.at(-1)).toEqual({ content: "my unsaved draft", revision: 1 });
      expect($("d-message").textContent).toBe("Saved.");
      expect($("d-message").className).not.toContain("err");
      expect(edit.value).toBe("---\nid: x\nrevision: 2\n---\n");

      edit.value = "second draft";
      edit.dispatchEvent(new Event("input"));
      activeCard = { ...activeCard, revision: 3, file: "---\nid: x\nrevision: 3\n---\n" };
      boardWS.push({ type: "board", seq: 25, data: { board: BOARD } });
      await settle();
      saveReply = { status: 409, error: { code: "stale_revision", message: "card changed" } };
      const before = saveRequests.length;
      $("d-save").click();
      await settle();
      expect(saveRequests).toHaveLength(before + 1);
      expect(saveRequests.at(-1)).toEqual({ content: "second draft", revision: 2 });
      expect($("d-message").textContent).toContain("stale_revision");
      expect($("d-message").className).toContain("err");
      expect($("d-reload").hidden).toBe(false);
      expect(edit.value).toBe("second draft");
    } finally {
      await resetCardFixtures(boardWS);
    }
  });

  test("a failed refresh while editing shows the error and keeps the draft", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    try {
      const edit = await openActiveForDraft();
      const before = saveRequests.length;
      cardFailure = "card refresh offline";
      boardWS.push({ type: "board", seq: 26, data: { board: BOARD } });
      await settle();
      expect($("d-message").hidden).toBe(false);
      expect($("d-message").textContent).toContain("card refresh offline");
      expect($("d-message").className).toContain("err");
      expect(edit.value).toBe("my unsaved draft");

      cardFailure = null;
      $("d-save").click();
      await settle();
      expect(saveRequests).toHaveLength(before + 1);
      expect(saveRequests.at(-1)).toEqual({ content: "my unsaved draft", revision: 1 });
    } finally {
      await resetCardFixtures(boardWS);
    }
  });

  const openDocReadme = async () => {
    await clickTab("files");
    if (!$("files-tab").querySelector('.tree-node[data-path="docs/README.md"]')) {
      ($("files-tab").querySelector('.tree-node[data-path="docs"]') as HTMLElement).click();
      await settle();
    }
    ($("files-tab").querySelector('.tree-node[data-path="docs/README.md"]') as HTMLElement).click();
    await settle();
  };
  const clickLink = async (selector: string) => {
    const link = $("file-tab").querySelector(selector) as HTMLElement;
    expect(link).not.toBeNull();
    link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await settle();
  };

  test("clicking a relative markdown link opens the resolved file tab", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openDocReadme();
    expect(selected()).toEqual(["docs/README.md"]);
    const fileCalls = () => requests.filter((r) => r.startsWith("/api/session/file")).length;
    let before = fileCalls();
    await clickLink('a[href="#file/docs/adr/0009-project-sessions.md"]');
    expect(selected()).toEqual(["docs/adr/0009-project-sessions.md"]);
    expect(shown()).toEqual(["file-tab"]);
    expect(fileCalls()).toBe(before + 1);

    await clickLink('a[href="#file/docs/ui-ux.md"]');
    expect(selected()).toEqual(["docs/ui-ux.md"]);
    expect(fileCalls()).toBe(before + 2);

    await clickTab("docs/README.md");
    before = fileCalls();
    await clickLink('a[href="#file/README.md"]');
    expect(selected()).toEqual(["README.md"]);
    expect(fileCalls()).toBe(before + 1);
    expect($("file-tab").querySelector(".filetab-markdown-view h1")!.textContent).toBe("Title");

    await closeLeftoverTabs();
    await clickTab("chat");
  });

  test("a relative link to an already-open background file tab focuses it without adding a duplicate tab", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openDocReadme();
    await clickLink('a[href="#file/docs/adr/0009-project-sessions.md"]');
    expect(selected()).toEqual(["docs/adr/0009-project-sessions.md"]);
    await clickTab("chat");
    await clickTab("docs/README.md");
    const before = requests.filter((r) => r.startsWith("/api/session/file")).length;
    await clickLink('a[href="#file/docs/adr/0009-project-sessions.md"]');
    expect(selected()).toEqual(["docs/adr/0009-project-sessions.md"]);
    expect(shown()).toEqual(["file-tab"]);
    expect(requests.filter((r) => r.startsWith("/api/session/file")).length).toBe(before);
    expect(tabIdsInStrip().filter((id) => id === "docs/adr/0009-project-sessions.md")).toHaveLength(1);
    await closeLeftoverTabs();
    await clickTab("chat");
  });

  test("a relative link with a fragment scrolls the matching heading into view", async () => {
    const scrolled: { id: string; block?: string }[] = [];
    const proto = Element.prototype as any;
    const original = proto.scrollIntoView;
    proto.scrollIntoView = function (this: HTMLElement, opts?: { block?: string }) {
      scrolled.push({ id: this.id, block: opts?.block });
    };
    try {
      await closeLeftoverTabs();
      await clickTab("chat");
      await openDocReadme();
      await clickLink('a[href="#file/docs/README.md"][data-anchor="where-the-api-is-designed"]');
      expect(selected()).toEqual(["docs/README.md"]);
      expect(scrolled.at(-1)).toEqual({ id: "where-the-api-is-designed", block: "start" });

      await clickLink('a[href="#file/docs/adr/0009-project-sessions.md"][data-anchor="adr-9"]');
      expect(selected()).toEqual(["docs/adr/0009-project-sessions.md"]);
      expect(scrolled.at(-1)).toEqual({ id: "adr-9", block: "start" });
    } finally {
      if (original === undefined) delete proto.scrollIntoView;
      else proto.scrollIntoView = original;
      await closeLeftoverTabs();
      await clickTab("chat");
    }
  });

  test("a relative directory link opens Files, explores ancestors and reveals the directory row", async () => {
    const scrolled: { path?: string; block?: string }[] = [];
    const proto = Element.prototype as any;
    const original = proto.scrollIntoView;
    proto.scrollIntoView = function (this: HTMLElement, opts?: { block?: string }) {
      scrolled.push({ path: this.dataset.path, block: opts?.block });
    };
    try {
      await closeLeftoverTabs();
      await clickTab("chat");
      await chooseBoard(PROJECT, "build");
      await clickTab("files");
      (document.querySelector('#files-tab .tree-node[data-path="README.md"]') as HTMLElement).click();
      await settle();
      expect(selected()).toEqual(["README.md"]);
      await clickLink('a[href="#file/docs/README.md"]');
      expect(selected()).toEqual(["docs/README.md"]);

      await clickTab("files");
      const filter = $("files-tab").querySelector(".files-filter-input") as HTMLInputElement;
      filter.value = "zzz";
      filter.dispatchEvent(new Event("input"));
      await settle();
      ($("files-tab").querySelector('.files-toggle-btn[data-view="changes"]') as HTMLElement).click();
      await settle();
      expect($("files-tab").querySelector(".changes-view")).not.toBeNull();
      await clickTab("docs/README.md");

      const treeCalls = (dir: string) =>
        requests.filter(
          (r) =>
            r.startsWith("/api/session/tree") &&
            (new URLSearchParams(r.split("?")[1] || "").get("path") || "") === dir,
        ).length;
      const docsBefore = treeCalls("docs");
      const apiBefore = treeCalls("docs/api");
      await clickLink('a[href="#dir/docs/api"]');
      expect(selected()).toEqual(["files"]);
      expect(shown()).toEqual(["files-tab"]);
      expect(tabIdsInStrip().filter((id) => id === "files")).toHaveLength(1);
      expect(treeCalls("docs")).toBe(docsBefore + 1);
      expect(treeCalls("docs/api")).toBe(apiBefore + 1);
      expect(($("files-tab").querySelector(".files-filter-input") as HTMLInputElement).value).toBe("");
      expect($("files-tab").querySelector(".changes-view")).toBeNull();
      expect($("files-tab").querySelector('.tree-node[data-path="docs/README.md"]')).not.toBeNull();
      expect($("files-tab").querySelector('.tree-node[data-path="docs/api"]')).not.toBeNull();
      expect(scrolled.at(-1)).toEqual({ path: "docs/api", block: "nearest" });

      await clickTab("docs/README.md");
      const beforeRetry = requests.filter((r) => r.startsWith("/api/session/tree")).length;
      await clickLink('a[href="#dir/docs/api"]');
      expect(requests.filter((r) => r.startsWith("/api/session/tree")).length).toBe(beforeRetry);
      expect(selected()).toEqual(["files"]);
      expect(scrolled.at(-1)).toEqual({ path: "docs/api", block: "nearest" });
    } finally {
      if (original === undefined) delete proto.scrollIntoView;
      else proto.scrollIntoView = original;
      await closeLeftoverTabs();
      await clickTab("chat");
    }
  });

  test("directory link failure leaves no spinner and shows the tree error", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await chooseBoard(PROJECT, "build");
    await openDocReadme();
    treeFailureDir = "docs/api";
    try {
      await clickLink('a[href="#dir/docs/api"]');
      expect(selected()).toEqual(["files"]);
      expect(shown()).toEqual(["files-tab"]);
      expect($("files-tab").querySelector(".spinner")).toBeNull();
      expect($("files-tab").querySelector('.tree-node[data-path="docs/api"]')).not.toBeNull();
      expect(!!$("files-tab").querySelector('.tree-node[data-path="docs/api/README.md"]')).toBe(false);
    } finally {
      treeFailureDir = null;
      await closeLeftoverTabs();
      await clickTab("chat");
    }
  });

  test("a #dir/ traversal href opens nothing", async () => {
    await closeLeftoverTabs();
    await clickTab("chat");
    await openDocReadme();
    const before = requests.filter((r) => r.startsWith("/api/session/tree") || r.startsWith("/api/session/file")).length;
    const bad = document.createElement("a");
    bad.setAttribute("href", "#dir/..%2Fsecrets");
    $("file-tab").appendChild(bad);
    bad.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await settle();
    expect(requests.filter((r) => r.startsWith("/api/session/tree") || r.startsWith("/api/session/file")).length).toBe(before);
    expect(shown()).toEqual(["file-tab"]);
    expect(selected()).toEqual(["docs/README.md"]);
    await closeLeftoverTabs();
    await clickTab("chat");
  });

  test("chat drafts are stored per project and board", async () => {
    const buildKey = `harness:draft:${PROJECT}:build`;
    const reviewKey = `harness:draft:${PROJECT}:review`;
    const input = $("chat-input") as HTMLTextAreaElement;
    localStorage.removeItem(buildKey);
    localStorage.removeItem(reviewKey);
    await chooseBoard(PROJECT, "build");
    input.value = "build draft";
    input.dispatchEvent(new Event("input"));
    expect(localStorage.getItem(buildKey)).toBe("build draft");
    expect(localStorage.getItem(`harness:draft:${PROJECT}`)).toBeNull();

    await chooseBoard(PROJECT, "review");
    expect(input.value).toBe("");
    input.value = "review draft";
    input.dispatchEvent(new Event("input"));
    expect(localStorage.getItem(reviewKey)).toBe("review draft");
    expect(localStorage.getItem(buildKey)).toBe("build draft");

    await chooseBoard(PROJECT, "build");
    expect(input.value).toBe("build draft");
    input.value = "";
    input.dispatchEvent(new Event("input"));
    expect(localStorage.getItem(buildKey)).toBeNull();

    await chooseBoard(PROJECT, "review");
    expect(input.value).toBe("review draft");
    input.value = "";
    input.dispatchEvent(new Event("input"));
    expect(localStorage.getItem(reviewKey)).toBeNull();
    await chooseBoard(PROJECT, "build");
  });

  test("switching board reconnects the session stream and resets chat state", async () => {
    const buildKey = `harness:draft:${PROJECT}:build`;
    const reviewKey = `harness:draft:${PROJECT}:review`;
    const input = $("chat-input") as HTMLTextAreaElement;
    localStorage.removeItem(buildKey);
    localStorage.removeItem(reviewKey);
    try {
      await clickTab("chat");
      await chooseBoard(PROJECT, "build");
      const oldWs = live.filter((s) => s.path === "/ws/session").at(-1)!;
      const oldOnMessage = oldWs.onmessage!;
      oldWs.onopen?.();
      const buildStatus = { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 2, files: [] };
      oldWs.push({ type: "status", ts: "2026-12-24T05:00:00Z", data: buildStatus });
      oldWs.push({ type: "entry", ts: "2026-12-24T05:00:00Z", data: { entry: { at: "2026-12-24T05:00:00Z", kind: "user", text: "build board message" } } });
      await settle();
      expect($("chat-transcript").textContent).toContain("build board message");
      expect($("chat-branch").textContent).toBe("main");
      expect($("chat-dirty").textContent).toBe("+2 dirty");
      expect($("chat-conn").textContent).toBe("busy");
      expect($("chat-send").textContent).toBe("Stop");
      expect(($("chat-queue-toggle") as HTMLButtonElement).hidden).toBe(false);

      input.value = "build history message";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(input.value).toBe("");
      input.value = "/unknown-command";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect($("chat-error").hidden).toBe(false);
      expect($("chat-error").textContent).toContain("Unknown command");

      await clickTab("files");
      oldWs.push({ type: "status", ts: "2026-12-24T05:00:01Z", data: buildStatus });
      await settle();
      expect(document.querySelector('#tabstrip .tab-item[data-id="chat"]')!.classList.contains("cue-working")).toBe(true);
      (document.querySelector('#files-tab .tree-node[data-path="go.mod"]') as HTMLElement).click();
      await settle();
      expect(selected()).toEqual(["go.mod"]);
      localStorage.setItem(reviewKey, "review draft");

      await chooseBoard(PROJECT, "review");
      const newWs = live.filter((s) => s.path === "/ws/session").at(-1)!;
      expect(oldWs.closed).toBe(true);
      expect(newWs).not.toBe(oldWs);
      const newUrl = new URL(newWs.url);
      expect(newUrl.searchParams.get("project")).toBe(PROJECT);
      expect(newUrl.searchParams.get("board")).toBe("review");
      expect(input.value).toBe("review draft");
      expect(tabIdsInStrip()).not.toContain("go.mod");
      expect($("chat-transcript").textContent).toBe("");
      expect($("chat-branch").textContent).toBe("");
      expect($("chat-branch").hidden).toBe(true);
      expect($("chat-dirty").textContent).toBe("");
      expect($("chat-error").hidden).toBe(true);
      expect($("chat-error").textContent).toBe("");
      expect($("chat-conn").textContent).toBe("offline");
      expect($("chat-send").textContent).toBe("Send");
      expect($("chat-send").classList.contains("danger")).toBe(false);
      expect(($("chat-queue-toggle") as HTMLButtonElement).hidden).toBe(true);
      expect(document.querySelector('#tabstrip .tab-item[data-id="chat"]')!.classList.contains("cue-working")).toBe(false);

      input.value = "";
      input.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }));
      expect(input.value).toBe("");

      oldOnMessage({ data: JSON.stringify({ type: "entry", ts: "2026-12-24T05:00:02Z", data: { entry: { at: "2026-12-24T05:00:02Z", kind: "user", text: "stale build message" } } }) });
      oldOnMessage({ data: JSON.stringify({ type: "status", ts: "2026-12-24T05:00:02Z", data: { ...buildStatus, branch: "stale-branch" } }) });
      await settle();
      expect($("chat-transcript").textContent).not.toContain("stale build message");
      expect($("chat-branch").textContent).toBe("");

      newWs.onopen?.();
      newWs.push({ type: "status", ts: "2026-12-24T05:00:03Z", data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "review-branch", dirty: 0, files: [] } });
      newWs.push({ type: "entry", ts: "2026-12-24T05:00:03Z", data: { entry: { at: "2026-12-24T05:00:03Z", kind: "user", text: "review board message" } } });
      await settle();
      expect($("chat-transcript").textContent).toContain("review board message");
      expect($("chat-transcript").textContent).not.toContain("build board message");
      expect($("chat-branch").textContent).toBe("review-branch");
      expect($("chat-dirty").textContent).toBe("clean");
    } finally {
      localStorage.removeItem(buildKey);
      localStorage.removeItem(reviewKey);
      await chooseBoard(PROJECT, "build");
      await clickTab("chat");
    }
  });

  test("the chat header labels the active board and session verbs send it", async () => {
    const input = $("chat-input") as HTMLTextAreaElement;
    const originalConfirm = window.confirm;
    try {
      await clickTab("chat");
      await chooseBoard(PROJECT, "build");
      expect($("chat-board").textContent).toBe(`${PROJECT} · build`);
      await chooseBoard(PROJECT, "review");
      expect($("chat-board").textContent).toBe(`${PROJECT} · review`);

      const ws = live.filter((s) => s.path === "/ws/session").at(-1)!;
      ws.onopen?.();
      requests.length = 0;
      const query = `project=${encodeURIComponent(PROJECT)}&board=review`;

      ws.push({ type: "status", ts: "2026-12-24T06:00:00Z", data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "review-branch", dirty: 0, files: [] } });
      await settle();
      input.value = "";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/abort?${query}`);

      ws.push({ type: "status", ts: "2026-12-24T06:00:01Z", data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "review-branch", dirty: 0, files: [] } });
      await settle();
      (window as any).confirm = () => true;

      input.value = "/new";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/new?${query}`);

      input.value = "/compact";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/compact?${query}`);

      input.value = "/reset main";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/reset?${query}`);

      input.value = "/model fast";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/model?${query}`);

      input.value = "hello review board";
      ($("chat-send") as HTMLButtonElement).click();
      await settle();
      expect(requests).toContain(`/api/session/messages?${query}`);
    } finally {
      window.confirm = originalConfirm;
      await chooseBoard(PROJECT, "build");
      await clickTab("chat");
    }
  });

  test("the session seat names the active board", async () => {
    const seat = () => $("session-seat-container").querySelector(".session-seat") as HTMLButtonElement;
    try {
      await clickTab("chat");
      await chooseBoard(PROJECT, "build");
      expect(seat().getAttribute("aria-label")).toBe("Session idle · build");
      expect(seat().getAttribute("title")).toBe("Session idle · build");

      const ws = live.filter((s) => s.path === "/ws/session").at(-1)!;
      ws.onopen?.();
      ws.push({ type: "status", ts: "2026-12-24T06:10:00Z", data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
      await settle();
      expect(seat().className).toContain("working");
      expect(seat().getAttribute("aria-label")).toBe("Session working · build");
      expect(seat().getAttribute("title")).toBe("Session working · build");

      await clickTab("files");
      ws.push({ type: "status", ts: "2026-12-24T06:10:01Z", data: { project: PROJECT, live: true, busy: true, model: "reasoning", branch: "main", dirty: 0, files: [] } });
      await settle();
      ws.push({ type: "status", ts: "2026-12-24T06:10:02Z", data: { project: PROJECT, live: true, busy: false, model: "reasoning", branch: "main", dirty: 0, files: [] } });
      await settle();
      expect(seat().className).toContain("replied");
      expect(seat().getAttribute("aria-label")).toBe("Session replied · build");
      expect(seat().getAttribute("title")).toBe("Session replied · build");

      await chooseBoard(PROJECT, "review");
      expect(seat().className).toContain("idle");
      expect(seat().getAttribute("aria-label")).toBe("Session idle · review");
      expect(seat().getAttribute("title")).toBe("Session idle · review");
    } finally {
      await chooseBoard(PROJECT, "build");
      await clickTab("chat");
    }
  });
});

describe("chat model select wiring", () => {
  const sessionWS = () => live.filter((s) => s.path === "/ws/session").at(-1)!;
  const status = (model: string) => ({ project: PROJECT, live: true, busy: false, model, branch: "main", dirty: 0, files: [] });
  const select = () => $("chat-model") as HTMLSelectElement;
  const modelCalls = () => modelRequests.filter((r) => r.path.startsWith("/api/session/model?project="));

  test("the chat header shows the configured models in a select left of the connection pill", async () => {
    const ws = sessionWS();
    ws.onopen?.();
    ws.push({ type: "status", ts: "2026-12-24T04:20:00Z", data: status("reasoning") });
    await settle();
    const el = select();
    expect(el.tagName).toBe("SELECT");
    expect(el.hidden).toBe(false);
    expect(Array.from(el.options).map((o) => o.value)).toEqual(["fast", "reasoning"]);
    expect(el.value).toBe("reasoning");
    expect(el.previousElementSibling!.className).toBe("chat-spacer");
    expect(el.nextElementSibling!.id).toBe("chat-conn");
  });

  test("choosing a model PUTs the session model endpoint and takes the new model from the returned status", async () => {
    const before = modelCalls().length;
    const el = select();
    el.value = "fast";
    el.dispatchEvent(new Event("change", { bubbles: true }));
    await settle();
    const calls = modelCalls();
    expect(calls).toHaveLength(before + 1);
    expect(calls.at(-1)!.method).toBe("PUT");
    expect(calls.at(-1)!.path).toBe(`/api/session/model?project=${encodeURIComponent(PROJECT)}&board=build`);
    expect(calls.at(-1)!.body).toEqual({ model: "fast" });
    expect(el.value).toBe("fast");
  });

  test("a failed model switch shows the error and restores the last good model", async () => {
    const ws = sessionWS();
    ws.push({ type: "status", ts: "2026-12-24T04:21:00Z", data: status("reasoning") });
    await settle();
    const el = select();
    expect(el.value).toBe("reasoning");
    el.value = "fast";
    modelFailure = "unknown model";
    try {
      el.dispatchEvent(new Event("change", { bubbles: true }));
      await settle();
    } finally {
      modelFailure = null;
    }
    expect($("chat-error").textContent).toBe("model_failed: unknown model");
    expect($("chat-error").hidden).toBe(false);
    expect(el.value).toBe("reasoning");
  });

  test("re-rendering status does not send a model request", async () => {
    const ws = sessionWS();
    ws.push({ type: "status", ts: "2026-12-24T04:22:00Z", data: status("reasoning") });
    await settle();
    const before = modelCalls().length;
    ws.push({ type: "status", ts: "2026-12-24T04:22:01Z", data: status("reasoning") });
    ws.push({ type: "status", ts: "2026-12-24T04:22:02Z", data: status("reasoning") });
    await settle();
    expect(modelCalls()).toHaveLength(before);
    expect($("chat-model").hidden).toBe(false);
  });

  test("a reconnect status re-syncs the select to the stream's model", async () => {
    const ws = sessionWS();
    const el = select();
    el.value = "fast";
    expect(el.value).toBe("fast");
    const before = modelCalls().length;
    ws.push({ type: "status", ts: "2026-12-24T04:23:00Z", data: status("reasoning") });
    await settle();
    expect(el.value).toBe("reasoning");
    expect(modelCalls()).toHaveLength(before);
  });

  test("no configured models hides the model select", async () => {
    healthModels = [];
    try {
      await chooseBoard(PROJECT, "build");
      const ws = sessionWS();
      ws.onopen?.();
      ws.push({ type: "status", ts: "2026-12-24T04:24:00Z", data: status("") });
      await settle();
      expect($("chat-model").hidden).toBe(true);
    } finally {
      healthModels = ["fast", "reasoning"];
    }
  });
});

describe("board zoom wiring", () => {
  const level = () => $("board").style.getPropertyValue("--board-zoom");
  const label = () => $("zoom").querySelector(".zoom-level")!.textContent;
  const stored = () => JSON.parse(localStorage.getItem(`harness:zoom:${PROJECT}`)!).zoom;
  const button = (zoom: string) => $("zoom").querySelector(`[data-zoom="${zoom}"]`) as HTMLElement;

  test("a seeded zoom record restores the level and label before any interaction", () => {
    expect(level()).toBe("1.25");
    expect(label()).toBe("125%");
  });

  test("the control steps in and out, updates the label and persists to the project key", async () => {
    button("in").click();
    await settle();
    expect(level()).toBe("1.5");
    expect(label()).toBe("150%");
    expect(stored()).toBe(1.5);
    button("out").click();
    await settle();
    expect(level()).toBe("1.25");
    expect(label()).toBe("125%");
    expect(stored()).toBe(1.25);
  });

  test("reset returns to 100% and fit floors at 50% for a narrow board", async () => {
    button("reset").click();
    await settle();
    expect(level()).toBe("1");
    expect(label()).toBe("100%");
    expect(stored()).toBe(1);
    Object.defineProperty($("board"), "clientWidth", { value: 100, configurable: true });
    button("fit").click();
    await settle();
    expect(level()).toBe("0.5");
    expect(label()).toBe("50%");
    delete ($("board") as any).clientWidth;
    button("reset").click();
    await settle();
    expect(level()).toBe("1");
  });

  test("ctrl wheel over the board zooms and cancels the browser gesture while plain wheel scrolls", async () => {
    // happy-dom's WheelEvent drops modifier keys from its init, so set them explicitly.
    const wheel = (opts: { deltaY: number; ctrlKey?: boolean; metaKey?: boolean; clientX?: number; clientY?: number }) => {
      const ev = new WheelEvent("wheel", { deltaY: opts.deltaY, cancelable: true, bubbles: true });
      for (const key of ["ctrlKey", "metaKey", "clientX", "clientY"] as const) {
        if (key in opts) Object.defineProperty(ev, key, { value: opts[key], configurable: true });
      }
      return ev;
    };
    const ctrlWheel = wheel({ deltaY: -100, ctrlKey: true, clientX: 50, clientY: 50 });
    $("board").dispatchEvent(ctrlWheel);
    await settle();
    expect(ctrlWheel.defaultPrevented).toBe(true);
    expect(level()).toBe("1.22");
    expect(label()).toBe("122%");
    expect(stored()).toBe(1.22);

    const plainWheel = wheel({ deltaY: 100 });
    $("board").dispatchEvent(plainWheel);
    await settle();
    expect(plainWheel.defaultPrevented).toBe(false);
    expect(level()).toBe("1.22");

    const metaWheel = wheel({ deltaY: 100, metaKey: true });
    $("board").dispatchEvent(metaWheel);
    await settle();
    expect(metaWheel.defaultPrevented).toBe(true);
    expect(level()).toBe("1");
    button("reset").click();
    await settle();
  });

  test("the - + = 0 keys change the level on the board and leave browser combos alone", async () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "-", bubbles: true }));
    await settle();
    expect(level()).toBe("0.75");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "=", bubbles: true }));
    await settle();
    expect(level()).toBe("1");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "+", bubbles: true }));
    await settle();
    expect(level()).toBe("1.25");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "0", bubbles: true }));
    await settle();
    expect(level()).toBe("1");

    const metaPlus = new KeyboardEvent("keydown", { key: "+", metaKey: true, bubbles: true, cancelable: true });
    document.dispatchEvent(metaPlus);
    await settle();
    expect(metaPlus.defaultPrevented).toBe(false);
    expect(level()).toBe("1");
    const ctrlMinus = new KeyboardEvent("keydown", { key: "-", ctrlKey: true, bubbles: true, cancelable: true });
    document.dispatchEvent(ctrlMinus);
    await settle();
    expect(ctrlMinus.defaultPrevented).toBe(false);
    expect(level()).toBe("1");
  });

  test("a palette row changes the level and closes the palette", async () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "+", bubbles: true }));
    await settle();
    expect(level()).toBe("1.25");
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = "Reset zoom";
    input.dispatchEvent(new Event("input"));
    const item = [...document.querySelectorAll("#palette-list .palette-item")].find((b) => b.textContent!.includes("Reset zoom")) as HTMLElement;
    item.click();
    await settle();
    expect($("palette").hidden).toBe(true);
    expect(level()).toBe("1");
  });
});

describe("board navigator wiring", () => {
  const reselect = async () => {
    await chooseBoard(PROJECT, "build");
  };
  const measure = (contentWidth: number, contentHeight: number, clientWidth: number, clientHeight: number) => {
    const board = $("board");
    const canvas = $("board-canvas");
    for (const [key, value] of Object.entries({ scrollWidth: contentWidth, scrollHeight: contentHeight, clientWidth, clientHeight })) {
      Object.defineProperty(board, key, { value, configurable: true });
    }
    const zoom = () => Number(board.style.getPropertyValue("--board-zoom")) || 1;
    Object.defineProperty(canvas, "offsetWidth", { configurable: true, get: () => contentWidth / zoom() });
    Object.defineProperty(canvas, "offsetHeight", { configurable: true, get: () => contentHeight / zoom() });
  };
  const staleScroll = (width: number, height: number) => {
    const board = $("board");
    Object.defineProperty(board, "scrollWidth", { value: width, configurable: true });
    Object.defineProperty(board, "scrollHeight", { value: height, configurable: true });
  };
  const vp = () => $("navigator").querySelector(".nav-viewport")!;
  type FakeObserver = {
    cb: (entries: unknown[]) => void;
    observed: Element[];
    disconnected: number;
    observe(el: Element): void;
    disconnect(): void;
  };
  const fakeResizeObservers = () => {
    const saved = (globalThis as any).ResizeObserver;
    const instances: FakeObserver[] = [];
    class FakeResizeObserver {
      cb: (entries: unknown[]) => void;
      observed: Element[] = [];
      disconnected = 0;
      constructor(cb: (entries: unknown[]) => void) {
        this.cb = cb;
        instances.push(this);
      }
      observe(el: Element) {
        this.observed.push(el);
      }
      disconnect() {
        this.disconnected++;
      }
    }
    (globalThis as any).ResizeObserver = FakeResizeObserver;
    return {
      instances,
      restore: () => {
        if (saved === undefined) delete (globalThis as any).ResizeObserver;
        else (globalThis as any).ResizeObserver = saved;
      },
    };
  };
  const stubColumnHeights = (height: number) => {
    const columns = [...$("board-canvas").querySelectorAll(".column")] as HTMLElement[];
    for (const col of columns) {
      col.getBoundingClientRect = () =>
        ({
          left: 0,
          top: 0,
          right: 300,
          bottom: height,
          width: 300,
          height,
          x: 0,
          y: 0,
          toJSON: () => ({}),
        }) as DOMRect;
    }
    return columns;
  };
  const freshColumns = (next: Element[], previous: Element[]) => next.every((col) => !previous.includes(col));
  const setZoomRecord = (record: unknown) => localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify(record));

  test("late column growth rebuilds the navigator marks and viewport", async () => {
    const fake = fakeResizeObservers();
    try {
      setZoomRecord({ zoom: 1.25 });
      measure(1000, 500, 300, 200);
      await reselect();
      const observer = fake.instances[fake.instances.length - 1];
      expect(observer).toBeDefined();
      stubColumnHeights(100);
      observer.cb([]);
      await settle();
      expect($("navigator").querySelector(".nav-col")!.getAttribute("height")).toBe("20");
      expect(vp().getAttribute("height")).toBe("40");

      measure(1000, 800, 300, 200);
      stubColumnHeights(600);
      observer.cb([]);
      await settle();
      const marks = [...$("navigator").querySelectorAll(".nav-col")];
      expect(marks.length).toBeGreaterThan(0);
      expect(marks[0].getAttribute("height")).toBe("105");
      expect(vp().getAttribute("height")).toBe("35");
    } finally {
      fake.restore();
      setZoomRecord({ zoom: 1.25 });
      await reselect();
    }
  });

  test("board re-render observes the replacement columns", async () => {
    const fake = fakeResizeObservers();
    try {
      await reselect();
      const first = fake.instances[0];
      expect(first).toBeDefined();
      const firstCanvas = $("board-canvas");
      const firstColumns = [...firstCanvas.querySelectorAll(".column")];
      expect(firstColumns.length).toBeGreaterThan(0);
      expect(first.observed).toContain(firstCanvas);
      for (const col of firstColumns) expect(first.observed).toContain(col);

      await reselect();
      const second = fake.instances[1];
      expect(second).toBeDefined();
      expect(first.disconnected).toBeGreaterThan(0);
      const nextCanvas = $("board-canvas");
      const nextColumns = [...nextCanvas.querySelectorAll(".column")];
      expect(nextCanvas).toBe(firstCanvas);
      expect(nextColumns.length).toBeGreaterThan(0);
      expect(freshColumns(nextColumns, firstColumns)).toBe(true);
      expect(second.observed).toContain(nextCanvas);
      for (const col of nextColumns) expect(second.observed).toContain(col);
      for (const col of firstColumns) expect(second.observed).not.toContain(col);
    } finally {
      fake.restore();
      await reselect();
    }
  });

  test("late column growth re-evaluates navigator visibility", async () => {
    const fake = fakeResizeObservers();
    try {
      setZoomRecord({ zoom: 1.25 });
      measure(200, 100, 300, 200);
      await reselect();
      expect($("navigator").hidden).toBe(true);
      const observer = fake.instances[fake.instances.length - 1];
      measure(1000, 500, 300, 200);
      observer.cb([]);
      await settle();
      expect($("navigator").hidden).toBe(false);
      expect($("navigator").querySelector(".nav-map")).not.toBeNull();

      setZoomRecord({ zoom: 1.25, navigator: { visible: false } });
      measure(200, 100, 300, 200);
      await reselect();
      expect($("navigator").hidden).toBe(true);
      const hiddenObserver = fake.instances[fake.instances.length - 1];
      expect(hiddenObserver).not.toBe(observer);
      measure(1000, 500, 300, 200);
      hiddenObserver.cb([]);
      await settle();
      expect($("navigator").hidden).toBe(true);
      expect($("navigator").innerHTML).toBe("");
    } finally {
      fake.restore();
      setZoomRecord({ zoom: 1.25 });
      await reselect();
    }
  });

  test("board growth in report view does not reveal the navigator", async () => {
    const fake = fakeResizeObservers();
    try {
      setZoomRecord({ zoom: 1.25, navigator: { visible: true, pinned: true } });
      measure(1000, 500, 300, 200);
      await reselect();
      expect($("navigator").hidden).toBe(false);
      const boardObserver = fake.instances.find((inst) => inst.observed.includes($("board-canvas")));
      expect(boardObserver).toBeDefined();
      await clickPaletteAction("report", "open-report");
      expect($("report-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("navigator").hidden).toBe(true);

      measure(1400, 900, 300, 200);
      boardObserver!.cb([]);
      await settle();
      expect($("navigator").hidden).toBe(true);
    } finally {
      if (!$("report-view").hidden) {
        ($("report-view").querySelector("[data-action='back-to-board']") as HTMLElement).click();
        await settle();
      }
      fake.restore();
      setZoomRecord({ zoom: 1.25 });
      await reselect();
    }
  });

  test("a seeded zoom record renders the navigator for an overflowing board and scroll updates the viewport", async () => {
    measure(1000, 500, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    const nav = $("navigator");
    expect(nav.hidden).toBe(false);
    expect(nav.querySelector(".nav-map")).not.toBeNull();
    expect(nav.querySelectorAll(".nav-col").length).toBeGreaterThanOrEqual(2);
    expect(nav.querySelectorAll(".nav-card").length).toBe(1);
    expect(vp().getAttribute("x")).toBe("0");
    expect(vp().getAttribute("y")).toBe("0");
    expect(vp().getAttribute("width")).toBe("60");
    expect(vp().getAttribute("height")).toBe("40");

    ($("board") as HTMLElement).scrollLeft = 100;
    ($("board") as HTMLElement).scrollTop = 50;
    $("board").dispatchEvent(new Event("scroll"));
    await settle();
    expect(vp().getAttribute("x")).toBe("20");
    expect(vp().getAttribute("y")).toBe("10");
    expect(vp().getAttribute("width")).toBe("60");
    expect(vp().getAttribute("height")).toBe("40");
    expect(nav.querySelectorAll(".nav-card").length).toBe(1);
  });

  test("navigator viewport uses the laid-out board when scroll size stays large", async () => {
    setZoomRecord({ zoom: 1.25 });
    measure(1000, 500, 300, 200);
    staleScroll(4000, 3000);
    await reselect();
    expect(vp().getAttribute("width")).toBe("60");
    expect(vp().getAttribute("height")).toBe("40");
  });

  test("navigator click drag and pan use the laid-out board when scroll size stays large", async () => {
    setZoomRecord({ zoom: 1.25 });
    measure(1000, 500, 300, 200);
    staleScroll(4000, 3000);
    await reselect();
    const board = $("board") as HTMLElement;
    const nav = $("navigator");
    board.scrollLeft = 0;
    board.scrollTop = 0;
    nav.dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: 100, clientY: 50 }));
    await settle();
    expect(board.scrollLeft).toBe(350);
    expect(board.scrollTop).toBe(150);

    board.scrollLeft = 400;
    board.scrollTop = 200;
    $("board").dispatchEvent(new Event("scroll"));
    await settle();
    const viewportEl = nav.querySelector(".nav-viewport")!;
    const pointer = (type: string, x: number, y: number) => {
      const ev = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y });
      Object.defineProperty(ev, "pointerId", { value: 1 });
      return ev;
    };
    viewportEl.dispatchEvent(pointer("pointerdown", 100, 100));
    window.dispatchEvent(pointer("pointermove", 120, 105));
    window.dispatchEvent(pointer("pointerup", 120, 105));
    nav.dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: 10, clientY: 10 }));
    await settle();
    expect(board.scrollLeft).toBe(500);
    expect(board.scrollTop).toBe(225);

    board.scrollLeft = 600;
    board.scrollTop = 250;
    nav.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowRight", bubbles: true, cancelable: true }));
    await settle();
    expect(board.scrollLeft).toBe(700);
    nav.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true, cancelable: true }));
    await settle();
    expect(board.scrollTop).toBe(300);
  });

  test("threads overlay uses the laid-out board size when scroll size stays large", async () => {
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    const depBoard = {
      ...BOARD,
      columns: BOARD.columns.map((col) =>
        col.id === "build" ? { ...col, ready: [{ ...ACTIVE_CARD, depends_on: [ID] }] } : col,
      ),
    };
    setZoomRecord({ zoom: 1.25 });
    measure(1000, 500, 300, 200);
    staleScroll(4000, 3000);
    boardWS.push({ type: "board", seq: 90, data: { board: depBoard } });
    await settle();
    const card = $("board").querySelector(`.card[data-id="${ACTIVE}"]`) as HTMLElement;
    expect(card).not.toBeNull();
    card.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
    const threads = document.getElementById("threads") as HTMLElement;
    expect(threads).not.toBeNull();
    expect(threads.style.width).toBe("1000px");
    expect(threads.style.height).toBe("500px");
    card.dispatchEvent(new MouseEvent("mouseout", { bubbles: true }));
    boardWS.push({ type: "board", seq: 91, data: { board: BOARD } });
    await settle();
  });

  test("board sizer wraps the canvas and takes the zoomed canvas size", async () => {
    expect($("board").querySelector(":scope > #board-sizer")).not.toBeNull();
    expect($("board-sizer").querySelector(":scope > #board-canvas")).not.toBeNull();
    const board = $("board");
    const canvas = $("board-canvas");
    setZoomRecord({ zoom: 1.25 });
    Object.defineProperty(board, "scrollWidth", { value: 4000, configurable: true });
    Object.defineProperty(board, "scrollHeight", { value: 3000, configurable: true });
    Object.defineProperty(board, "clientWidth", { value: 300, configurable: true });
    Object.defineProperty(board, "clientHeight", { value: 200, configurable: true });
    Object.defineProperty(canvas, "offsetWidth", { value: 800, configurable: true });
    Object.defineProperty(canvas, "offsetHeight", { value: 400, configurable: true });
    await reselect();
    const sizer = $("board-sizer") as HTMLElement;
    expect(sizer.style.width).toBe("1000px");
    expect(sizer.style.height).toBe("500px");
    ($("zoom").querySelector('button[data-zoom="reset"]') as HTMLElement).click();
    await settle();
    expect(sizer.style.width).toBe("800px");
    expect(sizer.style.height).toBe("400px");
  });

  test("board scroll clamps to the laid-out board after the canvas shrinks", async () => {
    const fake = fakeResizeObservers();
    try {
      setZoomRecord({ zoom: 1 });
      measure(2000, 1200, 300, 200);
      await reselect();
      const board = $("board") as HTMLElement;
      board.scrollLeft = 1500;
      board.scrollTop = 900;
      const observer = fake.instances[fake.instances.length - 1];
      expect(observer).toBeDefined();
      measure(1000, 600, 300, 200);
      observer.cb([]);
      await settle();
      expect(board.scrollLeft).toBe(700);
      expect(board.scrollTop).toBe(400);
    } finally {
      fake.restore();
      setZoomRecord({ zoom: 1 });
      await reselect();
    }
  });

  test("the navigator hides when the whole board fits and returns when it overflows", async () => {
    measure(1000, 500, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(false);

    measure(200, 100, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(true);

    measure(1000, 500, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(false);
  });

  test("a seeded hidden navigator stays hidden until visible is restored", async () => {
    measure(1000, 500, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25, navigator: { visible: false } }));
    await reselect();
    expect($("navigator").hidden).toBe(true);
    expect($("navigator").innerHTML).toBe("");

    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    expect($("navigator").hidden).toBe(false);
    expect(vp()).not.toBeNull();
  });

  test("opening the panel keeps #navigator inside #board-shell and repaints its viewport", async () => {
    measure(1000, 500, 400, 200);
    ($("board") as HTMLElement).scrollLeft = 100;
    ($("board") as HTMLElement).scrollTop = 50;
    if (!$("panel").hidden) {
      $("panel-toggle").click();
      await settle();
    }
    window.dispatchEvent(new Event("resize"));
    await settle();
    const nav = $("navigator");
    expect(nav.parentElement?.id).toBe("board-shell");
    expect(vp().getAttribute("width")).toBe("80");

    measure(1000, 500, 300, 200);
    $("panel-toggle").click();
    await settle();
    expect($("panel").hidden).toBe(false);
    expect(nav.parentElement?.id).toBe("board-shell");
    expect(vp().getAttribute("x")).toBe("20");
    expect(vp().getAttribute("y")).toBe("10");
    expect(vp().getAttribute("width")).toBe("60");
    expect(vp().getAttribute("height")).toBe("40");

    measure(1000, 500, 280, 200);
    $("panel-resize").dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: 900 }));
    window.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 900 }));
    window.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 900 }));
    await settle();
    expect(vp().getAttribute("width")).toBe("56");
  });

  test("clicking the navigator centres the board on that point", async () => {
    measure(1000, 500, 300, 200);
    const board = $("board") as HTMLElement;
    board.scrollLeft = 0;
    board.scrollTop = 0;
    window.dispatchEvent(new Event("resize"));
    await settle();
    const nav = $("navigator");
    expect(nav.hidden).toBe(false);
    nav.dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: 100, clientY: 50 }));
    await settle();
    expect(board.scrollLeft).toBe(350);
    expect(board.scrollTop).toBe(150);
    expect(vp().getAttribute("x")).toBe("70");
    expect(vp().getAttribute("y")).toBe("30");
  });

  test("dragging the viewport pans the board live and suppresses the trailing click", async () => {
    measure(1000, 500, 300, 200);
    const board = $("board") as HTMLElement;
    board.scrollLeft = 400;
    board.scrollTop = 200;
    $("board").dispatchEvent(new Event("scroll"));
    await settle();
    const nav = $("navigator");
    const viewportEl = nav.querySelector(".nav-viewport")!;
    const pointer = (type: string, x: number, y: number) => {
      const ev = new MouseEvent(type, { bubbles: true, cancelable: true, clientX: x, clientY: y });
      Object.defineProperty(ev, "pointerId", { value: 1 });
      return ev;
    };
    viewportEl.dispatchEvent(pointer("pointerdown", 100, 100));
    window.dispatchEvent(pointer("pointermove", 120, 105));
    window.dispatchEvent(pointer("pointerup", 120, 105));
    nav.dispatchEvent(new MouseEvent("click", { bubbles: true, clientX: 10, clientY: 10 }));
    await settle();
    expect(board.scrollLeft).toBe(500);
    expect(board.scrollTop).toBe(225);
    expect(vp().getAttribute("x")).toBe("100");
    expect(vp().getAttribute("y")).toBe("45");
  });

  test("arrow keys pan the board while #navigator has focus without moving card focus", async () => {
    const secondId = "11111111-2222-3333-4444-555555555555";
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    boardWS.push({
      type: "board",
      seq: 2,
      data: { board: { ...BOARD, closed: [...BOARD.closed, { id: secondId, title: "Second card", priority: "normal" }] } },
    });
    await settle();
    measure(1000, 500, 300, 200);
    const board = $("board") as HTMLElement;
    board.scrollLeft = 0;
    board.scrollTop = 0;
    window.dispatchEvent(new Event("resize"));
    await settle();
    const focusId = () => document.querySelector("#board .card.focus")?.getAttribute("data-id");
    if (!focusId()) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowDown", bubbles: true }));
      await settle();
    }
    if (focusId() === secondId) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "ArrowUp", bubbles: true }));
      await settle();
    }
    expect(focusId()).toBe(ACTIVE);

    const nav = $("navigator") as HTMLElement;
    nav.focus();
    expect(document.activeElement).toBe(nav);
    const press = async (key: string) => {
      nav.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
      await settle();
    };
    await press("ArrowRight");
    expect(board.scrollLeft).toBe(150);
    expect(board.scrollTop).toBe(0);
    expect(focusId()).toBe(ACTIVE);
    await press("ArrowDown");
    expect(board.scrollLeft).toBe(150);
    expect(board.scrollTop).toBe(100);
    expect(focusId()).toBe(ACTIVE);
    await press("ArrowLeft");
    expect(board.scrollLeft).toBe(0);
    expect(board.scrollTop).toBe(100);
    await press("ArrowUp");
    expect(board.scrollLeft).toBe(0);
    expect(board.scrollTop).toBe(0);
    expect(focusId()).toBe(ACTIVE);

    boardWS.push({ type: "board", seq: 3, data: { board: BOARD } });
    await settle();
  });


  test("the zoom control toggles the navigator and persists both zoom and visibility", async () => {
    measure(1000, 500, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    const record = () => JSON.parse(localStorage.getItem(`harness:zoom:${PROJECT}`)!);
    const toggle = () => $("zoom").querySelector("button[data-nav='toggle']") as HTMLElement;
    expect(toggle().getAttribute("aria-pressed")).toBe("true");
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");

    toggle().click();
    await settle();
    expect($("navigator").hidden).toBe(true);
    expect($("navigator").innerHTML).toBe("");
    expect(toggle().getAttribute("aria-pressed")).toBe("false");
    expect(toggle().getAttribute("aria-label")).toBe("Show navigator");
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: false } });

    ($("zoom").querySelector('button[data-zoom="reset"]') as HTMLElement).click();
    await settle();
    expect(record()).toEqual({ zoom: 1, navigator: { visible: false } });
    ($("zoom").querySelector('button[data-zoom="in"]') as HTMLElement).click();
    await settle();
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: false } });
    expect($("navigator").hidden).toBe(true);

    toggle().click();
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-pressed")).toBe("true");
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: true, pinned: true } });
  });

  test("the palette toggles the navigator and persists both fields", async () => {
    measure(1000, 500, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    const record = () => JSON.parse(localStorage.getItem(`harness:zoom:${PROJECT}`)!);
    const toggleNav = async () => {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
      const input = $("palette-input") as HTMLInputElement;
      input.value = "navigator";
      input.dispatchEvent(new Event("input"));
      await settle();
      const row = [...document.querySelectorAll("#palette-list .palette-item")].find((b) =>
        b.textContent!.includes("Toggle navigator"),
      ) as HTMLElement;
      expect(row).toBeDefined();
      expect(row.textContent).toContain("minimap");
      row.click();
      await settle();
      expect($("palette").hidden).toBe(true);
    };

    await toggleNav();
    expect($("navigator").hidden).toBe(true);
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: false } });
    expect($("zoom").querySelector("button[data-nav='toggle']")?.getAttribute("aria-pressed")).toBe("false");

    await toggleNav();
    expect($("navigator").hidden).toBe(false);
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: true, pinned: true } });
    expect($("zoom").querySelector("button[data-nav='toggle']")?.getAttribute("aria-pressed")).toBe("true");
  });

  test("an auto-hidden default navigator reads Show navigator and the first click shows it", async () => {
    measure(200, 100, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    const record = () => JSON.parse(localStorage.getItem(`harness:zoom:${PROJECT}`)!);
    const toggle = () => $("zoom").querySelector("button[data-nav='toggle']")!;
    expect($("navigator").hidden).toBe(true);
    expect(toggle().getAttribute("aria-pressed")).toBe("false");
    expect(toggle().getAttribute("aria-label")).toBe("Show navigator");

    toggle().click();
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect($("navigator").querySelector(".nav-map")).not.toBeNull();
    expect(toggle().getAttribute("aria-pressed")).toBe("true");
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: true, pinned: true } });

    toggle().click();
    await settle();
    expect($("navigator").hidden).toBe(true);
    expect($("navigator").innerHTML).toBe("");
    expect(toggle().getAttribute("aria-pressed")).toBe("false");
    expect(toggle().getAttribute("aria-label")).toBe("Show navigator");
    expect(record()).toEqual({ zoom: 1.25, navigator: { visible: false } });
  });

  test("an explicit show survives resize, panel toggle and reselect while the board fits", async () => {
    measure(200, 100, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    const toggle = () => $("zoom").querySelector("button[data-nav='toggle']")!;
    toggle().click();
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");

    measure(150, 90, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");

    $("panel-toggle").click();
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");

    await reselect();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");
    expect(JSON.parse(localStorage.getItem(`harness:zoom:${PROJECT}`)!)).toEqual({
      zoom: 1.25,
      navigator: { visible: true, pinned: true },
    });
  });

  test("resize between overflowing and fitting boards updates the toggle label both ways", async () => {
    measure(200, 100, 300, 200);
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    await reselect();
    const toggle = () => $("zoom").querySelector("button[data-nav='toggle']")!;
    expect($("navigator").hidden).toBe(true);
    expect(toggle().getAttribute("aria-pressed")).toBe("false");
    expect(toggle().getAttribute("aria-label")).toBe("Show navigator");

    measure(1000, 500, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(false);
    expect(toggle().getAttribute("aria-pressed")).toBe("true");
    expect(toggle().getAttribute("aria-label")).toBe("Hide navigator");

    measure(200, 100, 300, 200);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect($("navigator").hidden).toBe(true);
    expect(toggle().getAttribute("aria-pressed")).toBe("false");
    expect(toggle().getAttribute("aria-label")).toBe("Show navigator");
  });

});

describe("Closed tab wiring", () => {
  const secondId = "22222222-3333-4444-5555-666666666666";
  const reselect = async () => {
    await chooseBoard(PROJECT, "build");
  };
  const input = () => $("closed-tab").querySelector(".closed-filter-input") as HTMLInputElement;
  const filter = async (value: string) => {
    input().value = value;
    input().dispatchEvent(new Event("input", { bubbles: true }));
    await settle();
  };

  test("the strip shows Closed pinned with no close button and clicking it shows only the closed tab", async () => {
    const tab = document.querySelector('#tabstrip .tab-item[data-id="closed"]') as HTMLElement;
    expect(tab).not.toBeNull();
    expect(tab.classList.contains("pinned")).toBe(true);
    expect(tab.textContent).toContain("Closed 1");
    expect(tab.querySelector(".tab-close")).toBeNull();
    await clickTab("closed");
    expect(selected()).toEqual(["closed"]);
    expect(shown()).toEqual(["closed-tab"]);
    expect($("closed-tab").querySelector(`.card[data-id="${ID}"]`)).not.toBeNull();
    expect($("board-canvas").querySelector(`.card[data-id="${ID}"]`)).toBeNull();
  });

  test("a non-matching filter shows No matches and clearing it brings the row back", async () => {
    await filter("zzzz-no-such-card");
    expect($("closed-tab").querySelector(".empty")!.textContent).toBe("No matches");
    await filter("");
    expect($("closed-tab").querySelector(`.card[data-id="${ID}"]`)).not.toBeNull();
  });

  test("clicking a closed row opens a normal card tab", async () => {
    ($("closed-tab").querySelector(`.card[data-id="${ID}"]`) as HTMLElement).click();
    await settle();
    expect(selected()).toEqual([ID]);
    expect(shown()).toEqual(["card-tab"]);
    expect($("d-title").textContent).toContain(CARD.title);
  });

  test("a board push updates the Closed count without switching tabs", async () => {
    await clickTab("closed");
    const boardWS = live.find((s) => s.path === "/ws/board")!;
    boardWS.push({
      type: "board",
      seq: 4,
      data: { board: { ...BOARD, closed: [...BOARD.closed, { id: secondId, title: "Second closed card", priority: "normal" }] } },
    });
    await settle();
    expect(document.querySelector('#tabstrip .tab-item[data-id="closed"]')!.textContent).toContain("Closed 2");
    expect(selected()).toEqual(["closed"]);
    expect(shown()).toEqual(["closed-tab"]);
    expect($("closed-tab").querySelector(`.card[data-id="${secondId}"]`)).not.toBeNull();
    boardWS.push({ type: "board", seq: 5, data: { board: BOARD } });
    await settle();
    expect(document.querySelector('#tabstrip .tab-item[data-id="closed"]')!.textContent).toContain("Closed 1");
  });

  test("the closed-tab click handler opens a card tab", async () => {
    ($("closed-tab").querySelector(`.card[data-id="${ID}"]`) as HTMLElement).click();
    await settle();
    expect(selected()).toEqual([ID]);
    expect(shown()).toEqual(["card-tab"]);
    await clickTab("closed");
  });

  test("switching boards clears the closed filter", async () => {
    await filter("no-such-card-again");
    expect($("closed-tab").querySelector(".empty")!.textContent).toBe("No matches");
    await reselect();
    await clickTab("closed");
    expect(input().value).toBe("");
    expect($("closed-tab").querySelector(".empty")).toBeNull();
    expect($("closed-tab").querySelector(`.card[data-id="${ID}"]`)).not.toBeNull();
  });
});

describe("Family link wiring", () => {
  const secondId = "22222222-3333-4444-5555-666666666666";
  const tabIds = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
  const resetBoard = async () => {
    await chooseBoard(PROJECT, "build");
  };
  const setup = async () => {
    boardGate = null;
    boardGateStarted = null;
    crossCard = baseCrossCard();
    activeCard = ACTIVE_CARD;
    delete (ACTIVE_REF as any).parent;
    delete (ACTIVE_REF as any).children;
    delete (BOARD.closed[0] as any).parent;
    delete (BOARD.closed[0] as any).children;
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
    await resetBoard();
    $("notice").hidden = true;
    $("notice").textContent = "";
    requests.length = 0;
  };
  const cleanup = async () => {
    boardGate = null;
    boardGateStarted = null;
    delete (ACTIVE_REF as any).parent;
    delete (ACTIVE_REF as any).children;
    delete (BOARD.closed[0] as any).parent;
    delete (BOARD.closed[0] as any).children;
    crossCard = baseCrossCard();
    activeCard = ACTIVE_CARD;
    for (const id of tabIds()) {
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
    await clickTab("chat");
    await resetBoard();
    $("notice").hidden = true;
    $("notice").textContent = "";
    requests.length = 0;
  };
  const reloadFixtures = async () => {
    await chooseBoard(PROJECT, "build");
    requests.length = 0;
  };

  test("clicking a family chip on a card face opens the relative instead of the containing card", async () => {
    await setup();
    try {
      (ACTIVE_REF as any).parent = { id: ID, title: CARD.title, board: "build", column: "closed" };
      await reloadFixtures();
      const chip = document.querySelector(`#board .card[data-id="${ACTIVE}"] .family-chip`) as HTMLElement;
      expect(chip).not.toBeNull();
      expect(chip.dataset.id).toBe(ID);
      expect(chip.dataset.kind).toBe("parent");
      chip.click();
      await settle();
      expect(requests).toContain(`/api/cards/${ID}`);
      expect(requests).not.toContain(`/api/cards/${ACTIVE}`);
      expect(selected()).toEqual([ID]);
      expect(shown()).toEqual(["card-tab"]);
      expect($("d-title").textContent).toContain(CARD.title);
    } finally {
      await cleanup();
    }
  });

  test("clicking a family chip on another board switches board and opens the card tab", async () => {
    await setup();
    try {
      (ACTIVE_REF as any).children = [
        { id: CROSS, title: "Cross child", board: "review", column: "build", sub_column: "ready" },
      ];
      await reloadFixtures();
      const chip = document.querySelector(`#board .card[data-id="${ACTIVE}"] .family-chip`) as HTMLElement;
      expect(chip).not.toBeNull();
      expect(chip.dataset.board).toBe("review");
      expect(chip.textContent).toContain("review · build / ready");
      chip.click();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/review`);
      expect(requests).toContain("/api/boards?project=acme%2Ftools&board=review");
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(selected()).toEqual([CROSS]);
      expect(shown()).toEqual(["card-tab"]);
      expect($("d-title").textContent).toContain("Cross-board seat card");
    } finally {
      await cleanup();
    }
  });

  test("the card panel Family block lists Parent and Children and navigates", async () => {
    await setup();
    try {
      activeCard = {
        ...ACTIVE_CARD,
        parent: { id: ID, title: CARD.title, board: "build", column: "closed" },
        children: [{ id: CROSS, title: "Cross child", board: "review", column: "build", sub_column: "ready" }],
      };
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      const block = $("d-family");
      expect(block.innerHTML).toContain("Family");
      expect(block.innerHTML).toContain("Parent");
      expect(block.innerHTML).toContain("Children");
      expect(block.querySelector(`.family-chip[data-id="${ID}"]`)).not.toBeNull();
      expect(block.querySelector(`.family-chip[data-id="${CROSS}"]`)).not.toBeNull();
      requests.length = 0;
      (block.querySelector(`.family-chip[data-id="${ID}"]`) as HTMLElement).click();
      await settle();
      expect(requests).toContain(`/api/cards/${ID}`);
      expect(selected()).toEqual([ID]);
      expect(shown()).toEqual(["card-tab"]);
      expect($("d-title").textContent).toContain(CARD.title);
    } finally {
      await cleanup();
    }
  });

  test("closed-view family chips open a closed relative across boards", async () => {
    await setup();
    try {
      crossCard = { ...baseCrossCard(), column: "closed", position: { column: "closed", sub_column: "" } };
      (BOARD.closed[0] as any).children = [
        { id: CROSS, title: crossCard.title, board: "review", column: "closed" },
      ];
      await reloadFixtures();
      await clickTab("closed");
      const chip = $("closed-tab").querySelector(`.card[data-id="${ID}"] .family-chip`) as HTMLElement;
      expect(chip).not.toBeNull();
      expect(chip.dataset.id).toBe(CROSS);
      expect(chip.textContent).toContain("review · closed");
      requests.length = 0;
      chip.click();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/review`);
      expect(requests).toContain("/api/boards?project=acme%2Ftools&board=review");
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(selected()).toEqual([CROSS]);
      expect(shown()).toEqual(["card-tab"]);
      expect($("d-title").textContent).toContain(crossCard.title);
    } finally {
      await cleanup();
    }
  });

  test("a cross-board family link respects the unsaved-edit guard", async () => {
    await setup();
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    let originalEdit = "";
    try {
      (ACTIVE_REF as any).children = [
        { id: CROSS, title: "Cross child", board: "review", column: "build", sub_column: "ready" },
      ];
      await reloadFixtures();
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      const edit = $("d-edit") as HTMLTextAreaElement;
      originalEdit = edit.value;
      edit.value = "unsaved family draft";
      edit.dispatchEvent(new Event("input"));
      requests.length = 0;
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      const chip = document.querySelector(`#board .card[data-id="${ACTIVE}"] .family-chip`) as HTMLElement;
      expect(chip).not.toBeNull();
      chip.click();
      await settle();
      expect(prompts).toBe(1);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
      expect(requests).not.toContain(`/api/cards/${CROSS}`);
      expect(selected()).toEqual([ACTIVE]);
      expect(shown()).toEqual(["card-tab"]);
      expect(tabIds()).not.toContain(CROSS);
      expect(($("d-edit") as HTMLTextAreaElement).value).toBe("unsaved family draft");
    } finally {
      const edit = $("d-edit") as HTMLTextAreaElement;
      if (originalEdit && edit.value !== originalEdit) {
        edit.value = originalEdit;
        edit.dispatchEvent(new Event("input"));
        await settle();
      }
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      await cleanup();
    }
  });

  test("a superseded cross-board family switch is dropped", async () => {
    await setup();
    const mark = live.length;
    try {
      (ACTIVE_REF as any).children = [
        { id: CROSS, title: "Cross child", board: "review", column: "build", sub_column: "ready" },
      ];
      await reloadFixtures();
      let release = () => {};
      boardGate = new Promise<void>((resolve) => { release = resolve; });
      const started = new Promise<void>((resolve) => { boardGateStarted = resolve; });
      const chip = document.querySelector(`#board .card[data-id="${ACTIVE}"] .family-chip`) as HTMLElement;
      chip.click();
      await started;
      await chooseBoard(PROJECT, "build");
      release();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
      expect(requests).not.toContain(`/api/cards/${CROSS}`);
      expect(tabIds()).not.toContain(CROSS);
    } finally {
      await cleanup();
      for (const s of live.slice(mark)) if (!s.closed) s.close();
      await resetBoard();
    }
  });

  test("family chips with unknown or missing targets do nothing", async () => {
    await setup();
    try {
      const card = document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement;
      const extra = document.createElement("a");
      extra.className = "family-chip";
      extra.href = "#card/";
      extra.dataset.id = "";
      extra.dataset.board = "review";
      card.appendChild(extra);
      extra.click();
      await settle();
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
      expect(tabIds()).toEqual(["chat", "closed", "files"]);

      const known = document.createElement("a");
      known.className = "family-chip";
      known.setAttribute("href", `#card/${CROSS}`);
      known.dataset.board = "";
      card.appendChild(known);
      known.click();
      await settle();
      expect(requests).not.toContain(`/api/cards/${CROSS}`);
      expect(tabIds()).toEqual(["chat", "closed", "files"]);

      const noId = document.createElement("a");
      noId.className = "family-chip";
      noId.setAttribute("href", `#card/${CROSS}`);
      noId.dataset.board = "build";
      card.appendChild(noId);
      requests.length = 0;
      noId.click();
      await settle();
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(selected()).toEqual([CROSS]);
    } finally {
      await cleanup();
    }
  });
});

describe("Report view wiring", () => {
  const reportPrefs = () => JSON.parse(localStorage.getItem(`harness:report:${PROJECT}`)!);
  const resetReport = async () => {
    localStorage.removeItem(`harness:report:${PROJECT}`);
    reportFailure = null;
    reportPayload = null;
    reportRequests.length = 0;
    await chooseBoard(PROJECT, "build");
  };
  const rangeButton = (range: string) =>
    [...$("report-view").querySelectorAll(".chart-range-option")].find((el) => (el as HTMLElement).dataset.range === range) as HTMLElement;
  const backButton = () => $("report-view").querySelector("[data-action='back-to-board']") as HTMLElement;
  const openReport = async () => {
    await clickPaletteAction("report", "open-report");
  };
  const showBoard = async () => {
    if (!$("report-view").hidden) {
      backButton().click();
      await settle();
    }
  };
  const stubBoardExtent = () => {
    const board = $("board");
    const canvas = $("board-canvas");
    const restore: Array<() => void> = [];
    const put = (el: Element, key: string, value: number) => {
      const saved = Object.getOwnPropertyDescriptor(el, key);
      Object.defineProperty(el, key, { value, configurable: true });
      restore.push(() => {
        if (saved) Object.defineProperty(el, key, saved);
        else delete (el as any)[key];
      });
    };
    put(board, "clientWidth", 300);
    put(board, "clientHeight", 200);
    put(canvas, "offsetWidth", 2000);
    put(canvas, "offsetHeight", 1600);
    return () => {
      for (const fn of restore.reverse()) fn();
    };
  };
  const cyclePayloadBody = (url: URL, deliveryHours: number, ids = ["c0", "c1", "c2", "c3", "c4"]) => {
    const from = Date.parse(url.searchParams.get("from")!);
    const iso = (ms: number) => new Date(ms).toISOString();
    const cards = ids.map((id, i) => {
      const base = from + i * 60000;
      const at = (minutes: number) => iso(base + minutes * 60000);
      const deliveryMinutes = deliveryHours * 60;
      return {
        id,
        title: `Cycle ${i}`,
        kind: "story",
        estimate: ["s", "m", "l", "m", "s"][i % 5],
        priority: "normal",
        column: "closed",
        opening_column: "draft",
        sub_column: "done",
        created_at: at(0),
        events: [
          { kind: "transition", at: at(0), from: "draft", from_sub_column: "", to: "build", sub_column: "ready" },
          { kind: "transition", at: at(60), from: "build", from_sub_column: "ready", to: "build", sub_column: "doing" },
          { kind: "transition", at: at(120), from: "build", from_sub_column: "doing", to: "review", sub_column: "ready" },
          { kind: "transition", at: at(180), from: "review", from_sub_column: "ready", to: "review", sub_column: "doing" },
          { kind: "transition", at: at(240), from: "review", from_sub_column: "doing", to: "release", sub_column: "ready" },
          { kind: "answer", at: at(420 - deliveryMinutes), column: "release", pass: true },
          { kind: "transition", at: at(420), from: "release", from_sub_column: "ready", to: "closed", sub_column: "done" },
        ],
        runs: [],
      };
    });
    return {
      from: url.searchParams.get("from"),
      to: url.searchParams.get("to"),
      columns: ["build", "review", "release", "closed"],
      markers: [],
      markers_error: "",
      cards,
    };
  };

  const retriesPayloadBody = (url: URL) => {
    const from = Date.parse(url.searchParams.get("from")!);
    const at = from + 60 * 60 * 1000;
    const iso = (ms: number) => new Date(ms).toISOString();
    const cards = Array.from({ length: 5 }, (_, i) => ({
      id: `r${i}`,
      title: `Retry ${i}`,
      kind: "story",
      estimate: "m",
      priority: "normal",
      column: "closed",
      opening_column: "plan",
      sub_column: "done",
      created_at: iso(from),
      events: [
        { kind: "transition", at: iso(at + i * 1000), from: "plan", from_sub_column: "ready", to: "build", sub_column: "ready" },
      ],
      runs: [],
    }));
    cards[0].runs.push({ column: "build", step: "action", kind: "agent", attempt: 2, started_at: iso(at + 10000), outcome: "stuck" } as never);
    cards[1].runs.push({ column: "review", step: "action", kind: "command", attempt: 2, started_at: iso(at + 11000), outcome: "failed" } as never);
    cards[2].events.push({ kind: "rework", at: iso(at + 12000), column: "review", to: "build", count: 1 } as never);
    return {
      from: url.searchParams.get("from"),
      to: url.searchParams.get("to"),
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards,
    };
  };

  test("Open Report from the palette shows the Report view and fetches the range once", async () => {
    await resetReport();
    await openReport();
    expect(document.querySelector('#tabstrip [data-id="report"]')).toBeNull();
    expect(shown()).toContain("report-view");
    expect($("board").hidden).toBe(true);
    expect($("panel").hidden).toBe(false);
    expect(reportRequests).toHaveLength(1);
    const q = new URLSearchParams(reportRequests[0].split("?")[1]);
    expect(q.get("project")).toBe(PROJECT);
    expect(q.get("board")).toBe("build");
    expect(q.get("from")).toMatch(/Z$/);
    expect(q.get("to")).toMatch(/Z$/);
    expect($("report-view").querySelector(".report-body")).not.toBeNull();
    expect($("report-view").querySelector(".report-headline")).not.toBeNull();
    expect($("report-view").querySelector('[data-report-section="cfd"]')).not.toBeNull();
    expect($("report-view").querySelector('[data-report-section="throughput"]')).not.toBeNull();
    expect($("report-view").querySelector('[data-report-section="retries"]')).not.toBeNull();
  });

  test("default report request resolves the window from fetched history", async () => {
    await showBoard();
    await resetReport();
    const now = new Date();
    const earliest = new Date(now.getFullYear(), now.getMonth(), now.getDate() - 3, 12).toISOString();
    reportPayload = (url) => ({
      from: url.searchParams.get("from"),
      to: url.searchParams.get("to"),
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards: [
        {
          id: "hist",
          opening_column: "build",
          opening_sub_column: "ready",
          column: "build",
          sub_column: "ready",
          events: [{ kind: "transition", at: earliest, from: "draft", to: "build", sub_column: "ready" }],
        },
      ],
    });
    await openReport();
    expect(reportRequests).toHaveLength(1);
    const q = new URLSearchParams(reportRequests[0].split("?")[1]);
    expect(Date.parse(q.get("from")!)).toBeLessThan(Date.parse("2000-01-01T00:00:00Z"));
    expect(Date.parse(q.get("to")!)).toBeGreaterThan(now.getTime());
    expect($("report-view").querySelectorAll('[data-chart="cfd"] tbody tr')).toHaveLength(4);
    expect([...$("report-view").querySelectorAll(".chart-range-option.active")].map((el) => (el as HTMLElement).dataset.range)).toEqual([]);

    reportRequests.length = 0;
    rangeButton("30d").click();
    await settle();
    expect(reportRequests).toHaveLength(1);
    const saved = new URLSearchParams(reportRequests[0].split("?")[1]);
    const days = (Date.parse(saved.get("to")!) - Date.parse(saved.get("from")!)) / 86400000;
    expect(Math.round(days)).toBe(30);
    expect(reportPrefs().range).toBe("30d");
  });

  test("report opens full width beside the panel and hides the board", async () => {
    await resetReport();
    await showBoard();
    if ($("panel").hidden) $("panel-toggle").click();
    await clickTab("chat");
    expect(selected()).toEqual(["chat"]);
    await openReport();
    expect(selected()).toEqual(["chat"]);
    expect($("report-view").hidden).toBe(false);
    expect($("report-view").querySelector(".report-page")).not.toBeNull();
    expect($("board").hidden).toBe(true);
    expect($("navigator").hidden).toBe(true);
    expect($("zoom").hidden).toBe(true);
    expect($("panel").hidden).toBe(false);
    expect($("chat-tab").hidden).toBe(false);
    expect(shown()).toEqual(["chat-tab", "report-view"]);
    expect(reportRequests.length).toBeGreaterThanOrEqual(1);
  });

  test("Back to board and Escape restore saved scroll and zoom", async () => {
    const restore = stubBoardExtent();
    try {
      localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
      await resetReport();
      await showBoard();
      expect($("board").hidden).toBe(false);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe("1.25");
      $("board").scrollLeft = 140;
      $("board").scrollTop = 320;
      await openReport();
      expect($("board").hidden).toBe(true);
      backButton().click();
      await settle();
      expect($("board").hidden).toBe(false);
      expect($("report-view").hidden).toBe(true);
      expect($("zoom").hidden).toBe(false);
      expect($("board").scrollLeft).toBe(140);
      expect($("board").scrollTop).toBe(320);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe("1.25");
      $("board").scrollLeft = 55;
      $("board").scrollTop = 66;
      await openReport();
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      await settle();
      expect($("board").hidden).toBe(false);
      expect($("report-view").hidden).toBe(true);
      expect($("board").scrollLeft).toBe(55);
      expect($("board").scrollTop).toBe(66);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe("1.25");
      expect(JSON.parse(localStorage.getItem(`harness:view:${PROJECT}`) || "null")).toEqual({
        mode: "board",
        scroll: { left: 55, top: 66 },
      });
    } finally {
      restore();
    }
  });

  test("reloading in report view restores board scroll on return", async () => {
    const restore = stubBoardExtent();
    try {
      await resetReport();
      await showBoard();
      localStorage.setItem(`harness:view:${PROJECT}`, JSON.stringify({ mode: "report", scroll: { left: 180, top: 420 } }));
      localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
      await chooseBoard(PROJECT, "build");
      expect($("report-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("report-view").querySelector(".report-body")).not.toBeNull();
      backButton().click();
      await settle();
      expect($("board").hidden).toBe(false);
      expect($("report-view").hidden).toBe(true);
      expect($("board").scrollLeft).toBe(180);
      expect($("board").scrollTop).toBe(420);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe("1.25");
      expect(JSON.parse(localStorage.getItem(`harness:view:${PROJECT}`) || "null")).toEqual({
        mode: "board",
        scroll: { left: 180, top: 420 },
      });
    } finally {
      restore();
    }
  });

  test("a saved panel active report migrates to report view", async () => {
    const originalPanel = localStorage.getItem(`harness:panel:${PROJECT}`);
    localStorage.removeItem(`harness:view:${PROJECT}`);
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat", "report"], active: "report" }));
    await chooseBoard(PROJECT, "build");
    expect($("report-view").hidden).toBe(false);
    expect($("board").hidden).toBe(true);
    expect(document.querySelector('#tabstrip [data-id="report"]')).toBeNull();
    expect(selected()).toEqual(["chat"]);
    expect($("chat-tab").hidden).toBe(false);
    expect(JSON.parse(localStorage.getItem(`harness:view:${PROJECT}`) || "null").mode).toBe("report");
    $("panel-toggle").click();
    expect(JSON.parse(localStorage.getItem(`harness:panel:${PROJECT}`) || "null").tabIds).not.toContain("report");
    $("panel-toggle").click();
    await settle();
    await showBoard();
    if (originalPanel) localStorage.setItem(`harness:panel:${PROJECT}`, originalPanel);
  });

  test("ResizeObserver debounces width changes and repaints without morphing", async () => {
    const savedRO = (globalThis as any).ResizeObserver;
    const savedRAF = (globalThis as any).requestAnimationFrame;
    const callbacks: Array<(entries: unknown[]) => void> = [];
    let observes = 0;
    let disconnects = 0;
    let rafCalls = 0;
    class FakeResizeObserver {
      constructor(cb: (entries: unknown[]) => void) {
        callbacks.push(cb);
      }
      observe() {
        observes++;
      }
      disconnect() {
        disconnects++;
      }
    }
    try {
      await resetReport();
      await showBoard();
      (globalThis as any).ResizeObserver = FakeResizeObserver;
      (globalThis as any).requestAnimationFrame = () => {
        rafCalls++;
        return 1;
      };
      await openReport();
      const chart = $("report-view").querySelector('[data-chart-measure="cfd"]') as HTMLElement;
      expect(chart).not.toBeNull();
      expect(chart.querySelector("svg")!.getAttribute("viewBox")).toBe("0 0 640 220");
      expect(observes).toBeGreaterThan(0);
      expect(callbacks.length).toBeGreaterThan(0);
      const callback = callbacks[callbacks.length - 1];
      const beforeDisconnects = disconnects;
      callback([{ target: chart, contentRect: { width: 900 } }]);
      callback([{ target: chart, contentRect: { width: 880 } }]);
      await new Promise((r) => setTimeout(r, 50));
      await settle();
      expect(disconnects - beforeDisconnects).toBe(1);
      const repainted = $("report-view").querySelector('[data-chart-measure="cfd"]') as HTMLElement;
      expect(repainted).not.toBe(chart);
      expect(repainted.querySelector("svg")!.getAttribute("viewBox")).toBe("0 0 880 220");
      expect(rafCalls).toBe(0);
    } finally {
      if (savedRO === undefined) delete (globalThis as any).ResizeObserver;
      else (globalThis as any).ResizeObserver = savedRO;
      if (savedRAF === undefined) delete (globalThis as any).requestAnimationFrame;
      else (globalThis as any).requestAnimationFrame = savedRAF;
      await showBoard();
    }
  });

  test("report tab renders the retries section and fills both headline numbers", async () => {
    await resetReport();
    reportPayload = retriesPayloadBody;
    await openReport();
    rangeButton("7d").click();
    await settle();
    const tab = $("report-view");
    const section = tab.querySelector('[data-report-section="retries"]');
    expect(section).not.toBeNull();
    expect(section!.querySelectorAll(".report-retries-chart .chart").length).toBe(1);
    expect(section!.querySelectorAll("[data-retry-column]").length).toBe(2);
    expect(section!.textContent).toContain("Retries by column");
    const cause = () => section!.querySelector("[data-retries-cause]")!.textContent || "";
    expect(cause()).toContain("Causes · Build");
    const reviewSeries = section!.querySelector('[data-series-col="review"]') as Element;
    const buildSeries = section!.querySelector('[data-series-col="build"]') as Element;
    reviewSeries.dispatchEvent(new MouseEvent("pointermove", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    expect(reviewSeries.classList.contains("selected")).toBe(true);
    tab.dispatchEvent(new MouseEvent("mouseleave", { bubbles: true }));
    expect(cause()).toContain("Causes · Build");
    reviewSeries.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    tab.dispatchEvent(new MouseEvent("mouseleave", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    buildSeries.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(cause()).toContain("Causes · Build");
    const headlines = [...tab.querySelectorAll(".headline")].map((el) => el.textContent || "");
    const retries = headlines.find((text) => text.includes("Retries per card"))!;
    const rework = headlines.find((text) => text.includes("Rework rate"))!;
    expect(retries).toContain("0.6");
    expect(retries).toContain("n = 5");
    expect(rework).toContain("20%");
    expect(rework).toContain("n = 5");
    expect(tab.querySelectorAll(".headline-pending").length).toBe(0);

    ($("report-view").querySelector(".chart-range-compare") as HTMLElement).click();
    await settle();
    const compare = $("report-view").querySelector("[data-retries-compare]");
    expect(compare).not.toBeNull();
    expect(compare!.textContent).toContain("Compare with previous period");
    expect(compare!.textContent).toContain("0.4 (n=5)");
    expect(compare!.textContent).toContain("0 (n=0)");
    const compared = [...$("report-view").querySelectorAll(".headline")].map((el) => el.textContent || "");
    expect(compared.find((text) => text.includes("Retries per card"))).toContain("no change");
    expect(compared.find((text) => text.includes("Rework rate"))).toContain("no change");
  });

  test("hovering or selecting a retries series updates the cause bar and leaving restores the selected column", async () => {
    await resetReport();
    reportPayload = retriesPayloadBody;
    await openReport();
    rangeButton("7d").click();
    await settle();
    const tab = $("report-view");
    const section = tab.querySelector('[data-report-section="retries"]') as HTMLElement;
    const cause = () => section.querySelector("[data-retries-cause]")!.textContent || "";
    const build = section.querySelector('[data-series-col="build"]') as Element;
    const review = section.querySelector('[data-series-col="review"]') as Element;
    expect(cause()).toContain("Causes · Build");

    review.dispatchEvent(new MouseEvent("pointermove", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    expect(review.classList.contains("selected")).toBe(true);
    expect(build.classList.contains("selected")).toBe(false);
    review.dispatchEvent(new MouseEvent("pointermove", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    section.dispatchEvent(new MouseEvent("pointermove", { bubbles: true }));
    expect(cause()).toContain("Causes · Build");

    review.dispatchEvent(new MouseEvent("pointermove", { bubbles: true }));
    tab.dispatchEvent(new MouseEvent("pointerleave", { bubbles: true }));
    expect(cause()).toContain("Causes · Build");

    review.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    expect(section.querySelector('[data-series-col="review"]')!.classList.contains("selected")).toBe(true);
    tab.dispatchEvent(new MouseEvent("mouseleave", { bubbles: true }));
    expect(cause()).toContain("Causes · Review");
    build.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    expect(cause()).toContain("Causes · Build");
  });

  test("Report burn-up toggle swaps series without changing scales and persists selection per project", async () => {
    localStorage.removeItem(`harness:report:${PROJECT}`);
    localStorage.removeItem(`harness:burnup:${PROJECT}`);
    localStorage.setItem(
      `harness:burnup:${PROJECT}`,
      JSON.stringify({ ids: "abcdef01, abcdef02, abcdef03, 12345678", from: "", to: "", title: "" }),
    );
    reportFailure = null;
    reportRequests.length = 0;
    reportPayload = (url) => {
      const from = url.searchParams.get("from")!;
      const toMs = Date.parse(url.searchParams.get("to")!);
      const closedAt = new Date(toMs - 60 * 60 * 1000).toISOString();
      const ids = ["abcdef01", "abcdef02", "abcdef03", "12345678"];
      const cards = ids.map((id, i) => ({
        id,
        title: `Burn-up card ${i}`,
        kind: "story",
        estimate: "m",
        priority: "normal",
        column: i < 3 ? "closed" : "build",
        opening_column: "plan",
        sub_column: i < 3 ? "done" : "ready",
        created_at: from,
        events:
          i < 3
            ? [{ kind: "transition", at: closedAt, from: "plan", from_sub_column: "", to: "closed", sub_column: "done" }]
            : [],
        runs: [],
      }));
      return {
        from,
        to: url.searchParams.get("to"),
        columns: ["plan", "build", "closed"],
        markers: [],
        markers_error: "",
        cards,
      };
    };
    await chooseBoard(PROJECT, "build");
    await openReport();
    const tab = $("report-view");
    const section = tab.querySelector('[data-report-section="burnup"]');
    expect(section).not.toBeNull();
    const before = section!.querySelector(".burnup-chart .chart-plot") as SVGElement;
    expect(before).not.toBeNull();
    const beforeViewBox = before.getAttribute("viewBox");
    const beforeTicks = [...before.querySelectorAll(".chart-label")]
      .map((el) => el.textContent || "")
      .filter((text) => /^\d+$/.test(text));
    const beforeLabel = before.getAttribute("aria-label") || "";
    expect(beforeLabel).toContain("Burn-up: 4 total, 3 closed");
    expect(beforeLabel).toContain("estimate, n=3");
    expect(reportRequests).toHaveLength(1);

    const downButton = tab.querySelector('button[data-burnup-view="burndown"]') as HTMLButtonElement;
    downButton.click();
    const after = tab.querySelector(".burnup-chart .chart-plot") as SVGElement;
    expect(after.getAttribute("viewBox")).toBe(beforeViewBox);
    const afterTicks = [...after.querySelectorAll(".chart-label")]
      .map((el) => el.textContent || "")
      .filter((text) => /^\d+$/.test(text));
    expect(afterTicks).toEqual(beforeTicks);
    expect(after.getAttribute("aria-label")).toContain("Burn-down: 1 remaining");
    expect(tab.querySelector('[data-burnup-view="burndown"]')!.getAttribute("aria-pressed")).toBe("true");
    expect(tab.querySelector(".burnup-chart")!.innerHTML).toContain('stroke="var(--rust)"');
    expect(tab.querySelector(".burnup-chart")!.innerHTML).not.toContain('stroke="var(--moss)"');
    expect(reportRequests).toHaveLength(1);

    const idsInput = tab.querySelector("[data-burnup-ids]") as HTMLInputElement;
    idsInput.focus();
    idsInput.value = "abcdef01 zzzz";
    idsInput.setSelectionRange(9, 9);
    idsInput.dispatchEvent(new Event("input", { bubbles: true }));
    expect(document.activeElement).toBe(idsInput);
    expect(idsInput.selectionStart).toBe(9);
    expect(JSON.parse(localStorage.getItem(`harness:burnup:${PROJECT}`)!)).toEqual({
      ids: "abcdef01 zzzz",
      from: "",
      to: "",
      title: "",
    });
    expect(tab.querySelector(".burnup-matches")!.textContent).toContain("Burn-up card 0");
    expect(tab.querySelector(".burnup-matches")!.textContent).not.toContain("Burn-up card 1");
    expect(tab.querySelector(".burnup-warn")!.textContent).toContain("unknown: zzzz");
    expect(tab.querySelector(".burnup-chart")!.textContent).toContain("Burn-down: 0 remaining");
    expect(reportRequests).toHaveLength(1);

    idsInput.value = "zzzz";
    idsInput.setSelectionRange(2, 2);
    idsInput.dispatchEvent(new Event("input", { bubbles: true }));
    expect(document.activeElement).toBe(idsInput);
    expect(idsInput.selectionStart).toBe(2);
    expect(tab.querySelector(".burnup-chart")).toBeNull();
    expect(tab.querySelector(".burnup-toggle")).toBeNull();
    expect(tab.querySelector(".burnup-hint")!.textContent).toContain("Select cards to draw a burn-up.");
    expect(tab.querySelector(".burnup-warn")!.textContent).toContain("unknown: zzzz");
    expect(reportRequests).toHaveLength(1);

    idsInput.value = "abcdef01 zzzz";
    idsInput.dispatchEvent(new Event("input", { bubbles: true }));
    expect(document.activeElement).toBe(idsInput);
    expect(tab.querySelector(".burnup-chart")!.textContent).toContain("Burn-down: 0 remaining");
    expect(tab.querySelector(".burnup-hint")).toBeNull();
    expect(reportRequests).toHaveLength(1);

    await chooseBoard(PROJECT, "build");
    await openReport();
    expect((tab.querySelector("[data-burnup-ids]") as HTMLInputElement).value).toBe("abcdef01 zzzz");
    expect(tab.querySelector(".burnup-warn")!.textContent).toContain("unknown: zzzz");
    localStorage.removeItem(`harness:burnup:${PROJECT}`);
  });

  test("burn-up reveals the chart when the selection matches and hides it when cleared without losing input focus", async () => {
    localStorage.removeItem(`harness:burnup:${PROJECT}`);
    localStorage.removeItem(`harness:report:${PROJECT}`);
    localStorage.setItem(`harness:burnup:${PROJECT}`, JSON.stringify({ ids: "abcdef01", from: "", to: "", title: "" }));
    reportFailure = null;
    reportRequests.length = 0;
    reportPayload = (url) => {
      const from = url.searchParams.get("from")!;
      const toMs = Date.parse(url.searchParams.get("to")!);
      const closedAt = new Date(toMs - 60 * 60 * 1000).toISOString();
      return {
        from,
        to: url.searchParams.get("to"),
        columns: ["plan", "build", "closed"],
        markers: [],
        markers_error: "",
        cards: [
          {
            id: "abcdef01",
            title: "Focus card",
            kind: "story",
            estimate: "m",
            priority: "normal",
            column: "closed",
            opening_column: "plan",
            sub_column: "done",
            created_at: from,
            events: [{ kind: "transition", at: closedAt, from: "plan", from_sub_column: "", to: "closed", sub_column: "done" }],
            runs: [],
          },
        ],
      };
    };
    await chooseBoard(PROJECT, "build");
    await openReport();
    const tab = $("report-view");
    expect(tab.querySelector(".burnup-chart")).not.toBeNull();

    const idsInput = tab.querySelector("[data-burnup-ids]") as HTMLInputElement;
    idsInput.focus();
    idsInput.value = "zzzz";
    idsInput.setSelectionRange(2, 2);
    idsInput.dispatchEvent(new Event("input", { bubbles: true }));
    expect(document.activeElement).toBe(idsInput);
    expect(idsInput.selectionStart).toBe(2);
    expect(tab.querySelector(".burnup-chart")).toBeNull();
    expect(tab.querySelector(".burnup-toggle")).toBeNull();
    expect(tab.querySelector(".burnup-hint")!.textContent).toContain("Select cards to draw a burn-up.");
    expect(reportRequests).toHaveLength(1);

    idsInput.value = "abcdef01";
    idsInput.dispatchEvent(new Event("input", { bubbles: true }));
    expect(document.activeElement).toBe(idsInput);
    expect(tab.querySelector(".burnup-chart")).not.toBeNull();
    expect(tab.querySelector(".burnup-toggle")).not.toBeNull();
    expect(tab.querySelector(".burnup-hint")).toBeNull();
    expect(reportRequests).toHaveLength(1);
    localStorage.removeItem(`harness:burnup:${PROJECT}`);
  });

  test("the Report fills the p50 delivery headline with its value and delta", async () => {
    await resetReport();
    let currentFrom: number | null = null;
    reportPayload = (url) => {
      const from = Date.parse(url.searchParams.get("from")!);
      if (currentFrom === null) currentFrom = from;
      return cyclePayloadBody(url, from < currentFrom ? 2 : 1);
    };
    await openReport();
    rangeButton("7d").click();
    await settle();
    const p50Cell = () =>
      [...$("report-view").querySelectorAll(".headline")].find((el) => (el.textContent || "").includes("p50 delivery"))!;
    expect(p50Cell().textContent).toContain(`1\u2009h`);
    expect(p50Cell().textContent).toContain("n = 5");
    expect($("report-view").querySelectorAll(".headline-pending").length).toBe(0);

    ($("report-view").querySelector(".chart-range-compare") as HTMLElement).click();
    await settle();
    expect(p50Cell().textContent).toContain(`1\u2009h`);
    expect(p50Cell().textContent).toContain(`↓ 1\u2009h vs previous`);
  });

  test("the Report renders cycle-time percentiles, column time and scatter and clicking a scatter point opens its card tab", async () => {
    await resetReport();
    reportPayload = (url) => cyclePayloadBody(url, 1, [ID, "c1", "c2", "c3", "c4"]);
    await openReport();
    rangeButton("7d").click();
    await settle();
    const tab = $("report-view");
    const section = tab.querySelector('[data-report-section="cycle-time"]');
    expect(section).not.toBeNull();
    expect(section!.querySelectorAll("[data-percentile]").length).toBe(3);
    expect(section!.querySelector('[data-chart="cycle-columns"] .chart-bar[data-cause]')).not.toBeNull();
    const point = section!.querySelector(".chart-scatter[data-card]") as SVGElement;
    expect(point).not.toBeNull();
    expect(point.getAttribute("data-card")).toBe(ID);

    (section!.querySelector('[data-clock="delivery"]') as HTMLElement).click();
    await settle();
    expect(tab.querySelector('[data-clock="delivery"]')!.getAttribute("aria-pressed")).toBe("true");
    expect(tab.querySelector('[data-chart="cycle-scatter"]')!.getAttribute("data-clock-view")).toBe("delivery");
    const deliveryPoint = tab.querySelector(".chart-scatter[data-card]") as SVGElement;
    expect(deliveryPoint).not.toBeNull();
    deliveryPoint.dispatchEvent(new MouseEvent("click", { bubbles: true }));
    await settle();
    expect(selected()).toContain(ID);
    expect(shown()).toContain("card-tab");
  });

  test("flow node click scrolls retries and time-per-column to the clicked column", async () => {
    await resetReport();
    reportPayload = (url) => {
      const body = cyclePayloadBody(url, 1);
      body.cards[0].runs.push({
        column: "build",
        step: "action",
        kind: "agent",
        attempt: 2,
        started_at: body.cards[0].events[0].at,
        outcome: "stuck",
      } as never);
      return body;
    };
    await openReport();
    rangeButton("7d").click();
    await settle();
    const tab = $("report-view");
    expect(tab.querySelector('[data-report-section="flow"]')).not.toBeNull();
    const node = tab.querySelector('[data-report-section="flow"] [data-flow-col="build"]') as Element;
    expect(node).not.toBeNull();
    const scrolled: { col?: string; block?: string }[] = [];
    const proto = Element.prototype as any;
    const original = proto.scrollIntoView;
    proto.scrollIntoView = function (this: HTMLElement, opts?: { block?: string }) {
      scrolled.push({ col: this.getAttribute("data-report-col") || undefined, block: opts?.block });
    };
    try {
      node.dispatchEvent(new MouseEvent("click", { bubbles: true }));
      await settle();
      const retries = tab.querySelector('[data-report-section="retries"] [data-report-col="build"]');
      const time = tab.querySelector('[data-report-section="cycle-time"] [data-report-col="build"]');
      expect(retries).not.toBeNull();
      expect(time).not.toBeNull();
      expect(retries!.classList.contains("focus")).toBe(true);
      expect(time!.classList.contains("focus")).toBe(true);
      expect(scrolled.filter((s) => s.col === "build" && s.block === "nearest")).toHaveLength(2);

      retries!.classList.remove("focus");
      time!.classList.remove("focus");
      scrolled.length = 0;
      node.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", bubbles: true }));
      await settle();
      expect(retries!.classList.contains("focus")).toBe(true);
      expect(time!.classList.contains("focus")).toBe(true);
      expect(scrolled.filter((s) => s.col === "build" && s.block === "nearest")).toHaveLength(2);
    } finally {
      if (original === undefined) delete proto.scrollIntoView;
      else proto.scrollIntoView = original;
    }
  });

  test("changing the range or compare refetches once, persists prefs and never refetches on resize", async () => {
    await resetReport();
    await openReport();
    reportRequests.length = 0;

    rangeButton("7d").click();
    await settle();
    expect(reportRequests).toHaveLength(1);
    expect(reportPrefs().range).toBe("7d");

    reportRequests.length = 0;
    ($("report-view").querySelector(".chart-range-compare") as HTMLElement).click();
    await settle();
    expect(reportRequests).toHaveLength(1);
    expect(reportPrefs().compare).toBe(true);
    expect($("report-view").querySelector(".chart-bar-compare, .chart-area-compare")).not.toBeNull();

    reportRequests.length = 0;
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect(reportRequests).toHaveLength(0);
  });

  test("a failed report fetch renders an inline error and Retry keeps the last range", async () => {
    await resetReport();
    await openReport();
    reportRequests.length = 0;

    reportFailure = "report offline";
    rangeButton("7d").click();
    await settle();
    const failedRequest = reportRequests.at(-1)!;
    const failedQuery = new URLSearchParams(failedRequest.split("?")[1]);
    expect($("report-view").querySelector(".report-error")!.textContent).toContain("report offline");
    expect(reportPrefs().range).toBe("7d");

    reportRequests.length = 0;
    reportFailure = null;
    ($("report-view").querySelector(".report-retry") as HTMLElement).click();
    await settle();
    expect(reportRequests).toHaveLength(1);
    const retryQuery = new URLSearchParams(reportRequests[0].split("?")[1]);
    expect(retryQuery.get("from")).toBe(failedQuery.get("from"));
    expect(retryQuery.get("to")).toBe(failedQuery.get("to"));
    expect($("report-view").querySelector(".report-error")).toBeNull();
    expect($("report-view").querySelector(".report-headline")).not.toBeNull();
  });
  test("Open Report leaves the panel open state, active tab and unsaved drafts untouched", async () => {
    const edit = $("d-edit") as HTMLTextAreaElement;
    await resetReport();
    await showBoard();
    if ($("panel").hidden) $("panel-toggle").click();
    const strip = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    if (!strip.includes(ACTIVE)) {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
    } else {
      await clickTab(ACTIVE);
    }
    (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
    edit.value = "report draft";
    edit.dispatchEvent(new Event("input"));
    const before = selected();
    await openReport();
    expect($("report-view").hidden).toBe(false);
    expect($("panel").hidden).toBe(false);
    expect(selected()).toEqual(before);
    expect(before).toEqual([ACTIVE]);
    expect($("card-tab").hidden).toBe(false);
    expect(edit.value).toBe("report draft");
    expect(document.querySelector('#tabstrip [data-id="report"]')).toBeNull();
    await showBoard();
    edit.value = ACTIVE_CARD.file;
    edit.dispatchEvent(new Event("input"));
    await closeTabById(ACTIVE);
    await clickTab("chat");
  });

  test("Open Report works with the panel closed and keeps it closed", async () => {
    await resetReport();
    await showBoard();
    const wasOpen = !$("panel").hidden;
    if (wasOpen) $("panel-toggle").click();
    expect($("panel").hidden).toBe(true);
    await openReport();
    expect($("report-view").hidden).toBe(false);
    expect($("board").hidden).toBe(true);
    expect($("panel").hidden).toBe(true);
    await showBoard();
    expect($("panel").hidden).toBe(true);
    if (wasOpen) $("panel-toggle").click();
  });

  test("choosing Open Report while already showing Report does not refetch or add tabs", async () => {
    await resetReport();
    await showBoard();
    await openReport();
    expect(reportRequests).toHaveLength(1);
    const before = [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
    await openReport();
    expect(reportRequests).toHaveLength(1);
    expect([...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id)).toEqual(before);
    expect(document.querySelector('#tabstrip [data-id="report"]')).toBeNull();
    await showBoard();
  });

  test("palette Show board returns to the board with scroll and zoom restored", async () => {
    const restore = stubBoardExtent();
    try {
      localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
      await resetReport();
      await showBoard();
      $("board").scrollLeft = 140;
      $("board").scrollTop = 320;
      await openReport();
      expect($("board").hidden).toBe(true);
      expect($("report-view").hidden).toBe(false);
      await clickPaletteAction("board", "show-board");
      expect($("board").hidden).toBe(false);
      expect($("report-view").hidden).toBe(true);
      expect($("zoom").hidden).toBe(false);
      expect($("board").scrollLeft).toBe(140);
      expect($("board").scrollTop).toBe(320);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe("1.25");
      expect(JSON.parse(localStorage.getItem(`harness:view:${PROJECT}`) || "null").mode).toBe("board");
    } finally {
      restore();
    }
  });

  test("opening a card or panel tab while Report is showing returns to the board", async () => {
    await resetReport();
    await showBoard();
    await openReport();
    expect($("report-view").hidden).toBe(false);
    await clickTab("chat");
    expect($("board").hidden).toBe(false);
    expect($("report-view").hidden).toBe(true);
    await openReport();
    expect($("report-view").hidden).toBe(false);
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    expect($("board").hidden).toBe(false);
    expect($("report-view").hidden).toBe(true);
    expect(selected()).toContain(ACTIVE);
    await closeTabById(ACTIVE);
    await clickTab("chat");
  });
});

describe("Overview boot failure wiring", () => {
  const overviewSockets = () => live.filter((s) => s.path === "/ws/overview");

  test("a failed overview snapshot renders its error and the wordmark retries the single fetch", async () => {
    expect(overviewRequests).toHaveLength(1);
    expect(overviewSockets()).toHaveLength(0);
    expect($("overview-content").querySelector(".ov-state.ov-error")?.textContent).toContain("overview_failed: overview offline");
    const button = $("wordmark") as HTMLButtonElement;
    expect(button.getAttribute("aria-label")).toBe("Open overview");
    button.click();
    await settle();
    expect(overviewRequests).toHaveLength(2);
    expect($("overview-view").hidden).toBe(false);
    expect($("overview-content").querySelector(".ov-state.ov-error")).toBeNull();
    expect($("overview-content").querySelector('.ov-estate[data-seq="1"]')).not.toBeNull();
    expect(overviewSockets()).toHaveLength(1);
    expect(new URL(overviewSockets()[0].url).searchParams.get("since")).toBe("1");
    expect(button.getAttribute("aria-label")).toBe("Back to board");
    button.click();
    await settle();
    button.click();
    await settle();
    expect(overviewRequests).toHaveLength(2);
    expect(overviewSockets()).toHaveLength(1);
    expect($("overview-view").hidden).toBe(false);
    button.click();
    await settle();
    expect($("overview-view").hidden).toBe(true);
  });
});

describe("Overview wordmark wiring", () => {
  const overviewSockets = () => live.filter((s) => s.path === "/ws/overview");
  const pushSnapshot = async (seq: number, data: unknown) => {
    overviewSockets()[0].push({ type: "overview", ts: "2026-12-20T09:00:00Z", seq, data });
    await settle();
  };
  const reselect = async () => {
    await chooseBoard(PROJECT, "build");
  };
  const measure = (contentWidth: number, contentHeight: number, clientWidth: number, clientHeight: number) => {
    const board = $("board");
    const canvas = $("board-canvas");
    for (const [key, value] of Object.entries({ scrollWidth: contentWidth, scrollHeight: contentHeight, clientWidth, clientHeight })) {
      Object.defineProperty(board, key, { value, configurable: true });
    }
    const zoom = () => Number(board.style.getPropertyValue("--board-zoom")) || 1;
    Object.defineProperty(canvas, "offsetWidth", { configurable: true, get: () => contentWidth / zoom() });
    Object.defineProperty(canvas, "offsetHeight", { configurable: true, get: () => contentHeight / zoom() });
  };
  type FakeObserver = {
    cb: (entries: unknown[]) => void;
    observed: Element[];
    disconnected: number;
    observe(el: Element): void;
    disconnect(): void;
  };
  const fakeResizeObservers = () => {
    const saved = (globalThis as any).ResizeObserver;
    const instances: FakeObserver[] = [];
    class FakeResizeObserver {
      cb: (entries: unknown[]) => void;
      observed: Element[] = [];
      disconnected = 0;
      constructor(cb: (entries: unknown[]) => void) {
        this.cb = cb;
        instances.push(this);
      }
      observe(el: Element) {
        this.observed.push(el);
      }
      disconnect() {
        this.disconnected++;
      }
    }
    (globalThis as any).ResizeObserver = FakeResizeObserver;
    return {
      instances,
      restore: () => {
        if (saved === undefined) delete (globalThis as any).ResizeObserver;
        else (globalThis as any).ResizeObserver = saved;
      },
    };
  };
  const setZoomRecord = (record: unknown) => localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify(record));

  test("board growth in overview view does not reveal the navigator", async () => {
    const fake = fakeResizeObservers();
    const savedPanel = localStorage.getItem(`harness:panel:${PROJECT}`);
    try {
      setZoomRecord({ zoom: 1.25, navigator: { visible: true, pinned: true } });
      measure(1000, 500, 300, 200);
      await reselect();
      expect($("navigator").hidden).toBe(false);
      expect($("navigator").querySelector(".nav-map")).not.toBeNull();
      const boardObserver = fake.instances.find((inst) => inst.observed.includes($("board-canvas")));
      expect(boardObserver).toBeDefined();

      ($("wordmark") as HTMLElement).click();
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("navigator").hidden).toBe(true);
      expect($("zoom").hidden).toBe(true);

      const expectHidden = () => {
        expect($("navigator").hidden).toBe(true);
        expect($("navigator").innerHTML).toBe("");
      };

      measure(1400, 900, 300, 200);
      boardObserver!.cb([]);
      await settle();
      expectHidden();

      window.dispatchEvent(new Event("resize"));
      await settle();
      expectHidden();

      $("panel-resize").dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 900 }));
      await settle();
      expectHidden();

      await clickPaletteAction("zoom", "zoom-in");
      expectHidden();

      ($("wordmark") as HTMLElement).click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect($("board").hidden).toBe(false);
      expect($("zoom").hidden).toBe(false);
      expect($("navigator").hidden).toBe(false);
      expect($("navigator").querySelector(".nav-map")).not.toBeNull();
    } finally {
      if (!$("overview-view").hidden) {
        ($("wordmark") as HTMLElement).click();
        await settle();
      }
      fake.restore();
      setZoomRecord({ zoom: 1.25 });
      if (savedPanel === null) localStorage.removeItem(`harness:panel:${PROJECT}`);
      else localStorage.setItem(`harness:panel:${PROJECT}`, savedPanel);
      await reselect();
    }
  });


  test("the wordmark toggles between board and overview and its live glyph follows the push stream", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await chooseBoard(PROJECT, "review");
      const button = $("wordmark") as HTMLButtonElement;
      expect($("wordmark-dest").textContent).toBe("Overview");
      expect(button.getAttribute("aria-pressed")).toBe("false");
      button.click();
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect(location.hash).toContain("#overview?");
      expect($("wordmark-dest").textContent).toBe("Board");
      expect(button.getAttribute("aria-pressed")).toBe("true");
      expect(button.getAttribute("aria-label")).toBe("Back to board");
      await pushSnapshot(7, overviewFixture({
        seq: 7,
        attention: [
          { project: PROJECT, board: "build", card: "c1", title: "One", verb: "awaiting_human" },
          { project: PROJECT, board: "review", card: "c2", title: "Two", verb: "failed" },
        ],
        health: [{ kind: "pull_failed", project: PROJECT, board: "build", message: "pull failed" }],
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [
            { id: "build", name: "build", project: PROJECT, activity: "working" },
            { id: "review", name: "review", project: PROJECT, activity: "working" },
          ],
        }],
      }));
      expect($("wordmark-glyph").querySelector(".wm-needs")?.textContent).toBe("2");
      expect($("wordmark-glyph").querySelector(".wm-working")?.textContent).toBe("2");
      expect($("wordmark-glyph").querySelector(".wm-warning")?.getAttribute("aria-label")).toBe("Estate warning");
      expect(button.getAttribute("aria-label")).toBe("Back to board: 2 need you, 2 working, warning");
      button.click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect($("board").hidden).toBe(false);
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(location.hash).toBe("");
      expect($("wordmark-dest").textContent).toBe("Overview");
      expect(button.getAttribute("aria-pressed")).toBe("false");
      await pushSnapshot(8, overviewFixture({
        seq: 8,
        attention: [{ project: PROJECT, board: "build", card: "c1", title: "One", verb: "awaiting_human" }],
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{ id: "build", name: "build", project: PROJECT, activity: "working" }],
        }],
      }));
      expect($("wordmark-glyph").querySelector(".wm-needs")?.textContent).toBe("1");
      expect($("wordmark-glyph").querySelector(".wm-working")?.textContent).toBe("1");
      expect($("wordmark-glyph").querySelector(".wm-warning")?.getAttribute("aria-hidden")).toBe("true");
      expect(button.getAttribute("aria-label")).toBe("Open overview: 1 need you, 1 working");
    } finally {
      await pushSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });
});

describe("Overview surface wiring", () => {
  const overviewSockets = () => live.filter((s) => s.path === "/ws/overview");
  const overviewRoute = (origin: { project: string; board: string }) =>
    `#overview?project=${encodeURIComponent(origin.project)}&board=${encodeURIComponent(origin.board)}`;
  const pushOverviewRoute = async (origin: { project: string; board: string }) => {
    history.pushState(null, "", overviewRoute(origin));
    window.dispatchEvent(new PopStateEvent("popstate"));
    await settle();
  };
  const closeOverview = async () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
    await settle();
  };
  const pushOverviewSnapshot = async (seq: number, data: unknown) => {
    overviewSockets()[0].push({ type: "overview", ts: "2026-12-20T09:00:00Z", seq, data });
    await settle();
  };
  const overviewCard = (id: string, title: string, column: string, extra: Record<string, unknown> = {}) => ({
    id,
    title,
    kind: "story",
    column,
    sub_column: "doing",
    step: "build",
    verb: "running",
    attempts: 1,
    failed: false,
    waiting_on: [],
    waiting_reason: "",
    children_open: 0,
    since: "2026-12-20T08:59:00Z",
    age_seconds: 60,
    last_run: null,
    ...extra,
  });
  const cellRect = (left: number, top: number, width = 120, height = 24) =>
    ({ left, top, right: left + width, bottom: top + height, width, height, x: left, y: top, toJSON: () => ({}) }) as DOMRect;
  const stubCellRect = (cell: HTMLElement, left: number, top: number) => {
    cell.getBoundingClientRect = () => cellRect(left, top);
  };
  const setViewport = (width: number, height: number) => {
    const saved = { width: window.innerWidth, height: window.innerHeight };
    Object.defineProperty(window, "innerWidth", { value: width, configurable: true });
    Object.defineProperty(window, "innerHeight", { value: height, configurable: true });
    return () => {
      Object.defineProperty(window, "innerWidth", { value: saved.width, configurable: true });
      Object.defineProperty(window, "innerHeight", { value: saved.height, configurable: true });
    };
  };
  const openReport = async () => clickPaletteAction("report", "open-report");
  const tabIds = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);

  test("the overview route opens the estate surface and Escape returns to the origin board", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(2, overviewFixture({
        seq: 2,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: true,
            activity: "working",
            last_activity_at: "",
            oldest_in_flow: null,
            columns: [],
            cards: [],
            seams: [],
          }],
        }],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "review" });
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("zoom").hidden).toBe(true);
      expect($("navigator").hidden).toBe(true);
      expect($("overview-content").textContent).toContain(PROJECT);
      expect($("overview-content").textContent).toContain("build");
      await closeOverview();
      expect($("overview-view").hidden).toBe(true);
      expect($("board").hidden).toBe(false);
      expect($("zoom").hidden).toBe(false);
      expect(location.hash).toBe("");
      expect(boardLabel()).toBe(`${PROJECT} · review`);
    } finally {
      await chooseBoard(PROJECT, "build");
      history.replaceState(null, "", location.pathname + location.search);
    }
  });

  test("board-only keys stay inert while the overview is open", async () => {
    await chooseBoard(PROJECT, "build");
    const dlg = $("dlg-new") as any;
    let modalCalls = 0;
    const original = dlg.showModal;
    dlg.showModal = () => { modalCalls++; };
    try {
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      expect($("overview-view").hidden).toBe(false);
      const zoomBefore = localStorage.getItem(`harness:zoom:${PROJECT}`);
      const boardBefore = $("board").innerHTML;
      const tabsBefore = selected();
      for (const key of ["j", "k", "h", "l", "Enter", "n", "+", "=", "-", "0"]) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key, bubbles: true, cancelable: true }));
      }
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect(modalCalls).toBe(0);
      expect($("board").innerHTML).toBe(boardBefore);
      expect(localStorage.getItem(`harness:zoom:${PROJECT}`)).toBe(zoomBefore);
      expect(selected()).toEqual(tabsBefore);
    } finally {
      dlg.showModal = original;
      await closeOverview();
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("the overview surface replaces the board and report without touching the panel", async () => {
    await chooseBoard(PROJECT, "build");
    const draft = $("chat-input") as HTMLTextAreaElement;
    try {
      draft.value = "overview keeps my draft";
      draft.dispatchEvent(new Event("input"));
      await openReport();
      expect($("report-view").hidden).toBe(false);
      const beforeHidden = $("panel").hidden;
      const beforeTabs = tabIds();
      const beforeSelected = selected();
      const beforeDraft = draft.value;
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("report-view").hidden).toBe(true);
      expect($("panel").hidden).toBe(beforeHidden);
      expect(tabIds()).toEqual(beforeTabs);
      expect(selected()).toEqual(beforeSelected);
      expect(draft.value).toBe(beforeDraft);
      await closeOverview();
      expect($("overview-view").hidden).toBe(true);
      expect($("board").hidden).toBe(false);
      expect($("report-view").hidden).toBe(true);
      expect($("panel").hidden).toBe(beforeHidden);
      expect(tabIds()).toEqual(beforeTabs);
      expect(draft.value).toBe(beforeDraft);
    } finally {
      draft.value = "";
      draft.dispatchEvent(new Event("input"));
      await chooseBoard(PROJECT, "build");
      history.replaceState(null, "", location.pathname + location.search);
    }
  });

  test("browser Back from the overview restores the board it was opened from", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      const before = location.href;
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      expect($("overview-view").hidden).toBe(false);
      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect($("board").hidden).toBe(false);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
    } finally {
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview uses one snapshot fetch and one aggregate push stream", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      expect(overviewRequests).toHaveLength(2);
      expect(overviewSockets()).toHaveLength(1);
      expect(new URL(overviewSockets()[0].url).searchParams.get("since")).toBe("1");
      await chooseBoard(PROJECT, "review");
      await chooseBoard(PROJECT, "build");
      expect(overviewRequests).toHaveLength(2);
      expect(overviewSockets()).toHaveLength(1);
      overviewSockets()[0].push({
        type: "overview",
        ts: "2026-12-20T09:00:00Z",
        seq: 5,
        data: overviewFixture({ seq: 5, projects: [] }),
      });
      await settle();
      expect($("overview-content").querySelector(".ov-estate")).toBeNull();
      expect($("overview-content").textContent).toContain("No boards are served yet.");
      overviewSockets()[0].push({
        type: "overview",
        ts: "2026-12-20T09:00:01Z",
        seq: 6,
        data: overviewFixture({ seq: 6 }),
      });
      await settle();
      expect($("overview-content").querySelector('.ov-estate[data-seq="6"]')).not.toBeNull();
    } finally {
      overviewSockets()[0].push({
        type: "overview",
        ts: "2026-12-20T09:00:02Z",
        seq: 1,
        data: overviewFixture(),
      });
      await settle();
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview renders board strips from the snapshot and live push stream", async () => {
    const stripPayload = (seq: number, title: string) => overviewFixture({
      seq,
      seats: { used: 2, agents: 4, projects: 1 },
      health: [{ kind: "pull_failed", project: PROJECT, board: "build", message: "pull failed" }],
      projects: [{
        id: "proj",
        name: PROJECT,
        url: "https://github.com/acme/tools",
        throughput: { closed_today: 4, days: [{ date: "2026-12-20", closed: 4 }] },
        boards: [{
          id: "build",
          name: "build",
          project: PROJECT,
          frozen: false,
          empty: false,
          activity: "working",
          last_activity_at: "2026-12-20T09:00:00Z",
          oldest_in_flow: { card: "c1", title: title, since: "2026-12-20T08:59:00Z", age_seconds: 60 },
          columns: [
            { id: "review", name: "review", state: "ok", wip: null, full: false, ready: 0, doing: 1, done: 0, published: 0 },
            { id: "build", name: "build", state: "blocked", wip: 1, full: true, ready: 1, doing: 0, done: 0, published: 0 },
          ],
          cards: [
            { id: "c1", title, kind: "story", column: "review", sub_column: "doing", step: "1", verb: "awaiting_human", attempts: 1, failed: false, waiting_on: [], children_open: 0, since: "2026-12-20T08:59:00Z", age_seconds: 60, last_run: null },
            { id: "c2", title: "Seat card", kind: "story", column: "build", sub_column: "ready", step: "", verb: "waiting_for_seat", attempts: 1, failed: false, waiting_on: [], children_open: 0, since: "2026-12-20T08:58:00Z", age_seconds: 120, last_run: null },
          ],
          seams: [],
        }],
      }],
    });
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(20, stripPayload(20, "First card"));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const view = $("overview-content");
      expect(view.querySelectorAll(".ov-strip-board")).toHaveLength(1);
      expect(view.querySelectorAll(".ov-pipeline")).toHaveLength(0);
      expect(view.querySelectorAll(".ov-progress")).toHaveLength(1);
      expect(view.querySelectorAll(".ov-strip-board .ov-progress-card")).toHaveLength(0);
      const progressRows = [...view.querySelectorAll(".ov-progress .ov-progress-card")] as HTMLElement[];
      expect(progressRows).toHaveLength(2);
      expect(progressRows.map((r) => r.querySelector(".ov-progress-column")?.textContent)).toEqual(["Review", "Build"]);
      const estateHtml = view.querySelector(".ov-estate")?.innerHTML ?? "";
      expect(estateHtml.indexOf("ov-strips")).toBeLessThan(estateHtml.indexOf("ov-progress"));
      expect([...view.querySelectorAll(".ov-strip-col")].map((c) => (c as HTMLElement).dataset.column)).toEqual(["review", "build"]);
      expect([...view.querySelectorAll(".ov-strip-col .ov-strip-col-count")].map((c) => c.textContent)).toEqual(["1", "1 / 1"]);
      const buildCell = view.querySelector('.ov-strip-col[data-column="build"]') as HTMLElement;
      const reviewCell = view.querySelector('.ov-strip-col[data-column="review"]') as HTMLElement;
      expect(buildCell.dataset.full).toBe("true");
      expect(buildCell.dataset.state).toBe("blocked");
      expect(buildCell.getAttribute("aria-label")).toBe("Build 1 / 1, blocked, 1 card");
      expect(reviewCell.dataset.state).toBe("ok");
      expect(reviewCell.getAttribute("aria-label")).toBe("Review 1, ok, 1 card");
      expect(view.querySelector(".ov-strip-board .ov-activity")?.textContent).toBe("working");
      expect(view.querySelectorAll(".ov-card-link")).toHaveLength(0);
      expect(view.querySelectorAll(".ov-verb")).toHaveLength(0);
      expect(view.querySelector(".ov-seam")).toBeNull();
      expect(view.querySelector(".ov-summary")?.textContent).toContain("2 / 4 × 1 projects");
      expect(view.querySelector(".ov-summary")?.textContent).toContain("Pull failed");
      expect(view.querySelector(".ov-summary")?.textContent).toContain("4 closed today");
      expect(view.querySelector(".ov-summary")?.textContent).not.toContain("full");
      expect(view.querySelector(".ov-wip-limits")).toBeNull();
      expect(view.querySelector(".ov-spark")).toBeNull();
      await pushOverviewSnapshot(21, stripPayload(21, "Second card"));
      expect(view.querySelector(".ov-estate")?.getAttribute("data-seq")).toBe("21");
      expect(view.querySelector('.ov-board-link[data-board="build"]')?.textContent).toBe("build");
      expect(view.querySelector('.ov-strip-col[data-column="build"] .ov-strip-col-count')?.textContent).toBe("1 / 1");
      expect(view.querySelector(".ov-strip-board")?.textContent).not.toContain("Second card");
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("a board strip and an attention line drill through and hover peek without leaving the overview", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      const cardPayload = (seq: number) => overviewFixture({
        seq,
        attention: [{ project: PROJECT, board: "review", card: CROSS, title: "Cross card", verb: "awaiting_human", step: "build", attempts: 1, since: "2026-12-20T08:59:00Z", age_seconds: 60 }],
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "review",
            name: "review",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "needs_you",
            last_activity_at: "2026-12-20T09:00:00Z",
            oldest_in_flow: null,
            columns: [{ id: "build", name: "build", state: "human", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [{
              id: CROSS,
              title: "Cross card",
              kind: "story",
              column: "build",
              sub_column: "ready",
              step: "build",
              verb: "awaiting_human",
              attempts: 1,
              failed: false,
              waiting_on: [],
              children_open: 0,
              since: "2026-12-20T08:59:00Z",
              age_seconds: 60,
              last_run: { step: "build", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "tail line\nsecond" },
            }],
            seams: [],
          }],
        }],
      });
      await pushOverviewSnapshot(50, cardPayload(50));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const before = location.pathname + location.search + location.hash;
      const boardLink = $("overview-content").querySelector('.ov-board-link[data-board="review"]') as HTMLElement;
      expect(boardLink).not.toBeNull();
      boardLink.click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=review`);
      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("overview-content").querySelector(".ov-strip-board")).not.toBeNull();

      const link = $("overview-content").querySelector(`.ov-attention-link[data-id="${CROSS}"]`) as HTMLElement;
      const peek = $("overview-peek");
      expect(link).not.toBeNull();
      expect(link.dataset.project).toBe(PROJECT);
      expect(link.dataset.board).toBe("review");
      expect(peek.hidden).toBe(true);
      const requestsBefore = requests.length;
      const socketsBefore = sockets.length;
      const storageBefore = JSON.stringify({ ...localStorage });
      link.getBoundingClientRect = () => ({ left: 120, top: 80, right: 320, bottom: 120, width: 200, height: 40, x: 120, y: 80, toJSON() { return {}; } }) as DOMRect;
      link.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(peek.hidden).toBe(false);
      expect(peek.innerHTML).toContain("build");
      expect(peek.innerHTML).toContain("running");
      expect(peek.innerHTML).toContain("1m 30s");
      expect(peek.innerHTML).toContain("fast");
      expect(peek.innerHTML).toContain("tail line");
      expect(peek.innerHTML).not.toContain("second");
      expect(peek.style.left).toBe("120px");
      expect(peek.style.top).toBe("128px");
      expect($("overview-view").hidden).toBe(false);
      expect(requests.length).toBe(requestsBefore);
      expect(sockets.length).toBe(socketsBefore);
      expect(JSON.stringify({ ...localStorage })).toBe(storageBefore);
      link.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(peek.hidden).toBe(true);
      expect(peek.innerHTML).toBe("");
      link.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(peek.hidden).toBe(false);
      link.dispatchEvent(new FocusEvent("focusout", { bubbles: true }));
      expect(peek.hidden).toBe(true);

      link.click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(selected()).toContain(CROSS);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=review`);
      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("drilling through a board strip opens that board and Back returns to the overview", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(51, overviewFixture({
        seq: 51,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [
            { id: "build", name: "build", project: PROJECT, frozen: false, empty: true, activity: "working", columns: [], cards: [], seams: [] },
            { id: "review", name: "review", project: PROJECT, frozen: false, empty: true, activity: "working", columns: [], cards: [], seams: [] },
          ],
        }],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const before = location.pathname + location.search + location.hash;
      const link = $("overview-content").querySelector('.ov-board-link[data-board="review"]') as HTMLElement;
      expect(link).not.toBeNull();
      link.click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=review`);
      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("cancelling the unsaved-edit guard during overview drill-through keeps the overview", async () => {
    await chooseBoard(PROJECT, "build");
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    let originalEdit = "";
    try {
      await pushOverviewSnapshot(52, overviewFixture({
        seq: 52,
        attention: [{ project: PROJECT, board: "review", card: CROSS, title: "Cross card", verb: "awaiting_human", step: "1", attempts: 1, since: "", age_seconds: 1 }],
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "review",
            name: "review",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "needs_you",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [{ id: CROSS, title: "Cross card", column: "build", verb: "awaiting_human", since: "", age_seconds: 1 }],
            seams: [],
          }],
        }],
      }));
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      const edit = $("d-edit") as HTMLTextAreaElement;
      originalEdit = edit.value;
      edit.value = "unsaved overview draft";
      edit.dispatchEvent(new Event("input"));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const hashBefore = location.hash;
      requests.length = 0;
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      const link = $("overview-content").querySelector(`.ov-attention-link[data-id="${CROSS}"]`) as HTMLElement;
      link.click();
      await settle();
      expect(prompts).toBe(1);
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect(location.hash).toBe(hashBefore);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toContain(ACTIVE);
      expect(($("d-edit") as HTMLTextAreaElement).value).toBe("unsaved overview draft");
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
      await closeOverview();
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      const edit = $("d-edit") as HTMLTextAreaElement;
      if (originalEdit && edit.value !== originalEdit) {
        edit.value = originalEdit;
        edit.dispatchEvent(new Event("input"));
        await settle();
      }
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("the command palette searches every project and drills into a cross-project card or board", async () => {
    await chooseBoard(PROJECT, "build");
    const OTHER_PROJECT = "other/repo";
    try {
      await pushOverviewSnapshot(54, overviewFixture({
        seq: 54,
        projects: [
          {
            id: "proj",
            name: PROJECT,
            boards: [{
              id: "build",
              name: "build",
              project: PROJECT,
              frozen: false,
              empty: false,
              activity: "working",
              columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
              cards: [{ id: ACTIVE, title: "Local card", column: "build", verb: "waiting_for_seat", since: "", age_seconds: 1 }],
              seams: [],
            }],
          },
          {
            id: "other",
            name: OTHER_PROJECT,
            boards: [
              {
                id: "ops",
                name: "ops",
                project: OTHER_PROJECT,
                frozen: false,
                empty: false,
                activity: "working",
                columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
                cards: [{ id: CROSS, title: "Cross estate card", column: "build", verb: "waiting_for_seat", since: "", age_seconds: 1 }],
                seams: [],
              },
              {
                id: "archive",
                name: "archive",
                project: OTHER_PROJECT,
                frozen: false,
                empty: true,
                activity: "working",
                columns: [],
                cards: [],
                seams: [],
              },
            ],
          },
        ],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
      const input = $("palette-input") as HTMLInputElement;
      input.value = "cross estate";
      input.dispatchEvent(new Event("input"));
      const cardRow = document.querySelector(`#palette-list .palette-item[data-id="${CROSS}"]`) as HTMLElement;
      expect(cardRow).not.toBeNull();
      expect(cardRow.dataset.project).toBe(OTHER_PROJECT);
      expect(cardRow.dataset.board).toBe("ops");
      expect(cardRow.textContent).toContain("other/repo / ops");
      cardRow.click();
      await settle();
      expect($("palette").hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${OTHER_PROJECT} · ops`);
      expect(selected()).toContain(CROSS);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(OTHER_PROJECT)}&board=ops`);
      $("wordmark").click();
      await settle();
      expect($("overview-view").hidden).toBe(false);
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
      input.value = "archive";
      input.dispatchEvent(new Event("input"));
      const boardRow = document.querySelector('#palette-list .palette-item[data-id="other/repo/archive"]') as HTMLElement;
      expect(boardRow).not.toBeNull();
      expect(boardRow.dataset.project).toBe(OTHER_PROJECT);
      expect(boardRow.dataset.board).toBe("archive");
      boardRow.click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${OTHER_PROJECT} · archive`);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(OTHER_PROJECT)}&board=archive`);
      if (!$("overview-view").hidden) await closeOverview();
    } finally {
      if (!$("palette").hidden) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      }
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("the attention rail lists estate attention links above the strips", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(45, overviewFixture({
        seq: 45,
        attention: [
          { project: PROJECT, board: "build", card: "young", title: "Young human", verb: "awaiting_human", step: "review", attempts: 0, since: "2026-12-20T08:59:00Z", age_seconds: 60 },
          { project: PROJECT, board: "review", card: "oldfail", title: "Old failure", verb: "failed", step: "2", attempts: 2, since: "2026-12-20T08:50:00Z", age_seconds: 600 },
          { project: PROJECT, board: "build", card: "run", title: "Running card", verb: "running", step: "1", attempts: 0, since: "", age_seconds: 9999 },
        ],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const view = $("overview-content");
      const rail = view.querySelector(".ov-attention-rail");
      expect(rail).not.toBeNull();
      const links = [...rail!.querySelectorAll(".ov-attention-link")] as HTMLElement[];
      expect(links.map((l) => l.dataset.id)).toEqual(["oldfail", "young"]);
      expect(links[0].getAttribute("data-project")).toBe(PROJECT);
      expect(links[0].getAttribute("data-board")).toBe("review");
      expect(links[0].getAttribute("href")).toBe("#card/oldfail");
      expect(links[0].textContent).toContain("Old failure");
      expect(links[0].textContent).toContain(`${PROJECT}/review`);
      expect(links[0].textContent).toContain("failed ×2");
      expect(links[0].querySelector(".ov-attention-verb-failed")).not.toBeNull();
      expect(links[0].textContent).toContain("10m 00s");
      expect(links[0].textContent).not.toContain("attempt");
      expect(links[0].querySelector(".ov-attention-step")).toBeNull();
      expect(links[1].textContent).toContain("1m 00s");
      expect(links[1].textContent).toContain(`${PROJECT}/build`);
      expect(links[1].querySelector(".ov-attention-verb-awaiting_human")).not.toBeNull();
      expect(links[1].querySelector(".ov-attention-step")?.textContent).toBe("review");
      expect(rail!.querySelectorAll(".ov-attention-item")).toHaveLength(2);
      expect(rail!.querySelectorAll("button, input, [role=button]")).toHaveLength(0);
      const html = view.innerHTML;
      expect(html.indexOf("ov-attention-rail")).toBeLessThan(html.indexOf("ov-summary"));
      expect(html.indexOf("ov-attention-rail")).toBeLessThan(html.indexOf("ov-strips"));
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview column popover opens on hover, focus and tap and lists that column's cards", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    try {
      const payload = (seq: number) => overviewFixture({
        seq,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [
              { id: "build", name: "build", state: "blocked", wip: 2, full: false, ready: 2, doing: 0, done: 0, published: 0 },
              { id: "review", name: "review", state: "human", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 },
              { id: "empty", name: "empty", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
            ],
            cards: [
              overviewCard("c1", "First build", "build", { verb: "running", step: "compile", age_seconds: 90, last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "persistent tail" } }),
              overviewCard("c2", "Seat build", "build", { verb: "waiting_for_seat", step: "ignored", age_seconds: 120, last_run: { step: "ignored", status: "waiting_for_seat", elapsed_seconds: 120, model: "fast", log_tail: "persistent tail" } }),
              overviewCard("c3", "Review card", "review", { verb: "awaiting_human", step: "review", age_seconds: 30 }),
            ],
            seams: [],
          }],
        }],
      });
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(60, payload(60));
      const view = $("overview-content");
      const viewEl = $("overview-view");
      const host = $("overview-col-pop") as HTMLElement;
      expect(host.hidden).toBe(true);
      const buildBtn = view.querySelector('button.ov-strip-col[data-column="build"]') as HTMLButtonElement;
      const reviewBtn = view.querySelector('button.ov-strip-col[data-column="review"]') as HTMLButtonElement;
      const emptyCell = view.querySelector('.ov-strip-col[data-column="empty"]') as HTMLElement;
      expect(buildBtn.tagName).toBe("BUTTON");
      expect(reviewBtn.tagName).toBe("BUTTON");
      expect(emptyCell.tagName).toBe("SPAN");
      expect(emptyCell.hasAttribute("aria-haspopup")).toBe(false);
      stubCellRect(buildBtn, 100, 200);
      stubCellRect(reviewBtn, 240, 200);
      const requestsBefore = requests.length;
      const socketsBefore = sockets.length;
      const storageBefore = JSON.stringify({ ...localStorage });

      const persistentRow = view.querySelector('.ov-progress .ov-progress-card[data-id="c2"]') as HTMLElement;
      expect(persistentRow).not.toBeNull();
      persistentRow.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect($("overview-peek").hidden).toBe(false);
      expect($("overview-peek").textContent).toContain("persistent tail");
      persistentRow.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect($("overview-peek").hidden).toBe(true);

      buildBtn.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(false);
      expect(host.getAttribute("aria-label")).toBe("Cards in Build");
      expect(host.getAttribute("role")).toBe("dialog");
      expect(buildBtn.getAttribute("aria-expanded")).toBe("true");
      expect(reviewBtn.getAttribute("aria-expanded")).toBe("false");
      expect(host.querySelector(".ov-col-pop-name")?.textContent).toBe("Build");
      expect(host.querySelector(".ov-col-pop-count")?.textContent).toBe("2 / 2");
      const rows = [...host.querySelectorAll(".ov-progress-card")] as HTMLElement[];
      expect(rows.map((r) => r.dataset.id)).toEqual(["c1", "c2"]);
      expect(rows[0].getAttribute("href")).toBe("#card/c1");
      expect(rows[0].dataset.project).toBe(PROJECT);
      expect(rows[0].dataset.board).toBe("build");
      expect(rows[0].textContent).toContain("running");
      expect(rows[0].textContent).toContain("First build");
      expect(rows[0].textContent).toContain("compile");
      expect(rows[0].textContent).toContain("1m 30s");
      expect(rows[1].textContent).toContain("waiting_for_seat");
      expect(rows[1].querySelector(".ov-progress-detail")).toBeNull();
      expect(host.style.left).toBe("100px");
      expect(host.style.top).toBe("224px");
      expect(host.style.width).toBe("380px");
      expect(host.style.maxHeight).toBe("360px");

      reviewBtn.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(false);
      expect(host.getAttribute("aria-label")).toBe("Cards in Review");
      expect(buildBtn.getAttribute("aria-expanded")).toBe("false");
      expect(reviewBtn.getAttribute("aria-expanded")).toBe("true");
      expect([...host.querySelectorAll(".ov-progress-card")].map((r) => (r as HTMLElement).dataset.id)).toEqual(["c3"]);
      expect(host.style.left).toBe("240px");

      viewEl.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false, relatedTarget: host }));
      expect(host.hidden).toBe(false);
      host.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false, relatedTarget: reviewBtn }));
      expect(host.hidden).toBe(false);
      viewEl.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false, relatedTarget: document.body }));
      expect(host.hidden).toBe(true);
      expect(host.innerHTML).toBe("");
      expect(host.getAttribute("aria-label")).toBeNull();
      expect(reviewBtn.getAttribute("aria-expanded")).toBe("false");

      buildBtn.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(host.hidden).toBe(false);
      expect(host.getAttribute("aria-label")).toBe("Cards in Build");
      expect(host.style.left).toBe("100px");
      const firstRow = host.querySelector(".ov-progress-card") as HTMLElement;
      viewEl.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: firstRow }));
      expect(host.hidden).toBe(false);
      viewEl.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: document.body }));
      expect(host.hidden).toBe(true);

      buildBtn.click();
      await settle();
      expect(host.hidden).toBe(false);
      expect(buildBtn.getAttribute("aria-expanded")).toBe("true");
      buildBtn.click();
      await settle();
      expect(host.hidden).toBe(false);
      reviewBtn.click();
      await settle();
      expect(host.hidden).toBe(false);
      expect(host.getAttribute("aria-label")).toBe("Cards in Review");
      expect(buildBtn.getAttribute("aria-expanded")).toBe("false");
      expect(reviewBtn.getAttribute("aria-expanded")).toBe("true");
      host.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(false);
      host.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(host.hidden).toBe(false);
      viewEl.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false, relatedTarget: document.body }));
      expect(host.hidden).toBe(true);

      emptyCell.click();
      await settle();
      expect(host.hidden).toBe(true);
      emptyCell.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(host.hidden).toBe(true);
      emptyCell.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(true);

      expect($("overview-view").hidden).toBe(false);
      expect(requests.length).toBe(requestsBefore);
      expect(sockets.length).toBe(socketsBefore);
      expect(JSON.stringify({ ...localStorage })).toBe(storageBefore);
      await closeOverview();
    } finally {
      restoreViewport();
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview column popover closes on escape, outside click, route change and snapshot replacement", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    try {
      const payload = (seq: number) => overviewFixture({
        seq,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: 2, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [overviewCard("c1", "Build card", "build")],
            seams: [],
          }],
        }],
      });
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(61, payload(61));
      const viewEl = $("overview-view");
      const host = $("overview-col-pop") as HTMLElement;
      const cell = () => $("overview-content").querySelector('button.ov-strip-col[data-column="build"]') as HTMLButtonElement;
      const openCell = () => {
        const btn = cell();
        stubCellRect(btn, 100, 200);
        btn.click();
        return btn;
      };

      let btn = openCell();
      await settle();
      expect(host.hidden).toBe(false);
      (host.querySelector(".ov-progress-card") as HTMLElement).focus();
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
      expect(host.hidden).toBe(true);
      expect($("overview-view").hidden).toBe(false);
      expect(document.activeElement).toBe(btn);
      expect(btn.getAttribute("aria-expanded")).toBe("false");

      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
      expect(host.hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);

      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(62, payload(62));
      btn = openCell();
      await settle();
      expect(host.hidden).toBe(false);
      host.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      expect(host.hidden).toBe(false);
      document.body.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      expect(host.hidden).toBe(true);
      expect($("overview-view").hidden).toBe(false);
      expect(btn.getAttribute("aria-expanded")).toBe("false");

      btn = openCell();
      await settle();
      expect(host.hidden).toBe(false);
      const boardUrl = location.pathname + location.search;
      history.pushState(null, "", boardUrl);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect(host.hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);

      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(63, payload(63));
      btn = openCell();
      await settle();
      expect(host.hidden).toBe(false);
      await pushOverviewSnapshot(64, payload(64));
      expect(host.hidden).toBe(true);
      expect(host.innerHTML).toBe("");
      expect($("overview-content").querySelector(".ov-estate")?.getAttribute("data-seq")).toBe("64");
      expect($("overview-view").hidden).toBe(false);

      btn = openCell();
      await settle();
      expect(host.hidden).toBe(false);
      btn.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(false);
      $("wordmark").click();
      await settle();
      expect(host.hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);
    } finally {
      restoreViewport();
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview popover card rows drill through and back returns to the overview", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    try {
      const payload = (seq: number) => overviewFixture({
        seq,
        attention: [{ project: PROJECT, board: "build", card: "attention-card", title: "Attention card", verb: "awaiting_human", step: "review", attempts: 1, since: "2026-12-20T08:59:00Z", age_seconds: 60 }],
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 2, doing: 0, done: 0, published: 0 }],
            cards: [
              overviewCard(CROSS, "Popover card", "build", { verb: "running", step: "compile", age_seconds: 90, last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "popover tail\nsecond line" } }),
              overviewCard("seat-card", "Seat wait", "build", { verb: "waiting_for_seat", step: "ignored", age_seconds: 120 }),
              overviewCard("attention-card", "Attention card", "build", { verb: "awaiting_human", step: "review", age_seconds: 60, last_run: { step: "review", status: "awaiting_human", elapsed_seconds: 60, model: "fast", log_tail: "attention tail" } }),
            ],
            seams: [],
          }],
        }],
      });
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(65, payload(65));
      const viewEl = $("overview-view");
      const host = $("overview-col-pop") as HTMLElement;
      const btn = $("overview-content").querySelector('button.ov-strip-col[data-column="build"]') as HTMLButtonElement;
      stubCellRect(btn, 100, 200);
      btn.click();
      await settle();
      expect(host.hidden).toBe(false);
      const rows = [...host.querySelectorAll(".ov-progress-card")] as HTMLElement[];
      expect(rows.map((r) => r.dataset.id)).toEqual([CROSS, "seat-card", "attention-card"]);
      const peek = $("overview-peek");
      expect(peek.hidden).toBe(true);
      rows[0].dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      rows[0].dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(peek.hidden).toBe(true);
      expect(host.hidden).toBe(false);
      const before = location.pathname + location.search + location.hash;
      const requestsBefore = requests.length;
      const overviewRequestsBefore = overviewRequests.length;

      const title = rows[0].querySelector(".ov-progress-title") as HTMLElement;
      title.click();
      await settle();
      expect(host.hidden).toBe(true);
      expect(host.innerHTML).toBe("");
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toContain(CROSS);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(overviewRequests.length).toBe(overviewRequestsBefore);
      expect(requests.slice(requestsBefore).some((r) => r.startsWith("/api/overview"))).toBe(false);
      const requestsAfterDrill = requests.length;

      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("overview-content").querySelector(".ov-strip-board")).not.toBeNull();

      const attention = $("overview-content").querySelector(".ov-attention-link") as HTMLElement;
      attention.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(peek.hidden).toBe(false);
      attention.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(peek.hidden).toBe(true);

      const btn2 = $("overview-content").querySelector('button.ov-strip-col[data-column="build"]') as HTMLButtonElement;
      stubCellRect(btn2, 100, 200);
      btn2.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(host.hidden).toBe(false);
      viewEl.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false, relatedTarget: document.body }));
      expect(host.hidden).toBe(true);
      expect(requests.length).toBe(requestsAfterDrill);
    } finally {
      restoreViewport();
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("persistent non-running cards in progress rows hover peek and drill through to the card", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    try {
      const payload = (seq: number) => overviewFixture({
        seq,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [
              overviewCard(CROSS, "Persistent card", "build", { verb: "waiting_for_seat", step: "ignored", age_seconds: 90, last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "persistent tail\nsecond line" } }),
              overviewCard("seat-card", "Seat wait", "build", { verb: "waiting_for_seat", step: "ignored", age_seconds: 120 }),
            ],
            seams: [],
          }],
        }],
      });
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(70, payload(70));
      const view = $("overview-content");
      const peek = $("overview-peek");
      const row = view.querySelector(".ov-progress .ov-progress-card") as HTMLElement;
      expect(row).not.toBeNull();
      expect(row.querySelector(".ov-progress-column")?.textContent).toBe("Build");
      const requestsBefore = requests.length;
      const overviewRequestsBefore = overviewRequests.length;
      const socketsBefore = sockets.length;

      row.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(peek.hidden).toBe(false);
      expect(peek.textContent).toContain("compile");
      expect(peek.textContent).toContain("persistent tail");
      expect(peek.textContent).not.toContain("second line");
      expect(requests.length).toBe(requestsBefore);
      expect(sockets.length).toBe(socketsBefore);
      row.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(peek.hidden).toBe(true);

      row.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(peek.hidden).toBe(false);
      row.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: document.body }));
      expect(peek.hidden).toBe(true);

      const before = location.pathname + location.search + location.hash;
      (row.querySelector(".ov-progress-title") as HTMLElement).click();
      await settle();
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toContain(CROSS);
      expect(location.hash).toBe("");
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(overviewRequests.length).toBe(overviewRequestsBefore);
      expect(requests.slice(requestsBefore).some((r) => r.startsWith("/api/overview"))).toBe(false);

      history.replaceState(null, "", before);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect($("overview-content").querySelector(".ov-progress .ov-progress-card")).not.toBeNull();
    } finally {
      restoreViewport();
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview running progress row hover shows the agent-slot detail popover", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    const agentsWS = live.find((s) => s.path === "/ws/agents")!;
    const detail = () => $("seat-detail");
    const peek = () => $("overview-peek");
    const RICH_CARD = {
      ...ACTIVE_CARD,
      created_at: "2026-12-21T19:47:00Z",
      project: { name: PROJECT },
      running: "compile",
      last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
    };
    const reportBody = () => ({
      from: "2026-12-21T19:47:00Z",
      to: "2026-12-26T08:00:00Z",
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards: [{
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events: [
          { kind: "transition", at: "2026-12-21T19:48:00Z", to: "review", sub_column: "waiting" },
          { kind: "transition", at: "2026-12-21T19:49:00Z", to: "build", sub_column: "ready" },
        ],
      }],
    });
    try {
      activeCard = RICH_CARD;
      cardFailure = null;
      reportFailure = null;
      reportPayload = () => reportBody();
      agentsWS.push({ type: "agents", data: { slots: 1, held: 1, running: [{ slot: 0, cardId: ACTIVE, piStatus: "running" }] } });
      await settle();
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(71, overviewFixture({
        seq: 71,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [overviewCard(ACTIVE, "Snapshot run title", "build", {
              verb: "running",
              step: "compile",
              age_seconds: 90,
              last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "overview tail" },
            })],
            seams: [],
          }],
        }],
      }));
      const row = $("overview-content").querySelector(`.ov-progress .ov-progress-card[data-id="${ACTIVE}"]`) as HTMLElement;
      expect(row).not.toBeNull();
      stubCellRect(row, 100, 100);
      requests.length = 0;
      reportRequests.length = 0;

      row.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card details");
      expect(detail().innerHTML).toContain("Snapshot run title");
      expect(detail().innerHTML).toContain("386573dd");
      expect(peek().hidden).toBe(true);
      expect(row.getAttribute("aria-describedby")).toBe("seat-detail");
      await settle();

      const html = detail().innerHTML;
      expect(detail().hidden).toBe(false);
      expect(html).toContain("Build the Closed tab");
      expect(html).not.toContain("Snapshot run title");
      expect(html).toContain("386573dd");
      expect(html).toContain(`${PROJECT} / build`);
      expect(html).toContain("build / ready");
      const stats = [...detail().querySelectorAll(".seat-detail-stat")].map((stat) => [
        stat.querySelector(".seat-detail-label")?.textContent,
        stat.querySelector(".seat-detail-value")?.textContent,
      ]);
      expect(stats.slice(0, 2)).toEqual([["Pi", "running"], ["Step", "compile"]]);
      expect(stats[2][0]).toBe("Run");
      expect(stats[2][1]).not.toBe("—");
      expect(detail().querySelectorAll(".seat-detail-stage")).toHaveLength(3);
      expect(detail().querySelector(".seat-detail-stage.live")?.textContent).toContain("build / ready");
      expect(detail().querySelector(".seat-detail-note")).toBeNull();
      expect(detail().style.left).toBe("100px");
      expect(detail().style.top).toBe("130px");
      expect(detail().style.width).toBe("320px");
      expect(peek().hidden).toBe(true);
      expect(requests).toHaveLength(2);
      expect(requests[0]).toBe(`/api/cards/${ACTIVE}`);
      expect(requests[1].startsWith("/api/report?")).toBe(true);
      expect(reportRequests).toHaveLength(1);
      const q = new URLSearchParams(reportRequests[0].split("?")[1]);
      expect(q.get("project")).toBe(PROJECT);
      expect(q.get("board")).toBe("build");
      expect(q.get("from")).toBe("2026-12-21T19:47:00.000Z");
      expect(q.get("to")).toBeTruthy();

      row.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(row.hasAttribute("aria-describedby")).toBe(false);

      row.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(requests).toHaveLength(2);
      expect(reportRequests).toHaveLength(1);
    } finally {
      if (!detail().hidden) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      }
      history.replaceState(null, "", location.pathname + location.search);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      restoreViewport();
      activeCard = ACTIVE_CARD;
      cardFailure = null;
      cardGate = null;
      reportFailure = null;
      reportPayload = null;
      agentsWS.push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
      await settle();
      await pushOverviewSnapshot(1, overviewFixture());
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview running progress row hover without a live seat handles loading, card-fetch error and report failure", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    const agentsWS = live.find((s) => s.path === "/ws/agents")!;
    const detail = () => $("seat-detail");
    const RICH_CARD = {
      ...ACTIVE_CARD,
      created_at: "2026-12-21T19:47:00Z",
      project: { name: PROJECT },
      running: "compile",
      last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
    };
    const reportBody = () => ({
      from: "2026-12-21T19:47:00Z",
      to: "2026-12-26T08:00:00Z",
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards: [{
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events: [],
      }],
    });
    try {
      activeCard = RICH_CARD;
      cardFailure = null;
      reportFailure = null;
      reportPayload = () => reportBody();
      agentsWS.push({ type: "agents", data: { slots: 1, held: 0, running: [] } });
      await settle();
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const payload = (seq: number) => overviewFixture({
        seq,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [overviewCard(ACTIVE, "Snapshot run title", "build", {
              verb: "running",
              step: "compile",
              age_seconds: 90,
              last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "overview tail" },
            })],
            seams: [],
          }],
        }],
      });
      await pushOverviewSnapshot(72, payload(72));
      const row = () => $("overview-content").querySelector(`.ov-progress .ov-progress-card[data-id="${ACTIVE}"]`) as HTMLElement;
      const richRow = row();
      stubCellRect(richRow, 100, 100);
      requests.length = 0;
      reportRequests.length = 0;

      let resolveGate!: () => void;
      cardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      richRow.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card details");
      expect(requests).toEqual([`/api/cards/${ACTIVE}`]);
      richRow.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      expect(requests).toEqual([`/api/cards/${ACTIVE}`]);
      cardGate = null;
      resolveGate();
      await settle();
      expect(requests).toHaveLength(2);
      expect(reportRequests).toHaveLength(1);
      const pi = () => [...detail().querySelectorAll(".seat-detail-stat")]
        .find((stat) => stat.querySelector(".seat-detail-label")?.textContent === "Pi")
        ?.querySelector(".seat-detail-value")?.textContent;
      expect(pi()).toBe("—");
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain(`${PROJECT} / build`);
      richRow.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: document.body }));
      richRow.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(detail().hidden).toBe(true);

      agentsWS.push({ type: "agents", data: { slots: 1, held: 0, running: [] } });
      await settle();
      requests.length = 0;
      reportRequests.length = 0;
      cardFailure = "card offline";
      richRow.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(detail().innerHTML).toContain("Loading card details");
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Snapshot run title");
      expect(detail().innerHTML).toContain("386573dd");
      expect(detail().innerHTML).toContain("Details unavailable");
      expect(detail().innerHTML).not.toContain("Loading card details");
      expect(requests).toEqual([`/api/cards/${ACTIVE}`]);
      expect(reportRequests).toHaveLength(0);
      richRow.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(detail().hidden).toBe(true);

      agentsWS.push({ type: "agents", data: { slots: 1, held: 0, running: [] } });
      await settle();
      requests.length = 0;
      reportRequests.length = 0;
      cardFailure = null;
      reportFailure = "report offline";
      richRow.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain(`${PROJECT} / build`);
      expect(detail().innerHTML).toContain("build / ready");
      expect(detail().innerHTML).toContain("History unavailable or incomplete.");
      expect(pi()).toBe("—");
      expect(requests).toHaveLength(2);
      expect(requests[0]).toBe(`/api/cards/${ACTIVE}`);
      expect(reportRequests).toHaveLength(1);
    } finally {
      if (!detail().hidden) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      }
      history.replaceState(null, "", location.pathname + location.search);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      restoreViewport();
      activeCard = ACTIVE_CARD;
      cardFailure = null;
      cardGate = null;
      reportFailure = null;
      reportPayload = null;
      agentsWS.push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
      await settle();
      await pushOverviewSnapshot(1, overviewFixture());
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview rich hover closes on leave, focusout, switch, Escape, outside click, column popover, route change, Back and snapshot repaint", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    const agentsWS = live.find((s) => s.path === "/ws/agents")!;
    const detail = () => $("seat-detail");
    const peek = () => $("overview-peek");
    const host = () => $("overview-col-pop") as HTMLElement;
    const RICH_CARD = {
      ...ACTIVE_CARD,
      created_at: "2026-12-21T19:47:00Z",
      project: { name: PROJECT },
      running: "compile",
      last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
    };
    const reportBody = () => ({
      from: "2026-12-21T19:47:00Z",
      to: "2026-12-26T08:00:00Z",
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards: [{
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events: [],
      }],
    });
    const payload = (seq: number) => overviewFixture({
      seq,
      projects: [{
        id: "proj",
        name: PROJECT,
        boards: [{
          id: "build",
          name: "build",
          project: PROJECT,
          frozen: false,
          empty: false,
          activity: "working",
          columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 2, doing: 0, done: 0, published: 0 }],
          cards: [
            overviewCard(ACTIVE, "Overview run", "build", {
              verb: "running",
              step: "compile",
              age_seconds: 90,
              last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "run tail" },
            }),
            overviewCard(CROSS, "Waiting row", "build", {
              verb: "waiting_for_seat",
              step: "ignored",
              age_seconds: 120,
              last_run: { step: "ignored", status: "waiting_for_seat", elapsed_seconds: 120, model: "fast", log_tail: "wait tail" },
            }),
          ],
          seams: [],
        }],
      }],
    });
    const row = (id = ACTIVE) => $("overview-content").querySelector(`.ov-progress .ov-progress-card[data-id="${id}"]`) as HTMLElement;
    const openRich = async () => {
      const el = row(ACTIVE);
      stubCellRect(el, 100, 100);
      el.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      await settle();
      return el;
    };
    try {
      activeCard = RICH_CARD;
      cardFailure = null;
      reportFailure = null;
      reportPayload = () => reportBody();
      agentsWS.push({ type: "agents", data: { slots: 1, held: 1, running: [{ slot: 0, cardId: ACTIVE, piStatus: "running" }] } });
      await settle();
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(80, payload(80));

      let el = await openRich();
      expect(detail().hidden).toBe(false);
      expect(el.getAttribute("aria-describedby")).toBe("seat-detail");
      expect(detail().style.left).toBe("100px");
      expect(detail().style.top).toBe("130px");
      stubCellRect(el, 260, 320);
      window.dispatchEvent(new Event("resize"));
      expect(detail().hidden).toBe(false);
      expect(detail().style.left).toBe("260px");
      expect(detail().style.top).toBe("350px");
      el.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(el.hasAttribute("aria-describedby")).toBe(false);

      el = row(ACTIVE);
      el.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
      await settle();
      expect(detail().hidden).toBe(false);
      el.dispatchEvent(new FocusEvent("focusout", { bubbles: true, relatedTarget: document.body }));
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);

      el = await openRich();
      expect(detail().hidden).toBe(false);
      const waitRow = row(CROSS);
      waitRow.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);
      expect(peek().hidden).toBe(false);
      expect(peek().textContent).toContain("wait tail");
      waitRow.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(peek().hidden).toBe(true);
      const switchRow = await openRich();
      expect(peek().hidden).toBe(true);
      expect(detail().hidden).toBe(false);
      expect(switchRow.getAttribute("aria-describedby")).toBe("seat-detail");
      switchRow.dispatchEvent(new PointerEvent("pointerleave", { bubbles: false }));
      expect(detail().hidden).toBe(true);

      el = await openRich();
      expect(detail().hidden).toBe(false);
      el.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      expect(detail().hidden).toBe(false);
      document.body.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);

      el = await openRich();
      expect(detail().hidden).toBe(false);
      const btn = $("overview-content").querySelector('button.ov-strip-col[data-column="build"]') as HTMLButtonElement;
      stubCellRect(btn, 100, 200);
      btn.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);
      expect(host().hidden).toBe(false);
      expect(peek().hidden).toBe(true);
      document.body.dispatchEvent(new PointerEvent("pointerdown", { bubbles: true }));
      expect(host().hidden).toBe(true);

      el = await openRich();
      expect(detail().hidden).toBe(false);
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);
      expect($("overview-view").hidden).toBe(false);
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
      expect($("overview-view").hidden).toBe(true);

      await pushOverviewRoute({ project: PROJECT, board: "build" });
      el = await openRich();
      expect(detail().hidden).toBe(false);
      const oldRow = el;
      await pushOverviewSnapshot(81, payload(81));
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(oldRow.hasAttribute("aria-describedby")).toBe(false);
      expect(row(ACTIVE)).not.toBeNull();
      expect(row(ACTIVE).hasAttribute("aria-describedby")).toBe(false);

      el = await openRich();
      expect(detail().hidden).toBe(false);
      const overviewUrl = location.hash;
      (el.querySelector(".ov-progress-title") as HTMLElement).click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(el.hasAttribute("aria-describedby")).toBe(false);
      expect($("overview-view").hidden).toBe(true);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toContain(ACTIVE);

      history.replaceState(null, "", `${location.pathname}${location.search}${overviewUrl}`);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect($("overview-view").hidden).toBe(false);
      el = await openRich();
      expect(detail().hidden).toBe(false);
      history.replaceState(null, "", location.pathname + location.search);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      expect(detail().hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);

      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(82, payload(82));
      el = await openRich();
      expect(detail().hidden).toBe(false);
      $("wordmark").click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect($("overview-view").hidden).toBe(true);
    } finally {
      if (!detail().hidden) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      }
      history.replaceState(null, "", location.pathname + location.search);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      restoreViewport();
      const activeClose = document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"] .tab-close`) as HTMLElement | null;
      if (activeClose) {
        activeClose.click();
        await settle();
      }
      activeCard = ACTIVE_CARD;
      cardFailure = null;
      cardGate = null;
      reportFailure = null;
      reportPayload = null;
      agentsWS.push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
      await settle();
      await pushOverviewSnapshot(1, overviewFixture());
      await chooseBoard(PROJECT, "build");
    }
  });

  test("an agents snapshot re-anchors and refreshes an open overview running detail", async () => {
    await chooseBoard(PROJECT, "build");
    const restoreViewport = setViewport(1000, 600);
    const agentsWS = live.find((s) => s.path === "/ws/agents")!;
    const detail = () => $("seat-detail");
    const RICH_CARD = {
      ...ACTIVE_CARD,
      created_at: "2026-12-21T19:47:00Z",
      project: { name: PROJECT },
      running: "compile",
      last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
    };
    const reportBody = () => ({
      from: "2026-12-21T19:47:00Z",
      to: "2026-12-26T08:00:00Z",
      columns: ["build", "review", "closed"],
      markers: [],
      markers_error: "",
      cards: [{
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events: [],
      }],
    });
    try {
      activeCard = RICH_CARD;
      cardFailure = null;
      reportFailure = null;
      reportPayload = () => reportBody();
      agentsWS.push({ type: "agents", data: { slots: 1, held: 1, running: [{ slot: 0, cardId: ACTIVE, piStatus: "running" }] } });
      await settle();
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      await pushOverviewSnapshot(83, overviewFixture({
        seq: 83,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [{
            id: "build",
            name: "build",
            project: PROJECT,
            frozen: false,
            empty: false,
            activity: "working",
            columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
            cards: [overviewCard(ACTIVE, "Overview run", "build", {
              verb: "running",
              step: "compile",
              age_seconds: 90,
              last_run: { step: "compile", status: "running", elapsed_seconds: 90, model: "fast", log_tail: "overview tail" },
            })],
            seams: [],
          }],
        }],
      }));
      const row = $("overview-content").querySelector(`.ov-progress .ov-progress-card[data-id="${ACTIVE}"]`) as HTMLElement;
      stubCellRect(row, 100, 100);
      requests.length = 0;
      reportRequests.length = 0;
      row.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(requests).toHaveLength(2);
      expect(reportRequests).toHaveLength(1);
      const pi = () => [...detail().querySelectorAll(".seat-detail-stat")]
        .find((stat) => stat.querySelector(".seat-detail-label")?.textContent === "Pi")
        ?.querySelector(".seat-detail-value")?.textContent;
      expect(pi()).toBe("running");

      agentsWS.push({ type: "agents", data: { slots: 1, held: 1, running: [{ slot: 0, cardId: ACTIVE, piStatus: "idle" }] } });
      await settle();
      expect(detail().hidden).toBe(false);
      expect(row.isConnected).toBe(true);
      expect(row.getAttribute("aria-describedby")).toBe("seat-detail");
      expect(row).toBe($("overview-content").querySelector(`.ov-progress .ov-progress-card[data-id="${ACTIVE}"]`));
      expect(requests.filter((r) => r === `/api/cards/${ACTIVE}`)).toHaveLength(2);
      expect(reportRequests).toHaveLength(2);
      expect(pi()).toBe("idle");
      expect(detail().innerHTML).toContain("Build the Closed tab");
    } finally {
      if (!detail().hidden) {
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      }
      history.replaceState(null, "", location.pathname + location.search);
      window.dispatchEvent(new PopStateEvent("popstate"));
      await settle();
      restoreViewport();
      activeCard = ACTIVE_CARD;
      cardFailure = null;
      cardGate = null;
      reportFailure = null;
      reportPayload = null;
      agentsWS.push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
      await settle();
      await pushOverviewSnapshot(1, overviewFixture());
      await chooseBoard(PROJECT, "build");
    }
  });

  test("overview empty columns and strips render without popovers", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(66, overviewFixture({
        seq: 66,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [
            {
              id: "build",
              name: "build",
              project: PROJECT,
              frozen: false,
              empty: false,
              activity: "working",
              columns: [
                { id: "empty", name: "empty", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
                { id: "mismatch", name: "mismatch", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
              ],
              cards: [overviewCard("c1", "Other column", "elsewhere")],
              seams: [],
            },
            { id: "bare", name: "bare", project: PROJECT, frozen: false, empty: true, activity: "silent", columns: [], cards: [], seams: [] },
          ],
        }],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const view = $("overview-content");
      const host = $("overview-col-pop") as HTMLElement;
      expect(host.hidden).toBe(true);
      expect(view.querySelectorAll("button.ov-strip-col")).toHaveLength(0);
      const cells = [...view.querySelectorAll(".ov-strip-col")] as HTMLElement[];
      expect(cells.map((c) => c.dataset.column)).toEqual(["empty", "mismatch"]);
      expect(cells.every((c) => c.tagName === "SPAN")).toBe(true);
      expect(cells.every((c) => !c.hasAttribute("aria-haspopup") && !c.hasAttribute("aria-expanded"))).toBe(true);
      expect(view.querySelectorAll(".ov-strip-board .ov-progress-card")).toHaveLength(0);
      expect(view.querySelectorAll(".ov-progress .ov-progress-card")).toHaveLength(1);
      expect(view.querySelector('.ov-strip-board[data-board="bare"] .ov-strip-cols')?.innerHTML).toBe("");
      expect(view.querySelector(".ov-strip-board")?.textContent).not.toContain("Other column");
      const requestsBefore = requests.length;
      const socketsBefore = sockets.length;
      const storageBefore = JSON.stringify({ ...localStorage });
      for (const cell of cells) {
        cell.dispatchEvent(new PointerEvent("pointerenter", { bubbles: false }));
        cell.dispatchEvent(new FocusEvent("focusin", { bubbles: true }));
        cell.click();
        await settle();
        expect(host.hidden).toBe(true);
        expect(host.innerHTML).toBe("");
      }
      expect($("overview-view").hidden).toBe(false);
      expect(requests.length).toBe(requestsBefore);
      expect(sockets.length).toBe(socketsBefore);
      expect(JSON.stringify({ ...localStorage })).toBe(storageBefore);
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

  test("silent and frozen boards render grey strips without a quiet fold", async () => {
    await chooseBoard(PROJECT, "build");
    try {
      await pushOverviewSnapshot(40, overviewFixture({
        seq: 40,
        projects: [{
          id: "proj",
          name: PROJECT,
          boards: [
            { id: "build", name: "build", project: PROJECT, frozen: false, empty: true, activity: "working", columns: [{ id: "build", state: "ok", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 }], cards: [], seams: [] },
            { id: "quiet", name: "quiet", project: PROJECT, frozen: false, empty: true, activity: "silent", columns: [{ id: "build", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 }], cards: [], seams: [] },
            { id: "parked", name: "parked", project: PROJECT, frozen: true, empty: true, activity: "frozen", columns: [{ id: "build", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 }], cards: [], seams: [] },
          ],
        }],
      }));
      await pushOverviewRoute({ project: PROJECT, board: "build" });
      const view = $("overview-content");
      expect(view.querySelectorAll(".ov-strip-board")).toHaveLength(3);
      expect([...view.querySelectorAll(".ov-strip-board")].map((b) => (b as HTMLElement).dataset.board)).toEqual(["build", "quiet", "parked"]);
      expect(view.querySelector('.ov-strip-board[data-board="build"]')?.getAttribute("data-inactive")).toBe("false");
      expect(view.querySelector('.ov-strip-board[data-board="quiet"]')?.getAttribute("data-inactive")).toBe("true");
      expect(view.querySelector('.ov-strip-board[data-board="parked"]')?.getAttribute("data-inactive")).toBe("true");
      expect(view.querySelector('.ov-strip-board[data-board="quiet"] .ov-activity')?.textContent).toBe("silent");
      expect(view.querySelector('.ov-strip-board[data-board="parked"] .ov-activity')?.textContent).toBe("frozen");
      expect(view.querySelectorAll(".ov-quiet-toggle, .ov-quiet-line, .ov-quiet-board")).toHaveLength(0);
      const requestsBefore = overviewRequests.length;
      const socketsBefore = overviewSockets().length;
      const storageBefore = localStorage.length;
      const hashBefore = location.hash;
      expect($("overview-view").hidden).toBe(false);
      expect(location.hash).toBe(hashBefore);
      expect(overviewRequests).toHaveLength(requestsBefore);
      expect(overviewSockets()).toHaveLength(socketsBefore);
      expect(localStorage.length).toBe(storageBefore);
      await closeOverview();
    } finally {
      await pushOverviewSnapshot(1, overviewFixture());
      history.replaceState(null, "", location.pathname + location.search);
      await chooseBoard(PROJECT, "build");
    }
  });

});

describe("new card entry points", () => {
  const stubShowModal = () => {
    const dlg = $("dlg-new") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    let calls = 0;
    dlg.showModal = () => {
      calls++;
    };
    return {
      calls: () => calls,
      restore: () => {
        if (hadOwn) dlg.showModal = original;
        else delete dlg.showModal;
      },
    };
  };

  test("the header has no New card button but keeps the panel toggle", () => {
    expect(document.querySelector("#new-card")).toBeNull();
    expect($("panel-toggle")).not.toBeNull();
    expect($("dlg-new")).not.toBeNull();
  });

  test("the palette New card row opens the modal", () => {
    const stub = stubShowModal();
    try {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
      const row = [...document.querySelectorAll("#palette-list .palette-item")].find((b) =>
        b.textContent!.includes("New card"),
      ) as HTMLElement;
      expect(row).toBeDefined();
      row.click();
      expect(stub.calls()).toBe(1);
      expect($("palette").hidden).toBe(true);
    } finally {
      stub.restore();
    }
  });

  test("n opens the new-card modal", () => {
    const stub = stubShowModal();
    try {
      if (document.activeElement instanceof HTMLElement) document.activeElement.blur();
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "n", bubbles: true }));
      expect(stub.calls()).toBe(1);
    } finally {
      stub.restore();
    }
  });
});

describe("column info popover wiring", () => {
  const boardWS = () => live.find((s) => s.path === "/ws/board")!;
  const colBtn = (id: string) => document.querySelector(`#board [data-act="col-info"][data-col="${id}"]`) as HTMLButtonElement;
  const info = () => $("col-info");
  const stubRect = (btn: HTMLElement, left: number, top: number) => {
    const rect = { left, right: left + 30, top, bottom: top + 30, width: 30, height: 30, x: left, y: top, toJSON: () => ({}) };
    btn.getBoundingClientRect = () => rect as DOMRect;
  };
  const open = async (id = "build") => {
    colBtn(id).click();
    await settle();
  };
  const key = (k: string) => document.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));

  test("clicking the info button opens the dialog and clicking again closes it", async () => {
    stubRect(colBtn("build"), 100, 100);
    expect(info().hidden).toBe(true);
    await open();
    expect(info().hidden).toBe(false);
    expect(info().innerHTML).toContain(`aria-label="entry"`);
    expect(info().innerHTML).toContain("build-tests");
    expect(info().textContent).toContain("Build the card on its branch.");
    expect(colBtn("build").getAttribute("aria-expanded")).toBe("true");
    expect(info().style.left).toBe("100px");
    expect(info().style.top).toBe("136px");

    colBtn("build").click();
    await settle();
    expect(info().hidden).toBe(true);
    expect(info().innerHTML).toBe("");
    expect(colBtn("build").getAttribute("aria-expanded")).toBe("false");
  });

  test("clicking another column's info button swaps the content and aria-expanded", async () => {
    stubRect(colBtn("build"), 100, 100);
    stubRect(colBtn("review"), 300, 100);
    await open("build");
    const buildBtn = colBtn("build");
    await open("review");
    expect(info().hidden).toBe(false);
    expect(info().innerHTML).toContain("review-shape");
    expect(info().textContent).toContain("Review the card.");
    expect(info().innerHTML).not.toContain("build-tests");
    expect(colBtn("review").getAttribute("aria-expanded")).toBe("true");
    expect(buildBtn.getAttribute("aria-expanded")).toBe("false");

    colBtn("review").dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
    await settle();
    expect(info().hidden).toBe(false);

    info().dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
    await settle();
    expect(info().hidden).toBe(false);

    const inner = info().querySelector(".ci-gate");
    expect(inner).not.toBeNull();
    inner!.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
    await settle();
    expect(info().hidden).toBe(false);

    document.querySelector("header")!.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
    await settle();
    expect(info().hidden).toBe(true);
    expect(colBtn("review").getAttribute("aria-expanded")).toBe("false");
  });

  test("Escape closes the dialog and returns focus to its button", async () => {
    stubRect(colBtn("build"), 100, 100);
    await open("build");
    $("panel-toggle").focus();
    expect(document.activeElement).not.toBe(colBtn("build"));
    key("Escape");
    await settle();
    expect(info().hidden).toBe(true);
    expect(document.activeElement).toBe(colBtn("build"));
    expect(colBtn("build").getAttribute("aria-expanded")).toBe("false");
  });

  test("scrolling #board closes the dialog", async () => {
    stubRect(colBtn("build"), 100, 100);
    await open("build");
    $("board").dispatchEvent(new Event("scroll"));
    await settle();
    expect(info().hidden).toBe(true);
  });

  test("a window resize re-places the dialog from the button's fresh rect", async () => {
    const btn = colBtn("build");
    stubRect(btn, 100, 100);
    await open("build");
    const beforeLeft = info().style.left;
    const beforeTop = info().style.top;
    stubRect(colBtn("build"), 200, 160);
    window.dispatchEvent(new Event("resize"));
    await settle();
    expect(info().style.left).not.toBe(beforeLeft);
    expect(info().style.top).not.toBe(beforeTop);
    expect(info().style.left).toBe("200px");
    expect(info().style.top).toBe("196px");
    key("Escape");
    await settle();
  });

  test("a board push re-renders an open dialog and a push without the column closes it", async () => {
    const ws = boardWS();
    try {
      stubRect(colBtn("build"), 100, 100);
      await open("build");
      const freshBoard = {
        ...BOARD,
        columns: [
          { ...BOARD.columns[0], definition: { description: "Fresh build definition.", gates: [{ id: "fresh-gate", type: "command", run: "true" }] } },
          BOARD.columns[1],
        ],
      };
      ws.push({ type: "board", seq: 9101, data: { board: freshBoard } });
      await settle();
      expect(info().hidden).toBe(false);
      expect(info().innerHTML).toContain("fresh-gate");
      expect(info().innerHTML).not.toContain("build-tests");
      expect(colBtn("build").getAttribute("aria-expanded")).toBe("true");

      ws.push({ type: "board", seq: 9102, data: { board: { ...BOARD, columns: [BOARD.columns[1]] } } });
      await settle();
      expect(info().hidden).toBe(true);
      expect(info().innerHTML).toBe("");
      expect(colBtn("build")).toBeNull();
    } finally {
      ws.push({ type: "board", seq: 9103, data: { board: BOARD } });
      await settle();
      if (!info().hidden) {
        document.querySelector("header")!.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
        await settle();
      }
    }
  });

  test("clicking a popover file link opens the file tab and closes the popover", async () => {
    stubRect(colBtn("build"), 100, 100);
    await open("build");
    expect(info().hidden).toBe(false);
    const link = info().querySelector('a[href="#file/docs/ui-ux.md"]') as HTMLAnchorElement;
    expect(link).not.toBeNull();
    expect(link.textContent).toBe("docs/ui-ux.md");
    const fileCalls = () => requests.filter((r) => r.startsWith("/api/session/file")).length;
    const before = fileCalls();
    link.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await settle();
    expect(info().hidden).toBe(true);
    expect(info().innerHTML).toBe("");
    expect(colBtn("build").getAttribute("aria-expanded")).toBe("false");
    expect(fileCalls()).toBe(before + 1);
    expect(selected()).toEqual(["docs/ui-ux.md"]);
    expect(shown()).toEqual(["file-tab"]);
    expect(requests.at(-1)).toContain("path=docs%2Fui-ux.md");
    const close = document.querySelector('#tabstrip .tab-item[data-id="docs/ui-ux.md"] .tab-close') as HTMLElement | null;
    if (close) {
      close.click();
      await settle();
    }
  });

  test("a popover file link with an invalid href opens nothing", async () => {
    stubRect(colBtn("build"), 100, 100);
    await open("build");
    const fileCalls = () => requests.filter((r) => r.startsWith("/api/session/file")).length;
    const before = fileCalls();
    const bad = document.createElement("a");
    bad.setAttribute("href", "#file/..%2Fsecrets");
    info().appendChild(bad);
    bad.dispatchEvent(new MouseEvent("click", { bubbles: true, cancelable: true }));
    await settle();
    expect(fileCalls()).toBe(before);
    expect(shown()).not.toContain("file-tab");
    expect(info().hidden).toBe(false);
    key("Escape");
    await settle();
    expect(info().hidden).toBe(true);
  });

  test("selecting another board closes the dialog", async () => {
    const ws = boardWS();
    try {
      stubRect(colBtn("build"), 100, 100);
      await open("build");
      expect(info().hidden).toBe(false);
      await chooseBoard(PROJECT, "review");
      ws.push({ type: "board", seq: 9104, data: { board: BOARD } });
      await settle();
      expect(info().hidden).toBe(true);
      expect(info().innerHTML).toBe("");
    } finally {
      await chooseBoard(PROJECT, "build");
      ws.push({ type: "board", seq: 9105, data: { board: BOARD } });
      await settle();
    }
  });
});

describe("agent seat hover detail wiring", () => {
  const boardWS = () => live.find((s) => s.path === "/ws/board")!;
  const agentsWS = () => live.find((s) => s.path === "/ws/agents")!;
  const seat = () => document.querySelector(`.seat.held[data-id="${ACTIVE}"]`) as HTMLButtonElement | null;
  const detail = () => $("seat-detail");
  const HOVER_CARD = {
    ...ACTIVE_CARD,
    created_at: "2026-12-21T19:47:00Z",
    project: { name: PROJECT },
    last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
  };
  const LIVE_BOARD = {
    ...BOARD,
    columns: [
      {
        ...BOARD.columns[0],
        ready: [{ ...ACTIVE_REF, last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" } }],
      },
      BOARD.columns[1],
    ],
  };
  const running = [{ slot: 0, cardId: ACTIVE, piStatus: "running" }];
  let seq = 9200;
  const stubRect = (el: HTMLElement, left: number, top: number) => {
    const rect = { left, right: left + 30, top, bottom: top + 30, width: 30, height: 30, x: left, y: top, toJSON: () => ({}) };
    el.getBoundingClientRect = () => rect as DOMRect;
  };
  const reportBody = () => ({
    from: "2026-12-21T19:47:00Z",
    to: "2026-12-26T08:00:00Z",
    columns: ["build", "review", "closed"],
    markers: [],
    markers_error: "",
    cards: [
      {
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events: [],
      },
    ],
  });
  const setup = async () => {
    activeCard = HOVER_CARD;
    reportFailure = null;
    reportPayload = () => reportBody();
    boardWS().push({ type: "board", seq: seq++, data: { board: LIVE_BOARD } });
    agentsWS().push({ type: "agents", data: { slots: 1, held: 1, running } });
    await settle();
    requests.length = 0;
    reportRequests.length = 0;
  };
  const cleanup = async () => {
    if (!detail().hidden) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      await settle();
    }
    const tabClose = document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"] .tab-close`) as HTMLElement | null;
    if (tabClose) {
      tabClose.click();
      await settle();
    }
    const active = document.activeElement as HTMLElement | null;
    if (active && typeof active.blur === "function") active.blur();
    activeCard = ACTIVE_CARD;
    reportPayload = null;
    reportFailure = null;
    cardFailure = null;
    agentsWS().push({ type: "agents", data: { slots: 1, held: 0, running: [] } });
    boardWS().push({ type: "board", seq: seq++, data: { board: BOARD } });
    await settle();
  };
  const cardCalls = () => requests.filter((r) => r === `/api/cards/${ACTIVE}`).length;
  const key = (k: string) => document.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  const hover = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
  const leave = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }));
  const storageSnapshot = () => Object.keys(localStorage).sort().map((k) => [k, localStorage.getItem(k)]);

  test("hovering a held seat fetches only its card and report once and renders the detail card", async () => {
    await setup();
    try {
      const el = seat()!;
      expect(el).not.toBeNull();
      expect(el.hasAttribute("title")).toBe(false);
      expect(el.getAttribute("aria-label")).not.toContain(ACTIVE);
      expect(el.querySelector(".elapsed")?.getAttribute("data-started-at")).toBe("2026-12-21T19:50:00Z");
      stubRect(el, 100, 100);
      expect(detail().hidden).toBe(true);

      hover(el);
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card details");
      expect(el.getAttribute("aria-describedby")).toBe("seat-detail");
      await settle();

      const html = detail().innerHTML;
      expect(html).toContain("Build the Closed tab");
      expect(html).toContain("386573dd");
      expect(html).toContain(`${PROJECT} / build`);
      expect(html).toContain("build / ready");
      expect(html).toContain("seat-detail-stage");
      expect(html).not.toContain(ACTIVE);
      expect(detail().style.left).toBe("100px");
      expect(detail().style.top).toBe("136px");
      expect(detail().style.width).toBe("320px");

      expect(cardCalls()).toBe(1);
      expect(reportRequests).toHaveLength(1);
      const cardAt = requests.indexOf(`/api/cards/${ACTIVE}`);
      const reportAt = requests.findIndex((r) => r.startsWith("/api/report?"));
      expect(cardAt).toBeGreaterThanOrEqual(0);
      expect(reportAt).toBeGreaterThan(cardAt);
      const q = new URLSearchParams(reportRequests[0].split("?")[1]);
      expect(q.get("project")).toBe(PROJECT);
      expect(q.get("board")).toBe("build");
      expect(q.get("from")).toBe("2026-12-21T19:47:00.000Z");
      expect(q.get("to")).toBeTruthy();

      leave(el);
      await settle();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(el.hasAttribute("aria-describedby")).toBe(false);
    } finally {
      await cleanup();
    }
  });

  test("hover detail issues only GET /cards/{id} and GET /report requests", async () => {
    await setup();
    try {
      const beforeNav = { selected: selected(), shown: shown(), storage: storageSnapshot() };
      hover(seat()!);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(requests).toHaveLength(2);
      expect(requests[0]).toBe(`/api/cards/${ACTIVE}`);
      expect(requests[1].startsWith("/api/report?")).toBe(true);
      expect(requests.some((r) => r.startsWith("/api/runs") || r.startsWith("/api/logs"))).toBe(false);
      expect(selected()).toEqual(beforeNav.selected);
      expect(shown()).toEqual(beforeNav.shown);
      expect(storageSnapshot()).toEqual(beforeNav.storage);
    } finally {
      await cleanup();
    }
  });

  test("keyboard focus shows the same seat detail without navigating or opening a tab", async () => {
    await setup();
    try {
      const beforeNav = { selected: selected(), shown: shown(), storage: storageSnapshot() };
      seat()!.focus();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain(`${PROJECT} / build`);
      expect(requests).toHaveLength(2);
      expect(requests[0]).toBe(`/api/cards/${ACTIVE}`);
      expect(requests[1].startsWith("/api/report?")).toBe(true);
      expect(selected()).toEqual(beforeNav.selected);
      expect(shown()).toEqual(beforeNav.shown);
      expect(storageSnapshot()).toEqual(beforeNav.storage);
    } finally {
      await cleanup();
    }
  });

  test("focusing the same seat reuses the cached detail and an in-flight request is deduped", async () => {
    await setup();
    try {
      const el = seat()!;
      el.focus();
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(cardCalls()).toBe(1);
      expect(reportRequests).toHaveLength(1);

      key("Escape");
      await settle();
      expect(detail().hidden).toBe(true);
      expect(document.activeElement).toBe(seat());

      $("panel-toggle").focus();
      await settle();
      seat()!.focus();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(cardCalls()).toBe(1);
      expect(reportRequests).toHaveLength(1);
    } finally {
      await cleanup();
    }
  });

  test("pointer leave and blur dismiss the detail without moving focus or navigating", async () => {
    await setup();
    try {
      const beforeNav = { selected: selected(), shown: shown() };
      const el = seat()!;
      $("panel-toggle").focus();
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(document.activeElement).toBe($("panel-toggle"));
      leave(el);
      await settle();
      expect(detail().hidden).toBe(true);
      expect(document.activeElement).toBe($("panel-toggle"));
      expect(selected()).toEqual(beforeNav.selected);
      expect(shown()).toEqual(beforeNav.shown);

      el.focus();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(document.activeElement).toBe(el);
      $("panel-toggle").focus();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(document.activeElement).toBe($("panel-toggle"));
      expect(selected()).toEqual(beforeNav.selected);
      expect(shown()).toEqual(beforeNav.shown);
    } finally {
      await cleanup();
    }
  });

  test("Escape closes the seat detail and keeps focus on the seat", async () => {
    await setup();
    try {
      const el = seat()!;
      el.focus();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(document.activeElement).toBe(el);
      expect(el.getAttribute("aria-describedby")).toBe("seat-detail");

      key("Escape");
      await settle();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(document.activeElement).toBe(seat());
      expect(seat()!.hasAttribute("aria-describedby")).toBe(false);
    } finally {
      await cleanup();
    }
  });

  test("the one-second tick updates the seat and live stage elapsed without rebuilding seat DOM", async () => {
    await setup();
    try {
      const base = Date.now();
      const started = new Date(base - 61000).toISOString();
      const created = new Date(base - 125000).toISOString();
      activeCard = { ...HOVER_CARD, created_at: created, last_run: { started_at: started, ended_at: "" } };
      const tickBoard = {
        ...LIVE_BOARD,
        columns: [
          { ...LIVE_BOARD.columns[0], ready: [{ ...ACTIVE_REF, last_run: { started_at: started, ended_at: "" } }] },
          LIVE_BOARD.columns[1],
        ],
      };
      boardWS().push({ type: "board", seq: seq++, data: { board: tickBoard } });
      await settle();
      requests.length = 0;
      reportRequests.length = 0;

      const el = seat()!;
      const detailNode = detail();
      stubRect(el, 100, 100);
      hover(el);
      await settle();
      expect(detailNode.hidden).toBe(false);
      const elapsedNode = el.querySelector(".elapsed")!;
      const beforeSeat = elapsedNode.textContent;
      const beforeRun = detailNode.querySelector(".seat-detail-elapsed")!.textContent;
      const beforeStage = [...detailNode.querySelectorAll(".seat-detail-duration")].at(-1)!.textContent;
      const beforeRequests = requests.length;
      const beforeReports = reportRequests.length;

      await new Promise((r) => setTimeout(r, 2200));
      expect(seat()).toBe(el);
      expect(el.querySelector(".elapsed")).toBe(elapsedNode);
      expect(detail()).toBe(detailNode);
      expect(detailNode.hidden).toBe(false);
      expect(elapsedNode.textContent).not.toBe(beforeSeat);
      expect(detailNode.querySelector(".seat-detail-elapsed")!.textContent).not.toBe(beforeRun);
      expect([...detailNode.querySelectorAll(".seat-detail-duration")].at(-1)!.textContent).not.toBe(beforeStage);
      expect(requests.length).toBe(beforeRequests);
      expect(reportRequests.length).toBe(beforeReports);
    } finally {
      await cleanup();
    }
  });

  test("a board snapshot invalidates cached hover detail and refreshes an open seat card", async () => {
    await setup();
    try {
      const el = seat()!;
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(cardCalls()).toBe(1);
      expect(reportRequests).toHaveLength(1);

      const renamedBoard = {
        ...LIVE_BOARD,
        columns: [
          {
            ...LIVE_BOARD.columns[0],
            ready: [{ ...LIVE_BOARD.columns[0].ready[0], title: "Renamed on board" }],
          },
          LIVE_BOARD.columns[1],
        ],
      };
      boardWS().push({ type: "board", seq: seq++, data: { board: renamedBoard } });
      await settle();
      expect(detail().hidden).toBe(false);
      expect(seat()!.querySelector(".seat-title")?.textContent).toBe("Renamed on board");
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).not.toContain("Renamed on board");
      expect(cardCalls()).toBe(2);
      expect(reportRequests).toHaveLength(2);
    } finally {
      await cleanup();
    }
  });

  test("a seat repaint keeps keyboard focus and the open detail anchored", async () => {
    await setup();
    try {
      const before = seat()!;
      stubRect(before, 100, 100);
      before.focus();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(document.activeElement).toBe(before);

      agentsWS().push({ type: "agents", data: { slots: 1, held: 1, running } });
      await settle();
      const after = seat()!;
      expect(after).not.toBe(before);
      expect(document.activeElement).toBe(after);
      expect(after.dataset.slot).toBe("0");
      expect(detail().hidden).toBe(false);
      expect(after.getAttribute("aria-describedby")).toBe("seat-detail");
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(cardCalls()).toBe(2);
      expect(reportRequests).toHaveLength(2);
    } finally {
      await cleanup();
    }
  });

  test("a card fetch failure shows a quiet unavailable detail and a seat click still opens the card", async () => {
    await setup();
    try {
      cardFailure = "card offline";
      const el = seat()!;
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain("Details unavailable");
      expect(detail().innerHTML).not.toContain("Loading card details");
      expect(reportRequests).toHaveLength(0);
      expect(requests.some((r) => r.startsWith("/api/runs") || r.startsWith("/api/logs"))).toBe(false);

      el.click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(selected()).toEqual([ACTIVE]);
      expect(shown()).toEqual(["card-tab"]);
    } finally {
      await cleanup();
    }
  });

  test("a report fetch failure keeps card details and shows a history-unavailable note", async () => {
    await setup();
    try {
      reportFailure = "report offline";
      const el = seat()!;
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain(`${PROJECT} / build`);
      expect(detail().innerHTML).toContain("build / ready");
      expect(detail().innerHTML).toContain("History unavailable or incomplete.");
      expect(cardCalls()).toBe(1);
      expect(reportRequests).toHaveLength(1);

      leave(el);
      await settle();
      reportFailure = null;
      reportPayload = () => ({ ...reportBody(), cards: [] });
      agentsWS().push({ type: "agents", data: { slots: 1, held: 1, running } });
      await settle();
      hover(seat()!);
      await settle();
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain("History unavailable or incomplete.");
      expect(reportRequests).toHaveLength(2);
    } finally {
      await cleanup();
    }
  });

  test("clicking a seat still opens its card while the hover detail is visible", async () => {
    await setup();
    try {
      const el = seat()!;
      hover(el);
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");

      el.click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(selected()).toEqual([ACTIVE]);
      expect(shown()).toEqual(["card-tab"]);
      expect(cardCalls()).toBe(2);
    } finally {
      await cleanup();
    }
  });
});

describe("agent seat duration wiring", () => {
  const boardWS = () => live.filter((s) => s.path === "/ws/board" && !s.closed).at(-1)!;
  const agentsWS = () => live.find((s) => s.path === "/ws/agents")!;
  const seatFor = (id: string) => document.querySelector(`.seat.held[data-id="${id}"]`) as HTMLElement | null;
  const cardCalls = (id: string) => requests.filter((r) => r === `/api/cards/${id}`).length;
  const openRun = { started_at: "2026-12-21T19:47:46Z", ended_at: "" };
  const endedRun = { started_at: "2026-12-21T19:47:46Z", ended_at: "2026-12-21T19:49:00Z" };
  const BOARD_WITH_RUN = {
    ...BOARD,
    columns: [
      {
        ...BOARD.columns[0],
        ready: [{ ...ACTIVE_REF, title: ACTIVE_CARD.title, last_run: openRun }],
      },
      BOARD.columns[1],
    ],
  };
  const EMPTY_BOARD = {
    ...BOARD,
    columns: BOARD.columns.map((c) => ({ ...c, ready: [], doing: [], done: [], published: [] })),
    closed: [],
  };
  const activeWithRun = () => ({
    ...ACTIVE_CARD,
    created_at: "2026-12-21T19:47:00Z",
    project: { name: PROJECT },
    last_run: openRun,
  });
  const offCard = (over: Record<string, unknown> = {}) => ({
    ...baseCrossCard(),
    title: "Off-board seat card",
    position: { column: "review", sub_column: "working" },
    project: { name: PROJECT },
    board: "review",
    created_at: "2026-12-21T19:47:00Z",
    last_run: openRun,
    ...over,
  });
  const runningCross = (over: Record<string, unknown> = {}) => ({ slot: 0, cardId: CROSS, piStatus: "running", ...over });
  const runningActive = [{ slot: 0, cardId: ACTIVE, piStatus: "running" }];
  let seq = 10400;
  const pushBoard = async (board: unknown) => {
    boardWS().push({ type: "board", seq: seq++, data: { board } });
    await settle();
  };
  const pushAgents = async (running: unknown[], slots = running.length) => {
    agentsWS().push({ type: "agents", data: { slots, held: running.length, running } });
    await settle();
  };
  const setup = async () => {
    crossCardFailure = null;
    crossCardGate = null;
    crossCard = offCard();
    activeCard = activeWithRun();
    reportFailure = null;
    reportPayload = null;
    await pushBoard(EMPTY_BOARD);
    await pushAgents([]);
    requests.length = 0;
    reportRequests.length = 0;
  };
  const cleanup = async () => {
    crossCardFailure = null;
    crossCardGate = null;
    crossCard = baseCrossCard();
    activeCard = ACTIVE_CARD;
    reportFailure = null;
    reportPayload = null;
    const active = document.activeElement as HTMLElement | null;
    if (active && typeof active.blur === "function") active.blur();
    await pushAgents([]);
    await pushBoard(BOARD);
    if (boardLabel() !== `${PROJECT} · build`) await chooseBoard(PROJECT, "build");
    for (const id of [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id || "")) {
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
    requests.length = 0;
    reportRequests.length = 0;
  };

  test("an on-board held seat uses the snapshot without a card fetch", async () => {
    await setup();
    try {
      await pushBoard(BOARD_WITH_RUN);
      requests.length = 0;
      await pushAgents(runningActive);
      expect(cardCalls(ACTIVE)).toBe(0);
      const el = seatFor(ACTIVE)!;
      expect(el).not.toBeNull();
      const elapsed = el.querySelector(".elapsed")!;
      expect(elapsed.getAttribute("data-started-at")).toBe(openRun.started_at);
      expect(elapsed.textContent).toMatch(/^\d+[smh]|^\d+m /);
      expect(el.getAttribute("aria-label")).toContain(elapsed.textContent);
    } finally {
      await cleanup();
    }
  });

  test("an off-board held seat fetches its card once and paints the live duration with data-started-at", async () => {
    await setup();
    try {
      await pushBoard(EMPTY_BOARD);
      requests.length = 0;
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(reportRequests).toHaveLength(0);
      const el = seatFor(CROSS)!;
      expect(el).not.toBeNull();
      expect(el.querySelector(".seat-title")?.textContent).toBe("Off-board seat card");
      expect(el.querySelector(".seat-where")?.textContent).toBe("review / working");
      const elapsed = el.querySelector(".elapsed")!;
      expect(elapsed.getAttribute("data-started-at")).toBe(openRun.started_at);
      expect(elapsed.textContent).toMatch(/^\d+[smh]|^\d+m /);
      expect(el.getAttribute("aria-label")).toContain("Off-board seat card");
      expect(el.getAttribute("aria-label")).toContain(elapsed.textContent);
    } finally {
      await cleanup();
    }
  });

  test("an off-board held seat with an ended last run paints a static duration without a live stamp", async () => {
    await setup();
    try {
      crossCard = offCard({ last_run: endedRun });
      await pushBoard(EMPTY_BOARD);
      requests.length = 0;
      await pushAgents([runningCross({ piStatus: "idle" })]);
      expect(cardCalls(CROSS)).toBe(1);
      const el = seatFor(CROSS)!;
      const elapsed = el.querySelector(".elapsed")!;
      expect(elapsed.textContent).toBe("1m 14s");
      expect(elapsed.hasAttribute("data-started-at")).toBe(false);
      expect(el.getAttribute("aria-label")).toContain("1m 14s");
    } finally {
      await cleanup();
    }
  });

  test("an unchanged agents snapshot and board repaint reuse the ready off-board summary", async () => {
    await setup();
    try {
      await pushBoard(EMPTY_BOARD);
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      requests.length = 0;
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      await pushBoard(EMPTY_BOARD);
      expect(cardCalls(CROSS)).toBe(0);
      const el = seatFor(CROSS)!;
      expect(el.querySelector(".seat-title")?.textContent).toBe("Off-board seat card");
      expect(el.querySelector(".elapsed")).not.toBeNull();
    } finally {
      await cleanup();
    }
  });

  test("a changed pi status or run log refreshes the off-board summary and a released slot is pruned", async () => {
    await setup();
    try {
      await pushBoard(EMPTY_BOARD);
      await pushAgents([runningCross({ piStatus: "running", logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      requests.length = 0;
      crossCard = offCard({ title: "Refreshed card", last_run: endedRun });
      await pushAgents([runningCross({ piStatus: "idle", logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Refreshed card");
      requests.length = 0;
      crossCard = offCard({ title: "Log refreshed card", last_run: endedRun });
      await pushAgents([runningCross({ piStatus: "idle", logUrl: "log-b" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Log refreshed card");
      requests.length = 0;
      await pushAgents([]);
      expect(seatFor(CROSS)).toBeNull();
      await pushAgents([runningCross({ piStatus: "idle", logUrl: "log-b" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Log refreshed card");
    } finally {
      await cleanup();
    }
  });

  test("a stale off-board response is ignored after the card leaves the slot", async () => {
    await setup();
    try {
      await pushBoard(EMPTY_BOARD);
      requests.length = 0;
      let resolveGate = () => {};
      crossCardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      await pushAgents([]);
      crossCardGate = null;
      requests.length = 0;
      resolveGate();
      await settle();
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Off-board seat card");
    } finally {
      crossCardGate = null;
      await cleanup();
    }
  });

  test("a failed off-board fetch keeps the short-id fallback without a pool notice and retries on the next agents snapshot", async () => {
    await setup();
    try {
      crossCardFailure = "offline";
      await pushBoard(EMPTY_BOARD);
      requests.length = 0;
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect($("pool-notice").hidden).toBe(true);
      const fallback = seatFor(CROSS)!;
      expect(fallback.querySelector(".seat-title")?.textContent).toBe(CROSS.slice(0, 8));
      expect(fallback.querySelector(".elapsed")).toBeNull();

      await pushBoard(EMPTY_BOARD);
      expect(cardCalls(CROSS)).toBe(1);

      crossCardFailure = null;
      requests.length = 0;
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Off-board seat card");
      expect(seatFor(CROSS)!.querySelector(".elapsed")).not.toBeNull();

      crossCardFailure = "still offline";
      crossCard = offCard({ title: "Never shown", last_run: endedRun });
      requests.length = 0;
      await pushAgents([runningCross({ piStatus: "idle", logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      expect(seatFor(CROSS)!.querySelector(".seat-title")?.textContent).toBe("Off-board seat card");
      expect($("pool-notice").hidden).toBe(true);
    } finally {
      crossCardFailure = null;
      await cleanup();
    }
  });

  test("a held card on the selected board uses the snapshot and fetches once after a board switch makes it off-board", async () => {
    await setup();
    try {
      await pushBoard(BOARD_WITH_RUN);
      await pushAgents(runningActive);
      expect(cardCalls(ACTIVE)).toBe(0);
      expect(seatFor(ACTIVE)!.querySelector(".elapsed")).not.toBeNull();

      requests.length = 0;
      await pushBoard(EMPTY_BOARD);
      expect(cardCalls(ACTIVE)).toBe(1);
      expect(seatFor(ACTIVE)!.querySelector(".seat-title")?.textContent).toBe(ACTIVE_CARD.title);
      expect(seatFor(ACTIVE)!.querySelector(".elapsed")).not.toBeNull();

      requests.length = 0;
      await pushBoard(BOARD_WITH_RUN);
      expect(cardCalls(ACTIVE)).toBe(0);
      requests.length = 0;
      await pushBoard(EMPTY_BOARD);
      expect(cardCalls(ACTIVE)).toBe(1);
    } finally {
      await cleanup();
    }
  });

  test("off-board seat hover keeps the fetched title and elapsed in loading and error detail", async () => {
    await setup();
    const detail = () => $("seat-detail");
    const hover = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
    const leave = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }));
    try {
      await pushBoard(EMPTY_BOARD);
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      expect(cardCalls(CROSS)).toBe(1);
      requests.length = 0;
      reportRequests.length = 0;
      crossCardFailure = "card offline";
      const el = seatFor(CROSS)!;
      hover(el);
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card details");
      expect(detail().innerHTML).toContain("Off-board seat card");
      await settle();
      expect(detail().innerHTML).toContain("Off-board seat card");
      expect(detail().innerHTML).toContain("Details unavailable");
      expect(detail().innerHTML).toContain(seatFor(CROSS)!.querySelector(".elapsed")!.textContent!);
      expect(cardCalls(CROSS)).toBe(1);
      expect(reportRequests).toHaveLength(0);
      leave(el);
      await settle();

      crossCardFailure = null;
      requests.length = 0;
      reportRequests.length = 0;
      await pushAgents([runningCross({ logUrl: "log-a" })]);
      requests.length = 0;
      reportRequests.length = 0;
      hover(seatFor(CROSS)!);
      await settle();
      expect(cardCalls(CROSS)).toBe(1);
      expect(reportRequests).toHaveLength(1);
      expect(detail().innerHTML).toContain("Off-board seat card");
      expect(detail().innerHTML).toContain("seat-detail-stages");
      leave(seatFor(CROSS)!);
      await settle();
    } finally {
      await cleanup();
    }
  });
});

describe("card tab progress detail wiring", () => {
  const boardWS = () => live.filter((s) => s.path === "/ws/board").at(-1)!;
  const agentsWS = () => live.find((s) => s.path === "/ws/agents")!;
  const detail = () => $("card-progress");
  const btn = () => document.querySelector('#d-actions button[data-act="progress"]') as HTMLButtonElement | null;
  const seat = () => document.querySelector(`.seat.held[data-id="${ACTIVE}"]`) as HTMLButtonElement | null;
  const progress = btn;
  const PROGRESS_CARD = {
    ...ACTIVE_CARD,
    created_at: "2026-12-21T19:47:00Z",
    project: { name: PROJECT },
    last_run: { started_at: "2026-12-21T19:50:00Z", ended_at: "" },
  };
  const running = [{ slot: 0, cardId: ACTIVE, piStatus: "running" }];
  let seq = 9600;
  const stubRect = (el: HTMLElement, left: number, top: number) => {
    const rect = { left, right: left + 30, top, bottom: top + 30, width: 30, height: 30, x: left, y: top, toJSON: () => ({}) };
    el.getBoundingClientRect = () => rect as DOMRect;
  };
  const reportBody = (events = [
    { kind: "transition", at: "2026-12-21T19:48:00Z", to: "review", sub_column: "waiting" },
    { kind: "transition", at: "2026-12-21T19:49:00Z", to: "build", sub_column: "ready" },
  ]) => ({
    from: "2026-12-21T19:47:00Z",
    to: "2026-12-26T08:00:00Z",
    columns: ["build", "review", "closed"],
    markers: [],
    markers_error: "",
    cards: [
      {
        id: ACTIVE,
        opening_column: "build",
        created_at: "2026-12-21T19:47:00Z",
        column: "build",
        sub_column: "ready",
        events,
      },
    ],
  });
  const setup = async ({ withAgents = false, card = PROGRESS_CARD, events }: { withAgents?: boolean; card?: typeof PROGRESS_CARD; events?: unknown[] } = {}) => {
    activeCard = card;
    reportFailure = null;
    reportPayload = () => reportBody(events as never);
    boardWS().push({ type: "board", seq: seq++, data: { board: BOARD } });
    agentsWS().push({ type: "agents", data: { slots: withAgents ? 1 : 0, held: withAgents ? 1 : 0, running: withAgents ? running : [] } });
    await settle();
    (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
    await settle();
    requests.length = 0;
    reportRequests.length = 0;
  };
  const cleanup = async () => {
    if (!detail().hidden) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true, cancelable: true }));
      await settle();
    }
    const tabClose = document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"] .tab-close`) as HTMLElement | null;
    if (tabClose) {
      tabClose.click();
      await settle();
    }
    const active = document.activeElement as HTMLElement | null;
    if (active && typeof active.blur === "function") active.blur();
    activeCard = ACTIVE_CARD;
    reportPayload = null;
    reportFailure = null;
    cardFailure = null;
    agentsWS().push({ type: "agents", data: { slots: 1, held: 0, running: [] } });
    boardWS().push({ type: "board", seq: seq++, data: { board: BOARD } });
    await settle();
    if (boardLabel() !== `${PROJECT} · build`) {
      await chooseBoard(PROJECT, "build");
    }
    const panelOpen = document.querySelector("#panel-toggle")!.getAttribute("aria-expanded");
    if (panelOpen === "false") $("panel-toggle").click();
    await settle();
    requests.length = 0;
    reportRequests.length = 0;
  };
  const cardCalls = () => requests.filter((r) => r === `/api/cards/${ACTIVE}`).length;
  const key = (k: string) => document.dispatchEvent(new KeyboardEvent("keydown", { key: k, bubbles: true, cancelable: true }));
  const hover = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseover", { bubbles: true }));
  const leave = (el: HTMLElement) => el.dispatchEvent(new MouseEvent("mouseout", { bubbles: true, relatedTarget: document.body }));

  test("card progress opens from the card tab info button and renders report stages", async () => {
    await setup();
    try {
      const trigger = btn()!;
      expect(trigger).not.toBeNull();
      expect(trigger.getAttribute("aria-expanded")).toBe("false");
      expect(trigger.getAttribute("aria-haspopup")).toBe("dialog");
      expect(detail().hidden).toBe(true);
      const beforeEdit = localStorage.getItem(`harness:panel:${PROJECT}`);
      const beforeCard = (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).outerHTML;
      const beforeActions = [...document.querySelectorAll("#d-actions button")].map((b) => (b as HTMLElement).dataset.act);
      const beforeSelected = selected();
      const beforeShown = shown();
      stubRect(trigger, 100, 100);

      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved edit text";

      trigger.click();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card progress…");
      expect(trigger.getAttribute("aria-expanded")).toBe("true");
      expect(reportRequests).toHaveLength(1);
      await settle();

      const html = detail().innerHTML;
      expect(html).toContain("Build the Closed tab");
      expect(html).toContain("386573dd");
      expect(html).toContain(`${PROJECT} / build`);
      expect(html).toContain("build / ready");
      expect(html).toContain("seat-detail-stages");
      expect(html).toContain("build / ready");
      expect(html).toContain("review / waiting");
      expect(html).toContain("seat-detail-live");
      expect(html).not.toContain(">Pi<");
      expect(html).not.toContain(ACTIVE);
      expect(detail().style.left).toBe("100px");
      expect(detail().style.top).toBe("136px");
      expect(detail().style.width).toBe("360px");
      expect(reportRequests).toHaveLength(1);
      expect(cardCalls()).toBe(0);
      expect(requests.some((r) => r.startsWith("/api/runs") || r.startsWith("/api/logs"))).toBe(false);
      expect(edit.value).toBe("unsaved edit text");
      expect(document.querySelector('.tabs button[data-tab="edit"]')!.classList.contains("active")).toBe(true);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect((document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).outerHTML).toBe(beforeCard);
      expect([...document.querySelectorAll("#d-actions button")].map((b) => (b as HTMLElement).dataset.act)).toEqual(beforeActions);
      expect(localStorage.getItem(`harness:panel:${PROJECT}`)).toBe(beforeEdit);
    } finally {
      await cleanup();
    }
  });

  test("card progress keeps repeated build visits after a review rework", async () => {
    await setup({
      events: [
        { kind: "transition", at: "2026-12-21T19:48:00Z", to: "review", sub_column: "waiting" },
        { kind: "rework", at: "2026-12-21T19:49:00Z", to: "build", sub_column: "ready" },
      ],
    });
    try {
      btn()!.click();
      await settle();
      const rows = [...detail().querySelectorAll(".seat-detail-stage")];
      expect(rows).toHaveLength(3);
      const cols = rows.map((r) => r.querySelector(".seat-detail-stage-col")!.textContent);
      expect(cols).toEqual(["build", "review / waiting", "build / ready"]);
      const builds = rows.filter((r) => r.querySelector(".seat-detail-stage-col")!.textContent!.startsWith("build"));
      expect(builds).toHaveLength(2);
      expect(builds[1].classList.contains("rework")).toBe(true);
      expect(builds[1].classList.contains("live")).toBe(true);
      expect(builds[1].querySelector(".seat-detail-rework")!.textContent).toBe("rework");
      expect(detail().innerHTML).not.toContain("History unavailable or incomplete.");
    } finally {
      await cleanup();
    }
  });

  test("card progress reuses a fresh cached report with seat hover and refetches after expiry", async () => {
    await setup({ withAgents: true });
    try {
      const trigger = btn()!;
      trigger.click();
      await settle();
      expect(reportRequests).toHaveLength(1);
      expect(cardCalls()).toBe(0);
      trigger.click();
      expect(detail().hidden).toBe(true);

      requests.length = 0;
      reportRequests.length = 0;
      hover(seat()!);
      await settle();
      expect(detail().hidden).toBe(true);
      expect($("seat-detail").hidden).toBe(false);
      expect($("seat-detail").innerHTML).toContain("Build the Closed tab");
      expect(cardCalls()).toBe(0);
      expect(reportRequests).toHaveLength(0);
      leave(seat()!);

      const realNow = Date.now;
      Date.now = () => realNow() + 20_000;
      try {
        btn()!.click();
        await settle();
        expect(detail().hidden).toBe(false);
        expect(reportRequests).toHaveLength(1);
        expect(cardCalls()).toBe(0);
        expect(detail().innerHTML).toContain("Build the Closed tab");
      } finally {
        Date.now = realNow;
      }
    } finally {
      await cleanup();
    }
  });

  test("card progress toggles and dismisses on Escape, outside pointerdown, tab switch and card close", async () => {
    await setup();
    try {
      const trigger = btn()!;
      trigger.click();
      await settle();
      expect(detail().hidden).toBe(false);
      trigger.click();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(trigger.getAttribute("aria-expanded")).toBe("false");

      trigger.click();
      await settle();
      trigger.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
      detail().dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
      expect(detail().hidden).toBe(false);
      document.body.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
      expect(detail().hidden).toBe(true);
      expect(trigger.getAttribute("aria-expanded")).toBe("false");

      trigger.focus();
      trigger.click();
      await settle();
      expect(detail().hidden).toBe(false);
      key("Escape");
      await settle();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(trigger.getAttribute("aria-expanded")).toBe("false");
      expect(document.activeElement).toBe(trigger);

      trigger.click();
      await settle();
      (document.querySelector('#tabstrip .tab-item[data-id="chat"]') as HTMLElement).click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(trigger.getAttribute("aria-expanded")).toBe("false");

      await clickTab(ACTIVE);
      btn()!.click();
      await settle();
      expect(detail().hidden).toBe(false);
      (document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"] .tab-close`) as HTMLElement).click();
      await settle();
      expect(detail().hidden).toBe(true);
      expect(document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"]`)).toBeNull();
    } finally {
      await cleanup();
    }
  });

  test("card progress dismisses on panel close and board switch", async () => {
    await setup();
    try {
      btn()!.click();
      await settle();
      expect(detail().hidden).toBe(false);
      $("panel-toggle").click();
      await settle();
      expect(detail().hidden).toBe(true);

      $("panel-toggle").click();
      await settle();
      await clickTab(ACTIVE);
      btn()!.click();
      await settle();
      expect(detail().hidden).toBe(false);
      await chooseBoard(PROJECT, "review");
      expect(detail().hidden).toBe(true);
    } finally {
      await cleanup();
    }
  });

  test("card progress repositions on resize and re-anchors across a card re-render", async () => {
    await setup();
    try {
      const old = btn()!;
      stubRect(old, 40, 80);
      old.click();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().style.left).toBe("40px");
      expect(detail().style.top).toBe("116px");
      expect(detail().style.width).toBe("360px");

      old.getBoundingClientRect = () => ({ left: 200, right: 230, top: 200, bottom: 230, width: 30, height: 30, x: 200, y: 200, toJSON: () => ({}) }) as DOMRect;
      window.dispatchEvent(new Event("resize"));
      await settle();
      expect(detail().style.left).toBe("200px");
      expect(detail().style.top).toBe("236px");

      (document.querySelector('#d-actions button[data-act="refresh"]') as HTMLElement).click();
      await settle();
      const fresh = btn()!;
      expect(fresh).not.toBe(old);
      expect(old.getAttribute("aria-expanded")).toBe("false");
      expect(fresh.getAttribute("aria-expanded")).toBe("true");
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().style.left).toBe("16px");
    } finally {
      await cleanup();
    }
  });

  test("card progress tick updates run elapsed and live stage without refetching", async () => {
    const base = Date.now();
    const started = new Date(base - 61000).toISOString();
    const created = new Date(base - 125000).toISOString();
    const tickCard = {
      ...PROGRESS_CARD,
      created_at: created,
      last_run: { started_at: started, ended_at: "" },
    };
    await setup({ card: tickCard, events: [] });
    try {
      stubRect(btn()!, 40, 80);
      btn()!.click();
      await settle();
      expect(detail().hidden).toBe(false);
      const body = detail().querySelector(".card-progress-body") as HTMLElement;
      body.scrollTop = 42;
      const beforeRun = detail().querySelector(".seat-detail-elapsed")!.textContent;
      const beforeStage = [...detail().querySelectorAll(".seat-detail-duration")].at(-1)!.textContent;
      const beforeRequests = requests.length;
      const beforeReports = reportRequests.length;
      await new Promise((r) => setTimeout(r, 2200));
      expect(detail().hidden).toBe(false);
      expect(detail().querySelector(".card-progress-body")).not.toBeNull();
      expect(detail().querySelector(".seat-detail-elapsed")!.textContent).not.toBe(beforeRun);
      expect([...detail().querySelectorAll(".seat-detail-duration")].at(-1)!.textContent).not.toBe(beforeStage);
      expect((detail().querySelector(".card-progress-body") as HTMLElement).scrollTop).toBe(42);
      expect(requests.length).toBe(beforeRequests);
      expect(reportRequests.length).toBe(beforeReports);
    } finally {
      await cleanup();
    }
  });

  test("card progress ignores stale fetch results and shows report fetch errors", async () => {
    await setup();
    try {
      const trigger = btn()!;
      trigger.click();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card progress…");
      trigger.click();
      expect(detail().hidden).toBe(true);
      await settle();
      expect(detail().hidden).toBe(true);
      expect(detail().innerHTML).toBe("");
      expect(trigger.getAttribute("aria-expanded")).toBe("false");

      trigger.click();
      await settle();
      expect(detail().hidden).toBe(false);
      (document.querySelector('#tabstrip .tab-item[data-id="chat"]') as HTMLElement).click();
      (document.querySelector('#tabstrip .tab-item[data-id="chat"]') as HTMLElement).click();
      await settle();
      expect(shown()).toEqual(["chat-tab"]);
      expect(detail().hidden).toBe(true);

      await clickTab(ACTIVE);
      agentsWS().push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
      await settle();
      reportFailure = "report offline";
      reportRequests.length = 0;
      btn()!.click();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Loading card progress…");
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("Build the Closed tab");
      expect(detail().innerHTML).toContain("386573dd");
      expect(detail().innerHTML).toContain("Details unavailable");
      expect(detail().innerHTML).not.toContain("Loading card progress…");
      expect(detail().innerHTML).not.toContain("History unavailable or incomplete.");
      expect(reportRequests).toHaveLength(1);

      btn()!.click();
      await settle();
      reportFailure = null;
      btn()!.click();
      await settle();
      expect(detail().hidden).toBe(false);
      expect(detail().innerHTML).toContain("seat-detail-stages");
      expect(detail().innerHTML).not.toContain("Details unavailable");
      expect(reportRequests).toHaveLength(2);
    } finally {
      await cleanup();
    }
  });
});

describe("agent seat selection wiring", () => {
  const agentsWS = () => live.find((s) => s.path === "/ws/agents")!;
  const boardSockets = () => live.filter((s) => s.path === "/ws/board");
  const openBoardSocket = () => boardSockets().filter((s) => !s.closed).at(-1)!;
  const openSocket = (path: string) => live.filter((s) => s.path === path && !s.closed).at(-1)!;
  const seatFor = (id: string) => document.querySelector(`.seat.held[data-id="${id}"]`) as HTMLElement | null;
  const tabIds = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
  const logActive = () => document.querySelector('.tabs button[data-tab="log"]')!.classList.contains("active");
  const setup = async ({ running = [] }: { running?: unknown[] } = {}) => {
    crossCardGate = null;
    crossCardFailure = null;
    crossCard = baseCrossCard();
    activeCard = ACTIVE_CARD;
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
    await chooseBoard(PROJECT, "build");
    agentsWS().push({ type: "agents", data: { slots: running.length, held: running.length, running } });
    await settle();
    $("pool-notice").hidden = true;
    $("pool-notice").textContent = "";
    requests.length = 0;
    reportRequests.length = 0;
  };
  const cleanup = async () => {
    crossCardGate = null;
    crossCardFailure = null;
    crossCard = baseCrossCard();
    activeCard = ACTIVE_CARD;
    $("d-reload").click();
    await settle();
    for (const id of tabIds()) {
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
    await clickTab("chat");
    agentsWS().push({ type: "agents", data: { slots: 0, held: 0, running: [] } });
    await settle();
    await chooseBoard(PROJECT, "build");
    $("pool-notice").hidden = true;
    $("pool-notice").textContent = "";
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
    requests.length = 0;
    reportRequests.length = 0;
  };

  test("clicking a same-board seat opens the card log without switching boards", async () => {
    await setup({ running: [{ slot: 0, cardId: ACTIVE, piStatus: "running" }] });
    try {
      const beforeBoards = boardSockets().length;
      seatFor(ACTIVE)!.click();
      await settle();
      expect(requests.filter((r) => r === `/api/cards/${ACTIVE}`)).toHaveLength(1);
      expect(requests.some((r) => r.startsWith("/api/boards?"))).toBe(false);
      expect(boardSockets().length).toBe(beforeBoards);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toEqual([ACTIVE]);
      expect(shown()).toEqual(["card-tab"]);
      expect(logActive()).toBe(true);
      expect($("tab-log").hidden).toBe(false);
    } finally {
      await cleanup();
    }
  });

  test("clicking a cross-board seat switches to the owning board before opening its log", async () => {
    await setup({ running: [{ slot: 0, cardId: CROSS, piStatus: "running" }] });
    crossCard = { ...baseCrossCard(), board: "review" };
    try {
      const beforeBoards = boardSockets().length;
      seatFor(CROSS)!.click();
      await settle();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/review`);
      expect(boardSockets().length).toBe(beforeBoards + 1);
      expect(boardSockets().at(-1)!.url).toContain("board=review");
      expect(selected()).toEqual([CROSS]);
      expect(shown()).toEqual(["card-tab"]);
      expect(logActive()).toBe(true);
      expect($("tab-log").hidden).toBe(false);
      const boardsCall = requests.findIndex((r) => r.includes("/api/boards?") && r.includes("board=review"));
      expect(boardsCall).toBeGreaterThanOrEqual(0);
      const cardCalls = requests.map((r, i) => (r === `/api/cards/${CROSS}` ? i : -1)).filter((i) => i >= 0);
      expect(cardCalls.length).toBeGreaterThanOrEqual(2);
      expect(cardCalls.at(-1)!).toBeGreaterThan(boardsCall);
      expect($("pool-notice").hidden).toBe(true);
    } finally {
      await cleanup();
    }
  });

  test("a newer seat click wins over a pending owning-board lookup", async () => {
    await setup({
      running: [
        { slot: 0, cardId: CROSS, piStatus: "running" },
        { slot: 1, cardId: ACTIVE, piStatus: "running" },
      ],
    });
    let resolveGate = () => {};
    try {
      crossCardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      seatFor(CROSS)!.click();
      await settle();
      expect(requests).toContain(`/api/cards/${CROSS}`);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      seatFor(ACTIVE)!.click();
      await settle();
      expect(selected()).toEqual([ACTIVE]);
      crossCardGate = null;
      resolveGate();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(selected()).toEqual([ACTIVE]);
      expect(tabIds()).not.toContain(CROSS);
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
    } finally {
      crossCardGate = null;
      resolveGate();
      await cleanup();
    }
  });

  test("a manual board change wins over a pending seat lookup", async () => {
    await setup({ running: [{ slot: 0, cardId: CROSS, piStatus: "running" }] });
    let resolveGate = () => {};
    try {
      crossCard = { ...baseCrossCard(), board: "build" };
      crossCardGate = new Promise<void>((resolve) => { resolveGate = resolve; });
      seatFor(CROSS)!.click();
      await settle();
      expect(requests).toContain(`/api/cards/${CROSS}`);
      await chooseBoard(PROJECT, "review");
      const boardsAfterManual = boardSockets().length;
      const chosen = selected();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/review`);
      crossCardGate = null;
      resolveGate();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/review`);
      expect(boardSockets().length).toBe(boardsAfterManual);
      expect(selected()).toEqual(chosen);
      expect(tabIds()).not.toContain(CROSS);
    } finally {
      crossCardGate = null;
      resolveGate();
      await cleanup();
    }
  });

  test("a failed seat card lookup shows a notice and leaves the board and tabs intact", async () => {
    await setup({ running: [{ slot: 0, cardId: CROSS, piStatus: "running" }] });
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      requests.length = 0;
      const ws = openBoardSocket();
      const beforeSelected = selected();
      const beforeShown = shown();
      const beforeBoards = boardSockets().length;
      crossCardFailure = "card offline";
      seatFor(CROSS)!.click();
      await settle();
      expect($("pool-notice").hidden).toBe(false);
      expect($("pool-notice").textContent).toContain("card offline");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(boardSockets().length).toBe(beforeBoards);
      expect(openBoardSocket()).toBe(ws);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(tabIds()).not.toContain(CROSS);
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
    } finally {
      crossCardFailure = null;
      await cleanup();
    }
  });

  test("a seat card with no owning board shows a notice without switching", async () => {
    await setup({ running: [{ slot: 0, cardId: CROSS, piStatus: "running" }] });
    try {
      crossCard = { ...baseCrossCard(), project: { name: "" } };
      const beforeBoards = boardSockets().length;
      const beforeSelected = selected();
      seatFor(CROSS)!.click();
      await settle();
      expect($("pool-notice").hidden).toBe(false);
      expect($("pool-notice").textContent).toBe("card has no owning board");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(boardSockets().length).toBe(beforeBoards);
      expect(selected()).toEqual(beforeSelected);
      expect(tabIds()).not.toContain(CROSS);

      crossCard = { ...baseCrossCard(), board: "" };
      $("pool-notice").hidden = true;
      $("pool-notice").textContent = "";
      seatFor(CROSS)!.click();
      await settle();
      expect($("pool-notice").hidden).toBe(false);
      expect($("pool-notice").textContent).toBe("card has no owning board");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(boardSockets().length).toBe(beforeBoards);
      expect(selected()).toEqual(beforeSelected);
      expect(tabIds()).not.toContain(CROSS);
    } finally {
      await cleanup();
    }
  });

  test("declining the unsaved-edit guard leaves the board and tabs unchanged", async () => {
    await setup({ running: [{ slot: 0, cardId: CROSS, piStatus: "running" }] });
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved cross-board draft";
      edit.dispatchEvent(new Event("input"));
      requests.length = 0;
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      const beforeSelected = selected();
      const beforeShown = shown();
      const beforeBoards = boardSockets().length;
      seatFor(CROSS)!.click();
      await settle();
      expect(prompts).toBe(1);
      expect(requests.some((r) => r.includes("board=review"))).toBe(false);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(boardSockets().length).toBe(beforeBoards);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(($("d-edit") as HTMLTextAreaElement).value).toBe("unsaved cross-board draft");
      expect(tabIds()).not.toContain(CROSS);
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      await cleanup();
    }
  });
});

describe("board reload palette action", () => {
  const tabIds = () => [...document.querySelectorAll("#tabstrip .tab-item")].map((t) => (t as HTMLElement).dataset.id);
  const boardSockets = () => live.filter((s) => s.path === "/ws/board");
  const openBoardSocket = () => boardSockets().filter((s) => !s.closed).at(-1)!;
  const openSocket = (path: string) => live.filter((s) => s.path === path && !s.closed).at(-1)!;
  const reloadRow = (query = "reload") => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = query;
    input.dispatchEvent(new Event("input"));
    return document.querySelector(`#palette-list .palette-item[data-id="reload-board"]`) as HTMLElement | null;
  };
  const triggerReload = async (query = "reload") => {
    const row = reloadRow(query);
    expect(row).not.toBeNull();
    row!.click();
    await settle();
  };
  const setup = async () => {
    reloadedBoards = null;
    refreshFailure = null;
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    localStorage.removeItem(`harness:view:${PROJECT}`);
    await chooseBoard(PROJECT, "build");
    $("notice").hidden = true;
    $("notice").textContent = "";
    requests.length = 0;
    refreshRequests.length = 0;
    reportRequests.length = 0;
  };
  const restoreBoards = async () => {
    refreshFailure = null;
    reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
    await triggerReload();
    await chooseBoard(PROJECT, "build");
    reloadedBoards = null;
    refreshFailure = null;
    requests.length = 0;
    refreshRequests.length = 0;
    reportRequests.length = 0;
  };
  const cleanup = async () => {
    const edit = $("d-edit") as HTMLTextAreaElement | null;
    if (edit && document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"]`)) {
      edit.value = activeCard.file;
      edit.dispatchEvent(new Event("input"));
      await settle();
    }
    for (const id of tabIds()) {
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
    await clickTab("chat");
    await restoreBoards();
    localStorage.setItem(`harness:panel:${PROJECT}`, JSON.stringify({ open: true, width: null, tabIds: ["chat"], active: null }));
    localStorage.setItem(`harness:zoom:${PROJECT}`, JSON.stringify({ zoom: 1.25 }));
    $("notice").hidden = true;
    $("notice").textContent = "";
  };

  test("the palette reloads board definitions and preserves the active card tab", async () => {
    await setup();
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "reload draft";
      edit.dispatchEvent(new Event("input"));
      $("panel-resize").dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 900 }));
      await settle();
      const width = $("panel").style.width;
      const beforeStrip = tabIds();
      const beforeSelected = selected();
      const beforeShown = shown();
      const beforeZoom = $("board").style.getPropertyValue("--board-zoom");
      const chatWS = openSocket("/ws/session");
      const agentsWS = openSocket("/ws/agents");
      const sessionCount = live.filter((s) => s.path === "/ws/session").length;
      const agentsCount = live.filter((s) => s.path === "/ws/agents").length;
      const oldBoardWS = openBoardSocket();
      (document.querySelector('#board [data-act="col-info"][data-col="build"]') as HTMLElement).click();
      expect($("col-info").hidden).toBe(false);

      reloadedBoards = { project: PROJECT, ids: ["build", "review", "ideas"] };
      const row = reloadRow("definitions");
      expect(row).not.toBeNull();
      row!.click();
      await settle();
      expect($("palette").hidden).toBe(true);
      expect(refreshRequests).toEqual([`POST /api/projects/refresh?project=${encodeURIComponent(PROJECT)}`]);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}`);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=build`);
      expect(boardOptionTexts()).toHaveLength(3);
      expect(boardOptionTexts()[2]).toBe(`${PROJECT} · ideas`);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect($("col-info").hidden).toBe(true);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(edit.value).toBe("reload draft");
      expect(document.querySelector('.tabs button[data-tab="edit"]')!.classList.contains("active")).toBe(true);
      expect($("panel").style.width).toBe(width);
      expect($("panel").hidden).toBe(false);
      expect(tabIds()).toEqual(beforeStrip);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe(beforeZoom);
      expect(chatWS.closed).toBe(false);
      expect(agentsWS.closed).toBe(false);
      expect(live.filter((s) => s.path === "/ws/session")).toHaveLength(sessionCount);
      expect(live.filter((s) => s.path === "/ws/agents")).toHaveLength(agentsCount);
      expect(oldBoardWS.closed).toBe(true);
      expect(openBoardSocket()).not.toBe(oldBoardWS);
      expect($("notice").hidden).toBe(true);

      const progressBtn = document.querySelector('#d-actions button[data-act="progress"]') as HTMLElement;
      progressBtn.click();
      await settle();
      expect($("card-progress").hidden).toBe(false);
      await triggerReload("board");
      expect($("card-progress").hidden).toBe(true);
      expect(selected()).toEqual(beforeSelected);
      expect(edit.value).toBe("reload draft");

      await clickPaletteAction("report", "open-report");
      expect($("report-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      await triggerReload("reload");
      expect($("report-view").hidden).toBe(false);
      expect($("board").hidden).toBe(true);
      expect(selected()).toEqual(beforeSelected);
      expect(edit.value).toBe("reload draft");
    } finally {
      await cleanup();
    }
  });

  test("reload only fetches and updates the current project's boards", async () => {
    await setup();
    try {
      reloadedBoards = { project: PROJECT, ids: ["build", "review", "ideas"] };
      await triggerReload("reload");
      expect(refreshRequests).toEqual([`POST /api/projects/refresh?project=${encodeURIComponent(PROJECT)}`]);
      expect(requests.filter((r) => r.startsWith("/api/boards?"))).toEqual([
        `/api/boards?project=${encodeURIComponent(PROJECT)}`,
        `/api/boards?project=${encodeURIComponent(PROJECT)}&board=build`,
      ]);
      expect(requests.some((r) => r.startsWith("/api/projects?") || r === "/api/projects")).toBe(false);
      expect(boardOptionTexts()).toHaveLength(3);
      expect(boardOptionTexts()[2]).toBe(`${PROJECT} · ideas`);
    } finally {
      await cleanup();
    }
  });

  test("reload falls back when the current board is removed from harness.yaml", async () => {
    await setup();
    try {
      reloadedBoards = { project: PROJECT, ids: ["review", "ideas"] };
      localStorage.setItem("board", `${PROJECT}/ideas`);
      await triggerReload("reload");
      expect(boardOptionTexts()).toEqual([`${PROJECT} · review`, `${PROJECT} · ideas`]);
      expect(boardLabel()).toBe(`${PROJECT} · ideas`);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/ideas`);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=ideas`);
      expect(openBoardSocket().url).toContain("board=ideas");
      expect($("board-canvas").querySelectorAll(".column").length).toBeGreaterThan(0);
    } finally {
      await cleanup();
    }
  });

  test("reload fallback respects the unsaved edit guard", async () => {
    await setup();
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved reload draft";
      edit.dispatchEvent(new Event("input"));
      const selBefore = $("board-select").innerHTML;
      const boardWS = openBoardSocket();
      const beforeShown = shown();
      const beforeSelected = selected();
      reloadedBoards = { project: PROJECT, ids: ["review"] };
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      await triggerReload("reload");
      expect(prompts).toBe(1);
      expect(refreshRequests).toHaveLength(1);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}`);
      expect(requests.some((r) => r.includes("&board="))).toBe(false);
      expect($("board-select").innerHTML).toBe(selBefore);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(openBoardSocket()).toBe(boardWS);
      expect(boardWS.closed).toBe(false);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(edit.value).toBe("unsaved reload draft");
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      await cleanup();
    }
  });

  test("reload shows the empty state when the current project has no boards", async () => {
    await setup();
    try {
      const oldWS = openBoardSocket();
      const chatWS = openSocket("/ws/session");
      const agentsWS = openSocket("/ws/agents");
      const sessionCount = live.filter((s) => s.path === "/ws/session").length;
      const agentsCount = live.filter((s) => s.path === "/ws/agents").length;
      reloadedBoards = { project: PROJECT, ids: [] };
      await triggerReload("reload");
      expect(boardLabel()).toBe(`No boards served for ${PROJECT}.`);
      const emptyRow = document.querySelector("#board-popover .board-row-empty button") as HTMLButtonElement | null;
      expect(emptyRow).not.toBeNull();
      expect(emptyRow!.disabled).toBe(true);
      expect(emptyRow!.textContent).toBe(`No boards served for ${PROJECT}.`);
      expect($("board-canvas").querySelector(".empty")!.textContent).toBe(`No boards served for ${PROJECT}.`);
      expect(oldWS.closed).toBe(true);
      expect(boardSockets().filter((s) => !s.closed)).toHaveLength(0);
      expect(requests.some((r) => r.includes("&board="))).toBe(false);
      expect(chatWS.closed).toBe(false);
      expect(agentsWS.closed).toBe(false);
      expect(live.filter((s) => s.path === "/ws/session")).toHaveLength(sessionCount);
      expect(live.filter((s) => s.path === "/ws/agents")).toHaveLength(agentsCount);
      expect($("notice").hidden).toBe(true);
    } finally {
      await cleanup();
    }
  });

  test("reload failure keeps the board and shows the error", async () => {
    await setup();
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved failure draft";
      edit.dispatchEvent(new Event("input"));
      const selBefore = $("board-select").innerHTML;
      const boardWS = openBoardSocket();
      const beforeShown = shown();
      const beforeSelected = selected();
      refreshFailure = "fatal: repository not found";
      await triggerReload("reload");
      expect(refreshRequests).toEqual([`POST /api/projects/refresh?project=${encodeURIComponent(PROJECT)}`]);
      expect(requests.filter((r) => r.startsWith("/api/boards?")).length).toBe(0);
      expect($("notice").hidden).toBe(false);
      expect($("notice").textContent).toBe("git_failed: fatal: repository not found");
      expect($("palette").hidden).toBe(true);
      expect($("board-select").innerHTML).toBe(selBefore);
      expect(openBoardSocket()).toBe(boardWS);
      expect(boardWS.closed).toBe(false);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(edit.value).toBe("unsaved failure draft");
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
    } finally {
      refreshFailure = null;
      await cleanup();
    }
  });
});

describe("add project from the command palette", () => {
  const sel = () => boardTrigger();
  const optionTexts = () => boardOptionTexts();
  const errorText = () => $("add-project-error").textContent;
  const openDialog = () => $("dlg-add-project") as HTMLDialogElement;
  const input = () => $("add-project-url") as HTMLInputElement;
  const cancel = () => $("add-project-cancel") as HTMLButtonElement;
  const cont = () => $("add-project-continue") as HTMLButtonElement;
  const submitAdd = async () => {
    $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
    await settle();
  };
  const setupDlg = () => $("dlg-setup") as HTMLDialogElement;
  const setupErrorEl = () => $("setup-error") as HTMLElement;
  const resetSetup = () => {
    setupStartReply = null;
    setupSessionReply = null;
    setupApplyReply = null;
    setupFinishReply = null;
    setupSessionPlan = [];
    setupStartFailure = null;
    setupSessionFailure = null;
    setupCancelFailure = null;
    setupApplyFailure = null;
    setupFinishFailure = null;
    setupStartGate = null;
    setupSessionGate = null;
    setupApplyGate = null;
    setupFinishGate = null;
    setupRequests.length = 0;
    setupStartBodies.length = 0;
    setupSessionRequests.length = 0;
    setupCancelRequests.length = 0;
    setupApplyRequests.length = 0;
    setupFinishRequests.length = 0;
  };
  const resetAdd = () => {
    inspectFailure = null;
    addFailure = null;
    inspectGate = null;
    addGate = null;
    inspectPayload = null;
    addPayload = null;
    if (setupDlg().open) setupDlg().close();
    resetSetup();
  };
  const setup = async () => {
    resetAdd();
    if (openDialog().open) openDialog().close();
    if (setupDlg().open) setupDlg().close();
    await settle();
    if (optionTexts().includes(`${PROJECT} · build`) && boardLabel() !== `${PROJECT} · build`) {
      await chooseBoard(PROJECT, "build");
    }
    $("notice").hidden = true;
    $("notice").textContent = "";
    requests.length = 0;
    inspectRequests.length = 0;
    addRequests.length = 0;
    resetSetup();
  };
  const setupProposal = (overrides: Record<string, unknown> = {}) => ({
    board: "build",
    integration: "branch",
    commands: [{ name: "test", command: "go test ./...", evidence: "go.mod" }],
    files: [{ path: ".ai-harness/harness.yaml", content: "boards:\n  - id: build\n" }],
    notes: ["Inferred from go.mod."],
    ...overrides,
  });
  const needsInspect = (url: string, name: string, harness = "missing") => ({
    url,
    name,
    registered: false,
    main: true,
    harness,
    errors: harness === "invalid" ? ["harness.yaml: missing boards"] : [],
  });
  const openSetupFromAdd = async (name: string, harness = "missing") => {
    inspectPayload = (url) => needsInspect(url, name, harness);
    await clickPaletteAction("add", "add-project");
    input().value = name;
    await submitAdd();
  };
  const cleanupEdit = async () => {
    const edit = $("d-edit") as HTMLTextAreaElement | null;
    if (edit && document.querySelector(`#tabstrip .tab-item[data-id="${ACTIVE}"]`)) {
      edit.value = activeCard.file;
      edit.dispatchEvent(new Event("input"));
      await settle();
    }
    for (const t of [...document.querySelectorAll("#tabstrip .tab-item")]) {
      const id = (t as HTMLElement).dataset.id!;
      if (["chat", "closed", "files"].includes(id)) continue;
      await closeTabById(id);
    }
    await clickTab("chat");
  };
  const addable = (url: string, name: string) => ({
    url,
    name,
    registered: false,
    main: true,
    harness: "valid",
    errors: [],
  });
  const boardSockets = () => live.filter((s) => s.path === "/ws/board");
  const openBoardSocket = () => boardSockets().filter((s) => !s.closed).at(-1)!;

  test("palette offers Add project from GitHub after quick open and before zoom", () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const pInput = $("palette-input") as HTMLInputElement;
    pInput.value = "";
    pInput.dispatchEvent(new Event("input"));
    const ids = [...document.querySelectorAll("#palette-list .palette-item")].map((el) => (el as HTMLElement).dataset.id);
    expect(ids.indexOf("add-project")).toBe(ids.indexOf("quick-open") + 1);
    expect(ids.indexOf("zoom-in")).toBe(ids.indexOf("add-project") + 1);
    expect(ids.indexOf("reload-board")).toBe(ids.indexOf("restart-harness") + 1);
    expect(ids.indexOf("quick-open")).toBe(ids.indexOf("reload-board") + 1);
    for (const [query, id] of [
      ["add", "add-project"],
      ["project", "add-project"],
      ["github", "add-project"],
      ["restart", "restart-harness"],
      ["reload", "reload-board"],
    ]) {
      pInput.value = query;
      pInput.dispatchEvent(new Event("input"));
      expect(document.querySelector(`#palette-list .palette-item[data-id="${id}"]`)).not.toBeNull();
    }
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
  });

  test("choosing Add project from GitHub opens the focused dialog and validates locally", async () => {
    await setup();
    try {
      await clickPaletteAction("github", "add-project");
      expect($("palette").hidden).toBe(true);
      expect(openDialog().open).toBe(true);
      expect(document.activeElement).toBe(input());
      expect(input().disabled).toBe(false);
      expect(cancel().disabled).toBe(false);
      expect(cont().disabled).toBe(false);
      expect(cont().textContent).toBe("Continue");
      expect($("add-project-error").hidden).toBe(true);

      await submitAdd();
      expect(errorText()).toBe("Enter a GitHub repository, for example owner/repo.");
      expect($("add-project-error").hidden).toBe(false);
      expect(document.activeElement).toBe(input());
      expect(inspectRequests).toHaveLength(0);
      expect(addRequests).toHaveLength(0);

      input().value = "https://bob:s3cret@github.com/acme/tools";
      await submitAdd();
      expect(errorText()).toBe("Use a GitHub repository like owner/repo or https://github.com/owner/repo.");
      expect(errorText()).not.toContain("s3cret");
      expect($("add-project-error").textContent).not.toContain("bob");
      expect(inspectRequests).toHaveLength(0);
      expect(openDialog().open).toBe(true);

      cancel().click();
      await settle();
      expect(openDialog().open).toBe(false);
      expect($("add-project-error").hidden).toBe(true);
    } finally {
      resetAdd();
    }
  });

  test("adding a new repository checks, registers, merges boards and switches safely", async () => {
    await setup();
    try {
      inspectPayload = (url) => addable(url, "acme/new");
      addPayload = () => ({ name: "acme/new", boards: ["build", "review"] });
      await clickPaletteAction("add", "add-project");
      input().value = "acme/new";
      await submitAdd();
      expect(inspectRequests).toEqual(["https://github.com/acme/new"]);
      expect(addRequests).toEqual(["https://github.com/acme/new"]);
      expect(openDialog().open).toBe(false);
      expect($("notice").hidden).toBe(true);
      const texts = optionTexts();
      expect(texts).toContain(`${PROJECT} · build`);
      expect(texts).toContain(`${PROJECT} · review`);
      expect(texts).toContain("acme/new · build");
      expect(texts).toContain("acme/new · review");
      expect(texts.filter((t) => t === "acme/new · build")).toHaveLength(1);
      expect(texts.filter((t) => t === `${PROJECT} · build`)).toHaveLength(1);
      expect(boardLabel()).toBe("acme/new · build");
      expect(requests.filter((r) => r.startsWith("/api/projects"))).toEqual([
        "/api/projects/inspect",
        "/api/projects",
      ]);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent("acme/new")}&board=build`);
      expect(requests.some((r) => r.startsWith("/api/projects/refresh"))).toBe(false);
      expect(requests.some((r) => r.startsWith("/api/boards?project=acme%2Fnew") && !r.includes("board="))).toBe(false);
      expect(openBoardSocket().url).toContain(`project=${encodeURIComponent("acme/new")}&board=build`);
    } finally {
      resetAdd();
    }
  });

  test("adding an already registered project skips the second registration", async () => {
    await setup();
    try {
      inspectPayload = (url) => ({
        url,
        name: "acme/reg",
        registered: true,
        main: true,
        harness: "valid",
        errors: [],
        project: { name: "acme/reg", boards: ["ops"] },
      });
      await clickPaletteAction("project", "add-project");
      input().value = "https://github.com/acme/reg";
      await submitAdd();
      expect(inspectRequests).toEqual(["https://github.com/acme/reg"]);
      expect(addRequests).toHaveLength(0);
      expect(optionTexts()).toContain("acme/reg · ops");
      expect(optionTexts().filter((t) => t === "acme/reg · ops")).toHaveLength(1);
      expect(boardLabel()).toBe("acme/reg · ops");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent("acme/reg")}&board=ops`);
      expect(openDialog().open).toBe(false);
    } finally {
      resetAdd();
    }
  });

  test("adding the current registered project keeps its current board without a workspace reset", async () => {
    await setup();
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      expect(selected()).toContain(ACTIVE);
      const oldWS = openBoardSocket();
      inspectPayload = (url) => ({
        url,
        name: PROJECT,
        registered: true,
        main: true,
        harness: "valid",
        errors: [],
        project: { name: PROJECT, boards: ["build", "review"] },
      });
      await clickPaletteAction("add", "add-project");
      input().value = PROJECT;
      await submitAdd();
      expect(addRequests).toHaveLength(0);
      expect(oldWS.closed).toBe(true);
      expect(openBoardSocket()).not.toBe(oldWS);
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent(PROJECT)}&board=build`);
      expect(selected()).toContain(ACTIVE);
      expect(openDialog().open).toBe(false);
      expect(requests.some((r) => r.startsWith("/api/projects/refresh"))).toBe(false);
    } finally {
      await cleanupEdit();
      resetAdd();
    }
  });

  test("add project keeps the current board and selector entries when the guard declines", async () => {
    await setup();
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved add-project draft";
      edit.dispatchEvent(new Event("input"));
      $("panel-resize").dispatchEvent(new MouseEvent("pointerdown", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointermove", { bubbles: true, clientX: 900 }));
      window.dispatchEvent(new MouseEvent("pointerup", { bubbles: true, clientX: 900 }));
      await settle();
      const width = $("panel").style.width;
      const beforeSelected = selected();
      const beforeShown = shown();
      const beforeZoom = $("board").style.getPropertyValue("--board-zoom");
      const boardWS = openBoardSocket();
      inspectPayload = (url) => addable(url, "acme/guarded");
      addPayload = () => ({ name: "acme/guarded", boards: ["build"] });
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      await clickPaletteAction("github", "add-project");
      input().value = "acme/guarded";
      await submitAdd();
      expect(prompts).toBe(1);
      expect(inspectRequests).toEqual(["https://github.com/acme/guarded"]);
      expect(addRequests).toEqual(["https://github.com/acme/guarded"]);
      expect(optionTexts()).toContain("acme/guarded · build");
      expect(optionTexts()).toContain(`${PROJECT} · build`);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(openBoardSocket()).toBe(boardWS);
      expect(boardWS.closed).toBe(false);
      expect(selected()).toEqual(beforeSelected);
      expect(shown()).toEqual(beforeShown);
      expect(edit.value).toBe("unsaved add-project draft");
      expect($("panel").style.width).toBe(width);
      expect($("board").style.getPropertyValue("--board-zoom")).toBe(beforeZoom);
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
      expect(openDialog().open).toBe(false);
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      await cleanupEdit();
      resetAdd();
    }
  });

  test("add project blocks a repository with no main before registering", async () => {
    await setup();
    try {
      await clickPaletteAction("add", "add-project");
      input().value = "acme/blocked";
      inspectPayload = (url) => ({ ...addable(url, "acme/blocked"), main: false, harness: "missing", registered: true });
      await submitAdd();
      expect(errorText()).toBe("This repository has no main branch. Push main and try again.");
      expect($("add-project-error").hidden).toBe(false);
      expect(input().disabled).toBe(false);
      expect(cancel().disabled).toBe(false);
      expect(cont().disabled).toBe(false);
      expect(cont().textContent).toBe("Continue");
      expect(document.activeElement).toBe(input());
      expect(addRequests).toHaveLength(0);

      inspectPayload = (url) => ({ ...addable(url, "acme/blocked"), main: false, harness: "missing" });
      await submitAdd();
      expect(errorText()).toBe("This repository has no main branch. Push main and try again.");
      expect(inspectRequests).toHaveLength(2);
      expect(addRequests).toHaveLength(0);
      expect(openDialog().open).toBe(true);
      cancel().click();
      await settle();
      expect(openDialog().open).toBe(false);
    } finally {
      resetAdd();
    }
  });

  test("add project failure stays inline and allows retry", async () => {
    await setup();
    try {
      await clickPaletteAction("add", "add-project");
      input().value = "acme/retry";
      inspectFailure = { status: 502, code: "git_failed", message: "git failed: fatal: repository not found" };
      await submitAdd();
      expect(errorText()).toBe("Could not reach the repository: fatal: repository not found");
      expect(input().value).toBe("acme/retry");
      expect(input().disabled).toBe(false);
      expect(cont().textContent).toBe("Continue");
      expect(addRequests).toHaveLength(0);
      expect(openDialog().open).toBe(true);
      expect(document.activeElement).toBe(input());

      inspectFailure = null;
      inspectPayload = (url) => addable(url, "acme/retry");
      addFailure = { status: 422, code: "invalid_harness_config", message: "bad yaml" };
      await submitAdd();
      expect(errorText()).toBe(
        "This repository's harness.yaml is invalid. Fix .ai-harness/harness.yaml on main and try again.",
      );
      expect(inspectRequests).toHaveLength(2);
      expect(addRequests).toHaveLength(1);
      expect(cont().textContent).toBe("Continue");
      expect(openDialog().open).toBe(true);

      addFailure = null;
      addPayload = () => ({ name: "acme/retry", boards: ["build"] });
      await submitAdd();
      expect(inspectRequests).toHaveLength(3);
      expect(addRequests).toHaveLength(2);
      expect(openDialog().open).toBe(false);
      expect(optionTexts()).toContain("acme/retry · build");
      expect($("notice").hidden).toBe(true);
    } finally {
      resetAdd();
    }
  });

  test("add project ignores stale responses after close and ignores Escape while pending", async () => {
    await setup();
    try {
      let releaseInspect!: () => void;
      inspectGate = new Promise<void>((resolve) => {
        releaseInspect = resolve;
      });
      inspectPayload = (url) => ({ ...addable(url, "acme/escape"), main: false });
      await clickPaletteAction("add", "add-project");
      input().value = "acme/escape";
      $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(inspectRequests).toEqual(["https://github.com/acme/escape"]);
      expect(input().disabled).toBe(true);
      expect(cancel().disabled).toBe(true);
      expect(cont().disabled).toBe(true);
      expect(cont().textContent).toBe("Checking…");
      const cancelEv = new Event("cancel", { cancelable: true });
      openDialog().dispatchEvent(cancelEv);
      expect(cancelEv.defaultPrevented).toBe(true);
      expect(openDialog().open).toBe(true);
      cancel().click();
      await settle();
      expect(openDialog().open).toBe(true);
      $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(inspectRequests).toHaveLength(1);
      releaseInspect();
      inspectGate = null;
      await settle();
      expect(errorText()).toBe("This repository has no main branch. Push main and try again.");
      expect(openDialog().open).toBe(true);
      cancel().click();
      await settle();
      expect(openDialog().open).toBe(false);

      let releaseStaleInspect!: () => void;
      inspectGate = new Promise<void>((resolve) => {
        releaseStaleInspect = resolve;
      });
      inspectPayload = (url) => addable(url, "acme/stale");
      const beforeOptions = optionTexts();
      await clickPaletteAction("add", "add-project");
      input().value = "acme/stale";
      $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(inspectRequests).toHaveLength(2);
      openDialog().close();
      await settle();
      await clickPaletteAction("add", "add-project");
      input().value = "acme/fresh";
      releaseStaleInspect();
      inspectGate = null;
      await settle();
      expect(inspectRequests).toHaveLength(2);
      expect(addRequests).toHaveLength(0);
      expect(openDialog().open).toBe(true);
      expect(input().value).toBe("acme/fresh");
      expect(input().disabled).toBe(false);
      expect(cont().textContent).toBe("Continue");
      expect($("add-project-error").hidden).toBe(true);
      expect(optionTexts()).toEqual(beforeOptions);
      cancel().click();
      await settle();
      expect(openDialog().open).toBe(false);

      let releaseStaleAdd!: () => void;
      inspectPayload = (url) => addable(url, "acme/staleadd");
      addGate = new Promise<void>((resolve) => {
        releaseStaleAdd = resolve;
      });
      addPayload = () => ({ name: "acme/staleadd", boards: ["build"] });
      await clickPaletteAction("add", "add-project");
      input().value = "acme/staleadd";
      $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(inspectRequests).toHaveLength(3);
      expect(addRequests).toHaveLength(1);
      expect(cont().textContent).toBe("Adding…");
      openDialog().close();
      await settle();
      await clickPaletteAction("add", "add-project");
      releaseStaleAdd();
      addGate = null;
      await settle();
      expect(input().value).toBe("");
      expect(input().disabled).toBe(false);
      expect(openDialog().open).toBe(true);
      expect(optionTexts()).not.toContain("acme/staleadd · build");
      expect($("notice").hidden).toBe(true);
      cancel().click();
      await settle();
    } finally {
      resetAdd();
    }
  });

  test("missing harness with main opens the setup wizard", async () => {
    await setup();
    try {
      await openSetupFromAdd("acme/missing");
      expect(openDialog().open).toBe(false);
      expect(setupDlg().open).toBe(true);
      expect($("setup-title").textContent).toBe("Set up ai-harness for acme/missing");
      expect($("setup-body").textContent).toContain(".ai-harness/harness.yaml");
      expect($("setup-body").textContent).toContain("setup branch");
      expect($("setup-body").textContent).toContain("merge");
      expect($("setup-actions").textContent).toContain("Back");
      expect($("setup-actions").textContent).toContain("Start setup");
      expect(addRequests).toHaveLength(0);
      const cancelEv = new Event("cancel", { cancelable: true });
      setupDlg().dispatchEvent(cancelEv);
      expect(cancelEv.defaultPrevented).toBe(true);
      expect(setupDlg().open).toBe(false);
      expect(setupCancelRequests).toHaveLength(0);
      expect((document.activeElement as HTMLElement | null)?.id).toBe("board-select");
    } finally {
      resetAdd();
    }
  });

  test("invalid harness with main opens the setup wizard", async () => {
    await setup();
    try {
      await openSetupFromAdd("acme/invalid", "invalid");
      expect(openDialog().open).toBe(false);
      expect(setupDlg().open).toBe(true);
      expect($("setup-title").textContent).toBe("Set up ai-harness for acme/invalid");
      expect($("setup-body").textContent).toContain("invalid");
      expect($("setup-body").textContent).not.toContain("harness.yaml: missing boards");
      expect(addRequests).toHaveLength(0);
      setupDlg().dispatchEvent(new Event("cancel", { cancelable: true }));
      expect(setupDlg().open).toBe(false);
    } finally {
      resetAdd();
    }
  });

  test("missing main stays in the add-project dialog", async () => {
    await setup();
    try {
      await clickPaletteAction("add", "add-project");
      input().value = "acme/nomain";
      inspectPayload = (url) => ({ ...needsInspect(url, "acme/nomain"), main: false });
      await submitAdd();
      expect(openDialog().open).toBe(true);
      expect(setupDlg().open).toBe(false);
      expect(errorText()).toBe("This repository has no main branch. Push main and try again.");
      expect(document.activeElement).toBe(input());
      cancel().click();
      await settle();
      expect(openDialog().open).toBe(false);
    } finally {
      resetAdd();
    }
  });

  test("setup wizard polls until ready and applies", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-1", state: "running" });
      setupSessionPlan = [
        { id: "setup-1", state: "running" },
        { id: "setup-1", state: "ready", proposal: setupProposal() },
      ];
      setupApplyReply = () => ({
        branch: "harness-setup-setup-1",
        commit: "abc123",
        compare_url: "https://github.com/acme/poll/compare/main...harness-setup-setup-1?expand=1",
      });
      await openSetupFromAdd("acme/poll");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      expect($("setup-board")).not.toBeNull();
      expect(document.activeElement).toBe($("setup-board"));
      ($("setup-board") as HTMLInputElement).value = "build";
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      await new Promise((r) => setTimeout(r, 550));
      await settle();
      expect(setupStartRequestsCount()).toBe(1);
      const started = setupStartBodies[0];
      expect(started.url).toBe("https://github.com/acme/poll");
      expect(started.preferences).toEqual({ board: "build", integration: "branch", commands: {} });
      expect(setupSessionRequests.length).toBeGreaterThanOrEqual(2);
      expect(setupSessionRequests.every((id) => id === "setup-1")).toBe(true);
      expect($("setup-title").textContent).toBe("Review setup for acme/poll");
      expect($("setup-body").textContent).toContain("go test ./...");
      expect($("setup-body").textContent).toContain(".ai-harness/harness.yaml");
      expect(setupErrorEl().hidden).toBe(true);
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      expect(setupApplyRequests).toEqual(["setup-1"]);
      expect($("setup-title").textContent).toBe("Setup branch ready for acme/poll");
      expect($("setup-body").textContent).toContain("harness-setup-setup-1");
      const link = document.querySelector("#setup-body .setup-compare-link") as HTMLAnchorElement;
      expect(link).not.toBeNull();
      expect(link.href).toBe("https://github.com/acme/poll/compare/main...harness-setup-setup-1?expand=1");
      expect(link.target).toBe("_blank");
      expect(link.rel).toBe("noopener noreferrer");
      expect($("notice").hidden).toBe(true);
    } finally {
      resetAdd();
    }
  });
  const setupStartRequestsCount = () => setupRequests.filter((r) => r === "POST /api/projects/setup").length;

  test("setup polling repaints activity without stealing focus or scroll", async () => {
    await setup();
    const realDateNow = Date.now;
    const proto = HTMLElement.prototype as any;
    const priorScrollHeight = Object.getOwnPropertyDescriptor(proto, "scrollHeight");
    const priorClientHeight = Object.getOwnPropertyDescriptor(proto, "clientHeight");
    let now = Date.parse("2026-01-02T03:04:10Z");
    const startedAt = "2026-01-02T03:04:05Z";
    const line = (at: string, text: string) => ({ at, text });
    try {
      Date.now = () => now;
      Object.defineProperty(proto, "scrollHeight", {
        configurable: true,
        get(this: HTMLElement) {
          return this.classList?.contains("setup-activity") ? 200 : 0;
        },
      });
      Object.defineProperty(proto, "clientHeight", {
        configurable: true,
        get(this: HTMLElement) {
          return this.classList?.contains("setup-activity") ? 100 : 0;
        },
      });
      setupStartReply = () => ({
        id: "setup-activity",
        state: "running",
        phase: "preparing",
        started_at: startedAt,
        last_activity_at: "2026-01-02T03:04:08Z",
        activity: [line(startedAt, "Starting setup"), line("2026-01-02T03:04:08Z", "Cloning repository")],
      });
      setupSessionPlan = [
        {
          id: "setup-activity",
          state: "running",
          phase: "proposing",
          started_at: startedAt,
          last_activity_at: "2026-01-02T03:04:08Z",
          activity: [line(startedAt, "Starting setup"), line("2026-01-02T03:04:08Z", "Cloning repository")],
        },
        {
          id: "setup-activity",
          state: "running",
          phase: "validating",
          started_at: startedAt,
          last_activity_at: "2026-01-02T03:04:14Z",
          activity: [
            line(startedAt, "Starting setup"),
            line("2026-01-02T03:04:08Z", "Cloning repository"),
            line("2026-01-02T03:04:14Z", "Validating setup proposal"),
          ],
        },
        {
          id: "setup-activity",
          state: "running",
          phase: "validating",
          started_at: startedAt,
          last_activity_at: "2026-01-02T03:04:19Z",
          activity: [
            line(startedAt, "Starting setup"),
            line("2026-01-02T03:04:08Z", "Cloning repository"),
            line("2026-01-02T03:04:14Z", "Validating setup proposal"),
            line("2026-01-02T03:04:19Z", "Checking manifest"),
          ],
        },
      ];
      await openSetupFromAdd("acme/activity");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      ($("setup-board") as HTMLInputElement).value = "build";
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect($("setup-body").textContent).toContain("Analysing the repository...");
      expect($("setup-body").textContent).toContain("Elapsed 5s");
      expect($("setup-body").textContent).toContain("Last activity 2s ago.");
      expect($("setup-body").textContent).toContain("Cloning repository");

      const oldCancel = $("setup-cancel") as HTMLButtonElement;
      oldCancel.focus();
      const oldWell = $("setup-body").querySelector(".setup-activity") as HTMLElement;
      expect(oldWell).not.toBeNull();
      oldWell.scrollTop = 100;
      now += 5000;
      await new Promise((r) => setTimeout(r, 550));
      await settle();

      const pinnedWell = $("setup-body").querySelector(".setup-activity") as HTMLElement;
      expect(pinnedWell).not.toBe(oldWell);
      expect($("setup-body").textContent).toContain("Validating the setup proposal...");
      expect($("setup-body").textContent).toContain("Elapsed 10s");
      expect($("setup-body").textContent).toContain("Validating setup proposal");
      expect(pinnedWell.scrollTop).toBe(200);
      const newCancel = $("setup-cancel") as HTMLButtonElement;
      expect(newCancel).not.toBe(oldCancel);
      expect(document.activeElement).toBe(newCancel);

      pinnedWell.scrollTop = 25;
      now += 5000;
      await new Promise((r) => setTimeout(r, 550));
      await settle();
      const scrolledWell = $("setup-body").querySelector(".setup-activity") as HTMLElement;
      expect(scrolledWell).not.toBe(pinnedWell);
      expect($("setup-body").textContent).toContain("Checking manifest");
      expect(scrolledWell.scrollTop).toBe(25);
      expect(document.activeElement).toBe($("setup-cancel"));
      ($("setup-cancel") as HTMLButtonElement).click();
      await settle();
    } finally {
      Date.now = realDateNow;
      delete proto.scrollHeight;
      delete proto.clientHeight;
      if (priorScrollHeight) Object.defineProperty(proto, "scrollHeight", priorScrollHeight);
      if (priorClientHeight) Object.defineProperty(proto, "clientHeight", priorClientHeight);
      resetAdd();
    }
  });

  test("setup wizard edit cancels the old session and regenerates", async () => {
    await setup();
    try {
      setupStartReply = (body) => ({
        id: body.preferences.board === "ops" ? "setup-old" : "setup-new",
        state: "ready",
        proposal: setupProposal({
          board: body.preferences.board,
          integration: body.preferences.integration,
          commands: [{ name: "test", command: "npm test", evidence: "package.json" }],
        }),
      });
      setupSessionReply = () => ({ id: "setup-old", state: "ready", proposal: setupProposal({ board: "ops", integration: "main" }) });
      await openSetupFromAdd("acme/edit");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      ($("setup-board") as HTMLInputElement).value = "ops";
      ($("setup-integration") as HTMLSelectElement).value = "main";
      ($("setup-command-test") as HTMLInputElement).value = "npm test";
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect($("setup-title").textContent).toBe("Review setup for acme/edit");
      expect(setupStartBodies.at(-1).preferences).toEqual({
        board: "ops",
        integration: "main",
        commands: { test: "npm test" },
      });
      ($("setup-edit") as HTMLButtonElement).click();
      await settle();
      expect($("setup-title").textContent).toBe("Choose setup preferences for acme/edit");
      expect(($("setup-board") as HTMLInputElement).value).toBe("ops");
      expect(($("setup-integration") as HTMLSelectElement).value).toBe("main");
      expect(($("setup-command-test") as HTMLInputElement).value).toBe("npm test");
      expect(setupCancelRequests).toEqual(["setup-old"]);
      expect(setupStartBodies).toHaveLength(1);
      ($("setup-board") as HTMLInputElement).value = "build";
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(setupCancelRequests).toEqual(["setup-old"]);
      expect(setupStartBodies).toHaveLength(2);
      expect(setupStartBodies[1].preferences).toEqual({ board: "build", integration: "main", commands: { test: "npm test" } });
      expect($("setup-title").textContent).toBe("Review setup for acme/edit");
      setupDlg().dispatchEvent(new Event("cancel", { cancelable: true }));
      await settle();
      expect(setupDlg().open).toBe(false);
    } finally {
      resetAdd();
    }
  });

  test("setup wizard pending apply ignores Escape and double submit", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-apply", state: "ready", proposal: setupProposal() });
      let releaseApply!: () => void;
      setupApplyGate = new Promise<void>((resolve) => {
        releaseApply = resolve;
      });
      await openSetupFromAdd("acme/pending");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect($("setup-title").textContent).toBe("Review setup for acme/pending");
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      expect(($("setup-apply") as HTMLButtonElement).disabled).toBe(true);
      expect(($("setup-cancel") as HTMLButtonElement).disabled).toBe(true);
      expect(($("setup-apply") as HTMLButtonElement).textContent).toBe("Applying...");
      expect(setupApplyRequests).toEqual(["setup-apply"]);
      const cancelEv = new Event("cancel", { cancelable: true });
      setupDlg().dispatchEvent(cancelEv);
      expect(cancelEv.defaultPrevented).toBe(true);
      expect(setupDlg().open).toBe(true);
      ($("setup-apply") as HTMLButtonElement).click();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(setupApplyRequests).toEqual(["setup-apply"]);
      releaseApply();
      setupApplyGate = null;
      await settle();
      expect($("setup-title").textContent).toBe("Setup branch ready for acme/pending");
      expect(setupDlg().open).toBe(true);
    } finally {
      resetAdd();
    }
  });

  test("setup wizard Escape cancels and ignores stale responses", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-escape", state: "running" });
      setupSessionReply = () => ({ id: "setup-escape", state: "ready", proposal: setupProposal() });
      let releasePoll!: () => void;
      setupSessionGate = new Promise<void>((resolve) => {
        releasePoll = resolve;
      });
      await openSetupFromAdd("acme/escape");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect($("setup-title").textContent).toBe("Inspecting acme/escape");
      expect(setupSessionRequests).toEqual(["setup-escape"]);
      setupDlg().dispatchEvent(new Event("cancel", { cancelable: true }));
      expect(setupDlg().open).toBe(false);
      expect(setupCancelRequests).toEqual(["setup-escape"]);
      releasePoll();
      setupSessionGate = null;
      await settle();
      expect(setupDlg().open).toBe(false);
      expect(setupCancelRequests).toEqual(["setup-escape"]);
      expect(setupApplyRequests).toHaveLength(0);
      expect($("setup-title").textContent).toBe("");

      setupStartReply = () => ({ id: "setup-applied", state: "ready", proposal: setupProposal() });
      await openSetupFromAdd("acme/applied");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      expect($("setup-title").textContent).toBe("Setup branch ready for acme/applied");
      setupDlg().dispatchEvent(new Event("cancel", { cancelable: true }));
      await settle();
      expect(setupDlg().open).toBe(false);
      expect(setupCancelRequests).toContain("setup-applied");
    } finally {
      resetAdd();
    }
  });

  test("setup wizard poll error retries the same session", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-retry", state: "running" });
      setupSessionFailure = { status: 502, code: "git_failed", message: "fatal: network down" };
      await openSetupFromAdd("acme/pollerr");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect($("setup-title").textContent).toBe("Inspecting acme/pollerr");
      expect(setupErrorEl().hidden).toBe(false);
      expect(setupErrorEl().textContent).toContain("Git could not reach");
      expect(setupErrorEl().textContent).not.toContain("network down");
      expect(document.activeElement).toBe(setupErrorEl());
      expect(setupSessionRequests).toEqual(["setup-retry"]);
      expect($("setup-retry")).not.toBeNull();
      setupSessionFailure = null;
      setupSessionReply = () => ({ id: "setup-retry", state: "ready", proposal: setupProposal() });
      ($("setup-retry") as HTMLButtonElement).click();
      await settle();
      expect(setupSessionRequests).toEqual(["setup-retry", "setup-retry"]);
      expect($("setup-title").textContent).toBe("Review setup for acme/pollerr");
      expect($("notice").hidden).toBe(true);
    } finally {
      resetAdd();
    }
  });

  test("setup finish not_merged stays applied and retries", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-merge", state: "ready", proposal: setupProposal() });
      setupFinishFailure = { status: 409, code: "not_merged", message: "main does not contain the setup branch" };
      await openSetupFromAdd("acme/merge");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      expect($("setup-title").textContent).toBe("Setup branch ready for acme/merge");
      ($("setup-check") as HTMLButtonElement).click();
      await settle();
      expect(setupFinishRequests).toEqual(["setup-merge"]);
      expect($("setup-title").textContent).toBe("Setup branch ready for acme/merge");
      expect(setupDlg().open).toBe(true);
      expect(setupErrorEl().hidden).toBe(false);
      expect(setupErrorEl().textContent).toBe(
        "The setup branch is not on main yet. Merge the pull request, then check again.",
      );
      expect(document.activeElement).toBe(setupErrorEl());
      expect($("setup-check")).not.toBeNull();
      setupFinishFailure = null;
      setupFinishReply = () => ({ name: "acme/merge", boards: ["build"] });
      ($("setup-check") as HTMLButtonElement).click();
      await settle();
      expect(setupFinishRequests).toEqual(["setup-merge", "setup-merge"]);
      expect(setupDlg().open).toBe(false);
      expect(optionTexts()).toContain("acme/merge · build");
      expect($("notice").hidden).toBe(true);
    } finally {
      await cleanupEdit();
      resetAdd();
    }
  });

  test("setup finish registers and switches after mayLeave", async () => {
    await setup();
    try {
      setupStartReply = () => ({ id: "setup-reg", state: "ready", proposal: setupProposal() });
      setupFinishReply = () => ({ name: "acme/registered", boards: ["build", "review"] });
      await openSetupFromAdd("acme/registered");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      ($("setup-check") as HTMLButtonElement).click();
      await settle();
      expect(setupFinishRequests).toEqual(["setup-reg"]);
      expect(setupDlg().open).toBe(false);
      expect(setupErrorEl().hidden).toBe(true);
      expect($("notice").hidden).toBe(true);
      expect(optionTexts()).toContain("acme/registered · build");
      expect(optionTexts()).toContain("acme/registered · review");
      expect(boardLabel()).toBe("acme/registered · build");
      expect(requests).toContain(`/api/boards?project=${encodeURIComponent("acme/registered")}&board=build`);
      expect(openBoardSocket().url).toContain(`project=${encodeURIComponent("acme/registered")}&board=build`);
      expect(requests.some((r) => r.startsWith("/api/projects/refresh"))).toBe(false);
    } finally {
      await cleanupEdit();
      resetAdd();
    }
  });

  test("setup finish guard decline keeps the current board", async () => {
    await setup();
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    try {
      (document.querySelector(`#board .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      await settle();
      const edit = $("d-edit") as HTMLTextAreaElement;
      edit.value = "unsaved setup guard draft";
      edit.dispatchEvent(new Event("input"));
      await settle();
      const beforeSelected = selected();
      const boardWS = openBoardSocket();
      setupStartReply = () => ({ id: "setup-guard", state: "ready", proposal: setupProposal() });
      setupFinishReply = () => ({ name: "acme/guarded", boards: ["build"] });
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      await openSetupFromAdd("acme/guarded");
      ($("setup-start") as HTMLButtonElement).click();
      await settle();
      $("setup-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      ($("setup-apply") as HTMLButtonElement).click();
      await settle();
      ($("setup-check") as HTMLButtonElement).click();
      await settle();
      expect(prompts).toBe(1);
      expect(setupDlg().open).toBe(false);
      expect(optionTexts()).toContain("acme/guarded · build");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(openBoardSocket()).toBe(boardWS);
      expect(boardWS.closed).toBe(false);
      expect(selected()).toEqual(beforeSelected);
      expect(edit.value).toBe("unsaved setup guard draft");
      expect(localStorage.getItem("board")).toBe(`${PROJECT}/build`);
      expect($("notice").hidden).toBe(true);
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
      await cleanupEdit();
      resetAdd();
    }
  });

  test("empty board state points to the command palette without a button", () => {
    const host = document.createElement("div");
    host.innerHTML = emptyBoardsHTML();
    const p = host.querySelector(".empty")!;
    expect(p.textContent).toBe("Nothing is served. Add a project from the command palette (⌘K).");
    expect(host.querySelector("button")).toBeNull();
    expect(host.querySelector("a")).toBeNull();
    const css = readFileSync(new URL("../public/style.css", import.meta.url), "utf8");
    expect(css).not.toMatch(/\.empty\s*\{[^}]*font-style\s*:\s*italic/);
  });
});

describe("board freeze controls wiring", () => {
  const reloadRow = (query = "reload") => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = query;
    input.dispatchEvent(new Event("input"));
    return document.querySelector(`#palette-list .palette-item[data-id="reload-board"]`) as HTMLElement | null;
  };

  const triggerReload = async () => {
    const row = reloadRow();
    expect(row).not.toBeNull();
    row!.click();
    await settle();
  };

  const ensureBuild = async () => {
    reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
    try {
      await triggerReload();
    } finally {
      reloadedBoards = null;
    }
    if (boardLabel() !== `${PROJECT} · build`) await chooseBoard(PROJECT, "build");
  };

  const openPopover = () => {
    if ($("board-popover").hidden) boardTrigger().click();
  };

  const rowFor = (project: string, board: string) => {
    openPopover();
    return [...document.querySelectorAll("#board-popover .board-row")].find((row) => {
      const select = row.querySelector(".board-row-select") as HTMLElement | null;
      return select?.dataset.project === project && select?.dataset.board === board;
    }) as HTMLElement | undefined;
  };

  const toggleRow = async (project: string, board: string, action: "freeze" | "resume") => {
    const row = rowFor(project, board);
    expect(row).toBeDefined();
    const btn = row!.querySelector(`.board-row-toggle[data-action="${action}"]`) as HTMLButtonElement | null;
    expect(btn).not.toBeNull();
    btn!.focus();
    btn!.click();
    await settle();
  };

  const clickBulk = async (action: "freeze-all" | "resume-all") => {
    openPopover();
    const btn = document.querySelector(`#board-popover .board-bulk[data-action="${action}"]`) as HTMLButtonElement | null;
    expect(btn).not.toBeNull();
    btn!.click();
    await settle();
  };

  const cleanup = async () => {
    freezeFailure = null;
    freezeReply = null;
    $("notice").hidden = true;
    $("notice").textContent = "";
    if (!$("board-popover").hidden) {
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
    }
    await ensureBuild();
    await chooseBoard(PROJECT, "build");
  };

  test("board picker restores focus to the toggled row after a repaint", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      if (boardStatus() === "⏸ Frozen") await toggleRow(PROJECT, "build", "resume");
      const before = freezeRequests.length;
      const row = rowFor(PROJECT, "build");
      expect(row).toBeDefined();
      const btn = row!.querySelector('.board-row-toggle[data-action="freeze"]') as HTMLButtonElement;
      expect(btn).not.toBeNull();
      btn.focus();
      expect(document.activeElement).toBe(btn);
      btn.click();
      await settle();
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
      ]);
      expect(boardStatus()).toBe("⏸ Frozen");
      expect($("board-popover").hidden).toBe(false);
      const active = document.activeElement as HTMLElement;
      expect(active.dataset.project).toBe(PROJECT);
      expect(active.dataset.board).toBe("build");
      expect(active.dataset.action).toBe("resume");
    } finally {
      await cleanup();
    }
  });

  test("frozen selected board shows the exact banner and keeps board and card controls usable", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      if (boardStatus() !== "⏸ Frozen") await toggleRow(PROJECT, "build", "freeze");
      const banner = $("board-banner");
      expect(banner.hidden).toBe(false);
      expect(banner.textContent).toBe("Frozen — no new agent work starts. Command and human steps still run.");
      expect(boardTrigger().disabled).toBe(false);
      expect(boardStatus()).toBe("⏸ Frozen");
      const card = document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"]`) as HTMLElement | null;
      expect(card).not.toBeNull();
      card!.click();
      await settle();
      expect($("card-tab").hidden).toBe(false);
      const row = rowFor(PROJECT, "build");
      expect(row).toBeDefined();
      const select = row!.querySelector(".board-row-select") as HTMLButtonElement;
      expect(select.disabled).toBe(false);
      expect(row!.querySelector(".board-row-toggle")!.textContent).toBe("Resume");
    } finally {
      await cleanup();
    }
  });

  test("server refusal on a frozen board shows its message in the notice area", async () => {
    freezeFailure = { status: 409, code: "board_frozen", message: "board is frozen" };
    freezeReply = null;
    $("notice").hidden = true;
    $("notice").textContent = "";
    try {
      await ensureBuild();
      await toggleRow(PROJECT, "build", "freeze");
      expect($("notice").hidden).toBe(false);
      expect($("notice").textContent).toBe("board_frozen: board is frozen");
      expect($("notice").className).toBe("notice err");
      expect(boardStatus()).not.toBe("⏸ Frozen");
    } finally {
      await cleanup();
    }
  });

  test("active board hides the frozen banner", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      expect($("board-banner").hidden).toBe(true);
      expect($("board-banner").textContent).toBe("");
      await toggleRow(PROJECT, "build", "freeze");
      expect($("board-banner").hidden).toBe(false);
      const before = freezeRequests.length;
      await clickPaletteAction("resume", "resume-board");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/resume", body: { project: PROJECT, board: "build" } },
      ]);
      expect($("board-banner").hidden).toBe(true);
      expect($("board-banner").textContent).toBe("");
      expect(boardStatus()).toBe("● Active");
    } finally {
      await cleanup();
    }
  });

  test("bulk freeze and resume call the API for every board with an empty body", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      const before = freezeRequests.length;
      await clickBulk("freeze-all");
      expect(freezeRequests.slice(before)).toEqual([{ path: "/api/boards/freeze", body: {} }]);
      expect(boardStatus()).toBe("⏸ Frozen");
      await clickBulk("resume-all");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: {} },
        { path: "/api/boards/resume", body: {} },
      ]);
      expect(boardStatus()).toBe("● Active");
    } finally {
      await cleanup();
    }
  });

  test("frozen board shows the waiting marker only on ready cards in frozen agent-action columns", async () => {
    const reviewCol = BOARD.columns[1] as { ready: { id: string; title: string; priority: string }[] };
    const previousReviewReady = reviewCol.ready;
    const reviewReady = { id: "4c1e7a10-2222-4333-8444-555566667777", title: "Review ready card", priority: "normal" };
    reviewCol.ready = [reviewReady];
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      if (boardStatus() !== "⏸ Frozen") await toggleRow(PROJECT, "build", "freeze");
      const buildCard = document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"]`) as HTMLElement | null;
      expect(buildCard).not.toBeNull();
      expect(buildCard!.querySelector(".cue.waiting-frozen")?.textContent).toBe("Waiting — board frozen");
      const reviewCard = [...document.querySelectorAll("#board-canvas .card")].find((el) =>
        el.textContent?.includes("Review ready card"),
      ) as HTMLElement | undefined;
      expect(reviewCard).toBeDefined();
      expect(reviewCard!.querySelector(".cue.waiting-frozen")).toBeNull();
      await toggleRow(PROJECT, "build", "resume");
      expect(document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"] .cue.waiting-frozen`)).toBeNull();
    } finally {
      reviewCol.ready = previousReviewReady;
      await cleanup();
    }
  });

  test("board picker opens grouped by project, highlights the current board and switches boards from a row", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      expect(boardTrigger().getAttribute("aria-expanded")).toBe("false");
      const row = rowFor(PROJECT, "build");
      expect(row).toBeDefined();
      expect($("board-popover").hidden).toBe(false);
      expect(boardTrigger().getAttribute("aria-expanded")).toBe("true");
      const groups = [...document.querySelectorAll("#board-popover .board-group")];
      expect(groups.length).toBeGreaterThan(0);
      for (const group of groups) {
        const label = group.getAttribute("aria-label");
        expect(group.querySelector(".board-group-head")!.textContent).toBe(label);
        const projects = [...group.querySelectorAll(".board-row-select")].map((r) => (r as HTMLElement).dataset.project);
        expect(projects.length).toBeGreaterThan(0);
        expect(projects.every((p) => p === label)).toBe(true);
      }
      const toolGroup = groups.find((g) => g.getAttribute("aria-label") === PROJECT);
      expect(toolGroup).toBeDefined();
      expect([...toolGroup!.querySelectorAll(".board-row-select")].map((r) => (r as HTMLElement).dataset.board)).toEqual(["build", "review"]);
      const current = row!.querySelector(".board-row-select") as HTMLElement;
      expect(current.classList.contains("current")).toBe(true);
      expect(current.getAttribute("aria-current")).toBe("true");
      const otherRow = rowFor(PROJECT, "review");
      const other = otherRow!.querySelector(".board-row-select") as HTMLElement;
      expect(other.classList.contains("current")).toBe(false);
      expect(other.getAttribute("aria-current")).toBeNull();
      other.click();
      await settle();
      expect(boardLabel()).toBe(`${PROJECT} · review`);
      expect($("board-popover").hidden).toBe(true);
    } finally {
      await cleanup();
    }
  });

  test("board picker closes on Escape and outside click and returns focus to the trigger", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      openPopover();
      expect($("board-popover").hidden).toBe(false);
      expect(boardTrigger().getAttribute("aria-expanded")).toBe("true");
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      await settle();
      expect($("board-popover").hidden).toBe(true);
      expect(boardTrigger().getAttribute("aria-expanded")).toBe("false");
      expect(document.activeElement).toBe(boardTrigger());

      openPopover();
      const focused = document.activeElement as HTMLElement;
      expect(focused.classList.contains("board-row-select")).toBe(true);
      document.body.dispatchEvent(new MouseEvent("pointerdown", { bubbles: true }));
      await settle();
      expect($("board-popover").hidden).toBe(true);
      expect(document.activeElement).toBe(boardTrigger());
    } finally {
      await cleanup();
    }
  });

  test("board picker guard decline keeps the current board and returns focus to the trigger", async () => {
    freezeFailure = null;
    freezeReply = null;
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const originalShowModal = dlg.showModal;
    let edit: HTMLTextAreaElement | null = null;
    let savedText = "";
    try {
      await ensureBuild();
      (document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"]`) as HTMLElement).click();
      await settle();
      (document.querySelector('.tabs button[data-tab="edit"]') as HTMLElement).click();
      edit = $("d-edit") as HTMLTextAreaElement;
      savedText = edit.value;
      edit.value = "unsaved board picker draft";
      edit.dispatchEvent(new Event("input"));
      let prompts = 0;
      dlg.showModal = () => {
        prompts++;
        dlg.returnValue = "";
        dlg.onclose?.();
      };
      openPopover();
      const target = pickerRows().find((r) => r.dataset.project === PROJECT && r.dataset.board === "review")!;
      target.click();
      await settle();
      expect(prompts).toBe(1);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect($("board-popover").hidden).toBe(true);
      expect(document.activeElement).toBe(boardTrigger());
      edit.value = savedText;
      edit.dispatchEvent(new Event("input"));
    } finally {
      if (hadOwn) dlg.showModal = originalShowModal;
      else delete dlg.showModal;
      await cleanup();
    }
  });

  test("row freeze and resume call the API for that project and board without switching and apply the response immediately", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      const before = freezeRequests.length;
      let row = rowFor(PROJECT, "review")!;
      expect(row.querySelector(".board-status")!.textContent).toBe("● Active");
      const freezeBtn = row.querySelector('.board-row-toggle[data-action="freeze"]') as HTMLButtonElement;
      expect(freezeBtn).not.toBeNull();
      freezeBtn.click();
      await settle();
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "review" } },
      ]);
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      expect(boardStatus()).toBe("● Active");
      expect($("board-banner").hidden).toBe(true);
      row = rowFor(PROJECT, "review")!;
      expect(row.querySelector(".board-status")!.textContent).toBe("⏸ Frozen");
      const resumeBtn = row.querySelector('.board-row-toggle[data-action="resume"]') as HTMLButtonElement;
      expect(resumeBtn).not.toBeNull();
      resumeBtn.click();
      await settle();
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "review" } },
        { path: "/api/boards/resume", body: { project: PROJECT, board: "review" } },
      ]);
      row = rowFor(PROJECT, "review")!;
      expect(row.querySelector(".board-status")!.textContent).toBe("● Active");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
    } finally {
      await cleanup();
    }
  });

  test("board picker shows freeze errors in the notice area and re-enables controls", async () => {
    freezeFailure = { status: 409, code: "board_frozen", message: "board is frozen" };
    freezeReply = null;
    $("notice").hidden = true;
    $("notice").textContent = "";
    try {
      await ensureBuild();
      openPopover();
      const btn = document.querySelector(
        `#board-popover .board-row-toggle[data-action="freeze"][data-project="${PROJECT}"][data-board="build"]`,
      ) as HTMLButtonElement;
      expect(btn).not.toBeNull();
      expect(btn.disabled).toBe(false);
      btn.click();
      await settle();
      expect($("notice").hidden).toBe(false);
      expect($("notice").textContent).toBe("board_frozen: board is frozen");
      expect($("notice").className).toBe("notice err");
      expect(
        (document.querySelector(`#board-popover .board-row-toggle[data-action="freeze"][data-project="${PROJECT}"][data-board="build"]`) as HTMLButtonElement)
          .disabled,
      ).toBe(false);
      expect((document.querySelector('#board-popover .board-bulk[data-action="freeze-all"]') as HTMLButtonElement).disabled).toBe(false);
      expect(boardStatus()).not.toBe("⏸ Frozen");
    } finally {
      await cleanup();
    }
  });

  test("freeze requests ignore duplicate clicks while pending", async () => {
    freezeFailure = null;
    freezeReply = null;
    let release!: () => void;
    const gate = new Promise<void>((resolve) => {
      release = resolve;
    });
    freezeGate = gate;
    try {
      await ensureBuild();
      const before = freezeRequests.length;
      await clickPaletteAction("freeze", "freeze-board");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
      ]);
      openPopover();
      expect(
        (document.querySelector(`#board-popover .board-row-toggle[data-project="${PROJECT}"][data-board="build"]`) as HTMLButtonElement)
          .disabled,
      ).toBe(true);
      expect((document.querySelector('#board-popover .board-bulk[data-action="freeze-all"]') as HTMLButtonElement).disabled).toBe(true);
      await clickPaletteAction("freeze", "freeze-all-boards");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
      ]);
      release();
      freezeGate = null;
      await settle();
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
      ]);
      expect((document.querySelector('#board-popover .board-bulk[data-action="freeze-all"]') as HTMLButtonElement).disabled).toBe(false);
    } finally {
      release();
      freezeGate = null;
      await cleanup();
    }
  });

  test("palette Freeze this board and Resume this board target the selected board", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      const before = freezeRequests.length;
      await clickPaletteAction("freeze", "freeze-board");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
      ]);
      expect(boardStatus()).toBe("⏸ Frozen");
      expect(boardLabel()).toBe(`${PROJECT} · build`);
      await clickPaletteAction("resume", "resume-board");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: { project: PROJECT, board: "build" } },
        { path: "/api/boards/resume", body: { project: PROJECT, board: "build" } },
      ]);
      expect(boardStatus()).toBe("● Active");
    } finally {
      await cleanup();
    }
  });

  test("palette Freeze all boards and Resume all boards target every board", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      const before = freezeRequests.length;
      await clickPaletteAction("freeze", "freeze-all-boards");
      expect(freezeRequests.slice(before)).toEqual([{ path: "/api/boards/freeze", body: {} }]);
      expect(boardStatus()).toBe("⏸ Frozen");
      await clickPaletteAction("resume", "resume-all-boards");
      expect(freezeRequests.slice(before)).toEqual([
        { path: "/api/boards/freeze", body: {} },
        { path: "/api/boards/resume", body: {} },
      ]);
      expect(boardStatus()).toBe("● Active");
    } finally {
      await cleanup();
    }
  });

  test("websocket board snapshot updates picker status, banner and ready cue immediately", async () => {
    freezeFailure = null;
    freezeReply = null;
    try {
      await ensureBuild();
      const ws = live.filter((s) => s.path === "/ws/board" && !s.closed).at(-1)!;
      const frozenBoard = { ...BOARD, frozen: true };
      ws.push({ type: "board", ts: "2026-12-24T04:20:00Z", seq: 91, data: { project: { id: "proj", name: PROJECT }, board: frozenBoard } });
      await settle();
      expect(boardStatus()).toBe("⏸ Frozen");
      expect($("board-banner").hidden).toBe(false);
      expect($("board-banner").textContent).toBe("Frozen — no new agent work starts. Command and human steps still run.");
      expect(document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"] .cue.waiting-frozen`)?.textContent).toBe(
        "Waiting — board frozen",
      );
      ws.push({
        type: "board",
        ts: "2026-12-24T04:21:00Z",
        seq: 92,
        data: { project: { id: "proj", name: PROJECT }, board: { ...BOARD, frozen: false } },
      });
      await settle();
      expect(boardStatus()).toBe("● Active");
      expect($("board-banner").hidden).toBe(true);
      expect(document.querySelector(`#board-canvas .card[data-id="${ACTIVE}"] .cue.waiting-frozen`)).toBeNull();
    } finally {
      await cleanup();
    }
  });
});

describe("restart harness palette action", () => {
  const restartRow = () => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = "restart";
    input.dispatchEvent(new Event("input"));
    return document.querySelector(`#palette-list .palette-item[data-id="restart-harness"]`) as HTMLElement | null;
  };

  const resetOverlay = () => {
    $("restart-overlay").hidden = true;
  };

  const openConfirm = (row: HTMLElement) => {
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    let calls = 0;
    dlg.showModal = () => {
      calls++;
    };
    const restore = () => {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
    };
    row.click();
    return {
      calls: () => calls,
      restore,
      decide: async (value: string) => {
        dlg.returnValue = value;
        dlg.onclose?.();
        await settle();
      },
    };
  };

  const flushMicrotasks = async () => {
    for (let i = 0; i < 50; i++) await Promise.resolve();
  };

  const triggerAcceptedRestart = async () => {
    resetOverlay();
    restartFailure = null;
    const row = restartRow();
    expect(row).not.toBeNull();
    const dlg = $("dlg-confirm") as any;
    const hadOwn = Object.prototype.hasOwnProperty.call(dlg, "showModal");
    const original = dlg.showModal;
    dlg.showModal = () => {};
    try {
      row!.click();
      dlg.returnValue = "ok";
      dlg.onclose?.();
      await flushMicrotasks();
    } finally {
      if (hadOwn) dlg.showModal = original;
      else delete dlg.showModal;
    }
  };

  test("cancelling restart harness leaves the app running", async () => {
    const before = restartRequests.length;
    const row = restartRow();
    expect(row).not.toBeNull();
    const dialog = openConfirm(row);
    try {
      await dialog.decide("cancel");
      expect(restartRequests).toHaveLength(before);
      expect($("board").hidden).toBe(false);
    } finally {
      dialog.restore();
    }
  });

  test("a refused restart shows a notice and leaves the board live", async () => {
    const before = restartRequests.length;
    restartFailure = "already restarting";
    try {
      const row = restartRow();
      expect(row).not.toBeNull();
      const dialog = openConfirm(row);
      try {
        await dialog.decide("ok");
        expect(restartRequests.slice(before)).toEqual(["POST /api/system/restart"]);
        expect($("notice").hidden).toBe(false);
        expect($("notice").textContent).toBe("restart_in_progress: already restarting");
        expect($("palette").hidden).toBe(true);
        expect($("board").hidden).toBe(false);
        expect(restartRow()).not.toBeNull();
        document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
        await settle();
      } finally {
        dialog.restore();
      }
    } finally {
      restartFailure = null;
    }
  });

  test("an accepted restart shows the blocking overlay and suppresses reconnect notices", async () => {
    const streams = live.filter((s) => ["/ws/board", "/ws/session", "/ws/agents", "/ws/overview"].includes(s.path) && !s.closed);
    expect(streams.length).toBeGreaterThan(0);
    $("notice").hidden = true;
    $("notice").textContent = "";
    jest.useFakeTimers();
    try {
      await triggerAcceptedRestart();
      expect($("restart-overlay").hidden).toBe(false);
      expect($("restart-title").textContent).toBe("Restarting harness…");
      expect($("restart-detail").textContent).toBe("Waiting for the harness to stop.");
      expect($("restart-log").textContent).toBe("/tmp/restart.log");
      expect($("restart-reload").hidden).toBe(true);
      expect(streams.every((s) => s.closed)).toBe(true);
      for (const s of streams) s.onclose?.();
      await flushMicrotasks();
      expect($("notice").hidden).toBe(true);
      document.dispatchEvent(new KeyboardEvent("keydown", { key: "Escape", bubbles: true }));
      $("restart-overlay").click();
      await flushMicrotasks();
      expect($("restart-overlay").hidden).toBe(false);
    } finally {
      jest.useRealTimers();
    }
  });

  test("an accepted restart closes the overview push stream", () => {
    const streams = live.filter((s) => s.path === "/ws/overview");
    expect(streams.length).toBeGreaterThan(0);
    expect(streams.every((s) => s.closed)).toBe(true);
  });

  test("the restart poll reloads once after an observed outage then recovery", async () => {
    healthPlan.splice(0, healthPlan.length, "up", "down", "up");
    reloadCalls = 0;
    const beforeHealth = healthRequests.length;
    jest.useFakeTimers();
    try {
      await triggerAcceptedRestart();
      expect($("restart-title").textContent).toBe("Restarting harness…");
      jest.advanceTimersByTime(2000);
      await flushMicrotasks();
      expect($("restart-title").textContent).toBe("Restarting harness…");
      expect($("restart-detail").textContent).toBe("Waiting for the harness to stop.");
      expect(reloadCalls).toBe(0);
      jest.advanceTimersByTime(2000);
      await flushMicrotasks();
      expect($("restart-detail").textContent).toBe("Pulling, rebuilding and starting the harness.");
      expect(reloadCalls).toBe(0);
      jest.advanceTimersByTime(2000);
      await flushMicrotasks();
      expect(healthRequests.length - beforeHealth).toBe(3);
      expect($("restart-title").textContent).toBe("Harness is back");
      expect($("restart-detail").textContent).toBe("Reloading…");
      expect(reloadCalls).toBe(1);
      jest.advanceTimersByTime(10000);
      await flushMicrotasks();
      expect(reloadCalls).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });

  test("the restart poll times out with the log path and a manual reload", async () => {
    healthPlan.splice(0, healthPlan.length);
    reloadCalls = 0;
    jest.useFakeTimers();
    try {
      await triggerAcceptedRestart();
      jest.advanceTimersByTime(2000);
      await flushMicrotasks();
      expect($("restart-title").textContent).toBe("Restarting harness…");
      jest.advanceTimersByTime(298000);
      await flushMicrotasks();
      expect($("restart-title").textContent).toBe("Harness did not come back");
      expect($("restart-detail").textContent).toBe("Check the restart log, then reload.");
      expect($("restart-log").textContent).toBe("/tmp/restart.log");
      expect($("restart-reload").hidden).toBe(false);
      expect($("restart-reload").textContent).toBe("Reload");
      expect(reloadCalls).toBe(0);
      jest.advanceTimersByTime(10000);
      await flushMicrotasks();
      expect(reloadCalls).toBe(0);
      $("restart-reload").click();
      expect(reloadCalls).toBe(1);
      jest.advanceTimersByTime(10000);
      await flushMicrotasks();
      expect(reloadCalls).toBe(1);
    } finally {
      jest.useRealTimers();
    }
  });

  test("choosing restart harness confirms, closes the palette and posts /system/restart", async () => {
    restartFailure = null;
    const before = restartRequests.length;
    const row = restartRow();
    expect(row).not.toBeNull();
    const dialog = openConfirm(row);
    try {
      expect($("palette").hidden).toBe(true);
      expect(dialog.calls()).toBe(1);
      expect($("confirm-title").textContent).toBe("Restart and rebuild harness");
      expect($("confirm-message").textContent).toContain("Running cards and the project session will be interrupted.");
      expect($("confirm-ok").textContent).toBe("Restart and rebuild");
      expect($("confirm-ok").classList.contains("danger")).toBe(true);
      expect(restartRequests).toHaveLength(before);
      await dialog.decide("ok");
      expect(restartRequests.slice(before)).toEqual(["POST /api/system/restart"]);
      expect($("restart-overlay").hidden).toBe(false);
      expect($("restart-title").textContent).toBe("Restarting harness…");
    } finally {
      dialog.restore();
    }
  });
});

describe("header board selector sizing", () => {
  const sel = () => $("board-select") as HTMLButtonElement;
  const CHROME = 6 + 6 + 1 + 1 + BOARD_SELECT_ARROW_PX + BOARD_SELECT_STATUS_PX;
  const widthFor = (widths: number[]) =>
    `${boardSelectWidth({ widths, chrome: CHROME, min: BOARD_SELECT_MIN_PX })}px`;
  const reloadRow = (query = "reload") => {
    document.dispatchEvent(new KeyboardEvent("keydown", { key: "k", metaKey: true, bubbles: true }));
    const input = $("palette-input") as HTMLInputElement;
    input.value = query;
    input.dispatchEvent(new Event("input"));
    return document.querySelector(`#palette-list .palette-item[data-id="reload-board"]`) as HTMLElement | null;
  };
  const triggerReload = async (query = "reload") => {
    const row = reloadRow(query);
    expect(row).not.toBeNull();
    row!.click();
    await settle();
  };
  const switchTo = async (label: string) => {
    const row = pickerRows().find((r) => r.querySelector(".board-row-label")?.textContent === label);
    expect(row).toBeDefined();
    await chooseBoard(row!.dataset.project!, row!.dataset.board!);
  };
  const installBoardMeasure = (
    widths: Record<string, number>,
    style: { padding?: string; border?: string } = {},
  ) => {
    const s = sel();
    const prevRect = HTMLElement.prototype.getBoundingClientRect;
    const prevWidths = new Map(boardSelectMeasureWidths);
    const prevPadding = s.style.padding;
    const prevBorder = s.style.border;
    const prevWidth = s.style.width;
    boardSelectMeasureWidths.clear();
    for (const [label, width] of Object.entries(widths)) boardSelectMeasureWidths.set(label, width);
    s.style.padding = style.padding ?? "4px 6px";
    s.style.border = style.border ?? "1px solid black";
    HTMLElement.prototype.getBoundingClientRect =
      boardSelectMeasureRect as typeof HTMLElement.prototype.getBoundingClientRect;
    return () => {
      HTMLElement.prototype.getBoundingClientRect = prevRect;
      boardSelectMeasureWidths.clear();
      for (const [label, width] of prevWidths) boardSelectMeasureWidths.set(label, width);
      s.style.padding = prevPadding;
      s.style.border = prevBorder;
      s.style.width = prevWidth;
    };
  };
  const deferred = () => {
    let resolve!: () => void;
    const promise = new Promise<void>((res) => {
      resolve = res;
    });
    return { promise, resolve };
  };
  const setDocumentFonts = (ready: Promise<unknown> | undefined) => {
    Object.defineProperty(document, "fonts", {
      value: ready === undefined ? undefined : { ready },
      configurable: true,
    });
  };

  test("the board selector takes the measured width on initial load and shrinks after a shorter reload", async () => {
    expect(initialBoardSelectWidth).toBe(widthFor([260, 250]));
    await switchTo(`${PROJECT} · build`);
    const restore = installBoardMeasure({
      [`${PROJECT} · build`]: 300,
      [`${PROJECT} · review`]: 250,
      [`${PROJECT} · ideas`]: 420,
    });
    try {
      reloadedBoards = { project: PROJECT, ids: ["build", "review", "ideas"] };
      await triggerReload();
      expect(boardOptionTexts()).toContain(`${PROJECT} · ideas`);
      expect(sel().style.width).toBe(widthFor([300, 250, 420]));
      reloadedBoards = { project: PROJECT, ids: ["build"] };
      await triggerReload();
      const labels = boardOptionTexts();
      expect(labels).toContain(`${PROJECT} · build`);
      expect(labels).not.toContain(`${PROJECT} · review`);
      expect(sel().style.width).toBe(widthFor([300]));
    } finally {
      reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
      await triggerReload();
      reloadedBoards = null;
      restore();
    }
  });

  test("the board selector measures the reload placeholder and add-project selector updates", async () => {
    await switchTo(`${PROJECT} · build`);
    const placeholder = `No boards served for ${PROJECT}.`;
    const restore = installBoardMeasure({
      [placeholder]: 345,
      [`${PROJECT} · build`]: 300,
    });
    try {
      reloadedBoards = { project: PROJECT, ids: [] };
      await triggerReload();
      expect(boardLabel()).toBe(placeholder);
      expect(document.querySelector("#board-popover .board-row-empty button")!.textContent).toBe(placeholder);
      expect(sel().style.width).toBe(widthFor([345]));
      reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
      await triggerReload();
      expect(sel().style.width).toBe(widthFor([300]));

      boardSelectMeasureWidths.set("acme/sized · build", 370);
      inspectPayload = (url) => ({ url, name: "acme/sized", registered: false, main: true, harness: "valid", errors: [] });
      addPayload = () => ({ name: "acme/sized", boards: ["build"] });
      await clickPaletteAction("add", "add-project");
      const input = $("add-project-url") as HTMLInputElement;
      input.value = "acme/sized";
      $("add-project-form").dispatchEvent(new Event("submit", { bubbles: true, cancelable: true }));
      await settle();
      expect(boardOptionTexts()).toContain("acme/sized · build");
      expect(sel().style.width).toBe(widthFor([300, 370]));
    } finally {
      inspectPayload = null;
      addPayload = null;
      await switchTo(`${PROJECT} · build`);
      restore();
    }
  });

  test("the board selector remeasures after document.fonts.ready without applying stale labels", async () => {
    await switchTo(`${PROJECT} · build`);
    const savedFonts = Object.getOwnPropertyDescriptor(document, "fonts");
    const oldReady = deferred();
    const newReady = deferred();
    const restore = installBoardMeasure({
      [`${PROJECT} · build`]: 500,
    });
    try {
      setDocumentFonts(oldReady.promise);
      reloadedBoards = { project: PROJECT, ids: ["build"] };
      await triggerReload();
      expect(sel().style.width).toBe(widthFor([500]));

      setDocumentFonts(newReady.promise);
      boardSelectMeasureWidths.set(`${PROJECT} · build`, 300);
      boardSelectMeasureWidths.set(`${PROJECT} · review`, 380);
      reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
      await triggerReload();
      expect(sel().style.width).toBe(widthFor([300, 380]));

      oldReady.resolve();
      await settle();
      expect(sel().style.width).toBe(widthFor([300, 380]));

      boardSelectMeasureWidths.set(`${PROJECT} · build`, 420);
      expect(sel().style.width).toBe(widthFor([300, 380]));
      newReady.resolve();
      await settle();
      expect(sel().style.width).toBe(widthFor([420, 380]));
    } finally {
      reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
      await triggerReload();
      reloadedBoards = null;
      restore();
      if (savedFonts) Object.defineProperty(document, "fonts", savedFonts);
      else delete (document as any).fonts;
    }
  });

  test("the board selector falls back to its intrinsic CSS width when measurement is unavailable", async () => {
    await switchTo(`${PROJECT} · build`);
    const savedFonts = Object.getOwnPropertyDescriptor(document, "fonts");
    const restore = installBoardMeasure({
      [`${PROJECT} · build`]: 0,
      [`${PROJECT} · review`]: Number.NaN,
    });
    try {
      setDocumentFonts(undefined);
      reloadedBoards = { project: PROJECT, ids: ["build", "review"] };
      await triggerReload();
      expect(sel().style.width).toBe("");
      expect(sel().style.width).not.toBe("0px");

      boardSelectMeasureWidths.set(`${PROJECT} · build`, Number.POSITIVE_INFINITY);
      boardSelectMeasureWidths.set(`${PROJECT} · review`, -10);
      await triggerReload();
      expect(sel().style.width).toBe("");

      boardSelectMeasureWidths.set(`${PROJECT} · build`, 300);
      boardSelectMeasureWidths.set(`${PROJECT} · review`, 280);
      await triggerReload();
      expect(sel().style.width).toBe(widthFor([300, 280]));

      setDocumentFonts(Promise.reject(new Error("font load failed")));
      await triggerReload();
      await settle();
      expect(sel().style.width).toBe(widthFor([300, 280]));
    } finally {
      reloadedBoards = null;
      restore();
      if (savedFonts) Object.defineProperty(document, "fonts", savedFonts);
      else delete (document as any).fonts;
    }
  });
});
