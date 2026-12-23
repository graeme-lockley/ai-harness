import { describe, expect, test } from "bun:test";
import { matchAndSort, quickopenHTML, rank, walk } from "../src/quickopen.js";

describe("quickopen module", () => {
  test("rank follows textRank: filename prefix > path prefix > filename substring > path substring", () => {
    expect(rank("cmd/harness/main.go", "main")).toBe(0);
    expect(rank("cmd/harness/main.go", "cmd")).toBe(1);
    expect(rank("cmd/harness/main.go", "ain")).toBe(2);
    expect(rank("cmd/harness/main.go", "harn")).toBe(3);
    expect(rank("cmd/harness/main.go", "missing")).toBe(-1);
    expect(rank("cmd/harness/main.go", "")).toBe(0);
    expect(rank("", "abc")).toBe(-1);
  });

  test("matchAndSort ranks paths and breaks ties alphabetically", () => {
    const paths = [
      "pkg/alpha/main.go",
      "cmd/main.go",
      "src/domain/main.go",
      "cmd/other/test.go",
      null,
    ];

    const matched = matchAndSort(paths, "main");
    expect(matched).toEqual([
      "cmd/main.go",
      "pkg/alpha/main.go",
      "src/domain/main.go",
    ]);

    expect(matchAndSort(null, "q")).toEqual([]);
    expect(matchAndSort(["a", "b"], "")).toEqual(["a", "b"]);
  });

  test("walk traverses tree bounded by cap and skips .git and errors", async () => {
    const treeData = {
      "": [
        { name: "src", path: "src", kind: "dir" },
        { name: ".git", path: ".git", kind: "dir" },
        { name: "root.txt", path: "root.txt", kind: "file" },
      ],
      src: [
        { name: "a.js", path: "src/a.js", kind: "file" },
        { name: "b.js", path: "src/b.js", kind: "file" },
        { name: "sub", path: "src/sub", kind: "dir" },
      ],
      "src/sub": [
        { name: "c.js", path: "src/sub/c.js", kind: "file" },
      ],
    };

    const treeFn = async (p) => {
      if (p === "error") throw new Error("network error");
      return treeData[p] || [];
    };

    const files = await walk(treeFn, 10);
    expect(files).toEqual(["root.txt", "src/a.js", "src/b.js", "src/sub/c.js"]);

    // Test cap limit
    const capped = await walk(treeFn, 2);
    expect(capped.length).toBe(2);

    // Invalid parameters
    expect(await walk(null)).toEqual([]);
    expect(await walk(treeFn, 0)).toEqual([]);

    // Queue encountering error or non-array
    const failingTreeFn = async (p) => {
      if (p === "") return [{ name: "bad", path: "error", kind: "dir" }, { name: "junk", path: "junk", kind: "dir" }];
      if (p === "error") throw new Error("boom");
      if (p === "junk") return null;
      return [];
    };
    const failWalk = await walk(failingTreeFn, 10);
    expect(failWalk).toEqual([]);
  });

  test("quickopenHTML renders empty state and list items with active marker and directories", () => {
    expect(quickopenHTML([])).toContain("No matching files");
    expect(quickopenHTML(null)).toContain("No matching files");

    const html = quickopenHTML(["src/app.js", "README.md"], 0);
    expect(html).toContain('class="quickopen-row active" data-path="src/app.js"');
    expect(html).toContain('<span class="quickopen-name">app.js</span>');
    expect(html).toContain('<span class="quickopen-dir">src</span>');
    expect(html).toContain('class="quickopen-row" data-path="README.md"');
    expect(html).toContain('<span class="quickopen-name">README.md</span>');
  });
});
