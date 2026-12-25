import { afterAll, describe, expect, test } from "bun:test";
import { cfdFinding, cfdSeries, sentenceLabel } from "../src/cfd";
import { localCalendar, rangeFor } from "../src/report";

const previousTZ = process.env.TZ;
process.env.TZ = "America/New_York";
afterAll(() => {
  if (previousTZ === undefined) delete process.env.TZ;
  else process.env.TZ = previousTZ;
});

const local = (y: number, m: number, d: number, h = 0) => new Date(y, m - 1, d, h).getTime();
const iso = (y: number, m: number, d: number, h = 0) => new Date(local(y, m, d, h)).toISOString();

describe("cfdSeries", () => {
  test("cfdSeries matches hand-computed daily occupancy including a removed column and a rework", () => {
    const range = rangeFor({ range: "custom", custom: { from: "2026-12-10", to: "2026-12-12" } }, local(2026, 12, 12, 12));
    expect(range.days).toBe(3);
    const history = {
      columns: [
        { id: "plan", label: "Plan", action: "human" },
        { id: "build", label: "Build", action: "agent" },
      ],
      opening: { c1: "plan", c2: "build", c3: "triage", ghost: "plan" },
      events: [
        // Day 1: c1 plan -> build; c2 build -> triage (removed); c3 triage -> plan.
        { at: iso(2026, 12, 10, 9), card: "c1", from: "plan", to: "build" },
        { at: iso(2026, 12, 10, 10), card: "c2", from: "build", to: "triage" },
        { at: iso(2026, 12, 10, 11), card: "c3", from: "triage", to: "plan" },
        // Day 2: c2 reworks back from triage to build.
        { at: iso(2026, 12, 11, 9), card: "c2", from: "triage", to: "build", kind: "rework" },
        // An event after the range must not affect any day.
        { at: iso(2026, 12, 14, 9), card: "c1", from: "build", to: "plan" },
        { at: "bad", card: "bad", to: "plan" },
        { card: "no-to", at: iso(2026, 12, 10, 8) },
      ],
    };
    const series = cfdSeries(history, range);
    expect(series.days).toEqual(["2026-12-10", "2026-12-11", "2026-12-12"]);
    expect(series.columns.map((c) => c.id)).toEqual(["plan", "build", "triage"]);
    expect(series.columns.map((c) => c.label)).toEqual(["Plan", "Build", "Triage (removed)"]);
    expect(series.columns.map((c) => c.removed)).toEqual([false, false, true]);
    expect(series.columns[0].values).toEqual([2, 2, 2]);
    expect(series.columns[1].values).toEqual([1, 2, 2]);
    expect(series.columns[2].values).toEqual([1, 0, 0]);
    expect(series.maxY).toBe(4);

    // Opening missing: the first event's source (or destination) starts the card.
    const loose = cfdSeries(
      {
        columns: [{ id: "plan", label: "Plan" }],
        opening: {},
        events: [
          { at: iso(2026, 12, 10, 1), card: "a", from: "build", to: "plan" },
          { at: iso(2026, 12, 10, 2), card: "b", to: "plan" },
        ],
      },
      range,
    );
    expect(loose.columns.map((c) => c.id)).toEqual(["plan", "build"]);
    expect(loose.columns[0].label).toBe("Plan");
    expect(loose.columns[1].label).toBe("Build (removed)");
    expect(loose.columns[0].values).toEqual([2, 2, 2]);
    expect(loose.columns[1].values).toEqual([0, 0, 0]);
    expect(loose.maxY).toBe(2);

    // A known removed column supplied by the board keeps its label and action.
    const supplied = cfdSeries(
      {
        columns: [
          { id: "plan", label: "Plan", action: "human" },
          { id: "qa-review", label: "QA Review", action: "agent" },
        ],
        opening: { a: "qa-review" },
        events: [{ at: iso(2026, 12, 11, 2), card: "a", to: "plan" }],
      },
      range,
    );
    expect(supplied.columns[1].label).toBe("QA Review");
    expect(supplied.columns[1].values).toEqual([1, 0, 0]);
    expect(supplied.columns[1].action).toBe("agent");

    // Empty history still produces one zero band per board column across each day.
    const empty = cfdSeries({ columns: [{ id: "plan", label: "Plan" }], opening: {}, events: [] }, range);
    expect(empty.columns[0].values).toEqual([0, 0, 0]);
    expect(empty.maxY).toBe(0);
    expect(empty.finding).toBe("Work in progress by column");
    expect(cfdSeries({ columns: [{ id: "a" }, { id: "a" }] }, range, null as any).columns).toHaveLength(1);
    expect(cfdSeries(null as any, range).columns).toEqual([]);
    // A card whose column is not in the occupancy set (falsy) is skipped safely.
    expect(
      cfdSeries({ columns: [{ id: "plan" }], opening: { x: "" }, events: [{ at: iso(2026, 12, 10), card: "x", to: "" }] }, range).maxY,
    ).toBe(0);
  });

  test("cfdSeries excludes closed stranded and draft from bands and finding", () => {
    const range = rangeFor({ range: "custom", custom: { from: "2026-12-10", to: "2026-12-12" } }, local(2026, 12, 12, 12));
    const history = {
      columns: [
        { id: "plan", label: "Plan", action: "human" },
        { id: "build", label: "Build", action: "agent" },
        { id: "closed", label: "Closed", action: null },
        { id: "stranded", label: "Stranded", action: null },
        { id: "draft", label: "Draft", action: null },
      ],
      opening: { c1: "plan", c2: "closed", c3: "stranded", c4: "draft", c5: "build", c6: "triage" },
      events: [
        { at: iso(2026, 12, 12, 9), card: "c5", from: "build", to: "closed" },
        // Holding-only cards never enter a flow band.
        { at: iso(2026, 12, 11, 9), card: "c2", from: "closed", to: "stranded" },
      ],
    };
    const series = cfdSeries(history, range);
    expect(series.columns.map((c) => c.id)).toEqual(["plan", "build", "triage"]);
    expect(series.columns.map((c) => c.label)).toEqual(["Plan", "Build", "Triage (removed)"]);
    expect(series.columns.map((c) => c.removed)).toEqual([false, false, true]);
    expect(series.columns[0].values).toEqual([1, 1, 1]);
    expect(series.columns[1].values).toEqual([1, 1, 0]);
    expect(series.columns[2].values).toEqual([1, 1, 1]);
    expect(series.maxY).toBe(3);
    expect(series.n).toBe(3);
    expect(series.finding).toBe("build WIP fell by 1 over this range.");
    for (const holding of ["closed", "stranded", "draft"]) {
      expect(series.columns.some((c) => c.id === holding)).toBe(false);
      expect(series.columns.some((c) => c.label.toLowerCase().includes(holding))).toBe(false);
      expect(series.finding.toLowerCase()).not.toContain(holding);
    }

    const holdingOnly = cfdSeries(
      {
        columns: [{ id: "closed", label: "Closed" }, { id: "draft", label: "Draft" }],
        opening: { a: "closed", b: "draft" },
        events: [{ at: iso(2026, 12, 11, 9), card: "a", from: "closed", to: "draft" }],
      },
      range,
    );
    expect(holdingOnly.columns).toEqual([]);
    expect(holdingOnly.maxY).toBe(0);
    expect(holdingOnly.n).toBe(0);
    expect(holdingOnly.finding).toBe("Work in progress by column");
  });

  test("cfdFinding falls back to Work in progress by column without a flow move", () => {
    expect(cfdFinding({}, "this month")).toBe("Work in progress by column");
    expect(cfdFinding({ columns: [{ id: "build", label: "Build", values: [2, 2] }] }, "this month")).toBe("Work in progress by column");
    expect(
      cfdFinding(
        {
          columns: [
            { id: "closed", label: "Closed", values: [1, 9] },
            { id: "stranded", label: "Stranded", values: [1, 5] },
            { id: "draft", label: "Draft", values: [1, 4] },
            { id: "build", label: "Build", values: [2, 2] },
          ],
        },
        "this month",
      ),
    ).toBe("Work in progress by column");
    expect(
      cfdFinding(
        {
          columns: [
            { id: "closed", label: "Closed", values: [1, 9] },
            { id: "build", label: "Build", values: [2, 5] },
          ],
        },
        "this month",
      ),
    ).toBe("WIP in build doubled this month.");
    expect(cfdFinding({ columns: [{ id: "closed", label: "Closed", values: [1, 9] }] }, "this month")).toBe(
      "Work in progress by column",
    );
  });

  test("cfdSeries computes findings for doubled, risen, fallen and steady WIP", () => {
    const range = rangeFor({ range: "7d" }, local(2026, 12, 12, 12));
    const day = (n: number) => local(2026, 12, 6 + n, 12);
    const make = (values: number[], label = "Build", id = "build") => ({
      columns: [{ id, label, values }],
    });
    expect(cfdFinding(make([1, 2]), "this week")).toBe("build WIP rose by 1 this week.");
    expect(cfdFinding(make([1, 3], "QA"), "this month")).toBe("WIP in QA doubled this month.");
    expect(cfdFinding(make([2, 5], "Build"), "this week")).toBe("WIP in build doubled this week.");
    expect(cfdFinding(make([4, 1], "In Progress"), "this quarter")).toBe("in progress WIP fell by 3 this quarter.");
    expect(cfdFinding(make([2, 2]), "over this range")).toBe("Work in progress by column");
    expect(cfdFinding(make([0, 0]), "over this range")).toBe("Work in progress by column");
    // An at-least-doubled band wins over a larger absolute move.
    expect(
      cfdFinding(
        { columns: [{ id: "wide", label: "Wide", values: [10, 7] }, { id: "build", label: "Build", values: [1, 3] }] },
        "this week",
      ),
    ).toBe("WIP in build doubled this week.");
    // Without a doubled band, equal absolute moves break ties by board order.
    expect(
      cfdFinding(
        { columns: [{ id: "x", label: "X", values: [10, 8] }, { id: "y", label: "Y", values: [8, 10] }] },
        "this week",
      ),
    ).toBe("x WIP fell by 2 this week.");
    // First doubled band in board order wins ties.
    expect(
      cfdFinding(
        { columns: [{ id: "x", label: "X", values: [1, 3] }, { id: "y", label: "Y", values: [1, 5] }] },
        "this week",
      ),
    ).toBe("WIP in x doubled this week.");
    expect(cfdFinding({ columns: [{ id: "empty", values: [] }] }, "this week")).toBe("Work in progress by column");
    expect(cfdFinding({}, "this week")).toBe("Work in progress by column");
    expect(sentenceLabel("API Review Team")).toBe("API review team");
    expect(sentenceLabel("")).toBe("");
    expect(cfdFinding({ columns: [{ id: "", label: "", values: [1, 3] }] }, "over this range")).toBe("WIP doubled over this range.");
    expect(cfdFinding({ columns: [{ id: "", label: "", values: [1, 2] }] }, "over this range")).toBe("WIP rose by 1 over this range.");

    const series30 = cfdSeries(
      { columns: [{ id: "build", label: "Build" }], opening: { a: "build" }, events: [{ at: day(1), card: "a", to: "build" }] },
      rangeFor({ range: "30d" }, local(2026, 12, 12, 12)),
    );
    expect(series30.period).toBe("this month");
    const series90 = cfdSeries({ columns: [] }, rangeFor({ range: "90d" }, local(2026, 12, 12, 12)));
    expect(series90.period).toBe("this quarter");
    const seriesAll = cfdSeries({ columns: [] }, rangeFor({ range: "all" }, local(2026, 12, 12, 12)));
    expect(seriesAll.period).toBe("over this range");
    const series7 = cfdSeries({ columns: [{ id: "build", label: "Build" }], opening: { a: "build" }, events: [] }, range);
    expect(series7.period).toBe("this week");
    expect(series7.days).toHaveLength(7);
    expect(series7.finding).toBe("Work in progress by column");
    expect(localCalendar.dayEnd(local(2026, 12, 10))).toBe(local(2026, 12, 11));
  });
});
