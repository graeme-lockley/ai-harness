import { describe, expect, test } from "bun:test";
import {
  CAUSE_KEYS,
  cardRetries,
  markersInRange,
  reportInputs,
  retriesByColumn,
  retriesCompare,
  retriesCompareHTML,
  retriesHeadlines,
  retriesSectionHTML,
  retriesSmallMultiplesHTML,
} from "../src/retries";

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
    expect(small.retries).toMatchObject({ value: 0, delta: null, n: 2, suppressed: true, display: "0", deltaText: "n = 2" });
    expect(small.rework).toMatchObject({ value: 0, delta: null, n: 2, suppressed: true, display: "0%", deltaText: "n = 2" });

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
    expect(none.retries).toMatchObject({ value: 0, n: 0, delta: null, beforeValue: null, deltaText: "n = 0" });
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
    expect(suppressed.retries).toMatchObject({ delta: null, suppressed: true, deltaText: "n = 1" });
    expect(suppressed.rework).toMatchObject({ delta: null, suppressed: true, deltaText: "n = 1" });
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
  test("markers render through the chart annotation primitive on every mini chart", () => {
    const input = viewInput({ markers: [{ at: iso(T0 + DAY), subject: "Board change", paths: [".ai-harness"] }] });
    const html = retriesSectionHTML(input);
    expect(html.match(/class="report-retries-chart"/g)?.length).toBe(2);
    expect(html.match(/<g class="chart-marker/g)?.length).toBe(2);
    expect(html.match(/<g class="chart-marker[^"]*" tabindex="0"/g)?.length).toBe(2);
    expect(html).toContain("<title>Board change · .ai-harness/</title>");
    const chunks = html.split('class="report-retries-chart"').slice(1);
    expect(chunks.every((chunk) => chunk.includes("Board change"))).toBe(true);
  });

  test("marker rules align with the bucket centres on the band scale", () => {
    const input = viewInput({
      markers: [
        { at: iso(T0 + DAY), subject: "Edge", paths: [".ai-harness"] },
        { at: iso(T0 + 3 * DAY), subject: "Middle", paths: [".pi/skills"] },
      ],
    });
    const html = retriesSmallMultiplesHTML(input);
    const build = html.split('<div class="report-retries-chart"')[1].split('<div class="report-retries-chart"')[0];
    const centres = [
      ...new Set(
        [...build.matchAll(/<rect class="chart-bar chart-bar-cause"[^>]*\sx="([^"]+)"[^>]*\swidth="([^"]+)"/g)].map(([, x, width]) =>
          (Number(x) + Number(width) / 2).toFixed(2),
        ),
      ),
    ].map(Number).sort((a, b) => a - b);
    const markerXs = [...build.matchAll(/<line x1="([^"]+)" y1="0" x2="[^"]+" y2="160" stroke="var\(--pine\)"/g)].map(([, x]) =>
      Number(x),
    );
    expect(centres.length).toBe(7);
    expect(markerXs.length).toBe(2);
    expect(Math.abs(markerXs[0] - centres[0])).toBeLessThan(0.05);
    expect(Math.abs(markerXs[1] - centres[2])).toBeLessThan(0.05);
    expect(markerXs.every((x) => x >= 0 && x <= 300)).toBe(true);
  });

  test("markers outside the range do not render", () => {
    const input = viewInput({
      markers: [
        { at: iso(T0 - 1), subject: "Before range", paths: ["AGENTS.md"] },
        { at: iso(T0 + 7 * DAY), subject: "After range", paths: [".pi/skills"] },
      ],
    });
    const html = retriesSectionHTML(input);
    expect(html).toContain("report-retries-chart");
    expect(html).not.toContain("Before range");
    expect(html).not.toContain("After range");
    expect(html.match(/<g class="chart-marker/g)).toBeNull();
  });

  test("a markers_error shows a quiet notice and the charts still render", () => {
    const input = viewInput({
      markers: [{ at: iso(T0 + DAY), subject: "Board change", paths: [".ai-harness"] }],
      markers_error: "store <offline>",
    });
    const html = retriesSectionHTML(input);
    expect(html).toContain('<p class="report-retries-markers-error" role="status">Markers unavailable · store &lt;offline&gt;</p>');
    expect(html.match(/class="report-retries-chart"/g)?.length).toBe(2);
    expect(html).toContain('class="chart"');
    expect(html.match(/<g class="chart-marker/g)).toBeNull();
  });

  test("compare shows the ratio and both n or suppresses it under 5 cards", () => {
    const html = retriesSectionHTML(viewInput());
    expect(html).toContain('data-retries-compare');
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

  test("small multiples share one y scale across columns", () => {
    const html = retriesSmallMultiplesHTML(viewInput());
    const scales = [...html.matchAll(/data-y-max="([^"]+)"/g)].map((match) => match[1]);
    expect(scales).toEqual(["1", "1"]);
    expect(html.match(/class="chart-grid"/g)?.length).toBe(6);
    const chunks = html.split('<div class="report-retries-chart"').slice(1);
    expect(chunks.length).toBe(2);
    const expectedHeights = [128, 160];
    chunks.forEach((chunk, index) => {
      const totals = new Map();
      const rects = [...chunk.matchAll(/<rect class="chart-bar chart-bar-cause"[^>]*\sx="([^"]+)"[^>]*\sy="([^"]+)"[^>]*\sheight="([^"]+)"/g)];
      expect(rects.length).toBeGreaterThan(0);
      for (const [, x, y, height] of rects) {
        const top = Number(y);
        const h = Number(height);
        expect(top).toBeGreaterThanOrEqual(0);
        expect(top + h).toBeLessThanOrEqual(160);
        totals.set(x, (totals.get(x) || 0) + h);
      }
      for (const total of totals.values()) expect(Math.abs(total - expectedHeights[index])).toBeLessThan(0.05);
    });
  });

  test("retry small multiples use measured widths at 480, 960 and 1280", () => {
    const input = viewInput();
    for (const width of [480, 960, 1280]) {
      const widths = { "retries:build": width, "retries:review": width };
      const html = retriesSmallMultiplesHTML(input, widths);
      expect(html.match(new RegExp(`viewBox="0 0 ${width} 220"`, "g"))?.length).toBe(2);
      expect(html).toContain('data-chart-measure="retries:build"');
      expect(html).toContain('data-chart-measure="retries:review"');
      const chunks = html.split('<div class="report-retries-chart"').slice(1);
      for (const chunk of chunks) {
        const xs = [...chunk.matchAll(/<text class="chart-label" x="([^"]+)" y="180"/g)].map((match) => Number(match[1]));
        expect(xs.length).toBeGreaterThan(0);
        expect(xs.every((x) => x >= 0 && x <= width)).toBe(true);
      }
    }
    expect(retriesSmallMultiplesHTML(input, 480).match(/viewBox="0 0 480 220"/g)?.length).toBe(2);
    expect(retriesSmallMultiplesHTML(input, { retries: 960 }).match(/viewBox="0 0 960 220"/g)?.length).toBe(2);
    expect(retriesSmallMultiplesHTML(input, { width: 1280 }).match(/viewBox="0 0 1280 220"/g)?.length).toBe(2);
    expect(retriesSmallMultiplesHTML(input, { "retries:build": 0 }).match(/viewBox="0 0 360 220"/g)?.length).toBe(2);
    expect(retriesSectionHTML(input, { "retries:build": 480, "retries:review": 960 })).toContain('viewBox="0 0 480 220"');
    expect(retriesSmallMultiplesHTML(input, 0).match(/viewBox="0 0 360 220"/g)?.length).toBe(2);
  });

  test("causes use charts outcome colours and hatching with no hex literals", () => {
    const html = retriesSectionHTML(viewInput());
    expect(html).toContain('fill="var(--rust)"');
    expect(html).toContain('fill="var(--faint)"');
    expect(html).toContain('fill-opacity="0.6"');
    expect(html).toContain("<pattern ");
    expect(html).toContain('stroke="var(--rust)"');
    expect(html).toContain('fill="url(#retries-build-hatch-rework)"');
    expect(html).toContain("repeating-linear-gradient(45deg, var(--rust) 0 1.5px, transparent 1.5px 5px)");
    expect(html).toContain("background:var(--rust);opacity:0.6");
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}(?![0-9a-zA-Z_-])/);
    expect(html).not.toMatch(/rgba\(|hsla\(/i);
    expect(html).toContain("Agent stuck");
    expect(html).toContain("Gate failure");
    expect(html).toContain("Rework");
    expect(html).toContain("Unavailable");
  });

  test("each mini chart has a finding aria-label and a table view", () => {
    const html = retriesSectionHTML(viewInput());
    expect(html).toContain('role="img" aria-label="Build · 0.8 retries per card, up from 0.2"');
    expect(html).toContain('role="img" aria-label="Review · 1 retries per card (n=1)"');
    expect(html.match(/<details class="chart-table-details"><summary>View as table<\/summary>/g)?.length).toBe(2);
    expect(html.match(/<table/g)?.length).toBe(3);
    const chunks = html.split('class="report-retries-chart"').slice(1);
    expect(chunks.every((chunk) => chunk.includes("View as table"))).toBe(true);
    expect(html).toContain("<th>Bucket</th>");
    expect(html).toContain("Restarts 1 · Strands 1");
  });

  test("the approximation footnote appears only when the range starts before 2026-12-23", () => {
    const pre = { from: Date.UTC(2026, 11, 20), to: Date.UTC(2026, 11, 27), days: 7, preset: "custom", label: "Custom" };
    const preHtml = retriesSectionHTML(viewInput({ r: pre, withBefore: false }));
    expect(preHtml).toContain('<p class="report-retries-footnote">Before 2026-12-23 gateway failures were recorded as agent stuck.</p>');
    const postHtml = retriesSectionHTML(viewInput({ withBefore: false }));
    expect(postHtml).not.toContain("Before 2026-12-23 gateway failures were recorded as agent stuck.");
    expect(retriesSectionHTML(null)).not.toContain("report-retries-footnote");
  });

  test("handles short ranges, weekly ranges and empty columns", () => {
    const short = retriesSectionHTML(viewInput({ r: range(T0, 2), withBefore: false }));
    expect(short).toContain("daily, trailing 7 days");
    expect(short.match(/class="chart-label" x="[^"]+" y="180"/g)?.length).toBe(4);
    const weekly = retriesSectionHTML(viewInput({ r: range(T0, 91), withBefore: false }));
    expect(weekly).toContain("weekly, trailing 7 days");
    const empty = retriesSmallMultiplesHTML(reportInputs(rawReport(range(T0), [], { columns: [] }), range(T0)));
    expect(empty).toContain("No columns in this range");
    expect(retriesSmallMultiplesHTML(null)).toContain("No columns in this range");
  });
});
