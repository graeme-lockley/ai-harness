import { describe, expect, test } from "bun:test";
import {
  FROZEN_BANNER_TEXT,
  WAITING_FROZEN_TEXT,
  applyBoardSnapshot,
  applyFreezeResponse,
  boardGroups,
  boardListFromSnapshot,
  boardPopoverHTML,
  boardStatus,
  boardTriggerHTML,
  boardTriggerModel,
  freezeActionFor,
  freezeRequestBody,
  freezeTargetForAction,
  isBoardFrozen,
  readyCardWaiting,
} from "../src/boardpicker";

const boards = [
  { project: "acme/a", board: "build", frozen: false },
  { project: "acme/b", board: "ideas", frozen: true },
  { project: "acme/a", board: "review", frozen: false },
];

describe("boardpicker copy and status", () => {
  test("FROZEN_BANNER_TEXT and WAITING_FROZEN_TEXT are exact copy", () => {
    expect(FROZEN_BANNER_TEXT).toBe("Frozen — no new agent work starts. Command and human steps still run.");
    expect(WAITING_FROZEN_TEXT).toBe("Waiting — board frozen");
  });

  test("boardStatus renders icon plus word cues for active and frozen boards", () => {
    expect(boardStatus(false)).toEqual({ frozen: false, cue: "● Active" });
    expect(boardStatus(true)).toEqual({ frozen: true, cue: "⏸ Frozen" });
  });
});

describe("boardpicker grouping and trigger", () => {
  test("boardGroups preserves serving order and groups boards by project", () => {
    expect(boardGroups(boards)).toEqual([
      { project: "acme/a", boards: [{ project: "acme/a", board: "build", frozen: false }, { project: "acme/a", board: "review", frozen: false }] },
      { project: "acme/b", boards: [{ project: "acme/b", board: "ideas", frozen: true }] },
    ]);
    expect(boardGroups(null)).toEqual([]);
    expect(boardGroups([null, { project: "acme/a", board: "build" }])).toEqual([
      { project: "acme/a", boards: [{ project: "acme/a", board: "build", frozen: true }] },
    ]);
  });

  test("boardTriggerModel shows the current label with its status cue or a placeholder", () => {
    expect(boardTriggerModel(boards, { project: "acme/a", board: "build" })).toEqual({
      label: "acme/a · build",
      status: "● Active",
    });
    expect(boardTriggerModel(boards, { project: "acme/b", board: "ideas" })).toEqual({
      label: "acme/b · ideas",
      status: "⏸ Frozen",
    });
    expect(boardTriggerModel([], { project: "acme/a", board: "build", placeholder: "No boards served for acme/a." })).toEqual({
      label: "No boards served for acme/a.",
      status: "",
    });
    expect(boardTriggerModel(boards, { project: "acme/c", board: "", placeholder: "No boards served for acme/c." })).toEqual({
      label: "No boards served for acme/c.",
      status: "",
    });
    expect(boardTriggerModel(boards, { project: "acme/c", board: "ops" })).toEqual({
      label: "acme/c · ops",
      status: "",
    });
    expect(boardTriggerModel(null)).toEqual({ label: "", status: "" });
  });

  test("boardTriggerHTML renders escaped label, status cue and no colour-only state", () => {
    const html = boardTriggerHTML({ label: "acme/<b> · build & more", status: "⏸ Frozen" });
    expect(html).toContain("acme/&lt;b&gt; · build &amp; more");
    expect(html).toContain(`<span class="board-status">⏸ Frozen</span>`);
    expect(html).not.toContain("<b>");
    expect(html).not.toContain("text-overflow");
    expect(boardTriggerHTML({ label: "Empty", status: "" })).not.toContain("board-status");
    expect(boardTriggerHTML(null)).toContain("board-label");
  });
});

describe("boardpicker popover", () => {
  test("boardPopoverHTML groups rows by project, marks current and shows status and Freeze or Resume", () => {
    const html = boardPopoverHTML(boards, { project: "acme/a", board: "build" });
    expect(html).toContain(`role="group" aria-label="acme/a"`);
    expect(html).toContain(`class="board-row-select current" data-project="acme/a" data-board="build" aria-current="true"`);
    expect(html).toContain(`<span class="board-status">● Active</span>`);
    expect(html).toContain(`<span class="board-status">⏸ Frozen</span>`);
    expect(html).toContain(`data-action="freeze" data-project="acme/a" data-board="build" aria-label="Freeze acme/a · build"`);
    expect(html).toContain(`data-action="resume" data-project="acme/b" data-board="ideas" aria-label="Resume acme/b · ideas"`);
    expect(html.indexOf(`aria-label="acme/a"`)).toBeLessThan(html.indexOf(`aria-label="acme/b"`));
  });

  test("boardPopoverHTML renders per-row toggles with project and board targets and disabled bulk controls while busy", () => {
    const html = boardPopoverHTML([{ project: "acme/<b>", board: "build & more", frozen: false }], { busy: true });
    expect(html).toContain(`data-project="acme/&lt;b&gt;" data-board="build &amp; more"`);
    expect(html).not.toContain("<b>");
    expect(html).toContain(`data-action="freeze-all" disabled>Freeze all boards</button>`);
    expect(html).toContain(`data-action="resume-all" disabled>Resume all boards</button>`);
    expect(html).toContain(`aria-label="Freeze acme/&lt;b&gt; · build &amp; more" disabled`);
  });

  test("boardPopoverHTML shows an empty placeholder and omits bulk controls when no boards are served", () => {
    const html = boardPopoverHTML([], { placeholder: "No boards served for <acme>.", busy: true });
    expect(html).toContain(`<button type="button" class="board-row-select" disabled>No boards served for &lt;acme&gt;.</button>`);
    expect(html).not.toContain("Freeze all boards");
    expect(boardPopoverHTML(null, null)).toContain("board-row-empty");
  });

  test("boardPopoverHTML keeps the empty placeholder row alongside other projects", () => {
    const html = boardPopoverHTML(boards, { project: "acme/c", board: "", placeholder: "No boards served for acme/c." });
    expect(html).toContain(`<div class="board-row board-row-empty"><button type="button" class="board-row-select" disabled>No boards served for acme/c.</button></div>`);
    expect(html.indexOf("board-row-empty")).toBeLessThan(html.indexOf(`aria-label="acme/a"`));
    expect(html).toContain("Freeze all boards");
  });
});

describe("boardpicker snapshot and response helpers", () => {
  test("boardListFromSnapshot keeps serving order and defaults missing frozen to frozen", () => {
    expect(
      boardListFromSnapshot({
        projects: [
          { name: "acme/a", boards: [{ id: "build", frozen: false }, { id: "review" }] },
          { name: "acme/b", boards: [{ id: "ideas", frozen: true }] },
        ],
      }),
    ).toEqual([
      { project: "acme/a", board: "build", frozen: false },
      { project: "acme/a", board: "review", frozen: true },
      { project: "acme/b", board: "ideas", frozen: true },
    ]);
    expect(boardListFromSnapshot(null)).toEqual([]);
    expect(boardListFromSnapshot({ projects: [null, { name: "acme/a" }, { name: "acme/b", boards: [null, { id: "x" }] }] })).toEqual([
      { project: "acme/b", board: "x", frozen: true },
    ]);
    expect(boardListFromSnapshot({ projects: [{ boards: [{ id: "x" }] }, { name: "p", boards: [{ frozen: false }] }] })).toEqual([
      { project: "", board: "x", frozen: true },
      { project: "p", board: "", frozen: false },
    ]);
  });

  test("applyFreezeResponse merges response flags without reordering boards", () => {
    const merged = applyFreezeResponse(boards, {
      boards: [
        { project: "acme/b", board: "ideas", frozen: false },
        { project: "acme/a", board: "build", frozen: true },
        { project: "acme/missing", board: "x", frozen: true },
        { project: "acme/a", board: "review", frozen: "nope" },
        null,
      ],
    });
    expect(merged).toEqual([
      { project: "acme/a", board: "build", frozen: true },
      { project: "acme/b", board: "ideas", frozen: false },
      { project: "acme/a", board: "review", frozen: false },
    ]);
    expect(merged.map((b) => `${b.project}/${b.board}`)).toEqual(["acme/a/build", "acme/b/ideas", "acme/a/review"]);
    expect(applyFreezeResponse(boards, null)).toEqual(boards);
    expect(applyFreezeResponse(boards, { boards: "bad" })).toEqual(boards);
    expect(applyFreezeResponse(null, null)).toEqual([]);
  });

  test("applyBoardSnapshot updates only the matching board frozen flag", () => {
    expect(applyBoardSnapshot(boards, "acme/b", "ideas", { frozen: false })).toEqual([
      { project: "acme/a", board: "build", frozen: false },
      { project: "acme/b", board: "ideas", frozen: false },
      { project: "acme/a", board: "review", frozen: false },
    ]);
    expect(applyBoardSnapshot(boards, "acme/nope", "x", { frozen: true })).toEqual(boards);
    expect(applyBoardSnapshot(boards, "acme/b", "ideas", { frozen: "no" })).toEqual(boards);
    expect(applyBoardSnapshot(boards, "acme/b", "ideas", null)).toEqual(boards);
    expect(applyBoardSnapshot(null, "acme/a", "build", { frozen: true })).toEqual([]);
  });

  test("isBoardFrozen reads the matching entry and falls back to the snapshot flag", () => {
    expect(isBoardFrozen(boards, "acme/b", "ideas")).toBe(true);
    expect(isBoardFrozen(boards, "acme/a", "build")).toBe(false);
    expect(isBoardFrozen(boards, "acme/nope", "x", true)).toBe(true);
    expect(isBoardFrozen(boards, "acme/nope", "x")).toBe(false);
    expect(isBoardFrozen(null, "acme/a", "build", true)).toBe(true);
    expect(isBoardFrozen([{ project: "p", board: "b" }], "p", "b", true)).toBe(true);
  });

  test("boardpicker helpers tolerate missing or malformed snapshots and targets", () => {
    expect(boardTriggerModel(undefined, null)).toEqual({ label: "", status: "" });
    expect(freezeTargetForAction("freeze-board", null)).toBeNull();
    expect(freezeRequestBody(null)).toEqual({});
    expect(readyCardWaiting(null)).toBe(false);
    expect(boardStatus(undefined)).toEqual({ frozen: false, cue: "● Active" });
  });
});

describe("boardpicker freeze actions", () => {
  test("freezeActionFor and freezeTargetForAction map palette actions to targets", () => {
    expect(freezeActionFor("freeze-board")).toBe("freeze");
    expect(freezeActionFor("resume-board")).toBe("resume");
    expect(freezeActionFor("freeze-all-boards")).toBe("freeze");
    expect(freezeActionFor("resume-all-boards")).toBe("resume");
    expect(freezeActionFor("other")).toBeNull();
    expect(freezeTargetForAction("freeze-board", { project: "acme/a", board: "build" })).toEqual({ project: "acme/a", board: "build" });
    expect(freezeTargetForAction("resume-board", { project: "acme/a", board: "build" })).toEqual({ project: "acme/a", board: "build" });
    expect(freezeTargetForAction("freeze-board", { project: "", board: "build" })).toBeNull();
    expect(freezeTargetForAction("freeze-board", { project: "acme/a", board: "" })).toBeNull();
    expect(freezeTargetForAction("freeze-all-boards", { project: "acme/a", board: "build" })).toEqual({ all: true });
    expect(freezeTargetForAction("resume-all-boards")).toEqual({ all: true });
    expect(freezeTargetForAction("other", { project: "acme/a", board: "build" })).toBeNull();
  });

  test("freezeRequestBody sends project and board for one board and an empty object for all", () => {
    expect(freezeRequestBody({ project: "acme/a", board: "build" })).toEqual({ project: "acme/a", board: "build" });
    expect(freezeRequestBody({ all: true })).toEqual({});
    expect(freezeRequestBody({ project: "acme/a" })).toEqual({});
  });
});

describe("readyCardWaiting", () => {
  test("readyCardWaiting requires a ready card in an agent column on a frozen board", () => {
    expect(readyCardWaiting({ sub: "ready", columnAction: "agent", frozen: true })).toBe(true);
    expect(readyCardWaiting({ sub: "doing", columnAction: "agent", frozen: true })).toBe(false);
    expect(readyCardWaiting({ sub: "ready", columnAction: "human", frozen: true })).toBe(false);
    expect(readyCardWaiting({ sub: "ready", columnAction: "agent", frozen: false })).toBe(false);
    expect(readyCardWaiting({ sub: "ready", columnAction: "agent" })).toBe(false);
  });
});
