import { describe, expect, test } from "bun:test";
import {
  harnessTouch,
  pulseClass,
  resolveTouch,
  touchesWithin,
} from "../src/pulse.js";

describe("harnessTouch", () => {
  test("identifies harness card new (ref is null)", () => {
    const entry = {
      kind: "tool",
      args: { command: "harness card new --template story" },
    };
    expect(harnessTouch(entry)).toEqual({ verb: "card new", ref: null });
  });

  test("identifies harness card submit and edit with card ref", () => {
    expect(harnessTouch({
      kind: "tool",
      args: { command: "./bin/harness card submit 386573dd" },
    })).toEqual({ verb: "card submit", ref: "386573dd" });

    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness card edit 386573dd-aaaa-bbbb-cccc-000000000001" },
    })).toEqual({ verb: "card edit", ref: "386573dd-aaaa-bbbb-cccc-000000000001" });
  });

  test("identifies harness answer, restart and move with card ref", () => {
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness answer 386573dd pass" },
    })).toEqual({ verb: "answer", ref: "386573dd" });

    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness restart 386573dd" },
    })).toEqual({ verb: "restart", ref: "386573dd" });

    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness move 386573dd build/ready" },
    })).toEqual({ verb: "move", ref: "386573dd" });
  });

  test("returns null for non-touches or read-only/reorder/delete commands", () => {
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness card show 386573dd" },
    })).toBeNull();
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness card delete 386573dd" },
    })).toBeNull();
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness card check" },
    })).toBeNull();
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness card reorder 386573dd top" },
    })).toBeNull();
    expect(harnessTouch({
      kind: "tool",
      args: { command: "git status" },
    })).toBeNull();
  });

  test("reads first string arg if command is not explicit", () => {
    expect(harnessTouch({
      kind: "tool",
      args: { run: "harness restart 386573dd" },
    })).toEqual({ verb: "restart", ref: "386573dd" });
  });

  test("returns null for unknown harness command", () => {
    expect(harnessTouch({
      kind: "tool",
      args: { command: "harness foobar 123" },
    })).toBeNull();
  });

  test("returns null for missing, non-tool or invalid entries", () => {
    expect(harnessTouch(null)).toBeNull();
    expect(harnessTouch({})).toBeNull();
    expect(harnessTouch({ kind: "text", text: "harness move 386573dd" })).toBeNull();
    expect(harnessTouch({ kind: "tool", args: null })).toBeNull();
    expect(harnessTouch({ kind: "tool", args: {} })).toBeNull();
    expect(harnessTouch({ kind: "tool", args: { command: "" } })).toBeNull();
    expect(harnessTouch({ kind: "tool", args: { command: "harness" } })).toBeNull();
    expect(harnessTouch({ kind: "tool", args: { command: "harness card" } })).toBeNull();
  });
});

describe("touchesWithin", () => {
  const t0 = 10000;
  const touches = [
    { verb: "card submit", ref: "a", at: t0 - 4000 },
    { verb: "card edit", ref: "b", at: t0 - 6000 },
    { verb: "move", ref: "c", at: t0 + 1000 },
    { verb: "restart", ref: "d", at: "invalid" },
    null,
  ];

  test("filters touches within default window (5000ms)", () => {
    const res = touchesWithin(touches, t0);
    expect(res.length).toBe(2);
    expect(res[0].ref).toBe("a");
    expect(res[1].ref).toBe("c");
  });

  test("accepts ISO timestamps and custom window", () => {
    const isoTouches = [
      { verb: "move", ref: "x", at: "2026-12-23T12:00:02Z" },
    ];
    const pushAt = "2026-12-23T12:00:00Z";
    expect(touchesWithin(isoTouches, pushAt, { windowMs: 3000 }).length).toBe(1);
    expect(touchesWithin(isoTouches, pushAt, { windowMs: 1000 }).length).toBe(0);
  });

  test("returns empty array for invalid inputs", () => {
    expect(touchesWithin([], t0)).toEqual([]);
    expect(touchesWithin(null, t0)).toEqual([]);
    expect(touchesWithin(touches, "not-a-date")).toEqual([]);
  });
});

describe("resolveTouch", () => {
  const index = new Map([
    [
      "386573dd-aaaa-bbbb-cccc-000000000001",
      { title: "Target card", position: "build / doing", closed: false },
    ],
  ]);

  test("resolves touch ref to full card id", () => {
    expect(resolveTouch({ verb: "move", ref: "386573dd" }, index)).toBe("386573dd-aaaa-bbbb-cccc-000000000001");
  });

  test("returns null for null touch, missing ref, or unknown card", () => {
    expect(resolveTouch(null, index)).toBeNull();
    expect(resolveTouch({ verb: "card new", ref: null }, index)).toBeNull();
    expect(resolveTouch({ verb: "move", ref: "deadbeef" }, index)).toBeNull();
  });
});

describe("pulseClass", () => {
  test("returns pulse or pulse-outline based on reducedMotion", () => {
    expect(pulseClass(false)).toBe("pulse");
    expect(pulseClass(true)).toBe("pulse-outline");
  });
});
