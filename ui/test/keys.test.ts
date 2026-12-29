import { describe, expect, test } from "bun:test";
import { keyAction, shortcutHTML, shortcutMap } from "../src/keys";

const ev = (key: string, over: Record<string, unknown> = {}) => ({ key, ...over });

describe("shortcutMap", () => {
  test("every shipped binding maps to its action in board mode", () => {
    const map = shortcutMap();
    for (const entry of map) {
      for (const binding of entry.bindings) {
        const event = ev(binding.key, binding.mod ? { metaKey: true } : {});
        expect(keyAction(event, { mode: binding.mode || "board" })).toBe(entry.action);
      }
    }
  });

  test("no phantom keys map back to an action", () => {
    const map = shortcutMap();
    const bound = new Set<string>();
    for (const entry of map) for (const b of entry.bindings) bound.add(b.mod ? `Mod+${b.key}` : b.key);
    for (const key of ["x", "Space", "s", "[", "]", "g", "c"]) {
      expect(bound.has(key)).toBe(false);
      expect(keyAction(ev(key))).toBeNull();
    }
    expect(map.map((m) => m.action)).toEqual([
      "palette",
      "quick-open",
      "save",
      "focus-chat",
      "next",
      "prev",
      "next-column",
      "prev-column",
      "open",
      "escape",
      "close-report",
      "close-overview",
      "toggle-panel",
      "new-card",
      "zoom-in",
      "zoom-out",
      "zoom-reset",
      "help",
    ]);
  });

  test("overview mode maps Escape to close-overview and the overlay advertises closing the overview", () => {
    expect(keyAction(ev("Escape"), { mode: "overview" })).toBe("close-overview");
    expect(keyAction(ev("Escape"), { mode: "report" })).toBe("close-report");
    for (const key of ["j", "k", "ArrowDown", "h", "l", "ArrowRight", "Enter", "n", "+", "=", "-", "0"]) {
      expect(keyAction(ev(key), { mode: "overview" })).toBeNull();
    }
    expect(keyAction(ev("?"), { mode: "overview" })).toBe("help");
    expect(keyAction(ev("k", { metaKey: true }), { mode: "overview" })).toBe("palette");
    expect(shortcutHTML()).toContain("Close overview");
    expect(shortcutMap().find((b) => b.action === "close-overview")).toMatchObject({
      label: "Close overview",
      display: "Escape",
      bindings: [{ key: "Escape", mode: "overview" }],
    });
  });

  test("zoom keys are plain board keys and browser-modified zoom keys stay untouched", () => {
    expect(keyAction(ev("+"))).toBe("zoom-in");
    expect(keyAction(ev("="))).toBe("zoom-in");
    expect(keyAction(ev("-"))).toBe("zoom-out");
    expect(keyAction(ev("0"))).toBe("zoom-reset");
    expect(keyAction(ev("+", { metaKey: true }))).toBeNull();
    expect(keyAction(ev("=", { ctrlKey: true }))).toBeNull();
    expect(keyAction(ev("-", { ctrlKey: true }))).toBeNull();
    expect(keyAction(ev("0", { metaKey: true }))).toBeNull();
  });

  test("both meta-K and ctrl-K open the palette and modifiers suppress plain keys", () => {
    expect(keyAction(ev("k", { metaKey: true }))).toBe("palette");
    expect(keyAction(ev("k", { ctrlKey: true }))).toBe("palette");
    expect(keyAction(ev("l", { metaKey: true }))).toBe("focus-chat");
    expect(keyAction(ev("l", { ctrlKey: true }))).toBe("focus-chat");
    expect(keyAction(ev("l"))).toBe("next-column");
    expect(keyAction(ev("j", { metaKey: true }))).toBeNull();
    expect(keyAction(ev("j", { altKey: true }))).toBeNull();
    expect(keyAction({})).toBeNull();
    expect(keyAction(ev("j"), { mode: "board" })).toBe("next");
  });

  test("meta-backslash and ctrl-backslash toggle the panel and a plain backslash does nothing", () => {
    expect(keyAction(ev("\\", { metaKey: true }))).toBe("toggle-panel");
    expect(keyAction(ev("\\", { ctrlKey: true }))).toBe("toggle-panel");
    expect(keyAction(ev("\\"))).toBeNull();
    expect(keyAction(ev("\\", { metaKey: true }), { mode: "edit" })).toBe("toggle-panel");
    expect(shortcutMap().find((m) => m.action === "toggle-panel")?.display).toBe("⌘\\ / Ctrl-\\");
  });
});

describe("modes", () => {
  test("report view maps Escape to close-report and the overlay advertises closing the report", () => {
    expect(keyAction(ev("Escape"), { mode: "report" })).toBe("close-report");
    expect(keyAction(ev("Escape"), { mode: "board" })).toBe("escape");
    expect(keyAction(ev("j"), { mode: "report" })).toBe("next");
    const html = shortcutHTML();
    expect(html).toContain("Close report");
    expect(html).toContain("Escape");
  });

  test("edit and dialog modes suppress keys except Escape", () => {
    expect(keyAction(ev("j"), { mode: "edit" })).toBeNull();
    expect(keyAction(ev("n"), { mode: "dialog" })).toBeNull();
    expect(keyAction(ev("Escape"), { mode: "edit" })).toBe("escape");
    expect(keyAction(ev("Escape"), { mode: "dialog" })).toBe("escape");
  });

  test("fields suppress keys except Escape and palette arrows", () => {
    const input = { tagName: "INPUT" };
    expect(keyAction(ev("j", { target: input }), { mode: "board" })).toBeNull();
    expect(keyAction(ev("Escape", { target: input }), { mode: "board" })).toBe("escape");
    expect(keyAction(ev("ArrowDown", { target: input }), { mode: "palette" })).toBe("next");
    expect(keyAction(ev("ArrowUp", { target: input }), { mode: "palette" })).toBe("prev");
    expect(keyAction(ev("Enter", { target: input }), { mode: "palette" })).toBe("open");
    expect(keyAction(ev("x", { target: input }), { mode: "palette" })).toBeNull();
    expect(keyAction(ev("k", { metaKey: true }), { mode: "palette" })).toBe("palette");
    expect(keyAction(ev("j", { target: { isContentEditable: true } }), { mode: "board" })).toBeNull();
  });
});

describe("shortcutHTML", () => {
  test("contains exactly the shipped bindings and no deferred keys", () => {
    const html = shortcutHTML();
    for (const entry of shortcutMap()) {
      expect(html).toContain(entry.display);
      expect(html).toContain(entry.label);
    }
    expect(html.match(/class="keys-row"/g)?.length).toBe(shortcutMap().length);
    for (const label of ["Zoom in", "Zoom out", "Reset zoom"]) expect(html).toContain(label);
    for (const deferred of ["⌘Enter", "Space", "Peek", "then c"]) {
      expect(html).not.toContain(deferred);
    }
  });
});
