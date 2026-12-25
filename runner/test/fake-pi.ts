// A stand-in for `pi --mode rpc`: reads JSONL commands on stdin and plays the script named by
// FAKE_PI_MODE. It records its arguments, pid and commands under FAKE_PI_DIR.

import { appendFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";

const mode = process.env.FAKE_PI_MODE ?? "ok";
const dir = process.env.FAKE_PI_DIR!;
writeFileSync(
  join(dir, "args.json"),
  JSON.stringify({
    args: process.argv.slice(2),
    cwd: process.cwd(),
    env: {
      HOME: process.env.HOME ?? null,
      PI_CODING_AGENT_DIR: process.env.PI_CODING_AGENT_DIR ?? null,
    },
  }),
);
writeFileSync(join(dir, "pid"), String(process.pid));

const out = (rec: object) => process.stdout.write(JSON.stringify(rec) + "\n");
const assistant = (stopReason: string, errorMessage?: string) =>
  out({ type: "message_end", message: { role: "assistant", content: [], stopReason, errorMessage } });

if (mode === "crash") {
  process.stderr.write("fatal: out of cheese\n");
  process.exit(3);
}
if (mode === "stubborn" || mode === "hang") {
  process.on("SIGTERM", () => {
    if (mode === "hang") process.exit(143);
  });
  setInterval(() => {}, 1000);
}
if (mode === "boot") {
  out({ type: "agent_start" });
  process.stderr.write("session ready\n");
}

function prompt(id: string) {
  switch (mode) {
    case "reject":
      out({ id, type: "response", command: "prompt", success: false, error: "no model" });
      return;
    case "hang":
      out({ id, type: "response", command: "prompt", success: true, data: { disposition: "started" } });
      out({ type: "agent_start" });
      return;
  }
  out({ id, type: "response", command: "prompt", success: true, data: { disposition: "started" } });
  out({ type: "agent_start" });
  out({ type: "message_end", message: { role: "user", content: [] } });
  out({ type: "message_update", assistantMessageEvent: { type: "text_delta", delta: "line\u2028separated" } });
  process.stderr.write("warming up\n");
  if (mode === "chunked") {
    // One record split across writes, a CRLF record, a non-JSON line, a JSON array, and a last
    // record without its LF.
    const rec = JSON.stringify({ type: "tool_execution_start", toolName: "bash", args: { command: "ls é" } });
    process.stdout.write(rec.slice(0, 10));
    setTimeout(() => {
      process.stdout.write(rec.slice(10) + "\n" + JSON.stringify({ type: "tool_execution_end", isError: false }) + "\r\n");
      process.stdout.write("not json\n[1,2]\n\n");
      assistant("stop");
      out({ type: "agent_end", messages: [] });
      process.stdout.write(JSON.stringify({ type: "agent_settled", aborted: false }));
      process.exit(0);
    }, 20);
    return;
  }
  if (mode === "error") assistant("error", "provider said no");
  else if (mode === "error-unavailable")
    assistant("error", "Request timed out.: Connect Timeout Error (attempted address: 192.168.1.114:4000, timeout: 10000ms) (UND_ERR_CONNECT_TIMEOUT)");
  else if (mode === "error-silent") assistant("error");
  else assistant("stop");
  out({ type: "agent_end", messages: [] });
  out({ type: "agent_settled", aborted: mode === "aborted" });
}

let buf = "";
process.stdin.on("data", (chunk) => {
  buf += chunk.toString();
  let i: number;
  while ((i = buf.indexOf("\n")) >= 0) {
    const cmd = JSON.parse(buf.slice(0, i));
    buf = buf.slice(i + 1);
    appendFileSync(join(dir, "commands.jsonl"), JSON.stringify(cmd) + "\n");
    switch (cmd.type) {
      case "prompt":
        prompt(cmd.id);
        break;
      case "steer":
        out({ id: cmd.id, type: "response", command: "steer", success: true, data: { disposition: "queued" } });
        break;
      case "follow_up":
        out({ id: cmd.id, type: "response", command: "follow_up", success: true, data: { disposition: "queued" } });
        break;
      case "abort":
        out({ type: "agent_settled", aborted: true });
        break;
      case "new_session":
        out({ id: cmd.id, type: "response", command: "new_session", success: true, data: { cancelled: false } });
        break;
      case "compact":
        if (mode === "command-error") out({ id: cmd.id, type: "response", command: "compact", success: false, error: "context busy" });
        else out({ id: cmd.id, type: "response", command: "compact", success: true, data: { summary: "compacted" } });
        break;
      case "set_model":
        out({ id: cmd.id, type: "response", command: "set_model", success: true, data: { provider: cmd.provider, id: cmd.modelId } });
        break;
      case "get_state":
        out({ id: cmd.id, type: "response", command: "get_state", success: true, data: { isStreaming: false } });
        break;
      case "get_session_stats":
        out({ id: cmd.id, type: "response", command: "get_session_stats", success: true, data: { turns: 1 } });
        break;
    }
  }
});
process.stdin.on("end", () => {
  if (mode !== "stubborn" && mode !== "hang") process.exit(0);
});
