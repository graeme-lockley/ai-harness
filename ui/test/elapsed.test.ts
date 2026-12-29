import { describe, expect, test } from "bun:test";
import { elapsedText, formatElapsed, runElapsedText, runTitle, timedRun } from "../src/elapsed";

const ID = "9b41c6e2-336a-4f5a-911d-4df84063e656";
const run = (over: Record<string, unknown> = {}) => ({
  id: "run00000",
  started_at: "2026-12-21T19:47:46Z",
  ended_at: "",
  column: "build",
  step: "action",
  model: "pi/claude-sonnet",
  ...over,
});

describe("timedRun", () => {
  test("timedRun picks the in-flight run and nothing else", () => {
    expect(timedRun(null)).toBeNull();
    expect(timedRun({})).toBeNull();
    expect(timedRun({ last_run: null })).toBeNull();

    const finished = run({ ended_at: "2026-12-21T19:59:50Z" });
    expect(timedRun({ last_run: finished })).toBeNull();

    const live = run();
    expect(timedRun({ last_run: live })).toBe(live);
  });
});

describe("formatElapsed", () => {
  test("formatElapsed reads as Ns, Mm SSs and Hh MMm", () => {
    expect(formatElapsed(0)).toBe("0s");
    expect(formatElapsed(-5)).toBe("0s");
    expect(formatElapsed(9_000)).toBe("9s");
    expect(formatElapsed(59_999)).toBe("59s");
    expect(formatElapsed(724_000)).toBe("12m 04s");
    expect(formatElapsed(3_599_999)).toBe("59m 59s");
    expect(formatElapsed(11_220_000)).toBe("3h 07m");
  });
});

describe("elapsedText", () => {
  test("elapsedText is null without a parseable start", () => {
    const now = Date.now();
    expect(elapsedText(null, now)).toBeNull();
    expect(elapsedText(run({ started_at: "" }), now)).toBeNull();
    expect(elapsedText(run({ started_at: "not a date" }), now)).toBeNull();
    expect(elapsedText(run({ started_at: "2026-12-21T19:47:46Z" }), Date.parse("2026-12-21T19:59:50Z"))).toBe("12m 04s");
  });
});

describe("runElapsedText", () => {
  test("runElapsedText renders live open runs, static ended runs and null for invalid or missing timestamps", () => {
    const now = Date.parse("2026-12-21T19:59:50Z");
    expect(runElapsedText(null, now)).toBeNull();
    expect(runElapsedText({}, now)).toBeNull();
    expect(runElapsedText(run({ started_at: "" }), now)).toBeNull();
    expect(runElapsedText(run({ started_at: "not a date" }), now)).toBeNull();
    expect(runElapsedText(run(), now)).toBe("12m 04s");
    expect(runElapsedText(run({ ended_at: "2026-12-21T19:49:00Z" }), now)).toBe("1m 14s");
    expect(runElapsedText(run({ ended_at: "not a date" }), now)).toBeNull();
    expect(runElapsedText(run({ ended_at: "2026-12-21T19:00:00Z" }), now)).toBe("0s");
    expect(runElapsedText({ started_at: "2026-12-21T19:47:46Z" }, now)).toBe("12m 04s");
  });
});

describe("runTitle", () => {
  test("runTitle names the column, step and model", () => {
    expect(runTitle(ID, run())).toBe(`${ID} · build / action · pi/claude-sonnet`);
    expect(runTitle(ID, run({ model: "" }))).toBe(`${ID} · build / action`);
    expect(runTitle(ID, run({ column: "", step: "", model: "" }))).toBe(ID);
    expect(runTitle(ID, null)).toBe("9b41c6e2");
  });
});
