import { describe, expect, test } from "bun:test";
import {
  answerActionsHTML,
  answerCardId,
  answerText,
  clockTime,
  groupHTML,
  groupLabel,
  liveActivity,
  liveElapsed,
  liveTurnHTML,
  stepsOf,
  summaryText,
  turnDuration,
  turnHTML,
  turnsOf,
} from "../src/turns";
import { replayMarker } from "../src/transcript";

const at = (minute: number) => `2026-12-24T04:${String(minute).padStart(2, "0")}:00Z`;

describe("stepsOf", () => {
  test("groups thoughts, consecutive same-verb tools and individual system rows", () => {
    const entries = [
      { kind: "thinking", text: "plan" },
      { kind: "tool", name: "read", args: { path: "a.ts" }, at: at(1) },
      { kind: "tool", name: "read_file", args: { path: "b.ts" }, at: at(2) },
      { kind: "tool", name: "bash", args: { command: "ls" }, at: at(3) },
      { kind: "thinking", text: "again" },
      { kind: "tool", name: "grep", args: { pattern: "x" }, at: at(4) },
      { kind: "note", text: "note" },
      { kind: "tool", name: "grep", args: { pattern: "y" }, at: at(5) },
      { kind: "error", message: "boom" },
      { kind: "retry", attempt: 1, max_attempts: 2, message: "retry" },
      { kind: "stderr", text: "warn" },
      { kind: "text", text: "answer" },
      { kind: "mystery" },
      { kind: "user", text: "user" },
      { kind: "settled" },
      replayMarker(),
      null,
    ];
    const groups = stepsOf(entries);
    expect(groups.map((g) => `${g.kind}:${g.verb}:${g.entries.length}`)).toEqual([
      "thinking::1",
      "tool:Read:2",
      "tool:Ran:1",
      "thinking::1",
      "tool:Searched:1",
      "note::1",
      "tool:Searched:1",
      "error::1",
      "retry::1",
      "stderr::1",
    ]);
    expect(new Set(groups.map((g) => g.key)).size).toBe(groups.length);
    expect(stepsOf(entries).map((g) => g.key)).toEqual(stepsOf([...entries, { kind: "thinking", text: "more" }]).slice(0, groups.length).map((g) => g.key));
    expect(stepsOf(undefined as any)).toEqual([]);
  });

  test("keeps a truncated tool entry in its group and turn", () => {
    const tool = {
      at: at(1),
      kind: "tool",
      call_id: "c1",
      name: "read",
      args: { path: "a.ts" },
      started_at: at(1),
      ended_at: at(2),
      result: "big",
      truncated: true,
      error: false,
    };
    const groups = stepsOf([tool]);
    expect(groups).toHaveLength(1);
    expect(groups[0].kind).toBe("tool");
    expect(groups[0].verb).toBe("Read");
    expect(groups[0].entries).toEqual([tool]);
    const turns = turnsOf([
      { at: at(0), kind: "user", text: "go" },
      tool,
      { at: at(3), kind: "settled" },
    ]);
    expect(turns).toHaveLength(1);
    expect(turns[0].groups).toHaveLength(1);
    expect(turns[0].groups[0].entries).toEqual([tool]);
    expect(turns[0].counts).toEqual({ steps: 1, filesRead: 1, commandsRun: 0, exitsNonZero: 0 });
  });

  test("every group carries the entries it grouped", () => {
    const a = { kind: "thinking", text: "think" };
    const b = { kind: "tool", name: "read", args: { path: "a" } };
    const c = { kind: "error", message: "bad" };
    expect(stepsOf([a, b, c])[0].entries).toEqual([a]);
    expect(stepsOf([a, b, c])[1].entries).toEqual([b]);
    expect(stepsOf([a, b, c])[2].entries).toEqual([c]);
  });
});

describe("turnsOf", () => {
  test("splits on user and settled, ignores orphans/markers, and carries the model fields", () => {
    const entries = [
      replayMarker(),
      { at: at(0), kind: "text", text: "implicit old answer" },
      { at: at(1), kind: "thinking", text: "old thought" },
      { at: at(2), kind: "user", text: "first" },
      { at: at(3), kind: "tool", name: "read", args: { path: "a.ts" }, error: false, ended_at: "2026-12-24T04:01:02Z" },
      { at: at(4), kind: "text", text: "first answer" },
      { at: at(5), kind: "text", text: "second paragraph" },
      { at: at(6), kind: "settled" },
      { at: at(7), kind: "settled", aborted: true },
      { at: at(8), kind: "user", text: "second" },
      { at: at(9), kind: "tool", name: "bash", args: { command: "grep x" }, error: true, result: "no match\n\nCommand exited with code 1", ended_at: "2026-12-24T04:01:04Z" },
      { at: at(10), kind: "tool", name: "bash", args: { command: "grep y" }, error: true, result: "no match\n\nCommand exited with code 2", ended_at: "2026-12-24T04:01:05Z" },
      { at: at(11), kind: "tool", name: "read", args: { path: "bad" }, error: true, result: "ENOENT" },
      { at: at(12), kind: "user", text: "third" },
      { at: at(13), kind: "text", text: "third answer" },
      { at: at(14), kind: "settled", aborted: true },
      { at: at(15), kind: "user", text: "fourth" },
      { at: at(16), kind: "settled" },
    ];
    const turns = turnsOf(entries);
    expect(turns).toHaveLength(5);
    expect(turns.map((t) => t.index)).toEqual([0, 1, 2, 3, 4]);

    const old = turns[0];
    expect(old.user).toBeNull();
    expect(old.entries).toHaveLength(2);
    expect(old.startAt).toBe(at(0));
    expect(old.replyStartAt).toBe(at(0));
    expect(old.endAt).toBe(at(1));
    expect(old.settled).toBeNull();
    expect(old.aborted).toBe(false);
    expect(old.answerText).toBe("implicit old answer");
    expect(answerText(old)).toBe("implicit old answer");

    const first = turns[1];
    expect(first.user.text).toBe("first");
    expect(first.startAt).toBe(at(2));
    expect(first.replyStartAt).toBe(at(3));
    expect(first.endAt).toBe(at(6));
    expect(first.settled.kind).toBe("settled");
    expect(first.aborted).toBe(false);
    expect(first.counts).toEqual({ steps: 1, filesRead: 1, commandsRun: 0, exitsNonZero: 0 });
    expect(first.answerText).toBe("first answer\n\nsecond paragraph");
    expect(first.hasToolError).toBe(false);

    const second = turns[2];
    expect(second.endAt).toBe(at(11));
    expect(second.aborted).toBe(false);
    expect(second.settled).toBeNull();
    expect(second.counts).toEqual({ steps: 3, filesRead: 1, commandsRun: 2, exitsNonZero: 2 });
    expect(second.hasToolError).toBe(true);

    const third = turns[3];
    expect(third.aborted).toBe(true);
    expect(third.endAt).toBe(at(14));

    const fourth = turns[4];
    expect(fourth.entries).toEqual([]);
    expect(fourth.startAt).toBe(at(15));
    expect(fourth.replyStartAt).toBeNull();
    expect(fourth.endAt).toBe(at(16));
    expect(fourth.counts).toEqual({ steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 });
    expect(fourth.answerText).toBe("");

    expect(turnsOf([...entries, { at: at(18), kind: "user", text: "fifth" }])).toHaveLength(6);
    expect(turnsOf([...entries, { at: at(18), kind: "user", text: "fifth" }])[5].endAt).toBeNull();
  });

  test("an open turn has no endAt and a superseded empty turn ends at its user time", () => {
    const turns = turnsOf([
      { at: at(1), kind: "user", text: "a" },
      { at: at(2), kind: "user", text: "b" },
      { at: at(3), kind: "text", text: "answer" },
    ]);
    expect(turns).toHaveLength(2);
    expect(turns[0].endAt).toBe(at(1));
    expect(turns[1].endAt).toBeNull();
    expect(turns[1].startAt).toBe(at(2));
    expect(turns[1].replyStartAt).toBe(at(3));
  });

  test("settled without at falls back to the last reply or null, and settled with no replies still forms a turn", () => {
    const turns = turnsOf([
      { at: at(1), kind: "user", text: "a" },
      { at: at(2), kind: "text", text: "answer" },
      { kind: "settled" },
      { at: at(3), kind: "user", text: "b" },
      { kind: "settled", aborted: true },
      { kind: "settled" },
    ]);
    expect(turns).toHaveLength(2);
    expect(turns[0].endAt).toBe(at(2));
    expect(turns[1].endAt).toBeNull();
    expect(turns[1].replyStartAt).toBeNull();
    expect(turns[1].aborted).toBe(true);
  });

  test("showThinking false drops thoughts before grouping and counting, even before a user", () => {
    const entries = [
      { at: at(0), kind: "thinking", text: "leading" },
      { at: at(1), kind: "user", text: "operator" },
      { at: at(2), kind: "thinking", text: "hidden" },
      { at: at(3), kind: "tool", name: "bash", args: { command: "ls" } },
      { at: at(4), kind: "text", text: "answer" },
      { at: at(5), kind: "settled" },
    ];
    const visible = turnsOf(entries, { showThinking: false });
    expect(visible).toHaveLength(1);
    expect(visible[0].user.text).toBe("operator");
    expect(visible[0].counts.steps).toBe(1);
    expect(visible[0].groups).toHaveLength(1);
    expect(visible[0].groups[0].kind).toBe("tool");
    expect(visible[0].endAt).toBe(at(5));
    expect(turnsOf(entries)[0].user).toBeNull();
    expect(turnsOf(entries)[1].counts.steps).toBe(2);
    expect(turnsOf(null as any)).toEqual([]);
  });

  test("answerText handles absent turns, arrays and null text safely", () => {
    expect(answerText(null)).toBe("");
    expect(answerText({ entries: [{ kind: "text", text: "one" }, { kind: "tool" }, { kind: "text", text: null }] })).toBe("one\n\n");
    expect(answerText([{ kind: "text", text: "two" }])).toBe("two");
    const turns = turnsOf([{ at: at(1), kind: "text", text: null }, { at: at(2), kind: "mystery" }]);
    expect(turns).toHaveLength(1);
    expect(turns[0].answerText).toBe("");
  });
});

describe("summaryText and groupLabel", () => {
  test("omits zero parts and uses singular forms", () => {
    expect(summaryText()).toBe("");
    expect(summaryText({})).toBe("");
    expect(summaryText({ steps: 0, filesRead: 3 })).toBe("");
    expect(summaryText({ steps: 1 })).toBe("Worked through 1 step");
    expect(summaryText({ steps: 2, filesRead: 1 })).toBe("Worked through 2 steps · read 1 file");
    expect(summaryText({ steps: 2, commandsRun: 1 })).toBe("Worked through 2 steps · ran 1 command");
    expect(summaryText({ steps: 2, exitsNonZero: 1 })).toBe("Worked through 2 steps · 1 exited non-zero");
    expect(summaryText({ steps: 18, filesRead: 6, commandsRun: 11, exitsNonZero: 2 })).toBe(
      "Worked through 18 steps · read 6 files · ran 11 commands · 2 exited non-zero",
    );
  });

  test("labels known verb groups and falls back to call(s)", () => {
    const group = (verb: string, n: number) => ({ verb, entries: Array.from({ length: n }, () => ({})) });
    expect(groupLabel(group("Read", 1))).toBe("Read 1 file");
    expect(groupLabel(group("Read", 5))).toBe("Read 5 files");
    expect(groupLabel(group("Ran", 3))).toBe("Ran 3 commands");
    expect(groupLabel(group("Searched", 1))).toBe("Searched 1 pattern");
    expect(groupLabel(group("Searched", 2))).toBe("Searched 2 patterns");
    expect(groupLabel(group("Edited", 1))).toBe("Edited 1 call");
    expect(groupLabel(group("Edited", 2))).toBe("Edited 2 calls");
    expect(groupLabel({ verb: "Custom" } as any)).toBe("Custom 0 calls");
    expect(groupLabel(undefined as any)).toBe("tool 0 calls");
  });
});

describe("explicit-clock time formatting", () => {
  test("clockTime formats local HH:MM and rejects invalid stamps", () => {
    const date = new Date("2026-12-24T04:05:00Z");
    const expected = `${String(date.getHours()).padStart(2, "0")}:${String(date.getMinutes()).padStart(2, "0")}`;
    expect(clockTime("2026-12-24T04:05:00Z")).toBe(expected);
    expect(clockTime(date)).toBe(expected);
    expect(clockTime(date.getTime())).toBe(expected);
    expect(clockTime("not a date")).toBe("");
    expect(clockTime(null)).toBe("");
  });

  test("turnDuration reads replyStartAt to settled.at or endAt", () => {
    expect(turnDuration({ replyStartAt: at(0), endAt: at(1), settled: { at: at(2) } })).toBe("2m 00s");
    expect(turnDuration({ replyStartAt: at(0), endAt: at(1) })).toBe("1m 00s");
    expect(turnDuration({ replyStartAt: at(0), endAt: null, settled: null })).toBe("");
    expect(turnDuration({ replyStartAt: "bad", endAt: at(1) })).toBe("");
    expect(turnDuration(null as any)).toBe("");
  });

  test("liveElapsed reads startAt to the passed clock", () => {
    expect(liveElapsed({ startAt: at(0) }, Date.parse(at(1)))).toBe("1m 00s");
    expect(liveElapsed({ startAt: at(0) }, new Date(at(1)))).toBe("1m 00s");
    expect(liveElapsed({ startAt: at(0) }, at(1))).toBe("1m 00s");
    expect(liveElapsed({ startAt: "bad" }, Date.parse(at(1)))).toBe("");
    expect(liveElapsed({ startAt: at(0) }, undefined)).toBe("");
  });
});

describe("turnHTML and groupHTML", () => {
  const settled = () =>
    turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "Please <fix>\nit" },
      { at: "2026-12-24T04:01:00Z", kind: "thinking", text: "plan the work" },
      { at: "2026-12-24T04:01:01Z", kind: "tool", name: "read", args: { path: "a.ts" }, error: false, ended_at: "2026-12-24T04:01:02Z" },
      { at: "2026-12-24T04:01:02Z", kind: "tool", name: "read_file", args: { path: "b.ts" }, error: false, ended_at: "2026-12-24T04:01:03Z" },
      { at: "2026-12-24T04:01:03Z", kind: "tool", name: "bash", args: { command: "grep x" }, error: true, result: "no match\n\nCommand exited with code 1", ended_at: "2026-12-24T04:01:04Z" },
      { at: "2026-12-24T04:01:04Z", kind: "tool", name: "bash", args: { command: "grep y" }, error: true, result: "no match\n\nCommand exited with code 2", ended_at: "2026-12-24T04:01:05Z" },
      { at: "2026-12-24T04:01:05Z", kind: "error", message: "system hiccup" },
      { at: "2026-12-24T04:01:06Z", kind: "text", text: "Fixed [card 12345678](https://x)" },
      { at: "2026-12-24T04:02:00Z", kind: "settled" },
    ])[0];

  test("renders the bubble, quiet header, folded summary and answer without gutters", () => {
    const html = turnHTML(settled(), { model: "pi-<model>", textTransform: (t) => t, showThinking: true, showToolResults: true });
    expect(html).toContain('class="entry chat-user"');
    expect(html).toContain("Please &lt;fix&gt;<br>it");
    expect(html).toContain('<span class="turn-mark">π</span>');
    expect(html).toContain('<span class="turn-model">pi-&lt;model&gt;</span>');
    expect(html).toMatch(/<span class="turn-time" title="[^"]+">\d\d:\d\d<\/span>/);
    expect(html).toContain('<span class="turn-duration">1m 00s</span>');
    expect(html).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0">');
    expect(html).not.toContain('<details class="turn-work" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0" open>');
    expect(html).toContain('<summary class="turn-summary">Worked through 6 steps · read 2 files · ran 2 commands · 2 exited non-zero</summary>');
    expect(html).toContain("plan the work");
    expect(html).toContain('<summary class="tool-group-label">Read 2 files</summary>');
    expect(html).toContain('<summary class="tool-group-label">Ran 2 commands</summary>');
    expect(html).toContain("Fixed");
    expect(html).not.toContain('class="gutter"');
    expect(html).toContain('class="turn-answer"');
  });

  test("uses a supplied user renderer, omits an absent model/time/duration and marks aborted", () => {
    const turn = {
      user: { kind: "user", text: "hi" },
      entries: [],
      groups: [],
      counts: { steps: 0, filesRead: 0, commandsRun: 0, exitsNonZero: 0 },
      startAt: "bad",
      endAt: null,
      aborted: true,
      hasToolError: false,
      settled: { kind: "settled", aborted: true },
    };
    const html = turnHTML(turn, { userHTML: (entry: any) => `<b class="mine">${entry.text}</b>` });
    expect(html).toContain('<b class="mine">hi</b>');
    expect(html).not.toContain("turn-model");
    expect(html).not.toContain("turn-time");
    expect(html).not.toContain("turn-duration");
    expect(html).not.toContain("turn-work");
    expect(html).not.toContain("turn-answer");
    expect(html).toContain('<span class="turn-aborted">aborted</span>');
    expect(turnHTML(null as any)).toBe("");
    expect(turnHTML({} as any)).toContain('<span class="turn-mark">π</span>');
  });

  test("a real tool error opens the work fold and its group, while a shell exit alone does not", () => {
    const [errored] = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "go" },
      { at: "2026-12-24T04:01:00Z", kind: "tool", name: "read", args: { path: "x" }, error: true, result: "ENOENT", ended_at: "2026-12-24T04:01:01Z" },
      { at: "2026-12-24T04:02:00Z", kind: "settled" },
    ]);
    const open = turnHTML(errored);
    expect(errored.hasToolError).toBe(true);
    expect(open).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0" open>');
    expect(open).toContain('<details class="tool-group" data-fold-key="group:tool:2026-12-24T04:01:00Z#0" open>');
    const exitOnly = settled();
    expect(turnHTML(exitOnly)).not.toContain('<details class="tool-group" data-fold-key="group:tool:2026-12-24T04:01:03Z#0" open>');
    expect(turnHTML(exitOnly)).toContain('<details class="turn-work" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0">');
  });

  test("renders keyed turn work and tool-group folds from explicit state", () => {
    const [errored] = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "go" },
      { at: "2026-12-24T04:00:01Z", kind: "tool", name: "read", args: { path: "x" }, error: true, result: "ENOENT", ended_at: "2026-12-24T04:00:02Z" },
      { at: "2026-12-24T04:00:03Z", kind: "settled" },
    ]);
    const turnKey = "turn:user:2026-12-24T04:00:00Z#0";
    const groupKey = "group:tool:2026-12-24T04:00:01Z#0";
    const closed = turnHTML(errored, { folds: new Map([[turnKey, false], [groupKey, false]]) });
    expect(closed).toContain(`<details class="turn-work" data-turn-work data-fold-key="${turnKey}">`);
    expect(closed).toContain(`<details class="tool-group" data-fold-key="${groupKey}">`);
    const reopened = turnHTML(settled(), {
      folds: new Map([
        ["turn:user:2026-12-24T04:00:00Z#0", true],
        ["group:tool:2026-12-24T04:01:01Z#0", true],
      ]),
    });
    expect(reopened).toContain(`<details class="turn-work" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0" open>`);
    expect(reopened).toContain(`<details class="tool-group" data-fold-key="group:tool:2026-12-24T04:01:01Z#0" open>`);
    const foreign = turnHTML(errored, { folds: { [turnKey]: false } });
    expect(foreign).toContain(`<details class="turn-work" data-turn-work data-fold-key="${turnKey}" open>`);
    const fallback = turnHTML(
      { index: 2, user: null, entries: [], groups: [], counts: { steps: 1 }, hasToolError: false } as any,
      { folds: new Map([["turn:turn-2", true]]) },
    );
    expect(fallback).toContain(`<details class="turn-work" data-turn-work data-fold-key="turn:turn-2" open>`);
    const fallbackGroup = groupHTML(
      { kind: "tool", key: "tool-3-Read", verb: "Read", entries: [{ kind: "tool", name: "read", args: { path: "x" } }] },
      { folds: new Map([["group:tool-3-Read", true]]) },
    );
    expect(fallbackGroup).toContain(`<details class="tool-group" data-fold-key="group:tool-3-Read" open>`);
    const untouched = groupHTML(
      { kind: "tool", key: "tool-4-Read", verb: "Read", entries: [{ kind: "tool", name: "read", args: { path: "x" } }] },
      { folds: new Map([["other", true]]) },
    );
    expect(untouched).toContain(`<details class="tool-group" data-fold-key="group:tool-4-Read">`);
  });

  test("groupHTML handles non-tool and tool groups, missing entries and thinking/error rows", () => {
    const opts = { showThinking: true, showToolResults: true };
    const thinking = groupHTML({ kind: "thinking", verb: "", entries: [{ kind: "thinking", text: "watch" }] }, opts);
    expect(thinking).toContain("watch");
    expect(thinking).not.toContain("gutter");
    expect(groupHTML({ kind: "error", entries: [{ kind: "error", message: "bad" }] }, opts)).toContain("bad");
    expect(groupHTML({ kind: "tool", verb: "Read", entries: [] } as any, opts)).toContain("Read 0 files");
    expect(groupHTML(null as any, opts)).toBe("");
    const readError = groupHTML({ kind: "tool", verb: "Read", entries: [{ kind: "tool", name: "read", args: { path: "x" }, error: true, result: "ENOENT", ended_at: "2026-12-24T04:01:01Z" }] }, opts);
    expect(readError).toContain('<details class="tool-group" data-fold-key="group:undefined" open>');
    const readExit = groupHTML({ kind: "tool", verb: "Ran", entries: [{ kind: "tool", name: "bash", args: { command: "x" }, error: true, result: "Command exited with code 2", ended_at: "2026-12-24T04:01:01Z" }] }, opts);
    expect(readExit).not.toContain("tool-group open");
    expect(readExit).toContain('tool-state exit');
  });
});

describe("liveActivity and liveTurnHTML", () => {
  test("names the running tool or Thinking for other steps", () => {
    expect(liveActivity({ entries: [{ kind: "tool", name: "bash", args: { command: "harness logs 4f8496df -f" } }] as any })).toBe("Running harness logs 4f8496df -f");
    expect(liveActivity({ entries: [{ kind: "tool", name: "bash", args: {} }] as any })).toBe("Running bash");
    expect(liveActivity({ entries: [{ kind: "tool", args: {} }] as any })).toBe("Running tool");
    expect(liveActivity({ entries: [{ kind: "thinking", text: "hmm" }] as any })).toBe("Thinking");
    expect(liveActivity({ entries: [{ kind: "tool", name: "bash", args: { command: "ls" }, ended_at: "2026-12-24T04:00:01Z" }] as any })).toBe("Thinking");
    expect(liveActivity({} as any)).toBe("Thinking");
  });

  test("renders one live line with elapsed, Stop and folded steps while a tool runs", () => {
    const turn = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "watch the log" },
      { at: "2026-12-24T04:00:01Z", kind: "thinking", text: "read first" },
      { at: "2026-12-24T04:00:02Z", kind: "tool", name: "bash", args: { command: "harness logs 4f8496df -f" }, started_at: "2026-12-24T04:00:02Z" },
    ])[0];
    const html = liveTurnHTML(turn, { model: "pi", now: Date.parse("2026-12-24T04:00:45Z") });
    expect(html).toContain('class="entry turn live"');
    expect(html).toContain('class="entry chat-user"');
    expect(html).toContain('<span class="turn-model">pi</span>');
    expect(html).toContain('<details class="turn-live-steps" data-turn-work data-fold-key="turn:user:2026-12-24T04:00:00Z#0">');
    expect(html).toContain('<span class="turn-live-activity">Running harness logs 4f8496df -f</span>');
    expect(html).toContain('<span class="turn-live-elapsed">45s</span>');
    expect(html).toContain('data-stop-session>Stop</button>');
    expect(html).toContain("read first");
    expect(html).toContain("Ran 1 command");
    expect(html).not.toContain("turn-answer");
    expect(html).not.toContain('class="gutter"');
  });

  test("shows Thinking and streaming answer text below the live line", () => {
    const turn = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "go" },
      { at: "2026-12-24T04:00:02Z", kind: "tool", name: "bash", args: { command: "ls" }, ended_at: "2026-12-24T04:00:03Z" },
      { at: "2026-12-24T04:00:05Z", kind: "text", text: "partial answer" },
    ])[0];
    const html = liveTurnHTML(turn, { now: Date.parse("2026-12-24T04:00:45Z") });
    expect(html).toContain('<span class="turn-live-activity">Thinking</span>');
    expect(html).toContain('<div class="turn-answer streaming">');
    expect(html).toContain("partial answer");
    expect(html.indexOf("turn-live-row")).toBeLessThan(html.indexOf("turn-answer streaming"));
  });

  test("handles a bare bare turn with no user, entries, groups or elapsed and null input", () => {
    const html = liveTurnHTML({ startAt: "bad", groups: [], entries: undefined } as any, {});
    expect(html).toContain("Thinking");
    expect(html).not.toContain("turn-live-elapsed");
    expect(html).not.toContain("turn-answer");
    expect(html).not.toContain("chat-user");
    expect(liveTurnHTML(null as any)).toBe("");
  });
});

describe("answer actions", () => {
  const index = new Map([
    ["9b41c6e2-336a-4f5a-911d-4df84063e656", { title: "Talk to the project session" }],
    ["4f8496df-1111-2222-3333-444444444444", { title: "Stuck card" }],
  ]);

  test("finds a named card by full id or unique prefix and ignores unresolved tokens", () => {
    expect(answerCardId("Root cause 9b41c6e2-336a-4f5a-911d-4df84063e656 and more", index)).toBe("9b41c6e2-336a-4f5a-911d-4df84063e656");
    expect(answerCardId("See 4f8496df for details", index)).toBe("4f8496df-1111-2222-3333-444444444444");
    expect(answerCardId("No card here 12345678", index)).toBe("");
    expect(answerCardId("", index)).toBe("");
    expect(answerCardId(null as any)).toBe("");
    const ambiguous = new Map([
      ["4f8496df-1111-2222-3333-444444444444", { title: "a" }],
      ["4f8496df-aaaa-bbbb-cccc-dddddddddddd", { title: "b" }],
    ]);
    expect(answerCardId("See 4f8496df", ambiguous)).toBe("");
  });

  test("renders Copy and, only when a card is named, Open card with escaped raw text", () => {
    expect(answerActionsHTML("")).toBe("");
    const plain = answerActionsHTML('Say "hi"\nnext', index);
    expect(plain).toContain('data-copy-answer="Say &quot;hi&quot;\nnext">Copy</button>');
    expect(plain).not.toContain("Open card");
    const card = answerActionsHTML("Fixed 4f8496df", index);
    expect(card).toContain(">Copy</button>");
    expect(card).toContain('<a class="answer-open-card" href="#card/4f8496df-1111-2222-3333-444444444444" data-id="4f8496df-1111-2222-3333-444444444444">Open card</a>');
  });

  test("turnHTML and liveTurnHTML include answer actions with the board index", () => {
    const turn = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "why" },
      { at: "2026-12-24T04:00:01Z", kind: "text", text: "Card 4f8496df is stuck" },
      { at: "2026-12-24T04:00:02Z", kind: "settled" },
    ])[0];
    expect(turnHTML(turn, { cardIndex: index })).toContain("answer-open-card");
    expect(turnHTML(turn, { cardIndex: index })).toContain('data-copy-answer="Card 4f8496df is stuck"');
    expect(turnHTML(turn, {})).toContain("answer-copy");
    expect(turnHTML(turn, {})).not.toContain("answer-open-card");
    const live = turnsOf([
      { at: "2026-12-24T04:00:00Z", kind: "user", text: "why" },
      { at: "2026-12-24T04:00:01Z", kind: "text", text: "Card 4f8496df is stuck" },
    ])[0];
    expect(liveTurnHTML(live, { cardIndex: index, now: Date.parse("2026-12-24T04:00:05Z") })).toContain("answer-open-card");
  });
});
