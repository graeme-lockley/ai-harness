import { describe, expect, test } from "bun:test";
import {
  VIEW_MODES,
  defaultView,
  enterReport,
  enterView,
  leaveReport,
  leaveView,
  loadView,
  normalizeView,
  saveView,
  viewKey,
} from "../src/view";

function memoryStorage() {
  const store: Record<string, string> = {};
  return {
    store,
    storage: {
      getItem: (key: string) => (key in store ? store[key] : null),
      setItem: (key: string, value: string) => {
        store[key] = value;
      },
    },
  };
}

describe("view state", () => {
  test("view state round-trips per project and keeps bad storage harmless", () => {
    expect(VIEW_MODES).toEqual(["board", "report"]);
    expect(viewKey("acme/tools")).toBe("harness:view:acme/tools");
    expect(defaultView()).toEqual({ mode: "board", scroll: { left: 0, top: 0 } });
    expect(normalizeView({ mode: "report", scroll: { left: 12, top: 34 } })).toEqual({
      mode: "report",
      scroll: { left: 12, top: 34 },
    });
    expect(normalizeView({ mode: "board", scroll: { left: "8", top: 9 } })).toEqual({
      mode: "board",
      scroll: { left: 8, top: 9 },
    });

    const expected = defaultView();
    expect(normalizeView(null)).toEqual(expected);
    expect(normalizeView([])).toEqual(expected);
    expect(normalizeView({ mode: "other", scroll: { left: 0, top: 0 } })).toEqual(expected);
    expect(normalizeView({ mode: "report" })).toEqual(expected);
    expect(normalizeView({ mode: "report", scroll: [] })).toEqual(expected);
    expect(normalizeView({ mode: "report", scroll: { left: -1, top: 0 } })).toEqual(expected);
    expect(normalizeView({ mode: "report", scroll: { left: 0, top: NaN } })).toEqual(expected);
    expect(normalizeView({ mode: "report", scroll: { left: 0, top: Infinity } })).toEqual(expected);

    const { storage, store } = memoryStorage();
    expect(loadView(null, "acme/tools")).toEqual(defaultView());
    expect(loadView(storage, "acme/tools")).toEqual(defaultView());
    const report = { mode: "report" as const, scroll: { left: 21, top: 43 } };
    expect(saveView(storage, "acme/tools", report)).toEqual(report);
    expect(loadView(storage, "acme/tools")).toEqual(report);
    expect(store["harness:view:acme/tools"]).toBe(JSON.stringify(report));
    expect(loadView(storage, "other/project")).toEqual(defaultView());
    expect(saveView(null, "acme/tools", report)).toEqual(report);

    store["harness:view:acme/tools"] = "{bad";
    expect(loadView(storage, "acme/tools")).toEqual(defaultView());
    store["harness:view:acme/tools"] = JSON.stringify({ mode: "nope", scroll: { left: 0, top: 0 } });
    expect(loadView(storage, "acme/tools")).toEqual(defaultView());

    const throwing = {
      getItem: () => {
        throw new Error("denied");
      },
      setItem: () => {
        throw new Error("full");
      },
    };
    expect(loadView(throwing, "acme/tools")).toEqual(defaultView());
    expect(saveView(throwing, "acme/tools", report)).toEqual(report);
    const badSave = saveView(storage, "acme/tools", { mode: "bad", scroll: { left: -4, top: 0 } } as any);
    expect(badSave).toEqual(defaultView());
    expect(loadView(storage, "acme/tools")).toEqual(defaultView());
  });

  test("enter and leave transitions capture and restore board scroll", () => {
    const board = defaultView();
    const report = enterReport(board, { left: 180, top: 420 });
    expect(report).toEqual({ mode: "report", scroll: { left: 180, top: 420 } });
    expect(board).toEqual(defaultView());
    expect(enterReport(report)).toEqual(report);
    expect(enterReport(board)).toEqual({ mode: "report", scroll: { left: 0, top: 0 } });
    expect(enterReport({ mode: "board", scroll: { left: 7, top: 8 } }, { left: -1, top: NaN })).toEqual({
      mode: "report",
      scroll: { left: 7, top: 8 },
    });
    expect(enterReport(board, { left: "4", top: 5 } as any)).toEqual({ mode: "report", scroll: { left: 4, top: 5 } });
    expect(enterReport(board, [] as any)).toEqual({ mode: "report", scroll: { left: 0, top: 0 } });

    expect(leaveReport(report)).toEqual({ mode: "board", scroll: { left: 180, top: 420 } });
    expect(leaveReport(report)).not.toBe(report);
    expect(leaveReport({ mode: "nope", scroll: { left: 9, top: 9 } })).toEqual(defaultView());
    expect(leaveView(report)).toEqual({ mode: "board", scroll: { left: 180, top: 420 } });

    expect(enterView(report, "board")).toEqual({ mode: "board", scroll: { left: 180, top: 420 } });
    expect(enterView(report, "board", { left: 1, top: 2 })).toEqual({ mode: "board", scroll: { left: 1, top: 2 } });
    expect(enterView(report, "board", { left: -2, top: 2 })).toEqual({ mode: "board", scroll: { left: 180, top: 2 } });
    expect(enterView(report, "board", [] as any)).toEqual({ mode: "board", scroll: { left: 180, top: 420 } });
    expect(enterView(board, "report", { left: 3, top: 4 })).toEqual({ mode: "report", scroll: { left: 3, top: 4 } });
  });
});
