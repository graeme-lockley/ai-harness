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
});
