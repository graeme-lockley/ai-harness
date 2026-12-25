import { describe, expect, test } from "bun:test";
import {
  ACTION_ICON,
  SUB_ICON,
  TYPE_ICON,
  TYPE_WORD,
  actionAttempts,
  actionMark,
  attemptRungs,
  displayName,
  fill,
  gateSummary,
  occupancy,
  typeIcon,
  typeWord,
  wipText,
} from "../src/column";
import { icon } from "../src/icons";

const card = (id: string) => ({ id, title: id });

describe("column vocabulary", () => {
  test("displayName maps ids to display names", () => {
    expect(displayName("build")).toBe("Build");
    expect(displayName("menard-lang")).toBe("Menard Lang");
    expect(displayName("review_2")).toBe("Review 2");
    expect(displayName(undefined)).toBe("");
  });

  test("occupancy sums the four sub-columns", () => {
    const col = {
      ready: [card("a"), card("b")],
      doing: [card("c")],
      done: [],
      published: [card("d"), card("e")],
    };
    expect(occupancy(col)).toBe(5);
    expect(occupancy({ ready: [card("a")] })).toBe(1);
  });

  test("wipText prints a fraction and ∞ for unlimited", () => {
    const col = { wip: 3, ready: [card("a")], doing: [], done: [], published: [] };
    expect(wipText(col)).toBe("1 / 3");
    expect(wipText({ ...col, wip: null })).toBe("1 / ∞");
    expect(wipText({ ...col, wip: 0 })).toBe("1 / ∞");
  });

  test("fill is null without a limit and clamps at 100%", () => {
    const cards = [card("a"), card("b"), card("c")];
    expect(fill({ wip: null, ready: cards })).toBeNull();
    expect(fill({ wip: 0, ready: cards })).toBeNull();
    expect(fill({ wip: 3, ready: cards.slice(0, 2) })).toBe(67);
    expect(fill({ wip: 2, ready: cards })).toBe(100);
  });

  test("actionMark picks an icon per action type and nothing when absent", () => {
    expect(ACTION_ICON).toEqual({ agent: "sparkles", human: "hand", command: "terminal" });
    for (const action of ["agent", "human", "command"]) {
      const html = actionMark({ action });
      expect(html).toContain(`class="cact" aria-label="${action}"`);
      expect(html).toContain(icon(ACTION_ICON[action as keyof typeof ACTION_ICON]));
    }
    expect(actionMark({})).toBe("");
    expect(actionMark({ action: "robot" })).toBe("");
  });

  test("SUB_ICON names the state icon for each sub-column", () => {
    expect(SUB_ICON).toEqual({ ready: "circle", doing: "circle-dot", done: "check", published: "upload" });
  });

  test("gateSummary counts gates and says no gates when the list is empty", () => {
    expect(gateSummary({ gates: ["go", "ui-test"] })).toBe("gates 2: go, ui-test");
    expect(gateSummary({ gates: [] })).toBe("no gates");
    expect(gateSummary({})).toBe("no gates");
  });

  test("typeWord maps known types and falls back to display names", () => {
    expect(TYPE_WORD).toEqual({ agent: "Agent", human: "Human", command: "Command", card: "Card", llm: "LLM", keep: "Keep", land: "Land", coordinator: "Coordinator" });
    for (const [type, word] of Object.entries(TYPE_WORD)) expect(typeWord(type)).toBe(word);
    expect(typeWord("robot-arm")).toBe("Robot Arm");
    expect(typeWord("")).toBe("");
    expect(typeWord(undefined)).toBe("");
  });

  test("typeIcon maps the icon-bearing types and returns empty for the rest", () => {
    expect(TYPE_ICON).toEqual({ agent: "sparkles", human: "hand", command: "terminal", card: "list-checks", llm: "sparkles", land: "git-merge", coordinator: "circle-dot" });
    for (const [type, name] of Object.entries(TYPE_ICON)) expect(typeIcon(type)).toBe(name);
    expect(typeWord("coordinator")).toBe("Coordinator");
    expect(typeIcon("coordinator")).toBe("circle-dot");
    expect(typeIcon("keep")).toBe("");
    expect(typeIcon("robot")).toBe("");
    expect(typeIcon(undefined)).toBe("");
  });

  test("attemptRungs walks cumulative escalation ranges", () => {
    expect(
      attemptRungs({
        escalation: [
          { attempts: 3, model: "fast", description: "first pass" },
          { attempts: 1, model: "reasoning" },
        ],
      }),
    ).toEqual([
      { from: 1, to: 3, range: "1–3", model: "fast", description: "first pass" },
      { from: 4, to: 4, range: "4", model: "reasoning", description: "" },
    ]);
    expect(attemptRungs({ escalation: [{ attempts: 0, model: "fast" }] })).toEqual([
      { from: 1, to: 1, range: "1", model: "fast", description: "" },
    ]);
    expect(attemptRungs({ escalation: [] })).toEqual([]);
    expect(attemptRungs({})).toEqual([]);
    expect(attemptRungs(undefined)).toEqual([]);
  });

  test("actionAttempts sums a ladder or falls back to attempts and 1", () => {
    expect(actionAttempts({ escalation: [{ attempts: 3, model: "fast" }, { attempts: 2, model: "reasoning" }] })).toBe(5);
    expect(actionAttempts({ attempts: 4 })).toBe(4);
    expect(actionAttempts({ attempts: 0 })).toBe(1);
    expect(actionAttempts({})).toBe(1);
  });
});
