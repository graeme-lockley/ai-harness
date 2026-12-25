import { describe, expect, test } from "bun:test";
import {
  addDays,
  burnupForecast,
  burnupSeries,
  dayOf,
  eachDay,
  loadSelection,
  matchRefs,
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
    expect(none).toEqual({ cards: [], ids: [], matchedRefs: [], unknown: [], ambiguous: [] });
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
