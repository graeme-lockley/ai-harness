// Messages of the server ↔ runner wire, docs/runner/protocol.yaml.

export interface Envelope {
  type: string;
  ts: string;
  run_id?: string;
  id?: string;
  payload?: unknown;
}

export interface RunPayload {
  prompt: string;
  model?: string;
  cwd: string;
}

export type Outcome = "ok" | "stuck" | "unavailable";

export function envelope(type: string, runId: string, payload?: unknown, id?: string): Envelope {
  const m: Envelope = { type, ts: new Date().toISOString(), run_id: runId };
  if (id !== undefined) m.id = id;
  if (payload !== undefined) m.payload = payload;
  return m;
}

// parse reads a message from the server, or null when it is not an envelope.
export function parse(text: string): Envelope | null {
  try {
    const m = JSON.parse(text);
    return m && typeof m === "object" && typeof m.type === "string" ? (m as Envelope) : null;
  } catch {
    return null;
  }
}
