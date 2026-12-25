import { afterAll, describe, expect, test } from "bun:test";
import {
  CAUSE_KEYS,
  cardRetries,
  markersInRange,
  mergeMarkersByDay,
  reportInputs,
  retriesByColumn,
  retriesCauseBarHTML,
  retriesChartHTML,
  retriesCompare,
  retriesCompareHTML,
  retriesHeadlines,
  retriesSectionHTML,
  retriesSpark,
} from "../src/retries";
import { localCalendar } from "../src/report";

const previousTZ = process.env.TZ;
process.env.TZ = "UTC";
afterAll(() => {
  if (previousTZ === undefined) delete process.env.TZ;
  else process.env.TZ = previousTZ;
});

const DAY = 86400000;
const HOUR = 3600000;
const T0 = Date.UTC(2027, 0, 1);
const iso = (ms) => new Date(ms).toISOString();

function range(from, days = 7) {
  return { preset: "custom", from, to: from + days * DAY, days, label: "Custom" };
}

function rawReport(r, cards, { columns = ["build", "review"], markers = [], markers_error = "", ...rest } = {}) {
  return { from: iso(r.from), to: iso(r.to), columns, cards, markers, markers_error, ...rest };
}

function card(id, events = [], runs = []) {
  return { id, events, runs };
}

function ev(kind, at, detail = {}) {
  return { kind, at: iso(at), ...detail };
}

function transition(at, from, to, sub = "ready") {
  return ev("transition", at, { from, from_sub_column: "ready", to, sub_column: sub });
}

function entryCard(id, at, column = "build") {
  return card(id, [transition(at, "draft", column, "ready")]);
}

function retryRun(column, at, kind = "agent", outcome = "stuck", attempt = 2, step = "action") {
  return { column, step, kind, attempt, started_at: iso(at), outcome };
}

function addRetry(c, column, at, kind = "agent", outcome = "stuck") {
  c.runs.push(retryRun(column, at, kind, outcome));
  return c;
}

describe("retries report inputs", () => {
  test("maps legacy action and publish run kinds to agent and command", () => {
    const r = range(T0);
    const c = card(
      "c1",
      [transition(T0 + HOUR, "draft", "build", "ready")],
      [
        { column: "build", step: "action", kind: "action", attempt: 2, started_at: iso(T0 + 2 * HOUR), outcome: "ok" },
        { column: "build", step: "publish", kind: "publish", attempt: 2, started_at: iso(T0 + 3 * HOUR), outcome: "failed" },
        { column: "build", step: "action", kind: "gate", attempt: 2, started_at: iso(T0 + 4 * HOUR), outcome: "ok" },
      ],
    );
    const input = reportInputs(rawReport(r, [c]), r);
    expect(input.cards[0].runs.map((run) => run.kind)).toEqual(["agent", "command", "gate"]);
    expect(input.cards[0].events[0].detail).toMatchObject({ from: "draft", to: "build", sub_column: "ready" });
    expect(retriesByColumn(input)[0].totals.retries).toBe(0);
  });

  test("normalises missing inputs, ranges, events and before wrappers", () => {
    const blank = reportInputs(null, { from: "bad", to: "bad" });
    expect(blank.range).toMatchObject({ from: 0, to: DAY, days: 1, preset: "", label: "" });
    expect(blank.columns).toEqual([]);
    expect(blank.cards).toEqual([]);
    expect(blank.markers).toEqual([]);
    expect(blank.markersError).toBe("");
    expect(blank.before).toBeNull();
    expect(blank.approximateBefore).toBe("2026-12-23");

    const r = range(T0);
    const beforeR = range(T0 - 7 * DAY);
    const c = card("c1", [
      null,
      { kind: "transition", at: iso(T0 + HOUR), detail: { from: "draft", to: "build", sub_column: "ready" } },
      { kind: "failed", at: iso(T0 + 2 * HOUR), column: "build", note: "n", pass: false },
      { kind: "rework", at: "bad", to: "build" },
    ]);
    c.runs.push(null, { column: "build", step: "action", kind: "action", attempt: 2, started_at: "bad", outcome: "stuck" });
    const beforeCard = entryCard("c0", beforeR.from + HOUR);
    const raw = rawReport(r, [c], {
      columns: ["build", "build", { id: "build", label: "Build" }, { id: "closed", label: "Closed" }, { id: "", label: "Empty" }],
      markersError: "camel error",
    });
    const input = reportInputs(raw, null, {
      report: rawReport(beforeR, [beforeCard], { columns: ["build"] }),
      range: beforeR,
    });
    expect(input.range.from).toBe(T0);
    expect(input.columns.map((col) => col.id)).toEqual(["build"]);
    expect(input.markersError).toBe("camel error");
    expect(input.before.range.from).toBe(beforeR.from);
    expect(input.before.cards.length).toBe(1);

    const fallback = reportInputs(rawReport(r, []), r, { cards: [beforeCard] });
    expect(fallback.before.range).toMatchObject({ from: T0 - 7 * DAY, to: T0, days: 7 });
    expect(fallback.before.cards.length).toBe(1);
    expect(reportInputs(rawReport(r, [c], { columns: [{ id: "build", title: "Build!" }] }), r).columns[0].title).toBe("Build!");
    const actions = reportInputs(rawReport(r, [c], { columns: [{ id: "build", title: "Build", action: "agent" }, { id: "review", action: "human" }] }), r);
    expect(actions.columns.map((col) => col.action)).toEqual(["agent", "human"]);
    expect(actions.columns[0].action).toBe("agent");
    expect(retriesByColumn(actions)[0].action).toBe("agent");
  });

  test("filters markers to the range and three change areas", () => {
    const r = range(T0);
    const markers = [
      { at: iso(T0 - 1), subject: "Before", paths: [".ai-harness"] },
      { at: iso(T0), subject: "Board", paths: [".ai-harness"] },
      { at: iso(T0 + DAY), subject: "Skills", paths: [".pi/skills", "src/ui", null] },
      { at: iso(T0 + 2 * DAY), subject: "Agents", paths: ["AGENTS.md"] },
      { at: iso(T0 + 3 * DAY), subject: "Noise", paths: ["ui/src/main.js"] },
      { at: iso(T0 + 4 * DAY), subject: "Normalized", areas: [".ai-harness/", "junk"] },
      { at: iso(T0 + 7 * DAY), subject: "End", paths: ["AGENTS.md"] },
      { at: "bad", subject: "Bad", paths: ["AGENTS.md"] },
      { subject: "Missing", paths: ["AGENTS.md"] },
      null,
    ];
    const input = reportInputs(rawReport(r, [], { markers }), r);
    expect(input.markers).toEqual([
      { at: iso(T0), subject: "Board", areas: [".ai-harness/"] },
      { at: iso(T0 + DAY), subject: "Skills", areas: [".pi/skills/"] },
      { at: iso(T0 + 2 * DAY), subject: "Agents", areas: ["AGENTS.md"] },
      { at: iso(T0 + 4 * DAY), subject: "Normalized", areas: [".ai-harness/"] },
    ]);
    expect(markersInRange(input.markers, r)).toEqual(input.markers);
    expect(markersInRange(null, r)).toEqual([]);
    expect(retriesByColumn({ range: r, columns: ["build", "build", ""], cards: [] })[0].column).toBe("build");
    expect(reportInputs(rawReport(r, [], { columns: [{ id: "build", label: "B" }] }), r).columns[0].title).toBe("B");
  });
});

describe("retry model", () => {
  test("counts a card entering a column only on a transition into ready", () => {
    const r = { ...range(T0), days: undefined };
    const cards = [
      card("c1", [
        transition(T0 + HOUR, "draft", "build", "ready"),
        transition(T0 + DAY, "build", "build", "doing"),
        transition(T0 + DAY + HOUR, "build", "build", "done"),
        transition(T0 + 2 * DAY + HOUR, "build", "review", "ready"),
        transition(T0 + 3 * DAY, "review", "closed", ""),
        transition(T0 + 4 * DAY, "build", "stranded", ""),
      ]),
      card("c2", [transition(T0 + DAY + 2 * HOUR, "draft", "build", "ready")]),
    ];
    const input = reportInputs(rawReport(r, cards), r);
    const columns = retriesByColumn(input);
    expect(columns.map((col) => col.column)).toEqual(["build", "review"]);
    const [build, review] = columns;
    expect(build).toMatchObject({ title: "Build", entries: 2, n: 2 });
    expect(build.totals).toMatchObject({ entries: 2, retries: 0, rate: 0 });
    expect(build.buckets.length).toBe(7);
    expect(build.buckets[0]).toMatchObject({ entries: 1, n: 1, retries: 0, rate: 0 });
    expect(build.buckets[1]).toMatchObject({ entries: 2, n: 2 });
    expect(build.buckets[6]).toMatchObject({ entries: 2, n: 2 });
    expect(review).toMatchObject({ entries: 1, n: 1 });
  });

  test("counts a retry only for non-ok agent or command runs after the first attempt plus reworks into the column", () => {
    const r = range(T0);
    const c1 = card(
      "c1",
      [
        transition(T0 + HOUR, "draft", "build", "ready"),
        transition(T0 + 2 * DAY + HOUR, "build", "review", "ready"),
        transition(T0 + 3 * DAY + HOUR, "review", "build", "ready"),
        ev("rework", T0 + 3 * DAY + 2 * HOUR, { column: "review", to: "build", count: 1 }),
      ],
      [
        retryRun("build", T0 + 2 * HOUR, "action", "ok", 1),
        retryRun("build", T0 + 3 * HOUR, "agent", "stuck", 2),
        retryRun("build", T0 + 4 * HOUR, "command", "failed", 2),
        retryRun("build", T0 + 5 * HOUR, "gate", "failed", 2),
        retryRun("build", T0 + 6 * HOUR, "agent", "stuck", 1),
        retryRun("build", T0 + 7 * HOUR, "land", "failed", 2, "publish"),
        retryRun("build", T0 + 8 * HOUR, "command", "failed", 2, "publish"),
        retryRun("build", T0 + 9 * HOUR, "agent", "unavailable", 1),
        retryRun("build", T0 + DAY + 2 * HOUR, "agent", "unavailable", 2),
        retryRun("review", T0 + 2 * DAY + 2 * HOUR, "action", "stuck", 2),
      ],
    );
    const input = reportInputs(rawReport(r, [c1]), r);
    const [build, review] = retriesByColumn(input);
    expect(build.entries).toBe(2);
    expect(build.totals).toMatchObject({ entries: 2, retries: 5, rate: 2.5 });
    expect(build.causes).toEqual({ stuck: 1, gate: 2, rework: 1, unavailable: 1 });
    expect(review.totals).toMatchObject({ entries: 1, retries: 1, rate: 1 });
    expect(review.causes).toEqual({ stuck: 1, gate: 0, rework: 0, unavailable: 0 });
  });

  test("per-card retries match the column retry definition across causes", () => {
    const r = range(T0);
    const c1 = card(
      "c1",
      [
        transition(T0 + HOUR, "draft", "build", "ready"),
        ev("rework", T0 + 2 * DAY + 2 * HOUR, { column: "review", to: "build", count: 1 }),
      ],
      [
        retryRun("build", T0 + 2 * HOUR, "agent", "stuck", 2),
        retryRun("build", T0 + 3 * HOUR, "command", "failed", 2),
        retryRun("build", T0 + 4 * HOUR, "agent", "unavailable", 2),
      ],
    );
    const c2 = card("c2", [transition(T0 + HOUR, "draft", "build", "ready")], [
      retryRun("build", T0 + 5 * HOUR, "gate", "failed", 2),
    ]);
    const c3 = card("c3", [transition(T0 + HOUR, "draft", "build", "ready")]);
    const input = reportInputs(rawReport(r, [c1, c2, c3]), r);
    const [build] = retriesByColumn(input);
    const counts = cardRetries(input);
    expect(counts).toEqual({ c1: 4, c2: 1, c3: 0 });
    expect(counts.c1 + counts.c2 + counts.c3).toBe(build.totals.retries);
    expect(cardRetries(null)).toEqual({});
  });

  test("per-card retries ignore restarts, lands and first-attempt unavailable runs", () => {
    const r = range(T0);
    const c1 = card(
      "c1",
      [
        transition(T0 + HOUR, "draft", "build", "ready"),
        ev("restart", T0 + 2 * DAY, { column: "build", from_sub_column: "done", to: "publish" }),
        ev("transition", T0 + 3 * DAY, { from: "build", from_sub_column: "ready", to: "stranded", sub_column: "" }),
      ],
      [
        retryRun("build", T0 + 2 * HOUR, "land", "failed", 2, "publish"),
        retryRun("build", T0 + 3 * HOUR, "command", "failed", 2, "publish"),
        retryRun("build", T0 + 4 * HOUR, "agent", "unavailable", 1),
        retryRun("build", T0 + 5 * HOUR, "agent", "ok", 2),
        retryRun("build", T0 + 6 * HOUR, "agent", "stuck", 2),
        retryRun("build", T0 + 7 * HOUR, "agent", "unavailable", 2),
        retryRun("build", T0 + 8 * HOUR + 7 * DAY, "agent", "stuck", 2),
      ],
    );
    const input = reportInputs(rawReport(r, [c1]), r);
    expect(cardRetries(input)).toEqual({ c1: 2 });
  });

  test("ignores human restarts and strands in retries while exposing them as separate counts", () => {
    const r = range(T0);
    const c1 = card("c1", [
      transition(T0 + HOUR, "draft", "build", "ready"),
      ev("restart", T0 + 2 * DAY, { column: "build", from_sub_column: "done", to: "publish" }),
      ev("transition", T0 + 3 * DAY, { from: "build", from_sub_column: "ready", to: "stranded", sub_column: "" }),
    ]);
    const input = reportInputs(rawReport(r, [c1]), r);
    const [build] = retriesByColumn(input);
    expect(build.totals).toMatchObject({ entries: 1, retries: 0, rate: 0, restarts: 1, strands: 1 });
    expect(build.restarts).toBe(1);
    expect(build.strands).toBe(1);
    expect(build.causes).toEqual({ stuck: 0, gate: 0, rework: 0, unavailable: 0 });
    expect(build.buckets.every((bucket) => bucket.retries === 0 && bucket.rate === 0)).toBe(true);
  });

  test("uses a 7-day trailing window stepped daily up to 90 days and stepped weekly beyond", () => {
    const r90 = range(T0, 90);
    const cards = [
      card(
        "c1",
        [transition(T0 + HOUR, "draft", "build", "ready")],
        [
          retryRun("build", T0 + HOUR + 1000, "agent", "stuck", 2),
          retryRun("build", T0 + 10 * DAY + HOUR, "command", "failed", 2),
        ],
      ),
    ];
    const daily = retriesByColumn(reportInputs(rawReport(r90, cards), r90))[0];
    expect(daily.buckets.length).toBe(90);
    expect(daily.buckets[0]).toMatchObject({ entries: 1, retries: 1, rate: 1 });
    expect(daily.buckets[6]).toMatchObject({ entries: 1, retries: 1, rate: 1 });
    expect(daily.buckets[7]).toMatchObject({ entries: 0, retries: 0, rate: 0 });
    expect(daily.buckets[9]).toMatchObject({ entries: 0, retries: 0, rate: 0 });
    expect(daily.buckets[10]).toMatchObject({ entries: 0, retries: 1, rate: 0 });
    expect(daily.buckets[10].causes.gate).toBe(1);
    expect(daily.buckets[89].to).toBe(r90.to);

    const r91 = range(T0, 91);
    const weekly = retriesByColumn(reportInputs(rawReport(r91, cards), r91))[0];
    expect(weekly.buckets.length).toBe(13);
    expect(weekly.buckets[0]).toMatchObject({ entries: 1, retries: 1, rate: 1 });
    expect(weekly.buckets[1]).toMatchObject({ entries: 0, retries: 1, rate: 0 });
    expect(weekly.buckets[2]).toMatchObject({ entries: 0, retries: 0, rate: 0 });
    expect(weekly.buckets[12].to).toBe(r91.to);
  });

  test("splits causes into agent stuck, gate failure, rework and unavailable", () => {
    const r = range(T0);
    const c1 = card(
      "c1",
      [
        transition(T0 + HOUR, "draft", "build", "ready"),
        transition(T0 + 2 * DAY + HOUR, "review", "build", "ready"),
        ev("rework", T0 + 2 * DAY + 2 * HOUR, { column: "review", to: "build", count: 1 }),
      ],
      [
        retryRun("build", T0 + 2 * HOUR, "agent", "stuck", 2),
        retryRun("build", T0 + 3 * HOUR, "gate", "failed", 2),
        retryRun("build", T0 + 4 * HOUR, "agent", "unavailable", 2),
      ],
    );
    const input = reportInputs(rawReport(r, [c1]), r);
    expect(CAUSE_KEYS).toEqual(["stuck", "gate", "rework", "unavailable"]);
    const [build] = retriesByColumn(input);
    expect(build.totals.retries).toBe(4);
    expect(build.causes).toEqual({ stuck: 1, gate: 1, rework: 1, unavailable: 1 });
    const bucketCauses = build.buckets[0].causes;
    expect(bucketCauses.stuck).toBe(1);
    expect(bucketCauses.gate).toBe(1);
    expect(bucketCauses.unavailable).toBe(1);
    expect(bucketCauses.rework).toBe(0);
  });

  test("compares current and before rates with both n and suppresses ratios under 5 cards", () => {
    const currentRange = range(T0);
    const beforeRange = range(T0 - 7 * DAY);
    const columns = ["build", "review", "test"];
    const currentCards = [];
    for (let i = 0; i < 5; i++) currentCards.push(entryCard(`cb${i}`, T0 + HOUR, "build"));
    addRetry(currentCards[0], "build", T0 + 2 * HOUR);
    addRetry(currentCards[1], "build", T0 + 3 * HOUR);
    for (let i = 0; i < 4; i++) currentCards.push(entryCard(`cr${i}`, T0 + HOUR, "review"));
    addRetry(currentCards[5], "review", T0 + 2 * HOUR);
    for (let i = 0; i < 5; i++) currentCards.push(entryCard(`ct${i}`, T0 + HOUR, "test"));
    addRetry(currentCards[9], "test", T0 + 2 * HOUR);

    const beforeCards = [];
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`bb${i}`, beforeRange.from + HOUR, "build"));
    for (let i = 0; i < 4; i++) addRetry(beforeCards[i], "build", beforeRange.from + 2 * HOUR);
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`br${i}`, beforeRange.from + HOUR, "review"));
    addRetry(beforeCards[5], "review", beforeRange.from + 2 * HOUR);
    addRetry(beforeCards[6], "review", beforeRange.from + 3 * HOUR);
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`bt${i}`, beforeRange.from + HOUR, "test"));

    const input = reportInputs(
      rawReport(currentRange, currentCards, { columns }),
      currentRange,
      rawReport(beforeRange, beforeCards, { columns }),
    );
    const rows = retriesCompare(input);
    expect(rows.map((row) => row.column)).toEqual(columns);
    expect(rows[0]).toMatchObject({ title: "Build", current: { rate: 0.4, n: 5 }, before: { rate: 0.8, n: 5 } });
    expect(rows[0].ratio).toBeCloseTo(0.5);
    expect(rows[1]).toMatchObject({ current: { rate: 0.25, n: 4 }, before: { rate: 0.4, n: 5 }, ratio: null });
    expect(rows[2]).toMatchObject({ current: { rate: 0.2, n: 5 }, before: { rate: 0, n: 5 }, ratio: null });

    const noBefore = retriesCompare(reportInputs(rawReport(currentRange, currentCards, { columns }), currentRange));
    expect(noBefore[0].ratio).toBeNull();
    expect(noBefore[0].before).toEqual({ rate: 0, n: 0 });
  });

  test("fills retries per card and rework rate headlines with deltas", () => {
    const currentRange = range(T0);
    const beforeRange = range(T0 - 7 * DAY);
    const currentCards = [];
    for (let i = 0; i < 5; i++) currentCards.push(entryCard(`cb${i}`, T0 + HOUR, "build"));
    addRetry(currentCards[0], "build", T0 + 2 * HOUR);
    addRetry(currentCards[1], "build", T0 + 2 * HOUR, "command", "failed");
    currentCards[2].events.push(ev("rework", T0 + 3 * HOUR, { column: "review", to: "build", count: 1 }));
    const beforeCards = [];
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`bb${i}`, beforeRange.from + HOUR, "build"));
    addRetry(beforeCards[0], "build", beforeRange.from + 2 * HOUR);
    addRetry(beforeCards[1], "build", beforeRange.from + 2 * HOUR);
    const input = reportInputs(
      rawReport(currentRange, currentCards, { columns: ["build"] }),
      currentRange,
      { report: rawReport(beforeRange, beforeCards, { columns: ["build"] }), range: beforeRange },
    );
    const heads = retriesHeadlines(input);
    expect(heads.retries.value).toBeCloseTo(0.6);
    expect(heads.retries.delta).toBeCloseTo(0.2);
    expect(heads.retries.n).toBe(5);
    expect(heads.retries.display).toBe("0.6");
    expect(heads.retries.deltaText).toBe("↑ 0.2 vs previous");
    expect(heads.retries.better).toBe(false);
    expect(heads.rework.value).toBeCloseTo(0.2);
    expect(heads.rework.delta).toBeCloseTo(0.2);
    expect(heads.rework.display).toBe("20%");
    expect(heads.rework.deltaText).toBe("↑ 20% vs previous");
    expect(heads.rework.better).toBe(false);

    const smallCards = [entryCard("s1", T0 + HOUR, "build"), entryCard("s2", T0 + 2 * HOUR, "build")];
    const small = retriesHeadlines(reportInputs(rawReport(currentRange, smallCards, { columns: ["build"] }), currentRange));
    expect(small.retries).toMatchObject({ value: 0, delta: null, n: 2, suppressed: true, display: "0", deltaText: "" });
    expect(small.rework).toMatchObject({ value: 0, delta: null, n: 2, suppressed: true, display: "0%", deltaText: "" });

    const downCards = [];
    for (let i = 0; i < 5; i++) downCards.push(entryCard(`db${i}`, T0 + HOUR, "build"));
    addRetry(downCards[0], "build", T0 + 2 * HOUR);
    const down = retriesHeadlines(
      reportInputs(rawReport(currentRange, downCards, { columns: ["build"] }), currentRange, rawReport(beforeRange, beforeCards, { columns: ["build"] })),
    );
    expect(down.retries.delta).toBeCloseTo(0.2 - 0.4);
    expect(down.retries.deltaText).toMatch(/^↓ /);
    expect(down.retries.better).toBe(true);
    expect(down.rework.delta).toBeCloseTo(0);
    expect(down.rework.deltaText).toBe("no change");
    expect(down.rework.better).toBeNull();

    const none = retriesHeadlines(reportInputs(rawReport(currentRange, [], { columns: ["build"] }), currentRange));
    expect(none.retries).toMatchObject({ value: 0, n: 0, delta: null, beforeValue: null, deltaText: "" });
  });


  test("the two headline numbers are filled with deltas or a suppressed marker", () => {
    const currentRange = range(T0);
    const beforeRange = range(T0 - 7 * DAY);
    const currentCards = [];
    for (let i = 0; i < 5; i++) currentCards.push(entryCard(`hc${i}`, T0 + HOUR, "build"));
    addRetry(currentCards[0], "build", T0 + 2 * HOUR);
    currentCards[1].events.push(ev("rework", T0 + 3 * HOUR, { column: "review", to: "build", count: 1 }));
    const beforeCards = [];
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`hb${i}`, beforeRange.from + HOUR, "build"));
    const filled = retriesHeadlines(
      reportInputs(rawReport(currentRange, currentCards, { columns: ["build"] }), currentRange, {
        report: rawReport(beforeRange, beforeCards, { columns: ["build"] }),
        range: beforeRange,
      }),
    );
    expect(filled.retries.delta).toBeCloseTo(0.4);
    expect(filled.retries.deltaText).toBe("↑ 0.4 vs previous");
    expect(filled.rework.delta).toBeCloseTo(0.2);
    expect(filled.rework.deltaText).toBe("↑ 20% vs previous");
    expect(filled.retries.suppressed).toBe(false);
    expect(filled.rework.suppressed).toBe(false);

    const suppressed = retriesHeadlines(
      reportInputs(rawReport(currentRange, [entryCard("hs1", T0 + HOUR, "build")], { columns: ["build"] }), currentRange),
    );
    expect(suppressed.retries).toMatchObject({ delta: null, suppressed: true, deltaText: "" });
    expect(suppressed.rework).toMatchObject({ delta: null, suppressed: true, deltaText: "" });
  });

  test("keeps pre-migration-10 stuck runs in stuck and flags the approximation before 2026-12-23", () => {
    const preRange = { from: Date.UTC(2026, 11, 20), to: Date.UTC(2026, 11, 27), days: 7 };
    const preCard = card(
      "c1",
      [transition(preRange.from + HOUR, "draft", "build", "ready")],
      [
        { column: "build", step: "action", kind: "agent", attempt: 2, started_at: iso(Date.UTC(2026, 11, 21)), outcome: "stuck" },
        { column: "build", step: "action", kind: "agent", attempt: 2, started_at: iso(Date.UTC(2026, 11, 22)), outcome: "unavailable" },
      ],
    );
    const preInput = reportInputs(rawReport(preRange, [preCard], { columns: ["build"] }), preRange);
    expect(preInput.approximateBefore).toBe("2026-12-23");
    expect(retriesByColumn(preInput)[0].causes).toEqual({ stuck: 1, gate: 0, rework: 0, unavailable: 1 });

    const postRange = { from: Date.UTC(2026, 11, 23), to: Date.UTC(2026, 11, 30), days: 7 };
    const postCard = card(
      "c2",
      [transition(postRange.from + HOUR, "draft", "build", "ready")],
      [{ column: "build", step: "action", kind: "agent", attempt: 2, started_at: iso(Date.UTC(2026, 11, 23, 2)), outcome: "stuck" }],
    );
    const postInput = reportInputs(rawReport(postRange, [postCard], { columns: ["build"] }), postRange);
    expect(postInput.approximateBefore).toBeNull();
    expect(retriesByColumn(postInput)[0].causes).toEqual({ stuck: 1, gate: 0, rework: 0, unavailable: 0 });
  });
});

describe("retries spark and chart", () => {
  test("retriesSpark returns per-bucket retry and rework rates", () => {
    const r = range(T0, 10);
    const cards = [
      entryCard("c1", T0 + HOUR, "build"),
      entryCard("c2", T0 + 2 * HOUR, "build"),
      entryCard("ignored", T0 + 5 * DAY + HOUR, "stranded"),
      entryCard("c3", T0 + 8 * DAY + HOUR, "review"),
      entryCard("c4", T0 + 8 * DAY + 2 * HOUR, "review"),
    ];
    addRetry(cards[0], "build", T0 + 2 * HOUR, "agent", "stuck");
    addRetry(cards[1], "build", T0 + 4 * HOUR, "gate", "failed");
    cards[0].events.push(ev("rework", T0 + 3 * HOUR, { column: "review", to: "build", count: 1 }));
    addRetry(cards[3], "review", T0 + 8 * DAY + 2 * HOUR, "agent", "unavailable");
    const input = reportInputs(rawReport(r, cards, { columns: ["build", "review"] }), r);
    const retries = retriesSpark(input);
    expect(retries.kind).toBe("retries");
    expect(retries.values.length).toBe(9);
    expect(retries.n).toBe(9);
    expect(retries.values.slice(0, 7).every((value) => Math.abs(value - 1.5) < 1e-9)).toBe(true);
    expect(retries.values.slice(7)).toEqual([0.5, 0.5]);
    const rework = retriesSpark(input, "rework");
    expect(rework.kind).toBe("rework");
    expect(rework.values.slice(0, 7).every((value) => Math.abs(value - 0.5) < 1e-9)).toBe(true);
    expect(rework.values.slice(7)).toEqual([0, 0]);
    expect(retriesSpark(input, "other").kind).toBe("retries");
    expect(retriesSpark(null)).toEqual({ kind: "retries", values: [], n: 0 });
    expect(retriesSpark(reportInputs(rawReport(r, [entryCard("x", T0 + HOUR, "build")]), r, null), "rework").values.length).toBeGreaterThan(0);
    const noCards = reportInputs(rawReport(r, [], { columns: ["build"] }), r);
    expect(retriesSpark(noCards)).toEqual({ kind: "retries", values: [], n: 0 });
    const noColumns = { ...input, columns: [] };
    expect(retriesSpark(noColumns)).toEqual({ kind: "retries", values: [], n: 0 });
  });
});

function viewInput({ markers = [], markers_error = "", withBefore = true, r = range(T0) } = {}) {
  const cards = [];
  for (let i = 0; i < 5; i++) cards.push(entryCard(`c${i}`, r.from + (i + 1) * HOUR, "build"));
  cards.push(entryCard("c5", r.from + HOUR, "review"));
  addRetry(cards[0], "build", r.from + 10 * HOUR, "agent", "stuck");
  addRetry(cards[1], "build", r.from + 11 * HOUR, "gate", "failed");
  addRetry(cards[3], "build", r.from + 12 * HOUR, "agent", "unavailable");
  cards[2].events.push(ev("rework", r.from + 13 * HOUR, { column: "review", to: "build", count: 1 }));
  cards[3].events.push(ev("restart", r.from + 14 * HOUR, { column: "build", from_sub_column: "done", to: "publish" }));
  cards[4].events.push(ev("transition", r.from + 15 * HOUR, { from: "build", from_sub_column: "ready", to: "stranded", sub_column: "" }));
  addRetry(cards[5], "review", r.from + 10 * HOUR, "agent", "stuck");
  const raw = rawReport(r, cards, { columns: ["build", "review"], markers, markers_error });
  let before = null;
  if (withBefore) {
    const br = range(r.from - 7 * DAY);
    const beforeCards = [];
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`b${i}`, br.from + HOUR, "build"));
    addRetry(beforeCards[0], "build", br.from + 2 * HOUR);
    for (let i = 0; i < 5; i++) beforeCards.push(entryCard(`r${i}`, br.from + HOUR, "review"));
    addRetry(beforeCards[5], "review", br.from + 2 * HOUR);
    before = { report: rawReport(br, beforeCards, { columns: ["build", "review"] }), range: br };
  }
  return reportInputs(raw, r, before);
}

describe("retries markup", () => {
  test("retries chart draws one line per retrying column on one shared scale", () => {
    const input = viewInput({ withBefore: false });
    input.columns = input.columns.map((col) => ({ ...col, action: col.id === "build" ? "agent" : "human" }));
    const html = retriesChartHTML(input);
    expect(html.match(/class="chart"/g)?.length).toBe(1);
    expect(html).toContain('<figcaption class="chart-title">Retries by column</figcaption>');
    expect((html.match(/<svg class="chart-plot" role="img" aria-label="Retries by column"/g) || []).length).toBe(1);
    expect((html.match(/class="chart-series"/g) || []).length).toBe(2);
    expect(html).toContain('data-series-col="build"');
    expect(html).toContain('data-series-col="review"');
    expect(html).toContain('id="flow-col-build-retries"');
    expect(html).toContain('id="flow-col-review-retries"');
    expect(html).toContain('data-report-col="build"');
    expect(html).toContain('stroke="var(--chart-pine-1)"');
    expect(html).toContain('stroke="var(--chart-ochre-1)"');
    expect((html.match(/class="chart-line"/g) || []).length).toBe(2);
    const grid = html.match(/class="chart-grid"/g) || [];
    const baseline = html.match(/class="chart-baseline"/g) || [];
    expect(grid.length).toBeGreaterThan(0);
    expect(baseline.length).toBe(1);
    expect(html).not.toContain("chart-line-compare");
  });

  test("retries chart directly labels every retrying column without collisions", () => {
    const r = range(T0);
    const cards = [entryCard("b1", T0 + HOUR, "build"), entryCard("r1", T0 + HOUR, "review")];
    addRetry(cards[0], "build", T0 + 2 * HOUR);
    addRetry(cards[1], "review", T0 + 2 * HOUR);
    const input = reportInputs(rawReport(r, cards, { columns: ["build", "review"] }), r);
    const html = retriesChartHTML(input);
    const labels = [...html.matchAll(/<text class="chart-label chart-direct-label" x="([^"]+)" y="([^"]+)" fill="([^"]+)" text-anchor="end">([^<]+)<\/text>/g)];
    expect(labels.map((match) => match[4])).toEqual(["Build", "Review"]);
    expect(labels[0][1]).toBe(labels[1][1]);
    expect(labels[0][3]).toBe("var(--muted)");
    const ys = labels.map((match) => Number(match[2]));
    expect(Math.abs(ys[1] - ys[0])).toBeGreaterThanOrEqual(14);
    expect(labels.every((match) => Number(match[1]) > 0)).toBe(true);
  });

  test("retries compare ghosts draw previous rates dashed without labels", () => {
    const html = retriesChartHTML(viewInput());
    const ghosts = html.match(/class="chart-line chart-line-compare"/g) || [];
    expect(ghosts.length).toBe(2);
    expect(html).toContain('stroke-opacity="0.35"');
    expect(html).toContain('stroke-dasharray="4 3"');
    expect((html.match(/class="chart-last-dot"/g) || []).length).toBe(2);
    expect(html).toContain("prev n = 10");
    expect(html).not.toContain("previous</text>");
    const direct = [...html.matchAll(/chart-direct-label[^>]*>([^<]+)<\/text>/g)].map((match) => match[1]);
    expect(direct).not.toContain("Build · previous");

    const r = range(T0);
    const cards = [entryCard("b1", T0 + HOUR, "build")];
    addRetry(cards[0], "build", T0 + 2 * HOUR);
    const beforeRange = range(T0 - 7 * DAY, 2);
    const beforeCards = [entryCard("old", beforeRange.from + HOUR, "build")];
    addRetry(beforeCards[0], "build", beforeRange.from + 2 * HOUR);
    const shortBefore = reportInputs(rawReport(r, cards, { columns: ["build"] }), r, { report: rawReport(beforeRange, beforeCards, { columns: ["build"] }), range: beforeRange });
    const shortHtml = retriesChartHTML(shortBefore);
    expect(shortHtml).toContain("chart-line-compare");
    expect(shortHtml).toContain("<th>Previous</th>");
    expect(shortHtml).toContain(">—<");
  });

  test("every column zero retries renders the honest empty state", () => {
    const r = range(T0);
    const cards = [entryCard("b1", T0 + HOUR, "build"), entryCard("r1", T0 + HOUR, "review")];
    const input = reportInputs(rawReport(r, cards), r);
    const html = retriesSectionHTML(input);
    expect(html).toContain('<figure class="chart chart-empty"><figcaption class="chart-title">No retries in this range</figcaption>');
    expect(html).toContain('<p class="chart-empty">No retries in this range</p>');
    expect(html).toContain('<p class="report-retries-idle">No retries: Build, Review</p>');
    expect(html).not.toContain("<svg");
    expect(html).not.toContain("chart-plot");
    expect(html).not.toContain("chart-grid");
    expect(html).not.toContain("data-retries-cause");
    expect(html).toContain("Restarts 0 · Strands 0");
    const none = retriesChartHTML(reportInputs(rawReport(r, [], { columns: [] }), r));
    expect(none).toContain("No retries in this range");
    expect(none).not.toContain("report-retries-idle");
    expect(none).not.toContain("<svg");
    expect(retriesChartHTML(null)).toContain("No retries in this range");
  });

  test("cause bar shows the hovered or selected column's compact split", () => {
    const input = viewInput();
    const build = retriesCauseBarHTML(input, "build");
    expect(build).toContain('<aside class="report-retries-cause" data-retries-cause>');
    expect(build).toContain('<p class="chart-cause-label">Causes · Build</p>');
    expect(build).toContain('role="img" aria-label="Retries causes for Build"');
    expect(build).toContain("Agent stuck");
    expect(build).toContain("Rework");
    expect(build).toContain('id="retries-cause-build-hatch-rework"');
    expect(build).toContain('fill="url(#retries-cause-build-hatch-rework)"');
    expect((build.match(/class="chart-bar chart-bar-cause"/g) || []).length).toBe(4);
    expect(build.match(/class="chart-label chart-direct-label"/g)?.length).toBe(4);
    expect(build).not.toContain("chart-title");
    const worst = retriesCauseBarHTML(input);
    expect(worst).toContain("Causes · Review");
    expect(retriesCauseBarHTML(input, "missing")).toContain("Causes · Review");
    expect(retriesCauseBarHTML(null)).toBe("");
    expect(retriesCauseBarHTML(reportInputs(rawReport(range(T0), [], { columns: [] }), range(T0)))).toBe("");
    const tied = reportInputs(
      rawReport(range(T0), [entryCard("c", T0 + HOUR, "build")], { columns: ["build", "review"] }),
      range(T0),
    );
    expect(retriesCauseBarHTML(tied)).toContain("Causes · Build");
  });

  test("markers align with local day bucket centres on the retries track", () => {
    const input = viewInput({
      markers: [
        { at: iso(T0 + DAY), subject: "Edge", paths: [".ai-harness"] },
        { at: iso(T0 + 3 * DAY), subject: "Middle", paths: [".pi/skills"] },
      ],
    });
    const html = retriesChartHTML(input);
    expect((html.match(/<svg class="chart-plot" role="img" aria-label="Retries by column"/g) || []).length).toBe(1);
    expect((html.match(/<g class="chart-marker/g) || []).length).toBe(2);
    const markerXs = [...html.matchAll(/x1="([^"]+)" y1="-12" x2="[^"]+" y2="180" stroke="var\(--pine\)"/g)].map((match) => Number(match[1]));
    expect(markerXs.length).toBe(2);
    const step = 572 / 7;
    const centre = (index: number) => step * index + step / 2;
    expect(Math.abs(markerXs[0] - centre(1))).toBeLessThan(0.05);
    expect(Math.abs(markerXs[1] - centre(3))).toBeLessThan(0.05);
  });

  test("markers outside the range do not render", () => {
    const html = retriesChartHTML(
      viewInput({
        markers: [
          { at: iso(T0 - 1), subject: "Before range", paths: ["AGENTS.md"] },
          { at: iso(T0 + 7 * DAY), subject: "After range", paths: [".pi/skills"] },
        ],
      }),
    );
    expect(html).not.toContain("Before range");
    expect(html).not.toContain("After range");
    expect(html.match(/<g class="chart-marker/g)).toBeNull();
    expect(html).not.toContain("chart-marker-track");
  });

  test("markers merge per local day into one track with capped hover details", () => {
    const day1 = T0 + DAY + 9 * HOUR;
    const day2 = T0 + 3 * DAY + 9 * HOUR;
    const markers = [];
    for (let i = 0; i < 12; i++) {
      markers.push({ at: iso(day1 + i * 60000), subject: `Commit ${i + 1}`, paths: ["AGENTS.md"] });
    }
    markers.push({ at: iso(day2), subject: "Penultimate", paths: [".ai-harness"] });
    markers.push({ at: iso(day2 + 60000), subject: "Final latest commit", paths: [".pi/skills"] });
    const html = retriesChartHTML(viewInput({ markers }));
    expect((html.match(/class="chart-marker-track"/g) || []).length).toBe(1);
    expect(html).toContain('class="chart-marker-track" x1="0" y1="-12" x2="572" y2="-12"');
    expect((html.match(/class="chart-marker-diamond"/g) || []).length).toBe(2);
    const groups = html.match(/<g class="chart-marker[^"]*" tabindex="0">[\s\S]*?<\/g>/g) || [];
    expect(groups.length).toBe(2);
    expect(groups[0]).not.toContain(" shown");
    expect(groups[0]).not.toContain("chart-marker-label");
    expect(groups[0]).toContain('<text class="chart-marker-count"');
    expect(groups[0]).toContain(">12</text>");
    expect(groups[0]).toContain(
      "<title>2 Jan · 12 changes\nCommit 1 · AGENTS.md\nCommit 2 · AGENTS.md\nCommit 3 · AGENTS.md\nCommit 4 · AGENTS.md\nCommit 5 · AGENTS.md\nCommit 6 · AGENTS.md\nCommit 7 · AGENTS.md\nCommit 8 · AGENTS.md\n+4 more</title>",
    );
    expect(groups[0]).not.toContain("Commit 9");
    expect(groups[1]).toContain('class="chart-marker shown"');
    expect(groups[1]).toContain(">2</text>");
    expect(groups[1]).toContain(
      '<text class="chart-marker-label" x="280" y="-9" text-anchor="end" fill="var(--ink)">Final latest commi…</text>',
    );
    expect(groups[1]).toContain("<title>4 Jan · 2 changes\nPenultimate · .ai-harness/\nFinal latest commit · .pi/skills/</title>");
    expect((html.match(/class="chart-marker shown"/g) || []).length).toBe(1);

    const step = 572 / 7;
    const centre = (index: number) => step * index + step / 2;
    const markerXs = [...html.matchAll(/x1="([^"]+)" y1="-12" x2="[^"]+" y2="180" stroke="var\(--pine\)"/g)].map((match) => Number(match[1]));
    expect(markerXs.length).toBe(2);
    expect(Math.abs(markerXs[0] - centre(1))).toBeLessThan(0.05);
    expect(Math.abs(markerXs[1] - centre(3))).toBeLessThan(0.05);

    // An adjacent crowded day pushes the latest label into the previous count badge.
    const crowded = [];
    for (let i = 0; i < 12; i++) {
      crowded.push({ at: iso(day1 + i * 60000), subject: `Crowd ${i + 1}`, paths: ["AGENTS.md"] });
    }
    crowded.push({ at: iso(T0 + 2 * DAY + 9 * HOUR), subject: "Next day latest commit", paths: [".pi/skills"] });
    const crowdedHtml = retriesChartHTML(viewInput({ markers: crowded }));
    expect((crowdedHtml.match(/class="chart-marker-diamond"/g) || []).length).toBe(2);
    expect(crowdedHtml).not.toContain("chart-marker shown");

    const unnamed = retriesChartHTML(
      viewInput({ markers: [{ at: iso(day1), subject: "", paths: ["AGENTS.md"] }] }),
    );
    expect(unnamed).toContain('class="chart-marker shown"');
    expect(unnamed).toContain(">Change</text>");
  });

  test("mergeMarkersByDay groups commits by local day in stable order", () => {
    const markers = [
      { at: "2026-12-20T15:00:00Z", subject: "Late", areas: [".ai-harness/"] },
      { at: "2026-12-20T09:00:00Z", subject: "Early", areas: ["AGENTS.md"] },
      { at: "2026-12-20T09:00:00Z", subject: "Same time", areas: [".pi/skills/"] },
      { at: "2026-12-22T01:00:00Z", subject: "Next", areas: [".pi/skills/"] },
      null,
      { at: "bad", subject: "Bad", areas: ["AGENTS.md"] },
      { at: "2026-12-21T12:00:00Z", subject: 4, areas: "not-array" },
    ];
    const merged = mergeMarkersByDay(markers);
    expect(merged.map((group) => group.day)).toEqual(["2026-12-20", "2026-12-21", "2026-12-22"]);
    expect(merged[0]).toEqual({
      day: "2026-12-20",
      x: localCalendar.dayEnd(Date.UTC(2026, 11, 20)),
      count: 3,
      items: [
        { subject: "Early", areas: ["AGENTS.md"] },
        { subject: "Same time", areas: [".pi/skills/"] },
        { subject: "Late", areas: [".ai-harness/"] },
      ],
    });
    expect(merged[1].items).toEqual([{ subject: "", areas: [] }]);
    expect(mergeMarkersByDay(null)).toEqual([]);
    expect(mergeMarkersByDay(markers, null)).toEqual(merged);
  });

  test("the single retries chart has one heading and one table view", () => {
    const html = retriesSectionHTML(viewInput({ withBefore: false }));
    expect((html.match(/class="chart-title"/g) || []).length).toBe(1);
    expect(html).not.toContain("report-section-head");
    expect(html).not.toContain("report-section-title");
    expect(html).not.toContain("report-section-meta");
    expect((html.match(/<details class="chart-table-details"><summary>View as table<\/summary>/g) || []).length).toBe(1);
    expect((html.match(/<table/g) || []).length).toBe(1);
    expect(html).toContain("<th>Bucket</th>");
    expect(html).toContain("<th>Stuck</th>");
    expect(html).toContain("Restarts 1 · Strands 1");
  });

  test("a markers_error shows a quiet notice and the chart still renders", () => {
    const input = viewInput({
      markers: [{ at: iso(T0 + DAY), subject: "Board change", paths: [".ai-harness"] }],
      markers_error: "store <offline>",
    });
    const html = retriesSectionHTML(input);
    expect(html).toContain('<p class="report-retries-markers-error" role="status">Markers unavailable · store &lt;offline&gt;</p>');
    expect((html.match(/<svg class="chart-plot" role="img" aria-label="Retries by column"/g) || []).length).toBe(1);
    expect((html.match(/class="chart-series"/g) || []).length).toBe(2);
    expect(html.match(/<g class="chart-marker/g)).toBeNull();
  });

  test("compare shows the ratio and both n or suppresses it under 5 cards", () => {
    const html = retriesSectionHTML(viewInput());
    expect(html).toContain("data-retries-compare");
    expect(html).toContain("Compare with previous period");
    expect(html).toContain(">4×<");
    expect(html).toContain(">0.8 (n=5)<");
    expect(html).toContain(">0.2 (n=5)<");
    expect(html).toContain(">1 (n=1)<");
    expect(html).toContain(">—<");
    expect(retriesCompareHTML(viewInput({ withBefore: false }))).toBe("");
    expect(retriesCompareHTML(null)).toBe("");
    const empty = reportInputs(rawReport(range(T0), [], { columns: [] }), range(T0), rawReport(range(T0 - 7 * DAY), [], { columns: [] }));
    expect(retriesCompareHTML(empty)).toBe("");
  });

  test("causes use charts outcome colours and hatching with no hex literals", () => {
    const html = retriesSectionHTML(viewInput());
    const build = retriesCauseBarHTML(viewInput(), "build");
    expect(html).toContain('fill="var(--rust)"');
    expect(build).toContain('fill="var(--faint)"');
    expect(build).toContain('fill-opacity="0.6"');
    expect(build).toContain("<pattern ");
    expect(build).toContain('stroke="var(--rust)"');
    expect(build).toContain('fill="url(#retries-cause-build-hatch-rework)"');
    expect(build).toContain("repeating-linear-gradient(45deg, var(--rust) 0 1.5px, transparent 1.5px 5px)");
    expect(build).toContain("background:var(--rust);opacity:0.6");
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}(?![0-9a-zA-Z_-])/);
    expect(html).not.toMatch(/rgba\(|hsla\(/i);
    expect(html).toContain("Agent stuck");
    expect(html).toContain("Gate failure");
    expect(html).toContain("Rework");
    expect(html).toContain("Unavailable");
  });

  test("the approximation footnote appears only when the range starts before 2026-12-23", () => {
    const pre = { from: Date.UTC(2026, 11, 20), to: Date.UTC(2026, 11, 27), days: 7, preset: "custom", label: "Custom" };
    const preHtml = retriesSectionHTML(viewInput({ r: pre, withBefore: false }));
    expect(preHtml).toContain('<p class="report-retries-footnote">Before 2026-12-23 gateway failures were recorded as agent stuck.</p>');
    const postHtml = retriesSectionHTML(viewInput({ withBefore: false }));
    expect(postHtml).not.toContain("Before 2026-12-23 gateway failures were recorded as agent stuck.");
    expect(retriesSectionHTML(null)).not.toContain("report-retries-footnote");
    expect(retriesSectionHTML({ ...viewInput({ markers_error: "x" }), cards: [], columns: [] })).toContain("Markers unavailable");
  });

  test("handles short ranges, weekly ranges and empty columns", () => {
    const short = retriesSectionHTML(viewInput({ r: range(T0, 2), withBefore: false }));
    expect(short).toContain("daily, trailing 7 days");
    expect(short.match(/class="chart-label" x="[^"]+" y="200"/g)?.length).toBe(2);
    const weekly = retriesSectionHTML(viewInput({ r: range(T0, 91), withBefore: false }));
    expect(weekly).toContain("weekly, trailing 7 days");
    const dense = retriesChartHTML(viewInput({ r: range(T0, 30), withBefore: false }));
    expect((dense.match(/class="chart-label" x="[^"]+" y="200"/g) || []).length).toBeGreaterThan(2);
    expect((dense.match(/class="chart-label" x="[^"]+" y="200"/g) || []).length).toBeLessThan(90);
    const empty = retriesChartHTML(reportInputs(rawReport(range(T0), [], { columns: [] }), range(T0)));
    expect(empty).toContain("No retries in this range");
    expect(retriesChartHTML(null)).toContain("No retries in this range");
  });
});
