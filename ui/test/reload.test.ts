import { describe, expect, test } from "bun:test";
import { boardSelectLabels } from "../src/boardselect";
import { boardOptionsHTML, chooseReloadBoard, replaceProjectBoards } from "../src/reload";

describe("reload model", () => {
  test("replaceProjectBoards replaces only the named project's entries", () => {
    const boards = [
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "build" },
      { project: "acme/a", board: "ideas" },
      { project: "acme/b", board: "ideas" },
    ];
    expect(replaceProjectBoards(boards, "acme/a", ["review", "build"])).toEqual([
      { project: "acme/a", board: "review" },
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "build" },
      { project: "acme/b", board: "ideas" },
    ]);
    expect(replaceProjectBoards(boards, "acme/b", ["review"])).toEqual([
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "review" },
      { project: "acme/a", board: "ideas" },
    ]);
    expect(replaceProjectBoards(boards, "acme/c", ["build"])).toEqual([
      ...boards,
      { project: "acme/c", board: "build" },
    ]);
    expect(replaceProjectBoards(boards, "acme/a", [])).toEqual([
      { project: "acme/b", board: "build" },
      { project: "acme/b", board: "ideas" },
    ]);
    expect(boards).toHaveLength(4);
    expect(replaceProjectBoards(null, "acme/a", ["build"])).toEqual([{ project: "acme/a", board: "build" }]);
  });

  test("chooseReloadBoard keeps the current board, then saved or first within the project", () => {
    const boards = [
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "build" },
      { project: "acme/a", board: "review" },
    ];
    expect(chooseReloadBoard(boards, { project: "acme/a", board: "build", saved: "acme/a/review" })).toEqual({
      project: "acme/a",
      board: "build",
    });
    expect(chooseReloadBoard(boards, { project: "acme/a", board: "gone", saved: "acme/a/review" })).toEqual({
      project: "acme/a",
      board: "review",
    });
    expect(chooseReloadBoard(boards, { project: "acme/a", board: "gone", saved: "acme/b/build" })).toEqual({
      project: "acme/a",
      board: "build",
    });
    expect(chooseReloadBoard(boards, { project: "acme/a", board: "gone" })).toEqual({
      project: "acme/a",
      board: "build",
    });
    expect(chooseReloadBoard(boards, { project: "acme/c", board: "build", saved: "acme/c/build" })).toBeNull();
    expect(chooseReloadBoard(null, { project: "acme/a", board: "build" })).toBeNull();
    expect(chooseReloadBoard(boards)).toBeNull();
  });

  test("boardOptionsHTML renders board options and an optional placeholder", () => {
    expect(
      boardOptionsHTML([
        { project: "acme/a", board: "build" },
        { project: "acme/<b>", board: "ideas" },
      ]),
    ).toBe(
      '<option value="0">acme/a · build</option><option value="1">acme/&lt;b&gt; · ideas</option>',
    );
    expect(boardOptionsHTML([], "No boards served")).toBe(
      '<option value="" disabled selected>No boards served</option>',
    );
    expect(boardOptionsHTML(null, "Empty")).toBe('<option value="" disabled selected>Empty</option>');
  });

  test("boardOptionsHTML emits the same labels as boardSelectLabels for boards and a placeholder", () => {
    const boards = [
      { project: "graeme-lockley/ai-harness", board: "build" },
      { project: "acme/<b>", board: "ideas & more" },
    ];
    const optionLabels = (html: string) =>
      [...html.matchAll(/<option[^>]*>([\s\S]*?)<\/option>/g)].map((m) =>
        m[1].replace(/&lt;/g, "<").replace(/&gt;/g, ">").replace(/&amp;/g, "&"),
      );
    expect(optionLabels(boardOptionsHTML(boards))).toEqual(boardSelectLabels(boards));
    expect(optionLabels(boardOptionsHTML(boards, "No boards served for acme/a."))).toEqual(
      boardSelectLabels(boards, "No boards served for acme/a."),
    );
    expect(optionLabels(boardOptionsHTML([], "No boards served."))).toEqual(
      boardSelectLabels([], "No boards served."),
    );
  });
});
