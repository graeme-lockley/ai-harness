import { describe, expect, test } from "bun:test";
import {
  defaultTabState,
  extOf,
  fileTabHTML,
  isPDF,
  isRasterImage,
  languageFor,
  modeFor,
  tabReduce,
} from "../src/filetab.js";

describe("file tab modes and helpers", () => {
  test("extOf extracts extension correctly", () => {
    expect(extOf("foo.js")).toBe("js");
    expect(extOf("path/to/file.d.ts")).toBe("ts");
    expect(extOf("README")).toBe("");
    expect(extOf(".gitignore")).toBe("");
    expect(extOf("")).toBe("");
  });

  test("isRasterImage detects raster image formats", () => {
    expect(isRasterImage("photo.png")).toBe(true);
    expect(isRasterImage("photo.JPG")).toBe(true);
    expect(isRasterImage("icon.ico")).toBe(true);
    expect(isRasterImage("logo.svg")).toBe(false);
    expect(isRasterImage("script.js")).toBe(false);
  });

  test("isPDF detects PDF extensions case-insensitively", () => {
    expect(isPDF("scan.pdf")).toBe(true);
    expect(isPDF("SCAN.PDF")).toBe(true);
    expect(isPDF("a/b.pdf")).toBe(true);
    expect(isPDF("logo.svg")).toBe(false);
    expect(isPDF("notes.pdf.txt")).toBe(false);
  });

  test("languageFor maps common programming language extensions", () => {
    expect(languageFor("js")).toBe("javascript");
    expect(languageFor("ts")).toBe("typescript");
    expect(languageFor("py")).toBe("python");
    expect(languageFor("go")).toBe("go");
    expect(languageFor("rs")).toBe("rust");
    expect(languageFor("sh")).toBe("shell");
    expect(languageFor("yaml")).toBe("yaml");
    expect(languageFor("json")).toBe("json");
    expect(languageFor("jsonl")).toBe("json");
    expect(languageFor("md")).toBe("markdown");
    expect(languageFor("html")).toBe("html");
    expect(languageFor("css")).toBe("css");
    expect(languageFor("sql")).toBe("sql");
    expect(languageFor("toml")).toBe("toml");
    expect(languageFor("c")).toBe("c");
    expect(languageFor("h")).toBe("c");
    expect(languageFor("unknown")).toBe("plaintext");
  });

  test("modeFor picks mode based on file properties and user selection", () => {
    // Binary files
    expect(modeFor({ path: "img.png", binary: true })).toBe("image");
    expect(modeFor({ path: "app.wasm", binary: true })).toBe("binary");
    expect(modeFor({ path: "scan.pdf", binary: true })).toBe("pdf");
    expect(modeFor({ path: "SCAN.PDF", binary: true })).toBe("pdf");
    expect(modeFor({ path: "scan.pdf", binary: false })).toBe("formatted");

    // Text files
    expect(modeFor({ path: "README.md", binary: false })).toBe("formatted");
    expect(modeFor({ path: "main.go", binary: false })).toBe("formatted");

    // Explicit user modes
    expect(modeFor({ path: "main.go" }, { userMode: "raw" })).toBe("raw");
    expect(modeFor({ path: "main.go" }, { userMode: "edit" })).toBe("edit");
    expect(modeFor({ path: "main.go", truncated: true }, { userMode: "edit" })).toBe("raw");
    expect(modeFor({ path: "main.go" }, { userMode: "formatted" })).toBe("formatted");
    expect(modeFor({ path: "main.go" }, { userMode: "diff", dirty: true })).toBe("diff");
    expect(modeFor({ path: "main.go" }, { userMode: "diff", dirty: false })).toBe("formatted");
  });
});

describe("file tab state machine (tabReduce)", () => {
  test("open action initializes file, baseVersion, and resets flags", () => {
    const f = { path: "a.txt", version: "v1", content: "hello" };
    const s = tabReduce(defaultTabState("a.txt"), { type: "open", file: f });
    expect(s.file).toEqual(f);
    expect(s.baseVersion).toBe("v1");
    expect(s.editText).toBe("hello");
    expect(s.dirty).toBe(false);
    expect(s.stale).toBe(false);
  });

  test("open handles empty file action", () => {
    const s = tabReduce(defaultTabState("a.txt"), { type: "open" });
    expect(s.file).toEqual({});
    expect(s.baseVersion).toBe("");
  });

  test("edited updates editText and flags dirty when differing from original", () => {
    const f = { path: "a.txt", version: "v1", content: "hello" };
    let s = tabReduce(defaultTabState("a.txt"), { type: "open", file: f });

    s = tabReduce(s, { type: "edited", text: "hello world" });
    expect(s.dirty).toBe(true);
    expect(s.editText).toBe("hello world");

    // Reverting text back to original resets dirty
    s = tabReduce(s, { type: "edited", text: "hello" });
    expect(s.dirty).toBe(false);

    // Editing from initial empty state
    const emptyState = tabReduce(defaultTabState(), { type: "edited", text: "hi" });
    expect(emptyState.dirty).toBe(true);
  });

  test("saved updates baseVersion, file version, content, and resets dirty/stale", () => {
    const f = { path: "a.txt", version: "v1", content: "hello" };
    let s = tabReduce(defaultTabState("a.txt"), { type: "open", file: f });
    s = tabReduce(s, { type: "edited", text: "hello world" });
    expect(s.dirty).toBe(true);

    s = tabReduce(s, { type: "saved", version: "v2" });
    expect(s.dirty).toBe(false);
    expect(s.baseVersion).toBe("v2");
    expect(s.file.version).toBe("v2");
    expect(s.file.content).toBe("hello world");

    // saved without prior file
    const unsaved = tabReduce(defaultTabState(), { type: "saved", version: "vX" });
    expect(unsaved.file).toBeNull();
  });

  test("stale marks state as stale", () => {
    let s = defaultTabState("a.txt");
    s = tabReduce(s, { type: "stale" });
    expect(s.stale).toBe(true);
  });

  test("status-changed is a pass-through signal", () => {
    const s = defaultTabState("a.txt");
    expect(tabReduce(s, { type: "status-changed" })).toEqual(s);
  });

  test("version-fetched updates clean tab silently and marks dirty tab stale", () => {
    const f1 = { path: "a.txt", version: "v1", content: "hello" };
    const f2 = { path: "a.txt", version: "v2", content: "hello from disk" };

    // Clean tab reloads
    let s = tabReduce(defaultTabState("a.txt"), { type: "open", file: f1 });
    s = tabReduce(s, { type: "version-fetched", file: f2 });
    expect(s.file).toEqual(f2);
    expect(s.baseVersion).toBe("v2");
    expect(s.editText).toBe("hello from disk");
    expect(s.stale).toBe(false);

    // Dirty tab becomes stale if versions differ
    s = tabReduce(s, { type: "edited", text: "user modification" });
    expect(s.dirty).toBe(true);
    const f3 = { path: "a.txt", version: "v3", content: "third disk edit" };
    s = tabReduce(s, { type: "version-fetched", file: f3 });
    expect(s.stale).toBe(true);
    expect(s.editText).toBe("user modification");

    // version-fetched with same version on dirty tab does not mark stale
    let sSame = tabReduce(defaultTabState("a.txt"), { type: "open", file: f1 });
    sSame = tabReduce(sSame, { type: "edited", text: "dirty" });
    sSame = tabReduce(sSame, { type: "version-fetched", file: f1 });
    expect(sSame.stale).toBe(false);

    // version-fetched without file
    expect(tabReduce(s, { type: "version-fetched" })).toBe(s);
  });

  test("reload discards user edits and resets stale/dirty", () => {
    const f = { path: "a.txt", version: "v1", content: "hello" };
    let s = tabReduce(defaultTabState("a.txt"), { type: "open", file: f });
    s = tabReduce(s, { type: "edited", text: "user modification" });
    s = tabReduce(s, { type: "stale" });
    expect(s.dirty).toBe(true);
    expect(s.stale).toBe(true);

    s = tabReduce(s, { type: "reload" });
    expect(s.dirty).toBe(false);
    expect(s.stale).toBe(false);
    expect(s.editText).toBe("hello");

    // reload with explicit disk file
    const f2 = { path: "a.txt", version: "v2", content: "reloaded" };
    s = tabReduce(s, { type: "reload", file: f2 });
    expect(s.file).toEqual(f2);
    expect(s.editText).toBe("reloaded");
    expect(s.baseVersion).toBe("v2");

    // reload without file
    const emptyReload = tabReduce(defaultTabState(), { type: "reload" });
    expect(emptyReload.file).toBeNull();
    expect(emptyReload.editText).toBe("");
  });

  test("compare switches to diff mode and stores diff", () => {
    let s = defaultTabState("a.txt");
    s = tabReduce(s, { type: "compare", diff: "--- disk\n+++ mine" });
    expect(s.userMode).toBe("diff");
    expect(s.diffText).toBe("--- disk\n+++ mine");
  });

  test("set-mode switches mode", () => {
    let s = defaultTabState("a.txt");
    s = tabReduce(s, { type: "set-mode", mode: "raw" });
    expect(s.userMode).toBe("raw");

    s = tabReduce(s, { type: "set-mode" });
    expect(s.userMode).toBeNull();
  });

  test("unknown action returns state unchanged", () => {
    const s = defaultTabState("a.txt");
    expect(tabReduce(s, { type: "other" })).toBe(s);
  });
});

describe("fileTabHTML", () => {
  test("renders empty placeholder when file is null", () => {
    expect(fileTabHTML(defaultTabState())).toContain("No file loaded");
  });

  test("renders image view for raster image", () => {
    const s = {
      ...defaultTabState("logo.png"),
      file: { path: "logo.png", size: 100, binary: true },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('class="filetab-image-view"');
    expect(html).toContain('src="/api/session/file?project=owner%2Frepo&amp;board=build&amp;path=logo.png&amp;raw=1"');
  });

  test("renders PDF document view for binary PDF", () => {
    const s = {
      ...defaultTabState("scan.pdf"),
      file: { path: "scan.pdf", size: 4096, binary: true },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('class="filetab-pdf-view"');
    expect(html).toContain('class="filetab-pdf-frame"');
    expect(html).toContain('src="/api/session/file?project=owner%2Frepo&amp;board=build&amp;path=scan.pdf&amp;raw=1"');
    expect(html).toContain('title="scan.pdf"');
    expect(html).not.toContain("filetab-mode-btn");
  });

  test("degrades on empty or truncated PDF without throwing", () => {
    const empty = {
      ...defaultTabState("empty.pdf"),
      file: { path: "empty.pdf", size: 0, binary: false, content: "" },
    };
    const emptyHtml = fileTabHTML(empty, "owner/repo", "build");
    expect(emptyHtml).toContain('class="filetab-code-view"');

    const truncated = {
      ...defaultTabState("big.pdf"),
      file: { path: "big.pdf", size: 2097152, binary: true, truncated: true },
    };
    const truncatedHtml = fileTabHTML(truncated, "owner/repo", "build");
    expect(truncatedHtml).toContain('class="filetab-pdf-frame"');
    expect(truncatedHtml).toContain("File is larger than 1 MiB and truncated. Read-only.");
  });

  test("renders binary download view for non-raster binary", () => {
    const s = {
      ...defaultTabState("blob.bin"),
      file: { path: "blob.bin", size: 2048, binary: true },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('class="filetab-binary-view"');
    expect(html).toContain("2048 bytes");
    expect(html).toContain("Download raw file");
  });

  test("renders markdown view for markdown files", () => {
    const s = {
      ...defaultTabState("doc.md"),
      file: { path: "doc.md", size: 10, binary: false, content: "# Title" },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('data-markdown="true"');
    expect(html).toContain('<div class="filetab-markdown-view prose markdown-body" data-markdown="true"><h1 id="title">Title</h1>');
    expect(html).not.toContain("# Title");
  });

  test("markdown file tab resolves links and heading ids against its own path", () => {
    const s = {
      ...defaultTabState("docs/README.md"),
      file: {
        path: "docs/README.md",
        size: 200,
        binary: false,
        content: "# Docs\n\n[adr](adr/0009-project-sessions.md) [ux](../ui-ux.md) [api](api/) [web](https://example.com/a.md)\n",
      },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('<h1 id="docs">Docs</h1>');
    expect(html).toContain('href="#file/docs/adr/0009-project-sessions.md"');
    expect(html).toContain('href="#file/ui-ux.md"');
    expect(html).toContain('href="#dir/docs/api"');
    expect(html).toContain('href="https://example.com/a.md"');
  });

  test("markdown file tab renders gfm tables and fenced code", () => {
    const s = {
      ...defaultTabState("doc.md"),
      file: {
        path: "doc.md",
        size: 100,
        binary: false,
        content: "| a | b |\n|---|---|\n| 1 | 2 |\n\n```js\nconst x = 1;\n```\n",
      },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain("<table>");
    expect(html).toContain("<th>a</th>");
    expect(html).toContain('<pre><code class="language-js">');
    expect(html).toContain("const x = 1;");
  });

  test("markdown file tab keeps mermaid fences for the diagram hook", () => {
    const s = {
      ...defaultTabState("doc.md"),
      file: {
        path: "doc.md",
        size: 40,
        binary: false,
        content: "```mermaid\ngraph TD\n  A-->B\n```\n",
      },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('class="filetab-markdown-view prose markdown-body"');
    expect(html).toContain('<pre class="mermaid">');
    expect(html).toContain("graph TD");
  });

  test("markdown file tab sanitises scripts and iframes from file content", () => {
    const s = {
      ...defaultTabState("doc.md"),
      file: {
        path: "doc.md",
        size: 120,
        binary: false,
        content: '<script>alert(1)</script>\n\n<iframe srcdoc="x"></iframe>\n\n<img src=x onerror="alert(1)">\n\n<p style="color:red">safe text</p>\n\n[x](javascript:alert(1))',
      },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    for (const bad of ["<script", "<iframe", "onerror", "style=", "javascript:"]) {
      expect(html).not.toContain(bad);
    }
    expect(html).toContain("safe text");
  });

  test("markdown file tab raw and edit modes keep untouched source", () => {
    const content = "# Title\n\n```mermaid\ngraph TD\n  A-->B\n```\n";
    const file = { path: "doc.md", size: content.length, binary: false, content };

    const rawState = { ...defaultTabState("doc.md"), file, userMode: "raw" };
    const rawHtml = fileTabHTML(rawState, "owner/repo", "build");
    expect(rawHtml).toContain('class="filetab-raw-view"');
    expect(rawHtml).toContain("# Title");
    expect(rawHtml).toContain("```mermaid");
    expect(rawHtml).not.toContain("<h1>Title</h1>");

    const editState = {
      ...defaultTabState("doc.md"),
      file,
      userMode: "edit",
      editText: content,
    };
    const editHtml = fileTabHTML(editState, "owner/repo", "build");
    expect(editHtml).toContain('class="filetab-fallback-editor"');
    expect(editHtml).toContain("# Title");
    expect(editHtml).toContain("```mermaid");
  });

  test("renders code view for code files in formatted mode", () => {
    const s = {
      ...defaultTabState("app.go"),
      file: { path: "app.go", size: 20, binary: false, content: "package main" },
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain('class="filetab-code-view"');
    expect(html).toContain('data-lang="go"');
    expect(html).toContain("package main");
  });

  test("renders editor in edit mode, diff in diff mode, raw in raw mode", () => {
    const f = { path: "test.js", size: 30, binary: false, content: 'console.log("hi");' };

    // Edit mode
    const editState = {
      ...defaultTabState("test.js"),
      file: f,
      userMode: "edit",
      editText: 'console.log("edited");',
    };
    const editHtml = fileTabHTML(editState, "owner/repo", "build");
    expect(editHtml).toContain('class="filetab-fallback-editor"');
    expect(editHtml).toContain('console.log(&quot;edited&quot;);');

    // Diff mode
    const diffState = {
      ...defaultTabState("test.js"),
      file: f,
      userMode: "diff",
      dirty: true,
      diffText: "--- a\n+++ b",
    };
    const diffHtml = fileTabHTML(diffState, "owner/repo", "build");
    expect(diffHtml).toContain('class="diff-content"');
    expect(diffHtml).toContain("--- a");

    // Raw mode
    const rawState = {
      ...defaultTabState("test.js"),
      file: f,
      userMode: "raw",
    };
    const rawHtml = fileTabHTML(rawState, "owner/repo", "build");
    expect(rawHtml).toContain('class="filetab-raw-view"');
  });

  test("renders conflict banner when stale, and truncated notice when truncated", () => {
    const s = {
      ...defaultTabState("large.txt"),
      file: { path: "large.txt", size: 2000000, binary: false, truncated: true, content: "start..." },
      stale: true,
    };
    const html = fileTabHTML(s, "owner/repo", "build");
    expect(html).toContain("This file changed on disk.");
    expect(html).toContain("Reload");
    expect(html).toContain("Compare");
    expect(html).toContain("File is larger than 1 MiB and truncated. Read-only.");
  });
});
