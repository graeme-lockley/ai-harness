import { describe, expect, test } from "bun:test";
import {
  COMPARE_DASH,
  COMPARE_OPACITY,
  THIN_SPACE,
  bandScale,
  bars,
  crossesYear,
  directLabels,
  formatCount,
  formatDate,
  formatDuration,
  formatPercent,
  linearScale,
  lineSeries,
  markers,
  monotonePath,
  niceTicks,
  outcomeColour,
  referenceLine,
  scatter,
  stackedArea,
  stepPath,
  seriesColour,
  timeScale,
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
    expect(lin.ticks()).toEqual([0, 50, 100]);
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
    expect(zero.ticks()).toEqual([10]);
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

  test("markers draw pine rules diamonds and default the nearest annotation label", () => {
    const ts = timeScale([Date.UTC(2025, 0, 1), Date.UTC(2025, 0, 11)], [0, 500]);
    const annotations = [
      { x: Date.UTC(2025, 0, 2), label: "A <label>", detail: "touched ui/" },
      { x: Date.UTC(2025, 0, 8), label: "B", detail: "touched go/" },
      { x: Date.UTC(2025, 0, 5), label: "C", detail: "detail C" },
    ];
    const html = markers(annotations, { xScale: ts, height: 200 });
    const groups = html.match(/<g class="chart-marker[^"]*" tabindex="0">.*?<\/g>/g) || [];
    expect(groups.length).toBe(3);
    expect(groups[0]).not.toContain(" shown");
    expect(groups[1]).toContain('class="chart-marker shown"');
    expect(groups[1]).toContain(">B</text>");
    expect((html.match(/class="chart-marker shown"/g) || []).length).toBe(1);
    expect(html).toContain('stroke="var(--pine)"');
    expect(html).toContain('stroke-opacity="0.5"');
    expect(html).toContain("M 50 1 L 53 4 L 50 7 L 47 4 Z");
    expect(html).toContain("A &lt;label&gt;");

    const near = markers(annotations, { xScale: ts, height: 200, latestX: Date.UTC(2025, 0, 3) });
    const nearGroups = near.match(/<g class="chart-marker[^"]*" tabindex="0">.*?<\/g>/g) || [];
    expect(nearGroups[0]).toContain('class="chart-marker shown"');

    const tie = markers(
      [{ x: 0, label: "zero", detail: "" }, { x: 20, label: "twenty", detail: "" }],
      { xScale: linearScale([0, 20], [0, 200]), height: 100, latestX: 10 },
    );
    const tieGroups = tie.match(/<g class="chart-marker[^"]*" tabindex="0">.*?<\/g>/g) || [];
    expect(tieGroups[1]).toContain('class="chart-marker shown"');

    expect(markers([{ x: "2025-01-02", label: "iso", detail: "d" }], { xScale: { at: () => 10 }, height: 100 })).toContain("iso");
    expect(markers([{ x: new Date(Date.UTC(2025, 0, 2)), label: "date", detail: "" }], { xScale: ts, height: 100 })).toContain("date");
    expect(markers([{ x: null, label: "x", detail: "" }], { xScale: ts, height: 100 })).toBe("");
    expect(markers([null, { x: "bad", label: "bad" }], { xScale: ts, height: 100 })).toBe("");
    expect(markers(annotations, { xScale: { at: () => NaN }, height: 100 })).toBe("");
    expect(markers(null, { xScale: ts, height: 100 })).toBe("");
    expect(markers([], { xScale: ts, height: 100 })).toBe("");
    expect(markers(annotations, { height: 100 })).toBe("");
    expect(markers(annotations, { xScale: ts, height: 0 })).toBe("");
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
    markers([{ x: 1, label: "A", detail: "d" }, { x: 2, label: "B", detail: "e" }], { xScale, height: 100 }),
    directLabels([{ name: "A", colour: "var(--chart-pine-1)", y: 10 }], { height: 100, right: 100 }),
  ];
  for (const out of outputs) expect(String(out)).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
});
