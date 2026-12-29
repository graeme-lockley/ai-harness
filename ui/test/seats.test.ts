import { describe, expect, test } from "bun:test";
import { cardIndex, mergeSeatIndex, poolStep, seatCardSummary, seatModel, seatTarget, truncate } from "../src/seats";

const ID = "386573dd-aaaa-bbbb-cccc-000000000001";
const OTHER = "11111111-aaaa-bbbb-cccc-000000000002";
const run = (over: Record<string, unknown> = {}) => ({
  id: "run00000",
  started_at: "2026-12-21T19:47:46Z",
  ended_at: "",
  column: "build",
  step: "action",
  model: "pi/claude-sonnet",
  ...over,
});
const ref = (id: string, title: string, over: Record<string, unknown> = {}) => ({ id, title, ...over });

describe("truncate", () => {
  test("truncate keeps short titles and ellipses long ones", () => {
    expect(truncate("Short title")).toBe("Short title");
    expect(truncate("")).toBe("");
    expect(truncate(undefined as unknown as string)).toBe("");
    const long = "A very long card title that will not fit on a seat";
    expect(truncate(long)).toBe(`${long.slice(0, 28)}…`);
    expect(truncate("abcdef", 3)).toBe("abc…");
    expect(truncate("abc", 3)).toBe("abc");
  });
});

describe("cardIndex", () => {
  test("cardIndex maps every card on the board, including draft, closed and stranded", () => {
    const board = {
      entry: "deps",
      columns: [
        {
          id: "deps",
          ready: [ref(ID, "Ready", { last_run: run() })],
          doing: [ref(OTHER, "Doing")],
          done: [ref("33333333-aaaa-bbbb-cccc-000000000003", "Done")],
          published: [ref("44444444-aaaa-bbbb-cccc-000000000004", "Published")],
        },
      ],
      draft: [ref("55555555-aaaa-bbbb-cccc-000000000005", "Draft")],
      closed: [ref("66666666-aaaa-bbbb-cccc-000000000006", "Closed")],
      stranded: [ref("77777777-aaaa-bbbb-cccc-000000000007", "Stranded")],
    };
    const index = cardIndex(board);
    expect(index.size).toBe(7);
    expect(index.get(ID)).toEqual({ title: "Ready", column: "deps", sub_column: "ready", last_run: run() });
    expect(index.get(OTHER)).toEqual({ title: "Doing", column: "deps", sub_column: "doing", last_run: null });
    expect(index.get("33333333-aaaa-bbbb-cccc-000000000003")?.sub_column).toBe("done");
    expect(index.get("44444444-aaaa-bbbb-cccc-000000000004")?.sub_column).toBe("published");
    expect(index.get("55555555-aaaa-bbbb-cccc-000000000005")).toEqual({ title: "Draft", column: "draft", sub_column: null, last_run: null });
    expect(index.get("66666666-aaaa-bbbb-cccc-000000000006")?.column).toBe("closed");
    expect(index.get("77777777-aaaa-bbbb-cccc-000000000007")?.column).toBe("stranded");
    expect(cardIndex({}).size).toBe(0);
  });
});

describe("seatModel", () => {
  test("seatModel marks the free slots and names the held ones from the board index", () => {
    const index = new Map([[ID, { title: "Make the web UI testable", column: "build", sub_column: "doing", last_run: run() }]]);
    const model = seatModel(
      { held: 1, slots: 2, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index, now: Date.parse("2026-12-21T19:59:50Z") },
    );
    expect(model.held).toBe(1);
    expect(model.slots).toBe(2);
    expect(model.seats).toEqual([
      { i: 0, cardId: ID, piStatus: "running", title: "Make the web UI testable", column: "build / doing", elapsed: "12m 04s", held: true },
      { i: 1, cardId: null, piStatus: null, title: "", column: "", elapsed: null, held: false },
    ]);
  });

  test("seatModel names a holding-column card by its column and counts held when absent", () => {
    const index = new Map([[ID, { title: "Draft card", column: "draft", sub_column: null, last_run: null }]]);
    const model = seatModel(
      { slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "idle" }] },
      { index, now: 0 },
    );
    expect(model.held).toBe(1);
    expect(model.seats[0].column).toBe("draft");
    expect(model.seats[0].elapsed).toBeNull();
  });

  test("seatModel falls back to the short id when the card is not on this board", () => {
    const model = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index: new Map(), now: 0 },
    );
    expect(model.seats[0].title).toBe("386573dd");
    expect(model.seats[0].column).toBe("");
    expect(model.seats[0].elapsed).toBeNull();
  });

  test("seatModel shows a live elapsed for an open run and a static duration for an ended run", () => {
    const open = new Map([[ID, { title: "Open", column: "build", sub_column: "ready", last_run: run() }]]);
    const openModel = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index: open, now: Date.parse("2026-12-21T19:59:50Z") },
    );
    expect(openModel.seats[0].elapsed).toBe("12m 04s");
    const ended = new Map([[ID, { title: "Ended", column: "build", sub_column: "ready", last_run: run({ ended_at: "2026-12-21T19:49:00Z" }) }]]);
    const endedModel = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "idle" }] },
      { index: ended, now: Date.parse("2026-12-21T19:59:50Z") },
    );
    expect(endedModel.seats[0].elapsed).toBe("1m 14s");
  });

  test("seatModel merges off-board card summaries and keeps the short-id fallback", () => {
    const base = new Map([[ID, { title: "On board", column: "build", sub_column: "ready", last_run: null }]]);
    const summaries = new Map([
      [ID, { title: "Ignored off-board", column: "other", sub_column: null, last_run: run() }],
      [OTHER, { title: "Off-board card", column: "review", sub_column: "doing", last_run: run({ ended_at: "2026-12-21T19:49:00Z" }) }],
    ]);
    const index = mergeSeatIndex(base, summaries);
    const model = seatModel(
      {
        held: 2,
        slots: 2,
        running: [
          { slot: 0, cardId: ID, piStatus: "running" },
          { slot: 1, cardId: OTHER, piStatus: "idle" },
        ],
      },
      { index, now: Date.parse("2026-12-21T19:59:50Z") },
    );
    expect(model.seats[0].title).toBe("On board");
    expect(model.seats[0].elapsed).toBeNull();
    expect(model.seats[1].title).toBe("Off-board card");
    expect(model.seats[1].column).toBe("review / doing");
    expect(model.seats[1].elapsed).toBe("1m 14s");
    const missing = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: "99999999-aaaa-bbbb-cccc-000000000009", piStatus: "running" }] },
      { index: new Map(), now: 0 },
    );
    expect(missing.seats[0].title).toBe("99999999");
    expect(missing.seats[0].elapsed).toBeNull();
  });

  test("seatModel leaves elapsed null when started_at is unparseable", () => {
    const bad = new Map([[ID, { title: "Bad", column: "build", sub_column: "ready", last_run: run({ started_at: "not a date" }) }]]);
    const model = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: OTHER, piStatus: "running" }] },
      { index: bad, now: 0 },
    );
    expect(model.seats[0].elapsed).toBeNull();
    // the bad run belongs to ID, not OTHER; exercise the matching card too
    const matching = seatModel(
      { held: 1, slots: 1, running: [{ slot: 0, cardId: ID, piStatus: "running" }] },
      { index: bad, now: 0 },
    );
    expect(matching.seats[0].elapsed).toBeNull();
  });

  test("seatModel defaults to an empty index and clock", () => {
    const model = seatModel({ held: 0, slots: 1 });
    expect(model.seats).toEqual([{ i: 0, cardId: null, piStatus: null, title: "", column: "", elapsed: null, held: false }]);
  });
});

describe("seatCardSummary", () => {
  test("seatCardSummary maps a full card and tolerates partial cards", () => {
    expect(
      seatCardSummary({
        title: "Card",
        position: { column: "build", sub_column: "doing" },
        last_run: run(),
      }),
    ).toEqual({ title: "Card", column: "build", sub_column: "doing", last_run: run() });
    expect(seatCardSummary({ title: "Partial" })).toEqual({ title: "Partial", column: "", sub_column: null, last_run: null });
    expect(seatCardSummary({})).toEqual({ title: "", column: "", sub_column: null, last_run: null });
    expect(seatCardSummary(null)).toEqual({ title: "", column: "", sub_column: null, last_run: null });
  });
});

describe("mergeSeatIndex", () => {
  test("mergeSeatIndex lets the selected board win and adds off-board summaries", () => {
    const base = new Map([[ID, { title: "Base", column: "build", sub_column: "ready", last_run: null }]]);
    const summaries = new Map([
      [ID, { title: "Off-board", column: "other", sub_column: null, last_run: run() }],
      [OTHER, { title: "Fetched", column: "review", sub_column: null, last_run: null }],
    ]);
    const merged = mergeSeatIndex(base, summaries);
    expect(merged.get(ID)?.title).toBe("Base");
    expect(merged.get(OTHER)?.title).toBe("Fetched");
    expect(base.has(OTHER)).toBe(false);
    expect(mergeSeatIndex().size).toBe(0);
    expect(mergeSeatIndex(undefined, summaries).get(OTHER)?.title).toBe("Fetched");
  });
});

describe("poolStep", () => {
  test("poolStep clamps at zero and at the maximum and returns null for a no-op step", () => {
    expect(poolStep(3, 1)).toBe(4);
    expect(poolStep(3, -1)).toBe(2);
    expect(poolStep(0, -1)).toBeNull();
    expect(poolStep(64, 1)).toBeNull();
    expect(poolStep(63, 1)).toBe(64);
    expect(poolStep(1, -1)).toBe(0);
    expect(poolStep(5, 1, { max: 5 })).toBeNull();
    expect(poolStep(4, 1, { max: 5 })).toBe(5);
  });
});

describe("seatTarget", () => {
  test("seatTarget keeps same-board cards direct and targets another project or board", () => {
    const current = { project: "acme/tools", board: "build" };
    const card = { project: { name: "acme/tools" }, board: "build" };
    expect(seatTarget(current, card)).toEqual({
      switch: false,
      target: { project: "acme/tools", board: "build" },
    });
    expect(seatTarget(current, { project: { name: "acme/tools" }, board: "review" })).toEqual({
      switch: true,
      target: { project: "acme/tools", board: "review" },
    });
    expect(seatTarget(current, { project: { name: "other/project" }, board: "build" })).toEqual({
      switch: true,
      target: { project: "other/project", board: "build" },
    });
  });

  test("seatTarget returns null when the card has no owning project or board", () => {
    const current = { project: "acme/tools", board: "build" };
    expect(seatTarget(current, {})).toBeNull();
    expect(seatTarget(current, { project: {}, board: "build" })).toBeNull();
    expect(seatTarget(current, { project: { name: "" }, board: "build" })).toBeNull();
    expect(seatTarget(current, { project: { name: "acme/tools" }, board: "" })).toBeNull();
    expect(seatTarget(current, { project: { name: "acme/tools" } })).toBeNull();
    expect(seatTarget(current, null)).toBeNull();
  });
});
