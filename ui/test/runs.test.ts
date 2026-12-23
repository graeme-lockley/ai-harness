import { describe, expect, test } from "bun:test";
import {
  formatStamp,
  pickRun,
  runHeaderHTML,
  runLabel,
  runMark,
  runPickerHTML,
  runState,
} from "../src/runs";

const run = (over: Record<string, unknown> = {}) => ({
  id: "run-1",
  column: "build",
  step: "action",
  kind: "action",
  attempt: 2,
  started_at: "2026-12-21T19:47:46Z",
  ended_at: "",
  outcome: "",
  exit_code: null,
  model: "pi/claude-sonnet",
  has_log: true,
  ...over,
});

describe("runState", () => {
  test("maps in-flight, ok, stuck, interrupted and unknown runs", () => {
    expect(runState(run())).toBe("live");
    expect(runState(run({ ended_at: undefined }))).toBe("live");
    expect(runState(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "ok" }))).toBe("ok");
    expect(runState(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "stuck" }))).toBe("bad");
    expect(runState(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "interrupted" }))).toBe("bad");
    expect(runState(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "unavailable" }))).toBe("unavailable");
    expect(runState(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "" }))).toBe("");
    expect(runState(null)).toBe("");
    expect(runState(undefined)).toBe("");
  });
});

describe("runMark", () => {
  test("emits the live, ok and bad marks with lucide icons and labels", () => {
    const live = runMark(run());
    expect(live).toContain(`class="run-state live"`);
    expect(live).toContain("lucide-circle-dot");
    expect(live).toContain(`title="in flight" aria-label="in flight"`);

    const ok = runMark(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "ok" }));
    expect(ok).toContain(`class="run-state ok"`);
    expect(ok).toContain("lucide-check");
    expect(ok).toContain(`title="ok" aria-label="ok"`);

    const stuck = runMark(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "stuck" }));
    expect(stuck).toContain(`class="run-state bad"`);
    expect(stuck).toContain("lucide-x");
    expect(stuck).toContain(`title="stuck" aria-label="stuck"`);

    const unavailable = runMark(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "unavailable" }));
    expect(unavailable).toContain(`class="run-state unavailable"`);
    expect(unavailable).toContain("lucide-unplug");
    expect(unavailable).toContain(`title="unavailable" aria-label="unavailable"`);
  });

  test("returns nothing for an ended run with no known outcome or a missing run", () => {
    expect(runMark(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "" }))).toBe("");
    expect(runMark(null)).toBe("");
  });
});

describe("runLabel", () => {
  test("joins column, step and attempt and adds kind only when it differs from step", () => {
    expect(runLabel(run())).toBe("Build · Action · attempt 2");
    expect(runLabel(run({ step: "gofmt", kind: "gate", attempt: 1 }))).toBe("Build · Gofmt · Gate · attempt 1");
    expect(runLabel(run({ step: "publish", kind: "land", attempt: 1 }))).toBe("Build · Publish · Land · attempt 1");
  });

  test("escapes hostile values and never names the model", () => {
    const label = runLabel(run({ column: "<b>x</b>", step: 'a"b', model: "pi/secret" }));
    expect(label).not.toContain("<b>");
    expect(label).toContain("&lt;b&gt;x&lt;/b&gt;");
    expect(label).toContain("&quot;");
    expect(label).not.toContain("pi/secret");
  });
});

describe("runPickerHTML", () => {
  test("renders newest-first rows with the selection pressed and active", () => {
    const runs = [
      run({ id: "run-new" }),
      run({ id: "run-old", ended_at: "2026-12-21T19:59:50Z", outcome: "ok" }),
    ];
    const html = runPickerHTML(runs, "run-old");
    expect(html).toContain(`<button class="run" data-run="run-new" aria-pressed="false">`);
    expect(html).toContain(`<button class="run active" data-run="run-old" aria-pressed="true">`);
    expect(html.indexOf("run-new")).toBeLessThan(html.indexOf("run-old"));
    expect(html).toContain("Build · Action · attempt 2");
    expect(html).toContain("lucide-circle-dot");
    expect(html).toContain("lucide-check");
  });

  test("shows the documented empty state when the card has no runs", () => {
    expect(runPickerHTML([], null)).toBe(`<p class="empty">This card has not run yet.</p>`);
    expect(runPickerHTML(undefined, "x")).toBe(`<p class="empty">This card has not run yet.</p>`);
  });
});

describe("pickRun", () => {
  test("keeps the selection while it exists, then the live run, then the latest, then null", () => {
    const ended = run({ id: "ended", ended_at: "2026-12-21T19:59:50Z", outcome: "ok" });
    const live = run({ id: "live" });
    expect(pickRun([run({ id: "a" }), run({ id: "b" })], "b")).toBe("b");
    expect(pickRun([ended, live], "gone")).toBe("live");
    expect(pickRun([ended, run({ id: "older", ended_at: "2026-12-21T19:00:00Z", outcome: "stuck" })], null)).toBe("ended");
    expect(pickRun([], null)).toBeNull();
    expect(pickRun(undefined, "x")).toBeNull();
  });
});

describe("formatStamp", () => {
  test("prints local fields and empties on an invalid date", () => {
    expect(formatStamp(new Date(2026, 11, 21, 19, 47, 46))).toBe("2026-12-21 19:47:46");
    expect(formatStamp(new Date(2026, 0, 2, 3, 4, 5))).toBe("2026-01-02 03:04:05");
    expect(formatStamp(new Date("nope"))).toBe("");
    expect(formatStamp("2026-12-21T19:47:46Z" as unknown as Date)).toBe("");
    expect(formatStamp(undefined as unknown as Date)).toBe("");
  });
});

describe("runHeaderHTML", () => {
  const NOW = Date.parse("2026-12-21T19:59:50Z");

  test("is empty for a null run", () => {
    expect(runHeaderHTML(null, NOW)).toBe("");
    expect(runHeaderHTML(undefined, NOW)).toBe("");
  });

  test("pins the live branch with started stamp and a ticking elapsed span", () => {
    const html = runHeaderHTML(run(), NOW);
    expect(html).toContain(`<span class="step">Build · Action</span>`);
    expect(html).toContain(`<span class="model">pi/claude-sonnet</span>`);
    expect(html).toContain(`title="attempt 2">×2</span>`);
    expect(html).toContain(`started ${formatStamp(new Date(Date.parse("2026-12-21T19:47:46Z")))}`);
    expect(html).toContain(`<span class="elapsed" data-started-at="2026-12-21T19:47:46Z">12m 04s</span>`);
    expect(html).not.toContain("ended ");
  });

  test("omits model and attempt for a plain command run", () => {
    const html = runHeaderHTML(run({ model: "", attempt: 1, kind: "gate", step: "gofmt" }), NOW);
    expect(html).not.toContain(`class="model"`);
    expect(html).not.toContain("×");
    expect(html).toContain(`<span class="step">Build · Gofmt</span>`);
  });

  test("pins the ended branch with ended stamp, duration and the outcome mark", () => {
    const stuck = runHeaderHTML(
      run({ ended_at: "2026-12-21T19:59:50Z", outcome: "stuck", started_at: "2026-12-21T19:47:46Z" }),
      NOW,
    );
    expect(stuck).toContain(`ended ${formatStamp(new Date(Date.parse("2026-12-21T19:59:50Z")))} · took 12m 04s`);
    expect(stuck).toContain(`class="run-state bad"`);
    expect(stuck).toContain("lucide-x");
    expect(stuck).not.toContain(`class="elapsed"`);

    const ok = runHeaderHTML(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "ok" }), NOW);
    expect(ok).toContain(`class="run-state ok"`);
    expect(ok).toContain("lucide-check");

    const unavailable = runHeaderHTML(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "unavailable" }), NOW);
    expect(unavailable).toContain(`class="run-state unavailable"`);
    expect(unavailable).toContain("lucide-unplug");

    const bare = runHeaderHTML(run({ ended_at: "2026-12-21T19:59:50Z", outcome: "" }), NOW);
    expect(bare).toContain("ended ");
    expect(bare).not.toContain("run-state");
  });

  test("escapes hostile values in the header", () => {
    const html = runHeaderHTML(run({ column: "<i>x</i>", model: "<script>" }), NOW);
    expect(html).not.toContain("<i>x</i>");
    expect(html).toContain("&lt;i&gt;x&lt;/i&gt;");
    expect(html).not.toContain("<script>");
  });
});
