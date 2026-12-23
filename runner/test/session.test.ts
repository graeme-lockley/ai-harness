import { afterEach, describe, expect, test } from "bun:test";
import { existsSync, mkdtempSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import type { ServerWebSocket } from "bun";
import {
  DefaultGraceMs,
  entry,
  optionsFromEnv,
  runProjectSession,
  runSession,
  sessionOptionsFromEnv,
  type Options,
} from "../src/session";
import type { Envelope } from "../src/protocol";

const fakePi = join(import.meta.dir, "fake-pi.ts");

// harness is a stand-in server: it accepts one runner with the token, records what it sends,
// and acks its result unless told not to.
function harness(opts: { ackResult?: boolean } = {}) {
  const got: Envelope[] = [];
  const waiters: Array<() => void> = [];
  let sock: ServerWebSocket<unknown> | undefined;
  const server = Bun.serve({
    port: 0,
    fetch(req, srv) {
      if (req.headers.get("authorization") !== "Bearer secret") return new Response("no", { status: 401 });
      return srv.upgrade(req) ? undefined : new Response("upgrade", { status: 400 });
    },
    websocket: {
      open(ws) {
        sock = ws;
      },
      message(ws, data) {
        const m = JSON.parse(String(data)) as Envelope;
        got.push(m);
        if (m.type === "result" && opts.ackResult !== false) ws.send(JSON.stringify({ type: "ack", id: m.id, ts: "" }));
        waiters.splice(0).forEach((w) => w());
      },
    },
  });
  const until = async (pred: () => boolean) => {
    while (!pred()) await new Promise<void>((r) => waiters.push(r));
  };
  return {
    url: `ws://localhost:${server.port}/runner`,
    got,
    of: (type: string) => got.filter((m) => m.type === type),
    waitFor: (type: string) => until(() => got.some((m) => m.type === type)),
    send: (m: object) => sock!.send(JSON.stringify(m)),
    raw: (s: string) => sock!.send(s),
    close: () => sock!.close(),
    stop: () => server.stop(true),
  };
}

let servers: Array<{ stop: () => void }> = [];
afterEach(() => {
  servers.forEach((s) => s.stop());
  servers = [];
  delete process.env.FAKE_PI_MODE;
});

function setup(mode: string, extra: Partial<Options> = {}, ack = true) {
  const h = harness({ ackResult: ack });
  servers.push(h);
  const dir = mkdtempSync(join(tmpdir(), "fake-pi-"));
  process.env.FAKE_PI_MODE = mode;
  process.env.FAKE_PI_DIR = dir;
  const exit = runSession({ url: h.url, token: "secret", runId: "run-1", pi: ["bun", fakePi], graceMs: 300, ...extra });
  const run = async (payload: object = { prompt: "Do it", model: "litellm/deepseek-v4-flash", cwd: dir }) => {
    await h.waitFor("ready");
    h.send({ type: "run", id: "1", ts: "", run_id: "run-1", payload });
  };
  return { h, dir, exit, run };
}

const resultOf = (h: ReturnType<typeof harness>) => h.of("result")[0]?.payload as { outcome: string; summary: string };

async function waitFor(what: string, pred: () => boolean) {
  for (let i = 0; i < 1000; i++) {
    if (pred()) return;
    await Bun.sleep(5);
  }
  throw new Error(`timed out waiting for ${what}`);
}

function setupProjectSession(mode: string, extra: Partial<Parameters<typeof runProjectSession>[0]> = {}) {
  const h = harness();
  servers.push(h);
  const dir = mkdtempSync(join(tmpdir(), "fake-pi-"));
  process.env.FAKE_PI_MODE = mode;
  process.env.FAKE_PI_DIR = dir;
  const exit = runProjectSession({ url: h.url, token: "secret", pi: ["bun", fakePi], graceMs: 300, ...extra });
  const start = async (
    payload: object = { cwd: dir, session_dir: join(dir, "session", "pi"), resume: false },
  ) => {
    await h.waitFor("ready");
    h.send({ type: "session", id: "s1", ts: "", payload });
  };
  const end = async (id = "end-1") => {
    h.send({ type: "end", id, ts: "" });
    await waitFor(`ack ${id}`, () => h.of("ack").some((m) => m.id === id));
  };
  return { h, dir, exit, start, end };
}

function alive(pid: number): boolean {
  try {
    process.kill(pid, 0);
    return true;
  } catch {
    return false;
  }
}

describe("runSession", () => {
  test("happy path: ready, run, events, result ok", async () => {
    const { h, dir, exit, run } = setup("ok");
    await run();
    expect(await exit).toBe(0);
    const ready = h.of("ready")[0];
    expect(ready.run_id).toBe("run-1");
    expect((ready.payload as { pid: number }).pid).toBe(process.pid);
    expect(h.of("ack")[0].id).toBe("1");
    expect(resultOf(h)).toEqual({ outcome: "ok", summary: "" });
    const types = h.of("pi_event").map((m) => (m.payload as { type: string }).type);
    expect(types).toEqual(["response", "agent_start", "message_end", "message_update", "message_end", "agent_end", "agent_settled"]);
    const delta = h.of("pi_event")[3].payload as { assistantMessageEvent: { delta: string } };
    expect(delta.assistantMessageEvent.delta).toBe("line\u2028separated");
    expect(h.of("pi_stderr").map((m) => (m.payload as { line: string }).line)).toEqual(["warming up"]);
    const args = JSON.parse(readFileSync(join(dir, "args.json"), "utf8"));
    expect(args.args).toEqual(["--mode", "rpc", "--no-session", "--approve", "--model", "litellm/deepseek-v4-flash"]);
    expect(args.cwd).toEndWith(dir.split("/").pop()!);
    const cmds = readFileSync(join(dir, "commands.jsonl"), "utf8").trim().split("\n").map((l) => JSON.parse(l));
    expect(cmds).toEqual([{ id: "prompt", type: "prompt", message: "Do it" }]);
  });

  test("no model means Pi's default", async () => {
    const { dir, exit, run } = setup("ok");
    await run({ prompt: "Do it", cwd: dir });
    expect(await exit).toBe(0);
    expect(JSON.parse(readFileSync(join(dir, "args.json"), "utf8")).args).toEqual(["--mode", "rpc", "--no-session", "--approve"]);
  });

  test("an assistant error is stuck with its message", async () => {
    const { h, exit, run } = setup("error");
    await run();
    expect(await exit).toBe(0);
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "provider said no" });
  });

  test("an assistant error naming a gateway transport failure is unavailable", async () => {
    const { h, exit, run } = setup("error-unavailable");
    await run();
    expect(await exit).toBe(0);
    expect(resultOf(h)).toEqual({
      outcome: "unavailable",
      summary: "Request timed out.: Connect Timeout Error (attempted address: 192.168.1.114:4000, timeout: 10000ms) (UND_ERR_CONNECT_TIMEOUT)",
    });
  });

  test("an assistant error without a message", async () => {
    const { h, exit, run } = setup("error-silent");
    await run();
    await exit;
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "pi stopped with an error" });
  });

  test("an aborted run is stuck", async () => {
    const { h, exit, run } = setup("aborted");
    await run();
    await exit;
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "pi run aborted" });
  });

  test("a refused prompt is stuck", async () => {
    const { h, exit, run } = setup("reject");
    await run();
    await exit;
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "pi refused the prompt: no model" });
    expect(h.of("result")).toHaveLength(1);
  });

  test("Pi crashing before it settles is stuck", async () => {
    const { h, exit, run } = setup("crash");
    await run();
    expect(await exit).toBe(0);
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "pi exited with code 3 before it settled" });
    expect(h.of("pi_stderr").map((m) => (m.payload as { line: string }).line)).toContain("fatal: out of cheese");
  });

  test("Pi that cannot start is stuck", async () => {
    const { h, exit, run } = setup("ok", { pi: ["/nonexistent/pi"] });
    await run();
    expect(await exit).toBe(0);
    expect(resultOf(h).outcome).toBe("stuck");
    expect(resultOf(h).summary).toStartWith("pi could not start: ");
  });

  test("framing: split records, CRLF, non-JSON lines and a last record without LF", async () => {
    const { h, exit, run } = setup("chunked");
    await run();
    expect(await exit).toBe(0);
    const events = h.of("pi_event").map((m) => m.payload as { type: string; args?: { command: string } });
    expect(events.find((e) => e.type === "tool_execution_start")?.args?.command).toBe("ls é");
    expect(events.some((e) => e.type === "tool_execution_end")).toBe(true);
    expect(h.of("pi_stderr").map((m) => (m.payload as { line: string }).line)).toEqual(["warming up", "not json", "[1,2]"]);
    expect(resultOf(h)).toEqual({ outcome: "ok", summary: "" });
  });

  test("cancel aborts Pi, terminates it and reports stuck", async () => {
    const { h, dir, exit, run } = setup("hang");
    await run();
    await h.waitFor("pi_event");
    h.send({ type: "cancel", id: "2", ts: "" });
    expect(await exit).toBe(0);
    expect(h.of("ack").map((m) => m.id)).toEqual(["1", "2"]);
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "cancelled by the harness" });
    const cmds = readFileSync(join(dir, "commands.jsonl"), "utf8");
    expect(cmds).toContain('"type":"abort"');
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
  });

  test("cancel before the run reports stuck and the run is then ignored", async () => {
    const { h, exit, run } = setup("crash");
    await h.waitFor("ready");
    h.send({ type: "cancel", id: "2", ts: "" });
    await h.waitFor("result");
    await run();
    expect(await exit).toBe(0);
    expect(h.of("result")).toHaveLength(1);
    expect(resultOf(h)).toEqual({ outcome: "stuck", summary: "cancelled by the harness" });
  });

  test("Pi that ignores stdin close and SIGTERM is killed after the grace period", async () => {
    const { h, dir, exit, run } = setup("stubborn");
    await run();
    expect(await exit).toBe(0);
    expect(resultOf(h)).toEqual({ outcome: "ok", summary: "" });
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
  });

  test("the socket closing kills Pi and exits 1 without a result", async () => {
    const { h, dir, exit, run } = setup("hang");
    await run();
    await h.waitFor("pi_event");
    h.close();
    expect(await exit).toBe(1);
    await Bun.sleep(100);
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
  });

  test("closing after an unacked result still exits 0", async () => {
    const { h, exit, run } = setup("ok", {}, false);
    await run();
    await h.waitFor("result");
    h.close();
    expect(await exit).toBe(0);
  });

  test("a bad token never connects", async () => {
    const { exit } = setup("ok", { token: "wrong" });
    expect(await exit).toBe(1);
  });

  test("junk, unknown messages, stray acks and a second run are ignored", async () => {
    const { h, exit, run } = setup("ok", {}, false);
    await h.waitFor("ready");
    h.send({ type: "ack", id: "nope", ts: "" });
    h.send({ type: "ack", ts: "" });
    h.send({ type: "mystery", ts: "" });
    h.send(["not", "an", "envelope"]);
    h.raw("{not json");
    await run();
    await h.waitFor("result");
    h.send({ type: "run", id: "9", ts: "", payload: { prompt: "again", cwd: "/" } });
    await Bun.sleep(50);
    h.send({ type: "ack", id: "result", ts: "" });
    expect(await exit).toBe(0);
    expect(h.of("result")).toHaveLength(1);
  });
});

describe("runProjectSession", () => {
  test("starts Pi with session flags, streams events and ends cleanly", async () => {
    const { h, dir, exit, start, end } = setupProjectSession("boot");
    const sessionDir = join(dir, "runs", "session", "pi");
    const promptFile = join(dir, "append.md");
    await start({ cwd: dir, model: "litellm/deepseek-v4-flash", session_dir: sessionDir, append_prompt: promptFile, resume: true });
    await h.waitFor("pi_event");
    await h.waitFor("pi_stderr");
    expect(h.of("ready")[0].run_id).toBeUndefined();
    expect(h.of("ack")[0].id).toBe("s1");
    expect(h.of("pi_event")[0].payload).toEqual({ type: "agent_start" });
    expect(h.of("pi_stderr")[0].payload).toEqual({ line: "session ready" });
    await waitFor("args file", () => existsSync(join(dir, "args.json")));
    const args = JSON.parse(readFileSync(join(dir, "args.json"), "utf8"));
    expect(args.args).toEqual([
      "--mode", "rpc", "--approve", "--session-dir", sessionDir, "--continue",
      "--model", "litellm/deepseek-v4-flash", "--append-system-prompt", promptFile,
    ]);
    expect(args.cwd).toEndWith(dir.split("/").pop()!);
    expect(h.of("result")).toHaveLength(0);
    await end();
    expect(await exit).toBe(0);
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
    expect(h.of("result")).toHaveLength(0);
  });

  test("omits optional session flags when absent", async () => {
    const { h, dir, exit, start, end } = setupProjectSession("boot");
    const sessionDir = join(dir, "pi");
    await start({ cwd: dir, session_dir: sessionDir, resume: false });
    await waitFor("args file", () => existsSync(join(dir, "args.json")));
    expect(JSON.parse(readFileSync(join(dir, "args.json"), "utf8")).args).toEqual([
      "--mode", "rpc", "--approve", "--session-dir", sessionDir,
    ]);
    await end();
    expect(await exit).toBe(0);
    expect(h.of("exited")).toHaveLength(0);
  });

  test("an unexpected Pi exit reports exited and does not send result", async () => {
    const { h, exit, start } = setupProjectSession("crash");
    await start();
    await h.waitFor("exited");
    expect(await exit).toBe(0);
    expect(h.of("exited")[0].payload).toEqual({ code: 3 });
    expect(h.of("pi_stderr").map((m) => (m.payload as { line: string }).line)).toContain("fatal: out of cheese");
    expect(h.of("result")).toHaveLength(0);
  });

  test("a spawn failure reports pi_stderr and exited code 1", async () => {
    const { h, exit, start } = setupProjectSession("ok", { pi: ["/nonexistent/pi"] });
    await start();
    await h.waitFor("exited");
    expect(await exit).toBe(0);
    expect(h.of("exited")[0].payload).toEqual({ code: 1 });
    expect((h.of("pi_stderr")[0].payload as { line: string }).line).toStartWith("pi could not start: ");
  });

  test("end kills a Pi that ignores stdin close after the grace period", async () => {
    const { dir, exit, start, end } = setupProjectSession("stubborn");
    await start();
    await waitFor("pid file", () => existsSync(join(dir, "args.json")));
    await end();
    expect(await exit).toBe(0);
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
  });

  test("the socket closing without end kills Pi and exits 1", async () => {
    const { h, dir, exit, start } = setupProjectSession("hang");
    await start();
    await waitFor("pid file", () => existsSync(join(dir, "args.json")));
    h.close();
    expect(await exit).toBe(1);
    await Bun.sleep(50);
    expect(alive(Number(readFileSync(join(dir, "pid"), "utf8")))).toBe(false);
  });

  test("end before session starts closes and exits 0", async () => {
    const { h, exit, end } = setupProjectSession("boot");
    await h.waitFor("ready");
    await end();
    expect(await exit).toBe(0);
  });

  test("stray acks, unknown messages and a second session are ignored", async () => {
    const { h, dir, exit, start, end } = setupProjectSession("boot");
    await start();
    await waitFor("args file", () => existsSync(join(dir, "args.json")));
    h.send({ type: "ack", id: "nope", ts: "" });
    h.send({ type: "ack", ts: "" });
    h.send({ type: "mystery", ts: "" });
    h.raw("{not json");
    h.send({ type: "session", id: "s2", ts: "", payload: { cwd: "/", session_dir: "/", resume: false } });
    await h.waitFor("ack");
    await end();
    expect(await exit).toBe(0);
  });
});

test("sessionOptionsFromEnv", () => {
  expect(sessionOptionsFromEnv({ HARNESS_RUNNER_URL: "ws://x/runner", HARNESS_RUNNER_TOKEN: "t", HARNESS_PI: "/bin/pi" })).toEqual({
    url: "ws://x/runner",
    token: "t",
    pi: ["/bin/pi"],
    graceMs: DefaultGraceMs,
  });
  expect(sessionOptionsFromEnv({})).toEqual({ url: "", token: "", pi: ["pi"], graceMs: DefaultGraceMs });
});

test("entry dispatches on HARNESS_RUNNER_MODE", async () => {
  const h = harness();
  servers.push(h);
  expect(await entry({ HARNESS_RUNNER_URL: h.url, HARNESS_RUNNER_TOKEN: "wrong" })).toBe(1);

  const hs = harness();
  servers.push(hs);
  const dir = mkdtempSync(join(tmpdir(), "fake-pi-"));
  process.env.FAKE_PI_MODE = "boot";
  process.env.FAKE_PI_DIR = dir;
  const wrapper = join(dir, "fake-pi.sh");
  writeFileSync(wrapper, `#!/bin/sh\nexec bun ${JSON.stringify(fakePi)} "$@"\n`, { mode: 0o755 });
  const exit = entry({
    HARNESS_RUNNER_URL: hs.url,
    HARNESS_RUNNER_TOKEN: "secret",
    HARNESS_RUNNER_MODE: "session",
    HARNESS_PI: wrapper,
  });
  await hs.waitFor("ready");
  hs.send({ type: "session", id: "s1", ts: "", payload: { cwd: dir, session_dir: join(dir, "pi"), resume: false } });
  await waitFor("args file", () => existsSync(join(dir, "args.json")));
  hs.send({ type: "end", id: "end-1", ts: "" });
  expect(await exit).toBe(0);
});

test("optionsFromEnv", () => {
  expect(optionsFromEnv({ HARNESS_RUNNER_URL: "ws://x/runner", HARNESS_RUNNER_TOKEN: "t", HARNESS_RUN_ID: "r", HARNESS_PI: "/bin/pi" })).toEqual({
    url: "ws://x/runner",
    token: "t",
    runId: "r",
    pi: ["/bin/pi"],
    graceMs: DefaultGraceMs,
  });
  expect(optionsFromEnv({})).toEqual({ url: "", token: "", runId: "", pi: ["pi"], graceMs: DefaultGraceMs });
});
