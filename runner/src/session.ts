// One run: dial the server, start Pi on `run`, forward its output, report the result.

import { startPi, type Pi, type SpawnPi } from "./pi";
import { classifyOutcome } from "./outcome";
import { envelope, parse, type Envelope, type Outcome, type RunPayload } from "./protocol";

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
      // --approve trusts project .pi/skills and AGENTS.md in the card workspace (the
      // registered project's clone). RPC cannot prompt for project trust.
      const args = [...opts.pi, "--mode", "rpc", "--no-session", "--approve"];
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
