import { afterAll, describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import {
  RANGES,
  loadReportPrefs,
  localCalendar,
  normalizeReportPrefs,
  previousRange,
  rangeFor,
  reportKey,
  reportQuery,
  saveReportPrefs,
  adaptReport,
  fetchReport,
  headlineModel,
  throughputSeries,
  cfdChartHTML,
  throughputChartHTML,
  reportControlsHTML,
  headlineStripHTML,
  reportPageModel,
  reportPageHTML,
  changedChartWidths,
} from "../src/report";
import { cfdSeries } from "../src/cfd";
import { reportInputs } from "../src/retries";
import { cycleInputs } from "../src/cycletime";
import { flowModel } from "../src/flow";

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
const isoLocal = (y: number, m: number, d: number, h = 0) => new Date(local(y, m, d, h)).toISOString();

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
    expect(rangeFor({ range: "unknown" }, now).preset).toBe("default");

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
      expect(fallback.preset).toBe("default");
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

  test("default range follows the first recorded event capped at 30 days", () => {
    const now = local(2026, 3, 10, 15);
    const capFrom = local(2026, 2, 9);
    const empty = rangeFor(null, now);
    expect(empty).toEqual({ preset: "default", from: capFrom, to: local(2026, 3, 11), days: 30, label: empty.label });
    expect(empty.label).toContain("Feb");

    const sixDays = rangeFor(null, now, localCalendar, {
      events: [{ at: isoLocal(2026, 3, 5, 9) }, { at: isoLocal(2026, 3, 8, 9) }],
    });
    expect(sixDays.preset).toBe("default");
    expect(sixDays.from).toBe(local(2026, 3, 5));
    expect(sixDays.to).toBe(local(2026, 3, 11));
    expect(sixDays.days).toBe(6);

    const sixtyDays = rangeFor({ range: null }, now, localCalendar, {
      events: [{ at: isoLocal(2026, 1, 15, 9) }],
    });
    expect(sixtyDays.preset).toBe("default");
    expect(sixtyDays.from).toBe(capFrom);
    expect(sixtyDays.to).toBe(local(2026, 3, 11));
    expect(sixtyDays.days).toBe(30);

    const future = rangeFor({ range: null }, now, localCalendar, {
      events: [{ at: isoLocal(2026, 3, 20, 9) }],
    });
    expect(future.from).toBe(capFrom);
    expect(future.to).toBe(local(2026, 3, 11));

    const malformed = rangeFor({ range: null }, now, localCalendar, { events: [{ at: "bad" }, null] });
    expect(malformed.from).toBe(capFrom);
    expect(malformed.days).toBe(30);
    const badCustom = rangeFor({ range: "custom", custom: { from: "2026-03-03", to: "2026-03-02" } }, now, localCalendar, {
      events: [{ at: isoLocal(2026, 3, 5, 9) }],
    });
    expect(badCustom.preset).toBe("default");
    expect(badCustom.from).toBe(local(2026, 3, 5));
    expect(badCustom.days).toBe(6);
  });

  test("saved 30d stays exact while the default leaves explicit choices untouched", () => {
    const now = local(2026, 3, 10, 15);
    const history = { events: [{ at: isoLocal(2026, 2, 20, 9) }] };
    const saved = rangeFor({ range: "30d" }, now, localCalendar, history);
    expect(saved.preset).toBe("30d");
    expect(saved.from).toBe(local(2026, 2, 9));
    expect(saved.to).toBe(local(2026, 3, 11));
    expect(saved.days).toBe(30);

    expect(rangeFor({ range: "7d" }, now, localCalendar, history)).toMatchObject({ preset: "7d", from: local(2026, 3, 4), days: 7 });
    expect(rangeFor({ range: "90d" }, now, localCalendar, history).days).toBe(90);
    expect(rangeFor({ range: "all" }, now, localCalendar, history).from).toBe(local(2026, 2, 20));
    expect(rangeFor({ range: "custom", custom: { from: "2026-03-01", to: "2026-03-03" } }, now, localCalendar, history)).toMatchObject({
      preset: "custom",
      from: local(2026, 3, 1),
      to: local(2026, 3, 4),
    });
    expect(normalizeReportPrefs({ range: "30d" })).toEqual({ range: "30d", custom: null, compare: false });
    expect(normalizeReportPrefs({ range: "unknown" })).toEqual({ range: null, custom: null, compare: false });
    expect(normalizeReportPrefs(undefined)).toEqual({ range: null, custom: null, compare: false });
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
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: null, custom: null, compare: false });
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
      expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: null, custom: null, compare: false });
    }
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "bad", custom: "x", compare: "yes" }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: null, custom: null, compare: false });
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "custom", custom: { from: "2026-03-03", to: "2026-03-01" } }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "custom", custom: null, compare: false });
    storage.setItem("harness:report:acme/tools", JSON.stringify({ range: "90d", custom: [], compare: true }));
    expect(loadReportPrefs(storage, "acme/tools")).toEqual({ range: "90d", custom: null, compare: true });

    const broken = { getItem: () => { throw new Error("denied"); }, setItem: () => { throw new Error("denied"); } };
    expect(loadReportPrefs(broken, "acme/tools")).toEqual({ range: null, custom: null, compare: false });
    expect(normalizeReportPrefs(null)).toEqual({ range: null, custom: null, compare: false });
    expect(saveReportPrefs(null, "acme/tools", null)).toEqual({ range: null, custom: null, compare: false });
  });
});

describe("report query and history adaptation", () => {
  test("reportQuery sends project, board and RFC 3339 range boundaries", () => {
    const range = rangeFor({ range: "7d" }, local(2026, 3, 10, 15));
    const q = reportQuery("acme/tools", "build", range);
    expect(q).toBe(
      `/report?project=acme%2Ftools&board=build&from=${encodeURIComponent(new Date(range.from).toISOString())}&to=${encodeURIComponent(new Date(range.to).toISOString())}`,
    );
  });

  test("adaptReport maps opening columns, columns, transitions and closed", () => {
    const board = {
      columns: [
        { id: "plan", action: "human" },
        { id: "build", action: "agent" },
      ],
    };
    const payload = {
      from: "2026-03-01T00:00:00Z",
      to: "2026-03-08T00:00:00Z",
      columns: ["plan", "build"],
      markers: [{ sha: "abc", at: "2026-03-02T00:00:00Z", subject: "s", paths: [] }],
      cards: [
        {
          id: "c1",
          opening_column: "plan",
          events: [
            { kind: "transition", at: "2026-03-02T00:00:00Z", from: "plan", to: "build" },
            { kind: "rework", at: "2026-03-03T00:00:00Z", column: "build", to: "plan" },
            { kind: "failed", at: "2026-03-02T01:00:00Z", column: "build" },
            { kind: "transition", at: "2026-03-04T00:00:00Z", to: "closed" },
            { kind: "restart", at: "2026-03-04T01:00:00Z", column: "plan", to: "build" },
          ],
        },
        { id: "c2", opening_column: "build", events: [] },
      ],
    };
    const history = adaptReport(payload, board);
    expect(history.columns).toEqual([
      { id: "plan", label: "Plan", action: "human" },
      { id: "build", label: "Build", action: "agent" },
      { id: "closed", label: "Closed", action: null },
    ]);
    expect(history.opening).toEqual({ c1: "plan", c2: "build" });
    expect(history.events).toEqual([
      { at: "2026-03-02T00:00:00Z", card: "c1", from: "plan", to: "build", kind: "transition" },
      { at: "2026-03-03T00:00:00Z", card: "c1", from: "build", to: "plan", kind: "rework" },
      { at: "2026-03-04T00:00:00Z", card: "c1", from: "", to: "closed", kind: "transition" },
    ]);
    expect(history.markers).toHaveLength(1);
    expect(history.from).toBe("2026-03-01T00:00:00Z");

    const fallback = adaptReport(
      { columns: ["plan"], cards: [{ id: "a", opening_column: "plan", events: null }] },
      null,
    );
    expect(fallback.columns).toEqual([{ id: "plan", label: "Plan", action: null }]);
    expect(fallback.events).toEqual([]);
    expect(fallback.markers).toEqual([]);
    expect(fallback.from).toBe("");
    const reworkFirst = adaptReport(
      { cards: [{ id: "a", opening_column: "build", events: [{ kind: "rework", at: "x", to: "plan" }, { kind: "transition", at: "y" }] }] },
      { columns: [] },
    );
    expect(reworkFirst.events).toEqual([{ at: "x", card: "a", from: "", to: "plan", kind: "rework" }]);
  });

  test("adaptReport ignores run summaries, answer notes and draft_count", () => {
    const board = {
      columns: [
        { id: "plan", action: "human" },
        { id: "build", action: "agent" },
      ],
    };
    const plain = {
      from: "2026-03-01T00:00:00Z",
      to: "2026-03-08T00:00:00Z",
      columns: ["plan", "build"],
      markers: [],
      cards: [
        {
          id: "c1",
          opening_column: "plan",
          events: [
            { kind: "transition", at: "2026-03-02T00:00:00Z", from: "plan", to: "build" },
            { kind: "transition", at: "2026-03-04T00:00:00Z", from: "build", to: "closed" },
          ],
        },
      ],
    };
    const payload = {
      ...plain,
      draft_count: 7,
      cards: [
        {
          id: "c1",
          opening_column: "plan",
          events: [
            { kind: "transition", at: "2026-03-02T00:00:00Z", from: "plan", to: "build" },
            { kind: "answer", at: "2026-03-03T00:00:00Z", column: "build", pass: true, note: "secret note" },
            { kind: "failed", at: "2026-03-03T12:00:00Z", column: "build", note: "ignored note" },
            { kind: "transition", at: "2026-03-04T00:00:00Z", from: "build", to: "closed" },
          ],
          runs: [
            {
              column: "build",
              step: "action",
              kind: "action",
              attempt: 1,
              outcome: "interrupted",
              model: "p/m",
              started_at: "2026-03-02T01:00:00Z",
              ended_at: "2026-03-02T01:01:00Z",
              summary: "server stopped before the run reported",
            },
            {
              column: "build",
              step: "gate",
              kind: "gate",
              attempt: 2,
              outcome: "stuck",
              model: "",
              started_at: "2026-03-03T01:00:00Z",
              ended_at: "2026-03-03T01:01:00Z",
              summary: "failed summary",
            },
          ],
        },
      ],
    };
    const history = adaptReport(payload, board);
    const oldHistory = adaptReport(plain, board);
    expect(history).toEqual(oldHistory);
    expect(history).toEqual({
      from: "2026-03-01T00:00:00Z",
      to: "2026-03-08T00:00:00Z",
      columns: [
        { id: "plan", label: "Plan", action: "human" },
        { id: "build", label: "Build", action: "agent" },
        { id: "closed", label: "Closed", action: null },
      ],
      opening: { c1: "plan" },
      events: [
        { at: "2026-03-02T00:00:00Z", card: "c1", from: "plan", to: "build", kind: "transition" },
        { at: "2026-03-04T00:00:00Z", card: "c1", from: "build", to: "closed", kind: "transition" },
      ],
      markers: [],
    });
    expect(Object.keys(history).sort()).toEqual(["columns", "events", "from", "markers", "opening", "to"]);
    expect(JSON.stringify(history)).not.toContain("server stopped before the run reported");
    expect(JSON.stringify(history)).not.toContain("secret note");
    expect(JSON.stringify(history)).not.toContain("failed summary");
    const range = rangeFor({ range: "7d" }, local(2026, 3, 5, 12));
    expect(throughputSeries(history, range)).toEqual(throughputSeries(oldHistory, range));
    expect(cfdSeries(history, range)).toEqual(cfdSeries(oldHistory, range));
    expect(flowModel({ columns: history.columns, events: history.events })).toEqual(
      flowModel({ columns: oldHistory.columns, events: oldHistory.events }),
    );
  });

  test("adaptReport rejects malformed payloads and missing opening_column", () => {
    expect(() => adaptReport(null)).toThrow(/malformed report/);
    expect(() => adaptReport({})).toThrow(/malformed report/);
    expect(() => adaptReport({ cards: [{}] })).toThrow(/missing opening_column/);
    expect(() => adaptReport({ cards: [{ id: "c1" }] })).toThrow(/missing opening_column for c1/);
    expect(() => adaptReport({ cards: [{ id: "c1", opening_column: "" }] })).toThrow(/missing opening_column for c1/);
  });

  test("fetchReport fetches once and adapts against the snapshot", async () => {
    let calls = 0;
    let seen = null;
    const history = await fetchReport(
      "acme/tools",
      "build",
      { from: local(2026, 3, 1), to: local(2026, 3, 8) },
      {
        snapshot: { columns: [{ id: "plan", action: "human" }] },
        origin: "http://example.test",
        api: async (project, board, range, opts) => {
          calls++;
          seen = { project, board, range, opts };
          return { from: "a", to: "b", cards: [{ id: "c1", opening_column: "plan", events: [] }] };
        },
      },
    );
    expect(calls).toBe(1);
    expect(seen!.project).toBe("acme/tools");
    expect(seen!.board).toBe("build");
    expect(seen!.opts).toEqual({ origin: "http://example.test" });
    expect(history.opening).toEqual({ c1: "plan" });
    expect(history.columns[0]).toEqual({ id: "plan", label: "Plan", action: "human" });
    await expect(fetchReport("p", "b", { from: 0, to: 1 })).rejects.toThrow(/not configured/);
  });
});

describe("throughput", () => {
  test("throughputSeries buckets by day for ranges up to 31 days and by week beyond", () => {
    const now = local(2026, 12, 31, 12);
    const month = rangeFor({ range: "30d" }, now);
    const history = {
      events: [
        { at: isoLocal(2026, 12, 2, 9), card: "a", to: "closed", kind: "transition" },
        { at: isoLocal(2026, 12, 2, 10), card: "b", to: "closed", kind: "transition" },
        { at: isoLocal(2026, 12, 20, 10), card: "c", to: "closed" },
        { at: isoLocal(2026, 12, 21, 10), card: "d", to: "canceled", kind: "transition" },
        { at: isoLocal(2026, 12, 21, 11), card: "e", to: "closed", kind: "rework" },
        { at: "bad", card: "f", to: "closed" },
        { at: isoLocal(2027, 1, 5, 10), card: "g", to: "closed" },
      ],
    };
    const daily = throughputSeries(history, month);
    expect(daily.bucket).toBe("day");
    expect(daily.buckets).toHaveLength(30);
    expect(daily.total).toBe(3);
    expect(daily.n).toBe(3);
    expect(daily.buckets[0]).toEqual({
      from: local(2026, 12, 2),
      to: local(2026, 12, 3),
      label: "2 Dec",
      count: 2,
    });
    expect(daily.buckets[18].count).toBe(1);
    expect(daily.buckets.filter((b) => b.count > 0).map((b) => b.label)).toEqual(["2 Dec", "20 Dec"]);

    const quarter = rangeFor({ range: "90d" }, now);
    const weekly = throughputSeries(history, quarter);
    expect(weekly.bucket).toBe("week");
    expect(weekly.buckets.length).toBe(Math.ceil(quarter.days / 7));
    expect(weekly.buckets[0].from).toBe(quarter.from);
    expect(weekly.buckets[0].to).toBe(localCalendar.addDays(quarter.from, 7));
    expect(weekly.buckets.reduce((n, b) => n + b.count, 0)).toBe(3);
    expect(weekly.n).toBe(3);
    const last = weekly.buckets[weekly.buckets.length - 1];
    expect(last.to).toBe(quarter.to);
    expect(weekly.buckets[0].label).toBe("3 Oct");

    const allHistory = {
      events: [...history.events, { at: isoLocal(2026, 10, 1, 9), card: "z", to: "closed", kind: "transition" }],
    };
    const all = throughputSeries(allHistory, rangeFor({ range: "all" }, now, localCalendar, allHistory));
    expect(all.bucket).toBe("week");
    expect(all.n).toBe(4);
    expect(throughputSeries(history, month, localCalendar, { bucket: "week" }).bucket).toBe("week");
    expect(throughputSeries(history, month, null as any, { bucket: "day" }).total).toBe(3);
    expect(throughputSeries(null as any, month).total).toBe(0);
    const short = throughputSeries({ events: [] }, rangeFor({ range: "custom", custom: { from: "2026-12-20", to: "2026-12-21" } }, now));
    expect(short.buckets).toHaveLength(2);
    expect(short.n).toBe(0);
    // Crossing year boundary labels include the year.
    const cross = rangeFor({ range: "custom", custom: { from: "2026-12-30", to: "2027-01-02" } }, now);
    const crossSeries = throughputSeries(history, cross);
    expect(crossSeries.buckets[0].label).toBe("30 Dec 2026");
    // Non-finite numeric timestamp is skipped.
    expect(throughputSeries({ events: [{ at: NaN, to: "closed" }] }, short).total).toBe(0);
  });
});

describe("headline model", () => {
  test("headlineModel keeps four cells, pending placeholders and compare delta", () => {
    const base = throughputSeries(
      { events: [{ at: isoLocal(2026, 12, 2, 9), to: "closed", kind: "transition" }] },
      rangeFor({ range: "7d" }, local(2026, 12, 5, 12)),
    );
    const off = headlineModel({ throughput: base });
    expect(off.cells.map((c: any) => c.key)).toEqual(["throughput", "p50", "retries", "rework"]);
    expect(off.cells[0].value).toBe("1");
    expect(off.cells[0].pending).toBe(false);
    expect(off.cells.slice(1).map((c: any) => c.value)).toEqual(["—", "—", "—"]);
    expect(off.cells.slice(1).every((c: any) => c.pending)).toBe(true);
    expect(off.n).toBe(1);
    expect(off.prevN).toBe(0);
    expect(off.compare).toBe(false);
    expect(off.cells[0].delta).toBeNull();
    expect(off.cells[0].text).toBe("");
    expect(off.small).toBe(true);
    expect(off.empty).toBe(false);
    expect(off.note).toBe("n = 1");
    expect(off.trend).toBeNull();

    const on = headlineModel({
      throughput: base,
      previous: { ...base, n: 0, total: 0 },
      compare: true,
    });
    expect(on.compare).toBe(true);
    expect(on.cells[0].delta).toBe(1);
    expect(on.cells[0].better).toBe(true);
    expect(on.cells[0].text).toContain("vs previous");
    expect(on.cells[0].text).toContain("↑");
    const same = headlineModel({ throughput: base, previous: base, compare: true });
    expect(same.cells[0].delta).toBe(0);
    expect(same.cells[0].text).toBe("no change");
    expect(same.cells[0].better).toBeNull();
    const down = headlineModel({ throughput: { ...base, n: 0, total: 0 }, previous: base, compare: true });
    expect(down.cells[0].delta).toBe(-1);
    expect(down.cells[0].better).toBe(false);
    expect(down.cells[0].text).toContain("↓");
    expect(down.empty).toBe(true);
    expect(down.note).toBe("No cards closed in this range");

    const enough = headlineModel({
      throughput: {
        buckets: [{ count: 2 }, { count: 3 }],
        total: 5,
        n: 5,
      },
      previous: { total: 4 },
      compare: true,
      smallN: 5,
    });
    expect(enough.small).toBe(false);
    expect(enough.trend).toBe("5 cards closed");
    expect(enough.prevN).toBe(4);
    expect(headlineModel().cells).toHaveLength(4);
    expect(headlineModel({ throughput: { buckets: [{ count: 1 }], total: 1 }, previous: { total: 2 } }).prevN).toBe(2);
  });

  test("headline strip gives all four tiles a sparkline and n in the label line", () => {
    const now = local(2026, 12, 5, 12);
    const range = rangeFor({ range: "7d" }, now);
    const raw = {
      columns: [
        { id: "plan", title: "Plan", action: "human" },
        { id: "build", title: "Build", action: "agent" },
      ],
      cards: [
        {
          id: "c1",
          title: "One",
          estimate: "s",
          events: [
            { kind: "transition", at: isoLocal(2026, 12, 2, 9), from: "draft", to: "plan", sub_column: "ready" },
            { kind: "rework", at: isoLocal(2026, 12, 2, 11), column: "build", to: "build" },
            { kind: "transition", at: isoLocal(2026, 12, 3, 9), from: "plan", to: "build", sub_column: "ready" },
            { kind: "transition", at: isoLocal(2026, 12, 3, 12), from: "release", to: "deps" },
            { kind: "transition", at: isoLocal(2026, 12, 4, 9), from: "build", to: "closed" },
          ],
        },
      ],
    };
    const retries = reportInputs(raw, range);
    const cycle = cycleInputs(raw, range);
    const base = throughputSeries({ events: [{ at: isoLocal(2026, 12, 4, 9), to: "closed", kind: "transition" }] }, range);
    const h = headlineModel({ throughput: base, retries, cycle, previous: base, compare: true });
    const byKey = Object.fromEntries(h.cells.map((cell: any) => [cell.key, cell]));
    expect(byKey.p50.label).toBe("p50 delivery");
    expect(byKey.p50.n).toBe(1);
    expect(byKey.p50.value).not.toBe("—");
    expect(byKey.p50.spark.length).toBeGreaterThan(0);
    expect(byKey.p50.deltaText).toBe("");
    expect(byKey.retries.label).toBe("Retries per card");
    expect(byKey.retries.n).toBe(1);
    expect(byKey.retries.value).toBe("1");
    expect(byKey.retries.spark.length).toBeGreaterThan(0);
    expect(byKey.retries.deltaText).toBe("");
    expect(byKey.rework.value).toBe("100%");
    expect(byKey.rework.n).toBe(1);

    const strip = headlineStripHTML(h);
    expect(strip).toContain("Throughput · n = 1");
    expect(strip).toContain("p50 delivery · n = 1");
    expect(strip).toContain("Retries per card · n = 1");
    expect(strip).toContain("Rework rate · n = 1");
    expect((strip.match(/class="headline-spark"/g) || []).length).toBe(4);
    expect(strip).not.toMatch(/class="headline-delta[^"]*">[^<]*n = /);
    expect(strip).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
  });
});

describe("report markup", () => {
  const historyFor = () => ({
    columns: [
      { id: "plan", label: "Plan", action: "human" },
      { id: "build", label: "Build", action: "agent" },
      { id: "closed", label: "Closed", action: null },
    ],
    opening: { c1: "plan", c2: "build" },
    events: [
      { at: isoLocal(2026, 12, 2, 9), card: "c1", from: "plan", to: "build", kind: "transition" },
      { at: isoLocal(2026, 12, 3, 9), card: "c2", from: "build", to: "closed", kind: "transition" },
      { at: isoLocal(2026, 12, 4, 9), card: "c1", from: "build", to: "closed", kind: "transition" },
    ],
    markers: [],
  });
  const range = rangeFor({ range: "7d" }, local(2026, 12, 5, 12));
  const editorialFixture = () => {
    const history = historyFor();
    const prefs = { range: "7d", custom: null, compare: false };
    const raw = {
      columns: [
        { id: "plan", title: "Plan", action: "human" },
        { id: "build", title: "Build", action: "agent" },
      ],
      cards: [
        {
          id: "c1",
          title: "One",
          estimate: "s",
          events: [
            { kind: "transition", at: isoLocal(2026, 12, 2, 9), from: "draft", to: "plan", sub_column: "ready" },
            { kind: "rework", at: isoLocal(2026, 12, 2, 11), column: "build", to: "build" },
            { kind: "transition", at: isoLocal(2026, 12, 3, 9), from: "plan", to: "build", sub_column: "ready" },
            { kind: "transition", at: isoLocal(2026, 12, 3, 12), from: "release", to: "deps" },
            { kind: "transition", at: isoLocal(2026, 12, 4, 9), from: "build", to: "closed" },
          ],
        },
      ],
    };
    const retries = reportInputs(raw, range);
    const cycle = cycleInputs(raw, range);
    const flow = flowModel({ columns: history.columns, events: history.events, metrics: { retries, cycle } });
    const model = reportPageModel({ history, range, prefs, retries, cycle, flow, burnupCards: raw.cards, clock: "delivery" });
    const page = reportPageHTML({
      ...model,
      burnup: { selection: { mode: "all" }, match: { matched: ["c1"] }, days: [] },
    });
    return { raw, retries, cycle, flow, model, page };
  };

  test("chart markup draws through charts primitives and contains no colour literals", () => {
    const history = historyFor();
    const cfd = cfdSeries(history, range);
    const cfdHtml = cfdChartHTML(cfd, { label: range.label });
    expect(cfdHtml).toContain('class="chart"');
    expect(cfdHtml).toContain('class="chart-area"');
    expect(cfdHtml).toContain('class="chart-grid"');
    expect(cfdHtml).toContain('class="chart-baseline"');
    expect(cfdHtml).toContain('class="chart-label chart-direct-label"');
    expect(cfdHtml).toContain("View as table");
    expect(cfdHtml).toContain('class="chart-table"');
    expect(cfdHtml).toContain('role="img"');
    expect(cfdHtml).toContain("var(--chart-");
    expect(cfdHtml).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
    expect(cfdHtml).not.toContain("<rect");

    const throughput = throughputSeries(history, range);
    const barsHtml = throughputChartHTML(throughput, { label: range.label });
    expect(barsHtml).toContain('class="chart-bar"');
    expect(barsHtml).toContain('class="chart-grid"');
    expect(barsHtml).toContain('class="chart-baseline"');
    expect(barsHtml).toContain('role="img"');
    expect(barsHtml).toContain("var(--moss)");
    expect(barsHtml).toContain("View as table");
    expect(barsHtml).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
    expect(barsHtml).not.toContain("<rect");

    const controls = reportControlsHTML({ range: "30d", custom: null, compare: false }, range);
    const headline = headlineStripHTML(headlineModel({ throughput }));
    const page = reportPageHTML(
      reportPageModel({ history, range, prefs: { range: "30d", custom: null, compare: false } }),
    );
    for (const html of [controls, headline, page]) {
      expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
    }
    expect(controls).toContain('data-range="all" aria-pressed="false">All</button>');
    expect(controls).toContain('data-range="custom" aria-pressed="false">Custom</button>');
    expect(headline).toContain('class="headline"');
    expect(headline).toContain('class="headline headline-pending"');
    expect(headline).toContain("—");
  });

  test("changedChartWidths reports only widths that changed", () => {
    expect(changedChartWidths({ cfd: 480, throughput: 480 }, { cfd: 960, throughput: 480 })).toEqual({ cfd: 960 });
    expect(changedChartWidths({}, { cfd: 480, throughput: 960 })).toEqual({ cfd: 480, throughput: 960 });
    expect(changedChartWidths({ cfd: 480 }, { cfd: 480.4 })).toEqual({});
    expect(changedChartWidths({ cfd: 480 }, { cfd: 481 })).toEqual({ cfd: 481 });
  });

  test("changedChartWidths ignores unchanged and invalid widths", () => {
    expect(changedChartWidths({ cfd: 480 }, { cfd: 480 })).toEqual({});
    expect(changedChartWidths(null, { cfd: 0, throughput: -1, burnup: NaN, flow: Infinity, retries: "900", cycle: null })).toEqual({});
    expect(changedChartWidths([], [])).toEqual({});
    expect(changedChartWidths({ cfd: "bad", throughput: 0, burnup: NaN }, { cfd: 480, throughput: 900, burnup: 500 })).toEqual({ cfd: 480, throughput: 900, burnup: 500 });
    expect(changedChartWidths({ cfd: 480 }, { cfd: 480, flow: 0 })).toEqual({});
  });

  test("CFD and throughput charts fit 480, 960 and 1280 without clipped labels", () => {
    const days = Array.from({ length: 30 }, (_, i) => `2026-11-${String(i + 1).padStart(2, "0")}`);
    const columns = [
      { label: "Plan", values: new Array(30).fill(4) },
      { label: "Build", values: new Array(30).fill(3) },
      { label: "Review", values: new Array(30).fill(2) },
      { label: "Closed", values: new Array(30).fill(1) },
    ];
    const cfd = { days, columns, finding: "Stable flow", n: 10, maxY: 10 };
    const counts = [];
    for (const width of [480, 960, 1280]) {
      const cfdHtml = cfdChartHTML(cfd, { width });
      expect(cfdHtml).toContain('data-chart-measure="cfd"');
      expect(cfdHtml).toContain(`viewBox="0 0 ${width} 220"`);
      expect(cfdHtml).toContain(`width="${width}"`);
      expect((cfdHtml.match(/class="chart-label chart-direct-label"/g) || []).length).toBe(4);
      for (const match of cfdHtml.matchAll(/class="chart-label chart-direct-label" x="([^"]+)"/g)) {
        expect(Number(match[1])).toBeLessThan(width);
      }
      counts.push((cfdHtml.match(/y="188"/g) || []).length);

      const buckets = Array.from({ length: 30 }, (_, i) => ({ label: `${i + 1} Nov`, count: (i % 4) + 1 }));
      const barsHtml = throughputChartHTML({ buckets, n: 75, bucket: "day" }, { width });
      expect(barsHtml).toContain('data-chart-measure="throughput"');
      expect(barsHtml).toContain(`viewBox="0 0 ${width} 220"`);
      expect(barsHtml).toContain(`width="${width}"`);
      const barTicks = barsHtml.match(/y="188"/g) || [];
      expect(barTicks.length).toBeGreaterThanOrEqual(2);
      for (const match of barsHtml.matchAll(/x="(-?[0-9.]+)" y="188"/g)) {
        expect(Number(match[1])).toBeGreaterThan(0);
        expect(Number(match[1])).toBeLessThan(width);
      }
    }
    expect(counts[0]).toBeLessThan(counts[2]);
    expect(cfdChartHTML(cfd, { width: 0 })).toContain('viewBox="0 0 640 220"');
    expect(throughputChartHTML({ buckets: [], n: 0 }, { width: 480 })).toContain('data-chart-measure="throughput"');
    const page = reportPageHTML(reportPageModel({ history: historyFor(), range, prefs: { range: "7d", custom: null, compare: false } }), { cfd: 960, throughput: 960 });
    expect(page).toContain('viewBox="0 0 960 220"');
    const modelWithWidths = { ...reportPageModel({ history: historyFor(), range, prefs: { range: "7d", custom: null, compare: false } }), widths: { cfd: 480 } };
    expect(reportPageHTML(modelWithWidths)).toContain('viewBox="0 0 480 220"');
  });

  test("cfd HTML labels bands directly, omits a legend at five bands and carries role=img with the finding aria-label", () => {
    const five = {
      columns: ["a", "b", "c", "d", "e"].map((id, i) => ({
        id,
        label: `Band ${id.toUpperCase()}`,
        action: i === 0 ? "human" : i === 1 ? "agent" : i === 2 ? "command" : null,
      })),
      opening: { a: "a", b: "b", c: "c", d: "d", e: "e" },
      events: [],
    };
    const cfd = cfdSeries(five, range);
    expect(cfd.columns).toHaveLength(5);
    expect(cfd.n).toBe(5);
    const html = cfdChartHTML(cfd);
    expect((html.match(/class="chart-label chart-direct-label"/g) || []).length).toBe(5);
    expect(html).not.toContain("chart-legend");
    expect(html).toContain(`role="img" aria-label="${cfd.finding}"`);
    expect(html).toContain(`<figcaption class="chart-title">${cfd.finding}</figcaption>`);
    expect(cfd.finding).toBe("Work in progress by column");
    const withHolding = cfdChartHTML({
      ...cfd,
      columns: [...cfd.columns, { id: "closed", label: "Closed", action: null, values: [9, 9, 9, 9, 9, 9, 9] }],
    });
    expect((withHolding.match(/class="chart-label chart-direct-label"/g) || []).length).toBe(5);
    expect(withHolding).not.toContain("Closed");

    const six = {
      columns: [...five.columns, { id: "f", label: "Band F", action: "agent" }],
      opening: { ...five.opening, f: "f" },
      events: [],
    };
    const sixHtml = cfdChartHTML(cfdSeries(six, range));
    expect(sixHtml).toContain("chart-legend");
    expect((sixHtml.match(/class="chart-legend-item"/g) || []).length).toBe(6);

    // Empty series still renders a labelled empty frame and no tick labels.
    const blank = cfdChartHTML({ days: [], columns: [], finding: "", n: 0, maxY: 0 });
    expect(blank).toContain('aria-label="Cumulative flow"');
    expect(blank).not.toContain("chart-direct-label");
    // Short ranges render every day/bucket tick.
    const short = rangeFor({ range: "custom", custom: { from: "2026-12-03", to: "2026-12-04" } }, local(2026, 12, 5, 12));
    expect(cfdChartHTML(cfdSeries(five, short))).toContain("text-anchor=\"start\"");
    expect(throughputChartHTML(throughputSeries({ events: [{ at: isoLocal(2026, 12, 3, 9), to: "closed" }] }, short))).toContain("text-anchor=\"middle\"");
  });

  test("cfd chart marks a quiet lead-in before recorded history", () => {
    const now = local(2026, 12, 25, 12);
    const history = {
      columns: [{ id: "build", label: "Build", action: "agent" }],
      opening: { c1: "build" },
      events: [{ at: isoLocal(2026, 12, 20, 9), card: "c1", from: "draft", to: "build", kind: "transition" }],
    };
    const savedRange = rangeFor({ range: "30d" }, now);
    const saved = cfdSeries(history, savedRange);
    expect(saved.from).toBe(local(2026, 11, 26));
    expect(saved.historyFrom).toBe("2026-12-20");
    const savedHtml = cfdChartHTML(saved, { label: savedRange.label });
    expect(savedHtml).toContain("No history before 20 Dec");
    expect(savedHtml).toContain('<text class="chart-label chart-lead-note" x="4" y="14" text-anchor="start" fill="var(--muted)">No history before 20 Dec</text>');
    expect(savedHtml.indexOf("No history before 20 Dec")).toBeLessThan(savedHtml.indexOf("</svg>"));

    const defaultRange = rangeFor(null, now, localCalendar, history);
    expect(defaultRange.from).toBe(local(2026, 12, 20));
    const defaultSeries = cfdSeries(history, defaultRange);
    expect(defaultSeries.historyFrom).toBeNull();
    expect(cfdChartHTML(defaultSeries, { label: defaultRange.label })).not.toContain("No history before");

    const startsSameDay = cfdSeries(history, rangeFor({ range: "custom", custom: { from: "2026-12-20", to: "2026-12-22" } }, now));
    expect(startsSameDay.historyFrom).toBeNull();
    expect(cfdChartHTML({ ...defaultSeries, historyFrom: "2026-12-20" })).not.toContain("No history before");
    expect(cfdChartHTML({ ...defaultSeries, historyFrom: "2026-12-21" })).toContain("No history before 21 Dec");
    expect(cfdChartHTML({ ...defaultSeries, historyFrom: 42 })).not.toContain("No history before");
    const noEvents = cfdSeries({ columns: [{ id: "build", label: "Build" }], opening: { c1: "build" }, events: [] }, savedRange);
    expect(noEvents.historyFrom).toBeNull();
  });

  test("compare overlay carries its own previous-range n", () => {
    const history = historyFor();
    const prevHistory = {
      columns: [{ id: "plan", label: "Plan", action: "human" }, { id: "build", label: "Build", action: "agent" }],
      opening: { old1: "plan", old2: "plan" },
      events: [{ at: isoLocal(2026, 11, 26, 9), card: "old1", from: "plan", to: "closed", kind: "transition" }],
    };
    const currentCfd = cfdSeries(history, range);
    const previousCfd = cfdSeries(prevHistory, previousRange(range));
    expect(currentCfd.n).toBe(2);
    expect(previousCfd.n).toBe(2);
    const cfdHtml = cfdChartHTML(currentCfd, { compare: true, previous: previousCfd });
    expect(cfdHtml).toContain("chart-area-compare");
    expect(cfdHtml).toContain("prev n = 2");
    expect(cfdHtml).toContain('fill-opacity="0.35"');

    const currentBars = throughputSeries(history, range);
    const prevBars = throughputSeries(prevHistory, previousRange(range));
    expect(currentBars.n).toBe(2);
    expect(prevBars.n).toBe(1);
    const barsHtml = throughputChartHTML(currentBars, { compare: true, previous: prevBars });
    expect(barsHtml).toContain("chart-bar-compare");
    expect(barsHtml).toContain("chart-bar");
    expect(barsHtml).toContain("prev n = 1");
    expect(barsHtml).toContain('aria-label="Throughput, n = 2, prev n = 1"');
    expect(barsHtml).toContain('fill-opacity="0.35"');

    const model = reportPageModel({
      history,
      previousHistory: prevHistory,
      range,
      prefs: { range: "7d", custom: null, compare: true },
    });
    expect(model.previousCfd!.n).toBe(2);
    expect(model.previousThroughput!.n).toBe(1);
    const page = reportPageHTML(model);
    expect(page).toContain('data-report-section="cfd"');
    expect(page).toContain("prev n = 2");
    expect(page).toContain("prev n = 1");
    const throughSection = page.split('data-report-section="throughput"')[1];
    expect(throughSection).toContain("prev n = 1");
    expect(page).toContain("vs previous");
    // Compare with no previous payload still labels prev n = 0.
    expect(cfdChartHTML(currentCfd, { compare: true })).toContain("prev n = 0");
    expect(throughputChartHTML(currentBars, { compare: true })).toContain("prev n = 0");
    expect(throughputChartHTML(currentBars, { compare: true })).toContain('class="chart-bar"');
  });

  test("headline and throughput show empty and small-n states for 0 and 3 closed cards", () => {
    const now = local(2026, 12, 5, 12);
    const emptyHistory = { columns: [{ id: "build", label: "Build", action: "agent" }], opening: {}, events: [] };
    const emptyThroughput = throughputSeries(emptyHistory, range);
    expect(emptyThroughput.n).toBe(0);
    const emptyHtml = throughputChartHTML(emptyThroughput);
    expect(emptyHtml).toContain('<p class="chart-empty">No cards closed in this range</p>');
    expect(emptyHtml).not.toContain("<svg");
    expect(emptyHtml).not.toContain("chart-baseline");
    expect(emptyHtml).toContain('<figcaption class="chart-title">Throughput</figcaption>');
    expect(emptyHtml).toContain("n = 0");
    const emptyHeadline = headlineModel({ throughput: emptyThroughput });
    expect(emptyHeadline.empty).toBe(true);
    expect(emptyHeadline.note).toBe("No cards closed in this range");
    expect(emptyHeadline.cells[0].value).toBe("0");
    expect(emptyHeadline.trend).toBeNull();

    const smallHistory = {
      columns: [{ id: "build", label: "Build", action: "agent" }],
      opening: {},
      events: [
        { at: isoLocal(2026, 12, 2, 9), card: "a", to: "closed", kind: "transition" },
        { at: isoLocal(2026, 12, 3, 9), card: "b", to: "closed", kind: "transition" },
        { at: isoLocal(2026, 12, 4, 9), card: "c", to: "closed", kind: "transition" },
      ],
    };
    const smallThroughput = throughputSeries(smallHistory, range);
    expect(smallThroughput.n).toBe(3);
    const smallHtml = throughputChartHTML(smallThroughput);
    expect(smallHtml).toContain('<figcaption class="chart-title">Throughput</figcaption>');
    expect(smallHtml).toContain("n = 3");
    expect(smallHtml).not.toContain("3 cards closed");
    expect(smallHtml).toContain('role="img" aria-label="Throughput, n = 3"');
    expect(smallHtml).toContain('class="chart-bar"');
    const smallHeadline = headlineModel({ throughput: smallThroughput });
    expect(smallHeadline.small).toBe(true);
    expect(smallHeadline.trend).toBeNull();
    expect(smallHeadline.cells[0].value).toBe("3");
    const smallPage = reportPageHTML(
      reportPageModel({ history: smallHistory, range, now, prefs: { range: "7d", custom: null, compare: false } }),
    );
    expect(smallPage).toContain("n = 3");
    expect(smallPage).not.toContain("3 cards closed");
  });

  test("the report page composes the headline strip and both chart sections", () => {
    const history = historyFor();
    const prefs = { range: "custom", custom: { from: "2026-11-29", to: "2026-12-05" }, compare: false };
    const customRange = rangeFor(prefs, local(2026, 12, 5, 12));
    const model = reportPageModel({ history, range: customRange, prefs });
    expect(model.range).toBe(customRange);
    expect(model.previousRange.preset).toBe("custom");
    const page = reportPageHTML(model);
    expect(page).toContain('<div class="report-body">');
    expect(page).toContain('class="report-controls"');
    expect(page).toContain('data-report-custom="from" value="2026-11-29"');
    expect(page).toContain('data-report-custom="to" value="2026-12-05"');
    expect(page).toContain('class="report-headline"');
    expect((page.match(/class="headline(?: headline-pending)?"/g) || []).length).toBe(4);
    expect(page).not.toContain("report-section-head");
    expect(page).not.toContain("report-section-title");
    expect(page).toContain('class="report-grid-2 report-flow-pair"');
    expect(page).toContain('data-chart="cfd"');
    expect(page).toContain('data-chart="throughput"');
    expect(page).toContain("View as table");
    // Custom controls fall back to the resolved range when the saved custom dates are invalid.
    const invalid = reportControlsHTML({ range: "custom", custom: { from: "bad", to: "worse" }, compare: false }, range);
    expect(invalid).toContain(`value="${localCalendar.dayKey(range.from)}"`);
    expect(invalid).toContain(`value="${localCalendar.dayKey(localCalendar.addDays(range.to, -1))}"`);

    const loading = reportPageHTML(reportPageModel({ loading: true, prefs: { range: "30d", custom: null, compare: false }, now: local(2026, 12, 5, 12) }));
    expect(loading).toContain("Loading report…");
    expect(loading).toContain('class="report-controls"');
    const failed = reportPageModel({ error: "boom <x>", prefs: { range: "30d", custom: null, compare: false }, now: local(2026, 12, 5, 12) });
    const failedHtml = reportPageHTML(failed);
    expect(failedHtml).toContain('class="report-error"');
    expect(failedHtml).toContain("boom &lt;x&gt;");
    expect(failedHtml).toContain('data-action="report-retry">Retry</button>');
    expect(failedHtml).toContain('data-range="30d"');
    // Defensive fallbacks for an empty model leave the controls and empty sections usable.
    expect(reportPageHTML(undefined)).toContain('class="report-controls"');
    expect(reportPageHTML({ prefs: undefined, range: undefined } as any)).toContain('class="report-controls"');
    expect(reportPageHTML({} as any)).toContain('data-chart="throughput"');
    expect(reportPageHTML({ prefs: { range: "7d", custom: null, compare: false }, range, loading: true, error: "ignored" }).toString()).toContain("Loading report…");
    expect(reportControlsHTML({ range: "7d", custom: null, compare: false }, range)).not.toContain("report-custom-range");
    expect(headlineStripHTML(undefined)).toBe('<section class="report-headline" aria-label="Headline figures"></section>');
    expect(reportPageModel().headline.cells).toHaveLength(4);
    expect(reportPageModel({ prefs: { range: "7d", custom: null, compare: true } }).previousRange.preset).toBe("7d");
  });

  test("reportPageHTML composes headline, flow, paired charts, retries, cycle time and burn-up in order", () => {
    const { raw, retries, cycle, flow, model, page } = editorialFixture();
    expect(model.clock).toBe("delivery");
    expect(model.retries).toBe(retries);
    expect(model.cycle).toBe(cycle);
    expect(model.flow).toBe(flow);
    expect(model.burnupCards).toEqual(raw.cards);
    const order = [
      'class="report-headline"',
      'data-report-section="flow"',
      'data-report-section="cfd"',
      'data-report-section="throughput"',
      'data-report-section="retries"',
      'data-report-section="cycle-time"',
      'data-report-section="burnup"',
    ];
    let at = -1;
    for (const token of order) {
      const next = page.indexOf(token);
      expect(next).toBeGreaterThan(at);
      at = next;
    }
    expect(page).toContain('class="report-grid-2 report-flow-pair"');
    expect(page).toContain('class="report-grid-2 report-cycle-top"');
    expect(page).toContain('<span class="report-section-label">Cycle time</span>');
    expect((page.match(/class="report-section-label"/g) || []).length).toBe(1);
    expect(page).not.toContain("retries-small-multiples");
    expect(page).not.toMatch(/#[0-9a-fA-F]{3,8}\b|rgba?\(|hsla?\(/);
  });

  test("report page has exactly one chart title per chart and no duplicate or adjacent headings", () => {
    const { page } = editorialFixture();
    expect(page).not.toContain("report-section-head");
    expect(page).not.toContain("report-section-title");
    expect(page).not.toContain("report-section-meta");
    expect(page).not.toContain("<h2");
    expect(page).not.toContain("<h3");
    const charts = page.match(/class="(?:chart(?: chart-empty)?|flow(?: flow-empty)?)"/g) || [];
    const titles = [...page.matchAll(/class="(?:chart-title|report-section-label)"[^>]*>([^<]+)</g)].map((m) => m[1]);
    expect(charts.length).toBeGreaterThanOrEqual(6);
    expect(page.match(/class="chart-title"/g)?.length).toBe(charts.length);
    expect(new Set(titles).size).toBe(titles.length);
    const subtitles = [...page.matchAll(/class="chart-subtitle"[^>]*>([^<]+)</g)].map((m) => m[1]);
    expect(subtitles.length).toBeGreaterThanOrEqual(4);
    expect(new Set(subtitles).size).toBe(subtitles.length);
    expect(page).not.toMatch(/class="report-section-label"[^>]*>[^<]*Board flow/);
  });

});

describe("Report docs", () => {
  test("ui-ux.md documents the editorial report composition", () => {
    const doc = readFileSync(new URL("../../docs/ui-ux.md", import.meta.url), "utf8");
    const start = doc.indexOf("### Report");
    const end = doc.indexOf("### Pi's output");
    expect(start).toBeGreaterThan(doc.indexOf("### Project panel"));
    expect(end).toBeGreaterThan(start);
    const section = doc.slice(start, end);
    const flat = section.replace(/\s+/g, " ");
    const chartsStart = doc.indexOf("### Charts");
    const chartsEnd = doc.indexOf("### Card anatomy (north star)");
    expect(chartsStart).toBeGreaterThan(0);
    expect(chartsEnd).toBeGreaterThan(chartsStart);
    const charts = doc.slice(chartsStart, chartsEnd).replace(/\s+/g, " ");
    for (const phrase of [
      "four equal headline tiles",
      "2×2 below 720px",
      "full-width hero",
      "stack below 960px",
      "exactly one heading per chart",
      "no section label above a single-chart section",
      "There is exactly one heading per chart",
    ]) {
      expect(charts + " " + flat).toContain(phrase);
    }
    for (const phrase of [
      "one line per column that had any retry in the range",
      "compact cause split beside the chart for the hovered or selected column",
      "No retries:",
      "one horizontal stacked-bar chart on a shared time scale",
      "one labelled row per column in board order",
      "until the selection matches cards",
      "exactly one heading per chart",
    ]) {
      expect(flat).toContain(phrase);
    }
    expect(flat).not.toContain("regular grid of small multiples");
    expect(section).toContain("creates no panel tab");
    expect(section).toContain("Compare with previous period");
    expect(section).toContain("7d, 30d, 90d, All and Custom");
    expect(section).toContain("p50 delivery time, retries per card and rework rate");
    expect(section).toContain("Cumulative flow");
    expect(section).toContain("Throughput");
    expect(section).toContain("**Charts**");
    expect(section).toContain("adds no new visual rules");
    expect(section).toContain("ui/src/charts.js");
    expect(section).toContain("**Burn-up**");
    expect(section).toContain("Burn-down");
    expect(section).toContain("UTC days");
    expect(section).toContain("estimate with `n`");
    expect(section).toContain("harness:burnup:<project>");
    expect(doc).toContain("Chat · Closed <n> · Files");
    expect(doc).not.toContain("Chat · Closed <n> · Files · Report");
  });
});
