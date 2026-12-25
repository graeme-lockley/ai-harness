import { afterAll, describe, expect, test } from "bun:test";
import {
  RANGES,
  loadReportPrefs,
  localCalendar,
  normalizeReportPrefs,
  previousRange,
  rangeFor,
  reportKey,
  saveReportPrefs,
} from "../src/report";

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

const previousTZ = process.env.TZ;
process.env.TZ = "America/New_York";
afterAll(() => {
  if (previousTZ === undefined) delete process.env.TZ;
  else process.env.TZ = previousTZ;
});

const local = (y: number, m: number, d: number, h = 0) => new Date(y, m - 1, d, h).getTime();

describe("range model", () => {
  test("rangeFor resolves presets and custom ranges in local days across a DST change", () => {
    // US spring-forward: 8 March 2026 is a 23-hour local day.
    const now = local(2026, 3, 10, 15);
    const week = rangeFor({ range: "7d" }, now);
    expect(week.preset).toBe("7d");
    expect(week.from).toBe(local(2026, 3, 4));
    expect(week.to).toBe(local(2026, 3, 11));
    expect(week.days).toBe(7);
    expect(week.label).toContain("Mar");

    // Fall-back: 1 November 2026 is a 25-hour local day in the US.
    const fallNow = local(2026, 11, 3, 12);
    const month = rangeFor({ range: "30d" }, fallNow);
    expect(month.from).toBe(local(2026, 10, 5));
    expect(month.to).toBe(local(2026, 11, 4));
    expect(month.days).toBe(30);
    expect(localCalendar.dayEnd(local(2026, 3, 8)) - localCalendar.startOfDay(local(2026, 3, 8))).toBe(23 * 3600 * 1000);
    expect(localCalendar.dayEnd(local(2026, 11, 1)) - localCalendar.startOfDay(local(2026, 11, 1))).toBe(25 * 3600 * 1000);

    const ninety = rangeFor({ range: "90d" }, now);
    expect(ninety.days).toBe(90);
    expect(rangeFor({ range: "unknown" }, now).preset).toBe("30d");

    const custom = rangeFor({ range: "custom", custom: { from: "2026-02-27", to: "2026-03-02" } }, now);
    expect(custom.preset).toBe("custom");
    expect(custom.from).toBe(local(2026, 2, 27));
    expect(custom.to).toBe(local(2026, 3, 3));
    expect(custom.days).toBe(4);

    const single = rangeFor({ range: "custom", custom: { from: "2026-03-02", to: "2026-03-02" } }, now);
    expect(single.days).toBe(1);

    for (const bad of [
      { range: "custom", custom: null },
      { range: "custom", custom: { from: "nope", to: "2026-03-02" } },
      { range: "custom", custom: { from: "2026-02-30", to: "2026-03-02" } },
      { range: "custom", custom: { from: "2026-03-03", to: "2026-03-02" } },
    ]) {
      const fallback = rangeFor(bad, now);
      expect(fallback.preset).toBe("30d");
      expect(fallback.days).toBe(30);
    }

    const allEmpty = rangeFor({ range: "all" }, now);
    expect(allEmpty.from).toBe(local(2026, 3, 9));
    expect(allEmpty.to).toBe(local(2026, 3, 11));
    expect(allEmpty.days).toBe(2);

    const allHistory = rangeFor({ range: "all" }, now, localCalendar, {
      events: [{ at: "2026-01-05T05:00:00Z" }, { at: "2026-01-02T05:00:00Z" }, { at: "bad" }],
    });
    expect(allHistory.from).toBe(localCalendar.startOfDay(Date.parse("2026-01-02T05:00:00Z")));
    expect(allHistory.to).toBe(local(2026, 3, 11));
    expect(allHistory.days).toBe(68);

    const futureOnly = rangeFor({ range: "all" }, now, localCalendar, {
      events: [{ at: new Date(local(2026, 3, 20)).toISOString() }],
    });
    expect(futureOnly.from).toBe(local(2026, 3, 10));
    expect(futureOnly.to).toBe(local(2026, 3, 11));
    const badEvents = rangeFor({ range: "all" }, now, localCalendar, { events: [{ at: "nope" }] });
    expect(badEvents.days).toBe(2);

    // A custom calendar seam is honoured even when frozen localCalendar is not enough.
    const shifted = {
      startOfDay: (ms: number) => localCalendar.startOfDay(ms),
      addDays: (ms: number, n: number) => localCalendar.addDays(ms, n),
      dayKey: (ms: number) => localCalendar.dayKey(ms),
      dayEnd: (ms: number) => localCalendar.dayEnd(ms),
    };
    expect(rangeFor({ range: "7d" }, now, shifted).days).toBe(7);
    expect(rangeFor({ range: "7d" }, now, null as any).days).toBe(7);
    expect(RANGES.map((r) => r.id)).toEqual(["7d", "30d", "90d", "all", "custom"]);
  });

  test("previousRange is the equal-length local-day window before the range", () => {
    const now = local(2026, 3, 10, 15);
    const week = rangeFor({ range: "7d" }, now);
    const prev = previousRange(week);
    expect(prev.from).toBe(local(2026, 2, 25));
    expect(prev.to).toBe(week.from);
    expect(prev.days).toBe(7);
    const custom = rangeFor({ range: "custom", custom: { from: "2026-03-01", to: "2026-03-03" } }, now);
    expect(previousRange(custom, null as any).from).toBe(local(2026, 2, 26));
    expect(previousRange(custom).to).toBe(local(2026, 3, 1));
  });
});

describe("report preferences", () => {
  test("report preferences round-trip per project through a stub storage and fall back on corrupt data", () => {
    const storage = memory();
    expect(reportKey("acme/tools")).toBe("harness:report:acme/tools");
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "30d", custom: null, compare: false });
    const saved = saveReportPrefs(storage, "acme/tools", {
      range: "custom",
      custom: { from: "2026-03-01", to: "2026-03-03" },
      compare: true,
    });
    expect(saved).toEqual({ range: "custom", custom: { from: "2026-03-01", to: "2026-03-03" }, compare: true });
    expect(loadReportPrefs(storage, "acme/tools")).toEqual(saved);
    expect(storage.entries.get("harness:report:acme/tools")).toContain('"compare":true');
    saveReportPrefs(storage, "other/repo", { range: "7d", custom: null, compare: false });
    expect(loadReportPrefs(storage, "other/repo")).toEqual({ range: "7d", custom: null, compare: false });
    expect(loadReportPrefs(storage, "acme/tools")).toEqual(saved);

    for (const raw of ["{oops", "null", "[]", '"30d"', "42"]) {
      storage.setItem("harness:report:acme/tools", raw);
      expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "30d", custom: null, compare: false });
    }
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "bad", custom: "x", compare: "yes" }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "30d", custom: null, compare: false });
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "custom", custom: { from: "2026-03-03", to: "2026-03-01" } }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "custom", custom: null, compare: false });
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "90d", custom: [], compare: true }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "90d", custom: null, compare: true });

    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } };
    expect(loadReportPrefs(broken, "acme/tools")).toEqual({ range: "30d", custom: null, compare: false });
    expect(normalizeReportPrefs(null)).toEqual({ range: "30d", custom: null, compare: false });
    expect(saveReportPrefs(null, "acme/tools", null)).toEqual({ range: "30d", custom: null, compare: false });
  });
});
