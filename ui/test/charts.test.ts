import { describe, expect, test } from "bun:test";
import {
  COMPARE_DASH,
  COMPARE_OPACITY,
  THIN_SPACE,
  bandScale,
  crossesYear,
  formatCount,
  formatDate,
  formatDuration,
  formatPercent,
  linearScale,
  niceTicks,
  outcomeColour,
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

test("no string returned by charts contains a hex colour", () => {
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
  ];
  for (const out of outputs) expect(String(out)).not.toMatch(/#[0-9a-fA-F]{3,8}\b/);
});
