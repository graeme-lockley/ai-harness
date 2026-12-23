// Pi as a child process speaking RPC JSONL (`pi --mode rpc`).

// Lines splits a byte stream into records on LF only — never on U+2028 or U+2029, which are
// valid inside JSON strings — dropping a CR before the LF and empty records.
export class Lines {
  private buf = "";
  private dec = new TextDecoder();

  push(chunk: Uint8Array): string[] {
    this.buf += this.dec.decode(chunk, { stream: true });
    const parts = this.buf.split("\n");
    this.buf = parts.pop()!;
    return clean(parts);
  }

  end(): string[] {
    const rest = this.buf + this.dec.decode();
    this.buf = "";
    return clean([rest]);
  }
}

function clean(lines: string[]): string[] {
  return lines.map((l) => (l.endsWith("\r") ? l.slice(0, -1) : l)).filter((l) => l !== "");
}

export interface PiHandlers {
  // onRecord gets each JSON record from stdout; onStderr each stderr line and each stdout line
  // that is not JSON; onExit the exit code (and signal, when killed) once both streams are
  // drained.
  onRecord(rec: Record<string, unknown>): void;
  onStderr(line: string): void;
  onExit(code: number, signal?: string): void;
}

export interface Pi {
  send(cmd: object): void;
  closeStdin(): void;
  kill(signal: NodeJS.Signals): void;
  exited: Promise<number>;
}

export type SpawnPi = (args: string[], cwd: string, h: PiHandlers) => Pi;

export const startPi: SpawnPi = (args, cwd, h) => {
  const proc = Bun.spawn(args, { cwd, env: { ...process.env }, stdin: "pipe", stdout: "pipe", stderr: "pipe" });
  const out = pump(proc.stdout, (line) => {
    let rec: unknown;
    try {
      rec = JSON.parse(line);
    } catch {
      h.onStderr(line);
      return;
    }
    if (rec && typeof rec === "object" && !Array.isArray(rec)) {
      h.onRecord(rec as Record<string, unknown>);
    } else {
      h.onStderr(line);
    }
  });
  const err = pump(proc.stderr, h.onStderr);
  let open = true;
  const exited = Promise.all([proc.exited, out, err]).then(([code]) => {
    open = false;
    h.onExit(code, proc.signalCode ?? undefined);
    return code;
  });
  return {
    send(cmd) {
      if (open) {
        proc.stdin.write(JSON.stringify(cmd) + "\n");
        proc.stdin.flush();
      }
    },
    closeStdin() {
      if (open) {
        open = false;
        proc.stdin.end();
      }
    },
    kill(signal) {
      proc.kill(signal);
    },
    exited,
  };
};

async function pump(stream: ReadableStream<Uint8Array>, line: (l: string) => void): Promise<void> {
  const lines = new Lines();
  for await (const chunk of stream) {
    lines.push(chunk).forEach(line);
  }
  lines.end().forEach(line);
}
