import { describe, expect, test } from "bun:test";
import {
  emptyBoardsHTML,
  inspectErrorText,
  inspectSummary,
  normalizeProjectInput,
  projectErrorText,
  projectInputError,
  registeredChoice,
} from "../src/addproject";

describe("normalizeProjectInput", () => {
  test("normalizeProjectInput accepts the documented GitHub forms", () => {
    expect(normalizeProjectInput("  acme/tools  ")).toBe("https://github.com/acme/tools");
    expect(normalizeProjectInput("acme/tools.git")).toBe("https://github.com/acme/tools.git");
    expect(normalizeProjectInput("acme/tools/")).toBe("https://github.com/acme/tools/");
    expect(normalizeProjectInput("github.com/acme/tools")).toBe("https://github.com/acme/tools");
    expect(normalizeProjectInput("www.github.com/acme/tools")).toBe("https://github.com/acme/tools");
    expect(normalizeProjectInput("GitHub.com/acme/tools")).toBe("https://github.com/acme/tools");
    expect(normalizeProjectInput("https://github.com/acme/tools")).toBe("https://github.com/acme/tools");
    expect(normalizeProjectInput("http://github.com/acme/tools")).toBe("http://github.com/acme/tools");
    expect(normalizeProjectInput("   ")).toBe("");
    expect(normalizeProjectInput(null)).toBe("");
    expect(normalizeProjectInput("/tmp/repo")).toBe("/tmp/repo");
    expect(normalizeProjectInput("acme/tools/extra")).toBe("acme/tools/extra");
    expect(normalizeProjectInput("acme/tools?x=1")).toBe("https://github.com/acme/tools?x=1");
  });

  test("normalizeProjectInput preserves credentials for validation to reject", () => {
    expect(normalizeProjectInput("https://bob:s3cret@github.com/acme/tools")).toBe(
      "https://bob:s3cret@github.com/acme/tools",
    );
    expect(normalizeProjectInput("bob@github.com/acme/tools")).toBe("bob@github.com/acme/tools");
  });
});

describe("projectInputError", () => {
  test("projectInputError rejects malformed and unsafe input without echoing it", () => {
    const blank = "Enter a GitHub repository, for example owner/repo.";
    const bad = "Use a GitHub repository like owner/repo or https://github.com/owner/repo.";
    expect(projectInputError("")).toBe(blank);
    expect(projectInputError("   ")).toBe(blank);
    expect(projectInputError("owner/repo")).toBe("");
    expect(projectInputError("github.com/acme/tools.git")).toBe("");
    expect(projectInputError("https://GitHub.com/acme/tools/")).toBe("");
    for (const raw of [
      "https://gitlab.com/acme/tools",
      "http://github.com/acme/tools",
      "https://bob:s3cret@github.com/acme/tools",
      "https://@github.com/acme/tools",
      "https://github.com/acme/tools?x=1",
      "https://github.com/acme/tools#readme",
      "https://github.com/acme/tools/tree/main",
      "https://github.com/acme",
      "https://github.com/ac me/tools",
      "https://github.com/acme/tools%20",
      "https://github.com/acme/..",
      "https://github.com/acme/.",
      "https://github.com/acme/.git",
      "https://github.com/acme/tools//",
      "https://github.com:443/acme/tools",
      "/tmp/repo",
      "acme/tools/extra",
      "not a repo",
      "://bad",
    ]) {
      const err = projectInputError(raw);
      expect(err).toBe(bad);
      expect(err).not.toContain("s3cret");
      expect(err).not.toContain(raw);
    }
  });
});

describe("inspectSummary", () => {
  test("inspectSummary reports blocked harness states in precedence order", () => {
    const missing = "This repository is not an ai-harness project yet: add .ai-harness/harness.yaml on main.";
    expect(inspectSummary(null)).toBe("");
    expect(inspectSummary({ main: false, harness: "missing", registered: true })).toBe(
      "This repository has no main branch. Push main and try again.",
    );
    expect(inspectSummary({ main: true, harness: "missing" })).toBe(missing);
    expect(inspectSummary({ main: true, harness: "invalid", errors: ["harness.yaml: bad", "missing board"] })).toBe(
      "This repository's harness.yaml is invalid: harness.yaml: bad; missing board",
    );
    expect(inspectSummary({ main: true, harness: "invalid", errors: [] })).toBe(
      "This repository's harness.yaml is invalid: check .ai-harness/harness.yaml on main.",
    );
    expect(inspectSummary({ main: true, harness: "invalid" })).toBe(
      "This repository's harness.yaml is invalid: check .ai-harness/harness.yaml on main.",
    );
    expect(inspectSummary({ main: true, harness: "valid", registered: true })).toBe("");
    expect(inspectSummary({ main: true, harness: "valid", registered: false })).toBe("");
  });
});

describe("error copy", () => {
  test("inspectErrorText and projectErrorText map codes to actionable copy", () => {
    const url = "Use a GitHub repository like owner/repo or https://github.com/owner/repo.";
    const blank = "Enter a GitHub repository, for example owner/repo.";
    const store = "The harness store is unavailable. Check the server and try again.";
    const missing = "This repository is not an ai-harness project yet: add .ai-harness/harness.yaml on main.";
    const invalid = "This repository's harness.yaml is invalid. Fix .ai-harness/harness.yaml on main and try again.";
    expect(inspectErrorText("invalid_url: https://bob:s3cret@github.com/acme/tools")).toBe(url);
    expect(inspectErrorText("invalid_request: body must be JSON {\"url\": \"...\"}")).toBe(blank);
    expect(inspectErrorText("store_unavailable: the store is not open")).toBe(store);
    expect(inspectErrorText("git_failed: git failed: fatal: repository not found")).toBe(
      "Could not reach the repository: fatal: repository not found",
    );
    expect(inspectErrorText("git_failed: fatal: offline")).toBe("Could not reach the repository: fatal: offline");
    expect(projectErrorText("not_a_harness_project: missing")).toBe(missing);
    expect(projectErrorText("invalid_harness_config: bad yaml")).toBe(invalid);
    expect(projectErrorText("unknown_project: gone")).toBe(
      "The project is no longer registered. Reload the board and try again.",
    );
    expect(inspectErrorText("unknown_project: gone")).toBe(
      "The project is no longer registered. Reload the board and try again.",
    );
    expect(inspectErrorText("weird: detail")).toBe(
      "Could not inspect the repository. Check the server log and try again.",
    );
    expect(projectErrorText("weird: detail")).toBe("Could not add the project. Check the server log and try again.");
    expect(projectErrorText({ code: "git_failed", message: "git failed: timeout" })).toBe(
      "Could not reach the repository: timeout",
    );
    expect(projectErrorText({ code: "invalid_url" })).toBe(url);
    expect(projectErrorText({ message: "not_a_harness_project: missing" })).toBe(missing);
    expect(projectErrorText("")).toBe("Could not add the project. Check the server log and try again.");
    expect(projectErrorText(null)).toBe("Could not add the project. Check the server log and try again.");
  });
});

describe("registeredChoice", () => {
  test("registeredChoice selects the first board", () => {
    expect(registeredChoice({ name: "acme/tools", boards: ["build"] }, ["build", "ideation"])).toEqual({
      project: "acme/tools",
      board: "build",
    });
    expect(registeredChoice({ name: "acme/tools" }, [])).toBeNull();
    expect(registeredChoice({ name: "acme/tools" }, null)).toBeNull();
    expect(registeredChoice({ name: "" }, ["build"])).toBeNull();
    expect(registeredChoice(null, ["build"])).toBeNull();
    expect(registeredChoice(undefined, ["build"])).toBeNull();
  });
});

describe("emptyBoardsHTML", () => {
  test("emptyBoardsHTML uses the non-italic palette empty state", () => {
    expect(emptyBoardsHTML()).toBe(
      '<p class="empty">Nothing is served. Add a project from the command palette (⌘K).</p>',
    );
    expect(emptyBoardsHTML()).not.toContain("<button");
    expect(emptyBoardsHTML()).not.toContain("italic");
  });
});
