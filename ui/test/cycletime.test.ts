import { describe, expect, test } from "bun:test";
import { formatDate, formatDuration, labelWidth } from "../src/charts";
import {
  cycleHeadline,
  cycleInputs,
  cyclePercentiles,
  cyclePercentilesHTML,
  cycleScatterHTML,
  cycleSectionHTML,
  cycleSpark,
  percentiles,
  scatterPoints,
  timeByColumn,
  timeByColumnHTML,
} from "../src/cycletime";
import { flowAnchor } from "../src/flow";

const HOUR = 3600000;
const DAY = 24 * HOUR;
const T0 = Date.UTC(2027, 0, 10, 0, 0, 0);
const iso = (ms: number) => new Date(ms).toISOString();

function trans(at: number, from: string, fromSub: string, to: string, sub: string) {
  return { kind: "transition", at: iso(at), from, from_sub_column: fromSub, to, sub_column: sub };
}

function reportFixture() {
  const columns = ["build", { id: "review", title: "Review", action: { type: "Agent" } }, { id: "release", action: "command" }, "deps"];
  const c1 = {
    id: "c1",
    title: "First",
    estimate: "m",
    events: [
      { kind: "answer", at: iso(T0 + 10 * HOUR), column: "release", pass: true },
      trans(T0 + 48 * HOUR, "release", "ready", "closed", ""),
      trans(T0 + 9 * HOUR, "review", "done", "release", "ready"),
      trans(T0 + 8 * HOUR, "review", "doing", "review", "done"),
      trans(T0 + 6 * HOUR, "review", "ready", "review", "doing"),
      trans(T0 + 4 * HOUR, "build", "doing", "review", "ready"),
      trans(T0 + 2 * HOUR, "build", "ready", "build", "doing"),
      trans(T0, "draft", "ready", "build", "ready"),
    ],
    runs: [
      { column: "review", kind: "gate", started_at: iso(T0 + 6 * HOUR), ended_at: iso(T0 + 6 * HOUR + 40 * 60000) },
      { column: "review", kind: "gate", started_at: iso(T0 + 6 * HOUR + 20 * 60000), ended_at: iso(T0 + 6 * HOUR + 50 * 60000) },
      { column: "review", kind: "gate", started_at: iso(T0 + 5 * HOUR), ended_at: iso(T0 + 6 * HOUR + 20 * 60000) },
      { column: "review", kind: "gate", started_at: iso(T0 + 7 * HOUR + 10 * 60000), ended_at: iso(T0 + 7 * HOUR + 30 * 60000) },
      { column: "review", kind: "action", attempt: 2, outcome: "stuck", started_at: iso(T0 + 6 * HOUR + 10 * 60000), ended_at: iso(T0 + 6 * HOUR + 15 * 60000) },
    ],
  };
  const c2 = {
    id: "c2",
    title: "Second",
    estimate: "s",
    events: [
      trans(T0 + 36 * HOUR, "deps", "ready", "closed", ""),
      trans(T0 + 18 * HOUR, "release", "ready", "deps", "ready"),
      trans(T0 + 17 * HOUR, "build", "done", "release", "ready"),
      trans(T0 + 16 * HOUR, "build", "doing", "build", "done"),
      trans(T0 + 14 * HOUR, "build", "ready", "build", "doing"),
      trans(T0 + 12 * HOUR, "draft", "ready", "build", "ready"),
    ],
    runs: [
      { column: "build", kind: "publish", started_at: iso(T0 + 16 * HOUR), ended_at: iso(T0 + 17 * HOUR) },
      { column: "build", kind: "agent", attempt: 1, outcome: "ok", started_at: iso(T0 + 14 * HOUR), ended_at: iso(T0 + 16 * HOUR) },
      { column: "build", kind: "agent", started_at: "not-a-time" },
    ],
  };
  const c3 = {
    id: "c3",
    title: "Open",
    estimate: "l",
    events: [trans(T0 + 2 * DAY, "draft", "ready", "build", "ready")],
  };
  const c4 = {
    id: "c4",
    title: "Previous",
    estimate: "S",
    closed_at: new Date(T0 - 2 * DAY),
    events: [
      trans(T0 - 3 * DAY, "draft", "ready", "build", "ready"),
      trans(T0 - 3 * DAY + HOUR, "build", "ready", "build", "doing"),
      { kind: "failed", at: iso(T0 - 3 * DAY + 2 * HOUR), column: "build" },
      null,
      { kind: "transition", at: "bad-time", from: "build", to: "closed" },
    ],
  };
  const c5 = {
    id: "c5",
    title: "No lead start",
    estimate: "unknown",
    events: [trans(T0 + 20 * HOUR, "build", "doing", "closed", "")],
  };
  const raw = { columns, cards: [c1, c2, c3, c4, c5, null, { id: 7 }] };
  const before = {
    range: { from: T0 - 7 * DAY, to: T0 },
    report: {
      columns,
      cards: [
        {
          id: "p1",
          title: "Before",
          estimate: "l",
          events: [
            trans(T0 - 5 * DAY, "draft", "ready", "build", "ready"),
            trans(T0 - 5 * DAY + HOUR, "build", "ready", "build", "doing"),
            trans(T0 - 4 * DAY, "build", "doing", "closed", ""),
          ],
        },
      ],
    },
  };
  return { raw, before, range: { from: T0, to: T0 + 7 * DAY } };
}

const range = { from: T0, to: T0 + 7 * DAY };

function leadCard(id: string, startMs: number, closeMs: number, estimate = "m", extraEvents: any[] = []) {
  return {
    id,
    title: `Card ${id}`,
    estimate,
    events: [
      trans(startMs, "draft", "ready", "build", "ready"),
      ...extraEvents,
      trans(closeMs, "build", "doing", "closed", ""),
    ],
  };
}

function deliveryCard(id: string, startMs: number, releaseMs: number, closeMs: number, estimate = "m") {
  return {
    id,
    title: `Card ${id}`,
    estimate,
    events: [
      trans(startMs, "draft", "ready", "build", "ready"),
      trans(releaseMs - HOUR, "build", "doing", "release", "ready"),
      { kind: "answer", at: iso(releaseMs), column: "release", pass: true },
      trans(closeMs, "release", "ready", "closed", ""),
    ],
  };
}

function monthCards(durationsHours: number[], releaseLeadHours = 2, baseMs = T0) {
  const cards = durationsHours.map((hours, i) => {
    const close = baseMs + (i + 2) * DAY;
    const release = close - hours * HOUR;
    return deliveryCard(`d${i}`, release - releaseLeadHours * HOUR, release, close);
  });
  return { columns: ["build", "release"], cards };
}

describe("cycle-time percentiles and clocks", () => {
  test("nearest-rank percentiles match hand-computed p50, p85 and p95 for n = 1, n = 0 and a fixture set", () => {
    expect(percentiles([42])).toEqual({ p50: 42, p85: 42, p95: 42, n: 1 });
    expect(percentiles([])).toEqual({ p50: null, p85: null, p95: null, n: 0 });
    expect(percentiles(null as any)).toEqual({ p50: null, p85: null, p95: null, n: 0 });
    expect(percentiles([10, 20, 30, 40, 50, 60, 70, 80, 90, 100])).toEqual({
      p50: 50,
      p85: 90,
      p95: 100,
      n: 10,
    });
    const twenty = Array.from({ length: 20 }, (_, i) => i * 10);
    expect(percentiles(twenty)).toEqual({ p50: 90, p85: 160, p95: 180, n: 20 });
    expect(percentiles([NaN, -1, "x" as any, Infinity, 10])).toEqual({ p50: 10, p85: 10, p95: 10, n: 1 });
  });

  test("cycleInputs normalises UTC ranges, board order, lead and delivery starts, and retries", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);

    expect(input.range).toEqual({
      from: "2027-01-10T00:00:00.000Z",
      to: "2027-01-16T23:59:59.999Z",
      fromMs: T0,
      toMs: T0 + 7 * DAY - 1,
      days: 7,
    });
    expect(input.columns.map((c: any) => [c.id, c.title, c.action, c.order])).toEqual([
      ["build", "Build", null, 0],
      ["review", "Review", "agent", 1],
      ["release", "Release", "human", 2],
      ["deps", "Deps", null, 3],
    ]);
    expect(input.cards.map((c: any) => c.id)).toEqual(["c1", "c2", "c3", "c4", "c5", "7"]);
    const c1 = input.cards.find((c: any) => c.id === "c1");
    const c2 = input.cards.find((c: any) => c.id === "c2");
    const c4 = input.cards.find((c: any) => c.id === "c4");
    const c5 = input.cards.find((c: any) => c.id === "c5");
    expect(c1.estimate).toBe("m");
    expect(c1.closedAt).toBe(T0 + 48 * HOUR);
    expect(c1.releasedAt).toBe(T0 + 10 * HOUR);
    expect(c1.transitions.map((t: any) => t.at)).toEqual([...c1.transitions.map((t: any) => t.at)].sort((a: number, b: number) => a - b));
    expect(c1.runs.map((r: any) => r.kind)).toContain("agent");
    expect(c2.runs.map((r: any) => r.kind)).toContain("command");
    expect(c2.releasedAt).toBe(T0 + 18 * HOUR);
    expect(c2.closedAt).toBe(T0 + 36 * HOUR);
    expect(c4.estimate).toBe("s");
    expect(c4.closedAt).toBe(T0 - 2 * DAY);
    expect(c5.estimate).toBe("unknown");
    expect(input.retries).toEqual({ c1: 1, c2: 0, c3: 0, c4: 0, c5: 0, "7": 0 });
    expect(input.before.from).toBe("2027-01-03T00:00:00.000Z");
    expect(input.before.to).toBe("2027-01-09T23:59:59.999Z");
    expect(input.before.cards.map((c: any) => c.id)).toEqual(["p1"]);
    expect(input.clock).toBe("lead");
  });

  test("cycleInputs covers string ranges, RFC dates, invalid days, source ranges, previous fallback and empty input", () => {
    const stringRange = cycleInputs({ cards: [] }, { from: "2027-01-10", to: "2027-01-16" });
    expect(stringRange.range.days).toBe(7);
    expect(stringRange.range.fromMs).toBe(Date.UTC(2027, 0, 10));

    const rfcRange = cycleInputs({ from: "2027-01-10T12:30:00Z", to: "2027-01-11T01:00:00Z", cards: [] }, null);
    expect(rfcRange.range.fromMs).toBe(Date.UTC(2027, 0, 10));
    expect(rfcRange.range.toMs).toBe(Date.UTC(2027, 0, 11, 23, 59, 59, 999));

    const invalid = cycleInputs({ cards: [] }, { from: "2027-02-30", to: "2027-02-31" });
    expect(invalid.range.fromMs).toBe(0);
    expect(invalid.range.toMs).toBe(DAY - 1);

    const reverse = cycleInputs({ cards: [] }, { from: 20, to: 10 });
    expect(reverse.range.fromMs).toBe(0);

    const noColumns = cycleInputs(
      {
        cards: [
          {
            id: "z",
            events: [
              trans(T0, "draft", "ready", "mystery", "ready"),
              trans(T0 + HOUR, "mystery", "ready", "build", "awaiting"),
              trans(T0 + 2 * HOUR, "build", "awaiting", "closed", ""),
            ],
            runs: [{ column: "run-col", kind: "whatever", started_at: iso(T0) }],
          },
        ],
      },
      { from: T0, to: T0 + DAY },
      null,
      { clock: "delivery" },
    );
    expect(noColumns.clock).toBe("delivery");
    expect(noColumns.columns.map((c: any) => c.id)).toEqual(["mystery", "build", "run-col"]);
    expect(noColumns.columns[0].title).toBe("Mystery");

    const beforeFallback = cycleInputs(
      { columns: ["build"], cards: [] },
      { from: T0, to: T0 + 2 * DAY },
      { cards: [leadCard("old", T0 - 5 * DAY, T0 - 3 * DAY)] },
      { clock: "other" },
    );
    expect(beforeFallback.clock).toBe("lead");
    expect(beforeFallback.before.fromMs).toBe(T0 - 2 * DAY);
    expect(beforeFallback.before.toMs).toBe(T0 - 1);

    const empty = cycleInputs(null, null);
    expect(empty.columns).toEqual([]);
    expect(empty.cards).toEqual([]);
    expect(empty.before).toBe(null);

    const beforeRaw = cycleInputs(
      { columns: ["build"], cards: [] },
      { from: "2027-01-10", to: "2027-01-16" },
      { from: "2027-01-03", to: "2027-01-09", cards: [] },
    );
    expect(beforeRaw.before.fromMs).toBe(Date.UTC(2027, 0, 3));
    expect(beforeRaw.before.toMs).toBe(Date.UTC(2027, 0, 9, 23, 59, 59, 999));

    const rework = cycleInputs(
      {
        columns: ["build"],
        cards: [
          {
            id: "r",
            events: [
              trans(T0, "draft", "ready", "build", "ready"),
              { kind: "rework", at: iso(T0 + HOUR), column: "build", to: "build" },
              { kind: "answer", at: iso(T0 + 2 * HOUR), column: "release", pass: false },
              { kind: "answer", at: iso(T0 + 3 * HOUR), column: "release", outcome: "fail" },
              trans(T0 + 4 * HOUR, "build", "ready", "closed", ""),
            ],
          },
        ],
      },
      { from: "2027-01-10", to: "2027-01-16" },
    );
    expect(rework.cards[0].transitions.find((t: any) => t.kind === "rework")).toMatchObject({
      from: "build",
      to: "build",
      sub: "ready",
    });
    expect(rework.cards[0].releasedAt).toBe(null);
    expect(rework.cards[0].answers.map((a: any) => a.pass)).toEqual([false, false]);
  });

  test("cyclePercentiles computes lead and delivery clocks, excludes open cards and suppresses small or empty compare", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);

    const lead = cyclePercentiles(input, "lead");
    expect(lead.clock).toBe("lead");
    expect(lead.current).toEqual({ p50: 24 * HOUR, p85: 48 * HOUR, p95: 48 * HOUR, n: 2 });
    expect(lead.before).toEqual({ p50: 24 * HOUR, p85: 24 * HOUR, p95: 24 * HOUR, n: 1 });
    expect(lead.compare).toBe(true);
    expect(lead.suppressed).toBe(true);
    expect(lead.delta).toEqual({ p50: null, p85: null, p95: null });

    const delivery = cyclePercentiles(input, "delivery");
    expect(delivery.clock).toBe("delivery");
    expect(delivery.current).toEqual({ p50: 18 * HOUR, p85: 38 * HOUR, p95: 38 * HOUR, n: 2 });

    const noBefore = cycleInputs(raw, current);
    const noCompare = cyclePercentiles(noBefore, "nonsense");
    expect(noCompare.clock).toBe("lead");
    expect(noCompare.before).toBe(null);
    expect(noCompare.compare).toBe(false);
    expect(noCompare.suppressed).toBe(true);

    const emptyCurrent = cycleInputs({ columns: ["build"], cards: [] }, current, before);
    expect(cyclePercentiles(emptyCurrent, "lead").suppressed).toBe(true);

    const emptyBefore = cycleInputs(raw, current, { range: { from: T0 - 7 * DAY, to: T0 }, report: { columns: ["build"], cards: [] } });
    expect(cyclePercentiles(emptyBefore, "lead").before.n).toBe(0);
    expect(cyclePercentiles(emptyBefore, "lead").suppressed).toBe(true);

    expect(cyclePercentiles(null as any, "delivery").current.n).toBe(0);
  });

  test("cyclePercentiles emits deltas when both periods have at least five closed cards", () => {
    const currentReport = monthCards([10, 20, 30, 40, 50]);
    const beforeReport = monthCards([20, 30, 40, 50, 60], 2, T0 - 7 * DAY);
    const input = cycleInputs(currentReport, range, { range: { from: T0 - 7 * DAY, to: T0 }, report: beforeReport });
    const stats = cyclePercentiles(input, "delivery");
    expect(stats.current).toEqual({ p50: 30 * HOUR, p85: 50 * HOUR, p95: 50 * HOUR, n: 5 });
    expect(stats.before).toEqual({ p50: 40 * HOUR, p85: 60 * HOUR, p95: 60 * HOUR, n: 5 });
    expect(stats.suppressed).toBe(false);
    expect(stats.delta).toEqual({ p50: -10 * HOUR, p85: -10 * HOUR, p95: -10 * HOUR });

    const small = cycleInputs(monthCards([10, 20, 30, 40]), range, { range: { from: T0 - 7 * DAY, to: T0 }, report: beforeReport });
    expect(cyclePercentiles(small, "delivery").suppressed).toBe(true);
  });
});

describe("cycle-time column segments", () => {
  test("column segments classify queueing, working, gates, publish and human wait in board order", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const rows = timeByColumn(input);
    expect(rows.map((r: any) => r.id)).toEqual(["build", "review", "release", "deps"]);

    const build = rows[0];
    expect(build.current).toEqual({
      n: 2,
      queue: 2 * HOUR,
      working: 2 * HOUR,
      gate: 0,
      publish: 0,
      human: 0,
    });
    expect(build.before).toEqual({
      n: 1,
      queue: HOUR,
      working: 23 * HOUR,
      gate: 0,
      publish: 0,
      human: 0,
    });

    const review = rows[1];
    expect(review.current).toEqual({
      n: 1,
      queue: 2 * HOUR,
      working: 50 * 60000,
      gate: 70 * 60000,
      publish: HOUR,
      human: 0,
    });

    const release = rows[2];
    expect(release.current).toEqual({
      n: 2,
      queue: 0,
      working: 0,
      gate: 0,
      publish: 0,
      human: HOUR,
    });

    const deps = rows[3];
    expect(deps.current).toEqual({
      n: 1,
      queue: 18 * HOUR,
      working: 0,
      gate: 0,
      publish: 0,
      human: 0,
    });

    for (const card of input.cards.filter((c: any) => c.id === "c1" || c.id === "c2")) {
      const total = rows.reduce((sum: number, row: any) => {
        const keys = ["queue", "working", "gate", "publish", "human"];
        return sum + keys.reduce((s: number, key: string) => s + (row.id === "review" || row.id === "deps" || row.id === "release" || row.id === "build" ? row.current[key] || 0 : 0), 0);
      }, 0);
      expect(total).toBeGreaterThan(0);
      void card;
    }
  });

  test("timeByColumn handles no before period, empty columns, open-ended gates and every sub-column state", () => {
    const noBefore = cycleInputs({ columns: ["build"], cards: [] }, range);
    const emptyRows = timeByColumn(noBefore);
    expect(emptyRows).toEqual([
      {
        id: "build",
        title: "Build",
        action: null,
        order: 0,
        current: { n: 0, queue: null, working: null, gate: null, publish: null, human: null },
        before: { n: 0, queue: null, working: null, gate: null, publish: null, human: null },
      },
    ]);

    const card = {
      id: "states",
      title: "All states",
      estimate: "l",
      events: [
        trans(T0, "draft", "ready", "build", "ready"),
        trans(T0 + 30 * 60000, "build", "ready", "build", "published"),
        trans(T0 + HOUR, "build", "published", "build", "doing"),
        trans(T0 + 2 * HOUR, "build", "doing", "build", "done"),
        trans(T0 + 3 * HOUR, "build", "done", "review", "ready"),
        trans(T0 + 4 * HOUR, "review", "ready", "review", "awaiting"),
        trans(T0 + 5 * HOUR, "review", "awaiting", "review", "mystery"),
        trans(T0 + 6 * HOUR, "review", "mystery", "review", "awaiting"),
        trans(T0 + 7 * HOUR, "review", "awaiting", "release", "ready"),
        trans(T0 + 8 * HOUR, "release", "ready", "closed", ""),
        trans(T0 + 8 * HOUR, "release", "ready", "closed", ""),
      ],
      runs: [
        { column: "build", kind: "gate", started_at: iso(T0 + HOUR), ended_at: iso(T0 + HOUR + 10 * 60000) },
        { column: "build", kind: "gate", started_at: iso(T0 + HOUR + 5 * 60000), ended_at: iso(T0 + HOUR + 20 * 60000) },
        { column: "build", kind: "gate", started_at: iso(T0 + HOUR + 10 * 60000), ended_at: iso(T0 + HOUR + 10 * 60000) },
      ],
    };
    const input = cycleInputs({ columns: ["build", { id: "review" }, "release"], cards: [card] }, range);
    const rows = timeByColumn(input);
    expect(rows.map((r: any) => r.id)).toEqual(["build", "review", "release"]);
    expect(rows[0].current).toEqual({
      n: 1,
      queue: HOUR,
      working: 40 * 60000,
      gate: 20 * 60000,
      publish: HOUR,
      human: 0,
    });
    expect(rows[1].current).toEqual({
      n: 1,
      queue: 2 * HOUR,
      working: 0,
      gate: 0,
      publish: 0,
      human: 2 * HOUR,
    });
    expect(rows[2].current).toEqual({
      n: 1,
      queue: 0,
      working: 0,
      gate: 0,
      publish: 0,
      human: HOUR,
    });

    const openGate = cycleInputs(
      {
        columns: ["build"],
        cards: [
          {
            id: "open-gate",
            events: [
              trans(T0, "draft", "ready", "build", "ready"),
              trans(T0 + HOUR, "build", "ready", "build", "doing"),
              trans(T0 + 2 * HOUR, "build", "doing", "closed", ""),
            ],
            runs: [{ column: "build", kind: "gate", started_at: iso(T0 + HOUR), ended_at: "" }],
          },
        ],
      },
      range,
    );
    expect(timeByColumn(openGate)[0].current).toMatchObject({ gate: HOUR, working: 0 });

    const manual = timeByColumn({
      columns: [{ id: "build", title: "Build", action: null, order: 0 }],
      cards: [
        {
          id: "x",
          title: "X",
          estimate: "m",
          transitions: [
            { at: T0, from: "draft", fromSub: "ready", to: "short", sub: "ready", kind: "transition" },
            { at: T0, from: "short", fromSub: "ready", to: "short", sub: "ready", kind: "transition" },
            { at: T0 + 2 * HOUR, from: "short", fromSub: "ready", to: "closed", sub: "", kind: "transition" },
          ],
          runs: [],
          answers: [],
          releasedAt: null,
          closedAt: T0 + 2 * HOUR,
        },
      ],
      range: { from: T0, to: T0 + DAY },
    });
    expect(manual[0].current.n).toBe(0);

    const malformed = timeByColumn({ columns: [null, { id: "build" }], cards: "bad", range: null } as any);
    expect(malformed.length).toBe(2);
    expect(malformed[1].title).toBe("Build");
    expect(timeByColumn(null as any)).toEqual([]);
  });
});

describe("cycle-time scatter and headline", () => {
  test("scatter points place each closed card at its UTC close date and cycle time, coloured by estimate and sized by retries", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const lead = scatterPoints(input, "lead");
    expect(lead.clock).toBe("lead");
    expect(lead.n).toBe(2);
    expect(lead.points.map((p: any) => [p.id, p.closeDate, p.estimate, p.retries, p.size])).toEqual([
      ["c2", "2027-01-11", "s", 0, 0],
      ["c1", "2027-01-12", "m", 1, 1],
    ]);
    expect(lead.points[0].xMs).toBe(Date.UTC(2027, 0, 11));
    expect(lead.points[0].yMs).toBe(24 * HOUR);
    expect(lead.references).toEqual([
      { key: "p50", label: `p50 · ${formatDuration((24 * HOUR) / 1000)}`, yMs: 24 * HOUR },
      { key: "p85", label: `p85 · ${formatDuration((48 * HOUR) / 1000)}`, yMs: 48 * HOUR },
    ]);

    const delivery = scatterPoints(input, "delivery");
    expect(delivery.clock).toBe("delivery");
    expect(delivery.points.map((p: any) => [p.id, p.yMs])).toEqual([
      ["c2", 18 * HOUR],
      ["c1", 38 * HOUR],
    ]);

    const empty = scatterPoints(cycleInputs({ columns: ["build"], cards: [] }, current), "lead");
    expect(empty).toEqual({ clock: "lead", n: 0, points: [], references: [], p50: null, p85: null });
    expect(scatterPoints(null as any).n).toBe(0);
    expect(scatterPoints({ cards: [], range: { from: "2027-01-10", to: "2027-01-16" } }, "lead").n).toBe(0);
  });

  test("scatterPoints skips closed cards with no valid duration, unknown retries and no estimate", () => {
    const report = {
      columns: ["build", "release"],
      cards: [
        {
          id: "no-start",
          title: "No start",
          events: [trans(T0 + 2 * HOUR, "build", "doing", "closed", "")],
        },
        deliveryCard("no-answer", T0, T0 + 20 * HOUR, T0 + 30 * HOUR),
        {
          id: "no-title",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + HOUR, "build", "ready", "release", "ready"),
            { kind: "answer", at: iso(T0 + HOUR), column: "release", outcome: "pass" },
            trans(T0 + 2 * HOUR, "release", "ready", "closed", ""),
          ],
        },
        {
          id: "closes-after",
          events: [trans(T0, "draft", "ready", "build", "ready"), trans(T0 + 8 * DAY, "build", "ready", "closed", "")],
        },
      ],
    };
    const input = cycleInputs(report, range);
    const scatter = scatterPoints(input, "delivery");
    expect(scatter.points.map((p: any) => [p.id, p.retries, p.estimate])).toEqual([
      ["no-title", 0, "unknown"],
      ["no-answer", 0, "m"],
    ]);
    expect(scatter.points[0].title).toBe("");
  });

  test("the p50 delivery headline reports its value, n and delta or suppressed delta", () => {
    const current = monthCards([10, 20, 30, 40, 50]);
    const before = monthCards([20, 30, 40, 50, 60], 2, T0 - 7 * DAY);
    const beforeOpt = { range: { from: T0 - 7 * DAY, to: T0 }, report: before };
    const input = cycleInputs(current, range, beforeOpt);
    const better = cycleHeadline(input);
    expect(better).toMatchObject({
      value: 30 * HOUR,
      beforeValue: 40 * HOUR,
      n: 5,
      beforeN: 5,
      delta: -10 * HOUR,
      suppressed: false,
      display: formatDuration((30 * HOUR) / 1000),
      deltaText: `↓ ${formatDuration((10 * HOUR) / 1000)} vs previous`,
      better: true,
    });

    const same = cycleHeadline(cycleInputs(current, range, { range: { from: T0 - 7 * DAY, to: T0 }, report: monthCards([10, 20, 30, 40, 50], 2, T0 - 7 * DAY) }));
    expect(same.delta).toBe(0);
    expect(same.deltaText).toBe("no change");
    expect(same.better).toBe(null);

    const worse = cycleHeadline(
      cycleInputs(monthCards([20, 30, 40, 50, 60]), range, { range: { from: T0 - 7 * DAY, to: T0 }, report: monthCards([10, 20, 30, 40, 50], 2, T0 - 7 * DAY) }),
    );
    expect(worse.delta).toBe(10 * HOUR);
    expect(worse.deltaText).toBe(`↑ ${formatDuration((10 * HOUR) / 1000)} vs previous`);
    expect(worse.better).toBe(false);

    const noCompare = cycleHeadline(cycleInputs(current, range));
    expect(noCompare.suppressed).toBe(true);
    expect(noCompare.deltaText).toBe("");
    expect(noCompare.n).toBe(5);
    expect(noCompare.beforeValue).toBe(null);

    const small = cycleHeadline(cycleInputs(monthCards([10, 20, 30, 40]), range, beforeOpt));
    expect(small.suppressed).toBe(true);
    expect(small.deltaText).toBe("");
    expect(small.n).toBe(4);

    const emptyBefore = cycleHeadline(
      cycleInputs(current, range, { range: { from: T0 - 7 * DAY, to: T0 }, report: { columns: ["build", "release"], cards: [] } }),
    );
    expect(emptyBefore.suppressed).toBe(true);
    expect(emptyBefore.beforeN).toBe(0);
    expect(emptyBefore.deltaText).toBe("");
    expect(emptyBefore.n).toBe(5);

    const noDelivery = cycleHeadline(
      cycleInputs(
        {
          columns: ["build"],
          cards: [leadCard("a", T0, T0 + DAY), leadCard("b", T0, T0 + DAY)],
        },
        range,
      ),
    );
    expect(noDelivery.value).toBe(null);
    expect(noDelivery.display).toBe("—");
    expect(noDelivery.suppressed).toBe(true);
    expect(noDelivery.deltaText).toBe("");
    expect(noDelivery.n).toBe(0);

    const nullInput = cycleHeadline(null as any);
    expect(nullInput.display).toBe("—");
    expect(nullInput.deltaText).toBe("");
    expect(nullInput.n).toBe(0);
  });

describe("cycle-time spark", () => {
  test("cycleSpark returns p50 delivery per bucket and skips empty buckets", () => {
    const current = monthCards([10, 20, 30, 40, 50]);
    const input = cycleInputs(current, { from: T0, to: T0 + 30 * DAY });
    const spark = cycleSpark(input, "delivery", 5);
    expect(spark.n).toBe(5);
    expect(spark.values).toEqual([20 * HOUR, 50 * HOUR]);
    const leadSpark = cycleSpark(input, "lead", 5);
    expect(leadSpark.n).toBe(5);
    expect(leadSpark.values.length).toBe(2);
    expect(cycleSpark(input, "nonsense", 5).values.length).toBeGreaterThan(0);
    expect(cycleSpark(input, "delivery", 0)).toEqual({ values: [30 * HOUR], n: 5 });
    expect(cycleSpark(input, "delivery", 99).values.length).toBeGreaterThan(0);
    expect(cycleSpark(input, "delivery", "bad" as any).values.length).toBeGreaterThan(0);
    expect(cycleSpark(null as any)).toEqual({ values: [], n: 0 });
    expect(cycleSpark(cycleInputs({ columns: ["build"], cards: [] }, { from: T0, to: T0 + DAY }))).toEqual({ values: [], n: 0 });
    const noDelivery = cycleInputs(
      {
        columns: ["build"],
        cards: [{ id: "openless", events: [trans(T0 + HOUR, "build", "doing", "closed", "")] }],
      },
      { from: T0, to: T0 + DAY },
    );
    expect(cycleSpark(noDelivery, "delivery", 4)).toEqual({ values: [], n: 0 });
  });
});

describe("cycle-time acceptance definitions", () => {
  test("lead time starts at draft to entry ready and delivery time starts at the release pass with the release to deps fallback", () => {
    const report = {
      columns: ["build", "release", "deps"],
      cards: [
        {
          id: "passed",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + 2 * HOUR, "build", "doing", "release", "ready"),
            { kind: "answer", at: iso(T0 + 3 * HOUR), column: "release", pass: true },
            trans(T0 + 5 * HOUR, "release", "ready", "closed", ""),
          ],
        },
        {
          id: "fallback",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + HOUR, "build", "ready", "release", "ready"),
            trans(T0 + 4 * HOUR, "release", "ready", "deps", "ready"),
            trans(T0 + 6 * HOUR, "deps", "ready", "closed", ""),
          ],
        },
      ],
    };
    const input = cycleInputs(report, range);
    const passed = input.cards.find((c: any) => c.id === "passed");
    const fallback = input.cards.find((c: any) => c.id === "fallback");
    expect(passed.releasedAt).toBe(T0 + 3 * HOUR);
    expect(fallback.releasedAt).toBe(T0 + 4 * HOUR);
    const delivery = cyclePercentiles(input, "delivery");
    expect(delivery.current.p50).toBe(2 * HOUR);
    expect(delivery.current.n).toBe(2);
    const lead = cyclePercentiles(input, "lead");
    expect(lead.current.p50).toBe(5 * HOUR);
  });

  test("open cards are excluded from cycle-time percentiles and n counts closed cards only", () => {
    const report = {
      columns: ["build", "release"],
      cards: [
        {
          id: "closed",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + HOUR, "build", "ready", "release", "ready"),
            { kind: "answer", at: iso(T0 + 2 * HOUR), column: "release", pass: true },
            trans(T0 + 3 * HOUR, "release", "ready", "closed", ""),
          ],
        },
        {
          id: "open",
          events: [trans(T0, "draft", "ready", "build", "ready")],
        },
      ],
    };
    const input = cycleInputs(report, range);
    expect(cyclePercentiles(input, "lead").current.n).toBe(1);
    expect(cyclePercentiles(input, "delivery").current.n).toBe(1);
    expect(scatterPoints(input, "lead").n).toBe(1);
    expect(timeByColumn(input)[0].current.n).toBe(1);
  });

  test("time-per-column segments sum to lead time for a fixture with a rework and a human wait", () => {
    const report = {
      columns: ["build", "review", "release"],
      cards: [
        {
          id: "reworked",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + HOUR, "build", "ready", "build", "doing"),
            { kind: "rework", at: iso(T0 + 2 * HOUR), column: "build", to: "build" },
            trans(T0 + 3 * HOUR, "build", "ready", "review", "awaiting"),
            trans(T0 + 4 * HOUR, "review", "awaiting", "release", "ready"),
            { kind: "answer", at: iso(T0 + 4 * HOUR + 30 * 60000), column: "release", pass: true },
            trans(T0 + 5 * HOUR, "release", "ready", "closed", ""),
          ],
        },
      ],
    };
    const input = cycleInputs(report, range);
    const lead = cyclePercentiles(input, "lead").current.p50;
    const rows = timeByColumn(input);
    const keys = ["queue", "working", "gate", "publish", "human"];
    const total = rows.reduce(
      (sum: number, row: any) => sum + keys.reduce((rowSum: number, key: string) => rowSum + (row.current[key] || 0), 0),
      0,
    );
    expect(lead).toBe(5 * HOUR);
    expect(total).toBe(lead);
    expect(rows[0].current).toMatchObject({ queue: 2 * HOUR, working: HOUR, gate: 0, publish: 0, human: 0 });
    expect(rows[1].current).toMatchObject({ human: HOUR });
    expect(rows[2].current).toMatchObject({ human: HOUR });
  });

  test("percentile compare shows the before range n and suppresses delta when before has no closed cards", () => {
    const input = cycleInputs(monthCards([10, 20, 30, 40, 50]), range, {
      range: { from: T0 - 7 * DAY, to: T0 },
      report: { columns: ["build", "release"], cards: [] },
    });
    const stats = cyclePercentiles(input, "delivery");
    expect(stats.before).toEqual({ p50: null, p85: null, p95: null, n: 0 });
    expect(stats.compare).toBe(true);
    expect(stats.suppressed).toBe(true);
    expect(stats.delta).toEqual({ p50: null, p85: null, p95: null });
  });

  test("a card closed before or after the selected range is excluded and range boundaries use UTC dates", () => {
    const startOfRange = Date.UTC(2027, 0, 10);
    const endOfRange = Date.UTC(2027, 0, 16, 23, 59, 59, 999);
    const report = {
      columns: ["build", "release"],
      cards: [
        leadCard("before", startOfRange - 2 * HOUR, startOfRange - 1),
        leadCard("at-start", startOfRange - HOUR, startOfRange),
        leadCard("at-end", endOfRange - HOUR, endOfRange),
        leadCard("after", endOfRange + HOUR, endOfRange + 1),
      ],
    };
    const input = cycleInputs(report, { from: "2027-01-10", to: "2027-01-16" });
    const scatter = scatterPoints(input, "lead");
    expect(scatter.points.map((p: any) => [p.id, p.closeDate])).toEqual([
      ["at-start", "2027-01-10"],
      ["at-end", "2027-01-16"],
    ]);
    expect(cyclePercentiles(input, "lead").current.n).toBe(2);
  });
});
});


function beforeReport(durationsHours: number[], baseMs: number) {
  const raw = monthCards(durationsHours, 2, baseMs);
  return {
    range: { from: baseMs, to: baseMs + 30 * DAY },
    report: raw,
  };
}

function monthInput(currentHours: number[], beforeHours: number[] | null, opts: any = {}) {
  const currentRange = { from: T0, to: T0 + 30 * DAY };
  const before = beforeHours
    ? beforeReport(beforeHours, T0 - 30 * DAY)
    : null;
  return cycleInputs(monthCards(currentHours, 2, T0), currentRange, before, opts);
}

describe("cycle-time rendering", () => {
  test("the view renders no closed cards instead of NaN for an empty range", () => {
    const { raw, before } = reportFixture();
    const empty = cycleInputs({ columns: raw.columns, cards: [] }, range, before);
    const columnOnly = cycleInputs({ columns: raw.columns, cards: [] }, range);
    const noColumns = cycleInputs({ columns: [], cards: [] }, range);
    const html = cycleSectionHTML(empty);
    const noSeries = cycleSectionHTML(noColumns);
    expect(html).toContain("no closed cards");
    expect(html).not.toContain("NaN");
    expect(html).not.toContain("undefined");
    expect(html).not.toContain("null");
    expect(noSeries).not.toContain("NaN");
    expect(noSeries).toContain("no closed cards");
    expect(cyclePercentilesHTML(empty, "delivery")).toContain("no closed cards");
    expect(cycleScatterHTML(empty, "delivery")).toContain("no closed cards");
    expect(timeByColumnHTML(empty)).toContain("no closed cards");
    expect(timeByColumnHTML(null)).toContain("no closed cards");
    const columnHtml = timeByColumnHTML(columnOnly);
    expect(columnHtml).toContain("<td>—</td>");
    expect(columnHtml).toContain("no closed cards");
    expect(columnHtml).not.toContain("<svg");
  });

  test("scatter clock toggle switches between lead and delivery times and reference lines are labelled p50 and p85", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const lead = cycleSectionHTML(input, { clock: "lead" });
    const delivery = cycleSectionHTML(input, { clock: "delivery" });
    expect(lead).toContain('data-clock="lead" aria-pressed="true"');
    expect(lead).toContain('data-clock="delivery" aria-pressed="false"');
    expect(delivery).toContain('data-clock="lead" aria-pressed="false"');
    expect(delivery).toContain('data-clock="delivery" aria-pressed="true"');
    expect(delivery).toContain('data-clock-view="delivery"');
    expect(lead).toContain(`p50 · ${formatDuration((24 * HOUR) / 1000)}`);
    expect(lead).toContain(`p85 · ${formatDuration((48 * HOUR) / 1000)}`);
    expect(delivery).toContain(`p50 · ${formatDuration((18 * HOUR) / 1000)}`);
    expect(delivery).toContain(`p85 · ${formatDuration((38 * HOUR) / 1000)}`);
    expect((lead.match(/stroke-dasharray="4 3"/g) || []).length).toBeGreaterThanOrEqual(2);
    expect((delivery.match(/stroke-dasharray="4 3"/g) || []).length).toBeGreaterThanOrEqual(2);
    expect(lead).not.toBe(delivery);

    const deliveryInput = cycleInputs(raw, current, before, { clock: "delivery" });
    expect(cycleSectionHTML(deliveryInput)).toContain('data-clock="delivery" aria-pressed="true"');
    expect(cycleScatterHTML(deliveryInput)).toContain('data-clock-view="delivery"');
    expect(cyclePercentilesHTML(deliveryInput)).toContain("Delivery time");
  });

  test("scatter circles are coloured by estimate and sized by retries with card ids for navigation", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = cycleScatterHTML(input, "lead");
    const circle = (id: string) => (html.match(new RegExp(`<circle[^>]*data-card="${id}"[^>]*>`)) || [""])[0];
    expect(circle("c1")).toContain('fill="var(--chart-pine-1)"');
    expect(circle("c1")).toContain('r="5.5"');
    expect(circle("c1")).toContain('data-card-id="c1"');
    expect(circle("c2")).toContain('fill="var(--chart-pine-3)"');
    expect(circle("c2")).toContain('r="2.5"');
    expect(html).toContain("Close date");
    expect(html).toContain("Estimate");
    expect(html).toContain("Retries");
    expect(html).toContain("Cycle time");
    expect(html).toContain("Second (c2)");
  });

  test("percentile figures show the compare ghost and delta only when both periods have enough cards", () => {
    const worse = monthInput([10, 20, 30, 40, 50], [20, 40, 60, 80, 100]);
    const worseHtml = cycleSectionHTML(worse, { clock: "delivery" });
    expect(worseHtml).toContain('data-before="p50"');
    expect(worseHtml).toContain("prev n = 5");
    expect(worseHtml).toContain("vs previous");
    expect(worseHtml).toContain("headline-delta better");
    expect(worseHtml).toContain("Build · previous");

    const better = monthInput([20, 40, 60, 80, 100], [10, 20, 30, 40, 50]);
    const betterHtml = cycleSectionHTML(better, { clock: "delivery" });
    expect(betterHtml).toContain("headline-delta worse");

    const same = monthInput([20, 40, 60, 80, 100], [20, 40, 60, 80, 100]);
    const sameHtml = cycleSectionHTML(same, { clock: "delivery" });
    expect(sameHtml).toContain("no change");
    expect(sameHtml).toContain("headline-delta neutral");

    const unsuppressed = monthInput([10, 20, 30, 40, 50], null);
    const plain = cycleSectionHTML(unsuppressed, { clock: "delivery" });
    expect(plain).not.toContain("data-before=");
    expect(plain).not.toContain("vs previous");
    expect(plain).not.toContain("prev n =");

    const { raw, before } = reportFixture();
    const suppressed = cycleInputs(raw, range, before);
    const suppressedHtml = cyclePercentilesHTML(suppressed, "lead");
    expect(suppressedHtml).toContain("prev n = 1");
    expect(suppressedHtml).toContain("prev n = 1</div>");
    expect(suppressedHtml).not.toContain("vs previous");
  });

  test("the cycle-time section uses only charts primitives and Charts colour classes with no raw hex colours", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = cycleSectionHTML(input, { clock: "lead" });
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}/);
    expect(html).not.toContain("<rect");
    expect(html).not.toContain("rx=");
    expect(html).toContain('class="chart-plot"');
    expect(html).toContain('class="chart-grid"');
    expect(html).toContain('class="chart-reference"');
    expect(html).toContain('class="chart-bar chart-bar-cause"');
    expect(html).toContain('fill="var(--chart-pine-1)"');
    expect(html).toContain('fill="var(--chart-pine-3)"');
    expect(html).toContain('fill="var(--well)"');
    expect(html).toContain('fill="var(--fjord)"');
    expect(html).toContain('fill="var(--ochre)"');
    expect(html).toContain('fill="var(--faint)"');
    expect(html).toContain('fill="var(--muted)"');
    expect(html).toContain("Lead");
    expect(html).toContain("Delivery");
  });

  test("every cycle-time chart carries a finding aria-label and an equivalent table view", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = cycleSectionHTML(input, { clock: "lead" });
    expect(html).toContain('data-report-section="cycle-time"');
    expect(html).toContain('role="group" aria-label="Lead time · p50');
    expect(html).toContain('role="group" aria-label="Where the time went"');
    expect(html).toContain('role="group" aria-label="2 cards closed · p50');
    expect(html).toContain('role="img" aria-label="Where the time went"');
    expect(html).not.toContain('role="img" aria-label="Build · median');
    expect(html).not.toContain('role="img" aria-label="Review · median');
    expect((html.match(/role="img" aria-label="Where the time went"/g) || []).length).toBe(1);
    expect((html.match(/<details class="chart-table-details"><summary>View as table<\/summary><table class="chart-table">/g) || []).length).toBe(3);
    expect((html.match(/class="chart-title"/g) || []).length).toBe(3);
    expect(html).toContain("<th>Percentile</th>");
    expect(html).toContain("<th>Queueing</th>");
    expect(html).toContain("<th>Close date</th>");
    expect(html).toContain("<td>p50</td>");
    expect(html).toContain("UTC close date");
    expect(html).toContain("Median time per card · queueing, working, gates, publish and human wait");
    expect(html).not.toContain("Lead and delivery time · UTC dates");
  });

  test("Where the time went draws one labelled row per column on a shared time scale", () => {
    const report = {
      columns: ["build", "release"],
      cards: [
        {
          id: "fast",
          title: "Fast",
          events: [trans(T0, "draft", "ready", "build", "ready"), trans(T0 + 10 * HOUR, "build", "ready", "closed", "")],
        },
        {
          id: "slow",
          title: "Slow",
          events: [
            trans(T0, "draft", "ready", "build", "ready"),
            trans(T0 + 10 * HOUR, "build", "ready", "release", "ready"),
            trans(T0 + 30 * HOUR, "release", "ready", "closed", ""),
          ],
        },
      ],
    };
    const input = cycleInputs(report, { from: T0, to: T0 + 2 * DAY });
    const html = timeByColumnHTML(input);
    expect((html.match(/class="chart-title"/g) || []).length).toBe(1);
    expect(html).toContain(">Where the time went</figcaption>");
    expect(html).toContain(">Build</text>");
    expect(html).toContain(">Release</text>");
    expect(html).not.toContain('class="report-cycle-column"');
    const span = (key: string) => {
      const row = html.match(new RegExp(`data-row="${key}"[\\s\\S]*?<path[^>]*d="([^"]+)"`));
      expect(row).not.toBeNull();
      const numbers = row![1].match(/-?\d+(?:\.\d+)?/g)!.map(Number);
      return numbers[4] - numbers[0];
    };
    const build = span("build");
    const release = span("release");
    expect(build).toBeGreaterThan(0);
    expect(Math.abs(release - build * 2)).toBeLessThan(0.1);
    expect((html.match(/<svg class="chart-plot"/g) || []).length).toBe(1);
  });

  test("Where the time went adds compare ghost rows without double column anchors", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = timeByColumnHTML(input);
    const rows = timeByColumn(input);
    for (const row of rows) {
      expect((html.match(new RegExp(`id="${flowAnchor(row.id)}-time"`, "g")) || []).length).toBe(1);
      expect((html.match(new RegExp(`data-report-col="${row.id}"`, "g")) || []).length).toBe(1);
      expect((html.match(new RegExp(`data-flow-anchor="${flowAnchor(row.id)}"`, "g")) || []).length).toBe(1);
    }
    expect((html.match(/data-compare-row=/g) || []).length).toBe(rows.length);
    expect(html).toContain("Build · previous");
    expect(html).toContain('fill-opacity="0.35"');
    expect(html).toContain("prev n = 1");
    expect(html).toContain("<th>Prev Queueing</th>");
  });

  test("Where the time went exposes one table and keeps the empty state without axes", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = timeByColumnHTML(input);
    expect((html.match(/<details class="chart-table-details"><summary>View as table<\/summary>/g) || []).length).toBe(1);
    expect(html).toContain("<caption>Where the time went</caption>");
    expect(html).toContain("<th>Column</th>");
    const empty = cycleInputs({ columns: raw.columns, cards: [] }, current, before);
    const emptyHtml = timeByColumnHTML(empty);
    expect(emptyHtml).not.toContain("<svg");
    expect(emptyHtml).not.toContain("NaN");
    expect(emptyHtml).not.toContain("undefined");
    expect(emptyHtml).not.toContain("null");
    expect(emptyHtml).toContain("no closed cards");
    expect(emptyHtml).toContain("<td>—</td>");
    expect((emptyHtml.match(/class="chart-title"/g) || []).length).toBe(1);
    const noColumns = timeByColumnHTML(cycleInputs({ columns: [], cards: [] }, current));
    expect(noColumns).not.toContain("<svg");
    expect(noColumns).toContain("no closed cards");
    expect(noColumns).not.toContain("<details");
  });

  test("cycle-time section puts percentiles beside scatter and where-time-went below", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    const html = cycleSectionHTML(input, { clock: "lead" });
    expect(html).toContain('<div class="report-section-label-row"><span class="report-section-label">Cycle time</span>');
    expect(html).not.toContain("report-section-head");
    expect(html).not.toContain("report-section-title");
    expect(html).not.toContain("report-section-meta");
    const top = html.indexOf('class="report-grid-2 report-cycle-top"');
    const percentiles = html.indexOf('data-chart="cycle-percentiles"');
    const scatter = html.indexOf('data-chart="cycle-scatter"');
    const columns = html.indexOf('data-chart="cycle-columns"');
    expect(top).toBeGreaterThan(-1);
    expect(percentiles).toBeGreaterThan(top);
    expect(scatter).toBeGreaterThan(percentiles);
    expect(columns).toBeGreaterThan(scatter);
    const beforeColumns = html.slice(0, columns);
    expect(beforeColumns).toContain("data-chart=\"cycle-percentiles\"");
    expect(beforeColumns).toContain("data-chart=\"cycle-scatter\"");
    expect((html.match(/class="report-section-label"/g) || []).length).toBe(1);
  });

  test("cycle-time bars and scatter fit 480, 960 and 1280 without clipped labels", () => {
    const { raw, before, range: current } = reportFixture();
    const input = cycleInputs(raw, current, before);
    for (const width of [480, 960, 1280]) {
      const widths: any = { "cycle-scatter": width, "cycle-columns": width };
      const bars = timeByColumnHTML(input, widths);
      expect(bars).toContain('data-chart-measure="cycle-columns"');
      expect((bars.match(new RegExp(`viewBox="0 0 ${width} `, "g")) || []).length).toBe(1);
      for (const match of bars.matchAll(/<text class="chart-label chart-direct-label" x="([^"]+)"[^>]*>([^<]+)<\/text>/g)) {
        const centre = Number(match[1]);
        const half = labelWidth(match[2]) / 2;
        expect(centre - half).toBeGreaterThanOrEqual(0);
        expect(centre + half).toBeLessThanOrEqual(width);
      }
      const scatter = cycleScatterHTML(input, "lead", widths);
      expect(scatter).toContain('data-chart-measure="cycle-scatter"');
      expect(scatter).toContain(`viewBox="0 0 ${width} 210"`);
      expect(scatter).toContain(`width="${width}"`);
      const section = cycleSectionHTML(input, { clock: "lead", widths });
      expect(section).toContain(`viewBox="0 0 ${width} `);
    }
    const direct = timeByColumnHTML(input, 480);
    expect(direct).toContain('viewBox="0 0 480 ');
    expect(direct).not.toContain('viewBox="0 0 600 ');
    expect(timeByColumnHTML(input, { cycleColumns: 960 })).toContain('viewBox="0 0 960 ');
    expect(timeByColumnHTML(input, { "cycle-columns": 1280 })).toContain('viewBox="0 0 1280 ');
    expect(timeByColumnHTML(input, { width: 800 })).toContain('viewBox="0 0 800 ');
    expect(timeByColumnHTML(input, { widths: { "cycle-columns": 720 } })).toContain('viewBox="0 0 720 ');
    expect(timeByColumnHTML(input, { clock: "lead" })).toContain('viewBox="0 0 600 ');
    expect(cycleScatterHTML(input, 480)).toContain('viewBox="0 0 480 210"');
    expect(cycleScatterHTML(input, { clock: "lead", width: 960 })).toContain('viewBox="0 0 960 210"');
    expect(cycleScatterHTML(input, { clock: "lead", widths: { cycleScatter: 1280 } })).toContain('viewBox="0 0 1280 210"');
    expect(cycleScatterHTML(input, { clock: "lead", widths: { width: 800 } })).toContain('viewBox="0 0 800 210"');
    expect(cycleScatterHTML(input, "lead", { "cycle-scatter": 480 })).toContain('viewBox="0 0 480 210"');
    expect(cycleScatterHTML(input, "lead", { cycleScatter: 960 })).toContain('viewBox="0 0 960 210"');
    expect(cycleScatterHTML(input, "lead", { width: 1280 })).toContain('viewBox="0 0 1280 210"');
    expect(cycleSectionHTML(input, { clock: "lead" }, { "cycle-scatter": 480 })).toContain('viewBox="0 0 480 210"');
    expect(cycleSectionHTML(input, { clock: "lead", width: 960 })).toContain('viewBox="0 0 960 210"');
  });

  test("scatter table formats cross-year dates, cards without titles and range fallbacks", () => {
    const close = Date.UTC(2028, 0, 1, 12);
    const start = Date.UTC(2027, 11, 30);
    const report = {
      columns: ["build", "release"],
      cards: [
        {
          id: "cross",
          events: [
            trans(start, "draft", "ready", "build", "ready"),
            trans(close, "build", "doing", "closed", ""),
          ],
        },
      ],
    };
    const input = cycleInputs(report, { from: "2027-12-30", to: "2028-01-02" });
    const html = cycleScatterHTML(input, "lead");
    expect(html).toContain("cross");
    expect(html).toContain(formatDate(Date.UTC(2028, 0, 1), { year: true }));
    expect(html).toContain("var(--muted)");

    const synthetic = { ...input, range: { from: Date.UTC(2027, 11, 30), to: Date.UTC(2028, 0, 2) } };
    const fallback = cycleScatterHTML(synthetic, "lead");
    expect(fallback).toContain("cross");
    expect(fallback).not.toContain("NaN");
  });
});
