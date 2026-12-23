import { describe, expect, test } from "bun:test";
import {
  contextFromMentions,
  mentionCandidates,
  mentionChipHTML,
  mentionToken,
  parseMentions,
} from "../src/mentions.js";

describe("mentionCandidates", () => {
  const cards = new Map([
    [
      "386573dd-1111-2222-3333-444455556666",
      {
        title: "Alpha card",
        position: { column: "build", sub_column: "doing" },
      },
    ],
    [
      "99999999-aaaa-bbbb-cccc-dddddddddddd",
      {
        title: "Beta feature",
        position: { column: "plan" },
      },
    ],
  ]);
  const files = ["src/main.js", "ui/test/mentions.test.ts", "README.md"];

  test("empty query returns all cards and files", () => {
    const res = mentionCandidates({ cards, files }, "");
    expect(res.length).toBe(5);
    expect(res[0].kind).toBe("card");
    expect(res[0].label).toBe("Alpha card");
    expect(res[0].sub).toContain("386573dd");
    expect(res[1].kind).toBe("card");
    expect(res[1].label).toBe("Beta feature");
    const fileItems = res.filter((r) => r.kind === "file");
    expect(fileItems.length).toBe(3);
  });

  test("filters cards and files by query", () => {
    const res = mentionCandidates({ cards, files }, "main");
    expect(res.length).toBe(1);
    expect(res[0].kind).toBe("file");
    expect(res[0].ref).toBe("src/main.js");

    const cardRes = mentionCandidates({ cards, files }, "alpha");
    expect(cardRes.length).toBe(1);
    expect(cardRes[0].kind).toBe("card");
    expect(cardRes[0].label).toBe("Alpha card");

    const idRes = mentionCandidates({ cards, files }, "99999");
    expect(idRes.length).toBe(1);
    expect(idRes[0].ref).toBe("99999999-aaaa-bbbb-cccc-dddddddddddd");
  });

  test("handles empty or missing inputs gracefully", () => {
    expect(mentionCandidates()).toEqual([]);
    expect(mentionCandidates({ cards: null, files: null })).toEqual([]);
    const cUntitled = new Map([["12345678-0000-0000-0000-000000000000", {}]]);
    const res = mentionCandidates({ cards: cUntitled }, "");
    expect(res[0].label).toBe("12345678");
  });
});

describe("mentionToken and parseMentions", () => {
  test("mentionToken creates @card and @file tokens", () => {
    expect(mentionToken("card", "12345678")).toBe("@card 12345678");
    expect(mentionToken("file", "src/api.js")).toBe("@file src/api.js");
  });

  test("parseMentions parses tokens from text", () => {
    const text = "Look at @card 12345678 and check @file src/api.js for details";
    const parsed = parseMentions(text);
    expect(parsed).toEqual([
      { kind: "card", ref: "12345678", start: 8, end: 22 },
      { kind: "file", ref: "src/api.js", start: 33, end: 49 },
    ]);
  });

  test("parseMentions returns empty for non-string or text without mentions", () => {
    expect(parseMentions("")).toEqual([]);
    expect(parseMentions(null)).toEqual([]);
    expect(parseMentions("just normal text @unknown")).toEqual([]);
  });
});

describe("contextFromMentions", () => {
  test("extracts last card and last file ref", () => {
    const tokens = [
      { kind: "card", ref: "card-1" },
      { kind: "file", ref: "file-1" },
      { kind: "card", ref: "card-2" },
    ];
    expect(contextFromMentions(tokens)).toEqual({
      card: "card-2",
      file: "file-1",
    });
  });

  test("returns empty object for empty or invalid tokens", () => {
    expect(contextFromMentions([])).toEqual({});
    expect(contextFromMentions(null)).toEqual({});
    expect(contextFromMentions([{ kind: "other", ref: "x" }])).toEqual({});
  });
});

describe("mentionChipHTML", () => {
  test("renders resolved card chip", () => {
    const index = new Map([
      ["386573dd-1111-2222-3333-444455556666", { title: "Fix bug", position: "build / doing", closed: false }],
    ]);
    const html = mentionChipHTML("card", "386573dd", index);
    expect(html).toContain('href="#card/386573dd-1111-2222-3333-444455556666"');
    expect(html).toContain("Fix bug");
    expect(html).toContain("mention-chip card");
    expect(html).toContain("lucide-sticky-note");
  });

  test("renders unresolved card chip falling back to ref", () => {
    const html = mentionChipHTML("card", "unknown-ref", new Map());
    expect(html).toContain('href="#card/unknown-ref"');
    expect(html).toContain("unknown-ref");
  });

  test("renders file chip with path", () => {
    const html = mentionChipHTML("file", "ui/src/main.js");
    expect(html).toContain('class="mention-chip file"');
    expect(html).toContain('data-path="ui/src/main.js"');
    expect(html).toContain("ui/src/main.js");
    expect(html).toContain("lucide-file");
  });
});
