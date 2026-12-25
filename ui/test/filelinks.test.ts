import { describe, expect, test } from "bun:test";
import {
  boardFilePath,
  dirHref,
  dirPathFromHref,
  fileHref,
  filePathFromHref,
  linkifyPaths,
  linkifyProsePaths,
  pathLinkHTML,
  workspaceDir,
  workspacePath,
} from "../src/filelinks";

describe("filelinks", () => {
  test("accepts workspace-relative file paths and rejects absolute, scheme, traversal and non-file tokens", () => {
    for (const valid of [".ai-harness/prompts/plan.md", "internal/board/board.go", "docs/README.md"]) {
      expect(workspacePath(valid)).toBe(valid);
    }
    const invalid = [
      "/etc/passwd",
      "~/x.md",
      "https://example.com/a.md",
      "javascript:alert(1)",
      "../secrets.md",
      "a/../b.md",
      "repos/",
      "origin/main",
      "and/or",
      "2/3",
      "application/json",
      ".gitignore",
      "a//b.md",
      "",
      "a b/c.md",
      "a\\b.md",
      " a/b.md",
      "a/b.md ",
      "a/b\t.md",
      "a/./b.md",
      "a/b/",
    ];
    for (const bad of invalid) expect(workspacePath(bad)).toBeNull();
    expect(workspacePath(null as unknown as string)).toBeNull();
  });

  test("accepts root-level file paths and round-trips them through fileHref", () => {
    expect(workspacePath("README.md")).toBe("README.md");
    expect(fileHref("README.md")).toBe("#file/README.md");
    expect(filePathFromHref("#file/README.md")).toBe("README.md");
    expect(workspacePath("README")).toBeNull();
    expect(workspacePath(".gitignore")).toBeNull();
  });

  test("builds and parses encoded #dir/ hrefs and rejects traversal, absolute and malformed ones", () => {
    expect(workspaceDir("")).toBe("");
    expect(workspaceDir("runner")).toBe("runner");
    expect(workspaceDir("docs/api")).toBe("docs/api");
    for (const bad of ["docs/", "/docs", "~/docs", "https://x/y", "../x", "a/../b", "a//b", "a/./b", "a b", "a\\b", null] as unknown as string[]) {
      expect(workspaceDir(bad)).toBeNull();
    }
    expect(dirHref("")).toBe("#dir/");
    expect(dirHref("runner")).toBe("#dir/runner");
    expect(dirHref("docs/@scope/a+b")).toBe("#dir/docs/%40scope/a%2Bb");
    expect(dirHref("docs/")).toBeNull();
    expect(dirHref("../secrets")).toBeNull();
    expect(dirPathFromHref("#dir/")).toBe("");
    expect(dirPathFromHref("#dir/docs/%40scope/a%2Bb")).toBe("docs/@scope/a+b");
    expect(dirPathFromHref("#dir/..%2Fsecrets")).toBeNull();
    expect(dirPathFromHref("#dir/%2E%2E/x")).toBeNull();
    expect(dirPathFromHref("#dir/a/%2E%2E")).toBeNull();
    expect(dirPathFromHref("#dir/%E0%A4%A")).toBeNull();
    expect(dirPathFromHref("dir/x")).toBeNull();
    expect(dirPathFromHref("#file/README.md")).toBeNull();
    expect(dirPathFromHref(null as unknown as string)).toBeNull();
  });

  test("encodes each segment in the #file/ href and round-trips it", () => {
    expect(fileHref("ui/src/main.js")).toBe("#file/ui/src/main.js");
    const encoded = fileHref("docs/@scope/a+b.md");
    expect(encoded).toBe("#file/docs/%40scope/a%2Bb.md");
    expect(filePathFromHref(encoded!)).toBe("docs/@scope/a+b.md");
    expect(fileHref("../secrets.md")).toBeNull();
  });

  test("rejects malformed, traversal and non-file hrefs", () => {
    expect(filePathFromHref("#file/..%2Fsecrets")).toBeNull();
    expect(filePathFromHref("#file/a/%2E%2E/b.md")).toBeNull();
    expect(filePathFromHref("#file/%E0%A4%A")).toBeNull();
    expect(filePathFromHref("file/x.md")).toBeNull();
    expect(filePathFromHref("#card/x")).toBeNull();
    expect(filePathFromHref(null as unknown as string)).toBeNull();
  });

  test("escapes a path anchor label and title", () => {
    expect(pathLinkHTML("docs/ui-ux.md", '<script>"&</script>')).toBe(
      '<a class="ci-file-link" href="#file/docs/ui-ux.md" title="docs/ui-ux.md">&lt;script&gt;&quot;&amp;&lt;/script&gt;</a>',
    );
    expect(pathLinkHTML("docs/<x>.md")).toBeNull();
    expect(pathLinkHTML("../secrets.md")).toBeNull();
  });

  test("linkifies script paths in a run command and keeps the command plain", () => {
    const path = ".ai-harness/gates/task-graph.sh";
    expect(linkifyPaths(`bash ${path}`)).toBe(
      `bash <a class="ci-file-link" href="#file/${path}" title="${path}">${path}</a>`,
    );
    expect(linkifyPaths("go test ./...")).toBe("go test ./...");
    expect(linkifyPaths('echo "<x>" &')).toBe("echo &quot;&lt;x&gt;&quot; &amp;");
  });

  test("leaves URLs, ratios and trailing punctuation alone", () => {
    expect(linkifyPaths("https://example.com/a/b.md")).toBe("https://example.com/a/b.md");
    expect(linkifyPaths("and/or 2/3")).toBe("and/or 2/3");
    expect(linkifyPaths("Read .ai-harness/prompts/release.md.")).toBe(
      'Read <a class="ci-file-link" href="#file/.ai-harness/prompts/release.md" title=".ai-harness/prompts/release.md">.ai-harness/prompts/release.md</a>.',
    );
    expect(linkifyPaths("Check docs/ui-ux.md; then")).toBe(
      'Check <a class="ci-file-link" href="#file/docs/ui-ux.md" title="docs/ui-ux.md">docs/ui-ux.md</a>; then',
    );
  });

  test("skips fenced code, inline code, existing links and URLs in prose", () => {
    const fence = "```sh\ndocs/ui-ux.md\n```";
    const tilde = "~~~\ndocs/ui-ux.md\n~~~";
    const inline = "`docs/ui-ux.md`";
    const existing = "[docs](docs/ui-ux.md)";
    const url = "https://example.com/docs/ui-ux.md";
    const input = `${fence} ${tilde} ${inline} ${existing} ${url} docs/ui-ux.md`;
    expect(linkifyProsePaths(input)).toBe(
      `${fence} ${tilde} ${inline} ${existing} ${url} [docs/ui-ux.md](#file/docs/ui-ux.md)`,
    );
    expect(linkifyProsePaths("Read .ai-harness/prompts/release.md.")).toBe(
      "Read [.ai-harness/prompts/release.md](#file/.ai-harness/prompts/release.md).",
    );
  });

  test("derives the board definition path only from a plain board id", () => {
    expect(boardFilePath("build")).toBe(".ai-harness/boards/build.board.yaml");
    expect(boardFilePath("delivery-2")).toBe(".ai-harness/boards/delivery-2.board.yaml");
    for (const bad of ["", "a/b", "..", "a.b", "/build", null]) {
      expect(boardFilePath(bad as string)).toBeNull();
    }
  });
});
