import { describe, expect, test } from "bun:test";
import { renderMarkdown } from "../src/markdown";

describe("renderMarkdown", () => {
  test("strips <script> and event handlers", () => {
    const out = renderMarkdown("<script>alert(1)</script>\n\n<img src=x onerror=alert(1)>");
    expect(out).not.toContain("<script");
    expect(out).not.toContain("alert(1)</script>");
    expect(out).not.toContain("onerror");
    expect(out).toContain("<img");
  });

  test("drops javascript: links", () => {
    const out = renderMarkdown("[x](javascript:alert(1))");
    expect(out).not.toContain("javascript:");
    expect(out).toContain("x");
  });

  test("drops iframe, object, embed, form and style attributes", () => {
    const out = renderMarkdown(
      '<iframe srcdoc="x"></iframe><object data="x"></object><embed src="x">' +
        '<form action="/"><input></form><p style="color:red">hi</p>',
    );
    for (const bad of ["<iframe", "<object", "<embed", "<form", "style="]) {
      expect(out).not.toContain(bad);
    }
    expect(out).toContain("<p>hi</p>");
  });

  test("keeps pre.mermaid for a mermaid fence", () => {
    const out = renderMarkdown("```mermaid\ngraph TD\n  A-->B\n```");
    expect(out).toContain('<pre class="mermaid">');
    expect(out).toContain("graph TD");
  });

  test("renders gfm tables, task lists and fenced code", () => {
    const out = renderMarkdown(
      "| a | b |\n|---|---|\n| 1 | 2 |\n\n- [ ] todo\n- [x] done\n\n```js\nconst x = 1;\n```",
    );
    expect(out).toContain("<table>");
    expect(out).toContain("<th>a</th>");
    expect(out).toContain('type="checkbox"');
    expect(out).toContain("<pre><code class=\"language-js\">");
    expect(out).toContain("const x = 1;");
  });

  test("renders empty markdown as an empty string", () => {
    expect(renderMarkdown("")).toBe("");
    expect(renderMarkdown(undefined)).toBe("");
  });

  test("default renderMarkdown keeps headings and relative hrefs unchanged", () => {
    const out = renderMarkdown("# Title\n\n[docs](api/README.md)\n\n[up](../README.md)");
    expect(out).toContain("<h1>Title</h1>");
    expect(out).not.toContain("id=");
    expect(out).toContain('<a href="api/README.md">docs</a>');
    expect(out).toContain('<a href="../README.md">up</a>');
  });

  test("default renderMarkdown does not promote data-heading-id from raw HTML", () => {
    const raw = '<h1 data-heading-id="body">hi</h1><div data-heading-id="title">x</div>';
    const out = renderMarkdown(raw);
    expect(out).not.toContain(' id="');
    expect(out).toContain('data-heading-id="body"');
  });

  test("file render rewrites relative file and directory links and carries the anchor", () => {
    const out = renderMarkdown(
      "[adr](adr/0009-project-sessions.md) [api](api/README.md \"API readme\") " +
        "[sec](README.md#where-the-api-is-designed) [runner](../runner/) [root](../)",
      { basePath: "docs/README.md" },
    );
    expect(out).toContain('<a href="#file/docs/adr/0009-project-sessions.md">adr</a>');
    expect(out).toContain('<a href="#file/docs/api/README.md" title="API readme">api</a>');
    expect(out).toContain('<a href="#file/docs/README.md" data-anchor="where-the-api-is-designed">sec</a>');
    expect(out).toContain('<a href="#dir/runner">runner</a>');
    expect(out).toContain('<a href="#dir/">root</a>');

    const dirTitle = renderMarkdown("[d](api/ \"Docs\")", { basePath: "docs/README.md" });
    expect(dirTitle).toContain('<a href="#dir/docs/api" title="Docs">d</a>');
  });

  test("invalid relative links render as plain text and keep external links", () => {
    const out = renderMarkdown(
      "[escape](../../../etc/passwd) [ext](https://example.com/a.md) [mail](mailto:a@b.c) " +
        "[hash](#local) [js](javascript:alert(1)) [abs](/etc/passwd)",
      { basePath: "docs/README.md" },
    );
    expect(out).toContain("escape");
    expect(out).not.toContain("etc/passwd");
    expect(out).toContain('<a href="https://example.com/a.md">ext</a>');
    expect(out).toContain('<a href="mailto:a@b.c">mail</a>');
    expect(out).toContain('<a href="#local">hash</a>');
    expect(out).not.toContain("javascript:");
    expect(out).not.toContain("/etc/passwd");
  });

  test("heading ids are only emitted when requested and duplicates get unique ids", () => {
    const md = "# Title\n\n## Title\n\n## Title";
    const plain = renderMarkdown(md);
    expect(plain).toContain("<h1>Title</h1>");
    expect(plain).not.toContain("id=");
    const withIds = renderMarkdown(md, { headingIds: true });
    expect(withIds).toContain('<h1 id="title">Title</h1>');
    expect(withIds).toContain('<h2 id="title-1">Title</h2>');
    expect(withIds).toContain('<h2 id="title-2">Title</h2>');
    expect(withIds).not.toContain("data-heading-id");
  });

  test("heading id restore is scoped to the headingIds render", () => {
    // Clobbering names like `body` are restored for headings we emitted.
    expect(renderMarkdown("# Body", { headingIds: true })).toContain('<h1 id="body">Body</h1>');
    // Raw HTML carrying the marker is never promoted, inside the render or after it.
    const spoof = renderMarkdown(
      '<div data-heading-id="body">d</div><h2 data-heading-id="cookie">x</h2><h2>raw</h2>',
      { headingIds: true },
    );
    expect(spoof).not.toContain(' id="body"');
    expect(spoof).not.toContain(' id="cookie"');
    expect(spoof).toContain("<h2>raw</h2>");
    const after = renderMarkdown('<h1 data-heading-id="body">hi</h1>');
    expect(after).not.toContain(' id="');
  });

  test("sanitises data-anchor and javascript links in file render", () => {
    const out = renderMarkdown(
      "[x](README.md#Title \"a \\\"b\\\"\") [q](README.md#%22%20onmouseover%3D%22x) [js](javascript:alert(1))",
      { basePath: "docs/README.md" },
    );
    expect(out).toContain('data-anchor="title"');
    expect(out).toContain('title="a &quot;b&quot;"');
    expect(out).not.toContain("\"onmouseover=");
    expect(out).toContain('data-anchor="onmouseoverx"');
    expect(out).not.toContain("javascript:");
  });
});
