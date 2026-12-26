// Pure restart-outage state machine. The old server can still answer /health after the
// restart is accepted, so the poller must observe an outage before accepting recovery.
export const RESTART_POLL_MS = 2000;
export const RESTART_TIMEOUT_MS = 300000;

export function startRestart(log, now, timeoutMs = RESTART_TIMEOUT_MS) {
  return { phase: "waiting-outage", log, deadline: now + timeoutMs };
}

export function restartStep(state, observed, now) {
  if (state.phase === "reload" || state.phase === "timed-out") return state;
  if (now >= state.deadline) return { ...state, phase: "timed-out" };
  if (state.phase === "waiting-outage") {
    return observed === "down" ? { ...state, phase: "waiting-ready" } : state;
  }
  if (state.phase === "waiting-ready" && observed === "up") return { ...state, phase: "reload" };
  return state;
}

export function restartView(state) {
  if (state.phase === "reload") {
    return { title: "Harness is back", detail: "Reloading…", log: state.log, action: null };
  }
  if (state.phase === "timed-out") {
    return {
      title: "Harness did not come back",
      detail: "Check the restart log, then reload.",
      log: state.log,
      action: "Reload",
    };
  }
  if (state.phase === "waiting-ready") {
    return {
      title: "Restarting harness…",
      detail: "Pulling, rebuilding and starting the harness.",
      log: state.log,
      action: null,
    };
  }
  return {
    title: "Restarting harness…",
    detail: "Waiting for the harness to stop.",
    log: state.log,
    action: null,
  };
}
