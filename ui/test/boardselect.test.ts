import { describe, expect, test } from "bun:test";
import {
  BOARD_SELECT_ARROW_PX,
  BOARD_SELECT_MIN_PX,
  BOARD_SELECT_STATUS_PX,
  boardOptionLabel,
  boardSelectLabels,
  boardSelectWidth,
} from "../src/boardselect";

describe("board selector model", () => {
  test("boardOptionLabel formats project and board as the selector label", () => {
    expect(boardOptionLabel({ project: "graeme-lockley/ai-harness", board: "build" })).toBe(
      "graeme-lockley/ai-harness · build",
    );
    expect(BOARD_SELECT_MIN_PX).toBe(120);
    expect(BOARD_SELECT_ARROW_PX).toBe(24);
    expect(BOARD_SELECT_STATUS_PX).toBe(72);
  });

  test("boardSelectLabels returns the placeholder first and then each board label", () => {
    expect(
      boardSelectLabels(
        [
          { project: "acme/a", board: "build" },
          { project: "acme/b", board: "ideas" },
        ],
        "No boards served for acme/a.",
      ),
    ).toEqual([
      "No boards served for acme/a.",
      "acme/a · build",
      "acme/b · ideas",
    ]);
    expect(
      boardSelectLabels([
        { project: "acme/a", board: "build" },
        { project: "acme/b", board: "ideas" },
      ]),
    ).toEqual(["acme/a · build", "acme/b · ideas"]);
  });

  test("boardSelectLabels handles an empty or missing board list with and without a placeholder", () => {
    expect(boardSelectLabels([], "No boards served for acme/a.")).toEqual([
      "No boards served for acme/a.",
    ]);
    expect(boardSelectLabels([])).toEqual([]);
    expect(boardSelectLabels(null, "Empty")).toEqual(["Empty"]);
    expect(boardSelectLabels(null)).toEqual([]);
  });

  test("boardSelectWidth chooses the widest positive finite label plus chrome and honours the minimum", () => {
    expect(boardSelectWidth({ widths: [90, 243.2, 180], chrome: 40, min: BOARD_SELECT_MIN_PX })).toBe(284);
    expect(boardSelectWidth({ widths: [80, 92], chrome: 40, min: BOARD_SELECT_MIN_PX })).toBe(160);
    expect(boardSelectWidth({ widths: [200], chrome: 36 })).toBe(236);
    expect(boardSelectWidth()).toBe(0);
  });

  test("boardSelectWidth ignores zero, negative and non-finite widths and falls back to the minimum", () => {
    expect(boardSelectWidth({ widths: [0, -10, NaN, Infinity, -Infinity], chrome: 40, min: 120 })).toBe(160);
    expect(boardSelectWidth({ widths: [0, -1, NaN], chrome: 0, min: 120 })).toBe(120);
    expect(boardSelectWidth({ widths: [NaN, Infinity], chrome: 40 })).toBe(40);
    expect(boardSelectWidth({ widths: [0], min: 120 })).toBe(120);
  });
});
