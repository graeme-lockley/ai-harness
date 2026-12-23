import { describe, expect, test } from "bun:test";
import { ACTION_ICON, SUB_ICON, actionMark, columnEmpty, displayName, fill, gateSummary, occupancy, wipText } from "../src/column";
import { icon } from "../src/icons";

const card = (id: string) => ({ id, title: id });

describe("column vocabulary", () => {
  test("displayName maps ids to display names", () => {
    expect(displayName("build")).toBe("Build");
    expect(displayName("menard-lang")).toBe("Menard Lang");
    expect(displayName("review_2")).toBe("Review 2");
    expect(displayName(undefined)).toBe("");
  });

  test("occupancy sums the four sub-columns", () => {
    const col = {
      ready: [card("a"), card("b")],
      doing: [card("c")],
      done: [],
      published: [card("d"), card("e")],
    };
    expect(occupancy(col)).toBe(5);
    expect(occupancy({ ready: [card("a")] })).toBe(1);
  });

  test("columnEmpty is true only when all four sub-columns are empty", () => {
    const empty = { ready: [], doing: [], done: [], published: [] };
    expect(columnEmpty(empty)).toBe(true);
    expect(columnEmpty({ ready: [card("a")] })).toBe(false);
    expect(columnEmpty({ published: [card("b")] })).toBe(false);
    expect(columnEmpty({})).toBe(true);
  });

  test("wipText prints a fraction and ∞ for unlimited", () => {
    const col = { wip: 3, ready: [card("a")], doing: [], done: [], published: [] };
    expect(wipText(col)).toBe("1 / 3");
    expect(wipText({ ...col, wip: null })).toBe("1 / ∞");
    expect(wipText({ ...col, wip: 0 })).toBe("1 / ∞");
  });

  test("fill is null without a limit and clamps at 100%", () => {
    const cards = [card("a"), card("b"), card("c")];
    expect(fill({ wip: null, ready: cards })).toBeNull();
    expect(fill({ wip: 0, ready: cards })).toBeNull();
    expect(fill({ wip: 3, ready: cards.slice(0, 2) })).toBe(67);
    expect(fill({ wip: 2, ready: cards })).toBe(100);
  });

  test("actionMark picks an icon per action type and nothing when absent", () => {
    expect(ACTION_ICON).toEqual({ agent: "sparkles", human: "hand", command: "terminal" });
    for (const action of ["agent", "human", "command"]) {
      const html = actionMark({ action });
      expect(html).toContain(`class="cact" aria-label="${action}"`);
      expect(html).toContain(icon(ACTION_ICON[action as keyof typeof ACTION_ICON]));
    }
    expect(actionMark({})).toBe("");
    expect(actionMark({ action: "robot" })).toBe("");
  });

  test("SUB_ICON names the state icon for each sub-column", () => {
    expect(SUB_ICON).toEqual({ ready: "circle", doing: "circle-dot", done: "check", published: "upload" });
  });

  test("gateSummary counts gates and says no gates when the list is empty", () => {
    expect(gateSummary({ gates: ["go", "ui-test"] })).toBe("gates 2: go, ui-test");
    expect(gateSummary({ gates: [] })).toBe("no gates");
    expect(gateSummary({})).toBe("no gates");
  });
});
