import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { parseCSS, withoutRoot } from "./css";

// The card prose sheet contract: every surface is ours and references the shared tokens.
const raw = readFileSync(new URL("../public/prose.css", import.meta.url), "utf8");
const indexHTML = readFileSync(new URL("../public/index.html", import.meta.url), "utf8");
const rules = parseCSS(raw);
const decl = (selector: string, prop: string) => rules.get(selector)?.get(prop);

describe("card prose", () => {
  test("card prose is styled in the tokens", () => {
    for (const selector of [
      ".prose",
      ".prose h1",
      ".prose h2",
      ".prose p",
      ".prose ul",
      ".prose .task-list-item",
      ".prose code",
      ".prose pre",
      ".prose blockquote",
      ".prose table",
      ".prose th",
      ".prose a",
      ".prose a:hover",
      ".prose pre.mermaid",
    ]) {
      expect(rules.has(selector)).toBe(true);
    }
    expect(decl(".prose", "color")).toBe("var(--ink)");
    expect(decl(".prose h1", "font-weight")).toBe("600");
    expect(decl(".prose h2", "border-bottom")).toBe("1px solid var(--hairline)");
    expect(decl(".prose code", "background")).toBe("var(--well)");
    expect(decl(".prose pre", "background")).toBe("var(--well)");
    expect(decl(".prose th", "background")).toBe("var(--well)");
    expect(decl(".prose a", "color")).toBe("var(--ink)");
    expect(decl(".prose a", "text-decoration")).toBe("underline");
    expect(decl(".prose a:hover", "color")).toBe("var(--pine)");
    expect(decl(".prose pre.mermaid", "background")).toBe("var(--card)");
  });

  test("prose carries no Primer colour", () => {
    const lower = raw.toLowerCase();
    for (const primer of ["#0969da", "#24292f", "#d0d7de", "#f6f8fa"]) expect(lower).not.toContain(primer);
    // every colour comes from a token, not a literal
    expect(withoutRoot(raw).match(/#[0-9a-fA-F]{3,8}\b/g)).toBeNull();
    expect(withoutRoot(raw).match(/\brgba?\(/g)).toBeNull();
  });

  test("the page links the prose sheet and the dynamic card view hosts use it", () => {
    expect(indexHTML).toContain('<link rel="stylesheet" href="/prose.css" />');
    expect(indexHTML).toContain('id="card-views"');
    expect(indexHTML).not.toContain('id="tab-plan"');
    expect(indexHTML).not.toContain('id="tab-body"');
    expect(indexHTML).not.toContain("/markdown.css");
    expect(indexHTML).not.toContain("markdown-body");
  });
});
