import { describe, expect, test } from "bun:test";
import {
  addDays,
  dayOf,
  eachDay,
  loadSelection,
  matchRefs,
  normalizeSelection,
  parseRefs,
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
