import { describe, expect, test } from "bun:test";
import { anchors, overlayRect, threadEdges, threadPath, threadsSVG } from "../src/threads";

const A = "aaaaaaaa-1111-2222-3333-444444444444";
const B = "bbbbbbbb-1111-2222-3333-444444444444";
const C = "cccccccc-1111-2222-3333-444444444444";
const D = "dddddddd-1111-2222-3333-444444444444";
const short = (id: string) => id.slice(0, 8);

const ref = (over: Record<string, unknown> = {}) => ({
  id: C,
  title: "Child",
  priority: "normal",
  revision: 1,
  fields: {},
  facts: {},
  ...over,
});

const depBoard = () => ({
  draft: [ref({ id: "eeeeeeee-1111-2222-3333-444444444444", title: "Draft card" })],
  entry: "deps",
  columns: [
    {
      id: "deps",
      action: "agent",
      wip: null,
      gates: [],
      publish: "keep",
      full: false,
      ready: [],
      doing: [ref({ id: C, title: "Child", depends_on: [short(A), B, "ffffffff", short(A), "ffffffff"] })],
      done: [],
      published: [],
    },
    {
      id: "build",
      action: "agent",
      wip: null,
      gates: [],
      publish: "keep",
      full: false,
      ready: [ref({ id: B, title: "Open dep", depends_on: [A] })],
      doing: [],
      done: [],
      published: [],
    },
    {
      id: "review",
      action: "human",
      wip: null,
      gates: [],
      publish: "keep",
      full: false,
      ready: [ref({ id: D, title: "Grandchild", depends_on: [C, C] })],
      doing: [],
      done: [],
      published: [],
    },
  ],
  closed: [ref({ id: A, title: "Done dep" })],
  stranded: [],
});

describe("threadEdges", () => {
  test("depends edges carry closed state and resolved titles", () => {
    const edges = threadEdges(depBoard(), C);
    const depends = edges.filter((e) => e.kind === "depends");
    expect(depends).toEqual([
      { kind: "depends", ref: short(A), id: A, title: "Done dep · closed", satisfied: true },
      { kind: "depends", ref: B, id: B, title: "Open dep · build / ready", satisfied: false },
      { kind: "depends", ref: "ffffffff", id: null, title: "unknown ffffffff", satisfied: false },
    ]);
  });

  test("duplicate declared refs dedupe by resolved id and by unresolved ref", () => {
    const board = depBoard();
    const focus = board.columns[0].doing[0];
    focus.depends_on = [short(A), A, "ffffffff", "ffffffff", short(B)];
    const edges = threadEdges(board, C).filter((e) => e.kind === "depends");
    expect(edges.map((e) => e.id ?? e.ref)).toEqual([A, "ffffffff", B]);
  });

  test("blocks edges list every dependent and derive satisfied from the focus card", () => {
    const board = depBoard();
    const openFocus = threadEdges(board, C).filter((e) => e.kind === "blocks");
    expect(openFocus).toEqual([
      { kind: "blocks", ref: D, id: D, title: "Grandchild · review / ready", satisfied: false },
    ]);

    const closedFocus = threadEdges(board, A).filter((e) => e.kind === "blocks");
    expect(closedFocus.map((e) => e.id)).toEqual([C, B]);
    expect(closedFocus.every((e) => e.satisfied)).toBe(true);
    expect(closedFocus[0]).toEqual({
      kind: "blocks",
      ref: C,
      id: C,
      title: "Child · deps / doing",
      satisfied: true,
    });
  });

  test("a unique prefix resolves and an ambiguous prefix stays unresolved", () => {
    const one = "abcdef01-0000-0000-0000-000000000001";
    const two = "abcdef01-0000-0000-0000-000000000002";
    const board = {
      draft: [],
      columns: [
        {
          id: "deps",
          ready: [ref({ id: one, title: "One" })],
          doing: [
            ref({ id: two, title: "Two", depends_on: ["abcdef01"] }),
            ref({ id: C, title: "Child", depends_on: ["aaaa0000"] }),
          ],
          done: [],
          published: [],
        },
      ],
      closed: [],
      stranded: [],
    };
    const ambiguous = threadEdges(board, two).filter((e) => e.kind === "depends");
    expect(ambiguous).toEqual([
      { kind: "depends", ref: "abcdef01", id: null, title: "unknown abcdef01", satisfied: false },
    ]);
    const uniqueBoard = depBoard();
    uniqueBoard.columns[0].doing[0].depends_on = ["bbbbbbbb"];
    expect(threadEdges(uniqueBoard, C).map((e) => e.id)).toEqual([B, D]);
  });

  test("walks holding columns for the focus card and returns [] when it is absent", () => {
    const board = depBoard();
    const draft = "eeeeeeee-1111-2222-3333-444444444444";
    expect(threadEdges(board, draft)).toEqual([]);
    expect(threadEdges(board, A).some((e) => e.kind === "blocks")).toBe(true);
    expect(threadEdges(board, "zzzzzzzz")).toEqual([]);
    expect(threadEdges({}, C)).toEqual([]);
  });
});

describe("overlayRect", () => {
  test("adds the scroll offset to a viewport rect", () => {
    expect(
      overlayRect({ left: 558, top: 506, width: 296, height: 44 }, { left: 0, top: 0 }, { left: 700, top: 400 }),
    ).toEqual({ left: 1258, top: 906, width: 296, height: 44 });
  });

  test("zero scroll is the origin-relative position", () => {
    expect(
      overlayRect({ left: 100, top: 80, width: 10, height: 20 }, { left: 0, top: 44 }, { left: 0, top: 0 }),
    ).toEqual({ left: 100, top: 36, width: 10, height: 20 });
  });

  test("preserves width and height", () => {
    const r = { left: 558, top: 506, width: 296, height: 44 };
    const out = overlayRect(r, { left: 0, top: 0 }, { left: 700, top: 400 });
    expect(out.width).toBe(296);
    expect(out.height).toBe(44);
  });
});

describe("anchors", () => {
  const left = { left: 0, top: 0, width: 100, height: 40 };
  const right = { left: 200, top: 20, width: 100, height: 40 };
  const below = { left: 20, top: 200, width: 100, height: 40 };

  test("side-by-side cards connect their facing vertical edges in both orders", () => {
    expect(anchors(left, right)).toEqual([{ x: 100, y: 20 }, { x: 200, y: 40 }]);
    expect(anchors(right, left)).toEqual([{ x: 200, y: 40 }, { x: 100, y: 20 }]);
  });

  test("stacked cards connect their facing horizontal edges in both orders", () => {
    expect(anchors(left, below)).toEqual([{ x: 50, y: 40 }, { x: 70, y: 200 }]);
    expect(anchors(below, left)).toEqual([{ x: 70, y: 200 }, { x: 50, y: 40 }]);
  });
});

describe("threadPath", () => {
  test("clamps the control offset at 24px, 80px and in between without NaN", () => {
    expect(threadPath({ x: 0, y: 10 }, { x: 20, y: 30 })).toBe("M 0 10 C 24 10 -4 30 20 30");
    expect(threadPath({ x: 0, y: 10 }, { x: 400, y: 30 })).toBe("M 0 10 C 80 10 320 30 400 30");
    expect(threadPath({ x: 0, y: 10 }, { x: 100, y: 30 })).toBe("M 0 10 C 50 10 50 30 100 30");
    expect(threadPath({ x: 100, y: 10 }, { x: 0, y: 30 })).toBe("M 100 10 C 50 10 50 30 0 30");
    expect(threadPath({ x: 0, y: 0 }, { x: 0, y: 40 })).not.toContain("NaN");
  });
});

describe("threadsSVG", () => {
  const focus = { left: 0, top: 0, width: 100, height: 40 };
  const target = { left: 100, top: 0, width: 100, height: 40 };
  const rects = new Map([[A, target]]);

  test("visible edges render as pine or ochre threads", () => {
    const edges = [
      { kind: "depends", ref: A, id: A, title: "Done · closed", satisfied: true },
      { kind: "depends", ref: B, id: B, title: "Open · build", satisfied: false },
    ];
    const svg = threadsSVG(edges, focus, rects);
    expect(svg).toContain(`<path class="thread pine" d="M 100 20 C 124 20 76 20 100 20"/>`);
    expect(svg).toContain(`<g class="endcap ochre">`);
    expect(svg).toContain(`<title>Open · build</title>`);
  });

  test("an unresolved edge and an off-screen resolved edge both become end-caps", () => {
    const edges = [
      { kind: "depends", ref: A, id: A, title: "Done · closed", satisfied: true },
      { kind: "depends", ref: B, id: B, title: "Open · build", satisfied: false },
      { kind: "depends", ref: "ffffffff", id: null, title: "unknown ffffffff", satisfied: false },
    ];
    const svg = threadsSVG(edges, focus, rects);
    expect(svg).toContain(`class="thread pine"`);
    expect(svg).not.toContain(`class="thread ochre"`);
    expect(svg).toContain(`<g class="endcap ochre"><title>Open · build</title><path d="M 100 16 L 112 16"/><circle cx="112" cy="16" r="2.5"/></g>`);
    expect(svg).toContain(`<g class="endcap ochre"><title>unknown ffffffff</title><path d="M 100 24 L 112 24"/><circle cx="112" cy="24" r="2.5"/></g>`);
  });

  test("end-caps stack 8px apart centred on the focus card's vertical midpoint", () => {
    const edges = [
      { kind: "depends", ref: "a", id: null, title: "one", satisfied: true },
      { kind: "depends", ref: "b", id: null, title: "two", satisfied: true },
      { kind: "depends", ref: "c", id: null, title: "three", satisfied: true },
      { kind: "depends", ref: "d", id: null, title: "four", satisfied: false },
    ];
    const svg = threadsSVG(edges, focus, new Map());
    const ys = [...svg.matchAll(/<path d="M 100 ([-\d.]+) L 112/g)].map((m) => Number(m[1]));
    expect(ys).toEqual([8, 16, 24, 32]);
    expect(ys.reduce((a, b) => a + b, 0) / ys.length).toBe(20);
  });

  test("a hostile title is escaped, never markup", () => {
    const edges = [{ kind: "depends", ref: "x", id: null, title: `<img src=x onerror=alert(1)>`, satisfied: false }];
    const svg = threadsSVG(edges, focus, new Map());
    expect(svg).not.toContain("<img");
    expect(svg).toContain("&lt;img src=x onerror=alert(1)&gt;");
  });

  test("no edges renders the empty string", () => {
    expect(threadsSVG([], focus, rects)).toBe("");
  });
});
