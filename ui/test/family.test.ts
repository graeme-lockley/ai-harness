import { describe, expect, test } from "bun:test";
import { familyLabel, familyTarget, familyWhere } from "../src/family";

describe("family model", () => {
  test("familyWhere names column and sub-column and prefixes another board", () => {
    expect(familyWhere({ column: "review", sub_column: "build", board: "review" }, "review")).toBe("review / build");
    expect(familyWhere({ column: "closed", board: "review" })).toBe("closed");
    expect(familyWhere({ column: "build", sub_column: "ready", board: "review" }, "build")).toBe("review · build / ready");
  });

  test("familyWhere tolerates missing summaries, columns and boards", () => {
    expect(familyWhere(undefined)).toBe("");
    expect(familyWhere(null, "build")).toBe("");
    expect(familyWhere({})).toBe("");
    expect(familyWhere({ column: "build" })).toBe("build");
    expect(familyWhere({ sub_column: "ready" })).toBe("ready");
    expect(familyWhere({ board: "review" }, "build")).toBe("review");
    const missing = familyWhere({});
    expect(missing).not.toContain("undefined");
    expect(missing).not.toContain("null");
  });

  test("familyLabel prefers title and falls back to the short id", () => {
    expect(familyLabel({ id: "12345678-aaaa", title: "  Titled card  " })).toBe("Titled card");
    expect(familyLabel({ id: "12345678-aaaa", title: "   " })).toBe("12345678");
    expect(familyLabel({ id: "12345678-aaaa" })).toBe("12345678");
    expect(familyLabel({})).toBe("");
    expect(familyLabel(undefined)).toBe("");
  });

  test("familyTarget resolves board switch and rejects missing id or board", () => {
    expect(familyTarget("build", { id: "abc", board: "review" })).toEqual({ id: "abc", board: "review", switch: true });
    expect(familyTarget("build", { id: "abc", board: "build" })).toEqual({ id: "abc", board: "build", switch: false });
    expect(familyTarget("build", { id: "", board: "review" })).toBeNull();
    expect(familyTarget("build", { id: "abc", board: "" })).toBeNull();
    expect(familyTarget("build", undefined)).toBeNull();
    expect(familyTarget(undefined, { id: "abc", board: "review" })).toEqual({ id: "abc", board: "review", switch: true });
  });
});
