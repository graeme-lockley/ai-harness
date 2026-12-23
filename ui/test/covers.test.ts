import { describe, expect, test } from "bun:test";
import { appendTail, lastLogLine, taskGraph, taskProgress } from "../src/covers";

describe("covers vocabulary", () => {
  const body = [
    "## Scope",
    "",
    "Intro",
    "",
    "## Task graph",
    "",
    "```mermaid",
    "flowchart TD",
    '    A["one"] --> B["two"]',
    "```",
    "",
    "## Tasks",
    "",
    "- [x] one",
    "- [X] two",
    "- [ ] three",
    "",
    "## Risks",
    "",
    "- [ ] outside tasks",
  ].join("\n");

  test("taskGraph extracts the mermaid fence inside the Task graph section verbatim", () => {
    expect(taskGraph(body)).toBe('flowchart TD\n    A["one"] --> B["two"]');
    expect(taskGraph("## Task graph\n\n```mermaid\ngraph TD\n  X-->Y\n```\n")).toBe("graph TD\n  X-->Y");
    expect(taskGraph("## task graph\n``` mermaid \nA-->B\n```")).toBe("A-->B");
  });

  test("taskGraph is null when the heading, fence or body is missing", () => {
    expect(taskGraph(undefined)).toBeNull();
    expect(taskGraph("")).toBeNull();
    expect(taskGraph("## Tasks\n- [ ] one")).toBeNull();
    expect(taskGraph("## Task graph\n\nno fence here")).toBeNull();
    expect(taskGraph("## Task graph\n\n```mermaid\ngraph TD\nA-->B")).toBeNull();
  });

  test("taskGraph ignores a mermaid block under another heading", () => {
    const other = "## Plan\n\n```mermaid\ngraph TD\nA-->B\n```\n\n## Tasks\n- [ ] one";
    expect(taskGraph(other)).toBeNull();
    const withText = "## Task graph\n\nSome prose\n\n```js\nconst x = 1;\n```";
    expect(taskGraph(withText)).toBeNull();
  });

  test("taskGraph returns raw source unsanitised so escaping happens in coverHTML", () => {
    const hostile = "## Task graph\n```mermaid\ngraph TD\n  A[\"<img src=x onerror=1>\"]\n```";
    expect(taskGraph(hostile)).toContain("<img src=x onerror=1>");
  });

  test("taskProgress counts ticked and open checkboxes under Tasks", () => {
    expect(taskProgress(body)).toEqual({ done: 2, total: 3 });
    expect(taskProgress("## Tasks\n- [x] a\n- [ ] b\n- [ ] c")).toEqual({ done: 1, total: 3 });
    expect(taskProgress("## Tasks\n- [X] a")).toEqual({ done: 1, total: 1 });
  });

  test("taskProgress is null without a Tasks section or checklist items", () => {
    expect(taskProgress(undefined)).toBeNull();
    expect(taskProgress("")).toBeNull();
    expect(taskProgress("## Scope\n- [x] a")).toBeNull();
    expect(taskProgress("## Tasks\njust prose\n* not a checkbox")).toBeNull();
  });

  test("lastLogLine takes the last non-empty line and handles empties", () => {
    expect(lastLogLine("first\nsecond\n\n")).toBe("second");
    expect(lastLogLine("only line")).toBe("only line");
    expect(lastLogLine("  padded  \n")).toBe("padded");
    expect(lastLogLine("")).toBeNull();
    expect(lastLogLine("   \n\t\n")).toBeNull();
    expect(lastLogLine(undefined)).toBeNull();
  });

  test("lastLogLine truncates only past max", () => {
    const atBoundary = "a".repeat(80);
    expect(lastLogLine(atBoundary)).toBe(atBoundary);
    expect(lastLogLine("a".repeat(81))).toBe(`${"a".repeat(80)}…`);
    expect(lastLogLine("abcdef", { max: 3 })).toBe("abc…");
    expect(lastLogLine("abc", { max: 3 })).toBe("abc");
  });

  test("appendTail keeps the last max chars across appends", () => {
    expect(appendTail("", "hello")).toBe("hello");
    expect(appendTail("hello", " world")).toBe("hello world");
    expect(appendTail("abcdef", "ghij", { max: 5 })).toBe("fghij");
    expect(appendTail("keepme", "", { max: 3 })).toBe("pme");
    expect(appendTail(undefined, "x")).toBe("x");
    expect(appendTail("tail", undefined, { max: 2 })).toBe("il");
  });
});
