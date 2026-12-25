import { describe, expect, test } from "bun:test";
import {
  BOARD,
  ZOOM_MAX,
  ZOOM_MIN,
  ZOOM_STEPS,
  anchoredScroll,
  clampZoom,
  contentWidth,
  fitZoom,
  loadZoom,
  saveZoom,
  stepZoom,
  wheelZoom,
  zoomHTML,
  zoomKey,
  zoomPercent,
} from "../src/zoom";
import { icon } from "../src/icons";

const memory = () => {
  const entries = new Map<string, string>();
  return {
    entries,
    getItem: (key: string) => (entries.has(key) ? entries.get(key)! : null),
    setItem: (key: string, value: string) => {
      entries.set(key, String(value));
    },
  };
};

describe("zoom level", () => {
  test("clampZoom keeps the level inside the bounds and rounds to two decimals", () => {
    expect(clampZoom(0.1)).toBe(ZOOM_MIN);
    expect(clampZoom(3)).toBe(ZOOM_MAX);
    expect(clampZoom(1.234)).toBe(1.23);
    expect(clampZoom(1.25)).toBe(1.25);
    for (const bad of [NaN, 0, -1, undefined]) expect(clampZoom(bad)).toBe(1);
  });

  test("stepZoom walks the fixed steps and saturates at the ends", () => {
    expect(ZOOM_STEPS).toEqual([0.5, 0.75, 1, 1.25, 1.5]);
    expect(stepZoom(1, 1)).toBe(1.25);
    expect(stepZoom(1, -1)).toBe(0.75);
    expect(stepZoom(1.1, 1)).toBe(1.25);
    expect(stepZoom(1.1, -1)).toBe(1);
    expect(stepZoom(0.5, 1)).toBe(0.75);
    expect(stepZoom(1.5, -1)).toBe(1.25);
    expect(stepZoom(1.5, 1)).toBe(ZOOM_MAX);
    expect(stepZoom(0.5, -1)).toBe(ZOOM_MIN);
  });

  test("wheelZoom zooms out on positive deltaY and in on negative", () => {
    expect(wheelZoom(1, 100)).toBe(0.82);
    expect(wheelZoom(1, -100)).toBe(1.22);
    expect(wheelZoom(1, 0)).toBe(1);
    expect(wheelZoom(2, 0)).toBe(1.5);
    expect(wheelZoom(1.25, NaN)).toBe(1.25);
    expect(wheelZoom(1.25, Infinity)).toBe(1.25);
  });
});

describe("board fit", () => {
  test("contentWidth follows the design constants", () => {
    expect(BOARD).toEqual({ column: 296, gap: 12, pad: 16 });
    expect(contentWidth(0)).toBe(32);
    expect(contentWidth(1)).toBe(328);
    expect(contentWidth(3)).toBe(944);
  });

  test("fitZoom fits, floors at 50%, never magnifies past 100% and handles degenerate input", () => {
    expect(fitZoom(500, 3)).toBe(0.53);
    expect(fitZoom(100, 3)).toBe(ZOOM_MIN);
    expect(fitZoom(5000, 3)).toBe(1);
    expect(fitZoom(1000, 1)).toBe(1);
    expect(fitZoom(0, 3)).toBe(1);
    expect(fitZoom(NaN, 3)).toBe(1);
  });
});

describe("anchored scroll", () => {
  test("keeps the content point under the pointer fixed", () => {
    expect(anchoredScroll({ left: 0, top: 0, px: 400, py: 0, from: 1, to: 2 })).toEqual({ left: 400, top: 0 });
  });

  test("handles the vertical axis and treats a zero source level as 1", () => {
    expect(anchoredScroll({ left: 10, top: 20, px: 0, py: 100, from: 1, to: 1.5 })).toEqual({ left: 15, top: 80 });
    expect(anchoredScroll({ left: 10, top: 20, px: 100, py: 50, from: 0, to: 1.5 })).toEqual({ left: 65, top: 55 });
    expect(anchoredScroll({ left: 0, top: 0, px: 100, py: 50, from: 1, to: 0 })).toEqual({ left: 0, top: 0 });
  });
});

describe("persistence", () => {
  test("saveZoom and loadZoom round-trip per project as a zoom record", () => {
    const storage = memory();
    expect(zoomKey("owner/repo")).toBe("harness:zoom:owner/repo");
    saveZoom(storage, "owner/repo", 1.25);
    expect(storage.entries.get("harness:zoom:owner/repo")).toBe('{"zoom":1.25}');
    expect(loadZoom(storage, "owner/repo")).toBe(1.25);
    saveZoom(storage, "other/repo", 3);
    expect(loadZoom(storage, "other/repo")).toBe(1.5);
    expect(loadZoom(storage, "owner/repo")).toBe(1.25);
  });

  test("loadZoom tolerates a bare number and clamps stored out-of-range values", () => {
    const storage = memory();
    storage.setItem("harness:zoom:owner/repo", "0.75");
    expect(loadZoom(storage, "owner/repo")).toBe(0.75);
    storage.setItem("harness:zoom:owner/repo", '{"zoom":0.1}');
    expect(loadZoom(storage, "owner/repo")).toBe(0.5);
    storage.setItem("harness:zoom:owner/repo", "3");
    expect(loadZoom(storage, "owner/repo")).toBe(1.5);
  });

  test("loadZoom falls back to 1 for malformed JSON, null, arrays, strings and missing zoom", () => {
    const storage = memory();
    expect(loadZoom(storage, "owner/repo")).toBe(1);
    for (const raw of ["{oops", "null", "[]", '"1.25"', "{}", '{"zoom":"1.25"}']) {
      storage.setItem("harness:zoom:owner/repo", raw);
      expect(loadZoom(storage, "owner/repo")).toBe(1);
    }
  });

  test("saveZoom preserves a valid navigator field and leaves absent or malformed records zoom-only", () => {
    const storage = memory();
    const key = "harness:zoom:owner/repo";
    storage.setItem(key, JSON.stringify({ zoom: 0.75, navigator: { visible: false } }));
    saveZoom(storage, "owner/repo", 1.25);
    expect(storage.entries.get(key)).toBe('{"zoom":1.25,"navigator":{"visible":false}}');
    storage.setItem(key, JSON.stringify({ zoom: 1, navigator: {} }));
    saveZoom(storage, "owner/repo", 0.5);
    expect(storage.entries.get(key)).toBe('{"zoom":0.5,"navigator":{"visible":true}}');
    storage.setItem(key, JSON.stringify({ zoom: 1, navigator: { visible: true, pinned: false } }));
    saveZoom(storage, "owner/repo", 1.25);
    expect(storage.entries.get(key)).toBe('{"zoom":1.25,"navigator":{"visible":true}}');
    storage.setItem(key, JSON.stringify({ zoom: 1, navigator: { visible: true, pinned: true } }));
    saveZoom(storage, "owner/repo", 1.25);
    expect(storage.entries.get(key)).toBe('{"zoom":1.25,"navigator":{"visible":true,"pinned":true}}');
    storage.setItem(key, JSON.stringify({ zoom: 1, navigator: { visible: false, pinned: "yes" } }));
    saveZoom(storage, "owner/repo", 0.5);
    expect(storage.entries.get(key)).toBe('{"zoom":0.5,"navigator":{"visible":false}}');
    for (const raw of [
      "{oops",
      "null",
      "[]",
      '"nope"',
      "{}",
      JSON.stringify({ navigator: "no" }),
      JSON.stringify({ navigator: [] }),
      JSON.stringify({ navigator: null }),
    ]) {
      storage.setItem(key, raw);
      saveZoom(storage, "owner/repo", 1);
      expect(storage.entries.get(key)).toBe('{"zoom":1}');
    }
  });
});

describe("control markup", () => {
  test("zoomPercent reads the percentage", () => {
    expect(zoomPercent(1)).toBe("100%");
    expect(zoomPercent(0.5)).toBe("50%");
    expect(zoomPercent(1.25)).toBe("125%");
    expect(zoomPercent(0)).toBe("100%");
  });

  test("zoomHTML carries the four buttons, the level label and the three icons", () => {
    const html = zoomHTML(1.25);
    for (const zoom of ["out", "reset", "in", "fit"]) expect(html.match(new RegExp(`data-zoom="${zoom}"`, "g"))?.length).toBe(1);
    expect(html).toContain('<span class="zoom-level">125%</span>');
    expect(html).toContain('title="Zoom out" aria-label="Zoom out"');
    expect(html).toContain('title="Reset zoom" aria-label="Reset zoom"');
    expect(html).toContain('title="Zoom in" aria-label="Zoom in"');
    expect(html).toContain('title="Fit board" aria-label="Fit board"');
    expect(html).toContain(icon("minus"));
    expect(html).toContain(icon("plus"));
    expect(html).toContain(icon("maximize"));
  });
});
