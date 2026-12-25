import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import { labelWidth } from "../src/charts";
import {
  addDays,
  burnupEditorHTML,
  burnupForecast,
  burnupHTML,
  burnupTableHTML,
  burnupToggleHTML,
  chartLabel,
  chartModel,
  burnupSeries,
  dayOf,
  eachDay,
  loadSelection,
  matchRefs,
  normalizeView,
  normalizeSelection,
  parseRefs,
  reportCards,
  saveSelection,
  selectCards,
  selectionKey,
} from "../src/burnup";

const card = (id: string, over: Record<string, unknown> = {}) => ({
  id,
  title: `Card ${id}`,
  created_at: "2026-01-01T00:00:00Z",
  closed_at: "",
  estimate: "",
  ...over,
});

const memory = () => {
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
};

describe("burn-up UTC day helpers", () => {
  test("keeps the UTC prefix and rejects invalid or short dates", () => {
    expect(dayOf("2026-01-05T23:59:59Z")).toBe("2026-01-05");
    expect(dayOf("2026-01-05")).toBe("2026-01-05");
    expect(dayOf("2026-02-30T00:00:00Z")).toBe("");
    expect(dayOf("not-a-date")).toBe("");
    expect(dayOf("2026-1-5")).toBe("");
    expect(dayOf("2026-01-0")).toBe("");
    expect(dayOf(undefined as any)).toBe("");
    expect(dayOf(42 as any)).toBe("");
  });

  test("adds days in UTC and returns empty for invalid input", () => {
    expect(addDays("2026-02-28", 1)).toBe("2026-03-01");
    expect(addDays("2026-01-01", -1)).toBe("2025-12-31");
    expect(addDays("2026-01-01", 0)).toBe("2026-01-01");
    expect(addDays("bad", 1)).toBe("");
    expect(addDays("2026-01-01", NaN)).toBe("");
    expect(addDays("2026-01-01", "1" as any)).toBe("");
    expect(addDays("2026-01-01", Number.MAX_VALUE)).toBe("");
  });

  test("enumerates inclusive UTC days and rejects invalid or inverted ranges", () => {
    expect(eachDay("2026-01-01", "2026-01-03")).toEqual(["2026-01-01", "2026-01-02", "2026-01-03"]);
    expect(eachDay("2026-01-03", "2026-01-03")).toEqual(["2026-01-03"]);
    expect(eachDay("2026-01-03", "2026-01-01")).toEqual([]);
    expect(eachDay("", "2026-01-01")).toEqual([]);
    expect(eachDay("2026-01-01", "bad")).toEqual([]);
  });
});

describe("burn-up selection", () => {
  test("parses id refs on commas and whitespace, deduping and preserving order", () => {
    expect(parseRefs(" abc, def\n ghi ,, abc\tJKL ")).toEqual(["abc", "def", "ghi", "JKL"]);
    expect(parseRefs("")).toEqual([]);
    expect(parseRefs("   ")).toEqual([]);
    expect(parseRefs(undefined as any)).toEqual([]);
  });

  test("matches unique prefixes, reports unknown ids and ambiguous prefixes without dropping them", () => {
    const cards = [
      card("abcdef01"),
      card("abcdef02"),
      card("abc99999"),
      card("deadbeef"),
    ];
    const match = matchRefs(cards, ["deadbeef", "abc9", "abc", "zzz", "DEAD", "", 42 as any]);
    expect(match.matched.map((c) => c.id)).toEqual(["deadbeef", "abc99999"]);
    expect(match.ids).toEqual(["deadbeef", "abc99999"]);
    expect(match.unknown).toEqual(["zzz", "42"]);
    expect(match.ambiguous).toEqual([{ ref: "abc", ids: ["abcdef01", "abcdef02", "abc99999"] }]);
    expect(matchRefs(undefined as any, undefined as any)).toEqual({ matched: [], ids: [], unknown: [], ambiguous: [] });
    const emptyId = matchRefs([{ id: "", title: "x" }, { id: null, title: "y" }], [""]);
    expect(emptyId.matched).toEqual([]);
    expect(matchRefs([card("aaa"), card("aab")], ["aaa", "AAA"]).matched.map((c) => c.id)).toEqual(["aaa"]);
  });

  test("selects cards by id union date window and case-insensitive title substring", () => {
    const cards = [
      card("aaaa1111", { title: "Fix login", created_at: "2025-12-31T23:00:00Z" }),
      card("aaaa2222", { title: "Add chart", created_at: "2026-01-02T12:00:00Z" }),
      card("bbbb3333", { title: "CHART polish", created_at: "2026-01-05T12:00:00Z" }),
      card("cccc4444", { title: "Other", created_at: "2026-01-09T12:00:00Z" }),
    ];
    const none = selectCards(cards, { ids: "", from: "", to: "", title: "" });
    expect(none).toEqual({ cards: [], matched: [], ids: [], matchedRefs: [], unknown: [], ambiguous: [] });
    expect(selectCards(undefined as any, undefined as any).ids).toEqual([]);
    expect(selectCards([null, cards[0]] as any, { ids: "aaaa1111", from: "", to: "", title: "" }).ids).toEqual(["aaaa1111"]);

    const union = selectCards(cards, { ids: "cccc", from: "2026-01-01", to: "2026-01-03", title: "chart" });
    expect(union.ids).toEqual(["aaaa2222", "bbbb3333", "cccc4444"]);
    expect(union.matchedRefs.map((c) => c.id)).toEqual(["cccc4444"]);
    expect(union.unknown).toEqual([]);
    expect(union.ambiguous).toEqual([]);

    expect(selectCards(cards, { ids: "", from: "2026-01-04", to: "", title: "" }).ids).toEqual(["bbbb3333", "cccc4444"]);
    expect(selectCards(cards, { ids: "", from: "", to: "2026-01-02", title: "" }).ids).toEqual(["aaaa1111", "aaaa2222"]);
    expect(selectCards(cards, { ids: "", from: "bad", to: "", title: "" }).ids).toEqual([]);
    expect(selectCards(cards, { ids: "", from: "", to: "bad", title: "" }).ids).toEqual([]);
    expect(selectCards(cards, { ids: "", from: "2026-01-05", to: "2026-01-01", title: "" }).ids).toEqual([]);

    const misses = selectCards(cards, { ids: "missing, aa", from: "", to: "", title: "" });
    expect(misses.ids).toEqual([]);
    expect(misses.unknown).toEqual(["missing"]);
    expect(misses.ambiguous).toEqual([{ ref: "aa", ids: ["aaaa1111", "aaaa2222"] }]);
  });

  test("round-trips a selection through a stub storage per project", () => {
    const { store, storage } = memory();
    const selection = { ids: "abc, def", from: "2026-01-01", to: "2026-01-31", title: "Chart" };
    expect(selectionKey("acme/tools")).toBe("harness:burnup:acme/tools");
    expect(loadSelection("acme/tools", storage as any)).toEqual({ ids: "", from: "", to: "", title: "" });
    expect(saveSelection("acme/tools", selection, storage as any)).toEqual(selection);
    expect(JSON.parse(store["harness:burnup:acme/tools"])).toEqual(selection);
    expect(loadSelection("acme/tools", storage as any)).toEqual(selection);
    expect(loadSelection("other", storage as any)).toEqual({ ids: "", from: "", to: "", title: "" });
    expect(loadSelection("acme/tools", null as any)).toEqual({ ids: "", from: "", to: "", title: "" });
    expect(saveSelection("acme/tools", selection, null as any)).toEqual(selection);
  });

  test("normalizes malformed stored selections and swallows storage errors", () => {
    expect(normalizeSelection({ ids: "a", from: 7, to: "b", title: null, extra: "x" })).toEqual({
      ids: "a",
      from: "",
      to: "b",
      title: "",
    });
    expect(normalizeSelection(null)).toEqual({ ids: "", from: "", to: "", title: "" });
    expect(normalizeSelection(["x"] as any)).toEqual({ ids: "", from: "", to: "", title: "" });

    const throwingGet = {
      getItem: () => {
        throw new Error("denied");
      },
    };
    expect(loadSelection("p", throwingGet as any)).toEqual({ ids: "", from: "", to: "", title: "" });

    const malformed = memory();
    malformed.store["harness:burnup:p"] = "{bad json";
    expect(loadSelection("p", malformed.storage as any)).toEqual({ ids: "", from: "", to: "", title: "" });
    malformed.store["harness:burnup:p"] = '"not-an-object"';
    expect(loadSelection("p", malformed.storage as any)).toEqual({ ids: "", from: "", to: "", title: "" });

    const throwingSet = {
      setItem: () => {
        throw new Error("quota");
      },
    };
    expect(() => saveSelection("p", { ids: "x", from: "", to: "", title: "" }, throwingSet as any)).not.toThrow();
  });
});

describe("burn-up data and daily series", () => {
  test("maps report cards to UTC burn-up cards and finds the last close transition", () => {
    const report = {
      cards: [
        {
          id: "c1",
          title: "Closed card",
          estimate: "m",
          created_at: "2026-01-01T10:00:00Z",
          events: [
            { kind: "transition", at: "2026-01-02T10:00:00Z", to: "build" },
            { kind: "transition", at: "2026-01-03T23:00:00Z", to: "closed" },
          ],
        },
        {
          id: "c2",
          title: "Open card",
          estimate: 7,
          created_at: "bad",
          events: [{ kind: "rework", at: "2026-01-04T00:00:00Z", to: "closed" }],
        },
        { id: 3, title: null, created_at: "2026-01-05T00:00:00Z", events: null },
      ],
    };
    expect(reportCards(report)).toEqual([
      { id: "c1", title: "Closed card", created_at: "2026-01-01", closed_at: "2026-01-03", estimate: "m" },
      { id: "c2", title: "Open card", created_at: "", closed_at: "", estimate: "" },
      { id: "", title: "", created_at: "2026-01-05", closed_at: "", estimate: "" },
    ]);
    const invalidClose = reportCards({
      cards: [{ id: "c3", title: "", created_at: "", estimate: "", events: [{ kind: "transition", at: "bad", to: "closed" }] }],
    });
    expect(invalidClose[0].closed_at).toBe("");
    expect(reportCards(undefined as any)).toEqual([]);
  });

  test("counts cards created before the range in scope on the first day and rises when a card is added mid-range", () => {
    const cards = [
      card("before", { created_at: "2025-12-20T00:00:00Z" }),
      card("mid", { created_at: "2026-01-02T08:00:00Z" }),
    ];
    const selection = { ids: "before, mid", from: "", to: "", title: "" };
    const series = burnupSeries(cards, selection, { from: "2026-01-01", to: "2026-01-04" });
    expect(series.days.map((d) => [d.date, d.scope])).toEqual([
      ["2026-01-01", 1],
      ["2026-01-02", 2],
      ["2026-01-03", 2],
      ["2026-01-04", 2],
    ]);
  });

  test("counts closed cards from their close day and computes remaining as scope minus closed", () => {
    const cards = [
      card("early", { created_at: "2025-12-20T00:00:00Z", closed_at: "2026-01-03T18:00:00Z" }),
      card("open", { created_at: "2026-01-01T00:00:00Z", closed_at: "" }),
      card("bad-close", { created_at: "2026-01-01T00:00:00Z", closed_at: "bad" }),
    ];
    const selection = { ids: "early, open, bad-close", from: "", to: "", title: "" };
    const series = burnupSeries(cards, selection, { from: "2026-01-01", to: "2026-01-04" });
    expect(series.days.map((d) => [d.date, d.scope, d.closed, d.remaining, d.closedToday])).toEqual([
      ["2026-01-01", 3, 0, 3, 0],
      ["2026-01-02", 3, 0, 3, 0],
      ["2026-01-03", 3, 1, 2, 1],
      ["2026-01-04", 3, 1, 2, 0],
    ]);
  });

  test("returns no series for an empty or inverted date range", () => {
    const cards = [card("a", { created_at: "2026-01-01T00:00:00Z" })];
    const selection = { ids: "a", from: "", to: "", title: "" };
    expect(burnupSeries(cards, selection, { from: "", to: "" })).toEqual({ days: [] });
    expect(burnupSeries(cards, selection, { from: "2026-01-04", to: "2026-01-01" })).toEqual({ days: [] });
    expect(burnupSeries(cards, selection, { from: "bad", to: "2026-01-01" })).toEqual({ days: [] });
    expect(burnupSeries(cards, selection, "bad" as any)).toEqual({ days: [] });
  });

  test("falls back to the last 30 days ending at the latest report day or today", () => {
    const cards = [card("a", { created_at: "2026-03-01T00:00:00Z" })];
    const series = burnupSeries(cards, { ids: "a", from: "", to: "", title: "" }, null);
    expect(series.days).toHaveLength(30);
    expect(series.days[0].date).toBe("2026-01-31");
    expect(series.days.at(-1)!.date).toBe("2026-03-01");

    const today = dayOf(new Date().toISOString());
    const empty = burnupSeries([], { ids: "", from: "", to: "", title: "" }, undefined);
    expect(empty.days).toHaveLength(30);
    expect(empty.days.at(-1)!.date).toBe(today);
    expect(burnupSeries([null as any, card("empty", { created_at: "", closed_at: "" })], null, null).days).toHaveLength(30);
  });
});

describe("burn-up throughput forecast", () => {
  const daily = (from: string, count: number, closed = 0, remaining = 0, closedToday = 0) =>
    eachDay(from, addDays(from, count - 1)).map((date) => ({
      date,
      scope: closed + remaining,
      closed,
      remaining,
      closedToday,
    }));

  test("projects p50 and p85 dates from the last 14 days of throughput", () => {
    const days = eachDay("2026-02-01", "2026-02-14").map((date, i) => ({
      date,
      scope: 18,
      closed: i + 1,
      remaining: 17 - i,
      closedToday: 1,
    }));
    days[13].remaining = 4;
    const forecast = burnupForecast(days);
    expect(forecast).toEqual({
      p50: "2026-02-18",
      p85: "2026-02-21",
      n: 14,
      rate: 1,
      remaining: 4,
    });

    const longer = [
      ...eachDay("2026-01-01", "2026-01-20").map((date, i) => ({
        date,
        scope: 30,
        closed: i + 1,
        remaining: 29 - i,
        closedToday: i < 6 ? 100 : 1,
      })),
    ];
    const recent = burnupForecast(longer);
    expect(recent!.rate).toBe(1);
    expect(recent!.n).toBe(20);
    expect(recent!.p50).toBe("2026-01-30");
  });

  test("hides the forecast below three closed cards, when finished, or with no recent throughput", () => {
    expect(burnupForecast([])).toBeNull();
    expect(burnupForecast(undefined as any)).toBeNull();
    expect(
      burnupForecast([
        { date: "2026-01-01", scope: 5, closed: 2, remaining: 3, closedToday: 2 },
      ]),
    ).toBeNull();
    expect(
      burnupForecast([
        { date: "2026-01-01", scope: 5, closed: 5, remaining: 0, closedToday: 1 },
      ]),
    ).toBeNull();
    const noRecent = [
      { date: "2026-01-01", scope: 10, closed: 4, remaining: 6, closedToday: 4 },
      ...eachDay("2026-01-02", "2026-01-15").map((date) => ({
        date,
        scope: 10,
        closed: 4,
        remaining: 6,
        closedToday: 0,
      })),
    ];
    expect(burnupForecast(noRecent)).toBeNull();
    const nullish = [{ date: "2026-01-01", scope: 10, closed: 3, remaining: 1, closedToday: null }];
    expect(burnupForecast(nullish as any)).toBeNull();
  });
});

describe("burn-up chart markup", () => {
  const days = [
    { date: "2026-02-01", scope: 6, closed: 2, remaining: 4, closedToday: 1 },
    { date: "2026-02-02", scope: 8, closed: 4, remaining: 4, closedToday: 2 },
    { date: "2026-02-03", scope: 10, closed: 5, remaining: 5, closedToday: 1 },
    { date: "2026-02-04", scope: 10, closed: 6, remaining: 4, closedToday: 1 },
  ];
  const forecast = burnupForecast(days);
  const selection = { ids: "abcdef01, abc, zzz", from: "2026-02-01", to: "2026-02-04", title: "Chart" };
  const matched = selectCards([card("abcdef01", { title: "First card" })], { ids: "abcdef01", from: "", to: "", title: "" });

  test("reports unknown and ambiguous ids inline in rust text and lists matched mono ids with titles", () => {
    const cards = [
      card("abcdef01", { title: "First card" }),
      card("abcdef02", { title: "Second chart" }),
    ];
    const match = selectCards(cards, selection);
    const html = burnupHTML({ days, forecast, selection, match, view: "burnup" });
    expect(match.unknown).toEqual(["zzz"]);
    expect(match.ambiguous).toHaveLength(1);
    expect(html).toContain('class="burnup-warn"');
    expect(html).toContain("unknown: zzz");
    expect(html).toContain("ambiguous: abc (abcdef01, abcdef02)");
    expect(html).toContain("<code>abcdef01</code> First card");
    expect(html).toContain("<code>abcdef02</code> Second chart");
    expect(html).toContain('data-burnup-ids value="abcdef01, abc, zzz"');
    expect(html).toContain('data-burnup-from value="2026-02-01"');
    expect(html).toContain('data-burnup-to value="2026-02-04"');
    expect(html).toContain('data-burnup-title value="Chart"');
    expect(burnupEditorHTML({ ids: "a", from: "", to: "", title: "" })).toContain("burnup-editor");
    expect(burnupEditorHTML(null, { matched: [card("aaaa")] })).toContain("<code>aaaa</code>");
    expect(burnupEditorHTML(undefined, { unknown: ["x"], ambiguous: "bad" })).toContain("unknown: x");
  });

  test("builds burn-up markup from charts.js primitives with Charts tokens and no hex literals", () => {
    const html = burnupHTML({ days, forecast, selection, match: matched, view: "burnup" });
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}/);
    expect(html).not.toContain("<rect");
    expect(html).not.toContain("rx=");
    expect(html).toContain('class="chart-plot"');
    expect(html).toContain('class="chart-grid"');
    expect(html).toContain('class="chart-line');
    expect(html).toContain('stroke="var(--muted)"');
    expect(html).toContain('fill="var(--moss)"');
    expect(html).toContain('stroke="var(--moss)"');
    expect(html).toContain('fill="var(--pine-soft)"');
    expect(html).toContain('stroke-dasharray="4 3"');
    expect(html).toContain("p50 2026-02-08");
    expect(html).toContain("p85 2026-02-09");

    const down = burnupHTML({ days, forecast, selection, match: matched, view: "burndown" });
    expect(down).not.toMatch(/#[0-9a-fA-F]{3,8}/);
    expect(down).toContain('stroke="var(--rust)"');
    expect(down).not.toContain('fill="var(--moss)"');
    expect(down).not.toContain('fill="var(--pine-soft)"');
    expect(down).not.toContain('stroke="var(--muted)"');
  });

  test("burn-up draws real-pixel labels at 480, 960 and 1280", () => {
    for (const width of [480, 960, 1280]) {
      const model = chartModel(days, forecast, "burnup", width);
      expect(model.width).toBe(width);
      expect(model.left).toBeGreaterThanOrEqual(24);
      expect(model.right).toBeGreaterThanOrEqual(12);
      expect(model.left + model.plotWidth + model.right).toBe(width);
      expect(model.xScale.at(model.xScale.ticks(4)[0])).toBeGreaterThanOrEqual(0);
      expect(model.xScale.at(model.xScale.ticks(4)[3])).toBeLessThanOrEqual(model.plotWidth);
      const html = burnupHTML({ days, forecast, selection, match: matched, view: "burnup", width });
      expect(html).toContain('data-chart-measure="burnup"');
      expect(html).toContain(`viewBox="0 0 ${width} 210"`);
      expect(html).toContain(`width="${width}" height="210"`);
      const labels = [...html.matchAll(/<text class="chart-label chart-direct-label" x="([^"]+)"[^>]*>([^<]+)<\/text>/g)];
      expect(labels.length).toBe(2);
      for (const [, rawX, text] of labels) {
        const right = model.left + Number(rawX);
        expect(right).toBeLessThanOrEqual(width);
        expect(right - labelWidth(text)).toBeGreaterThanOrEqual(0);
      }
    }
    const base = { days, forecast, selection, match: matched, view: "burnup" };
    expect(burnupHTML(base, 480)).toContain('viewBox="0 0 480 210"');
    expect(burnupHTML(base, { width: 960 })).toContain('viewBox="0 0 960 210"');
    expect(burnupHTML(base, { burnup: 1280 })).toContain('viewBox="0 0 1280 210"');
    expect(burnupHTML({ ...base, widths: { burnup: 480 } })).toContain('viewBox="0 0 480 210"');
    expect(burnupHTML({ ...base, width: 0 })).toContain('viewBox="0 0 624 210"');
    expect(burnupHTML({ ...base, days: [] }, 480)).toContain('data-chart-measure="burnup"');
    const plainModel = chartModel(days, null, "burnup", 480);
    expect(plainModel.right).toBe(12);
    expect(plainModel.width).toBe(480);
    expect(plainModel.xScale.at(plainModel.xScale.ticks(4)[0])).toBeGreaterThanOrEqual(0);
  });

  test("burn-up waits for a matching selection before drawing", () => {
    const empty = burnupHTML({ days, forecast, selection: { ids: "", from: "", to: "", title: "" }, match: { matched: [] }, view: "burnup" });
    expect(empty).toContain('class="burnup-editor"');
    expect(empty).toContain('class="burnup-hint"');
    expect(empty).toContain("Select cards to draw a burn-up.");
    expect(empty).not.toContain("<svg");
    expect(empty).not.toContain('class="chart-title"');
    expect(empty).not.toContain("burnup-toggle");
    expect(empty).not.toContain("View as table");
    const unknown = burnupHTML({ days, forecast, selection, match: selectCards([], { ids: "zzz", from: "", to: "", title: "" }), view: "burnup" });
    expect(unknown).toContain('class="burnup-warn"');
    expect(unknown).toContain("unknown: zzz");
    expect(unknown).toContain("Select cards to draw a burn-up.");
    expect(unknown).not.toContain("<svg");
    const noMatch = burnupHTML({ days, forecast, selection, match: null, view: "burnup" });
    expect(noMatch).toContain("Select cards to draw a burn-up.");
    expect(noMatch).not.toContain("<svg");
    const badMatch = burnupHTML({ days, forecast, selection, match: { matched: "bad" }, view: "burnup" });
    expect(badMatch).toContain("Select cards to draw a burn-up.");
    const shown = burnupHTML({ days, forecast, selection, match: matched, view: "burnup" });
    expect(shown).toContain("<svg");
    expect(shown).toContain("burnup-toggle");
    expect(shown).toContain('class="burnup-table"');
    expect(shown).not.toContain('class="burnup-hint"');
  });

  test("swaps burn-up and burn-down series without changing scales", () => {
    expect(normalizeView("burndown")).toBe("burndown");
    expect(normalizeView("burnup")).toBe("burnup");
    expect(normalizeView("anything")).toBe("burnup");
    const up = chartModel(days, forecast, "burnup");
    const down = chartModel(days, forecast, "burndown");
    expect([up.from, up.to, up.yMax]).toEqual([down.from, down.to, down.yMax]);
    expect(up.yMax).toBe(10);
    expect(up.to).toBe("2026-02-09");
    expect(up.xScale.at(up.xScale.ticks(4)[0])).toBe(down.xScale.at(down.xScale.ticks(4)[0]));
    expect(up.marks).toContain("var(--moss)");
    expect(up.marks).toContain("var(--muted)");
    expect(up.marks).not.toContain("var(--rust)");
    expect(down.marks).toContain("var(--rust)");
    expect(down.marks).not.toContain("var(--moss)");
    expect(down.marks).not.toContain("var(--pine-soft)");
    expect(up.series.scope).toHaveLength(4);
    expect(down.series.remaining).toHaveLength(4);
    const noFx = chartModel(days, null, "burnup");
    expect(noFx.forecast).toBeNull();
    expect(chartModel([], null, "burnup").yMax).toBe(1);
    expect(chartModel(undefined as any, null, "burnup").marks).toBe("");
    expect(burnupToggleHTML("burndown")).toContain('data-burnup-view="burndown" aria-pressed="true"');
    expect(burnupToggleHTML("burnup")).toContain('data-burnup-view="burnup" aria-pressed="true"');
  });

  test("labels the chart finding, includes a data table and hides forecast below three closed", () => {
    const html = burnupHTML({ days, forecast, selection, match: matched, view: "burnup" });
    expect(html).toContain('role="img" aria-label="Burn-up: 10 total, 6 closed; forecast p50 2026-02-08, p85 2026-02-09 (estimate, n=6)"');
    expect(html).toContain('class="burnup-table"');
    expect(html).toContain("<th>Date</th><th>Scope</th><th>Closed</th><th>Remaining</th>");
    expect(html).toContain("<td>2026-02-01</td><td>6</td><td>2</td><td>4</td>");
    expect(html).toContain("View as table");
    expect(html).toContain("forecast estimate p50 2026-02-08, p85 2026-02-09");
    expect(chartLabel(days, forecast, "burnup")).toContain("estimate, n=6");
    expect(chartLabel(days, forecast, "burndown")).toBe("Burn-down: 4 remaining");
    expect(chartLabel({ days, forecast, view: "burnup" })).toContain("Burn-up: 10 total, 6 closed");
    expect(chartLabel(null as any, null, "burndown")).toBe("Burn-down: 0 remaining");

    const lowDays = days.map((day, i) => (i === days.length - 1 ? { ...day, closed: 2, remaining: 8 } : day));
    const lowHtml = burnupHTML({ days: lowDays, forecast: burnupForecast(lowDays), selection, match: matched, view: "burnup" });
    expect(lowHtml).not.toContain("forecast");
    expect(lowHtml).not.toContain("estimate");
    expect(lowHtml).not.toContain("var(--pine-soft)");
    expect(lowHtml).toContain('aria-label="Burn-up: 10 total, 2 closed"');

    const empty = burnupHTML({ days: [], forecast: null, selection, match: matched, view: "burnup" });
    expect(empty).toContain('class="chart chart-empty"');
    expect(empty).toContain("No cards selected for this range");
    expect(burnupTableHTML(undefined as any)).toContain('class="burnup-table"');
    expect(burnupHTML(undefined as any)).toContain("Select cards to draw a burn-up.");
  });
});

describe("burn-up docs", () => {
  test("ui-ux.md documents burn-up, burn-down, forecast estimate label and selection storage", () => {
    const doc = readFileSync(new URL("../../docs/ui-ux.md", import.meta.url), "utf8");
    const chartsStart = doc.indexOf("### Charts");
    const charts = doc.slice(chartsStart, doc.indexOf("### Card anatomy", chartsStart));
    const reportStart = doc.indexOf("### Report");
    const report = doc.slice(reportStart, doc.indexOf("### Pi's output", reportStart));
    expect(charts).toContain("burn-up");
    expect(charts).toContain("burn-down");
    expect(charts).toContain("estimate");
    expect(charts).toContain("p50 and p85");
    expect(charts).toContain("dotted line");
    expect(report).toContain("**Burn-up**");
    expect(report).toContain("Burn-down");
    expect(report).toContain("UTC days");
    expect(report).toContain("estimate with `n`");
    expect(report).toContain("harness:burnup:<project>");
    expect(report).toContain("swallowing storage errors");
    expect(report).toContain("unknown ids and ambiguous");
  });
});
