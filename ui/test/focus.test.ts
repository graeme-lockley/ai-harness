import { describe, expect, test } from "bun:test";
import { boardCards, columnOrder, moveColumn, moveFocus } from "../src/focus";

const ref = (id: string, title = id) => ({ id, title });
const board = {
  columns: [
    {
      id: "plan",
      ready: [ref("p1")],
      doing: [ref("p2"), ref("p3")],
      done: [ref("p4")],
      published: [ref("p5")],
    },
    { id: "build", ready: [ref("b1")], doing: [], done: [], published: [] },
  ],
  draft: [ref("d1")],
  closed: [ref("c1")],
  stranded: [ref("s1")],
};

describe("boardCards", () => {
  test("walks draft, each pipeline column's sub-columns and stranded, never closed", () => {
    expect(boardCards(board).map((c) => c.id)).toEqual([
      "d1",
      "p1",
      "p2",
      "p3",
      "p4",
      "p5",
      "b1",
      "s1",
    ]);
    expect(boardCards(board).some((c) => c.column === "closed")).toBe(false);
    expect(boardCards(board)[2]).toEqual({ id: "p2", title: "p2", column: "plan", sub_column: "doing" });
    expect(boardCards(board)[0]).toEqual({ id: "d1", title: "d1", column: "draft", sub_column: null });
    expect(boardCards({})).toEqual([]);
    expect(boardCards(undefined as unknown as Record<string, unknown>)).toEqual([]);
  });

  test("a board whose only card is closed yields a list without it", () => {
    expect(boardCards({ closed: [ref("c1")] })).toEqual([]);
  });
});

describe("columnOrder and moveColumn", () => {
  test("only pipeline columns are column hops, clamped at both ends", () => {
    expect(columnOrder(board)).toEqual(["plan", "build"]);
    expect(columnOrder({})).toEqual([]);
    expect(moveColumn(board, "plan", -1)).toBe("plan");
    expect(moveColumn(board, "plan", 1)).toBe("build");
    expect(moveColumn(board, "build", 1)).toBe("build");
    expect(moveColumn(board, "build", -1)).toBe("plan");
  });

  test("a holding column enters from the appropriate end and an empty board is identity", () => {
    expect(moveColumn(board, "draft", 1)).toBe("plan");
    expect(moveColumn(board, "closed", -1)).toBe("build");
    expect(moveColumn({}, "draft", 1)).toBe("draft");
  });
});

describe("moveFocus", () => {
  test("moves within the cursor's column and clamps at both ends", () => {
    const cards = boardCards(board);
    expect(moveFocus(cards, { column: "plan", cardId: "p2" }, 1)).toEqual({ column: "plan", cardId: "p3" });
    expect(moveFocus(cards, { column: "plan", cardId: "p2" }, -1)).toEqual({ column: "plan", cardId: "p1" });
    expect(moveFocus(cards, { column: "plan", cardId: "p1" }, -1)).toEqual({ column: "plan", cardId: "p1" });
    expect(moveFocus(cards, { column: "plan", cardId: "p5" }, 1)).toEqual({ column: "plan", cardId: "p5" });
  });

  test("starting from no card picks an end of the column", () => {
    const cards = boardCards(board);
    expect(moveFocus(cards, { column: "build", cardId: null }, 1)).toEqual({ column: "build", cardId: "b1" });
    expect(moveFocus(cards, { column: "build", cardId: null }, -1)).toEqual({ column: "build", cardId: "b1" });
    expect(moveFocus(cards, { column: "draft", cardId: null }, 1)).toEqual({ column: "draft", cardId: "d1" });
  });

  test("an empty board or empty column yields the identity cursor", () => {
    expect(moveFocus([], { column: "plan", cardId: null }, 1)).toEqual({ column: "plan", cardId: null });
    expect(moveFocus(undefined as unknown as unknown[], { column: "plan", cardId: "x" }, -1)).toEqual({
      column: "plan",
      cardId: "x",
    });
    expect(moveFocus(boardCards(board), { column: "build", cardId: null }, 1).column).toBe("build");
  });
});
