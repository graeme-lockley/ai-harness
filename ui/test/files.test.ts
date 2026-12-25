import { describe, expect, test } from "bun:test";
import {
  changesHTML,
  defaultChangesState,
  defaultTreeState,
  expandDir,
  filesBodyHTML,
  filesShellHTML,
  filtered,
  gitMark,
  setChildren,
  setLoading,
  toggleExpand,
  treeHTML,
  treeNodes,
} from "../src/files.js";

describe("files tree and marks", () => {
  test("gitMark maps porcelain codes to classes and labels", () => {
    expect(gitMark("??")).toEqual({ code: "??", label: "untracked", markClass: "git-untracked" });
    expect(gitMark("? ")).toEqual({ code: "??", label: "untracked", markClass: "git-untracked" });
    expect(gitMark("M ")).toEqual({ code: "M", label: "modified", markClass: "git-modified" });
    expect(gitMark(" M")).toEqual({ code: "M", label: "modified", markClass: "git-modified" });
    expect(gitMark("MM")).toEqual({ code: "M", label: "modified", markClass: "git-modified" });
    expect(gitMark("A ")).toEqual({ code: "A", label: "added", markClass: "git-added" });
    expect(gitMark("D ")).toEqual({ code: "D", label: "deleted", markClass: "git-deleted" });
    expect(gitMark("R ")).toEqual({ code: "R", label: "renamed", markClass: "git-renamed" });
    expect(gitMark("")).toBeNull();
    expect(gitMark(null)).toBeNull();
    expect(gitMark("XY")).toEqual({ code: "XY", label: "changed", markClass: "git-modified" });
    expect(gitMark(" ")).toEqual({ code: "?", label: "changed", markClass: "git-modified" });
  });

  test("treeNodes drops .git and sorts dirs first then by name", () => {
    const raw = [
      { name: "z.js", path: "z.js", kind: "file" },
      { name: ".git", path: ".git", kind: "dir" },
      { name: "sub", path: "sub", kind: "dir" },
      { name: "a.js", path: "a.js", kind: "file" },
      { name: "beta", path: "beta", kind: "dir" },
      { name: "git-file", path: ".git/HEAD", kind: "file" },
      null,
    ];
    const sorted = treeNodes(raw);
    expect(sorted.map((e) => e.name)).toEqual(["beta", "sub", "a.js", "z.js"]);
    expect(treeNodes(null)).toEqual([]);
  });

  test("filtered filters nodes by path or name", () => {
    const nodes = [
      { name: "main.go", path: "cmd/main.go" },
      { name: "app.js", path: "src/app.js" },
      { name: "README.md", path: "README.md" },
      null,
    ];
    expect(filtered(nodes, "")).toBe(nodes);
    expect(filtered(nodes, "   ")).toBe(nodes);
    expect(filtered(nodes, "app").map((n) => n.name)).toEqual(["app.js"]);
    expect(filtered(nodes, "cmd").map((n) => n.name)).toEqual(["main.go"]);
    expect(filtered(null, "q")).toEqual([]);
    expect(filtered([{ name: "" }], "q")).toEqual([]);
  });

  test("toggleExpand, setChildren and setLoading update tree state", () => {
    let state = defaultTreeState();
    expect(state.expanded["src"]).toBeUndefined();

    state = toggleExpand(state, "src");
    expect(state.expanded["src"]).toBe(true);
    state = toggleExpand(state, "src");
    expect(state.expanded["src"]).toBe(false);

    state = setLoading(state, "src", true);
    expect(state.loading["src"]).toBe(true);

    state = setChildren(state, "src", [{ name: "index.ts", path: "src/index.ts", kind: "file" }]);
    expect(state.loading["src"]).toBe(false);
    expect(state.children["src"].length).toBe(1);
    expect(state.children["src"][0].name).toBe("index.ts");
  });

  test("treeHTML renders empty state and populated rows with nesting and marks", () => {
    let state = defaultTreeState();
    expect(treeHTML(state, "")).toContain("No files");
    expect(treeHTML(state, "", 0, "filter")).toContain("No matching files");
    expect(treeHTML(state, "sub", 1)).toBe("");

    state = setChildren(state, "", [
      { name: "dir", path: "dir", kind: "dir", git: " M" },
      { name: "file.txt", path: "file.txt", kind: "file", git: "??", ignored: false },
      { name: "link", path: "link", kind: "symlink", git: "", ignored: true },
    ]);
    state = toggleExpand(state, "dir");
    state = setChildren(state, "dir", [
      { name: "child.txt", path: "dir/child.txt", kind: "file", git: "" },
    ]);
    state = setLoading(state, "dir", true);

    const html = treeHTML(state, "");
    expect(html).toContain('data-path="dir"');
    expect(html).toContain('data-kind="dir"');
    expect(html).toContain("git-modified");
    expect(html).toContain("git-untracked");
    expect(html).toContain("tree-ignored");
    expect(html).toContain("tree-symlink");
    expect(html).toContain("spinner"); // dir is loading
    expect(html).toContain('data-path="dir/child.txt"');

    // With query, renders flat without recursion
    const filteredHtml = treeHTML(state, "", 0, "file");
    expect(filteredHtml).toContain("file.txt");
  });
});

describe("changes view", () => {
  test("changesHTML renders empty state when no entries", () => {
    expect(changesHTML(defaultChangesState())).toContain("No uncommitted changes");
    expect(changesHTML({ entries: [] })).toContain("No uncommitted changes");
  });

  test("changesHTML renders entries with git badges, renamed label, loading and diff content", () => {
    const changes = {
      entries: [
        { path: "src/a.ts", codes: "M ", renamed_from: "" },
        { path: "src/b.ts", codes: "R ", renamed_from: "src/old-b.ts" },
        { path: "src/c.ts", codes: "??", renamed_from: "" },
        { path: "src/clean.ts", codes: "", renamed_from: "" },
      ],
      diffs: {
        "src/a.ts": { content: "diff content here", truncated: true },
        "src/b.ts": { content: "", truncated: false },
      },
      loading: {
        "src/c.ts": true,
      },
    };

    const html = changesHTML(changes);
    expect(html).toContain("src/a.ts");
    expect(html).toContain("git-modified");
    expect(html).toContain("diff content here");
    expect(html).toContain("Diff truncated at 1 MiB");

    expect(html).toContain("(renamed from src/old-b.ts)");
    expect(html).toContain("git-renamed");
    expect(html).toContain("(empty)");

    expect(html).toContain("Loading diff…");
    expect(html).toContain('<span class="change-path" data-path="src/a.ts">');
  });
});

describe("Files tab frame", () => {
  test("the shell carries the view toggle, quick open, the filter and an empty body", () => {
    const html = filesShellHTML();
    expect(html).toContain('class="files-toggle-btn" data-view="tree"');
    expect(html).toContain('class="files-toggle-btn" data-view="changes"');
    expect(html).toContain('class="files-quickopen-btn ghost"');
    expect(html).toContain('class="files-filter-input"');
    expect(html).toContain('<div class="files-body"></div>');
  });

  test("the body shows the filtered root tree, or the Changes list", () => {
    const tree = setChildren(defaultTreeState(), "", [
      { name: "go.mod", path: "go.mod", kind: "file", git: "", ignored: false },
      { name: "main.go", path: "main.go", kind: "file", git: "", ignored: false },
    ]);
    const shown = filesBodyHTML({ tree, query: "mod" });
    expect(shown).toStartWith('<div class="files-tree"><div class="tree-node tree-file"');
    expect(shown).toContain("go.mod");
    expect(shown).not.toContain("main.go");
    expect(filesBodyHTML()).toContain("No files");
    expect(filesBodyHTML({ view: "changes" })).toBe(`<div class="changes-view">${changesHTML(defaultChangesState())}</div>`);
  });
});

describe("expandDir", () => {
  test("marks a directory expanded without toggling or touching children", () => {
    const children = { docs: [{ name: "a.md", path: "docs/a.md", kind: "file" }] };
    const base = { ...defaultTreeState(), children };
    const expanded = expandDir(base, "docs");
    expect(expanded.expanded.docs).toBe(true);
    expect(expanded.children).toBe(children);
    expect(expanded.loading).toBe(base.loading);
    expect(expandDir(expanded, "docs").expanded.docs).toBe(true);
    expect(base.expanded.docs).toBeUndefined();
    expect(expandDir(undefined, "docs").expanded.docs).toBe(true);
  });
});
