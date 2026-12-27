import { describe, expect, test } from "bun:test";
import { readFileSync } from "node:fs";
import {
  applyErrorText,
  commandsHTML,
  defaultPreferences,
  finishErrorText,
  needsSetupCopy,
  nextStep,
  pollDecision,
  pollErrorText,
  preferenceError,
  preferencesPayload,
  prefsFromProposal,
  proposalFilesHTML,
  safeCompareURL,
  setupActionsHTML,
  setupActivityHTML,
  setupActivityStatus,
  setupBodyHTML,
  setupElapsedText,
  setupError,
  setupPhaseText,
  setupStartState,
  setupTitle,
  startErrorText,
} from "../src/setupwizard";

const inspect = { name: "acme/tools", url: "https://github.com/acme/tools", harness: "missing", main: true };
const readyProposal = {
  board: "build",
  integration: "branch",
  commands: [
    { name: "test", command: "bun test", evidence: "package.json scripts.test" },
    { name: "lint", command: "bun run lint", evidence: "eslint config" },
  ],
  files: [
    { path: ".ai-harness/harness.yaml", content: "boards: [build]\n" },
    { path: ".ai-harness/boards/build.board.yaml", content: "id: build\n" },
  ],
  notes: ["Uses the repository test script."],
};

function atReady() {
  let s = setupStartState(inspect, 1);
  s = nextStep(s, "start");
  s = nextStep(s, { type: "started", token: s.token, session: { id: "s1", state: "running" } });
  return nextStep(s, { type: "polled", token: s.token, session: { id: "s1", state: "ready", proposal: readyProposal } });
}

function atApplied() {
  let s = atReady();
  return nextStep(s, {
    type: "applied",
    token: s.token,
    result: {
      branch: "harness-setup-s1",
      commit: "abc123",
      compare_url: "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1",
    },
  });
}

describe("preferences", () => {
  test("defaultPreferences starts at build and branch", () => {
    expect(defaultPreferences()).toEqual({
      board: "build",
      integration: "branch",
      commands: { test: "", build: "", lint: "", format: "" },
    });
    expect(defaultPreferences()).not.toBe(defaultPreferences());
  });

  test("preferenceError validates board and integration", () => {
    expect(preferenceError(defaultPreferences())).toBe("");
    expect(preferenceError({ ...defaultPreferences(), board: "  " })).toBe("Enter a board id.");
    expect(preferenceError({ ...defaultPreferences(), board: undefined })).toBe("Enter a board id.");
    expect(preferenceError({ ...defaultPreferences(), integration: "trunk" })).toBe(
      "Integration must be branch or main.",
    );
    expect(preferenceError({ ...defaultPreferences(), integration: "main" })).toBe("");
    expect(preferenceError(null)).toBe("Enter a board id.");
  });

  test("preferencesPayload trims board/integration and sends non-blank command overrides verbatim", () => {
    const form = {
      board: " build ",
      integration: " branch ",
      commands: { test: "  bun test  ", build: "  ", lint: "bun run lint", format: "" },
    };
    expect(preferencesPayload(form)).toEqual({
      board: "build",
      integration: "branch",
      commands: { test: "  bun test  ", lint: "bun run lint" },
    });
    expect(preferencesPayload(null)).toEqual({ board: "", integration: "", commands: {} });
  });

  test("prefsFromProposal prefills board, integration and known commands", () => {
    expect(prefsFromProposal(readyProposal)).toEqual({
      board: "build",
      integration: "branch",
      commands: { test: "bun test", build: "", lint: "bun run lint", format: "" },
    });
    expect(prefsFromProposal({ board: "b", integration: "main", commands: [{ name: "unknown", command: "x" }, null] })).toEqual({
      board: "b",
      integration: "main",
      commands: { test: "", build: "", lint: "", format: "" },
    });
    expect(prefsFromProposal({ commands: [{ name: "build" }] }).commands.build).toBe("");
    expect(prefsFromProposal(null)).toEqual(defaultPreferences());
  });
});

describe("state machine", () => {
  test("setupStartState initializes needs with inspect identity", () => {
    const state = setupStartState({ project: { name: "acme/tools" } }, 7);
    expect(state).toMatchObject({
      step: "needs",
      project: "acme/tools",
      url: "",
      harness: "",
      sessionId: "",
      session: null,
      pending: "",
      error: "",
      result: null,
      token: 7,
      closed: false,
    });
    expect(setupStartState(null).project).toBe("");
    expect(setupStartState(inspect).token).toBe(0);
  });

  test("nextStep walks needs, prompts, polling, review, apply, merge and registration", () => {
    let s = setupStartState(inspect, 1);
    expect(nextStep(s, "start").step).toBe("prompts");
    const token = nextStep(s, "start").token;
    s = nextStep(s, "start");
    expect(nextStep(s, { type: "starting", token }).pending).toBe("start");
    s = nextStep(s, { type: "started", token, session: { id: "s1", state: "running" } });
    expect(s.step).toBe("inspecting");
    expect(s.sessionId).toBe("s1");
    expect(s.token).toBe(token + 1);
    expect(s.pending).toBe("");
    const pollToken = s.token;

    s = nextStep(s, { type: "polled", token: pollToken, session: { id: "s1", state: "running" } });
    expect(s.step).toBe("inspecting");
    expect(s.pending).toBe("");
    expect(s.error).toBe("");

    s = nextStep(s, { type: "polled", token: pollToken, session: { id: "s1", state: "ready", proposal: readyProposal } });
    expect(s.step).toBe("review");
    expect(s.session.proposal).toEqual(readyProposal);
    expect(s.error).toBe("");

    expect(nextStep(s, { type: "apply" }).pending).toBe("apply");
    expect(nextStep(s, { type: "applying" }).pending).toBe("apply");
    const applied = nextStep(s, {
      type: "applied",
      result: { branch: "harness-setup-s1", commit: "abc", compare_url: "https://github.com/acme/tools/compare/main...harness-setup-s1?expand=1" },
    });
    expect(applied.step).toBe("applied");
    expect(applied.result.branch).toBe("harness-setup-s1");
    expect(applied.pending).toBe("");
    expect(nextStep(applied, { type: "check" }).pending).toBe("finish");
    expect(nextStep(applied, { type: "finish" }).pending).toBe("finish");
    const failed = nextStep(applied, { type: "finish_failed", error: "not_merged: nope" });
    expect(failed.step).toBe("applied");
    expect(failed.error).toBe("The setup branch is not on main yet. Merge the pull request, then check again.");
    const done = nextStep(failed, { type: "registered", project: { name: "acme/tools" } });
    expect(done.closed).toBe(true);
    expect(nextStep(done, { type: "finish_failed", error: "boom" })).toBe(done);
  });

  test("start_failed, apply_failed, poll error retry and failed sessions stay safe", () => {
    let s = nextStep(setupStartState(inspect, 1), "start");
    s = nextStep(s, { type: "start_failed", error: "invalid_url: https://user:secret@github.com/acme/tools" });
    expect(s.step).toBe("prompts");
    expect(s.error).toContain("Use a GitHub repository");
    expect(s.error).not.toContain("secret");

    s = nextStep(s, { type: "started", token: s.token, sessionId: "s2", session: { id: "s2", state: "running" } });
    const pollToken = s.token;
    s = nextStep(s, { type: "poll_failed", token: pollToken, error: new TypeError("Failed to fetch") });
    expect(s.sessionId).toBe("s2");
    expect(s.step).toBe("inspecting");
    expect(s.error).toContain("Could not reach the harness server");
    const retried = nextStep(s, { type: "retry_poll", token: pollToken });
    expect(retried.error).toBe("");
    expect(retried.token).toBe(pollToken + 1);
    expect(retried.sessionId).toBe("s2");

    const ready = atReady();
    const applyFailed = nextStep(ready, { type: "apply_failed", error: "main_changed: moved" });
    expect(applyFailed.step).toBe("review");
    expect(applyFailed.error).toContain("Main changed");

    let failed = setupStartState(inspect, 1);
    failed = nextStep(failed, "start");
    failed = nextStep(failed, { type: "started", token: failed.token, session: { id: "s3", state: "running" } });
    const tok = failed.token;
    failed = nextStep(failed, { type: "failed", token: tok, reason: "agent_failed" });
    expect(failed.step).toBe("inspecting");
    expect(failed.session.state).toBe("failed");
    expect(failed.error).toContain("setup agent could not produce a proposal");
    const withSession = nextStep(
      { ...failed, error: "" },
      { type: "failed", token: tok, session: { id: "s3", state: "failed", error: "secret_detected" } },
    );
    expect(withSession.error).toContain("contained a secret");
    expect(nextStep(failed, { type: "failed", token: tok, session: { id: "s3", state: "failed" } }).error).toBeTruthy();
    const failedNoSession = nextStep(
      { ...failed, session: null, error: "" },
      { type: "failed", token: tok, session: { id: "s3", state: "failed", error: "clone_failed" } },
    );
    expect(failedNoSession.error).toContain("could not be cloned");
  });

  test("event aliases and direct poll states are accepted", () => {
    let s = setupStartState(inspect, 1);
    s = nextStep(s, "start");
    const tok = s.token;
    s = nextStep(s, { type: "started", token: tok, session: { id: "s1", state: "running" } });
    const pollTok = s.token;
    expect(nextStep(s, { type: "running", token: pollTok, sessionId: "s9" }).sessionId).toBe("s9");
    const ready = nextStep(s, { type: "ready", token: pollTok, proposal: readyProposal, sessionId: "s9" });
    expect(ready.step).toBe("review");
    expect(ready.session.proposal).toEqual(readyProposal);
    expect(ready.sessionId).toBe("s9");

    let s2 = setupStartState(inspect, 1);
    s2 = nextStep(s2, "start");
    s2 = nextStep(s2, { type: "started", token: s2.token, session: { id: "s2", state: "running" } });
    expect(nextStep(s2, { type: "session", token: s2.token, session: { id: "s2", state: "stop" } })).toBe(s2);
    expect(nextStep(s2, { type: "poll", token: s2.token, session: null })).toBe(s2);
    expect(nextStep(s2, { type: "polled", token: s2.token, session: { id: "s2", state: "failed", error: "bash_syntax" } }).error).toContain("shell syntax");
    expect(nextStep(s2, { type: "failed", token: s2.token, error: "agent_failed" }).session).toMatchObject({ state: "failed" });
    expect(nextStep(setupStartState(inspect, 1), { type: "polled", token: 1, session: { state: "running" } }).step).toBe("needs");
    expect(nextStep(s2, { type: "start", token: s2.token })).toBe(s2);
  });

  test("applied result accepts session or top-level fields", () => {
    const ready = atReady();
    const fromSession = nextStep(ready, {
      type: "applied",
      session: { id: "s1", branch: "harness-setup-s1", commit: "c", compare_url: "u" },
    });
    expect(fromSession.result).toEqual({ branch: "harness-setup-s1", commit: "c", compare_url: "u" });
    const fromEvent = nextStep(ready, { type: "applied", branch: "b", commit: "c", compare_url: "u" });
    expect(fromEvent.result).toEqual({ branch: "b", commit: "c", compare_url: "u" });
    const empty = nextStep(ready, { type: "applied" });
    expect(empty.result).toBeNull();
    expect(nextStep(ready, { type: "applied", result: { compareUrl: "u" } }).result).toEqual({
      branch: "",
      commit: "",
      compare_url: "u",
    });
  });

  test("edit cancels the old session, prefills prompts and invalidates stale work", () => {
    let s = atReady();
    const tok = s.token;
    const edited = nextStep(s, { type: "edit", token: tok });
    expect(edited.step).toBe("prompts");
    expect(edited.prefs.board).toBe("build");
    expect(edited.prefs.commands.test).toBe("bun test");
    expect(edited.cancelSessionId).toBe("s1");
    expect(edited.token).toBe(tok + 1);
    expect(nextStep(s, { type: "applied", token: tok - 1, result: {} }).step).toBe("review");

    let inspecting = setupStartState(inspect, 1);
    inspecting = nextStep(inspecting, "start");
    inspecting = nextStep(inspecting, { type: "started", token: inspecting.token, session: { id: "s1", state: "running" } });
    const fromFailed = nextStep(inspecting, { type: "edit", token: inspecting.token });
    expect(fromFailed.step).toBe("prompts");
    expect(fromFailed.prefs).toEqual(defaultPreferences());
    expect(nextStep(fromFailed, "edit")).toBe(fromFailed);

    let applied = atApplied();
    expect(nextStep(applied, "edit")).toBe(applied);
    applied = nextStep(applied, { type: "close" });
    expect(applied.closed).toBe(true);
    expect(applied.pending).toBe("");
  });

  test("nextStep ignores stale tokens and closed states", () => {
    let s = setupStartState(inspect, 2);
    expect(nextStep(s, { type: "start", token: 1 })).toBe(s);
    expect(nextStep(s, { type: "unknown" })).toBe(s);
    expect(nextStep(s, null)).toBe(s);
    expect(nextStep(null, "start")).toBeNull();
    s = nextStep(s, "start");
    expect(s.step).toBe("prompts");
    const stale = nextStep(s, { type: "started", token: 1, session: { id: "s1" } });
    expect(stale).toBe(s);
    s = nextStep(s, { type: "started", token: s.token, session: { id: "s1", state: "running" } });
    s = nextStep(s, { type: "close" });
    expect(s.closed).toBe(true);
    const closedAt = s;
    expect(nextStep(closedAt, { type: "started", token: s.token + 1 })).toBe(closedAt);
    expect(nextStep(closedAt, "close")).toBe(closedAt);
  });

  test("cancel request and ignored transitions leave state alone", () => {
    let s = setupStartState(inspect, 1);
    expect(nextStep(s, { type: "starting" })).toBe(s);
    expect(nextStep(s, { type: "start_failed", error: "x" })).toBe(s);
    expect(nextStep(s, { type: "running" })).toBe(s);
    expect(nextStep(s, { type: "ready" })).toBe(s);
    expect(nextStep(s, { type: "failed" })).toBe(s);
    expect(nextStep(s, { type: "poll_failed", error: "x" })).toBe(s);
    expect(nextStep(s, { type: "retry_poll" })).toBe(s);
    expect(nextStep(s, { type: "apply" })).toBe(s);
    expect(nextStep(s, { type: "applying" })).toBe(s);
    expect(nextStep(s, { type: "applied" })).toBe(s);
    expect(nextStep(s, { type: "apply_failed", error: "x" })).toBe(s);
    expect(nextStep(s, { type: "check" })).toBe(s);
    expect(nextStep(s, { type: "finish_failed", error: "x" })).toBe(s);
    expect(nextStep(s, { type: "registered" })).toBe(s);
    expect(nextStep(s, { type: "cancel_request" }).pending).toBe("cancel");
    const cancelling = nextStep(s, { type: "cancel_request" });
    expect(nextStep(cancelling, { type: "cancel_request" })).toBe(cancelling);
    expect(nextStep(s, { type: "start" }).step).toBe("prompts");
    const prompts = nextStep(s, { type: "start" });
    expect(nextStep(prompts, { type: "start" }).pending).toBe("start");
    expect(nextStep(prompts, { type: "starting" }).pending).toBe("start");
  });

  test("pollDecision maps session states", () => {
    expect(pollDecision({ state: "running" })).toBe("continue");
    expect(pollDecision({ state: "ready" })).toBe("review");
    expect(pollDecision({ state: "failed" })).toBe("failed");
    expect(pollDecision({ state: "applied" })).toBe("stop");
    expect(pollDecision(null)).toBe("stop");
  });
});

describe("copy and errors", () => {
  test("needsSetupCopy names missing and invalid harness config and the flow", () => {
    const missing = needsSetupCopy({ harness: "missing" });
    expect(missing).toContain("missing .ai-harness/harness.yaml");
    expect(missing).toContain("setup branch");
    expect(missing).toContain("merge");
    expect(missing).toContain("registering");
    const invalid = needsSetupCopy({ harness: "invalid" });
    expect(invalid).toContain("invalid");
    expect(invalid).toContain(".ai-harness/harness.yaml");
    expect(needsSetupCopy(null)).toContain("needs .ai-harness/harness.yaml");
  });

  test("error helpers map codes, network failures and unknown errors without echoing secrets", () => {
    expect(startErrorText("invalid_url: https://bob:s3cret@github.com/acme/tools")).toBe(
      "Use a GitHub repository like owner/repo or https://github.com/owner/repo.",
    );
    expect(startErrorText("already_registered: x")).toContain("already registered");
    expect(startErrorText("no_main: x")).toContain("no main branch");
    expect(startErrorText("setup_in_progress: x")).toContain("already running");
    expect(startErrorText("unknown_setup: x")).toContain("session has ended");
    expect(startErrorText("invalid_state: x")).toContain("no longer valid");
    expect(startErrorText("main_changed: x")).toContain("Main changed");
    expect(startErrorText("invalid_proposal: x")).toContain("no longer validates");
    expect(startErrorText("not_a_harness_project: x")).toContain("Merge the setup branch");
    expect(startErrorText("invalid_harness_config: x")).toContain("merged harness.yaml is invalid");
    expect(startErrorText("git_failed: fatal: https://bob:s3cret@github.com/acme/tools")).toBe(
      "Git could not reach or update the repository. Check the server log and try again.",
    );
    expect(startErrorText("store_unavailable: x")).toContain("store is unavailable");
    expect(startErrorText("internal: x")).toContain("could not complete setup");
    expect(startErrorText("invalid_request: x")).toContain("valid board id");
    expect(startErrorText("agent_failed")).toContain("setup agent could not produce a proposal");
    expect(startErrorText("failed: secret_detected")).toContain("contained a secret");
    expect(startErrorText({ code: "git_failed", message: "https://bob:s3cret@github.com/acme/tools" })).not.toContain(
      "s3cret",
    );
    expect(startErrorText("TypeError: Failed to fetch")).toContain("Could not reach the harness server");
    expect(startErrorText(new TypeError("anything"))).toContain("Could not reach the harness server");
    expect(startErrorText("network error")).toContain("Could not reach the harness server");
    expect(startErrorText("weird: https://bob:s3cret@github.com/acme/tools")).toBe(
      "Could not start the setup. Check the server log and try again.",
    );
    expect(startErrorText(null)).not.toContain("null");
    expect(startErrorText({ message: "invalid_url: bad" })).toContain("Use a GitHub repository");
    expect(startErrorText({})).toContain("Could not start the setup");
    expect(pollErrorText("x")).toContain("Could not check setup progress");
    expect(pollErrorText("agent_failed")).toContain("setup agent could not produce a proposal");
    expect(pollErrorText("git_failed: nope")).toContain("Git could not reach");
    expect(applyErrorText("main_changed: x")).toContain("Main changed");
    expect(applyErrorText("x")).toContain("Could not apply the setup branch");
    expect(finishErrorText("invalid_harness_config: x")).toContain("merged harness.yaml is invalid");
    expect(finishErrorText("x")).toContain("Could not check the merge");
    expect(finishErrorText(null)).toContain("Could not check the merge");
  });

  test("finishErrorText gives the not_merged copy", () => {
    expect(finishErrorText("not_merged: main has no .ai-harness/harness.yaml")).toBe(
      "The setup branch is not on main yet. Merge the pull request, then check again.",
    );
    expect(finishErrorText({ code: "not_merged", message: "missing" })).toBe(
      "The setup branch is not on main yet. Merge the pull request, then check again.",
    );
  });
});

describe("markup", () => {
  test("proposal files and commands escape markup", () => {
    const files = [
      { path: "z.yaml", content: "<script>alert(1)</script>" },
      { path: "a.yaml", content: "& <img src=x onerror=alert(1)>" },
    ];
    const copy = [...files];
    const html = proposalFilesHTML(files);
    expect(html).toContain("&lt;script&gt;alert(1)&lt;/script&gt;");
    expect(html).not.toContain("<script>");
    expect(html).not.toContain("<img");
    expect(html.indexOf("a.yaml")).toBeLessThan(html.indexOf("z.yaml"));
    expect(files).toEqual(copy);
    expect(proposalFilesHTML([])).toContain("No files proposed.");
    expect(proposalFilesHTML(null)).toContain("No files proposed.");
    expect(proposalFilesHTML([{ path: "a", content: "x" }, { path: "a", content: "y" }])).toContain("setup-file");

    const commands = commandsHTML([
      { name: "<b>test</b>", command: "echo <x>", evidence: "& evidence" },
      null,
    ]);
    expect(commands).toContain("&lt;b&gt;test&lt;/b&gt;");
    expect(commands).toContain("<code>echo &lt;x&gt;</code>");
    expect(commands).toContain("&amp; evidence");
    expect(commands).not.toContain("<b>test</b>");
    expect(commandsHTML([])).toContain("No inferred commands.");
    expect(commandsHTML(null)).toContain("No inferred commands.");
  });

  test("setupTitle and bodies escape state and render each step", () => {
    let s = setupStartState({ ...inspect, project: undefined, name: "<img src=x>" }, 1);
    expect(setupTitle(s)).toContain("&lt;img src=x&gt;");
    expect(setupTitle(s)).not.toContain("<img");
    const needs = setupBodyHTML(s);
    expect(needs).toContain("setup-copy");
    expect(needs).toContain("&lt;img src=x&gt;");

    s = nextStep(s, "start");
    expect(setupTitle(s)).toContain("Choose setup preferences");
    const prompts = setupBodyHTML(s);
    expect(prompts).toContain('id="setup-board"');
    expect(prompts).toContain('value="build"');
    expect(prompts).toContain('value="branch" selected');
    const mainPrefs = { ...defaultPreferences(), board: "<b>", integration: "main", commands: { test: "a&b" } };
    const mainPrompts = setupBodyHTML({ ...s, prefs: mainPrefs, pending: "start" });
    expect(mainPrompts).toContain("&lt;b&gt;");
    expect(mainPrompts).toContain('value="main" selected');
    expect(mainPrompts).toContain("a&amp;b");
    expect(mainPrompts).toContain("disabled");
    expect(setupBodyHTML({ ...s, prefs: {} })).toContain('id="setup-board"');

    const inspecting = nextStep(s, { type: "started", token: s.token, session: { id: "s1", state: "running" } });
    expect(setupTitle(inspecting)).toContain("Inspecting");
    expect(setupBodyHTML(inspecting)).toContain("This may take a few minutes");
    const failed = nextStep(inspecting, { type: "failed", token: inspecting.token, reason: "agent_failed" });
    expect(setupBodyHTML(failed)).toContain("could not be created");

    const ready = atReady();
    expect(setupTitle(ready)).toContain("Review setup");
    const review = setupBodyHTML(ready);
    expect(review).toContain("<code>build</code>");
    expect(review).toContain("Uses the repository test script.");
    expect(review).toContain("setup-commands");
    expect(review).toContain("setup-files");
    expect(setupBodyHTML({ ...ready, session: { ...ready.session, proposal: {} } })).toContain("No files proposed.");
    expect(setupBodyHTML({ ...ready, session: null, proposal: readyProposal })).toContain("setup-files");
    expect(setupBodyHTML({ step: "review", project: "acme/tools", session: { proposal: {} } })).not.toContain("setup-notes");

    const applied = atApplied();
    expect(setupTitle(applied)).toContain("Setup branch ready");
    const appliedHTML = setupBodyHTML(applied);
    expect(appliedHTML).toContain("harness-setup-s1");
    expect(appliedHTML).toContain("abc123");
    expect(appliedHTML).toContain('target="_blank" rel="noopener noreferrer"');
    expect(appliedHTML).toContain("Compare and open pull request on GitHub");
    const badLink = setupBodyHTML({
      ...applied,
      result: { ...applied.result, compare_url: "javascript:alert(1)" },
    });
    expect(badLink).not.toContain("<a ");
    expect(badLink).toContain("javascript:alert(1)");
    const sessionFields = setupBodyHTML({ step: "applied", project: "acme/tools", result: null, session: { branch: "b", commit: "c", compare_url: "https://github.com/acme/tools/compare/main...harness-setup-x?expand=1" } });
    expect(sessionFields).toContain("harness-setup-x");
    expect(setupBodyHTML({ step: "applied", project: "acme/tools", result: { compareUrl: "https://github.com/acme/tools/compare/main...harness-setup-x?expand=1" } })).toContain("<a ");
    expect(setupBodyHTML({ step: "applied", project: "acme/tools", result: null })).not.toContain("setup-compare");
    expect(setupBodyHTML({ step: "unknown" })).toBe("");
    expect(setupBodyHTML(null)).toBe("");
  });

  test("safeCompareURL only accepts canonical setup compare URLs", () => {
    const good = "https://github.com/acme/tools/compare/main...harness-setup-abc-123?expand=1";
    expect(safeCompareURL(good, "acme/tools")).toBe(good);
    expect(safeCompareURL(good, "https://github.com/acme/tools/")).toBe(good);
    expect(safeCompareURL(good, { name: "acme/tools" })).toBe(good);
    for (const badProject of ["other/tools", "", null, 3, "https://github.com/other/tools"]) {
      expect(safeCompareURL(good, badProject)).toBeNull();
    }
    for (const url of [
      null,
      undefined,
      42,
      "",
      "http://github.com/acme/tools/compare/main...harness-setup-abc?expand=1",
      "https://user:pass@github.com/acme/tools/compare/main...harness-setup-abc?expand=1",
      "https://github.com:443/acme/tools/compare/main...harness-setup-abc?expand=1",
      "https://gitlab.com/acme/tools/compare/main...harness-setup-abc?expand=1",
      "https://github.com/acme/tools/compare/main...fix-branch?expand=1",
      "https://github.com/acme/tools/compare/main...harness-setup-abc?expand=1#frag",
      "https://github.com/acme/tools/compare/main...harness-setup-abc?expand=1&x=2",
      "https://github.com/acme/tools/compare/main...harness-setup-/?expand=1",
      "https://github.com/../tools/compare/main...harness-setup-abc?expand=1",
      "https://github.com/acme/../compare/main...harness-setup-abc?expand=1",
      "https://github.com/acme/tools/compare/main...harness-setup-a..b?expand=1",
      "https://github.com/acme/tools/compare/main...harness-setup-abc?expand=1 ",
    ]) {
      expect(safeCompareURL(url, "acme/tools")).toBeNull();
    }
  });

  test("actions show the documented labels and pending states", () => {
    let s = setupStartState(inspect, 1);
    expect(setupActionsHTML(s)).toContain("Start setup");
    expect(setupActionsHTML(s)).toContain(">Back<");
    expect(setupActionsHTML({ ...s, pending: "start" })).toContain("Starting...");
    expect(setupActionsHTML({ ...s, pending: true }).match(/disabled/g)?.length).toBe(2);

    s = nextStep(s, "start");
    expect(setupActionsHTML(s)).toContain("Inspect and propose");
    expect(setupActionsHTML({ ...s, pending: "start" })).toContain("Starting...");
    expect(setupActionsHTML({ ...s, pending: "custom..." })).toContain("custom...");
    expect(setupActionsHTML({ ...s, pending: "weird" })).toContain("Inspect and propose");
    expect(setupActionsHTML({ ...s, step: "bogus", pending: "weird" })).toBe("");

    s = nextStep(s, { type: "started", token: s.token, session: { id: "s1", state: "running" } });
    expect(setupActionsHTML(s)).toContain(">Cancel<");
    expect(setupActionsHTML({ ...s, pending: "cancel" })).toContain("Cancelling...");
    const failed = nextStep(s, { type: "failed", token: s.token, reason: "agent_failed" });
    const failedActions = setupActionsHTML(failed);
    expect(failedActions).toContain(">Close<");
    expect(failedActions).toContain(">Edit prompts<");
    expect(failedActions).not.toContain("Try again");
    const pollError = nextStep(s, { type: "poll_failed", token: s.token, error: "Failed to fetch" });
    expect(setupActionsHTML(pollError)).toContain("Try again");
    expect(setupActionsHTML(pollError)).toContain("Edit prompts");

    const ready = atReady();
    const reviewActions = setupActionsHTML(ready);
    expect(reviewActions).toContain(">Cancel<");
    expect(reviewActions).toContain(">Edit prompts<");
    expect(reviewActions).toContain(">Apply setup branch<");
    expect(setupActionsHTML({ ...ready, pending: "apply" })).toContain("Applying...");
    expect(setupActionsHTML({ ...ready, pending: "cancel" })).toContain("Cancelling...");
    expect(setupActionsHTML({ ...ready, pending: true })).toContain("Applying...");

    const applied = atApplied();
    expect(setupActionsHTML(applied)).toContain(">Check merge<");
    expect(setupActionsHTML(applied)).toContain(">Close<");
    expect(setupActionsHTML({ ...applied, pending: "finish" })).toContain("Checking...");
    expect(setupActionsHTML({ ...applied, pending: "check" })).toContain("Checking...");
    expect(setupActionsHTML({ ...applied, closed: true })).toBe("");
    expect(setupActionsHTML(null)).toBe("");
    expect(setupActionsHTML({ step: "unknown" })).toBe("");
    expect(setupActionsHTML({ step: "review", pending: "weird" })).toContain("Apply setup branch");
  });

  test("setupError escapes the message or is empty", () => {
    expect(setupError({ error: "<script>bad</script>" })).toBe("&lt;script&gt;bad&lt;/script&gt;");
    expect(setupError({ error: "" })).toBe("");
    expect(setupError(null)).toBe("");
  });
});

describe("pollDecision and helper guards", () => {
  test("pollDecision handles all documented states", () => {
    expect(pollDecision({ state: "running" })).toBe("continue");
    expect(pollDecision({ state: "ready" })).toBe("review");
    expect(pollDecision({ state: "failed" })).toBe("failed");
    expect(pollDecision({ state: "applied" })).toBe("stop");
    expect(pollDecision(undefined)).toBe("stop");
  });
});


describe("live setup activity", () => {
  const started = "2026-01-02T03:04:05Z";
  const startedMs = Date.parse(started);
  const session = (overrides: Record<string, unknown> = {}) => ({
    state: "running",
    phase: "preparing",
    started_at: started,
    last_activity_at: started,
    activity: [{ at: started, text: "Starting setup" }],
    ...overrides,
  });
  const inspecting = (overrides: Record<string, unknown> = {}) => ({
    step: "inspecting",
    project: "acme/tools",
    session: session(overrides),
  });

  test("renders setup phase, elapsed, last activity and activity lines", () => {
    expect(setupPhaseText("preparing")).toBe("Preparing the setup workspace...");
    expect(setupPhaseText("proposing")).toBe("Analysing the repository...");
    expect(setupPhaseText("validating")).toBe("Validating the setup proposal...");
    expect(setupPhaseText("unknown")).toBe("Working on the setup proposal...");
    expect(setupPhaseText(undefined)).toBe("Working on the setup proposal...");

    expect(setupElapsedText(started, startedMs + 42_000)).toBe("Elapsed 42s");
    expect(setupElapsedText(started, startedMs + 65_000)).toBe("Elapsed 1m 5s");
    expect(setupElapsedText(started, startedMs - 5_000)).toBe("Elapsed 0s");
    expect(setupElapsedText("not a date", startedMs + 10_000)).toBe("Elapsed 0s");
    expect(setupElapsedText(undefined, startedMs + 10_000)).toBe("Elapsed 0s");
    expect(setupElapsedText(started, undefined)).toBe("Elapsed 0s");
    expect(setupElapsedText(started, Number.NaN)).toBe("Elapsed 0s");
    expect(setupElapsedText(started, Number.POSITIVE_INFINITY)).toBe("Elapsed 0s");
    expect(setupElapsedText(1234, 2234)).toBe("Elapsed 1s");
    expect(setupElapsedText(Number.NaN, 2234)).toBe("Elapsed 0s");

    const activity = [
      { at: started, text: "Starting setup" },
      { at: "2026-01-02T03:04:40Z", text: "tool read: <script>bad</script>" },
    ];
    const html = setupBodyHTML(
      inspecting({
        activity,
        started_at: started,
        last_activity_at: "2026-01-02T03:04:42Z",
      }),
      startedMs + 42_000,
    );
    expect(html).toContain('<p class="setup-phase">Preparing the setup workspace...</p>');
    expect(html).toContain('<p class="setup-elapsed">Elapsed 42s</p>');
    expect(html).toContain('<p class="setup-status">Last activity 5s ago.</p>');
    expect(html).toContain('<ol class="setup-activity" aria-label="Setup activity">');
    expect(html).toContain("<li>Starting setup</li>");
    expect(html).toContain("<li>tool read: &lt;script&gt;bad&lt;/script&gt;</li>");
    expect(html).not.toContain("<script>bad</script>");

    expect(setupActivityStatus(activity, "2026-01-02T03:04:54.500Z", startedMs + 50_000)).toBe("Last activity just now.");
    expect(setupActivityStatus(activity, "2026-01-02T03:04:55.000Z", startedMs + 50_000)).toBe("Last activity just now.");
    expect(setupActivityStatus(activity, "2026-01-02T03:04:26Z", startedMs + 50_000)).toBe("Last activity 29s ago.");
    expect(setupActivityStatus(activity, "2026-01-02T03:04:25Z", startedMs + 50_000)).toBe("No new activity for 30s.");
    expect(setupActivityStatus(activity, startedMs + 1000, startedMs + 66_000)).toBe("No new activity for 1m 5s.");
    expect(setupActivityStatus(activity, "invalid", startedMs + 50_000)).toBe("Last activity just now.");
    expect(setupActivityStatus(activity, startedMs + 60_000, startedMs + 50_000)).toBe("Last activity just now.");
    expect(setupActivityStatus(activity, started, undefined)).toBe("Last activity just now.");
    expect(setupActivityStatus([], started, startedMs)).toBe("Waiting for the first activity...");
    expect(setupActivityStatus(null, started, startedMs)).toBe("Waiting for the first activity...");

    expect(setupActivityHTML([])).toBe("");
    expect(setupActivityHTML(null)).toBe("");
    expect(setupActivityHTML([{ at: started, text: "<b>x</b>" }])).toBe(
      '<ol class="setup-activity" aria-label="Setup activity"><li>&lt;b&gt;x&lt;/b&gt;</li></ol>',
    );

    const fallbackHTML = setupBodyHTML(inspecting({ phase: undefined, activity: [] }), startedMs + 10_000);
    expect(fallbackHTML).toContain("Working on the setup proposal...");
    expect(fallbackHTML).toContain("Waiting for the first activity...");
    expect(fallbackHTML).not.toContain("setup-activity");
  });

  test("shows waiting, quiet and failed activity states with escaped text", () => {
    const activity = [{ at: started, text: "tool bash: echo <img src=x onerror=alert(1)>" }];
    const waiting = setupBodyHTML(inspecting({ activity: [] }), startedMs + 10_000);
    expect(waiting).toContain('<p class="setup-status">Waiting for the first activity...</p>');
    expect(waiting).not.toContain("setup-status quiet");
    expect(waiting).not.toContain("setup-activity");

    const active = setupBodyHTML(
      inspecting({ activity, last_activity_at: "2026-01-02T03:04:25Z" }),
      startedMs + 50_000,
    );
    expect(active).toContain('<p class="setup-status quiet">No new activity for 30s.</p>');

    const setupSource = readFileSync(new URL("../src/setupwizard.js", import.meta.url), "utf8");
    for (const forbidden of ["Date.now", "new Date", "document", "fetch(", "setTimeout", "setInterval", "localStorage", "sessionStorage"]) {
      expect(setupSource).not.toContain(forbidden);
    }

    const failed = {
      step: "inspecting",
      project: "acme/tools",
      session: {
        ...session(),
        state: "failed",
        error: "agent_failed",
        activity,
      },
    };
    const failedHTML = setupBodyHTML(failed, startedMs + 50_000);
    expect(failedHTML).toContain("The setup proposal for <strong>acme/tools</strong> could not be created.");
    expect(failedHTML).toContain('<p class="setup-last-activity">Last activity</p>');
    expect(failedHTML).toContain('<ol class="setup-activity" aria-label="Setup activity">');
    expect(failedHTML).toContain("<li>tool bash: echo &lt;img src=x onerror=alert(1)&gt;</li>");
    expect(failedHTML).not.toContain("<img src=x");
    expect(failedHTML).not.toContain("setup-status");
    expect(failedHTML).not.toContain("nothing");

    const failedEmpty = setupBodyHTML(
      { ...failed, session: { ...failed.session, activity: [] } },
      startedMs + 50_000,
    );
    expect(failedEmpty).toContain("The setup proposal for <strong>acme/tools</strong> could not be created.");
    expect(failedEmpty).not.toContain("setup-last-activity");
    expect(failedEmpty).not.toContain("setup-activity");
  });
});
