import { describe, expect, test } from "bun:test";
import {
  COMPARE_DASH,
  COMPARE_OPACITY,
  THIN_SPACE,
  axisHTML,
  bandScale,
  bars,
  chartFrame,
  crossesYear,
  crosshairHTML,
  directLabels,
  emptyHTML,
  estimateColour,
  formatCount,
  formatDate,
  formatDuration,
  formatPercent,
  gridHTML,
  headlineHTML,
  horizontalStackedBars,
  labelWidth,
  legendHTML,
  linearScale,
  lineSeries,
  markerLabelFits,
  markers,
  monotonePath,
  niceTicks,
  outcomeColour,
  plotHTML,
  rangeControlHTML,
  referenceLine,
  scatter,
  sharedScale,
  stackedArea,
  stackedBars,
  stepPath,
  tableHTML,
  tooltipHTML,
  seriesColour,
  timeScale,
  wrapLabel,
} from "../src/charts";

describe("colour", () => {
  test("seriesColour steps the pine ramp for multiple agent columns", () => {
    expect(seriesColour("agent")).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 0, 2)).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 1, 2)).toBe("var(--chart-pine-4)");
    expect(seriesColour("agent", 0, 3)).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 1, 3)).toBe("var(--chart-pine-2)");
    expect(seriesColour("agent", 2, 3)).toBe("var(--chart-pine-4)");
    expect(seriesColour("agent", 0, 4)).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 1, 4)).toBe("var(--chart-pine-2)");
    expect(seriesColour("agent", 2, 4)).toBe("var(--chart-pine-3)");
    expect(seriesColour("agent", 3, 4)).toBe("var(--chart-pine-4)");
    expect(seriesColour("agent", 0, 6)).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 5, 6)).toBe("var(--chart-pine-4)");
    expect(seriesColour("agent", -2, 3)).toBe("var(--chart-pine-1)");
    expect(seriesColour("agent", 9, 3)).toBe("var(--chart-pine-4)");
  });

  test("seriesColour maps command to fjord human to ochre and coordinator to stone", () => {
    expect(seriesColour("command", 0, 3)).toBe("var(--chart-fjord-1)");
    expect(seriesColour("command", 2, 3)).toBe("var(--chart-fjord-4)");
    expect(seriesColour("human", 1, 2)).toBe("var(--chart-ochre-4)");
    expect(seriesColour("coordinator")).toBe("var(--muted)");
    expect(seriesColour("other", 2, 4)).toBe("var(--muted)");
  });

  test("outcomeColour distinguishes closed stuck gate failure rework and unavailable", () => {
    expect(outcomeColour("closed")).toBe("var(--moss)");
    expect(outcomeColour("passed")).toBe("var(--moss)");
    expect(outcomeColour("stuck")).toBe("var(--rust)");
    expect(outcomeColour("gate-failure")).toBe("var(--rust)");
    expect(outcomeColour("rework")).toBe("var(--rust)");
    expect(outcomeColour("unavailable")).toBe("var(--faint)");
    expect(outcomeColour("mystery")).toBe("var(--muted)");
    expect(outcomeColour("toString")).toBe("var(--muted)");
    expect(COMPARE_OPACITY).toBe(0.35);
    expect(COMPARE_DASH).toBe("4 3");
  });

  test("estimateColour maps sizes to chart tokens and unknown estimates to stone", () => {
    expect(estimateColour("s")).toBe("var(--chart-pine-3)");
    expect(estimateColour("m")).toBe("var(--chart-pine-1)");
    expect(estimateColour("l")).toBe("var(--chart-fjord-1)");
    expect(estimateColour(" M ")).toBe("var(--muted)");
    expect(estimateColour("xl")).toBe("var(--muted)");
    expect(estimateColour(null)).toBe("var(--muted)");
    expect(estimateColour(3)).toBe("var(--muted)");
    expect(estimateColour("toString")).toBe("var(--muted)");
  });
});

describe("formatters", () => {
  test("formatters humanise durations dates percentages and thousands without invalid text", () => {
    expect(THIN_SPACE).toBe("\u2009");
    expect(formatDuration(45)).toBe(`45${THIN_SPACE}s`);
    expect(formatDuration(2700)).toBe(`45${THIN_SPACE}min`);
    expect(formatDuration(21600)).toBe(`6${THIN_SPACE}h`);
    expect(formatDuration(276480)).toBe(`3.2${THIN_SPACE}d`);
    expect(formatDuration(0)).toBe(`0${THIN_SPACE}s`);
    expect(formatDuration(125)).toBe(`2.1${THIN_SPACE}min`);
    expect(formatDuration(36000)).toBe(`10${THIN_SPACE}h`);
    expect(formatDuration(864000)).toBe(`10${THIN_SPACE}d`);
    expect(formatDuration(5000000)).toBe(`58${THIN_SPACE}d`);
    expect(formatDuration(NaN)).toBe("—");
    expect(formatDuration(Infinity)).toBe("—");
    expect(formatDuration(-1)).toBe("—");
    expect(formatDuration("45")).toBe("—");

    expect(formatPercent(0.62)).toBe("62%");
    expect(formatPercent(0.052)).toBe("5.2%");
    expect(formatPercent(0)).toBe("0%");
    expect(formatPercent(0.1)).toBe("10%");
    expect(formatPercent(0.05)).toBe("5%");
    expect(formatPercent(NaN)).toBe("—");
    expect(formatPercent(Infinity)).toBe("—");
    expect(formatPercent(-0.1)).toBe("—");
    expect(formatPercent("0.5")).toBe("—");

    expect(formatCount(12345)).toBe(`12${THIN_SPACE}345`);
    expect(formatCount(1234.6)).toBe(`1${THIN_SPACE}235`);
    expect(formatCount(-12345)).toBe(`-12${THIN_SPACE}345`);
    expect(formatCount(0)).toBe("0");
    expect(formatCount(-0.2)).toBe("0");
    expect(formatCount(NaN)).toBe("—");
    expect(formatCount(Infinity)).toBe("—");
    expect(formatCount("42")).toBe("—");

    const rendered = [
      formatDuration(276480),
      formatDuration(Infinity),
      formatDate("2025-12-18T00:00:00Z"),
      formatDate("bad"),
      formatPercent(0.052),
      formatPercent(NaN),
      formatCount(12345),
      formatCount(Infinity),
    ].join(" ");
    expect(rendered).not.toMatch(/NaN|Infinity|undefined/);
  });

  test("formatDuration prints durations in days and hours and an em dash for no value", () => {
    expect(formatDuration(0)).toBe(`0${THIN_SPACE}s`);
    expect(formatDuration(2700)).toBe(`45${THIN_SPACE}min`);
    expect(formatDuration(21600)).toBe(`6${THIN_SPACE}h`);
    expect(formatDuration(276480)).toBe(`3.2${THIN_SPACE}d`);
    expect(formatDuration(NaN)).toBe("—");
    expect(formatDuration(-1)).toBe("—");
  });

  test("formatDate adds the year only when asked and crossesYear detects a year boundary", () => {
    const iso = "2025-12-18T12:00:00Z";
    expect(formatDate(iso)).toBe("18 Dec");
    expect(formatDate(iso, { year: true })).toBe("18 Dec 2025");
    expect(formatDate(new Date(iso))).toBe("18 Dec");
    expect(formatDate(Date.parse(iso))).toBe("18 Dec");
    expect(formatDate("not a date")).toBe("—");
    expect(formatDate(new Date("invalid"))).toBe("—");
    expect(formatDate(NaN)).toBe("—");
    expect(formatDate(1e20)).toBe("—");
    expect(formatDate({})).toBe("—");
    expect(formatDate("")).toBe("—");
    expect(crossesYear("2025-12-31", "2026-01-01")).toBe(true);
    expect(crossesYear("2025-01-01", "2025-12-31")).toBe(false);
    expect(crossesYear("bad", "2025-01-01")).toBe(false);
    expect(crossesYear("2025-01-01", "bad")).toBe(false);
  });
});

describe("scales", () => {
  test("niceTicks produces nice steps capped at four", () => {
    expect(niceTicks(0, 10)).toEqual([0, 5, 10]);
    expect(niceTicks(0, 100)).toEqual([0, 50, 100]);
    expect(niceTicks(2, 9)).toEqual([2, 4, 6, 8]);
    expect(niceTicks(0, 1)).toEqual([0, 0.5, 1]);
    expect(niceTicks(4.1, 4.1)).toEqual([4.1]);
    expect(niceTicks(0, 4.1)).toEqual([0, 2, 4]);
    expect(niceTicks(0, 8.1)).toEqual([0, 5]);
    expect(niceTicks(0, 20.5)).toEqual([0, 10, 20]);
    expect(niceTicks(0, 10, 2)).toEqual([0, 10]);
    expect(niceTicks(0, 10, 10)).toEqual([0, 5, 10]);
    expect(niceTicks(0, 10, NaN)).toEqual([0, 5, 10]);
    expect(niceTicks(0, 10, 1)).toEqual([0]);
    expect(niceTicks(0, 10, 0)).toEqual([0]);
    expect(niceTicks(2.1, 3.6, 2)).toEqual([2.1, 3.6]);
    expect(niceTicks(NaN, 10)).toEqual([]);
    expect(niceTicks(0, Infinity)).toEqual([]);
    expect(niceTicks("0", 10)).toEqual([]);
    expect(niceTicks(10, 0)).toEqual([]);
  });

  test("linearScale timeScale and bandScale map values and gaps", () => {
    const lin = linearScale([0, 10], [0, 100]);
    expect(lin.at(5)).toBe(50);
    expect(lin.ticks()).toEqual([0, 5, 10]);
    const reverse = linearScale([10, 0], [0, 100]);
    expect(reverse.at(5)).toBe(50);
    expect(reverse.ticks()).toEqual([]);

    const ts = timeScale(["2025-01-01T00:00:00Z", "2025-01-05T00:00:00Z"], [0, 400]);
    expect(ts.at("2025-01-03T00:00:00Z")).toBe(200);
    expect(ts.at(new Date("2025-01-02T00:00:00Z"))).toBe(100);
    expect(ts.at(Date.parse("2025-01-04T00:00:00Z"))).toBe(300);
    const timeTicks = ts.ticks();
    expect(timeTicks.length).toBeGreaterThan(0);
    expect(timeTicks.length).toBeLessThanOrEqual(4);
    for (const tick of timeTicks) {
      expect(ts.at(tick)).toBeGreaterThanOrEqual(0);
      expect(ts.at(tick)).toBeLessThanOrEqual(400);
    }

    const band = bandScale(["a", "b", "c", "d"], [0, 400]);
    expect(band.step).toBe(100);
    expect(band.band).toBe(70);
    expect(band.at("a")).toBe(15);
    expect(band.at("b")).toBe(115);
    expect(band.at("c")).toBe(215);
    expect(band.at("d")).toBe(315);
    expect(band.at("missing")).toBe(0);
    expect(band.ticks).toEqual([
      { label: "a", x: 15, width: 70 },
      { label: "b", x: 115, width: 70 },
      { label: "c", x: 215, width: 70 },
      { label: "d", x: 315, width: 70 },
    ]);
    const tight = bandScale(["a", "b"], [0, 100], 0);
    expect(tight.band).toBe(50);
    expect(tight.at("a")).toBe(0);
    expect(tight.at("b")).toBe(50);
  });

  test("scales handle non-finite input and zero-width domains", () => {
    const zero = linearScale([5, 5], [10, 20]);
    expect(zero.at(5)).toBe(10);
    expect(zero.at(99)).toBe(10);
    expect(zero.ticks()).toEqual([5]);
    const badLin = linearScale([NaN, 1], [0, 100]);
    expect(badLin.at(0)).toBe(0);
    expect(badLin.ticks()).toEqual([]);

    const zeroTs = timeScale([0, 0], [10, 20]);
    expect(zeroTs.at(0)).toBe(10);
    expect(zeroTs.at("1970-01-01T00:00:00Z")).toBe(10);
    expect(zeroTs.ticks()).toEqual([0]);
    const badTs = timeScale(["bad", "bad"], [0, 100]);
    expect(badTs.at("bad")).toBe(0);
    expect(badTs.ticks()).toEqual([]);

    const day = timeScale([0, 86400000], [0, 100]);
    expect(day.at("bad")).toBe(0);
    expect(day.ticks(1)).toEqual([0]);
    expect(day.ticks(2)).toEqual([0, 86400000]);
    expect(day.ticks(NaN).length).toBeLessThanOrEqual(4);
    expect(day.ticks(10).length).toBeLessThanOrEqual(4);

    const reversed = timeScale(["2025-01-02", "2025-01-01"], [0, 100]);
    expect(reversed.ticks()).toEqual([]);
    const tiny = timeScale([2, 5], [0, 100]);
    expect(tiny.ticks(2)).toEqual([2, 5]);
    const wide = timeScale([Date.UTC(1900, 0, 1), Date.UTC(2500, 0, 1)], [0, 100]);
    const wideTicks = wide.ticks();
    expect(wideTicks.length).toBeGreaterThan(0);
    expect(wideTicks.length).toBeLessThanOrEqual(4);
  });
});

describe("marks and annotation", () => {
  test("monotonePath stays monotone and stepPath uses step geometry", () => {
    expect(monotonePath(null)).toBe("");
    expect(monotonePath([{ x: 0, y: 0 }])).toBe("M 0 0");
    expect(monotonePath([{ x: 0, y: 0 }, { x: 10, y: 5 }])).toBe("M 0 0 L 10 5");
    expect(monotonePath([{ x: 0, y: 0 }, { x: 0, y: 4 }, { x: 1, y: 1 }, { x: 2, y: 3 }])).not.toContain("NaN");

    const mono = monotonePath([
      { x: 0, y: 0 },
      { x: 1, y: 4 },
      { x: 2, y: 5 },
      { x: 3, y: 5 },
      { x: 4, y: 9 },
    ]);
    expect(mono.startsWith("M 0 0")).toBe(true);
    const nums = mono.match(/-?\d+(?:\.\d+)?/g).map(Number);
    let index = 2;
    let previousX = 0;
    let previousY = 0;
    for (let segment = 0; segment < 4; segment++) {
      const [c1x, c1y, c2x, c2y, x, y] = nums.slice(index, index + 6);
      index += 6;
      expect(c1x).toBeGreaterThan(previousX);
      expect(c2x).toBeGreaterThanOrEqual(c1x);
      expect(x).toBeGreaterThan(c2x);
      expect(c1y).toBeGreaterThanOrEqual(previousY);
      expect(c2y).toBeGreaterThanOrEqual(c1y);
      expect(y).toBeGreaterThanOrEqual(c2y);
      previousX = x;
      previousY = y;
    }
    expect(monotonePath([{ x: 0, y: 5 }, { x: 1, y: 3 }, { x: 2, y: 0 }])).not.toContain("NaN");

    expect(stepPath([])).toBe("");
    expect(stepPath([{ x: 0, y: 1 }, { x: 2, y: 1 }, { x: 2, y: 4 }, { x: 5, y: 0 }])).toBe(
      "M 0 1 H 2 V 1 H 2 V 4 H 5 V 0",
    );
    expect(stepPath([{ x: 0, y: NaN }, { x: 1, y: 2 }])).toBe("M 1 2");
  });

  test("lineSeries applies focus width last dot and compare styling", () => {
    const points = [{ x: 0, y: 0 }, { x: 1, y: 2 }, { x: 2, y: 1 }];
    const focused = lineSeries(points, { colour: "var(--chart-pine-1)", focus: true });
    expect(focused).toContain('fill="none"');
    expect(focused).toContain('stroke="var(--chart-pine-1)"');
    expect(focused).toContain('stroke-width="2"');
    expect(focused).toContain('stroke-linecap="round"');
    expect(focused).toContain('stroke-linejoin="round"');
    expect(focused).toContain('<circle class="chart-last-dot" cx="2" cy="1" r="3" fill="var(--chart-pine-1)"/>');
    expect(focused).not.toContain("stroke-opacity");
    expect(focused).not.toContain("stroke-dasharray");

    const plain = lineSeries(points, { colour: "#ff0000" });
    expect(plain).toContain('stroke-width="1.5"');
    expect(plain).toContain('stroke="var(--muted)"');
    expect(plain).not.toContain("#ff0000");

    const compare = lineSeries(points, { colour: "var(--chart-fjord-1)", compare: true });
    expect(compare).toContain("chart-line-compare");
    expect(compare).toContain('stroke-opacity="0.35"');
    expect(compare).toContain('stroke-dasharray="4 3"');
    expect(compare).not.toContain("chart-last-dot");

    const noDot = lineSeries(points, { colour: "var(--pine)", lastDot: false });
    expect(noDot).not.toContain("chart-last-dot");
    const step = lineSeries(points, { colour: "var(--pine)", curve: "step" });
    expect(step).toContain('d="M 0 0 H 1 V 2 H 2 V 1"');
    expect(lineSeries([])).toBe("");
  });

  test("stackedArea separates bands with a card hairline", () => {
    const xScale = linearScale([0, 2], [0, 200]);
    const yScale = linearScale([0, 10], [100, 0]);
    const series = [
      { key: "a", label: "Agent A", colour: "var(--chart-pine-1)", points: [{ x: 0, y: 2 }, { x: 1, y: 3 }, { x: 2, y: 1 }] },
      { key: "b", label: "Agent B", colour: "var(--chart-fjord-1)", points: [{ x: 0, y: 1 }, { x: 1, y: 2 }, { x: 2, y: 4 }] },
    ];
    const html = stackedArea(series, { xScale, yScale });
    expect((html.match(/class="chart-area"/g) || []).length).toBe(2);
    expect((html.match(/class="chart-area-separator"/g) || []).length).toBe(1);
    expect(html).toContain('fill-opacity="0.85"');
    expect(html).toContain('stroke="var(--card)"');
    expect(html).toContain('stroke-width="1"');
    expect(html).toContain('class="chart-area-separator" d="M 0 80 L 100 70 L 200 90" fill="none" stroke="var(--card)" stroke-width="1"');
    const ghost = stackedArea(
      [{ key: "g", colour: "var(--chart-pine-1)", compare: true, points: [{ x: 0, y: 1 }, { x: 1, y: 1 }, { x: 2, y: 1 }] }],
      { xScale, yScale },
    );
    expect(ghost).toContain('class="chart-area chart-area-compare"');
    expect(ghost).toContain('fill-opacity="0.35"');
    expect(stackedArea([], { xScale, yScale })).toBe("");
    expect(stackedArea([{ key: "x", points: [] }], { xScale, yScale })).toBe("");
    expect(stackedArea(series, {})).toBe("");
    expect(stackedArea(null)).toBe("");
  });

  test("bars use a two pixel top radius and thirty percent gap", () => {
    const band = bandScale(["a", "b"], [0, 200]);
    const yScale = linearScale([0, 10], [100, 0]);
    const items = [
      { label: "a", value: 5, colour: "var(--chart-pine-1)" },
      { label: "b", value: 10, colour: "var(--chart-fjord-1)" },
    ];
    const html = bars(items, { band, yScale });
    expect(html).not.toContain("<rect");
    expect(html).not.toContain("rx=");
    expect(html).not.toContain("stroke=");
    expect(html).toContain('fill="var(--chart-pine-1)"');
    expect(html).toContain('d="M 15 100 L 15 52 Q 15 50 17 50 L 83 50 Q 85 50 85 52 L 85 100 Z"');
    expect(html).toContain('d="M 115 100 L 115 2 Q 115 0 117 0 L 183 0 Q 185 0 185 2 L 185 100 Z"');
    const ghost = bars([{ label: "a", value: 4, colour: "var(--moss)", compare: true }], { band, yScale });
    expect(ghost).toContain('class="chart-bar chart-bar-compare"');
    expect(ghost).toContain('fill-opacity="0.35"');
    expect(bars([], { band, yScale })).toBe("");
    expect(bars(items, {})).toBe("");
    expect(bars([{ label: "a", value: NaN, colour: "var(--pine)" }, null], { band, yScale })).toBe("");
    expect(bars([{ label: "a", value: 0, colour: "var(--pine)" }], { band, yScale })).toBe("");
    expect(bars(items, { band: bandScale([], [0, 100]), yScale })).toBe("");
    expect(bars(items, { band: { band: 50, at: () => NaN }, yScale })).toBe("");
    expect(bars(items, { band, yScale: { at: () => NaN } })).toBe("");
    expect(bars(items, { band, yScale: { at: (v) => (v === 0 ? 100 : NaN) } })).toBe("");
  });

  test("scatter caps size encoding at three and draws a card ring", () => {
    const xScale = linearScale([0, 10], [0, 100]);
    const yScale = linearScale([0, 10], [100, 0]);
    const points = [1, 2, 3, 4, 5].map((size, i) => ({
      id: i < 2 ? `card-${i}` : undefined,
      x: i * 2,
      y: i + 1,
      size,
      colour: "var(--chart-pine-1)",
    }));
    const html = scatter(points, { xScale, yScale });
    const circles = html.match(/<circle[^>]*\/>/g) || [];
    expect(circles.length).toBe(5);
    const radii = [...html.matchAll(/ r="([^"]+)"/g)].map((m) => Number(m[1]));
    expect(new Set(radii)).toEqual(new Set([2.5, 4, 5.5]));
    expect(html).toContain('fill-opacity="0.7"');
    expect(html).toContain('stroke="var(--card)"');
    expect(html).toContain('stroke-width="1"');
    expect(circles[0]).toContain('tabindex="0"');
    expect(circles[0]).toContain('data-card-id="card-0"');
    expect(circles[0]).toContain('data-card="card-0"');
    expect(circles[2]).not.toContain("tabindex");
    expect(circles[2]).not.toContain("data-card-id");
    expect(scatter([{ x: 0, y: 0, size: 0, colour: "var(--pine)" }], { xScale, yScale })).toContain('r="2.5"');
    const noSize = scatter([{ x: 0, y: 0, colour: "#fff" }], { xScale, yScale });
    expect(noSize).toContain('r="2.5"');
    expect(noSize).toContain('fill="var(--muted)"');
    expect(noSize).not.toContain("#fff");
    expect(scatter([], { xScale, yScale })).toBe("");
    expect(scatter(points, {})).toBe("");
    expect(scatter([{ x: NaN, y: 1 }], { xScale, yScale })).toBe("");
    expect(scatter(points, { xScale: { at: () => NaN }, yScale })).toBe("");
  });

  test("referenceLine labels at the right end", () => {
    const yScale = linearScale([0, 10], [100, 0]);
    const html = referenceLine({ y: 8, label: "p85 · 3.2 d", scale: yScale, width: 300 });
    expect(html).toContain('<line class="chart-reference" x1="0" y1="20" x2="300" y2="20" stroke="var(--muted)" stroke-width="1" stroke-dasharray="4 3"/>');
    expect(html).toContain('<text class="chart-label chart-reference-label" x="300" y="16" text-anchor="end" fill="var(--muted)">p85 · 3.2 d</text>');
    expect(referenceLine({ y: 8, label: "<x>", scale: yScale, width: 300 })).toContain("&lt;x&gt;");
    expect(referenceLine({ y: NaN, label: "x", scale: yScale, width: 300 })).toBe("");
    expect(referenceLine({ y: 8, label: "x", scale: null, width: 300 })).toBe("");
    expect(referenceLine({ y: 8, label: "x", scale: yScale, width: 0 })).toBe("");
    expect(referenceLine({ y: 8, label: "x", scale: { at: () => NaN }, width: 300 })).toBe("");
  });

  test("markers draw one track count badges and collision-safe latest labels", () => {
    const ts = timeScale([Date.UTC(2025, 0, 1), Date.UTC(2025, 0, 11)], [0, 500]);
    const annotations = [
      {
        x: Date.UTC(2025, 0, 2),
        day: "2 Jan",
        count: 2,
        details: [
          { subject: "A <label>", areas: ["ui/", ""] },
          { subject: "No areas", areas: [] },
        ],
        label: "B",
      },
      { x: Date.UTC(2025, 0, 5), day: "5 Jan", count: 1, details: [{ subject: "C", areas: ["go/"] }] },
      {
        x: Date.UTC(2025, 0, 8),
        day: "8 Jan",
        count: 12,
        details: [
          { subject: "D", areas: ["AGENTS.md"] },
          { subject: "E", areas: [".pi/skills/"] },
        ],
        label: "Latest",
      },
    ];
    const html = markers(annotations, { xScale: ts, height: 200, width: 500, trackY: -12 });
    expect(html).toContain(
      '<line class="chart-marker-track" x1="0" y1="-12" x2="500" y2="-12" stroke="var(--hairline)" stroke-width="1"/>',
    );
    const groups = html.match(/<g class="chart-marker[^"]*" tabindex="0">[\s\S]*?<\/g>/g) || [];
    expect(groups.length).toBe(3);
    expect((html.match(/class="chart-marker-rule"/g) || []).length).toBe(3);
    expect(html).toContain('<line x1="50" y1="-12" x2="50" y2="200" stroke="var(--pine)" stroke-opacity="0.5" stroke-width="1" class="chart-marker-rule"/>');
    expect(html).toContain('class="chart-marker-diamond" d="M 50 -15 L 53 -12 L 50 -9 L 47 -12 Z"');
    expect(html).not.toContain("chart-marker-detail");

    // Count badges appear only for merged days with more than one commit.
    expect((html.match(/class="chart-marker-count"/g) || []).length).toBe(2);
    expect(groups[0]).toContain('<text class="chart-marker-count" x="56" y="-9" fill="var(--pine)">2</text>');
    expect(groups[1]).not.toContain("chart-marker-count");
    expect(groups[2]).toContain('<text class="chart-marker-count" x="356" y="-9" fill="var(--pine)">12</text>');

    // Labels stay in the group for hover/focus; only the latest shown marker carries shown.
    expect(groups[0]).not.toContain(" shown");
    expect(groups[0]).toContain('class="chart-marker-label"');
    expect(groups[0]).toContain(">B</text>");
    expect(groups[1]).not.toContain("chart-marker-label");
    expect(groups[2]).toContain('class="chart-marker shown"');
    expect(groups[2]).toContain(
      '<text class="chart-marker-label" x="344" y="-9" text-anchor="end" fill="var(--ink)">Latest</text>',
    );
    expect((html.match(/class="chart-marker shown"/g) || []).length).toBe(1);
    expect(groups[0]).toContain("<title>2 Jan · 2 changes\nA &lt;label&gt; · ui/\nNo areas</title>");
    expect(groups[2]).toContain("<title>8 Jan · 12 changes\nD · AGENTS.md\nE · .pi/skills/</title>");

    const near = markers(annotations, { xScale: ts, height: 200, width: 500, latestX: Date.UTC(2025, 0, 3) });
    const nearGroups = near.match(/<g class="chart-marker[^"]*" tabindex="0">[\s\S]*?<\/g>/g) || [];
    expect(nearGroups[0]).toContain('class="chart-marker shown"');

    const tie = markers(
      [
        { x: 60, day: "1 Jan", label: "zero" },
        { x: 160, day: "2 Jan", label: "twenty" },
      ],
      { xScale: linearScale([0, 200], [0, 200]), height: 100, width: 300, latestX: 110 },
    );
    const tieGroups = tie.match(/<g class="chart-marker[^"]*" tabindex="0">[\s\S]*?<\/g>/g) || [];
    expect(tieGroups[1]).toContain('class="chart-marker shown"');

    // A crowded previous marker or a label that overflows the plot suppresses shown.
    const crowded = markers(
      [
        { x: 80, day: "1 Jan", count: 12, details: [], label: "Old" },
        { x: 100, day: "2 Jan", label: "Latest" },
      ],
      { xScale: linearScale([0, 200], [0, 200]), height: 100, width: 200, latestX: 100 },
    );
    expect(crowded).not.toContain("chart-marker shown");
    const overflowing = markers([{ x: 20, day: "1 Jan", label: "A very very long label" }], {
      xScale: linearScale([0, 200], [0, 200]),
      height: 100,
      width: 200,
      latestX: 20,
    });
    expect(overflowing).not.toContain("chart-marker shown");

    expect(markerLabelFits("Latest", { x: 100, width: 200, previousX: 20, previousCount: 1 })).toBe(true);
    expect(markerLabelFits("Latest", { x: 100, width: 200, previousX: 90, previousCount: 12 })).toBe(false);
    expect(markerLabelFits("A very long label", { x: 20, width: 200 })).toBe(false);
    expect(markerLabelFits("Latest", { x: 250, width: 200 })).toBe(false);
    expect(markerLabelFits("Latest", { x: 100, width: 200, previousX: 150 })).toBe(true);
    expect(markerLabelFits("", { x: 100, width: 200 })).toBe(false);
    expect(markerLabelFits("Latest", { x: NaN, width: 200 })).toBe(false);
    expect(markerLabelFits("Latest", { x: 100, width: 0 })).toBe(false);
    expect(markerLabelFits("Latest")).toBe(false);

    // Fallbacks for direct annotations without day/count/details and missing width/track args.
    const bare = markers([{ x: "2025-01-02", label: "iso" }], { xScale: { at: () => 10 }, height: 100, width: 200 });
    expect(bare).toContain("iso");
    expect(bare).toContain("<title>2 Jan · 1 changes</title>");
    expect(bare).not.toContain("chart-marker-count");
    expect(
      markers([{ x: new Date(Date.UTC(2025, 0, 2)), label: "date" }], { xScale: ts, height: 100 }),
    ).toContain("date");
    expect(markers([{ x: 1, details: [{ subject: "Solo" }] }], { xScale: { at: () => 10 }, height: 100 })).toContain(
      "<title>1 Jan · 1 changes\nSolo</title>",
    );
    expect(markers([{ x: null, label: "x" }], { xScale: ts, height: 100 })).toBe("");
    expect(markers([null, { x: "bad", label: "bad" }], { xScale: ts, height: 100 })).toBe("");
    expect(markers(annotations, { xScale: { at: () => NaN }, height: 100 })).toBe("");
    expect(markers(null, { xScale: ts, height: 100 })).toBe("");
    expect(markers([], { xScale: ts, height: 100 })).toBe("");
    expect(markers(annotations, { height: 100 })).toBe("");
    expect(markers(annotations, { xScale: ts, height: 0 })).toBe("");
  });

  test("marker tooltips list at most 8 commits plus a remainder", () => {
    const details = Array.from({ length: 10 }, (_, i) => ({
      subject: `Commit ${i + 1}`,
      areas: i === 0 ? [".ai-harness/"] : [],
    }));
    const html = markers([{ x: 100, day: "20 Dec", count: 10, details, label: "Latest" }], {
      xScale: { at: () => 100 },
      height: 100,
      width: 300,
    });
    const expected = [
      "20 Dec · 10 changes",
      "Commit 1 · .ai-harness/",
      "Commit 2",
      "Commit 3",
      "Commit 4",
      "Commit 5",
      "Commit 6",
      "Commit 7",
      "Commit 8",
      "+2 more",
    ].join("\n");
    expect(html).toContain(`<title>${expected}</title>`);
    expect(html).not.toContain("Commit 9");
    expect(html).not.toContain("Commit 10");

    const eight = markers(
      [
        {
          x: 100,
          day: "21 Dec",
          count: 8,
          details: Array.from({ length: 8 }, (_, i) => ({ subject: `Eight ${i + 1}`, areas: [] })),
        },
      ],
      { xScale: { at: () => 100 }, height: 100, width: 300 },
    );
    expect(eight).toContain("Eight 8");
    expect(eight).not.toContain("more</title>");

    const quirky = markers(
      [
        {
          x: 100,
          day: "22 Dec",
          count: 2,
          details: [null, { subject: "  ", areas: "paths" }],
        },
      ],
      { xScale: { at: () => 100 }, height: 100, width: 300 },
    );
    expect(quirky).toContain("<title>22 Dec · 2 changes\nChange\nChange</title>");
  });

  test("directLabels avoid collisions for converging series", () => {
    const converging = [
      { name: "agent-a", colour: "var(--chart-pine-1)", y: 70 },
      { name: "agent-b", colour: "var(--chart-fjord-1)", y: 71 },
      { name: "agent-c", colour: "var(--chart-ochre-1)", y: 72 },
    ];
    const html = directLabels(converging, { height: 100, minGap: 14, right: 400 });
    const tags = html.match(/<text[^>]*>.*?<\/text>/g) || [];
    expect(tags.length).toBe(3);
    const ys = tags.map((tag) => Number(tag.match(/ y="([^"]+)"/)[1]));
    for (let i = 1; i < ys.length; i++) expect(ys[i] - ys[i - 1]).toBeGreaterThanOrEqual(14);
    for (const y of ys) {
      expect(y).toBeGreaterThanOrEqual(0);
      expect(y).toBeLessThanOrEqual(100);
    }
    expect(tags[0]).toContain('class="chart-label chart-direct-label"');
    expect(tags[0]).toContain('x="400"');
    expect(tags[0]).toContain('fill="var(--chart-pine-1)"');
    expect(tags[0]).toContain('text-anchor="end"');
    expect(tags[0]).toContain(">agent-a</text>");

    const bottom = directLabels(
      [{ name: "b1", colour: "var(--pine)", y: 90 }, { name: "b2", colour: "var(--pine)", y: 95 }],
      { height: 100, right: 100 },
    );
    expect([...bottom.matchAll(/ y="([^"]+)"/g)].map((m) => Number(m[1]))).toEqual([86, 100]);
    const top = directLabels(
      [{ name: "t1", colour: "var(--pine)", y: -5 }, { name: "t2", colour: "var(--pine)", y: 10 }],
      { height: 100, minGap: 14, right: 100 },
    );
    expect([...top.matchAll(/ y="([^"]+)"/g)].map((m) => Number(m[1]))).toEqual([0, 15]);

    const escaped = directLabels([{ name: "<bad>", colour: "#fff", y: 20 }], { height: 100, right: 10 });
    expect(escaped).toContain("&lt;bad&gt;");
    expect(escaped).not.toContain("#fff");
    expect(directLabels([{ name: "x", colour: "var(--pine)", y: 20 }], { height: 100 })).toContain('x="0"');
    expect(directLabels([], { height: 100, right: 10 })).toBe("");
    expect(directLabels(null, { height: 100, right: 10 })).toBe("");
    expect(directLabels([{ name: "x", colour: "var(--pine)", y: NaN }], { height: 100, right: 10 })).toBe("");
    expect(directLabels([{ name: "x", colour: "var(--pine)", y: 10 }], { height: 0, right: 10 })).toBe("");
    expect(directLabels([{ name: "x", colour: "var(--pine)", y: 10 }], { height: 100, minGap: -1, right: 10 })).toBe("");
  });
});

describe("composition and interaction", () => {
  test("gridlines are horizontal only and at most four", () => {
    const yScale = linearScale([0, 10], [100, 0]);
    const html = gridHTML([0, 2, 4, 6, 8, 10], yScale, { width: 300 });
    const gridlines = html.match(/<line class="chart-grid"[^>]*\/>/g) || [];
    expect(gridlines.length).toBe(4);
    for (const line of gridlines) {
      const y1 = Number(line.match(/ y1="([^"]+)"/)[1]);
      const y2 = Number(line.match(/ y2="([^"]+)"/)[1]);
      expect(y1).toBe(y2);
      expect(line).not.toContain('class="chart-crosshair"');
    }
    for (const line of gridlines) {
      expect(line).toContain('x1="0"');
      expect(line).toContain('x2="300"');
    }
    expect((html.match(/class="chart-baseline"/g) || []).length).toBe(1);
    expect(html).toContain('x2="300"');
    expect(html).toContain('stroke="var(--hairline)"');
    expect(html).toContain('stroke="var(--ink)"');
    expect(html).toContain('stroke-opacity="0.4"');
    const noBaseline = gridHTML([0, 5, 10], yScale, { width: 300, baseline: false });
    expect(noBaseline).not.toContain("chart-baseline");
    expect(gridHTML([0, NaN, 5], yScale, { width: 300, baseline: false }).match(/<line/g).length).toBe(2);
    expect(gridHTML(null, yScale, { width: 300, baseline: false })).toBe("");
    expect(gridHTML([0], { at: () => NaN }, { width: 300 })).toBe("");
    expect(gridHTML([0], { at: (v) => (v === 0 ? NaN : 10) }, { width: 300 })).toBe("");
    expect(gridHTML([0], null, { width: 300 })).toBe("");
  });

  test("axis emits outside tick labels and no tick marks", () => {
    const yScale = linearScale([0, 2500], [100, 0]);
    const html = axisHTML([0, 1250, 2500, 0.5], yScale, { width: 300 });
    expect(html).not.toContain("<line");
    expect(html).not.toContain("<path");
    expect(html).not.toContain("stroke");
    const labels = html.match(/<text class="chart-label"[^>]*>.*?<\/text>/g) || [];
    expect(labels.length).toBe(4);
    expect(labels[0]).toContain('x="-8"');
    expect(labels[0]).toContain('text-anchor="end"');
    expect(labels[0]).toContain('fill="var(--muted)"');
    expect(labels[0]).toContain(">0</text>");
    expect(labels[1]).toContain(">1\u2009250</text>");
    expect(labels[3]).toContain(">0.5</text>");
    expect(axisHTML([0, NaN, 1250], yScale, { width: 300 }).match(/<text/g).length).toBe(2);
    expect(axisHTML(null, yScale, { width: 300 })).toBe("");
    expect(axisHTML([0], { at: () => NaN }, { width: 300 })).toBe("");
    expect(axisHTML([0], null, { width: 300 })).toBe("");
  });

  test("every chart frame carries role img and a non-empty aria-label", () => {
    const framed = chartFrame({
      title: "Build retries fell 62%",
      subtitle: "Retries by column, n = 42",
      ariaLabel: "Retries fell 62 percent",
      width: 600,
      height: 200,
      body: '<line class="chart-grid"/>',
    });
    expect(framed).toContain('<figure class="chart">');
    expect(framed).toContain('<figcaption class="chart-title">Build retries fell 62%</figcaption>');
    expect(framed).toContain('<p class="chart-subtitle">Retries by column, n = 42</p>');
    expect(framed).toContain('class="chart-plot"');
    expect(framed).toContain('role="img"');
    expect(framed).toContain('aria-label="Retries fell 62 percent"');
    expect(framed).toContain('viewBox="0 0 600 200"');
    expect(framed).toContain('tabindex="0"');
    expect(framed).toContain('<line class="chart-grid"/>');

    const fallback = chartFrame({ title: "", subtitle: "", width: 300, height: 100, body: "" });
    expect(fallback).toContain('role="img"');
    expect(fallback).toContain('aria-label="Chart"');
    const titleFallback = chartFrame({ title: "Plain <title>", width: 300, height: 100 });
    expect(titleFallback).toContain('aria-label="Plain &lt;title&gt;"');
  });

  test("legend is absent unless a stacked composition has more than five bands", () => {
    const band = (i) => ({ key: `k${i}`, label: `Band ${i}`, colour: "var(--chart-pine-1)" });
    const five = [0, 1, 2, 3, 4].map(band);
    const six = [0, 1, 2, 3, 4, 5].map(band);
    expect(legendHTML(five, { stacked: true })).toBe("");
    expect(legendHTML(six)).toBe("");
    expect(legendHTML(six, { stacked: false })).toBe("");
    expect(legendHTML(null, { stacked: true })).toBe("");
    const html = legendHTML(six, { stacked: true });
    expect(html).toContain('<div class="chart-legend">');
    expect((html.match(/class="chart-swatch"/g) || []).length).toBe(6);
    expect(html).toContain('style="background:var(--chart-pine-1)"');
    expect(html).toContain("Band 0");
    expect(legendHTML([{ key: "only" }], { stacked: true })).toBe("");
  });

  test("tooltip names series in their colour on the overlay plane", () => {
    const html = tooltipHTML({
      x: 42.3,
      y: 12,
      title: "18 Dec",
      rows: [
        { name: "Agent A", colour: "var(--chart-pine-1)", value: "12" },
        { name: "Command <x>", colour: "#ff0000", value: "5" },
      ],
    });
    expect(html).toContain('<div class="chart-tooltip" role="tooltip"');
    expect(html).toContain("left:42.3px;top:12px");
    expect(html).toContain('<div class="chart-tooltip-title">18 Dec</div>');
    expect(html).toContain('style="color:var(--chart-pine-1)">Agent A</span>');
    expect(html).toContain('style="color:var(--muted)">Command &lt;x&gt;</span>');
    expect(html).toContain('<span class="chart-tooltip-value">12</span>');
    expect(html).not.toContain("#ff0000");
    const emptyRows = tooltipHTML({ x: NaN, y: undefined, title: "Empty", rows: [] });
    expect(emptyRows).toContain("left:0px;top:0px");
    expect(emptyRows).not.toContain("chart-tooltip-row");
    expect(tooltipHTML({ title: "No rows", rows: [null] })).toContain("No rows");
    expect(tooltipHTML()).toContain('class="chart-tooltip"');
  });

  test("empty state hides the plot and emits no zero line", () => {
    const defaultHtml = emptyHTML();
    expect(defaultHtml).toBe('<p class="chart-empty">No cards closed in this range</p>');
    expect(defaultHtml).not.toContain("<svg");
    expect(defaultHtml).not.toContain("<line");
    expect(defaultHtml).not.toContain("baseline");
    const custom = emptyHTML("Nothing <here>");
    expect(custom).toBe('<p class="chart-empty">Nothing &lt;here&gt;</p>');
  });

  test("headline shows the value label sparkline and arrow delta", () => {
    const html = headlineHTML({
      label: "p50 delivery",
      value: "3.2 d",
      spark: [1, 2, 1.5, 3],
      delta: "-8%",
      deltaBetter: true,
    });
    expect(html).toContain('<div class="headline">');
    expect(html).toContain('<div class="headline-label">p50 delivery</div>');
    expect(html).toContain('<div class="headline-value">3.2 d</div>');
    expect(html).toContain('<svg class="headline-spark"');
    expect(html).toContain('height="24"');
    expect(html).toContain('<path d="M ');
    expect(html).toContain('stroke="var(--chart-pine-1)"');
    expect(html).toContain('<div class="headline-delta better">↓ 8%</div>');
    expect(html).not.toContain("background");
    expect(html).not.toContain("border-radius");

    const positive = headlineHTML({ label: "Rework", value: "5%", spark: [2, 2], delta: "+12%", deltaBetter: false });
    expect(positive).toContain('<div class="headline-delta worse">↑ 12%</div>');
    expect(positive).toContain('<svg class="headline-spark"');
    const single = headlineHTML({ label: "One", value: "1", spark: [1], delta: 3, deltaBetter: false });
    expect(single).toContain('<path d=""');
    expect(single).toContain("↑ 3");
    expect(headlineHTML({ label: "None", value: "0" })).toContain('class="headline"');
    expect(headlineHTML({ label: "None", value: "0" })).not.toContain("headline-delta");
    expect(headlineHTML({ label: "Throughput", n: 12, value: "12" })).toContain('<div class="headline-label">Throughput · n = 12</div>');
    expect(headlineHTML({ label: "Zero", n: 0, value: "0" })).toContain('<div class="headline-label">Zero · n = 0</div>');
    expect(headlineHTML({ label: "Array", value: "0", spark: [1, 2], delta: 0 })).toContain("↑ 0");
    expect(headlineHTML({ label: "Retries", value: "0.4", spark: [], delta: "n = 3" })).toContain('<div class="headline-delta neutral">n = 3</div>');
    const pending = headlineHTML({ label: "p50", value: "—", pending: true });
    expect(pending).toContain('class="headline headline-pending"');
    expect(pending).not.toContain("headline-spark");
    expect(headlineHTML({ label: "Flat", value: "4", delta: "no change", deltaBetter: null })).toContain(
      '<div class="headline-delta neutral">no change</div>',
    );
    expect(headlineHTML({ label: "Up", value: "4", delta: "↑ 2 vs previous", deltaBetter: true })).toContain(
      '<div class="headline-delta better">↑ 2 vs previous</div>',
    );
  });

  test("range control is a segmented text row with a pine underline on the active option", () => {
    const html = rangeControlHTML({
      options: ["7d", "30d", "90d", "All", "Custom"],
      active: "30d",
    });
    expect(html).not.toContain("<select");
    expect(html).toContain('<div class="chart-range" role="group" aria-label="Range">');
    expect((html.match(/class="chart-range-option/g) || []).length).toBe(5);
    expect((html.match(/class="chart-range-option active"/g) || []).length).toBe(1);
    expect(html).toContain('class="chart-range-option active" data-range="30d" aria-pressed="true">30d</button>');
    expect(html).toContain('class="chart-range-compare"');
    expect(html).toContain('aria-pressed="false">Compare with previous period</button>');

    const compared = rangeControlHTML({ options: ["7d", "<30d>"], active: "7d", compare: true });
    expect(compared).toContain('class="chart-range-compare active" aria-pressed="true"');
    expect(compared).toContain("&lt;30d&gt;");
    const labelled = rangeControlHTML({ options: [{ id: "all", label: "All" }, { id: "custom", label: "Custom" }], active: "all" });
    expect(labelled).toContain('data-range="all" aria-pressed="true">All</button>');
    expect(labelled).toContain('data-range="custom" aria-pressed="false">Custom</button>');
    expect(rangeControlHTML({})).toContain('class="chart-range"');
    expect(rangeControlHTML()).toContain('class="chart-range"');
  });

  test("table view renders the same rows as plain table cells", () => {
    const html = tableHTML({
      caption: "Runs <n>",
      columns: ["Day", "Count"],
      rows: [
        ["18 Dec", 12],
        ["<19 Dec>", 9],
      ],
    });
    expect(html).toContain('<table class="chart-table">');
    expect(html).toContain("<caption>Runs &lt;n&gt;</caption>");
    expect(html).toContain("<thead><tr><th>Day</th><th>Count</th></tr></thead>");
    expect(html).toContain("<tbody><tr><td>18 Dec</td><td>12</td></tr><tr><td>&lt;19 Dec&gt;</td><td>9</td></tr></tbody>");
    const empty = tableHTML({ columns: ["Only"], rows: [] });
    expect(empty).not.toContain("<caption>");
    expect(empty).toContain("<tbody></tbody>");
    expect(tableHTML({ columns: ["A"], rows: [null, ["x"]] })).toContain("<tbody><tr><td>x</td></tr></tbody>");
    expect(tableHTML()).toContain('<table class="chart-table">');
  });

  test("crosshair is a quarter-opacity ink rule", () => {
    expect(crosshairHTML(120, { height: 200 })).toBe(
      '<line class="chart-crosshair" x1="120" y1="0" x2="120" y2="200" stroke="var(--ink)" stroke-opacity="0.25" stroke-width="1"/>',
    );
    expect(crosshairHTML(NaN, { height: 200 })).toBe("");
    expect(crosshairHTML(10, { height: 0 })).toBe("");
    expect(crosshairHTML(10, {})).toBe("");
  });
});

test("no string returned by charts contains a hex colour", () => {
  const xScale = linearScale([0, 2], [0, 200]);
  const yScale = linearScale([0, 10], [100, 0]);
  const outputs = [
    seriesColour("agent", 1, 4),
    seriesColour("command", 2, 3),
    seriesColour("human", 0, 2),
    seriesColour("coordinator"),
    outcomeColour("closed"),
    outcomeColour("stuck"),
    outcomeColour("gate-failure"),
    outcomeColour("rework"),
    outcomeColour("unavailable"),
    formatDuration(276480),
    formatDate("2025-12-18T00:00:00Z", { year: true }),
    formatPercent(0.052),
    formatCount(12345),
    monotonePath([{ x: 0, y: 0 }, { x: 1, y: 2 }, { x: 2, y: 1 }]),
    stepPath([{ x: 0, y: 0 }, { x: 1, y: 2 }]),
    lineSeries([{ x: 0, y: 0 }, { x: 1, y: 2 }], { colour: "#ff0000", focus: true }),
    lineSeries([{ x: 0, y: 0 }, { x: 1, y: 2 }], { colour: "var(--chart-pine-1)", compare: true }),
    stackedArea([
      { key: "a", label: "A", colour: "var(--chart-pine-1)", points: [{ x: 0, y: 2 }, { x: 2, y: 4 }] },
      { key: "b", label: "B", colour: "var(--chart-fjord-1)", points: [{ x: 0, y: 1 }, { x: 2, y: 2 }] },
    ], { xScale, yScale }),
    bars([{ label: "a", value: 5, colour: "var(--chart-pine-1)" }], { band: bandScale(["a"], [0, 100]), yScale }),
    scatter([{ id: "c1", x: 1, y: 2, size: 2, colour: "#00ff00" }], { xScale, yScale }),
    referenceLine({ y: 8, label: "p85 · 3.2 d", scale: yScale, width: 300 }),
    markers(
      [
        { x: 1, day: "1 Jan", count: 1, details: [{ subject: "A", areas: ["d"] }], label: "A" },
        { x: 2, day: "2 Jan", count: 1, details: [{ subject: "B", areas: ["e"] }], label: "B" },
      ],
      { xScale, height: 100, width: 200 },
    ),
    directLabels([{ name: "A", colour: "var(--chart-pine-1)", y: 10 }], { height: 100, right: 100 }),
    chartFrame({ title: "T", subtitle: "S", width: 100, height: 100, body: "" }),
    gridHTML([0, 5], yScale, { width: 100 }),
    axisHTML([0, 5], yScale, { width: 100 }),
    crosshairHTML(10, { height: 100 }),
    tooltipHTML({ x: 1, y: 2, title: "T", rows: [{ name: "S", colour: "var(--chart-pine-1)", value: "1" }] }),
    legendHTML([0, 1, 2, 3, 4, 5].map((i) => ({ key: `k${i}`, label: `L${i}`, colour: "var(--chart-pine-1)" })), { stacked: true }),
    headlineHTML({ label: "L", value: "V", spark: [1, 2, 3], delta: "-8%", deltaBetter: true }),
    emptyHTML(),
    tableHTML({ columns: ["A"], rows: [["1"]] }),
    rangeControlHTML({ options: ["7d", "30d"], active: "7d", compare: true }),
  ];
  for (const out of outputs) expect(String(out)).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
});


describe("measured chart labels", () => {
  test("labelWidth and wrapLabel size and wrap real 11px labels without losing characters", () => {
    expect(labelWidth("")).toBe(0);
    expect(labelWidth(null)).toBe(0);
    expect(labelWidth("Gate")).toBe(25);
    expect(labelWidth("Gate", { fontSize: 22 })).toBe(50);
    expect(labelWidth("Gate", { fontSize: 0 })).toBe(25);
    expect(wrapLabel("Queue for review", 0)).toEqual(["Queue for review"]);
    expect(wrapLabel("   ")).toEqual([]);
    expect(wrapLabel("Queue for review", 80)).toEqual(["Queue for", "review"]);
    expect(wrapLabel("Queue for review", 40)).toEqual(["Queue", "for", "review"]);
    expect(wrapLabel("Supercalifragilistic", 40).join("")).toBe("Supercalifragilistic");
    expect(wrapLabel("alpha beta gamma", 80)).toEqual(["alpha beta", "gamma"]);
  });

  test("chartFrame and plotHTML keep 11px labels at 480, 960 and 1280", () => {
    for (const width of [480, 960, 1280]) {
      const plotWidth = width - 64;
      const framed = chartFrame({ title: "Throughput", width, height: 220, body: "<g/>" });
      expect(framed).toContain(`viewBox="0 0 ${width} 220"`);
      expect(framed).toContain(`width="${width}"`);
      const yScale = linearScale([0, 10], [160, 0]);
      const xLabels = Array.from({ length: 24 }, (_, i) => ({
        x: (i / 23) * plotWidth,
        label: `12 Dec`,
        anchor: i === 0 ? "start" : i === 23 ? "end" : "middle",
      }));
      const plot = plotHTML({ left: 40, top: 12, width: plotWidth, height: 160, yTicks: [0, 10], yScale, xLabels });
      expect(plot).toContain(">10</text>");
      const labels = plot.match(/x="[^"]+" y="180"[^>]*>([^<]+)<\/text>/g) || [];
      expect(labels.length).toBeGreaterThan(0);
      expect(labels.length).toBeLessThan(xLabels.length);
      expect(plot).not.toContain("NaN");
    }
    const fallback = chartFrame({ title: "Fallback", width: 0, height: -1, body: "" });
    expect(fallback).toContain('viewBox="0 0 640 220"');
    expect(chartFrame({ title: "Fallback", width: NaN, height: NaN })).toContain('viewBox="0 0 640 220"');
  });
});

describe("horizontal stacked bars", () => {
  test("horizontalStackedBars lays out labelled rows with compare ghosts notes and direct labels", () => {
    const series = [
      { key: "a", colour: "var(--well)" },
      { key: "b", colour: "var(--ochre)", opacity: 0.6 },
    ];
    const html = horizontalStackedBars(
      [
        { label: "Current", values: { a: 2, b: 3 } },
        { label: "Before", values: { a: 1, b: 1 }, compare: true },
        { label: "Empty", values: { a: 0, b: NaN }, note: "—" },
        { values: { a: Infinity, b: 0 } },
        { values: null },
      ],
      { width: 200, rowHeight: 18, rowGap: 8, left: 4, top: 2, labelWidth: 40, series, format: (v) => (Number.isFinite(v) ? `${v}` : ""), idPrefix: "test" },
    );
    expect(html).toContain('data-id="test"');
    expect(html).toContain('data-cause="a"');
    expect(html).toContain('fill-opacity="0.6"');
    expect(html).toContain('fill-opacity="0.35"');
    expect(html).toContain('text-anchor="end"');
    expect(html).toContain(">Empty</text>");
    expect(html).toContain(">—</text>");
    expect(html).toContain("chart-direct-label");
    expect(html).not.toContain("NaN");
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}/);

    const narrow = horizontalStackedBars(
      [{ label: "Current", values: { a: 2, b: 3 } }],
      { width: 80, rowHeight: 18, left: 4, labelWidth: 40, series, format: () => "too wide to fit" },
    );
    expect(narrow).toContain("chart-bar-cause");
    expect(narrow).not.toContain("chart-direct-label");

    expect(horizontalStackedBars(null)).toBe("");
    expect(horizontalStackedBars([], { width: 100, series })).toBe("");
    expect(horizontalStackedBars([{ values: { a: 1 } }], { width: 0, series })).toBe("");
    expect(horizontalStackedBars([{ values: { a: 1 } }], { width: 100, rowHeight: 0, series })).toBe("");
    expect(horizontalStackedBars([{ values: { a: 1 } }], { width: 100, series: [] })).toBe("");
    expect(horizontalStackedBars([{ values: { a: 1 } }], { width: 100, series: [null] })).toBe("");
    expect(horizontalStackedBars([{ values: { a: 1 } }], { width: 100 })).toBe("");
    const minimal = horizontalStackedBars([{ values: { a: 1 } }], { width: 100, series: [{ key: "a", colour: "var(--muted)" }] });
    expect(minimal).toContain("chart-bar-cause");
    expect(minimal).not.toContain("chart-direct-label");
  });

  test("horizontalStackedBars tags row groups and shares one scale across rows", () => {
    const series = [{ key: "a", colour: "var(--chart-pine-1)" }];
    const html = horizontalStackedBars(
      [
        { label: "Small", key: "small", attrs: { id: "row-<x>", "data-report-col": "build&qc", "data-flow-anchor": "flow-col-build", "data-compare-row": "ghost", onclick: "drop()" }, values: { a: 2 } },
        { label: "Large", key: "large", values: { a: 4 } },
      ],
      { width: 100, rowHeight: 20, rowGap: 0, series, idPrefix: "shared" },
    );
    expect((html.match(/class="chart-hrow"/g) || []).length).toBe(2);
    expect(html).toContain('data-row="small"');
    expect(html).toContain('id="row-&lt;x&gt;"');
    expect(html).toContain('data-report-col="build&amp;qc"');
    expect(html).toContain('data-flow-anchor="flow-col-build"');
    expect(html).toContain('data-compare-row="ghost"');
    expect(html).not.toContain("onclick");
    expect(html).toContain('data-row="large"');
    const paths = html.match(/<path class="chart-bar chart-bar-cause"[^>]*d="([^"]+)"/g) || [];
    expect(paths.length).toBe(2);
    expect(paths[0]).toContain("Q 50 0 50 2 L 50 18");
    expect(paths[1]).toContain("Q 100 20 100 22 L 100 38");
  });

  test("horizontalStackedBars hatches series items with token patterns", () => {
    const series = [
      { key: "plain", colour: "var(--moss)" },
      { key: "rework", colour: "var(--rust)", hatch: true, opacity: 0.8 },
    ];
    const html = horizontalStackedBars(
      [{ label: "Build", key: "build", attrs: { "data-report-col": "build" }, values: { plain: 2, rework: 1 } }],
      { width: 200, series, idPrefix: "cause" },
    );
    expect(html).toContain("<defs>");
    expect(html).toContain('<pattern id="cause-hatch-rework"');
    expect(html).toContain('stroke="var(--rust)"');
    expect(html).toContain('fill="url(#cause-hatch-rework)"');
    expect(html).toContain('fill="var(--moss)"');
    expect(html).toContain('fill-opacity="0.8"');
    expect(html).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
  });
});

describe("retry chart primitives", () => {
  test("sharedScale pins one y max and tick set across columns", () => {
    const empty = sharedScale([], [100, 0]);
    expect(empty.max).toBe(1);
    expect(empty.scale.at(0)).toBe(100);
    expect(empty.scale.at(1)).toBe(0);
    expect(empty.ticks).toEqual([0, 0.5, 1]);
    const scaled = sharedScale([0, 0.4, 0.8, NaN, -1, Infinity], [160, 0]);
    expect(scaled.max).toBe(0.8);
    expect(scaled.scale.at(0.4)).toBe(80);
    expect(scaled.ticks).toEqual([0, 0.5]);
    const defaults = sharedScale([2]);
    expect(defaults.max).toBe(2);
    expect(defaults.scale.at(0)).toBe(1);
    expect(defaults.scale.at(2)).toBe(0);
    expect(sharedScale(null).max).toBe(1);
  });

  test("stackedBars stacks causes with token fills, opacity and hatch patterns", () => {
    const band = bandScale(["a", "b"], [0, 200]);
    const yScale = linearScale([0, 10], [100, 0]);
    const series = [
      { key: "stuck", colour: "var(--rust)" },
      { key: "gate", colour: "var(--rust)", opacity: 0.6 },
      { key: "rework", colour: "#bad", hatch: true },
    ];
    const buckets = [
      { label: "a", values: { stuck: 2, gate: 1, rework: 1 } },
      { label: "b", values: { stuck: 0, gate: 0 } },
    ];
    const html = stackedBars(buckets, { band, yScale, series, idPrefix: "r" });
    expect(html).toContain("<defs>");
    expect(html).toContain('<pattern id="r-hatch-rework"');
    expect(html).toContain('stroke="var(--muted)"');
    expect(html).toContain('fill="url(#r-hatch-rework)"');
    expect(html).toContain('fill="var(--rust)"');
    expect(html).toContain('fill-opacity="0.6"');
    expect((html.match(/class="chart-bar chart-bar-cause"/g) || []).length).toBe(3);

    const plain = stackedBars([{ label: "a", values: { stuck: 1 } }], { band, yScale, series: [{ key: "stuck", colour: "var(--rust)" }] });
    expect(plain).not.toContain("<defs>");
    expect(plain).toContain('fill="var(--rust)"');

    expect(stackedBars([], { band, yScale, series })).toBe("");
    expect(stackedBars(buckets, { band: null, yScale, series })).toBe("");
    expect(stackedBars(buckets, { band, yScale: null, series })).toBe("");
    expect(stackedBars(buckets, { band, yScale, series: [] })).toBe("");
    expect(stackedBars(buckets, { band, yScale, series: [null, "bad"] })).toBe("");
    expect(stackedBars(buckets, { band, yScale: { at: () => NaN }, series })).toBe("");
    expect(stackedBars(buckets, { band: { band: 0, at: () => 0 }, yScale, series })).toBe("");
    expect(stackedBars([null, { label: "a" }, { label: "b", values: null }, { label: "c", values: { stuck: 1 } }], {
      band: { band: 50, at: (label) => (label === "a" ? NaN : label === "b" ? 10 : label === "c" ? 20 : NaN) },
      yScale: { at: (value) => (value === 0 ? 100 : 100) },
      series: [{ key: "stuck", colour: "var(--rust)" }],
    })).toBe("");
  });

  test("plotHTML assembles grid axis marks annotations and x labels", () => {
    const yScale = linearScale([0, 10], [100, 0]);
    const xScale = linearScale([0, 10], [0, 180]);
    const html = plotHTML({
      left: 20,
      top: 10,
      width: 180,
      height: 100,
      yTicks: [0, 5, 10],
      yScale,
      marks: '<rect class="mark"/>',
      annotations: [{ x: 5, day: "5 Jan", count: 1, details: [{ subject: "M", areas: ["d"] }], label: "M" }],
      xScale,
      latestX: 5,
      markerTrackY: -8,
      xLabels: [
        { x: 20, label: "Start", anchor: "start" },
        { x: 100, label: "Mid" },
        { x: 180, label: "End", anchor: "end" },
      ],
    });
    expect(html).toContain('transform="translate(20 10)"');
    expect(html).toContain('class="chart-grid"');
    expect(html).toContain('x="-8"');
    expect(html).toContain(">10</text>");
    expect(html).toContain('<rect class="mark"/>');
    expect(html).toContain('class="chart-marker shown"');
    expect(html).toContain('class="chart-marker-track" x1="0" y1="-8" x2="180" y2="-8"');
    expect(html).toContain('text-anchor="start"');
    expect(html).toContain('text-anchor="middle"');
    expect(html).toContain('text-anchor="end"');
    expect(html).toContain(">Start</text>");
    expect(axisHTML([0, 10], yScale, { width: 50, formatTick: (value) => `${value} min` })).toContain(">0 min</text>");
    expect(axisHTML([10], yScale, { width: 50, formatTick: () => "" })).toContain("></text>");
    expect(plotHTML({ width: 100, height: 50, yTicks: [0], yScale, formatTick: (value) => `${value} h` })).toContain(">0 h</text>");

    const filtered = plotHTML({
      width: 100,
      height: 50,
      yTicks: [0],
      yScale,
      marks: null,
      annotations: [{ x: 1, label: "A" }],
      xScale: linearScale([0, 2], [0, 100]),
      xLabels: [null, { x: NaN, label: "bad" }, { x: 10, label: 4 }, { x: 10, label: "ok" }],
    });
    expect(filtered).toContain(">ok</text>");
    expect(filtered).not.toContain(">bad</text>");
    expect(plotHTML({ width: 100, height: 50, yTicks: [0], yScale })).toContain('transform="translate(0 0)"');
    expect(plotHTML()).toBe("");
    expect(plotHTML({ width: 0, height: 50, yTicks: [], yScale })).toBe("");
    expect(plotHTML({ width: 100, height: 0, yTicks: [], yScale })).toBe("");
    expect(plotHTML({ width: 100, height: 50, yTicks: [], yScale: null })).toBe("");
    expect(plotHTML({ width: NaN, height: 50, yTicks: [], yScale })).toBe("");
  });

  test("legend always mode and hatch or opacity swatches keep tokens", () => {
    const html = legendHTML(
      [
        { key: "a", label: "Agent stuck", colour: "var(--rust)" },
        { key: "b", label: "Gate", colour: "var(--rust)", opacity: 0.6 },
        { key: "c", label: "Rework", colour: "var(--rust)", hatch: true },
      ],
      { always: true },
    );
    expect(html).toContain("Agent stuck");
    expect(html).toContain("background:var(--rust);opacity:0.6");
    expect(html).toContain("repeating-linear-gradient(45deg, var(--rust) 0 1.5px, transparent 1.5px 5px)");
    expect(legendHTML([], { always: true })).toBe('<div class="chart-legend"></div>');
  });
});
