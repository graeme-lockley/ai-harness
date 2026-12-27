import { describe, expect, test } from "bun:test";
import {
  NAV_SIZE,
  clampScroll,
  clickScroll,
  contentBounds,
  defaultNavigator,
  dragScroll,
  fitScale,
  laidOutContent,
  loadNavigator,
  markClass,
  navigatorSVG,
  navigatorShown,
  navigatorToggleHTML,
  panBy,
  projectRect,
  saveNavigator,
  toggledNavigator,
  viewportRect,
  wholeBoardVisible,
} from "../src/navigator";
import { icon } from "../src/icons";
import { saveZoom } from "../src/zoom";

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

describe("navigator persistence", () => {
  test("defaultNavigator starts visible, unpinned and fresh", () => {
    expect(defaultNavigator()).toEqual({ visible: true, pinned: false });
    expect(defaultNavigator()).not.toBe(defaultNavigator());
  });

  test("loadNavigator falls back to visible for malformed, legacy and non-object records", () => {
    const storage = memory();
    const key = "harness:zoom:owner/repo";
    expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: true, pinned: false });
    for (const raw of [
      "{oops",
      "null",
      "[]",
      '"1.25"',
      "42",
      "true",
      '{"zoom":1.25}',
      '{"navigator":null}',
      '{"navigator":"no"}',
      '{"navigator":[]}',
      '{"navigator":{}}',
      '{"navigator":{"visible":"no"}}',
    ]) {
      storage.setItem(key, raw);
      expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: true, pinned: false });
    }
  });

  test("loadNavigator honours visible and pinned in the shared zoom record", () => {
    const storage = memory();
    const key = "harness:zoom:owner/repo";
    storage.setItem(key, '{"zoom":1.25,"navigator":{"visible":false}}');
    expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: false, pinned: false });
    storage.setItem(key, '{"zoom":1.25,"navigator":{"visible":true}}');
    expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: true, pinned: false });
    storage.setItem(key, '{"zoom":1.25,"navigator":{"visible":true,"pinned":true}}');
    expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: true, pinned: true });
    for (const pinned of [false, "true", 1, null, {}]) {
      storage.setItem(key, JSON.stringify({ zoom: 1.25, navigator: { visible: true, pinned } }));
      expect(loadNavigator(storage, "owner/repo")).toEqual({ visible: true, pinned: false });
    }
  });

  test("saveNavigator preserves the zoom level and coerces visible", () => {
    const storage = memory();
    saveZoom(storage, "p", 1.25);
    saveNavigator(storage, "p", { visible: false });
    expect(storage.entries.get("harness:zoom:p")).toBe('{"zoom":1.25,"navigator":{"visible":false}}');
    expect(loadNavigator(storage, "p")).toEqual({ visible: false, pinned: false });
    saveNavigator(storage, "p", { visible: true });
    expect(storage.entries.get("harness:zoom:p")).toBe('{"zoom":1.25,"navigator":{"visible":true}}');
    saveNavigator(storage, "q", {});
    expect(storage.entries.get("harness:zoom:q")).toBe('{"zoom":1,"navigator":{"visible":false}}');
    saveNavigator(storage, "q", undefined);
    expect(storage.entries.get("harness:zoom:q")).toBe('{"zoom":1,"navigator":{"visible":false}}');
  });

  test("saveNavigator writes pinned only when explicitly true", () => {
    const storage = memory();
    saveNavigator(storage, "p", { visible: true, pinned: true });
    expect(storage.entries.get("harness:zoom:p")).toBe('{"zoom":1,"navigator":{"visible":true,"pinned":true}}');
    expect(loadNavigator(storage, "p")).toEqual({ visible: true, pinned: true });
    saveNavigator(storage, "p", { visible: true, pinned: false });
    expect(storage.entries.get("harness:zoom:p")).toBe('{"zoom":1,"navigator":{"visible":true}}');
    saveNavigator(storage, "p", { visible: false, pinned: true });
    expect(storage.entries.get("harness:zoom:p")).toBe('{"zoom":1,"navigator":{"visible":false,"pinned":true}}');
  });
});

describe("navigator visibility decision", () => {
  test("navigatorShown resolves default auto-hide, explicit show, hide and missing data", () => {
    expect(navigatorShown({ visible: true, pinned: false }, { wholeVisible: true })).toBe(false);
    expect(navigatorShown({ visible: true, pinned: false }, { wholeVisible: false })).toBe(true);
    expect(navigatorShown({ visible: true, pinned: false })).toBe(true);
    expect(navigatorShown({ visible: true, pinned: true }, { wholeVisible: true })).toBe(true);
    expect(navigatorShown({ visible: false, pinned: false }, { wholeVisible: false })).toBe(false);
    expect(navigatorShown({ visible: false, pinned: true }, { wholeVisible: false })).toBe(false);
    expect(navigatorShown({ visible: true, pinned: false }, { hasData: false, wholeVisible: false })).toBe(false);
    expect(navigatorShown({ visible: true, pinned: true }, { hasData: false, wholeVisible: false })).toBe(false);
    expect(navigatorShown(null, { wholeVisible: false })).toBe(false);
    expect(navigatorShown(undefined)).toBe(false);
    expect(navigatorShown({ visible: "yes", pinned: true })).toBe(false);
  });

  test("toggledNavigator shows an auto-hidden or hidden navigator and hides a shown one", () => {
    expect(toggledNavigator({ visible: true, pinned: false }, { wholeVisible: true })).toEqual({
      visible: true,
      pinned: true,
    });
    expect(toggledNavigator({ visible: true, pinned: true }, { wholeVisible: true })).toEqual({
      visible: false,
      pinned: false,
    });
    expect(toggledNavigator({ visible: true, pinned: false }, { wholeVisible: false })).toEqual({
      visible: false,
      pinned: false,
    });
    expect(toggledNavigator({ visible: false, pinned: false }, { wholeVisible: false })).toEqual({
      visible: true,
      pinned: true,
    });
    expect(toggledNavigator({ visible: false, pinned: false }, { hasData: false })).toEqual({
      visible: true,
      pinned: true,
    });
  });
});

describe("navigator geometry", () => {
  test("NAV_SIZE is the fixed 200x140 navigator box", () => {
    expect(NAV_SIZE).toEqual({ width: 200, height: 140 });
  });

  test("contentBounds clamps negative and missing sizes to zero", () => {
    expect(contentBounds({ width: 900, height: 600 })).toEqual({ left: 0, top: 0, width: 900, height: 600 });
    expect(contentBounds({ width: -10, height: -5 })).toEqual({ left: 0, top: 0, width: 0, height: 0 });
    expect(contentBounds({ width: "120", height: "80" })).toEqual({ left: 0, top: 0, width: 120, height: 80 });
    expect(contentBounds({ width: NaN, height: undefined })).toEqual({ left: 0, top: 0, width: 0, height: 0 });
    expect(contentBounds()).toEqual({ left: 0, top: 0, width: 0, height: 0 });
  });

  test("laidOutContent zooms the canvas and never shrinks below the client box", () => {
    expect(laidOutContent({ canvasWidth: 1000, canvasHeight: 500, zoom: 1, clientWidth: 300, clientHeight: 200 })).toEqual({
      left: 0,
      top: 0,
      width: 1000,
      height: 500,
    });
    expect(laidOutContent({ canvasWidth: 1000, canvasHeight: 500, zoom: 0.5, clientWidth: 300, clientHeight: 200 })).toEqual({
      left: 0,
      top: 0,
      width: 500,
      height: 250,
    });
    expect(laidOutContent({ canvasWidth: 200, canvasHeight: 100, zoom: 1, clientWidth: 300, clientHeight: 200 })).toEqual({
      left: 0,
      top: 0,
      width: 300,
      height: 200,
    });
  });

  test("laidOutContent treats a missing zoom as 1 and bad sizes as 0", () => {
    for (const zoom of [undefined, NaN, Infinity, 0, -1]) {
      expect(laidOutContent({ canvasWidth: 800, canvasHeight: 400, zoom, clientWidth: 100, clientHeight: 80 })).toEqual({
        left: 0,
        top: 0,
        width: 800,
        height: 400,
      });
    }
    for (const bad of [undefined, NaN, Infinity]) {
      expect(laidOutContent({ canvasWidth: bad, canvasHeight: bad, zoom: 1, clientWidth: bad, clientHeight: bad })).toEqual({
        left: 0,
        top: 0,
        width: 0,
        height: 0,
      });
    }
    expect(laidOutContent({ canvasWidth: -100, canvasHeight: -50, zoom: 1, clientWidth: -10, clientHeight: -20 })).toEqual({
      left: 0,
      top: 0,
      width: 0,
      height: 0,
    });
    expect(laidOutContent()).toEqual({ left: 0, top: 0, width: 0, height: 0 });
    expect(laidOutContent({})).toEqual({ left: 0, top: 0, width: 0, height: 0 });
  });

  test("fitScale picks the tighter ratio and rejects degenerate sides", () => {
    expect(fitScale({ width: 1000, height: 500 }, { width: 200, height: 140 })).toBe(0.2);
    expect(fitScale({ width: 40, height: 1000 }, { width: 200, height: 140 })).toBe(0.14);
    for (const bad of [0, -1, NaN, Infinity, undefined]) {
      expect(fitScale({ width: bad, height: 100 }, { width: 200, height: 140 })).toBe(0);
      expect(fitScale({ width: 100, height: bad }, { width: 200, height: 140 })).toBe(0);
      expect(fitScale({ width: 100, height: 100 }, { width: bad, height: 140 })).toBe(0);
      expect(fitScale({ width: 100, height: 100 }, { width: 200, height: bad })).toBe(0);
    }
    expect(fitScale({}, {})).toBe(0);
  });

  test("projectRect scales relative to content and box offsets", () => {
    const content = { left: 10, top: 20, width: 200, height: 100 };
    const box = { left: 5, top: 6, width: 100, height: 50 };
    expect(projectRect({ left: 60, top: 40, width: 40, height: 20 }, content, box)).toEqual({
      left: 30,
      top: 16,
      width: 20,
      height: 10,
    });
  });

  test("viewportRect clamps the viewport at content edges and when it overshoots", () => {
    const content = { left: 10, top: 20, width: 200, height: 100 };
    const box = { left: 5, top: 6, width: 100, height: 50 };
    expect(viewportRect({ left: 10, top: 20, width: 50, height: 50 }, content, box)).toEqual({
      left: 5,
      top: 6,
      width: 25,
      height: 25,
    });

    const wide = { left: 0, top: 0, width: 400, height: 300 };
    const wideBox = { left: 0, top: 0, width: 200, height: 100 };
    const whole = viewportRect({ left: -10, top: -10, width: 800, height: 600 }, wide, wideBox);
    expect(whole.left).toBe(0);
    expect(whole.top).toBe(0);
    expect(whole.width).toBeCloseTo(400 / 3);
    expect(whole.height).toBeCloseTo(100);

    const scrollBox = { left: 0, top: 0, width: 200, height: 100 };
    const big = { left: 0, top: 0, width: 1000, height: 500 };
    expect(viewportRect({ left: 950, top: 450, width: 200, height: 100 }, big, scrollBox)).toEqual({
      left: 190,
      top: 90,
      width: 10,
      height: 10,
    });
    expect(viewportRect({ left: -50, top: -20, width: 100, height: 80 }, big, scrollBox)).toEqual({
      left: 0,
      top: 0,
      width: 10,
      height: 12,
    });
    expect(viewportRect({ left: 1200, top: 600, width: 100, height: 100 }, big, scrollBox)).toEqual({
      left: 200,
      top: 100,
      width: 0,
      height: 0,
    });
  });

  test("clampScroll bounds the target and treats bad input as zero", () => {
    const content = { width: 1000, height: 500 };
    const viewport = { width: 200, height: 100 };
    expect(clampScroll({ left: 300, top: 200 }, content, viewport)).toEqual({ left: 300, top: 200 });
    expect(clampScroll({ left: 900, top: 900 }, content, viewport)).toEqual({ left: 800, top: 400 });
    expect(clampScroll({ left: -5, top: -1 }, content, viewport)).toEqual({ left: 0, top: 0 });
    expect(clampScroll({ left: NaN, top: Infinity }, content, viewport)).toEqual({ left: 0, top: 0 });
    expect(clampScroll({}, content, viewport)).toEqual({ left: 0, top: 0 });
    expect(clampScroll({ left: 50, top: 50 }, { width: 100, height: 50 }, { width: 200, height: 100 })).toEqual({
      left: 0,
      top: 0,
    });
  });

  test("clickScroll centres on the clicked point and clamps at the edges", () => {
    const content = { left: 0, top: 0, width: 1000, height: 500 };
    const box = { left: 0, top: 0, width: 200, height: 100 };
    const viewport = { left: 0, top: 0, width: 200, height: 100 };
    expect(clickScroll({ x: 100, y: 50 }, box, content, viewport)).toEqual({ left: 400, top: 200 });
    expect(clickScroll({ x: 0, y: 0 }, box, content, viewport)).toEqual({ left: 0, top: 0 });
    expect(clickScroll({ x: 200, y: 100 }, box, content, viewport)).toEqual({ left: 800, top: 400 });
    expect(clickScroll({}, box, { width: 0, height: 0 }, viewport)).toEqual({ left: 0, top: 0 });
  });

  test("dragScroll follows the pointer direction, inverse-scales and clamps", () => {
    const content = { width: 1000, height: 500 };
    const box = { left: 0, top: 0, width: 200, height: 100 };
    const viewport = { width: 200, height: 100 };
    // Dragging right/down increases scrollLeft/scrollTop so the viewport follows the pointer.
    expect(dragScroll({ x: 20, y: 0 }, box, content, viewport, { left: 400, top: 200 })).toEqual({
      left: 500,
      top: 200,
    });
    expect(dragScroll({ x: 0, y: 10 }, box, content, viewport, { left: 400, top: 200 })).toEqual({
      left: 400,
      top: 250,
    });
    expect(dragScroll({ x: -20, y: -10 }, box, content, viewport, { left: 400, top: 200 })).toEqual({
      left: 300,
      top: 150,
    });
    expect(dragScroll({ x: 10000, y: 10000 }, box, content, viewport, { left: 400, top: 200 })).toEqual({
      left: 800,
      top: 400,
    });
    expect(dragScroll({}, box, content, viewport, { left: 400, top: 200 })).toEqual({ left: 400, top: 200 });
    expect(
      dragScroll({ x: 10, y: 10 }, { left: 0, top: 0, width: 0, height: 0 }, content, viewport, { left: 500, top: 450 }),
    ).toEqual({ left: 500, top: 400 });
    expect(dragScroll({ x: 10, y: 10 }, box, { width: 0, height: 0 }, viewport, { left: 50, top: 50 })).toEqual({
      left: 0,
      top: 0,
    });
  });

  test("panBy moves a half viewport in each direction, clamps and accepts a custom step", () => {
    const content = { width: 1000, height: 500 };
    const viewport = { width: 200, height: 100 };
    const current = { left: 200, top: 100 };
    expect(panBy("right", current, viewport, content)).toEqual({ left: 300, top: 100 });
    expect(panBy("left", current, viewport, content)).toEqual({ left: 100, top: 100 });
    expect(panBy("down", current, viewport, content)).toEqual({ left: 200, top: 150 });
    expect(panBy("up", current, viewport, content)).toEqual({ left: 200, top: 50 });
    expect(panBy("right", current, viewport, content, 1)).toEqual({ left: 400, top: 100 });
    expect(panBy("right", { left: 780, top: 100 }, viewport, content)).toEqual({ left: 800, top: 100 });
    expect(panBy("left", { left: 10, top: 100 }, viewport, content)).toEqual({ left: 0, top: 100 });
    expect(panBy("nope", current, viewport, content)).toEqual({ left: 200, top: 100 });
    expect(panBy("nope", { left: 900, top: -1 }, viewport, content)).toEqual({ left: 800, top: 0 });
  });

  test("wholeBoardVisible checks both sides with an epsilon", () => {
    expect(wholeBoardVisible({ width: 400, height: 300 }, { width: 400, height: 300 })).toBe(true);
    expect(wholeBoardVisible({ width: 400.5, height: 300 }, { width: 400, height: 300 })).toBe(true);
    expect(wholeBoardVisible({ width: 402, height: 300 }, { width: 400, height: 300 })).toBe(false);
    expect(wholeBoardVisible({ width: 400, height: 302 }, { width: 400, height: 300 })).toBe(false);
    expect(wholeBoardVisible({ width: 402, height: 300 }, { width: 400, height: 300 }, 5)).toBe(true);
    expect(wholeBoardVisible()).toBe(true);
  });

  test("markClass prioritises failed, awaiting, running, then neutral", () => {
    expect(markClass("card failed awaiting running")).toBe("failed");
    expect(markClass("card awaiting running")).toBe("awaiting");
    expect(markClass("card running")).toBe("running");
    expect(markClass("card face-compact")).toBe("");
    expect(markClass(undefined)).toBe("");
  });
});

describe("navigator markup", () => {
  test("navigatorSVG emits escaped columns, cards, states, holding and the viewport", () => {
    const content = { left: 0, top: 0, width: 1000, height: 500 };
    const box = { left: 0, top: 0, ...NAV_SIZE };
    const viewport = { left: 100, top: 50, width: 500, height: 250 };
    const svg = navigatorSVG({
      columns: [
        { id: "build", holding: false, rect: { left: 0, top: 0, width: 296, height: 500 } },
        { id: "closed", holding: true, rect: { left: 320, top: 0, width: 296, height: 100 } },
      ],
      cards: [
        { id: '"><script>', classes: "card failed running", rect: { left: 10, top: 20, width: 100, height: 50 } },
        { id: "await", classes: "card awaiting", rect: { left: 20, top: 20, width: 100, height: 50 } },
        { id: "run", classes: "card running", rect: { left: 30, top: 20, width: 100, height: 50 } },
        { id: "plain", classes: "card", rect: { left: 40, top: 20, width: 100, height: 50 } },
      ],
      content,
      box,
      viewport,
    });
    expect(svg.startsWith('<svg xmlns="http://www.w3.org/2000/svg" class="nav-map" viewBox="0 0 200 140">')).toBe(true);
    expect(svg.match(/<rect class="nav-col/g)?.length).toBe(2);
    expect(svg).toContain('<rect class="nav-col" data-col="build" x="0" y="0" width="59.2" height="100"/>');
    expect(svg).toContain('<rect class="nav-col holding" data-col="closed" x="64" y="0" width="59.2" height="20"/>');
    expect(svg).toContain('class="nav-card failed" data-id="&quot;&gt;&lt;script&gt;" x="2" y="4" width="20" height="10"');
    expect(svg).not.toContain('"><script>');
    expect(svg).toContain('class="nav-card awaiting" data-id="await"');
    expect(svg).toContain('class="nav-card running" data-id="run"');
    expect(svg).toContain('class="nav-card" data-id="plain"');
    expect(svg).toContain('<rect class="nav-viewport" x="20" y="10" width="100" height="50"/>');
    expect(svg.endsWith("</svg>")).toBe(true);
  });

  test("navigatorSVG gives tiny cards a minimum 1px mark and tolerates empty lists", () => {
    const content = { left: 0, top: 0, width: 100000, height: 100000 };
    const box = { left: 0, top: 0, ...NAV_SIZE };
    const viewport = { left: 0, top: 0, width: 1000, height: 1000 };
    const tiny = navigatorSVG({
      cards: [{ id: "tiny", classes: "card", rect: { left: 100, top: 200, width: 0.1, height: 0.1 } }],
      content,
      box,
      viewport,
    });
    expect(tiny).toMatch(/data-id="tiny" x="0\.1[0-9]+" y="0\.2[0-9]+" width="1" height="1"/);
    const empty = navigatorSVG({ content, box, viewport });
    expect(empty).not.toContain("nav-col");
    expect(empty).not.toContain("nav-card");
    expect(empty).toContain('class="nav-viewport"');
  });

  test("navigatorToggleHTML reflects visibility and carries the map icon", () => {
    const shown = navigatorToggleHTML(true);
    expect(shown).toBe(
      '<button data-nav="toggle" title="Hide navigator" aria-label="Hide navigator" aria-pressed="true">' +
        `${icon("map")}</button>`,
    );
    const hidden = navigatorToggleHTML(false);
    expect(hidden).toBe(
      '<button data-nav="toggle" title="Show navigator" aria-label="Show navigator" aria-pressed="false">' +
        `${icon("map")}</button>`,
    );
  });
});
