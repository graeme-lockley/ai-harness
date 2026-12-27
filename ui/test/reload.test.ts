import { describe, expect, test } from "bun:test";
import { chooseReloadBoard, replaceProjectBoards } from "../src/reload";

describe("reload model", () => {
  test("replaceProjectBoards replaces only the named project's entries", () => {
    const boards = [
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "build" },
      { project: "acme/a", board: "ideas" },
      { project: "acme/b", board: "ideas" },
    ];
    expect(replaceProjectBoards(boards, "acme/a", ["review", "build"])).toEqual([
      { project: "acme/a", board: "review", frozen: true },
      { project: "acme/a", board: "build", frozen: true },
      { project: "acme/b", board: "build" },
      { project: "acme/b", board: "ideas" },
    ]);
    expect(replaceProjectBoards(boards, "acme/b", ["review"])).toEqual([
      { project: "acme/a", board: "build" },
      { project: "acme/b", board: "review", frozen: true },
      { project: "acme/a", board: "ideas" },
    ]);
    expect(replaceProjectBoards(boards, "acme/c", ["build"])).toEqual([
      ...boards,
      { project: "acme/c", board: "build", frozen: true },
    ]);
    expect(replaceProjectBoards(boards, "acme/a", [])).toEqual([
      { project: "acme/b", board: "build" },
      { project: "acme/b", board: "ideas" },
    ]);
    expect(boards).toHaveLength(4);
    expect(replaceProjectBoards(null, "acme/a", ["build"])).toEqual([{ project: "acme/a", board: "build", frozen: true }]);
  });

  test("replaceProjectBoards preserves frozen flags and defaults new string board ids to frozen", () => {
    expect(replaceProjectBoards([], "acme/a", [{ id: "build", frozen: false }, { id: "review", frozen: true }, { id: "ideas" }, null])).toEqual([
      { project: "acme/a", board: "build", frozen: false },
      { project: "acme/a", board: "review", frozen: true },
      { project: "acme/a", board: "ideas", frozen: true },
      { project: "acme/a", board: "", frozen: true },
    ]);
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

});
