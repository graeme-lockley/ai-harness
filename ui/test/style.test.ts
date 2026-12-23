import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";

// The stylesheet contract: a tiny selector → declaration parser so the polish decisions are
// provable without a browser. Only the five decisions the card fixed are asserted here, never
// every declaration.
const css = readFileSync(new URL("../public/style.css", import.meta.url), "utf8").replace(/\/\*[\s\S]*?\*\//g, "");

type Decls = Map<string, string>;
const rules = new Map<string, Decls>();
for (const m of css.matchAll(/([^{}]+)\{([^{}]*)\}/g)) {
  const decls: Decls = new Map();
  for (const part of m[2].split(";")) {
    const at = part.indexOf(":");
    if (at < 0) continue;
    decls.set(part.slice(0, at).trim(), part.slice(at + 1).trim());
  }
  for (const selector of m[1].split(",")) {
    const key = selector.trim().replace(/\s+/g, " ");
    const merged = rules.get(key) || new Map<string, string>();
    for (const [prop, value] of decls) merged.set(prop, value);
    rules.set(key, merged);
  }
}

const decl = (selector: string, prop: string) => rules.get(selector)?.get(prop);

describe("centring", () => {
  test("pills, slot chips, tags, deps and sub-column counts sit on their line's centre", () => {
    for (const selector of [".pill", ".slot", ".tag", ".dep", ".sub-count"]) {
      expect(decl(selector, "display")).toBe("inline-flex");
      expect(decl(selector, "align-items")).toBe("center");
      expect(decl(selector, "line-height")).toBe("18px");
    }
  });
});

describe("header", () => {
  test("the header stays on one line and the drawer hangs from its height", () => {
    expect(decl(":root", "--header-h")).toBe("44px");
    expect(decl("header", "height")).toBe("var(--header-h)");
    expect(decl("header", "flex-wrap")).toBe("nowrap");
    expect(decl("header strong", "flex-shrink")).toBe("0");
    expect(decl("header select", "max-width")).toBe("200px");
    expect(decl(".agents", "flex-wrap")).toBe("nowrap");
    expect(decl("aside#drawer", "top")).toBe("var(--header-h)");
    // the height is named once; the drawer never repeats the literal
    expect(css.match(/44px/g)).toEqual(["44px"]);
  });
});

describe("rails and spacing", () => {
  test("each sub-column carries a distinct quiet rail that cannot be mistaken for a card state", () => {
    expect(decl(".sub", "border-left")).toBe("3px solid #d0d7de");
    expect(decl(".sub", "padding-left")).toBe("6px");
    const rails = [".sub-ready", ".sub-doing", ".sub-done", ".sub-published"].map((sel) => decl(sel, "border-left-color"));
    expect(rails.every((colour) => /^#[0-9a-f]{6}$/.test(colour || ""))).toBe(true);
    expect(new Set(rails).size).toBe(4);
    for (const colour of rails) expect(["#cf222e", "#bf8700", "#0969da"]).not.toContain(colour);
  });

  test("the band label centres its icon and pushes the count right", () => {
    expect(decl(".sub-name", "display")).toBe("flex");
    expect(decl(".sub-name", "align-items")).toBe("center");
    expect(decl(".sub-name", "gap")).toBe("4px");
    expect(decl(".sub-count", "margin-left")).toBe("auto");
  });

  test("the board spacing is the tuned one", () => {
    expect(decl("main", "gap")).toBe("12px");
    expect(decl("main", "padding")).toBe("16px");
    expect(decl(".column", "width")).toBe("248px");
    expect(decl(".column", "min-width")).toBe("248px");
    expect(decl(".column", "padding")).toBe("10px");
    expect(decl(".card", "padding")).toBe("7px 9px");
    expect(decl(".card", "margin-bottom")).toBe("6px");
    expect(decl(".card .m", "gap")).toBe("4px 6px");
  });
});
