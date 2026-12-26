import { describe, expect, test } from "bun:test";
import {
  RESTART_POLL_MS,
  RESTART_TIMEOUT_MS,
  restartStep,
  restartView,
  startRestart,
} from "../src/restart";

describe("restart outage state machine", () => {
  test("waits for the outage before watching for recovery", () => {
    expect(RESTART_POLL_MS).toBe(2000);
    expect(RESTART_TIMEOUT_MS).toBe(300000);
    const start = startRestart("/tmp/restart.log", 1000, 10000);
    expect(start).toEqual({ phase: "waiting-outage", log: "/tmp/restart.log", deadline: 11000 });
    const stillUp = restartStep(start, "up", 2000);
    expect(stillUp.phase).toBe("waiting-outage");
    const outage = restartStep(stillUp, "down", 3000);
    expect(outage.phase).toBe("waiting-ready");
    expect(outage.log).toBe("/tmp/restart.log");
    expect(outage.deadline).toBe(11000);
    expect(restartStep(outage, "down", 4000).phase).toBe("waiting-ready");
  });

  test("only reloads after an outage then a healthy server", () => {
    let state = startRestart("/tmp/restart.log", 0, 10000);
    state = restartStep(state, "up", 100);
    expect(state.phase).toBe("waiting-outage");
    state = restartStep(state, "down", 200);
    expect(state.phase).toBe("waiting-ready");
    state = restartStep(state, "up", 300);
    expect(state.phase).toBe("reload");
  });

  test("times out with Harness did not come back and stops", () => {
    const start = startRestart("/tmp/restart.log", 1000, 5000);
    const timedOut = restartStep(start, "down", 6000);
    expect(timedOut.phase).toBe("timed-out");
    expect(restartStep(timedOut, "up", 7000).phase).toBe("timed-out");
    const ready = restartStep(start, "down", 2000);
    expect(restartStep(ready, "down", 6000).phase).toBe("timed-out");
  });

  test("terminal states ignore later health observations", () => {
    const reload = { phase: "reload", log: "/tmp/restart.log", deadline: 1000 };
    expect(restartStep(reload, "down", 200)).toBe(reload);
    expect(restartStep(reload, "up", 9000)).toBe(reload);
    const timedOut = { phase: "timed-out", log: "/tmp/restart.log", deadline: 1000 };
    expect(restartStep(timedOut, "up", 200)).toBe(timedOut);
    expect(restartStep(timedOut, "down", 9000)).toBe(timedOut);
  });

  test("view carries the blocking copy, log path and reload action", () => {
    const log = "/home/me/.ai-harness/logs/restart.log";
    expect(restartView(startRestart(log, 0))).toEqual({
      title: "Restarting harness…",
      detail: "Waiting for the harness to stop.",
      log,
      action: null,
    });
    expect(restartView({ phase: "waiting-ready", log, deadline: 1000 })).toEqual({
      title: "Restarting harness…",
      detail: "Pulling, rebuilding and starting the harness.",
      log,
      action: null,
    });
    expect(restartView({ phase: "reload", log, deadline: 1000 })).toEqual({
      title: "Harness is back",
      detail: "Reloading…",
      log,
      action: null,
    });
    expect(restartView({ phase: "timed-out", log, deadline: 1000 })).toEqual({
      title: "Harness did not come back",
      detail: "Check the restart log, then reload.",
      log,
      action: "Reload",
    });
  });
});
