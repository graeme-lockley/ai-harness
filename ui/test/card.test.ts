import { describe, expect, test } from "bun:test";
import { defaultTemplate, face, factEntries, hostPath, shortBranch, subOf, truncate } from "../src/card";

describe("card face vocabulary", () => {
  test("defaultTemplate picks idea on the ideation board", () => {
    expect(defaultTemplate("ideation")).toBe("idea");
    expect(defaultTemplate("build")).toBe("story");
    expect(defaultTemplate("")).toBe("story");
  });

  test("subOf reads the sub-column and leaves holding columns blank", () => {
    expect(subOf("build/doing")).toBe("doing");
    expect(subOf("review/ready")).toBe("ready");
    expect(subOf("draft")).toBe("");
    expect(subOf("closed")).toBe("");
    expect(subOf("stranded")).toBe("");
    expect(subOf(undefined)).toBe("");
  });

  test("face picks the first matching face", () => {
    expect(face({ failed: true, awaiting: "review" }, "done", true)).toBe("failed");
    expect(face({ awaiting: "review", running: "build" }, "doing", true)).toBe("awaiting");
    expect(face({ running: "build" }, "doing", true)).toBe("hero");
    expect(face({ running: "build" }, "doing", false)).toBe("compact");
    expect(face({}, "done", true)).toBe("evidence");
    expect(face({}, "published", true)).toBe("evidence");
    expect(face({}, "ready", true)).toBe("compact");
    expect(face({}, "", true)).toBe("compact");
    expect(face(undefined, "ready", false)).toBe("compact");
  });

  test("shortBranch keeps the last non-empty segment", () => {
    expect(shortBranch("feat/x")).toBe("x");
    expect(shortBranch("card/a/b")).toBe("b");
    expect(shortBranch("trailing/")).toBe("trailing");
    expect(shortBranch("/")).toBe("");
    expect(shortBranch("")).toBe("");
    expect(shortBranch(undefined)).toBe("");
  });

  test("hostPath accepts absolute http and https URLs only", () => {
    expect(hostPath("https://example.com/owner/tools")).toEqual({ host: "example.com", path: "/owner/tools" });
    expect(hostPath("http://localhost:8742/x")).toEqual({ host: "localhost:8742", path: "/x" });
    expect(hostPath("https://example.com")).toEqual({ host: "example.com", path: "/" });
    expect(hostPath("https://example.com/")).toEqual({ host: "example.com", path: "/" });
    expect(hostPath("javascript:alert(1)")).toBeNull();
    expect(hostPath("ftp://example.com/x")).toBeNull();
    expect(hostPath("not a url")).toBeNull();
    expect(hostPath("")).toBeNull();
    expect(hostPath(undefined)).toBeNull();
  });

  test("truncate keeps short values and clips oversize ones", () => {
    expect(truncate("short")).toBe("short");
    expect(truncate("")).toBe("");
    expect(truncate(undefined)).toBe("");
    expect(truncate("a".repeat(32))).toBe("a".repeat(32));
    expect(truncate("a".repeat(33))).toBe(`${"a".repeat(32)}…`);
    expect(truncate("abcdef", 3)).toBe("abc…");
  });

  test("factEntries sorts keys and classifies values by shape before key", () => {
    expect(factEntries()).toEqual([]);
    expect(factEntries({})).toEqual([]);
    expect(
      factEntries({
        sha: "abcdef1234567890",
        branch: "feat/x",
        url: "https://example.com/a/b",
        branchUrl: "https://example.com/ref",
        shaUrl: "http://localhost:8742/sha",
        note: "some quiet value",
      }),
    ).toEqual([
      { kind: "branch", key: "branch", value: "feat/x" },
      { kind: "url", key: "branchUrl", value: "https://example.com/ref", host: "example.com", path: "/ref" },
      { kind: "kv", key: "note", value: "some quiet value" },
      { kind: "sha", key: "sha", value: "abcdef1234567890" },
      { kind: "url", key: "shaUrl", value: "http://localhost:8742/sha", host: "localhost:8742", path: "/sha" },
      { kind: "url", key: "url", value: "https://example.com/a/b", host: "example.com", path: "/a/b" },
    ]);
  });

  test("factEntries degrades unknown and empty values to kv", () => {
    expect(factEntries({ empty: undefined, hostile: "javascript:alert(1)" })).toEqual([
      { kind: "kv", key: "empty", value: "" },
      { kind: "kv", key: "hostile", value: "javascript:alert(1)" },
    ]);
  });
});
