import { describe, expect, test } from "bun:test";
import { linkifyCardIds } from "../src/links.js";

describe("linkifyCardIds", () => {
  const index = new Map([
    [
      "386573dd-aaaa-bbbb-cccc-000000000001",
      { title: "First card", position: "build / doing", closed: false },
    ],
    [
      "99999999-1111-2222-3333-444455556666",
      { title: "Second card", position: "plan", closed: false },
    ],
    [
      "99999999-2222-2222-3333-444455556666",
      { title: "Ambiguous card", position: "plan", closed: false },
    ],
  ]);

  test("linkifies full GUID that matches uniquely", () => {
    const input = "Check card 386573dd-aaaa-bbbb-cccc-000000000001 please";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Check card [386573dd-aaaa-bbbb-cccc-000000000001](#card/386573dd-aaaa-bbbb-cccc-000000000001) please");
  });

  test("linkifies unique >=8-char prefix", () => {
    const input = "Working on 386573dd now";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Working on [386573dd](#card/386573dd-aaaa-bbbb-cccc-000000000001) now");
  });

  test("leaves ambiguous prefix untouched", () => {
    const input = "Card 99999999 is ambiguous";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Card 99999999 is ambiguous");
  });

  test("leaves non-existent card prefix untouched", () => {
    const input = "Card deadbeef is not in the index";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Card deadbeef is not in the index");
  });

  test("leaves tokens shorter than 8 chars untouched", () => {
    const input = "Card 386573 is too short";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Card 386573 is too short");
  });

  test("skips tokens inside inline code spans", () => {
    const input = "Run `git checkout 386573dd` or check 386573dd";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("Run `git checkout 386573dd` or check [386573dd](#card/386573dd-aaaa-bbbb-cccc-000000000001)");
  });

  test("skips tokens inside fenced code blocks", () => {
    const input = "```sh\n386573dd\n```\nAnd outside: 386573dd";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("```sh\n386573dd\n```\nAnd outside: [386573dd](#card/386573dd-aaaa-bbbb-cccc-000000000001)");
  });

  test("skips tokens inside URLs and markdown links", () => {
    const input = "See https://example.com/386573dd or [link](http://x.com/386573dd) and 386573dd";
    const res = linkifyCardIds(input, index);
    expect(res).toBe("See https://example.com/386573dd or [link](http://x.com/386573dd) and [386573dd](#card/386573dd-aaaa-bbbb-cccc-000000000001)");
  });

  test("handles empty and hostile inputs safely", () => {
    expect(linkifyCardIds("", index)).toBe("");
    expect(linkifyCardIds(null, index)).toBe("");
    expect(linkifyCardIds("<script>alert(1)</script>", index)).toBe("<script>alert(1)</script>");
  });
});
