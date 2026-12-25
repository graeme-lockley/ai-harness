import { describe, expect, test } from "bun:test";
import {
  dirAncestors,
  headingIdFromFragment,
  headingSlug,
  resolveLinkTarget,
  uniqueHeadingId,
} from "../src/mdlinks";

describe("mdlinks", () => {
  test("resolves relative file links against the containing file directory", () => {
    expect(resolveLinkTarget("adr/0009-project-sessions.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "docs/adr/0009-project-sessions.md",
      anchor: null,
    });
    expect(resolveLinkTarget("api/README.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "docs/api/README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("./api/README.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "docs/api/README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("../ui-ux.md", "docs/adr/0009-project-sessions.md")).toEqual({
      kind: "file",
      path: "docs/ui-ux.md",
      anchor: null,
    });
    expect(resolveLinkTarget("docs/README.md", "README.md")).toEqual({
      kind: "file",
      path: "docs/README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("./README.md", "README.md")).toEqual({
      kind: "file",
      path: "README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("x.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "docs/x.md",
      anchor: null,
    });
  });

  test("resolves parent traversal and rejects escapes above the root", () => {
    expect(resolveLinkTarget("../README.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("../../../etc/passwd", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("../../x.md", "README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a/../../../x.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a/../../x.md", "docs/README.md")).toEqual({
      kind: "file",
      path: "x.md",
      anchor: null,
    });
  });

  test("classifies trailing-slash directory links including the root", () => {
    expect(resolveLinkTarget("api/", "docs/README.md")).toEqual({ kind: "dir", path: "docs/api" });
    expect(resolveLinkTarget("../../runner/", "docs/runner/README.md")).toEqual({ kind: "dir", path: "runner" });
    expect(resolveLinkTarget("./", "README.md")).toEqual({ kind: "dir", path: "" });
    expect(resolveLinkTarget(".", "README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("../", "docs/README.md")).toEqual({ kind: "dir", path: "" });
    expect(resolveLinkTarget("api/#frag", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("api/#", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("bad dir/", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("bad*/", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("//host/x", "docs/README.md")).toEqual({ kind: "invalid" });
  });

  test("keeps external, mailto and hash-only links untouched and rejects absolute, protocol-relative and query links", () => {
    for (const href of ["#section", "#", "https://example.com/a.md", "http://x/y.md", "mailto:a@b.c", "javascript:alert(1)"]) {
      expect(resolveLinkTarget(href, "docs/README.md")).toEqual({ kind: "keep" });
    }
    for (const href of ["/etc/passwd", "//host/x", "a.md?x=1", "api/?q=1", "", null, 42]) {
      expect(resolveLinkTarget(href as string, "docs/README.md")).toEqual({ kind: "invalid" });
    }
    expect(resolveLinkTarget("x.md", "../bad.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("x.md", "docs/../bad.md")).toEqual({ kind: "invalid" });
  });

  test("decodes percent-encoded paths and rejects malformed or traversal encodings", () => {
    expect(resolveLinkTarget("docs%2Fapi%2FREADME.md", "README.md")).toEqual({
      kind: "file",
      path: "docs/api/README.md",
      anchor: null,
    });
    expect(resolveLinkTarget("%2e%2e/%2e%2e/secrets.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("%2Fetc%2Fpasswd", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("%E0%A4%A", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a%20b.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a%5Cb.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a%00b.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a%3Fb.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("a//b.md", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("missing", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget(".gitignore", "docs/README.md")).toEqual({ kind: "invalid" });
  });

  test("extracts heading slugs from fragments and rejects empty/malformed fragments", () => {
    expect(resolveLinkTarget("README.md#where-the-api-is-designed", "docs/README.md")).toEqual({
      kind: "file",
      path: "docs/README.md",
      anchor: "where-the-api-is-designed",
    });
    expect(resolveLinkTarget("README.md#Where%20The%20API%20Is%20Designed", "README.md")).toEqual({
      kind: "file",
      path: "README.md",
      anchor: "where-the-api-is-designed",
    });
    expect(resolveLinkTarget("README.md#", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("README.md#!!!", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(resolveLinkTarget("README.md#%E0%A4%A", "docs/README.md")).toEqual({ kind: "invalid" });
    expect(headingIdFromFragment("#Title")).toBe("title");
    expect(headingIdFromFragment("")).toBeNull();
    expect(headingIdFromFragment(null as unknown as string)).toBeNull();
    expect(headingIdFromFragment("???")).toBeNull();
  });

  test("slugifies headings and disambiguates duplicate slugs", () => {
    expect(headingSlug("Hello, World!")).toBe("hello-world");
    expect(headingSlug("snake_case Name")).toBe("snake_case-name");
    expect(headingSlug("...")).toBe("section");
    expect(headingSlug("")).toBe("section");
    const seen = new Map<string, number>();
    expect(uniqueHeadingId("Intro", seen)).toBe("intro");
    expect(uniqueHeadingId("intro!", seen)).toBe("intro-1");
    expect(uniqueHeadingId("INTRO", seen)).toBe("intro-2");
    expect(uniqueHeadingId("Other", seen)).toBe("other");
  });

  test("lists cumulative ancestor directories for a directory path", () => {
    expect(dirAncestors("docs/api")).toEqual(["docs", "docs/api"]);
    expect(dirAncestors("runner")).toEqual(["runner"]);
    expect(dirAncestors("")).toEqual([]);
    expect(dirAncestors("../x")).toEqual([]);
    expect(dirAncestors("bad dir")).toEqual([]);
    expect(dirAncestors(null as unknown as string)).toEqual([]);
  });
});
