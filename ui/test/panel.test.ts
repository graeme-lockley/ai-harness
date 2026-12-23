import { describe, expect, test } from "bun:test";
import { clampWidth, defaultPanel, loadPanel, panelKey, savePanel } from "../src/panel";

const memory = () => {
  const map = new Map<string, string>();
  return {
    map,
    getItem: (k: string) => (map.has(k) ? map.get(k)! : null),
    setItem: (k: string, v: string) => {
      map.set(k, v);
    },
  };
};

describe("panelKey", () => {
  test("namespaces the project", () => {
    expect(panelKey("ai-harness/build")).toBe("harness:panel:ai-harness/build");
  });
});

describe("clampWidth", () => {
  test("clamps between 360 and 60% of the viewport", () => {
    expect(clampWidth(500, 1200)).toBe(500);
    expect(clampWidth(100, 1200)).toBe(360);
    expect(clampWidth(10000, 1200)).toBe(720);
    expect(clampWidth("480", "1000")).toBe(480);
  });

  test("a degenerate width or viewport falls back to the 360px floor", () => {
    expect(clampWidth(null, 1200)).toBe(360);
    expect(clampWidth(undefined, 1200)).toBe(360);
    expect(clampWidth("nope", 1200)).toBe(360);
    expect(clampWidth(500, 0)).toBe(360);
    expect(clampWidth(500, undefined)).toBe(360);
    expect(clampWidth(500, "nope")).toBe(360);
    expect(clampWidth(400, 500)).toBe(360);
  });

  test("the cap floors the percentage so fractional viewports stay whole pixels", () => {
    expect(clampWidth(10000, 1001)).toBe(600);
  });
});

describe("defaultPanel", () => {
  test("starts closed with no width and no tabs", () => {
    expect(defaultPanel()).toEqual({ open: false, width: null, tabIds: [], active: null });
    expect(defaultPanel()).not.toBe(defaultPanel());
  });
});

describe("loadPanel and savePanel", () => {
  test("round-trips a saved panel per project", () => {
    const s = memory();
    const panel = { open: true, width: 520, tabIds: ["a", "b"], active: "b" };
    savePanel(s, "owner/repo", panel);
    expect(s.map.get("harness:panel:owner/repo")).toBe(JSON.stringify(panel));
    expect(loadPanel(s, "owner/repo")).toEqual(panel);
    expect(loadPanel(s, "other/repo")).toEqual(defaultPanel());
  });

  test("malformed or non-object storage falls back to defaults", () => {
    const s = memory();
    s.setItem("harness:panel:p", "{not json");
    expect(loadPanel(s, "p")).toEqual(defaultPanel());
    s.setItem("harness:panel:p", "null");
    expect(loadPanel(s, "p")).toEqual(defaultPanel());
    s.setItem("harness:panel:p", "42");
    expect(loadPanel(s, "p")).toEqual(defaultPanel());
    s.setItem("harness:panel:p", "[]");
    expect(loadPanel(s, "p")).toEqual(defaultPanel());
  });

  test("missing fields are defaulted and wrong-typed tab lists are dropped", () => {
    const s = memory();
    s.setItem("harness:panel:p", JSON.stringify({ open: 1 }));
    expect(loadPanel(s, "p")).toEqual({ open: true, width: null, tabIds: [], active: null });
    s.setItem("harness:panel:p", JSON.stringify({ width: 400, tabIds: "nope", active: "card-1" }));
    expect(loadPanel(s, "p")).toEqual({ open: false, width: 400, tabIds: [], active: "card-1" });
  });
});
