import { describe, expect, test } from "bun:test";
import { actionTarget, paletteHTML, paletteItems } from "../src/palette";

const ID = "386573dd-aaaa-bbbb-cccc-000000000001";
const OTHER = "95448d32-aaaa-bbbb-cccc-000000000002";
const RUN_ID = "11111111-aaaa-bbbb-cccc-000000000003";

const cards = new Map<string, Record<string, unknown>>([
  [ID, { title: "Rework the card drawer", column: "build", sub_column: "doing", last_run: null }],
  [OTHER, { title: "Show agents as seats", column: "build", sub_column: "ready", last_run: null }],
  [RUN_ID, { title: "Fix login", column: "review", sub_column: "done", last_run: null }],
]);

const boards = [
  { project: "ai-harness", board: "build" },
  { project: "other", board: "ops" },
];

describe("paletteItems", () => {
  test("blank query shows actions plus every card and board, focused card first", () => {
    const items = paletteItems({ cards, boards, focused: OTHER }, "");
    expect(items[0]).toMatchObject({ id: OTHER, kind: "card", label: "Show agents as seats" });
    expect(items.filter((i) => i.kind === "card")).toHaveLength(3);
    expect(items.filter((i) => i.kind === "board")).toHaveLength(2);
    expect(items.filter((i) => i.kind === "action").map((i) => i.id)).toEqual([
      "focus-chat",
      "new-card",
      "submit",
      "restart",
      "delete",
      "resize-pool",
      "toggle-panel",
      "files",
      "changes",
      "open-report",
      "show-board",
      "restart-harness",
      "reload-board",
      "quick-open",
      "add-project",
      "zoom-in",
      "zoom-out",
      "zoom-reset",
      "zoom-fit",
      "toggle-navigator",
      "freeze-board",
      "resume-board",
      "freeze-all-boards",
      "resume-all-boards",
    ]);
    const blank = paletteItems({ cards, boards, focused: { id: ID } }, "   ");
    expect(blank[0].id).toBe(ID);
  });

  test("prefix beats substring beats id-only and actions rank last", () => {
    const titlePrefix = paletteItems({ cards, boards, focused: null }, "rework");
    expect(titlePrefix[0]).toMatchObject({ id: ID, kind: "card" });
    expect(titlePrefix.some((i) => i.kind === "action")).toBe(false);

    const titleSubstring = paletteItems({ cards, boards, focused: null }, "agents");
    expect(titleSubstring[0]).toMatchObject({ id: OTHER, kind: "card" });

    const idOnly = paletteItems({ cards, boards, focused: null }, "386573dd");
    expect(idOnly[0]).toMatchObject({ id: ID, kind: "card" });

    const mixed = paletteItems({ cards, boards, focused: null }, "b");
    const kinds = mixed.map((i) => i.kind);
    const firstAction = kinds.indexOf("action");
    expect(firstAction).toBeGreaterThan(0);
    expect(kinds.slice(firstAction).every((k) => k === "action")).toBe(true);
  });

  test("boards match by project or board id and carry their selection data", () => {
    const items = paletteItems({ cards, boards, focused: null }, "ops");
    expect(items[0]).toMatchObject({ id: "other/ops", kind: "board", data: { project: "other", board: "ops" } });
  });

  test("the delete palette action hints any column", () => {
    const items = paletteItems({ cards: new Map(), boards: [] }, "");
    expect(items.find((i) => i.id === "delete")).toMatchObject({
      id: "delete",
      kind: "action",
      label: "Delete focused card",
      hint: "any column",
    });
  });

  test("actions include the live slot count when agents are known", () => {
    const items = paletteItems({ cards: new Map(), boards: [], agents: { slots: 3 }, focused: null }, "");
    expect(items.find((i) => i.id === "resize-pool")?.hint).toBe("3 slots");
    expect(items.find((i) => i.id === "new-card")?.hint).toBe("create a card");
    expect(items.find((i) => i.id === "toggle-panel")).toMatchObject({ label: "Toggle panel", hint: "panel" });
    const byQuery = paletteItems({ cards: new Map(), boards: [] }, "toggle panel");
    expect(byQuery[0]).toMatchObject({ id: "toggle-panel", kind: "action" });
  });

  test("paletteItems finds Add project from GitHub by add, project and github", () => {
    for (const query of ["add", "project", "github"]) {
      const rows = paletteItems({ cards: new Map(), boards: [] }, query);
      expect(rows.find((i) => i.id === "add-project")).toMatchObject({
        id: "add-project",
        kind: "action",
        label: "Add project from GitHub",
        hint: "owner/repo or URL",
      });
    }
    const blank = paletteItems({ cards: new Map(), boards: [] }, "");
    const ids = blank.map((i) => i.id);
    expect(ids.indexOf("add-project")).toBe(ids.indexOf("quick-open") + 1);
    expect(ids.indexOf("zoom-in")).toBe(ids.indexOf("add-project") + 1);
  });

  test("the four zoom rows are searchable board actions", () => {
    expect(paletteItems({ cards: new Map(), boards: [] }, "zoom").map((i) => i.id)).toEqual([
      "zoom-in",
      "zoom-out",
      "zoom-reset",
      "zoom-fit",
    ]);
    expect(paletteItems({ cards: new Map(), boards: [] }, "fit")[0]).toMatchObject({
      id: "zoom-fit",
      kind: "action",
      label: "Fit board",
      hint: "board",
    });
    expect(paletteItems({ cards: new Map(), boards: [] }, "reset")[0]).toMatchObject({ id: "zoom-reset" });
    expect(paletteItems({ cards: new Map(), boards: [] }, "navigator")[0]).toMatchObject({
      id: "toggle-navigator",
      kind: "action",
      label: "Toggle navigator",
      hint: "minimap",
    });
  });

  test("paletteItems lists the freeze and resume board actions after toggle-navigator", () => {
    const ids = paletteItems({ cards: new Map(), boards: [] }, "").map((i) => i.id);
    const at = ids.indexOf("toggle-navigator");
    expect(ids.slice(at)).toEqual(["toggle-navigator", "freeze-board", "resume-board", "freeze-all-boards", "resume-all-boards"]);
  });

  test("paletteItems finds freeze and resume actions by label or id", () => {
    const freeze = paletteItems({ cards: new Map(), boards: [] }, "freeze-board");
    expect(freeze[0]).toMatchObject({ id: "freeze-board", kind: "action", label: "Freeze this board", hint: "board" });
    const resume = paletteItems({ cards: new Map(), boards: [] }, "resume");
    expect(resume.map((i) => i.id)).toContain("resume-board");
    expect(resume.map((i) => i.id)).toContain("resume-all-boards");
    for (const query of ["freeze", "board"]) {
      expect(paletteItems({ cards: new Map(), boards: [] }, query).some((i) => i.id === "freeze-board")).toBe(true);
    }
    expect(paletteItems({ cards: new Map(), boards: [] }, "resume").some((i) => i.id === "freeze-board")).toBe(false);
    expect(paletteItems({ cards: new Map(), boards: [] }, "board").map((i) => i.id)).toEqual(
      expect.arrayContaining(["freeze-board", "resume-board", "freeze-all-boards", "resume-all-boards"]),
    );
    expect(paletteItems({ cards: new Map(), boards: [] }, "all boards").map((i) => i.id)).toContain("freeze-all-boards");
  });

  test("the restart harness row is searchable and sits after the report rows", () => {
    const blank = paletteItems({ cards: new Map(), boards: [] }, "");
    const ids = blank.map((i) => i.id);
    expect(ids.indexOf("open-report")).toBeGreaterThan(-1);
    expect(ids.indexOf("show-board")).toBe(ids.indexOf("open-report") + 1);
    expect(ids.indexOf("restart-harness")).toBe(ids.indexOf("show-board") + 1);
    expect(ids.indexOf("reload-board")).toBe(ids.indexOf("restart-harness") + 1);
    expect(ids.indexOf("quick-open")).toBe(ids.indexOf("reload-board") + 1);
    for (const query of ["restart", "rebuild", "harness"]) {
      const rows = paletteItems({ cards: new Map(), boards: [] }, query);
      expect(rows.find((i) => i.id === "restart-harness")).toMatchObject({
        id: "restart-harness",
        kind: "action",
        label: "Restart and rebuild harness",
        hint: "pull, build, restart",
      });
    }
  });

  test("the reload board definitions action follows restart and searches by reload, board and definitions", () => {
    const blank = paletteItems({ cards: new Map(), boards: [] }, "");
    const ids = blank.map((i) => i.id);
    expect(ids.indexOf("reload-board")).toBe(ids.indexOf("restart-harness") + 1);
    expect(ids.indexOf("quick-open")).toBe(ids.indexOf("reload-board") + 1);
    for (const query of ["reload", "board", "definitions"]) {
      const rows = paletteItems({ cards: new Map(), boards: [] }, query);
      expect(rows.find((i) => i.id === "reload-board")).toMatchObject({
        id: "reload-board",
        kind: "action",
        label: "Reload board definitions",
        hint: "pull and reload",
      });
    }
  });

  test("open Report and Show board are searchable palette actions", () => {
    const report = paletteItems({ cards: new Map(), boards: [] }, "report");
    expect(report[0]).toMatchObject({ id: "open-report", kind: "action", label: "Open Report" });
    const board = paletteItems({ cards: new Map(), boards: [] }, "board");
    expect(board.find((i) => i.id === "show-board")).toMatchObject({
      id: "show-board",
      kind: "action",
      label: "Show board",
      hint: "board",
    });
  });

  test("board matches still outrank actions when both match the query", () => {
    const boardList = [{ project: "ai-harness", board: "board-ops" }];
    const items = paletteItems({ cards: new Map(), boards: boardList }, "board");
    expect(items[0]).toMatchObject({ id: "ai-harness/board-ops", kind: "board" });
    expect(items.findIndex((i) => i.kind === "action")).toBeGreaterThan(0);
    expect(items.findIndex((i) => i.id === "show-board")).toBeGreaterThan(0);
  });

  test("empty state, missing query, plain object cards and no focused card are handled", () => {
    expect(paletteItems({}, undefined).map((i) => i.id)).toEqual([
      "focus-chat",
      "new-card",
      "submit",
      "restart",
      "delete",
      "resize-pool",
      "toggle-panel",
      "files",
      "changes",
      "open-report",
      "show-board",
      "restart-harness",
      "reload-board",
      "quick-open",
      "add-project",
      "zoom-in",
      "zoom-out",
      "zoom-reset",
      "zoom-fit",
      "toggle-navigator",
      "freeze-board",
      "resume-board",
      "freeze-all-boards",
      "resume-all-boards",
    ]);
    expect(paletteItems({ cards: { [ID]: { title: "Only card" } }, boards: [] }, "only")[0]).toMatchObject({
      id: ID,
      label: "Only card",
      hint: "386573dd",
    });
    expect(paletteItems({ cards: new Map(), boards: [] }, "zzz")).toEqual([]);
  });
});

describe("actionTarget", () => {
  test("names the focused card, not the card left open in the drawer", () => {
    const open = { id: OTHER, title: "Show agents as seats" };
    expect(actionTarget({ focused: ID, selected: OTHER, card: open, index: cards })).toEqual({
      id: ID,
      card: { title: "Rework the card drawer" },
    });
    expect(actionTarget({ focused: null, selected: ID, card: { id: ID, title: "Opened" }, index: cards })).toEqual({
      id: ID,
      card: { id: ID, title: "Opened" },
    });
    expect(actionTarget({ focused: "deadbeef-aaaa-bbbb-cccc-000000000004", index: cards })).toEqual({
      id: "deadbeef-aaaa-bbbb-cccc-000000000004",
      card: { title: "deadbeef" },
    });
    expect(actionTarget({})).toEqual({ id: null, card: null });
    expect(actionTarget()).toEqual({ id: null, card: null });
  });
});

describe("estate card palette hints", () => {
  test("estate cards carry their project and board in palette data and hint", () => {
    const estate = new Map<string, Record<string, unknown>>([
      ["c1", { title: "Estate card", column: "build", sub_column: "doing", project: "other/repo", board: "ops" }],
    ]);
    const items = paletteItems({ cards: estate, boards: [], focused: null }, "estate");
    expect(items[0]).toMatchObject({
      id: "c1",
      kind: "card",
      label: "Estate card",
      hint: "c1 · build / doing · other/repo / ops",
      data: { id: "c1", project: "other/repo", board: "ops" },
    });
    const html = paletteHTML(items, 0);
    expect(html).toContain('data-project="other/repo"');
    expect(html).toContain('data-board="ops"');
    const plain = paletteItems({ cards: new Map([["c2", { title: "Plain" }]]), boards: [] }, "plain")[0];
    expect(plain.data).toEqual({ id: "c2" });
    expect(plain.hint).toBe("c2");
    expect(paletteHTML([plain], 0)).not.toContain("data-project");
  });
});

describe("paletteHTML", () => {
  test("renders rows with kind, id and the active marker, escaping hostile titles", () => {
    const items = paletteItems(
      { cards: new Map([[ID, { title: "<img src=x onerror=alert(1)>" }]]), boards: [], focused: null },
      "",
    );
    const html = paletteHTML(items, 1);
    expect(html).toContain(`class="palette-item" data-kind="card" data-id="${ID}"`);
    expect(html).not.toContain("<img");
    expect(html).toContain("&lt;img src=x onerror=alert(1)&gt;");
    expect(html).toContain(`class="palette-item active" data-kind="action" data-id="focus-chat"`);
    expect(html).toContain(`aria-selected="true"`);
    expect(html).toContain(`<span class="palette-hint">`);
  });

  test("an empty list says so and an unknown kind is escaped as data", () => {
    expect(paletteHTML([])).toBe(`<div class="palette-empty">No matches</div>`);
    const html = paletteHTML([{ id: "x", kind: "weird", label: "Odd", hint: "", data: {} }], 0);
    expect(html).toContain(`data-kind="weird"`);
    expect(html).not.toContain("palette-hint");
  });
});
