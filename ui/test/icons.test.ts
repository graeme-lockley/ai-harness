import { describe, expect, test } from "bun:test";
import { ICONS, icon } from "../src/icons";

describe("icons", () => {
  test("every icon in the subset is a 24-box, 1.5-stroke, currentColor drawing", () => {
    expect(Object.keys(ICONS).sort()).toEqual([
      "arrow-down",
      "arrow-right",
      "arrow-up",
      "bell",
      "chart-column",
      "check",
      "chevron-down",
      "chevron-right",
      "chevrons-up",
      "circle",
      "circle-dot",
      "copy",
      "corner-up-right",
      "file",
      "file-code",
      "file-diff",
      "files",
      "git-branch",
      "git-merge",
      "hand",
      "info",
      "link",
      "list-checks",
      "log-in",
      "map",
      "maximize",
      "message-square",
      "minus",
      "panel-left",
      "plus",
      "refresh-cw",
      "rotate-ccw",
      "send",
      "settings",
      "shield-check",
      "sparkles",
      "sticky-note",
      "terminal",
      "trash-2",
      "unplug",
      "upload",
      "x",
    ]);
    for (const name of Object.keys(ICONS)) {
      expect(ICONS[name].length).toBeGreaterThan(0);
      const svg = icon(name);
      expect(svg).toContain('viewBox="0 0 24 24"');
      expect(svg).toContain('fill="none"');
      expect(svg).toContain('stroke="currentColor"');
      expect(svg).toContain('stroke-width="1.5"');
      expect(svg).toContain('stroke-linecap="round"');
      expect(svg).toContain('stroke-linejoin="round"');
      expect(svg.startsWith("<svg ")).toBe(true);
      expect(svg.endsWith("</svg>")).toBe(true);
    }
  });

  test("icon() sizes the svg and appends classes", () => {
    const plain = icon("circle");
    expect(plain).toContain('width="16"');
    expect(plain).toContain('height="16"');
    expect(plain).toContain('class="lucide lucide-circle"');
    const sized = icon("bell", { size: 14, cls: "awaiting" });
    expect(sized).toContain('width="14"');
    expect(sized).toContain('height="14"');
    expect(sized).toContain('class="lucide lucide-bell awaiting"');
  });

  test("log-in is in the subset", () => {
    expect(ICONS["log-in"]).toContain("<path");
    expect(icon("log-in")).toContain('class="lucide lucide-log-in"');
  });

  test("icon() rejects an unknown name", () => {
    expect(() => icon("nope")).toThrow(/unknown icon/);
  });
});
