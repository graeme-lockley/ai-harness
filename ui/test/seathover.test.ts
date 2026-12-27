import { describe, expect, test } from "bun:test";
import {
  cardProgressHTML,
  cardStep,
  columnStages,
  hoverRange,
  seatDetailHTML,
  selectCardHistory,
} from "../src/seathover";

const ID = "96c312dc-b86a-4440-892b-188d5b5019fe";
const CREATED = "2026-01-01T00:00:00Z";
const NOW = Date.parse("2026-01-01T00:10:00Z");

const baseCard = (overrides: Record<string, unknown> = {}) => ({
  id: ID,
  title: "Hover detail card",
  created_at: CREATED,
  project: { name: "acme/tools" },
  board: "build",
  position: { column: "build", sub_column: "doing" },
  running: "action",
  awaiting: "",
  last_run: { started_at: "2026-01-01T00:09:00Z", ended_at: "" },
  ...overrides,
});

const history = (events: unknown[], opening = "plan", extra: Record<string, unknown> = {}) => ({
  cards: [{ id: ID, opening_column: opening, events, ...extra }],
});

const at = (seconds: number) => `2026-01-01T00:0${seconds}:00Z`;

describe("hoverRange", () => {
  test("hoverRange returns created_at to now and rejects unparseable or future creation times", () => {
    expect(hoverRange({ created_at: CREATED }, NOW)).toEqual({
      from: "2026-01-01T00:00:00.000Z",
      to: "2026-01-01T00:10:00.000Z",
    });
    expect(hoverRange({}, NOW)).toBeNull();
    expect(hoverRange({ created_at: "not-a-date" }, NOW)).toBeNull();
    expect(hoverRange({ created_at: CREATED }, Date.parse(CREATED))).toBeNull();
    expect(hoverRange({ created_at: "2026-01-02T00:00:00Z" }, NOW)).toBeNull();
    expect(hoverRange(null, NOW)).toBeNull();
  });
});

describe("selectCardHistory", () => {
  test("selects only the hovered card from a report payload and ignores other cards", () => {
    const wanted = { id: ID, opening_column: "plan" };
    const payload = { cards: [null, { id: "other", opening_column: "build" }, wanted], columns: [] };
    expect(selectCardHistory(payload, ID)).toBe(wanted);
    expect(selectCardHistory(payload, "missing")).toBeNull();
    expect(selectCardHistory(payload, "")).toBeNull();
    expect(selectCardHistory(null, ID)).toBeNull();
    expect(selectCardHistory({ cards: {} }, ID)).toBeNull();
  });
});

describe("columnStages", () => {
  test("builds ordered stages with durations and marks final stage live", () => {
    const stages = columnStages(
      baseCard(),
      history([
        { kind: "transition", at: at(1), to: "build", sub_column: "doing" },
        { kind: "transition", at: at(2), to: "review", sub_column: "waiting" },
        { kind: "transition", at: at(3), to: "build", sub_column: "doing" },
      ]),
      NOW,
    );
    expect(stages.complete).toBe(true);
    expect(Object.keys(stages)).not.toContain("complete");
    expect(stages).toEqual([
      {
        column: "plan",
        sub_column: null,
        started_at: CREATED,
        ended_at: at(1),
        duration: "1m 00s",
        live: false,
        rework: false,
      },
      {
        column: "build",
        sub_column: "doing",
        started_at: at(1),
        ended_at: at(2),
        duration: "1m 00s",
        live: false,
        rework: false,
      },
      {
        column: "review",
        sub_column: "waiting",
        started_at: at(2),
        ended_at: at(3),
        duration: "1m 00s",
        live: false,
        rework: false,
      },
      {
        column: "build",
        sub_column: "doing",
        started_at: at(3),
        ended_at: null,
        duration: "7m 00s",
        live: true,
        rework: false,
      },
    ]);
  });

  test("keeps repeated column visits after rework as separate ordered stages", () => {
    const stages = columnStages(
      baseCard({ position: { column: "review", sub_column: "waiting" } }),
      history(
        [
          { kind: "transition", at: at(1), to: "review", sub_column: "waiting" },
          { kind: "rework", at: at(2), to: "build", sub_column: "doing" },
          { kind: "transition", at: at(3), to: "review", sub_column: "waiting" },
        ],
        "build",
      ),
      NOW,
    );
    expect(stages.map((s) => [s.column, s.rework, s.live])).toEqual([
      ["build", false, false],
      ["review", false, false],
      ["build", true, false],
      ["review", false, true],
    ]);
    expect(stages.map((s) => s.duration)).toEqual(["1m 00s", "1m 00s", "1m 00s", "7m 00s"]);
  });

  test("updates the sub-column without splitting a stage when a transition stays in the same column", () => {
    const stages = columnStages(
      baseCard({ position: { column: "build", sub_column: "review" } }),
      history(
        [
          { kind: "transition", at: at(1), to: "build", sub_column: "doing" },
          { kind: "transition", at: at(2), to: "build", sub_column: "review" },
        ],
        "build",
      ),
      NOW,
    );
    expect(stages).toHaveLength(1);
    expect(stages[0]).toMatchObject({
      column: "build",
      sub_column: "review",
      started_at: CREATED,
      duration: "10m 00s",
      live: true,
    });
    const noEvents = columnStages(baseCard(), { cards: [{ id: ID, opening_column: "build" }] }, NOW);
    expect(noEvents).toHaveLength(1);
    expect(noEvents[0]).toMatchObject({ column: "build", duration: "10m 00s", live: true });
    expect(noEvents.complete).toBe(true);
  });

  test("coalesces a transition and rework event at the same timestamp into one rework stage", () => {
    const stages = columnStages(
      baseCard({ position: { column: "review", sub_column: "waiting" } }),
      history([
        { kind: "transition", at: at(1), to: "build", sub_column: "doing" },
        { kind: "rework", at: at(1), to: "build", sub_column: "doing" },
        { kind: "rework", at: at(2), to: "review", sub_column: "waiting" },
      ]),
      NOW,
    );
    expect(stages.map((s) => [s.column, s.rework, s.live])).toEqual([
      ["plan", false, false],
      ["build", true, false],
      ["review", true, true],
    ]);
    expect(stages[1].duration).toBe("1m 00s");
    expect(stages[2].duration).toBe("8m 00s");
  });

  test("tolerates malformed timestamps and missing destinations as a partial history", () => {
    const stages = columnStages(
      baseCard({ position: { column: "review", sub_column: "late" } }),
      history([
        null,
        { kind: "failed", at: at(1) },
        { kind: "transition", at: at(2), to: "review", sub_column: "late" },
        { kind: "transition", at: "not-a-date", to: "build" },
        { kind: "transition", at: at(1), to: "build", sub_column: "doing" },
        { kind: "transition", at: "2026-01-01T00:01:30Z" },
        { kind: "rework", at: "also-bad", to: "build" },
      ]),
      NOW,
    );
    expect(stages.complete).toBe(false);
    expect(stages.map((s) => s.column)).toEqual(["plan", "build", "review"]);
    expect(stages[1]).toMatchObject({ sub_column: "doing", duration: "1m 00s" });
    expect(stages[2]).toMatchObject({ sub_column: "late", duration: "8m 00s", live: true });

    const badCreated = columnStages(
      baseCard({ created_at: "invalid" }),
      { cards: [{ id: ID, opening_column: "build", events: [] }] },
      NOW,
    );
    expect(badCreated.complete).toBe(false);
    expect(badCreated[0]).toMatchObject({ column: "build", started_at: null, duration: "—" });
  });

  test("falls back to the current column with an unknown start when history is unavailable", () => {
    const fallback = columnStages(baseCard(), null, NOW);
    expect(fallback.complete).toBe(false);
    expect(fallback).toEqual([
      {
        column: "build",
        sub_column: "doing",
        started_at: null,
        ended_at: null,
        duration: "—",
        live: true,
        rework: false,
      },
    ]);
    const unusable = columnStages(
      baseCard({ position: { column: "build", sub_column: "doing" } }),
      { cards: [{ id: ID, opening_column: "" }] },
      NOW,
    );
    expect(unusable.complete).toBe(false);
    expect(unusable[0].duration).toBe("—");
    const noPosition = columnStages({ id: ID }, null, NOW);
    expect(noPosition[0]).toMatchObject({ column: "—", sub_column: null, live: true });
  });

  test("appends the card's current position as a live stage when report history lags behind", () => {
    const stages = columnStages(
      baseCard({ position: { column: "build" } }),
      history([], "plan"),
      NOW,
    );
    expect(stages.complete).toBe(false);
    expect(stages).toEqual([
      {
        column: "plan",
        sub_column: null,
        started_at: CREATED,
        ended_at: "2026-01-01T00:10:00.000Z",
        duration: "10m 00s",
        live: false,
        rework: false,
      },
      {
        column: "build",
        sub_column: null,
        started_at: null,
        ended_at: null,
        duration: "—",
        live: true,
        rework: false,
      },
    ]);
  });
});

describe("cardStep", () => {
  test("cardStep shows the running step, then awaiting step, else a dash", () => {
    expect(cardStep({ running: "build", awaiting: "release" })).toBe("build");
    expect(cardStep({ running: "", awaiting: "human" })).toBe("awaiting human");
    expect(cardStep({ running: "", awaiting: "" })).toBe("—");
    expect(cardStep(null)).toBe("—");
  });
});

describe("seatDetailHTML", () => {
  const seat = {
    i: 0,
    cardId: ID,
    piStatus: "running",
    title: "Index title",
    column: "build",
    sub_column: "doing",
    elapsed: "2m 00s",
  };

  test("renders loading and unavailable states without an empty popover", () => {
    const loading = seatDetailHTML({ slot: 0, seat, card: null, report: null, now: NOW, status: "loading" });
    expect(loading).toContain("Index title");
    expect(loading).toContain(ID.slice(0, 8));
    expect(loading).toContain("Loading card details…");
    expect(loading).not.toContain("seat-detail-meta");

    const error = seatDetailHTML({ slot: 0, seat, card: null, report: null, now: NOW, status: "error" });
    expect(error).toContain("Index title");
    expect(error).toContain("2m 00s");
    expect(error).toContain("Details unavailable");

    const quiet = seatDetailHTML({
      slot: 0,
      seat: { ...seat, piStatus: "", elapsed: "2m 00s" },
      card: baseCard({
        project: undefined,
        board: "",
        position: undefined,
        running: "",
        awaiting: "",
        last_run: { started_at: "2026-01-01T00:08:00Z", ended_at: "2026-01-01T00:09:00Z" },
      }),
      report: null,
      now: NOW,
      status: "ready",
    });
    expect(quiet).toContain("— / —");
    expect(quiet).toContain(`<span class="seat-detail-position">—</span>`);
    expect(quiet).toContain(`<span class="seat-detail-value seat-detail-elapsed">—</span>`);
    expect(quiet).toContain("History unavailable or incomplete.");
  });

  test("renders the current card identity, position, pi status, step, run elapsed and stages", () => {
    const ready = seatDetailHTML({
      slot: 0,
      seat,
      card: baseCard(),
      report: history([{ kind: "transition", at: at(4), to: "build", sub_column: "doing" }]),
      now: NOW,
      status: "ready",
    });
    expect(ready).toContain(`<span class="seat-detail-title">Hover detail card</span>`);
    expect(ready).toContain("acme/tools / build");
    expect(ready).toContain(`<span class="seat-detail-position">build / doing</span>`);
    expect(ready).toContain("running");
    expect(ready).toContain("action");
    expect(ready).toContain(`<span class="seat-detail-value seat-detail-elapsed">1m 00s</span>`);
    expect(ready).toContain("4m 00s");
    expect(ready).toContain("6m 00s");
    expect(ready).not.toContain("seat-detail-note");
  });

  test("renders only the selected card and never other card titles or board history", () => {
    const html = seatDetailHTML({
      slot: 0,
      seat,
      card: baseCard(),
      report: {
        columns: ["build", "closed"],
        markers: [{ title: "Other card title", column: "closed" }],
        cards: [
          { id: ID, opening_column: "build", events: [] },
          {
            id: "other-card-id",
            opening_column: "closed",
            events: [{ kind: "transition", at: at(2), to: "closed" }],
            title: "Other card title",
          },
        ],
      },
      now: NOW,
      status: "ready",
    });
    expect(html).toContain("Hover detail card");
    expect(html).toContain("build");
    expect(html).not.toContain("Other card title");
    expect(html).not.toContain("other-card-id");
    expect(html).not.toContain("closed");
  });

  test("seatDetailHTML shows rework and live stage markers", () => {
    const html = seatDetailHTML({
      slot: 0,
      seat,
      card: baseCard({ position: { column: "review", sub_column: "waiting" } }),
      report: history([
        { kind: "transition", at: at(1), to: "build", sub_column: "doing" },
        { kind: "rework", at: at(2), to: "review", sub_column: "waiting" },
      ]),
      now: NOW,
      status: "ready",
    });
    expect(html).toContain(`<li class="seat-detail-stage live rework">`);
    expect(html).toContain(`<span class="seat-detail-live">live</span>`);
    expect(html).toContain(`<span class="seat-detail-rework">rework</span>`);
    expect(html).toContain(`<span class="seat-detail-stage-col">build / doing</span>`);
    expect(html).toContain(`<span class="seat-detail-stage-col">review / waiting</span>`);
    expect(html.match(/seat-detail-live/g)).toHaveLength(1);
    expect(html.match(/seat-detail-rework/g)).toHaveLength(1);
  });

  test("escapes card titles, project names and stage columns in the detail markup", () => {
    const html = seatDetailHTML({
      slot: 0,
      seat: { ...seat, piStatus: "<img src=x>" },
      card: baseCard({
        title: `<script>alert(1)</script>`,
        project: { name: `<b>project</b>` },
        board: `<i>board</i>`,
        position: { column: `<u>build</u>`, sub_column: `<em>doing</em>` },
        running: `<strong>run</strong>`,
      }),
      report: history([], `<svg>plan</svg>`),
      now: NOW,
      status: "ready",
    });
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<img");
    expect(html).not.toContain("<b>");
    expect(html).not.toContain("<i>board");
    expect(html).not.toContain("<u>");
    expect(html).not.toContain("<svg");
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).toContain("&lt;b&gt;project&lt;/b&gt;");
    expect(html).toContain("&lt;svg&gt;plan&lt;/svg&gt;");
  });

  test("seatDetailHTML never prints a UUID", () => {
    const html = seatDetailHTML({
      slot: 0,
      seat,
      card: baseCard(),
      report: null,
      now: NOW,
      status: "ready",
    });
    expect(html).not.toContain(ID);
    expect(html).toContain(ID.slice(0, 8));
    const empty = seatDetailHTML({ slot: 0 });
    expect(empty).toContain(`<span class="seat-detail-title">slot 0</span>`);
    expect(empty).toContain(`<span class="seat-detail-id"></span>`);
    expect(seatDetailHTML()).toContain("seat-detail-head");
  });
});

describe("cardProgressHTML", () => {
  test("cardProgressHTML keeps repeated column visits and omits the seat Pi stat", () => {
    const ready = cardProgressHTML({
      card: baseCard({ position: { column: "review", sub_column: "waiting" } }),
      report: history(
        [
          { kind: "transition", at: at(1), to: "review", sub_column: "waiting" },
          { kind: "rework", at: at(2), to: "build", sub_column: "doing" },
          { kind: "transition", at: at(3), to: "review", sub_column: "waiting" },
        ],
        "build",
      ),
      now: NOW,
      status: "ready",
    });
    expect(ready).toContain(`<div class="card-progress-body">`);
    expect(ready).toContain(`<span class="seat-detail-stage-col">review / waiting</span>`);
    expect(ready.match(/seat-detail-stage-col/g)).toHaveLength(4);
    expect(ready).toContain(`<span class="seat-detail-rework">rework</span>`);
    expect(ready).toContain(`<span class="seat-detail-live">live</span>`);
    expect(ready).not.toContain(">Pi<");
    expect(ready).toContain(">Step<");
    expect(ready).toContain(">Run<");
    expect(ready).toContain("build / doing");
  });

  test("cardProgressHTML renders loading, unavailable and ready states for a card", () => {
    const loading = cardProgressHTML({ card: baseCard(), status: "loading" });
    expect(loading).toContain("Hover detail card");
    expect(loading).toContain("Loading card progress…");
    expect(loading).not.toContain("seat-detail-meta");

    const error = cardProgressHTML({ card: baseCard(), now: NOW, status: "error" });
    expect(error).toContain("Hover detail card");
    expect(error).toContain("1m 00s");
    expect(error).toContain("Details unavailable");

    const ready = cardProgressHTML({
      card: baseCard({ running: "", awaiting: "human" }),
      report: null,
      now: NOW,
      status: "ready",
    });
    expect(ready).toContain("awaiting human");
    expect(ready).toContain("History unavailable or incomplete.");
    expect(ready).toContain("acme/tools / build");

    const empty = cardProgressHTML();
    expect(empty).toContain(`<span class="seat-detail-title">Card progress</span>`);
    expect(empty).toContain(`<span class="seat-detail-id"></span>`);
    expect(empty).toContain(`<span class="seat-detail-position">—</span>`);
  });

  test("cardProgressHTML escapes card fields and never prints a UUID", () => {
    const html = cardProgressHTML({
      card: baseCard({
        title: `<script>alert(1)</script>`,
        project: { name: `<b>project</b>` },
        board: `<i>board</i>`,
        position: { column: `<u>build</u>`, sub_column: `<em>doing</em>` },
        running: `<strong>run</strong>`,
      }),
      report: history([], `<svg>plan</svg>`),
      now: NOW,
      status: "ready",
    });
    expect(html).not.toContain("<script");
    expect(html).not.toContain("<b>");
    expect(html).not.toContain("<i>board");
    expect(html).not.toContain("<u>");
    expect(html).not.toContain("<strong>");
    expect(html).not.toContain("<svg");
    expect(html).not.toContain(ID);
    expect(html).toContain(ID.slice(0, 8));
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).toContain("&lt;b&gt;project&lt;/b&gt;");
    expect(html).toContain("&lt;svg&gt;plan&lt;/svg&gt;");
  });
});
