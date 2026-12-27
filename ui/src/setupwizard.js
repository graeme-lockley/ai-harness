// Pure project setup wizard model: preferences, polling transitions, safe copy, escaped
// markup and compare-link validation. The dialog, fetch calls, timers and board switching
// live in `main.js`; keeping every rule here lets `bun test` exercise all branches.
import { esc } from "./html";

const COMMAND_KEYS = ["test", "build", "lint", "format"];

const NETWORK_COPY = "Could not reach the harness server. Check that it is running and try again.";
const FINISH_NOT_MERGED_COPY = "The setup branch is not on main yet. Merge the pull request, then check again.";

const ERROR_COPY = {
  invalid_url: "Use a GitHub repository like owner/repo or https://github.com/owner/repo.",
  invalid_request: "Enter a valid board id, integration and optional command overrides.",
  already_registered: "This repository is already registered. Close the wizard and reload the board.",
  no_main: "This repository has no main branch. Push main and try again.",
  setup_in_progress: "A setup is already running for this project. Wait for it to finish and try again.",
  unknown_setup: "This setup session has ended. Close the wizard and start again.",
  invalid_state: "This setup step is no longer valid. Close the wizard and start again.",
  main_changed: "Main changed since this proposal was reviewed. Edit prompts to generate a fresh setup branch.",
  invalid_proposal: "The setup proposal no longer validates against the latest main. Edit prompts and try again.",
  not_merged: FINISH_NOT_MERGED_COPY,
  not_a_harness_project: "Main does not have a valid ai-harness configuration yet. Merge the setup branch, then check again.",
  invalid_harness_config: "The merged harness.yaml is invalid. Fix .ai-harness/harness.yaml on main and try again.",
  git_failed: "Git could not reach or update the repository. Check the server log and try again.",
  store_unavailable: "The harness store is unavailable. Check the server and try again.",
  internal: "The server could not complete setup. Check the server log and try again.",
};

const FAILURE_COPY = {
  clone_failed: "The repository could not be cloned. Check the server log and try again.",
  agent_failed: "The setup agent could not produce a proposal. Edit prompts and try again.",
  manifest_invalid: "The setup agent did not write a valid proposal manifest. Edit prompts and try again.",
  outside_allowlist: "The setup proposal wrote outside .ai-harness/. Edit prompts and try again.",
  invalid_file: "The setup proposal contained an unsafe or invalid file. Edit prompts and try again.",
  conflict_undeclared: "The setup proposal conflicts with an existing file. Edit prompts and try again.",
  invalid_config: "The setup proposal did not produce a valid harness config. Edit prompts and try again.",
  bash_syntax: "A proposed command failed shell syntax validation. Edit prompts and try again.",
  secret_detected: "The setup proposal contained a secret and was rejected. Edit prompts and try again.",
};

const PENDING_COPY = {
  start: "Starting...",
  apply: "Applying...",
  finish: "Checking...",
  check: "Checking...",
  cancel: "Cancelling...",
};

export function defaultPreferences() {
  return {
    board: "build",
    integration: "branch",
    commands: { test: "", build: "", lint: "", format: "" },
  };
}

function commandValue(form, key) {
  return String(form?.commands?.[key] ?? "");
}

export function preferenceError(form) {
  const board = String(form?.board ?? "").trim();
  if (!board) return "Enter a board id.";
  const integration = String(form?.integration ?? "").trim();
  if (integration !== "branch" && integration !== "main") {
    return "Integration must be branch or main.";
  }
  return "";
}

export function preferencesPayload(form) {
  const commands = {};
  for (const key of COMMAND_KEYS) {
    const value = commandValue(form, key);
    if (value.trim() !== "") commands[key] = value;
  }
  return {
    board: String(form?.board ?? "").trim(),
    integration: String(form?.integration ?? "").trim(),
    commands,
  };
}

export function prefsFromProposal(proposal) {
  const prefs = defaultPreferences();
  if (!proposal || typeof proposal !== "object") return prefs;
  prefs.board = String(proposal.board ?? prefs.board);
  prefs.integration = String(proposal.integration ?? prefs.integration);
  const list = Array.isArray(proposal.commands) ? proposal.commands : [];
  for (const item of list) {
    if (item && Object.prototype.hasOwnProperty.call(prefs.commands, item.name)) {
      prefs.commands[item.name] = String(item.command ?? "");
    }
  }
  return prefs;
}

export function setupStartState(inspect, token = 0) {
  return {
    step: "needs",
    project: String(inspect?.name ?? inspect?.project?.name ?? ""),
    url: String(inspect?.url ?? ""),
    harness: String(inspect?.harness ?? ""),
    prefs: defaultPreferences(),
    sessionId: "",
    session: null,
    pending: "",
    error: "",
    result: null,
    token,
    closed: false,
  };
}

function eventOf(event) {
  if (typeof event === "string") return { type: event };
  if (!event || typeof event !== "object") return { type: "" };
  return { ...event, type: String(event.type ?? event.event ?? event.name ?? "") };
}

function resultOf(event, session) {
  const raw = event.result ??
    (session && (session.branch || session.commit || session.compare_url || session.compareUrl) ? session : null) ??
    (event.branch || event.commit || event.compare_url ? event : null);
  if (!raw) return null;
  return {
    branch: String(raw.branch ?? ""),
    commit: String(raw.commit ?? ""),
    compare_url: String(raw.compare_url ?? raw.compareUrl ?? ""),
  };
}

function advance(state, event, type) {
  switch (type) {
    case "start":
      if (state.step === "needs") {
        return { ...state, step: "prompts", error: "", pending: "" };
      }
      if (state.step === "prompts") return { ...state, pending: "start", error: "" };
      return state;
    case "starting":
      return state.step === "prompts" ? { ...state, pending: "start", error: "" } : state;
    case "started": {
      if (state.step !== "prompts") return state;
      const session = event.session ?? null;
      return {
        ...state,
        step: "inspecting",
        session,
        sessionId: String(event.sessionId ?? event.id ?? session?.id ?? state.sessionId),
        pending: "",
        error: "",
        token: state.token + 1,
      };
    }
    case "start_failed":
      if (state.step !== "prompts") return state;
      return { ...state, pending: "", error: startErrorText(event.error ?? event.err ?? event) };
    case "running": {
      if (state.step !== "inspecting") return state;
      const session = event.session ?? state.session;
      return {
        ...state,
        session,
        sessionId: String(event.sessionId ?? session?.id ?? state.sessionId),
        pending: "",
        error: "",
      };
    }
    case "ready": {
      if (state.step !== "inspecting") return state;
      const session = event.session ?? { ...(state.session ?? {}), state: "ready", proposal: event.proposal };
      return {
        ...state,
        step: "review",
        session,
        sessionId: String(event.sessionId ?? session?.id ?? state.sessionId),
        pending: "",
        error: "",
      };
    }
    case "failed": {
      if (state.step !== "inspecting") return state;
      const stored = state.session ?? {};
      const session = event.session ?? { ...stored, state: "failed", error: String(event.reason ?? event.error ?? "failed") };
      const reason = String(session.error ?? event.reason ?? event.error ?? "failed");
      return {
        ...state,
        session: { ...session, state: "failed", error: reason },
        sessionId: String(event.sessionId ?? session.id ?? state.sessionId),
        pending: "",
        error: pollErrorText(reason),
      };
    }
    case "poll_failed":
      if (state.step !== "inspecting") return state;
      return { ...state, pending: "", error: pollErrorText(event.error ?? event.err ?? event) };
    case "retry_poll":
      if (state.step !== "inspecting") return state;
      return { ...state, pending: "", error: "", token: state.token + 1 };
    case "polled":
    case "poll":
    case "session": {
      if (state.step !== "inspecting") return state;
      const session = event.session ?? null;
      const decision = pollDecision(session);
      if (decision === "continue") return advance(state, { ...event, type: "running", session }, "running");
      if (decision === "review") return advance(state, { ...event, type: "ready", session }, "ready");
      if (decision === "failed") return advance(state, { ...event, type: "failed", session }, "failed");
      return state;
    }
    case "apply":
      return state.step === "review" ? { ...state, pending: "apply", error: "" } : state;
    case "applying":
      return state.step === "review" ? { ...state, pending: "apply", error: "" } : state;
    case "applied": {
      if (state.step !== "review") return state;
      const session = event.session ?? state.session;
      return {
        ...state,
        step: "applied",
        session,
        sessionId: String(event.sessionId ?? session?.id ?? state.sessionId),
        result: resultOf(event, session),
        pending: "",
        error: "",
      };
    }
    case "apply_failed":
      if (state.step !== "review") return state;
      return { ...state, pending: "", error: applyErrorText(event.error ?? event.err ?? event) };
    case "check":
    case "finish":
      return state.step === "applied" ? { ...state, pending: "finish", error: "" } : state;
    case "finish_failed":
      if (state.step !== "applied") return state;
      return { ...state, pending: "", error: finishErrorText(event.error ?? event.err ?? event) };
    case "registered":
      if (state.step !== "applied") return state;
      return { ...state, closed: true, pending: "", error: "", token: state.token + 1 };
    case "edit": {
      if (state.step !== "inspecting" && state.step !== "review") return state;
      const oldId = String(state.sessionId ?? state.session?.id ?? "");
      const proposal = state.session?.proposal;
      const prefs = proposal ? prefsFromProposal(proposal) : state.prefs ?? defaultPreferences();
      return {
        ...state,
        step: "prompts",
        prefs,
        pending: "",
        error: "",
        cancelSessionId: oldId,
        token: state.token + 1,
      };
    }
    case "cancel_request":
      return state.pending || state.closed ? state : { ...state, pending: "cancel", error: "" };
    case "close":
      return { ...state, closed: true, pending: "", token: state.token + 1 };
    default:
      return state;
  }
}

export function nextStep(state, event) {
  if (!state) return state;
  const ev = eventOf(event);
  if (state.closed) return state;
  if (ev.token !== undefined && ev.token !== state.token) return state;
  return advance(state, ev, ev.type);
}

export function pollDecision(session) {
  if (!session) return "stop";
  if (session.state === "running") return "continue";
  if (session.state === "ready") return "review";
  if (session.state === "failed") return "failed";
  return "stop";
}

export function needsSetupCopy(inspect) {
  const harness = String(inspect?.harness ?? "");
  if (harness === "invalid") {
    return "This repository's .ai-harness/harness.yaml on main is invalid. The setup wizard proposes the files, publishes them to a setup branch, and waits for you to merge the branch on GitHub before registering the project.";
  }
  if (harness === "missing") {
    return "This repository is missing .ai-harness/harness.yaml on main. The setup wizard proposes the files, publishes them to a setup branch, and waits for you to merge the branch on GitHub before registering the project.";
  }
  return "This repository needs .ai-harness/harness.yaml on main. The setup wizard proposes the files, publishes them to a setup branch, and waits for you to merge the branch on GitHub before registering the project.";
}

function rawFailure(input) {
  if (input && typeof input === "object") {
    if (typeof input.message === "string") return input.message;
    return "";
  }
  return typeof input === "string" ? input : "";
}

function parseFailure(input) {
  if (input && typeof input === "object" && typeof input.code === "string") {
    return { code: input.code, detail: String(input.message ?? "") };
  }
  const text = rawFailure(input);
  const idx = text.indexOf(": ");
  if (idx < 0) return { code: text.trim(), detail: "" };
  return { code: text.slice(0, idx).trim(), detail: text.slice(idx + 2) };
}

function isNetwork(input, text) {
  if (input && typeof input === "object" && input.name === "TypeError") return true;
  return /failed to fetch|fetch failed|networkerror|network error|network request failed|load failed|connection refused|econnrefused|offline|timed out/i.test(text);
}

function mappedError(input, fallback, networkFallback) {
  const text = rawFailure(input);
  const { code, detail } = parseFailure(input);
  if (isNetwork(input, text)) return networkFallback;
  if (FAILURE_COPY[code]) return FAILURE_COPY[code];
  if (code === "failed" && FAILURE_COPY[detail.trim()]) return FAILURE_COPY[detail.trim()];
  if (ERROR_COPY[code]) return ERROR_COPY[code];
  return fallback;
}

export function startErrorText(err) {
  return mappedError(err, "Could not start the setup. Check the server log and try again.", NETWORK_COPY);
}

export function pollErrorText(err) {
  return mappedError(err, "Could not check setup progress. Check the server and try again.", NETWORK_COPY);
}

export function applyErrorText(err) {
  return mappedError(err, "Could not apply the setup branch. Check the server log and try again.", NETWORK_COPY);
}

export function finishErrorText(err) {
  return mappedError(err, "Could not check the merge. Check the server log and try again.", NETWORK_COPY);
}

function projectName(project) {
  if (typeof project === "string") {
    const prefix = "https://github.com/";
    let name = project.startsWith(prefix) ? project.slice(prefix.length) : project;
    if (name.endsWith("/")) name = name.slice(0, -1);
    return name;
  }
  if (project && typeof project === "object") return String(project.name ?? "");
  return "";
}

const SEGMENT = /^[A-Za-z0-9._-]+$/;
const COMPARE = /^https:\/\/github\.com\/([A-Za-z0-9._-]+)\/([A-Za-z0-9._-]+)\/compare\/main\.\.\.harness-setup-([A-Za-z0-9][A-Za-z0-9._-]*)\?expand=1$/;

export function safeCompareURL(url, project) {
  if (typeof url !== "string") return null;
  const m = COMPARE.exec(url);
  if (!m) return null;
  const [, owner, repo, id] = m;
  if (!SEGMENT.test(owner) || !SEGMENT.test(repo) || owner === "." || owner === ".." || repo === "." || repo === "..") return null;
  if (id.includes("..")) return null;
  const want = projectName(project);
  if (!want || want !== `${owner}/${repo}`) return null;
  return url;
}

const PENDING_BY_STEP = {
  needs: "start",
  prompts: "start",
  inspecting: "cancel",
  review: "apply",
  applied: "finish",
};

function pendingLabel(state) {
  const pending = state?.pending;
  if (!pending) return "";
  if (typeof pending === "string") {
    if (PENDING_COPY[pending]) return PENDING_COPY[pending];
    if (pending.endsWith("...")) return pending;
  }
  return PENDING_COPY[PENDING_BY_STEP[state?.step] ?? "start"] ?? "Starting...";
}

function disabled(state) {
  return state?.pending ? " disabled" : "";
}

export function setupTitle(state) {
  const project = esc(state?.project ?? "");
  switch (state?.step) {
    case "prompts":
      return `Choose setup preferences for ${project}`;
    case "inspecting":
      return `Inspecting ${project}`;
    case "review":
      return `Review setup for ${project}`;
    case "applied":
      return `Setup branch ready for ${project}`;
    default:
      return `Set up ai-harness for ${project}`;
  }
}

export function commandsHTML(commands) {
  const list = Array.isArray(commands) ? commands : [];
  if (!list.length) return `<p class="setup-empty">No inferred commands.</p>`;
  const rows = list.map((item) => {
    const name = esc(item?.name ?? "");
    const command = esc(item?.command ?? "");
    const evidence = esc(item?.evidence ?? "");
    return `<li class="setup-command"><span class="setup-command-name">${name}</span> <code>${command}</code> <span class="setup-command-evidence">${evidence}</span></li>`;
  });
  return `<ul class="setup-commands">${rows.join("")}</ul>`;
}

export function proposalFilesHTML(files) {
  const list = Array.isArray(files) ? [...files] : [];
  if (!list.length) return `<p class="setup-empty">No files proposed.</p>`;
  list.sort((a, b) => {
    const left = String(a?.path ?? "");
    const right = String(b?.path ?? "");
    return left < right ? -1 : left > right ? 1 : 0;
  });
  const blocks = list.map((file) => {
    const path = esc(file?.path ?? "");
    const content = esc(file?.content ?? "");
    return `<div class="setup-file"><div class="setup-file-path"><code>${path}</code></div><pre class="setup-file-preview" tabindex="0">${content}</pre></div>`;
  });
  return `<div class="setup-files">${blocks.join("")}</div>`;
}

function notesHTML(notes) {
  const list = Array.isArray(notes) ? notes : [];
  if (!list.length) return "";
  return `<h4>Notes</h4><ul class="setup-notes">${list.map((note) => `<li>${esc(note)}</li>`).join("")}</ul>`;
}

function promptsHTML(state) {
  const prefs = state?.prefs ?? defaultPreferences();
  const commands = prefs.commands ?? {};
  const dis = disabled(state);
  const integration = String(prefs.integration ?? "branch");
  const option = (value) => `<option value="${value}"${integration === value ? " selected" : ""}>${value}</option>`;
  const commandField = (key, label) =>
    `<label for="setup-command-${key}">${label} override</label><input id="setup-command-${key}" name="${key}" data-command="${key}" type="text" autocomplete="off" value="${esc(commandValue(prefs, key))}"${dis} />`;
  return `<p class="setup-copy">Choose the board, integration and optional command overrides for <strong>${esc(state?.project ?? "")}</strong>.</p>
    <div class="setup-fields">
      <label for="setup-board">Board</label>
      <input id="setup-board" name="board" type="text" autocomplete="off" value="${esc(prefs.board ?? "")}"${dis} />
      <label for="setup-integration">Integration</label>
      <select id="setup-integration" name="integration"${dis}>${option("branch")}${option("main")}</select>
      ${commandField("test", "Test")}
      ${commandField("build", "Build")}
      ${commandField("lint", "Lint")}
      ${commandField("format", "Format")}
    </div>`;
}

function reviewHTML(state) {
  const proposal = state?.session?.proposal ?? state?.proposal ?? {};
  const commands = Array.isArray(proposal.commands) ? proposal.commands : [];
  const files = Array.isArray(proposal.files) ? proposal.files : [];
  const board = proposal.board ?? state?.session?.proposal?.board ?? "";
  const integration = proposal.integration ?? state?.session?.proposal?.integration ?? "";
  return `<p class="setup-copy">Review the proposed ai-harness setup for <strong>${esc(state?.project ?? "")}</strong>.</p>
    <dl class="setup-summary">
      <dt>Board</dt><dd><code>${esc(board)}</code></dd>
      <dt>Integration</dt><dd><code>${esc(integration)}</code></dd>
    </dl>
    <h4>Inferred commands</h4>
    ${commandsHTML(commands)}
    <h4>Proposed files</h4>
    ${proposalFilesHTML(files)}
    ${notesHTML(proposal.notes)}`;
}

function appliedHTML(state) {
  const result = state?.result ?? {};
  const branch = result.branch ?? state?.session?.branch ?? "";
  const commit = result.commit ?? state?.session?.commit ?? "";
  const compare = result.compare_url ?? result.compareUrl ?? state?.session?.compare_url ?? state?.session?.compareUrl ?? "";
  const safe = safeCompareURL(compare, state?.project);
  const link = safe
    ? `<a class="setup-compare-link" href="${esc(safe)}" target="_blank" rel="noopener noreferrer">Compare and open pull request on GitHub</a>`
    : compare
      ? `<span class="setup-compare-text">${esc(compare)}</span>`
      : "";
  return `<p class="setup-copy">The setup branch for <strong>${esc(state?.project ?? "")}</strong> is ready. Merge it on GitHub, then check merge to register the project.</p>
    <dl class="setup-summary">
      <dt>Branch</dt><dd><code>${esc(branch)}</code></dd>
      <dt>Commit</dt><dd><code>${esc(commit)}</code></dd>
    </dl>
    ${link ? `<p class="setup-compare">${link}</p>` : ""}`;
}

function timestampMs(value) {
  if (typeof value === "number") return Number.isFinite(value) ? value : NaN;
  if (typeof value !== "string") return NaN;
  const parsed = Date.parse(value);
  return Number.isFinite(parsed) ? parsed : NaN;
}

function wholeSecondsSince(thenMs, nowMs) {
  const now = Number.isFinite(nowMs) ? nowMs : 0;
  if (!Number.isFinite(thenMs)) return 0;
  const seconds = Math.floor((now - thenMs) / 1000);
  return seconds > 0 ? seconds : 0;
}

function durationText(seconds) {
  if (seconds < 60) return `${seconds}s`;
  return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
}

export function setupPhaseText(phase) {
  switch (phase) {
    case "preparing":
      return "Preparing the setup workspace...";
    case "proposing":
      return "Analysing the repository...";
    case "validating":
      return "Validating the setup proposal...";
    default:
      return "Working on the setup proposal...";
  }
}

export function setupElapsedText(startedAt, nowMs) {
  const seconds = wholeSecondsSince(timestampMs(startedAt), nowMs);
  return `Elapsed ${durationText(seconds)}`;
}

function activityStatusInfo(activity, lastActivityAt, nowMs) {
  const list = Array.isArray(activity) ? activity : [];
  if (!list.length) return { text: "Waiting for the first activity...", quiet: false };
  const age = wholeSecondsSince(timestampMs(lastActivityAt), nowMs);
  if (age < 1) return { text: "Last activity just now.", quiet: false };
  if (age < 30) return { text: `Last activity ${durationText(age)} ago.`, quiet: false };
  return { text: `No new activity for ${durationText(age)}.`, quiet: true };
}

export function setupActivityStatus(activity, lastActivityAt, nowMs) {
  return activityStatusInfo(activity, lastActivityAt, nowMs).text;
}

export function setupActivityHTML(activity) {
  const list = Array.isArray(activity) ? activity : [];
  if (!list.length) return "";
  const rows = list.map((entry) => `<li>${esc(entry?.text ?? "")}</li>`);
  return `<ol class="setup-activity" aria-label="Setup activity">${rows.join("")}</ol>`;
}

export function setupBodyHTML(state, nowMs) {
  switch (state?.step) {
    case "needs":
      return `<p class="setup-copy">${esc(needsSetupCopy(state))}</p>
        <p class="setup-repo"><strong>${esc(state?.project ?? "")}</strong> <code>${esc(state?.url ?? "")}</code></p>`;
    case "prompts":
      return promptsHTML(state);
    case "inspecting": {
      const session = state?.session;
      const failed = session?.state === "failed";
      const activityHTML = setupActivityHTML(session?.activity);
      if (failed) {
        if (!activityHTML) {
          return `<p class="setup-copy">The setup proposal for <strong>${esc(state?.project ?? "")}</strong> could not be created.</p>`;
        }
        return `<p class="setup-copy">The setup proposal for <strong>${esc(state?.project ?? "")}</strong> could not be created.</p>
          <p class="setup-last-activity">Last activity</p>${activityHTML}`;
      }
      const status = activityStatusInfo(session?.activity, session?.last_activity_at, nowMs);
      return `<p class="setup-copy">Inspecting <strong>${esc(state?.project ?? "")}</strong> and preparing a setup proposal...</p>
        <p class="setup-hint">This may take a few minutes. Keep this dialog open while the proposal runs.</p>
        <p class="setup-phase">${esc(setupPhaseText(session?.phase))}</p>
        <p class="setup-elapsed">${esc(setupElapsedText(session?.started_at, nowMs))}</p>
        <p class="setup-status${status.quiet ? " quiet" : ""}">${esc(status.text)}</p>${activityHTML}`;
    }
    case "review":
      return reviewHTML(state);
    case "applied":
      return appliedHTML(state);
    default:
      return "";
  }
}

export function setupActionsHTML(state) {
  if (!state || state.closed) return "";
  const dis = disabled(state);
  const label = pendingLabel(state);
  const pending = Boolean(state?.pending);
  const pendingKind = typeof state?.pending === "string" ? state.pending : PENDING_BY_STEP[state?.step] ?? "";
  const primaryAction = state.step === "review" ? "apply" : state.step === "applied" ? "finish" : state.step === "inspecting" ? "cancel" : "start";
  const matchesPending = (pendingAction) => {
    if (!pending || !pendingAction) return false;
    if (pendingKind === pendingAction) return true;
    if (pendingAction === "finish" && pendingKind === "check") return true;
    if (pendingAction !== primaryAction) return false;
    return state.pending === true || (typeof state.pending === "string" && state.pending.endsWith("..."));
  };
  const button = (id, action, text, primary = false, pendingAction = "") => {
    const showPending = matchesPending(pendingAction);
    return `<button id="${id}" type="button" data-action="${action}"${primary ? ' class="primary"' : ""}${dis}>${esc(showPending ? label : text)}</button>`;
  };
  switch (state.step) {
    case "needs":
      return `${button("setup-back", "back", "Back")}${button("setup-start", "start", "Start setup", true, "start")}`;
    case "prompts":
      return `${button("setup-back", "back", "Back")}${button("setup-submit", "submit", "Inspect and propose", true, "start")}`;
    case "inspecting": {
      const failed = state.session?.state === "failed";
      const pollError = !failed && Boolean(state.error);
      if (failed || pollError) {
        const retry = pollError ? button("setup-retry", "retry", "Try again", true) : "";
        return `${button("setup-close", "close", "Close")}${button("setup-edit", "edit", "Edit prompts")}${retry}`;
      }
      return button("setup-cancel", "cancel", "Cancel", false, "cancel");
    }
    case "review":
      return `${button("setup-cancel", "cancel", "Cancel", false, "cancel")}${button("setup-edit", "edit", "Edit prompts")}${button("setup-apply", "apply", "Apply setup branch", true, "apply")}`;
    case "applied":
      return `${button("setup-close", "close", "Close")}${button("setup-check", "check", "Check merge", true, "finish")}`;
    default:
      return "";
  }
}

export function setupError(state) {
  return state?.error ? esc(state.error) : "";
}
