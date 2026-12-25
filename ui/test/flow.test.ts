import { describe, expect, test } from "bun:test";
import { labelWidth } from "../src/charts";
import { cycleInputs } from "../src/cycletime";
import { flowAnchor, flowLayout, flowModel, flowSVG } from "../src/flow";
import { reportInputs } from "../src/retries";

const HOUR = 3600000;
const DAY = 24 * HOUR;
const T0 = Date.UTC(2027, 0, 10);
const iso = (ms: number) => new Date(ms).toISOString();

const RANGE = { from: T0, to: T0 + 7 * DAY };
const PREV_RANGE = { from: T0 - 7 * DAY, to: T0 };

function trans(at: number, from: string, fromSub: string, to: string, sub: string) {
  return { kind: "transition", at: iso(at), from, from_sub_column: fromSub, to, sub_column: sub };
}

function currentReport() {
  return {
    columns: ["build", "review"],
    cards: [
      {
        id: "c1",
        title: "Current",
        estimate: "m",
        events: [
          trans(T0, "draft", "ready", "build", "ready"),
          trans(T0 + HOUR, "build", "ready", "build", "doing"),
          trans(T0 + 2 * HOUR, "build", "doing", "review", "ready"),
          trans(T0 + 5 * HOUR, "review", "ready", "closed", ""),
        ],
        runs: [
          {
            column: "build",
            step: "action",
            kind: "agent",
            attempt: 2,
            outcome: "stuck",
            started_at: iso(T0 + 30 * 60000),
          },
        ],
      },
    ],
  };
}

function previousReport() {
  const P0 = T0 - 3 * DAY;
  return {
    columns: ["build", "review"],
    cards: [
      {
        id: "p1",
        title: "Previous",
        estimate: "m",
        events: [
          trans(P0, "draft", "ready", "build", "ready"),
          trans(P0 + 4 * HOUR, "build", "ready", "review", "ready"),
          trans(P0 + 5 * HOUR, "review", "ready", "closed", ""),
        ],
      },
    ],
  };
}

const metrics = {
  retries: reportInputs(currentReport(), RANGE),
  cycle: cycleInputs(currentReport(), RANGE),
};
const previousMetrics = {
  retries: reportInputs(previousReport(), PREV_RANGE),
  cycle: cycleInputs(previousReport(), PREV_RANGE),
};

describe("flow model", () => {
  test("flowAnchor names the shared report anchor for a column", () => {
    expect(flowAnchor("build")).toBe("flow-col-build");
    expect(flowAnchor(null)).toBe("flow-col-");
  });

  test("normalises missing model input to a quiet empty model", () => {
    const empty = flowModel();
    expect(empty).toEqual({ nodes: [], forward: [], rework: [], finding: "no moves in this range", maxCount: 0 });
    const bare = flowModel({
      columns: ["build"],
      events: [{ kind: "transition", card: "c", at: iso(T0), to: "build" }],
    });
    expect(bare.nodes[0]).toMatchObject({
      id: "build",
      label: "Build",
      type: "coordinator",
      removed: false,
      entered: 0,
      medianMs: null,
      retryRate: 0,
      compare: null,
    });
    expect(bare.finding).toBe("no moves in this range");
  });

  test("counts forward transitions and ignores within-column sub-column moves", () => {
    const events = [
      { kind: "answer", card: "ignored", at: iso(T0) },
      { kind: "transition", card: "c1", at: iso(T0 + HOUR), from: "build", to: "build" },
      { kind: "transition", card: "c1", at: iso(T0 + 2 * HOUR), from: "build", to: "review" },
      { kind: "transition", card: "c2", at: iso(T0 + 3 * HOUR), from: "review", to: "release" },
      { kind: "transition", card: "c3", at: iso(T0 + 4 * HOUR), from: "review", to: "build" },
      { kind: "transition", card: "c4", at: iso(T0 + 5 * HOUR), from: "build", to: "review" },
      { kind: "transition", card: "c5", at: iso(T0 + 6 * HOUR), to: "build" },
      { kind: "transition", card: "c6", at: iso(T0 + 7 * HOUR), from: "build", to: "closed" },
    ];
    const model = flowModel({ columns: ["build", "review", "release"], events });
    expect(model.nodes.map((node) => node.id)).toEqual(["build", "review", "release"]);
    expect(model.forward).toEqual([
      { from: "build", to: "review", count: 2, share: 2 / 3 },
      { from: "review", to: "release", count: 1, share: 1 / 3 },
    ]);
    expect(model.rework).toEqual([]);
    expect(model.maxCount).toBe(2);
    expect(model.finding).toContain("Build → Review is the heaviest forward edge");
    expect(model.finding).toContain("Build has the highest retry rate");
  });

  test("counts rework events once and does not also count their transition as forward", () => {
    const events = [
      { kind: "transition", card: "c1", seq: 4, at: iso(T0 + HOUR), from: "build", to: "review" },
      { kind: "rework", card: "c1", seq: 4, at: iso(T0 + HOUR), from: "build", to: "review" },
      { kind: "rework", card: "c2", at: iso(T0 + 2 * HOUR), from: "review", to: "build" },
      { kind: "rework", card: "c2", at: iso(T0 + 2 * HOUR), from: "review", to: "build" },
      { kind: "transition", card: "c3", at: iso(T0 + 3 * HOUR), from: "build", to: "review" },
      { kind: "transition", card: "c4", at: iso(T0 + 4 * HOUR), from: "review", to: "build" },
      { kind: "rework", card: "c4", at: iso(T0 + 4 * HOUR), from: "review", to: "build" },
    ];
    const model = flowModel({ columns: ["build", "review"], events });
    expect(model.forward).toEqual([{ from: "build", to: "review", count: 1, share: 1 }]);
    expect(model.rework).toEqual([
      { from: "build", to: "review", count: 1, share: 1 / 4 },
      { from: "review", to: "build", count: 3, share: 3 / 4 },
    ]);
    expect(model.maxCount).toBe(1);
    expect(model.finding).toContain("Review → Build is the busiest rework pair");
  });

  test("appends removed columns with in-range events faded and omits silent ones", () => {
    const columns: any[] = [
      { id: "build", action: { type: "agent" } },
      "triage",
      { id: "review" },
      { id: "legacy", label: "Legacy", action: "human", removed: true },
      { id: "old", title: "Old Lane", action: { type: "command" }, removed: true },
      { id: "nameless", removed: true },
      { id: "silent", label: "Silent", removed: true },
      "closed",
      null,
      7,
    ];
    const events = [
      { kind: "answer", card: "ignored", at: iso(T0) },
      { kind: "transition", card: "c1", at: iso(T0 + HOUR), from: "gone", to: "build" },
      { kind: "transition", card: "c2", at: iso(T0 + 2 * HOUR), from: "build", to: "legacy" },
      { kind: "transition", card: "c3", at: iso(T0 + 3 * HOUR), from: "old", to: "build" },
      { kind: "transition", card: "c4", at: iso(T0 + 4 * HOUR), from: "review", to: "nameless" },
      { kind: "transition", card: "c5", at: iso(T0 + 5 * HOUR), from: "build", to: "closed" },
    ];
    const model = flowModel({ columns, events });
    expect(model.nodes.map((node) => node.id)).toEqual(["build", "triage", "review", "gone", "legacy", "old", "nameless"]);
    const byId = Object.fromEntries(model.nodes.map((node) => [node.id, node]));
    expect(byId.build).toMatchObject({ label: "Build", type: "agent", removed: false });
    expect(byId.triage).toMatchObject({ label: "Triage", type: "coordinator", removed: false });
    expect(byId.review).toMatchObject({ label: "Review", type: "coordinator", removed: false });
    expect(byId.legacy).toMatchObject({ label: "Legacy", type: "human", removed: true });
    expect(byId.old).toMatchObject({ label: "Old Lane", type: "command", removed: true });
    expect(byId.nameless).toMatchObject({ label: "Coordinator", type: "coordinator", removed: true });
    expect(byId.gone).toMatchObject({ label: "Coordinator", type: "coordinator", removed: true });
    expect(byId.silent).toBeUndefined();
    expect(byId.closed).toBeUndefined();
  });

  test("a removed column known only from events is drawn faded with a coordinator mark", () => {
    const model = flowModel({
      columns: [{ id: "build", action: { type: "agent" } }],
      events: [
        { kind: "transition", card: "c1", at: iso(T0), from: "legacy", to: "build" },
        { kind: "rework", card: "c2", at: iso(T0 + HOUR), from: "build", to: "legacy" },
      ],
    });
    expect(model.nodes.map((node) => node.id)).toEqual(["build", "legacy"]);
    expect(model.nodes[1]).toEqual({
      id: "legacy",
      label: "Coordinator",
      type: "coordinator",
      removed: true,
      retryRate: 0,
      entered: 0,
      medianMs: null,
      compare: null,
    });
  });

  test("draws draft and stranded only when events enter them", () => {
    const leaving = flowModel({
      columns: ["build", "review", "draft", "stranded"],
      events: [{ kind: "transition", card: "c1", at: iso(T0 + HOUR), from: "draft", to: "build" }],
    });
    expect(leaving.nodes.map((node) => node.id)).toEqual(["build", "review"]);

    const entered = flowModel({
      columns: ["build", "review"],
      events: [
        { kind: "transition", card: "c1", at: iso(T0 + HOUR), from: "build", to: "stranded" },
        { kind: "transition", card: "c2", at: iso(T0 + 2 * HOUR), from: "build", to: "draft" },
      ],
    });
    expect(entered.nodes.map((node) => node.id)).toEqual(["draft", "build", "review", "stranded"]);
    const draft = entered.nodes.find((node) => node.id === "draft")!;
    const stranded = entered.nodes.find((node) => node.id === "stranded")!;
    expect(draft).toMatchObject({ label: "Draft", type: "coordinator", removed: false });
    expect(stranded).toMatchObject({ label: "Stranded", type: "coordinator", removed: false });
  });

  test("takes entered, median and retry rate from the cycle-time and retries modules", () => {
    const model = flowModel({ columns: ["build", "review"], events: [], metrics });
    const byId = Object.fromEntries(model.nodes.map((node) => [node.id, node]));
    expect(byId.build).toMatchObject({ entered: 1, medianMs: 2 * HOUR, retryRate: 1, compare: null });
    expect(byId.review).toMatchObject({ entered: 1, medianMs: 3 * HOUR, retryRate: 0, compare: null });
  });

  test("pairs node metrics with the compare range into moss and rust deltas", () => {
    const model = flowModel({ columns: ["build", "review"], events: [], metrics, compare: previousMetrics });
    const byId = Object.fromEntries(model.nodes.map((node) => [node.id, node]));
    expect(byId.build.compare).toEqual({
      entered: { before: 1, delta: 0, tone: "neutral" },
      medianMs: { before: 4 * HOUR, delta: -2 * HOUR, tone: "moss" },
      retryRate: { before: 0, delta: 1, tone: "rust" },
    });
    expect(byId.review.compare).toEqual({
      entered: { before: 1, delta: 0, tone: "neutral" },
      medianMs: { before: HOUR, delta: 2 * HOUR, tone: "rust" },
      retryRate: { before: 0, delta: 0, tone: "neutral" },
    });

    const emptyCompare = {
      retries: reportInputs({ columns: ["build", "review"], cards: [] }, PREV_RANGE),
      cycle: cycleInputs({ columns: ["build", "review"], cards: [] }, PREV_RANGE),
    };
    const missing = flowModel({ columns: ["build"], events: [], metrics, compare: emptyCompare });
    expect(missing.nodes[0].compare).toEqual({
      entered: { before: 0, delta: 1, tone: "moss" },
      medianMs: { before: null, delta: null, tone: "neutral" },
      retryRate: { before: 0, delta: 1, tone: "rust" },
    });
  });

  test("lays nodes out evenly on one baseline", () => {
    const model = flowModel({ columns: ["build", "review", "release"], events: [] });
    const layout = flowLayout(model, 600);
    expect(layout.width).toBe(600);
    expect(layout.nodes).toHaveLength(3);
    expect(new Set(layout.nodes.map((node) => node.y)).size).toBe(1);
    expect(new Set(layout.nodes.map((node) => node.height))).toEqual(new Set([84]));
    expect(new Set(layout.nodes.map((node) => node.width)).size).toBe(1);
    expect(layout.nodes[0].x).toBeLessThan(layout.nodes[1].x);
    expect(layout.nodes[1].x).toBeLessThan(layout.nodes[2].x);
    expect(layout.nodes[0].x).toBeGreaterThanOrEqual(18);

    const empty = flowLayout(flowModel(), 0);
    expect(empty.width).toBe(640);
    expect(empty.nodeWidth).toBe(0);
    expect(empty.nodes).toEqual([]);
    expect(empty.order).toEqual([]);
  });

  test("flow layout wraps long node names inside the well at 480, 960 and 1280", () => {
    const columns = ["build", "review", "release", "deploy", "observe"].map((id) => ({
      id,
      label: "Waiting for human review",
      action: { type: "agent" },
    }));
    const model = flowModel({
      columns,
      events: [{ kind: "transition", card: "c1", at: iso(T0 + HOUR), from: "build", to: "review" }],
    });
    const layouts = [480, 960, 1280].map((width) => ({ width, layout: flowLayout(model, width) }));
    for (const { width, layout } of layouts) {
      expect(layout.width).toBe(width);
      expect(layout.nodeHeight).toBeGreaterThan(84);
      expect(layout.height).toBe(layout.baseline + layout.nodeHeight + 16);
      for (const node of layout.nodes) {
        expect(node.labelLines.length).toBeGreaterThan(1);
        expect(node.lines).toBe(node.labelLines);
        expect(node.labelLines.join("").replace(/\s/g, "")).toBe("Waitingforhumanreview");
        const maxWidth = Math.max(labelWidth("M"), node.width - 36);
        for (const line of node.labelLines) {
          expect(labelWidth(line)).toBeLessThanOrEqual(maxWidth);
        }
        expect(node.height).toBe(layout.nodeHeight);
      }
      const svg = flowSVG(model, width);
      expect(svg).toContain(`viewBox="0 0 ${width} `);
      expect(svg).toContain('data-chart-measure="flow"');
      expect(svg).toContain("<tspan x=");
    }
    const narrow = layouts[0].layout;
    const wide = layouts[2].layout;
    expect(narrow.nodes[0].labelLines.length).toBeGreaterThan(wide.nodes[0].labelLines.length);
    expect(narrow.nodes[0].width).toBeLessThan(wide.nodes[0].width);
    expect(flowSVG(model)).toContain('viewBox="0 0 640 ');
    expect(flowSVG(model, { width: 960 })).toContain('viewBox="0 0 960 ');
    expect(flowSVG(model, { width: 0 })).toContain('viewBox="0 0 640 ');
    expect(flowSVG(model, null)).toContain('viewBox="0 0 640 ');
    expect(flowSVG(model, 0)).toContain('viewBox="0 0 640 ');
    expect(flowSVG({ nodes: [], forward: [], rework: [], finding: "no moves in this range", maxCount: 0 }, 480)).toContain('viewBox="0 0 480 16"');
  });

  test("ribbon width is proportional to count with a minimum visible width", () => {
    const events: any[] = [];
    for (let i = 0; i < 10; i++) {
      events.push({ kind: "transition", card: `c${i}`, seq: i, at: iso(T0 + i), from: "build", to: "review" });
    }
    events.push({ kind: "transition", card: "small", seq: 99, at: iso(T0 + 99), from: "review", to: "release" });
    const model = flowModel({ columns: ["build", "review", "release"], events });
    const layout = flowLayout(model);
    expect(layout.ribbons).toHaveLength(2);
    const big = layout.ribbons.find((ribbon) => ribbon.from === "build")!;
    const small = layout.ribbons.find((ribbon) => ribbon.from === "review")!;
    expect(big.width).toBe(16);
    expect(small.width).toBe(2);
    expect(big.width).toBeGreaterThan(small.width);
    expect(big.d.startsWith("M ")).toBe(true);
    expect(big.d.endsWith("Z")).toBe(true);
    expect(layout.order.slice(0, 2)).toEqual(layout.ribbons);
  });

  test("rework arcs sit above forward ribbons in rust with distinct curvature per pair", () => {
    const events = [
      { kind: "transition", card: "c1", seq: 1, at: iso(T0), from: "build", to: "review" },
      { kind: "rework", card: "c2", seq: 2, at: iso(T0 + HOUR), from: "review", to: "build" },
      { kind: "rework", card: "c3", seq: 3, at: iso(T0 + 2 * HOUR), from: "build", to: "review" },
      { kind: "rework", card: "c4", seq: 4, at: iso(T0 + 3 * HOUR), from: "build", to: "release" },
    ];
    const model = flowModel({ columns: ["build", "review", "release"], events });
    const layout = flowLayout(model, 500);
    expect(layout.arcs.map((arc) => `${arc.from}->${arc.to}`)).toEqual(["build->review", "build->release", "review->build"]);
    expect(layout.order).toEqual([...layout.ribbons, ...layout.arcs]);
    expect(new Set(layout.arcs.map((arc) => arc.controlY)).size).toBe(3);
    for (const arc of layout.arcs) {
      expect(arc.controlY).toBeLessThan(layout.baseline);
      expect(arc.curvature).toBe(arc.rise);
      expect(arc.d.startsWith("M ")).toBe(true);
    }
    const svg = flowSVG(model);
    expect(svg.lastIndexOf('class="flow-ribbon"')).toBeLessThan(svg.indexOf('class="flow-rework"'));
    expect(svg.match(/class="flow-rework"[^>]*stroke="var\(--rust\)"/g)).toHaveLength(3);
  });

  test("node marks reuse column.js icons and display names", () => {
    const model = flowModel({
      columns: [
        { id: "build", action: { type: "agent" } },
        { id: "review", action: "human" },
        { id: "release", action: { type: "command" } },
        { id: "triage" },
      ],
      events: [{ kind: "transition", card: "c1", at: iso(T0), from: "build", to: "review" }],
    });
    const svg = flowSVG(model);
    expect(svg).toContain("lucide-sparkles");
    expect(svg).toContain("lucide-hand");
    expect(svg).toContain("lucide-terminal");
    expect(svg).toContain("lucide-circle-dot");
    for (const label of ["Build", "Review", "Release", "Triage"]) expect(svg).toContain(`>${label}</text>`);
    expect(svg).toContain('id="flow-col-build"');
    expect(svg).toContain('data-flow-col="build"');
  });

  test("ribbon tooltip names count and share", () => {
    const model = flowModel({
      columns: ["build", "review", "release"],
      events: [
        { kind: "transition", card: "c1", seq: 1, at: iso(T0), from: "build", to: "review" },
        { kind: "transition", card: "c2", seq: 2, at: iso(T0 + 1), from: "build", to: "review" },
        { kind: "transition", card: "c3", seq: 3, at: iso(T0 + 2), from: "review", to: "release" },
      ],
    });
    const svg = flowSVG(model);
    expect(svg).toContain("<title>build → review: 2 (67%)</title>");
    expect(svg).toContain("<title>review → release: 1 (33%)</title>");
  });

  test("emits a finding aria-label and a table view of every edge", () => {
    const model = flowModel({
      columns: ["build", "review", "release"],
      events: [
        { kind: "transition", card: "c1", seq: 1, at: iso(T0), from: "build", to: "review" },
        { kind: "transition", card: "c2", seq: 2, at: iso(T0 + 1), from: "build", to: "review" },
        { kind: "transition", card: "c3", seq: 3, at: iso(T0 + 2), from: "review", to: "release" },
        { kind: "rework", card: "c4", seq: 4, at: iso(T0 + 3), from: "review", to: "build" },
      ],
    });
    const svg = flowSVG(model);
    expect(svg).toContain(`aria-label="${model.finding}"`);
    expect(svg).toContain('<details class="flow-table">');
    expect(svg).toContain('<caption>Board flow edges</caption>');
    expect(svg).toContain("<td>forward</td><td>Build</td><td>Review</td><td>2</td><td>67%</td>");
    expect(svg).toContain("<td>rework</td><td>Review</td><td>Build</td><td>1</td><td>100%</td>");
    expect(svg).toContain("<td>total</td><td></td><td></td><td>4</td><td></td>");
  });

  test("no #hex appears in the flow SVG", () => {
    const model = flowModel({
      columns: [{ id: "build", action: { type: "agent" } }, { id: "review", action: "human" }],
      events: [
        { kind: "transition", card: "c1", seq: 1, at: iso(T0), from: "build", to: "review" },
        { kind: "rework", card: "c2", seq: 2, at: iso(T0 + 1), from: "review", to: "build" },
      ],
    });
    const svg = flowSVG(model);
    expect(svg).not.toMatch(/#[0-9a-f]{3,8}\b/i);
    expect(svg).toContain("var(--chart-pine-1)");
  });

  test("draws compare deltas with moss and rust marks and fades removed nodes", () => {
    const current = flowModel({
      columns: [
        { id: "build", action: { type: "agent" } },
        { id: "review", action: { type: "agent" } },
        { id: "legacy", label: "Legacy", removed: true },
      ],
      events: [
        { kind: "transition", card: "c1", seq: 1, at: iso(T0), from: "build", to: "review" },
        { kind: "transition", card: "c2", seq: 2, at: iso(T0 + 1), from: "build", to: "legacy" },
      ],
      metrics,
      compare: previousMetrics,
    });
    const svg = flowSVG(current);
    expect(svg).toContain('class="flow-delta moss"');
    expect(svg).toContain('class="flow-delta rust"');
    expect(svg).toContain("flow-node-removed");
    expect(svg).toContain("med —");
  });

  test("renders a quiet empty state with a finding label for a range with no moves", () => {
    const model = flowModel({ columns: ["build", "review"], events: [] });
    const svg = flowSVG(model);
    expect(svg).toContain('class="flow flow-empty"');
    expect(svg).toContain('role="img" aria-label="no moves in this range"');
    expect(svg).toContain('class="chart-empty"');
    expect(svg).not.toContain("flow-table");
  });

})
