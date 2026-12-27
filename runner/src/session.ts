// One run: dial the server, start Pi on `run`, forward its output, report the result; or a
// long-lived project session: start Pi on `session`, keep it alive until `end`.

import { readdirSync } from "node:fs";
import { basename, join } from "node:path";
import { startPi, type Pi, type SpawnPi } from "./pi";
import { classifyOutcome } from "./outcome";
import {
  envelope,
  parse,
  type CommandPayload,
  type CommandResultPayload,
  type Envelope,
  type ExitedPayload,
  type Outcome,
  type PromptPayload,
  type RunPayload,
  type SessionPayload,
} from "./protocol";

export interface Options {
  url: string;
  token: string;
  runId: string;
  // pi is the command that starts Pi, before its RPC arguments.
  pi: string[];
  // graceMs is how long Pi gets to exit after its stdin closes or SIGTERM, before SIGKILL.
  graceMs: number;
  spawnPi?: SpawnPi;
}

export const DefaultGraceMs = 10_000;

// workspaceSkillNames lists the workspace skill directory names a board run loads, except
// harness-session, which belongs to the project session agent.
function workspaceSkillNames(cwd: string): string[] {
  let entries;
  try {
    entries = readdirSync(join(cwd, ".pi", "skills"), { withFileTypes: true });
  } catch {
    return [];
  }
  return entries
    .filter((entry) => entry.isDirectory() && entry.name !== "harness-session")
    .map((entry) => entry.name)
    .sort();
}

// deployedSkillArgs lists the server-deployed skill arguments, skipping harness-session,
// workspace-shadowed names and duplicates so workspace copies win name clashes.
function deployedSkillArgs(deployed: string[] | undefined, workspace: string[]): string[] {
  if (!deployed) return [];
  const passed = new Set<string>();
  const args: string[] = [];
  for (const entry of deployed) {
    const name = basename(entry);
    if (name === "harness-session" || workspace.includes(name) || passed.has(name)) continue;
    passed.add(name);
    args.push("--skill", entry);
  }
  return args;
}

// skillArgs lists the explicit --skill arguments for a run: the payload's skills verbatim when
// present and non-empty, otherwise the deployed skills followed by the board workspace's
// discovered skills.
function skillArgs(payload: RunPayload): string[] {
  if (payload.skills && payload.skills.length > 0) {
    return payload.skills.flatMap((skill) => ["--skill", skill]);
  }
  const names = workspaceSkillNames(payload.cwd);
  return [
    ...deployedSkillArgs(payload.deployed_skills, names),
    ...names.flatMap((name) => ["--skill", `.pi/skills/${name}`]),
  ];
}

// optionsFromEnv reads the runner's environment, as the server sets it.
export function optionsFromEnv(env: Record<string, string | undefined>): Options {
  return {
    url: env.HARNESS_RUNNER_URL ?? "",
    token: env.HARNESS_RUNNER_TOKEN ?? "",
    runId: env.HARNESS_RUN_ID ?? "",
    pi: [env.HARNESS_PI || "pi"],
    graceMs: DefaultGraceMs,
  };
}

// runSession resolves with the runner's exit code: 0 once a result was reported, 1 when the
// connection ended without one.
export function runSession(opts: Options): Promise<number> {
  const spawnPi = opts.spawnPi ?? startPi;
  return new Promise((resolve) => {
    const ws = new WebSocket(opts.url, { headers: { Authorization: `Bearer ${opts.token}` } } as any);
    const send = (m: Envelope) => ws.send(JSON.stringify(m));
    let pi: Pi | undefined;
    let reported = false;
    let cancelled = false;
    let last: { stopReason?: string; errorMessage?: string } | undefined;
    const acks = new Map<string, () => void>();

    // stop asks Pi to exit — closing stdin, with SIGTERM when terminate is set — and kills it
    // after the grace period.
    const stop = async (terminate: boolean) => {
      if (!pi) return;
      pi.closeStdin();
      if (terminate) pi.kill("SIGTERM");
      let timer: Timer | undefined;
      const grace = new Promise<void>((r) => (timer = setTimeout(r, opts.graceMs)));
      const gone = await Promise.race([pi.exited.then(() => true), grace.then(() => false)]);
      clearTimeout(timer);
      if (!gone) {
        pi.kill("SIGKILL");
        await pi.exited;
      }
    };

    const result = (outcome: Outcome, summary: string) => {
      if (reported) return;
      reported = true;
      const id = "result";
      acks.set(id, () => stop(false).then(() => ws.close(1000)));
      send(envelope("result", opts.runId, { outcome, summary }, id));
    };

    const start = (p: RunPayload) => {
      // --approve trusts project AGENTS.md/settings in the card workspace (the registered
      // project's clone); RPC cannot prompt for project trust. --no-skills disables Pi's skill
      // discovery; explicit payload skills are passed verbatim, otherwise deployed skills are
      // passed before workspace skill directories except harness-session, and workspace copies
      // win name clashes.
      const args = [...opts.pi, "--mode", "rpc", "--no-session", "--approve", "--no-skills", ...skillArgs(p)];
      if (p.model) args.push("--model", p.model);
      try {
        pi = spawnPi(args, p.cwd, {
          onRecord(rec) {
            send(envelope("pi_event", opts.runId, rec));
            switch (rec.type) {
              case "response":
                if (rec.command === "prompt" && rec.success === false) {
                  result("stuck", `pi refused the prompt: ${rec.error}`);
                }
                break;
              case "message_end": {
                const m = rec.message as { role?: string; stopReason?: string; errorMessage?: string } | undefined;
                if (m?.role === "assistant") last = m;
                break;
              }
              case "agent_settled":
                if (cancelled) result("stuck", "cancelled by the harness");
                else if (rec.aborted) result("stuck", "pi run aborted");
                else if (last?.stopReason === "error") result(classifyOutcome(last.errorMessage), last.errorMessage || "pi stopped with an error");
                else result("ok", "");
                break;
            }
          },
          onStderr(line) {
            send(envelope("pi_stderr", opts.runId, { line }));
          },
          onExit(code) {
            result("stuck", cancelled ? "cancelled by the harness" : `pi exited with code ${code} before it settled`);
          },
        });
      } catch (err) {
        result("stuck", `pi could not start: ${(err as Error).message}`);
        return;
      }
      pi.send({ id: "prompt", type: "prompt", message: p.prompt });
    };

    ws.onopen = () => send(envelope("ready", opts.runId, { pid: process.pid }));
    ws.onmessage = (ev) => {
      const m = parse(String(ev.data));
      switch (m?.type) {
        case "ack": {
          const done = acks.get(m.id ?? "");
          acks.delete(m.id ?? "");
          done?.();
          break;
        }
        case "run":
          send(envelope("ack", opts.runId, undefined, m.id));
          if (!pi && !reported) start(m.payload as RunPayload);
          break;
        case "cancel":
          send(envelope("ack", opts.runId, undefined, m.id));
          cancelled = true;
          if (!pi) {
            result("stuck", "cancelled by the harness");
            break;
          }
          pi.send({ id: "abort", type: "abort" });
          void stop(true);
          break;
      }
    };
    ws.onclose = () => {
      pi?.kill("SIGKILL");
      resolve(reported ? 0 : 1);
    };
  });
}

export interface SessionOptions {
  url: string;
  token: string;
  // pi is the command that starts Pi, before its RPC arguments.
  pi: string[];
  // graceMs is how long Pi gets to exit after its stdin closes, before SIGKILL.
  graceMs: number;
  spawnPi?: SpawnPi;
}

// sessionOptionsFromEnv reads the runner's environment for a project session.
export function sessionOptionsFromEnv(env: Record<string, string | undefined>): SessionOptions {
  return {
    url: env.HARNESS_RUNNER_URL ?? "",
    token: env.HARNESS_RUNNER_TOKEN ?? "",
    pi: [env.HARNESS_PI || "pi"],
    graceMs: DefaultGraceMs,
  };
}

// runProjectSession dials the server and starts Pi when `session` arrives, streaming its
// events until `end` or an unexpected exit. It never sends `result`.
export function runProjectSession(opts: SessionOptions): Promise<number> {
  const spawnPi = opts.spawnPi ?? startPi;
  return new Promise((resolve) => {
    const ws = new WebSocket(opts.url, { headers: { Authorization: `Bearer ${opts.token}` } } as any);
    const send = (m: Envelope) => ws.send(JSON.stringify(m));
    let pi: Pi | undefined;
    let ended = false;
    let settled = false;
    const acks = new Map<string, () => void>();
    const pending = new Set<string>();

    const settle = (code: number) => {
      if (settled) return;
      settled = true;
      resolve(code);
    };

    // stop closes Pi's stdin and kills it after the grace period.
    const stop = async () => {
      if (!pi) return;
      pi.closeStdin();
      let timer: Timer | undefined;
      const grace = new Promise<void>((r) => (timer = setTimeout(r, opts.graceMs)));
      const gone = await Promise.race([pi.exited.then(() => true), grace.then(() => false)]);
      clearTimeout(timer);
      if (!gone) {
        pi.kill("SIGKILL");
        await pi.exited;
      }
    };

    const commandResult = (id: string, rec: Record<string, unknown>) => {
      const p: CommandResultPayload = { id, success: rec.success === true };
      if (rec.data !== undefined) p.data = rec.data;
      if (typeof rec.error === "string") p.error = rec.error;
      send(envelope("command_result", "", p, id));
    };

    const start = (p: SessionPayload) => {
      const args = [...opts.pi, "--mode", "rpc", "--approve", "--session-dir", p.session_dir];
      if (p.resume) args.push("--continue");
      if (p.model) args.push("--model", p.model);
      if (p.append_prompt) args.push("--append-system-prompt", p.append_prompt);
      try {
        pi = spawnPi(args, p.cwd, {
          onRecord(rec) {
            send(envelope("pi_event", "", rec));
            if (rec.type === "response" && typeof rec.id === "string" && pending.delete(rec.id)) {
              commandResult(rec.id, rec);
            }
          },
          onStderr(line) {
            send(envelope("pi_stderr", "", { line }));
          },
          onExit(code, signal) {
            if (ended) return;
            const payload: ExitedPayload = { code };
            if (signal) payload.signal = signal;
            send(envelope("exited", "", payload));
            ended = true;
            ws.close(1000);
            settle(0);
          },
        });
      } catch (err) {
        send(envelope("pi_stderr", "", { line: `pi could not start: ${(err as Error).message}` }));
        send(envelope("exited", "", { code: 1 }));
        ended = true;
        ws.close(1000);
        settle(0);
      }
    };

    ws.onopen = () => send(envelope("ready", "", { pid: process.pid }));
    ws.onmessage = (ev) => {
      const m = parse(String(ev.data));
      switch (m?.type) {
        case "ack": {
          const done = acks.get(m.id ?? "");
          acks.delete(m.id ?? "");
          done?.();
          break;
        }
        case "session":
          send(envelope("ack", "", undefined, m.id));
          if (!pi) start(m.payload as SessionPayload);
          break;
        case "prompt": {
          send(envelope("ack", "", undefined, m.id));
          const p = m.payload as PromptPayload;
          if (pi) pi.send({ id: m.id, type: p.mode, message: p.text });
          break;
        }
        case "abort":
          send(envelope("ack", "", undefined, m.id));
          if (pi) pi.send({ type: "abort" });
          break;
        case "command": {
          send(envelope("ack", "", undefined, m.id));
          const p = m.payload as CommandPayload;
          const id = m.id ?? "";
          if (pi) {
            pending.add(id);
            pi.send({ ...(p.args ?? {}), id, type: p.name });
          } else {
            commandResult(id, { success: false, error: "pi is not running" });
          }
          break;
        }
        case "end":
          send(envelope("ack", "", undefined, m.id));
          ended = true;
          void stop().then(() => {
            ws.close(1000);
            settle(0);
          });
          break;
      }
    };
    ws.onclose = () => {
      if (!ended) pi?.kill("SIGKILL");
      settle(ended ? 0 : 1);
    };
  });
}

// entry picks the runner mode from the environment: one-shot `run` unless session mode.
export function entry(env: Record<string, string | undefined>): Promise<number> {
  return env.HARNESS_RUNNER_MODE === "session"
    ? runProjectSession(sessionOptionsFromEnv(env))
    : runSession(optionsFromEnv(env));
}
