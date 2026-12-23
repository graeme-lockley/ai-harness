import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { parseCSS, withoutRoot } from "./css";

// The stylesheet contract: only the decisions the card fixed are asserted here, never every
// declaration.
const raw = readFileSync(new URL("../public/style.css", import.meta.url), "utf8");
const css = raw.replace(/\/\*[\s\S]*?\*\//g, "");
const rules = parseCSS(raw);
const decl = (selector: string, prop: string) => rules.get(selector)?.get(prop);

const PALETTE: Record<string, string> = {
  "--canvas": "#F6F3EE",
  "--well": "#EBE6DC",
  "--card": "#FFFDF8",
  "--ink": "#1F1C18",
  "--muted": "#6F6A63",
  "--faint": "#9A948C",
  "--hairline": "#E4DFD6",
  "--pine": "#2F5D50",
  "--pine-soft": "#DCE8E3",
  "--ochre": "#B8873A",
  "--ochre-soft": "#F4E9D2",
  "--rust": "#9C4A32",
  "--fjord": "#3D5568",
  "--moss": "#5A7A4E",
};

describe("tokens", () => {
  test("the linen-and-pine palette is declared once on :root", () => {
    const root = rules.get(":root")!;
    for (const [name, hex] of Object.entries(PALETTE)) {
      expect(root.get(name)).toBe(hex);
    }
    // each palette token appears exactly once in the sheet
    for (const name of Object.keys(PALETTE)) {
      expect(css.match(new RegExp(`\\${name}\\s*:`, "g"))?.length).toBe(1);
    }
  });

  test("structure tokens name the radii, spacing and elevation", () => {
    const root = rules.get(":root")!;
    expect(root.get("--space-1")).toBe("4px");
    expect(root.get("--space-2")).toBe("6px");
    expect(root.get("--space-3")).toBe("10px");
    expect(root.get("--space-4")).toBe("16px");
    expect(root.get("--r-col")).toBe("12px");
    expect(root.get("--r-card")).toBe("8px");
    expect(root.get("--r-ctl")).toBe("8px");
    expect(root.get("--shadow-raised")).toBe("0 1px 2px rgba(31,28,24,.06)");
    expect(root.get("--shadow-overlay")).toBe("0 8px 24px rgba(31,28,24,.12)");
    expect(root.get("--header-h")).toBe("44px");
  });

  test("withoutRoot strips the token block before scanning chrome", () => {
    expect(withoutRoot(":root { --a: #fff; } body { color: #000; }")).toBe(" body { color: #000; }");
  });
});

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
