import { describe, expect, test } from "bun:test";
import { closedBodyHTML, closedCount, closedRows, closedShellHTML } from "../src/closed";

const A = "aaaaaaaa-1111-2222-3333-444444444444";
const B = "bbbbbbbb-1111-2222-3333-444444444444";
const C = "cccccccc-1111-2222-3333-444444444444";

const card = (over: Record<string, unknown> = {}) => ({
  id: A,
  title: "Alpha card",
  priority: "normal",
  failed: false,
  ...over,
});

describe("closedCount", () => {
  test("counts the closed list and tolerates an empty or missing board", () => {
    expect(closedCount({ closed: [card(), card({ id: B })] })).toBe(2);
    expect(closedCount({ closed: [] })).toBe(0);
    expect(closedCount({})).toBe(0);
    expect(closedCount(undefined)).toBe(0);
  });
});

describe("closedRows", () => {
  test("a blank query keeps board order", () => {
    const cards = [card({ id: C, title: "Third" }), card({ id: A, title: "First" }), card({ id: B, title: "Second" })];
    expect(closedRows(cards, "").map((c) => c.id)).toEqual([C, A, B]);
    expect(closedRows(cards, "   ").map((c) => c.id)).toEqual([C, A, B]);
    expect(closedRows(undefined, "").length).toBe(0);
  });

  test("title prefix beats title substring beats id, and equal tiers keep board order", () => {
    const cards = [
      card({ id: C, title: "Other thing", failed: true }),
      card({ id: B, title: "Fix the bug" }),
      card({ id: A, title: "A bug fix" }),
      card({ id: "bug00000-first", title: "Unrelated" }),
      card({ id: "11111111-bug0", title: "Another unrelated" }),
    ];
    const got = closedRows(cards, "  BUG ");
    expect(got.map((c) => c.id)).toEqual([B, A, "bug00000-first", "11111111-bug0"]);
    expect(closedRows(cards, "zzz")).toEqual([]);
  });

  test("a short-id prefix matches through cardRank like the palette", () => {
    const cards = [card({ id: A, title: "Alpha" }), card({ id: B, title: "Beta" })];
    expect(closedRows(cards, "bbbbbbbb").map((c) => c.id)).toEqual([B]);
  });
});

describe("closedShellHTML", () => {
  test("carries one filter input and one body", () => {
    const html = closedShellHTML();
    expect(html.match(/class="closed-filter-input"/g)?.length).toBe(1);
    expect(html.match(/class="closed-body"/g)?.length).toBe(1);
    expect(html).toContain(`type="search"`);
  });
});

describe("closedBodyHTML", () => {
  test("an empty board says No closed cards and a non-matching filter says No matches", () => {
    expect(closedBodyHTML()).toBe(`<div class="empty">No closed cards</div>`);
    expect(closedBodyHTML({ cards: [] })).toBe(`<div class="empty">No closed cards</div>`);
    expect(closedBodyHTML({ cards: [card()], query: "zzz" })).toBe(`<div class="empty">No matches</div>`);
  });

  test("rows reuse cardHTML with the closed face and carry selected and state classes", () => {
    const failed = card({ id: B, title: "Broken", failed: true });
    const positions = new Map<string, string>();
    const html = closedBodyHTML({ cards: [card(), failed], selected: B, positions, now: 1 });
    expect(html).toContain(`data-id="${A}"`);
    expect(html).toContain(`data-id="${B}"`);
    expect(html).toContain(`class="card face-compact"`);
    expect(html).toContain(`class="card face-failed failed sel"`);
    expect(html).toContain(`data-id="${A}"`);
    expect(positions.get(A)).toBe("closed");
    expect(positions.get(B)).toBe("closed");
  });

  test("closed faces pass the current board to family chips", () => {
    const parent = { id: A, title: "Parent on review", board: "build", column: "build", sub_column: "ready" };
    const child = { id: B, title: "Closed child", board: "review", column: "closed" };
    const html = closedBodyHTML({ cards: [card({ parent, children: [child] })], board: "build" });
    expect(html).toContain(`data-kind="parent"`);
    expect(html).toContain(`<small>build / ready</small>`);
    expect(html).toContain(`data-kind="child"`);
    expect(html).toContain(`<small>review · closed</small>`);
    expect(html).toContain(`class="card face-compact"`);
  });

  test("defaults positions when omitted so the body renders without options", () => {
    const html = closedBodyHTML({ cards: [card({ id: C, title: "Only" })] });
    expect(html).toContain(`data-id="${C}"`);
    expect(html).toContain(`class="card face-compact"`);
  });
});
